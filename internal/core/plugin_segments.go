package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type gatewaySegment struct {
	StartMs *int64 `json:"start_ms"`
	EndMs   *int64 `json:"end_ms"`
}

type gatewaySegmentsResponse struct {
	Intro   []gatewaySegment `json:"intro"`
	Credits []gatewaySegment `json:"credits"`
}

var seasonEpisodeRE = regexp.MustCompile(`(?i)s(\d{1,2})e(\d{1,3})`)

func parseSeasonEpisode(text string) (int, int, bool) {
	m := seasonEpisodeRE.FindStringSubmatch(text)
	if len(m) != 3 {
		return 0, 0, false
	}
	s, _ := strconv.Atoi(m[1])
	e, _ := strconv.Atoi(m[2])
	return s, e, s > 0 && e > 0
}

// fetchGatewaySegments reads /v1/segments for the preinstalled MyEmby plugin.
// It returns seconds for the intro end and credits start; ok is false when the
// gateway has no usable marks, so existing manual SkipRule values stay intact.
func fetchGatewaySegments(ctx context.Context, tmdb, mediaType string, season, episode int) (introSec, creditsSec int, ok bool) {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("MYEMBY_GATEWAY_URL")), "/")
	if base == "" {
		base = "http://127.0.0.1:8787"
	}
	q := url.Values{}
	q.Set("tmdb", tmdb)
	q.Set("type", mediaType)
	if mediaType == "tv" {
		q.Set("season", strconv.Itoa(season))
		q.Set("episode", strconv.Itoa(episode))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/segments?"+q.Encode(), nil)
	if err != nil {
		return 0, 0, false
	}
	cli := &http.Client{Timeout: 2 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return 0, 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, 0, false
	}
	var out gatewaySegmentsResponse
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 256<<10)).Decode(&out); err != nil {
		return 0, 0, false
	}
	for _, seg := range out.Intro {
		if seg.EndMs != nil && *seg.EndMs > 0 {
			introSec = int(*seg.EndMs / 1000)
			ok = true
			break
		}
	}
	for _, seg := range out.Credits {
		if seg.StartMs != nil && *seg.StartMs > 0 {
			creditsSec = int(*seg.StartMs / 1000)
			ok = true
			break
		}
	}
	return introSec, creditsSec, ok
}
