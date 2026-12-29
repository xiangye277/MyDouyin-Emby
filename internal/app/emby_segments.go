package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// embySegmentsResponse is the gateway shape of GET /v1/segments (TheIntroDB).
// Milliseconds are pointers because start_ms or end_ms may be null: use only
// the side that is known; never invent the missing boundary.
type embySegmentsResponse struct {
	TmdbID  int             `json:"tmdb_id"`
	Type    string          `json:"type"`
	Source  string          `json:"source"`
	Intro   []embySegmentMs `json:"intro"`
	Credits []embySegmentMs `json:"credits"`
	Recap   []embySegmentMs `json:"recap"`
}

type embySegmentMs struct {
	StartMs *int64 `json:"start_ms"`
	EndMs   *int64 `json:"end_ms"`
}

// embySkipMark is the host-facing result. Zero value means the side is unknown
// and the player falls back to its danmaku heuristic or manual SkipRule.
type embySkipMark struct {
	IntroEnd     time.Duration // skip-to position at the end of the opening
	CreditsStart time.Duration // position where the ending starts
	RecapEnd     time.Duration // optional "previously on" end
	HasIntro     bool
	HasCredits   bool
	HasRecap     bool
	Source       string
}

func msDuration(ms int64) time.Duration {
	if ms <= 0 {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

// pickIntroEnd returns the latest known intro end among the marks.
func pickIntroEnd(segs []embySegmentMs) (time.Duration, bool) {
	var best int64
	for _, s := range segs {
		if s.EndMs != nil && *s.EndMs > best {
			best = *s.EndMs
		}
	}
	if best <= 0 {
		return 0, false
	}
	return msDuration(best), true
}

func pickCreditsStart(segs []embySegmentMs) (time.Duration, bool) {
	var best int64
	for _, s := range segs {
		if s.StartMs != nil && (*s.StartMs > 0) && (best == 0 || *s.StartMs < best) {
			best = *s.StartMs
		}
	}
	if best <= 0 {
		return 0, false
	}
	return msDuration(best), true
}

func pickRecapEnd(segs []embySegmentMs) (time.Duration, bool) {
	var best int64
	for _, s := range segs {
		if s.EndMs != nil && *s.EndMs > best {
			best = *s.EndMs
		}
	}
	if best <= 0 {
		return 0, false
	}
	return msDuration(best), true
}

func parseEmbySkipMark(body []byte) (embySkipMark, error) {
	var resp embySegmentsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return embySkipMark{}, fmt.Errorf("parse emby segments: %w", err)
	}
	out := embySkipMark{Source: resp.Source}
	out.IntroEnd, out.HasIntro = pickIntroEnd(resp.Intro)
	out.CreditsStart, out.HasCredits = pickCreditsStart(resp.Credits)
	out.RecapEnd, out.HasRecap = pickRecapEnd(resp.Recap)
	return out, nil
}

// fetchEmbySkipMarks calls the metadata gateway's /v1/segments endpoint.
// baseURL is e.g. http://127.0.0.1:8787; tmdbID is the TMDB id (not Emby id).
func fetchEmbySkipMarks(ctx context.Context, client *http.Client, baseURL, tmdbID, mediaType string, season, episode int) (embySkipMark, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	tmdbID = strings.TrimSpace(tmdbID)
	if baseURL == "" || tmdbID == "" {
		return embySkipMark{}, nil
	}
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	if mediaType != "tv" {
		mediaType = "movie"
	}
	q := url.Values{}
	q.Set("type", mediaType)
	q.Set("tmdb", tmdbID)
	if mediaType == "tv" {
		if season > 0 {
			q.Set("season", strconv.Itoa(season))
		}
		if episode > 0 {
			q.Set("episode", strconv.Itoa(episode))
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/v1/segments?"+q.Encode(), nil)
	if err != nil {
		return embySkipMark{}, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return embySkipMark{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return embySkipMark{}, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return embySkipMark{}, fmt.Errorf("segments gateway HTTP %d", resp.StatusCode)
	}
	// Decode with a limit to avoid buffering an unbounded response.
	dec := json.NewDecoder(io.LimitReader(resp.Body, 512<<10))
	var parsed embySegmentsResponse
	if err := dec.Decode(&parsed); err != nil {
		return embySkipMark{}, fmt.Errorf("decode segments: %w", err)
	}
	out := embySkipMark{Source: parsed.Source}
	out.IntroEnd, out.HasIntro = pickIntroEnd(parsed.Intro)
	out.CreditsStart, out.HasCredits = pickCreditsStart(parsed.Credits)
	out.RecapEnd, out.HasRecap = pickRecapEnd(parsed.Recap)
	return out, nil
}
