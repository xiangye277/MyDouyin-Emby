package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	embyNativeSegmentsURL = "https://api.theintrodb.org/v2/media"
	embySegmentsMaxBody   = 512 << 10
	embySegmentMaxTime    = 24 * time.Hour
)

// The public v2/media response and the optional /v1/segments gateway use
// nullable millisecond boundaries. Missing boundaries are never invented.
// Public schema verified against https://api.theintrodb.org/v2/media on
// 2026-12-31; this client only requests timing metadata, never media bytes.
type embySegmentsResponse struct {
	TmdbID  *int64          `json:"tmdb_id"`
	Type    string          `json:"type"`
	Season  *int            `json:"season"`
	Episode *int            `json:"episode"`
	Source  string          `json:"source"`
	Intro   []embySegmentMs `json:"intro"`
	Credits []embySegmentMs `json:"credits"`
	Recap   []embySegmentMs `json:"recap"`
}

type embySegmentMs struct {
	StartMs *int64 `json:"start_ms"`
	EndMs   *int64 `json:"end_ms"`
}

type embySkipMark struct {
	IntroStart    time.Duration
	IntroEnd      time.Duration
	CreditsStart  time.Duration
	CreditsEnd    time.Duration
	RecapEnd      time.Duration
	HasIntroStart bool
	HasIntro      bool // the end is known; automatic skipping also needs a start
	HasCredits    bool
	HasCreditsEnd bool
	HasRecap      bool
	Source        string
}

// validatedAt drops invalid/out-of-runtime marks instead of clamping them into
// a fabricated interval. Unknown runtime preserves valid metadata for display;
// callers must not auto-seek until a positive player duration is available.
func (m embySkipMark) validatedAt(duration time.Duration) embySkipMark {
	if !m.HasIntro || m.IntroEnd <= 0 || m.IntroEnd > embySegmentMaxTime ||
		(m.HasIntroStart && (m.IntroStart < 0 || m.IntroStart >= m.IntroEnd)) ||
		(duration > 0 && m.IntroEnd >= duration) {
		m.IntroStart, m.IntroEnd, m.HasIntroStart, m.HasIntro = 0, 0, false, false
	}
	if !m.HasIntroStart {
		m.IntroStart = 0
	}
	if !m.HasCredits || m.CreditsStart <= 0 || m.CreditsStart > embySegmentMaxTime ||
		(m.HasCreditsEnd && (m.CreditsEnd <= m.CreditsStart || m.CreditsEnd > embySegmentMaxTime)) ||
		(duration > 0 && (m.CreditsStart >= duration || m.HasCreditsEnd && m.CreditsEnd > duration)) {
		m.CreditsStart, m.CreditsEnd, m.HasCredits, m.HasCreditsEnd = 0, 0, false, false
	}
	if !m.HasCreditsEnd {
		m.CreditsEnd = 0
	}
	if !m.HasRecap || m.RecapEnd <= 0 || m.RecapEnd > embySegmentMaxTime ||
		(duration > 0 && m.RecapEnd >= duration) {
		m.RecapEnd, m.HasRecap = 0, false
	}
	return m
}

func validSegmentMs(ms int64) bool {
	return ms >= 0 && ms <= math.MaxInt64/int64(time.Millisecond) && ms <= int64(embySegmentMaxTime/time.Millisecond)
}

func msDuration(ms int64) time.Duration {
	if !validSegmentMs(ms) {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

func validEmbySegment(s embySegmentMs) bool {
	if s.StartMs != nil && !validSegmentMs(*s.StartMs) || s.EndMs != nil && !validSegmentMs(*s.EndMs) {
		return false
	}
	return s.StartMs == nil || s.EndMs == nil || *s.StartMs < *s.EndMs
}

// Keep an intro's start and end from the same submitted interval. In particular,
// do not combine an early start from one candidate with a late end from another.
func pickIntro(segs []embySegmentMs) (start, end time.Duration, hasStart, hasEnd bool) {
	for _, s := range segs {
		if !validEmbySegment(s) || s.EndMs == nil || *s.EndMs <= 0 {
			continue
		}
		candidate := msDuration(*s.EndMs)
		if !hasEnd || candidate > end || candidate == end && !hasStart && s.StartMs != nil {
			start, end, hasStart, hasEnd = 0, candidate, s.StartMs != nil, true
			if hasStart {
				start = msDuration(*s.StartMs)
			}
		}
	}
	return
}

func pickIntroEnd(segs []embySegmentMs) (time.Duration, bool) {
	_, end, _, ok := pickIntro(segs)
	return end, ok
}

func pickCredits(segs []embySegmentMs) (start, end time.Duration, hasEnd, hasStart bool) {
	for _, s := range segs {
		if validEmbySegment(s) && s.StartMs != nil && *s.StartMs > 0 {
			at := msDuration(*s.StartMs)
			if !hasStart || at < start {
				start, end, hasEnd, hasStart = at, 0, s.EndMs != nil, true
				if hasEnd {
					end = msDuration(*s.EndMs)
				}
			}
		}
	}
	return
}

func pickCreditsStart(segs []embySegmentMs) (time.Duration, bool) {
	start, _, _, ok := pickCredits(segs)
	return start, ok
}

func pickRecapEnd(segs []embySegmentMs) (time.Duration, bool) {
	return pickIntroEnd(segs)
}

func embySkipMarkFromResponse(resp embySegmentsResponse) embySkipMark {
	out := embySkipMark{Source: resp.Source}
	out.IntroStart, out.IntroEnd, out.HasIntroStart, out.HasIntro = pickIntro(resp.Intro)
	out.CreditsStart, out.CreditsEnd, out.HasCreditsEnd, out.HasCredits = pickCredits(resp.Credits)
	out.RecapEnd, out.HasRecap = pickRecapEnd(resp.Recap)
	return out.validatedAt(0)
}

func parseEmbySkipMark(body []byte) (embySkipMark, error) {
	if len(body) > embySegmentsMaxBody {
		return embySkipMark{}, errors.New("segments response too large")
	}
	var resp embySegmentsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return embySkipMark{}, fmt.Errorf("parse emby segments: %w", err)
	}
	return embySkipMarkFromResponse(resp), nil
}

type embySegmentsError struct{ code string }

func (e *embySegmentsError) Error() string { return "segments: " + e.code }

func validEmbyTMDBID(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	for _, c := range raw {
		if c < '0' || c > '9' {
			return "", false
		}
	}
	n, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || n == 0 {
		return "", false
	}
	return strconv.FormatUint(n, 10), true
}

// Empty base selects the native API. A complete /v2/media URL also permits an
// injected local test server. Other explicit bases retain gateway compatibility.
func embySegmentsEndpoint(base string) (*url.URL, string, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = embyNativeSegmentsURL
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "http" && u.Scheme != "https") {
		return nil, "", &embySegmentsError{"invalid_endpoint"}
	}
	if u.Path == "/v2/media" {
		return u, "native", nil
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/v1/segments"
	return u, "gateway", nil
}

func validateEmbySegmentsIdentity(resp embySegmentsResponse, tmdbID, mediaType string, season, episode int, native bool) bool {
	id, _ := strconv.ParseInt(tmdbID, 10, 64)
	if (native && resp.TmdbID == nil) || (resp.TmdbID != nil && *resp.TmdbID != id) ||
		(native && resp.Type == "") || (resp.Type != "" && resp.Type != mediaType) {
		return false
	}
	if mediaType == "tv" {
		return (!native || resp.Season != nil && resp.Episode != nil) &&
			(resp.Season == nil || *resp.Season == season) && (resp.Episode == nil || *resp.Episode == episode)
	}
	return (resp.Season == nil || *resp.Season == 0) && (resp.Episode == nil || *resp.Episode == 0)
}

// fetchEmbySkipMarks fetches only small public timing metadata. A nil/empty base
// no longer assumes an installed localhost gateway. Non-empty gateway overrides
// keep /v1/segments?tmdb=... while native requests use /v2/media?tmdb_id=... .
func fetchEmbySkipMarks(ctx context.Context, client *http.Client, baseURL, tmdbID, mediaType string, season, episode int) (embySkipMark, error) {
	id, valid := validEmbyTMDBID(tmdbID)
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	if !valid || (mediaType != "movie" && mediaType != "tv") ||
		(mediaType == "tv" && (season < 0 || season > 9999 || episode <= 0 || episode > 999999)) {
		return embySkipMark{}, &embySegmentsError{"invalid_identity"}
	}
	u, source, err := embySegmentsEndpoint(baseURL)
	if err != nil {
		return embySkipMark{}, err
	}
	if client == nil {
		if testing.Testing() {
			return embySkipMark{}, &embySegmentsError{"test_network_disabled"}
		}
		client = &http.Client{Timeout: 8 * time.Second}
	}
	q := url.Values{"type": {mediaType}}
	if source == "native" {
		q.Set("tmdb_id", id)
	} else {
		q.Set("tmdb", id)
	}
	if mediaType == "tv" {
		q.Set("season", strconv.Itoa(season))
		q.Set("episode", strconv.Itoa(episode))
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return embySkipMark{}, &embySegmentsError{"invalid_request"}
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return embySkipMark{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return embySkipMark{Source: source}, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return embySkipMark{}, &embySegmentsError{fmt.Sprintf("http_%d", resp.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, embySegmentsMaxBody+1))
	if err != nil {
		if ctx.Err() != nil {
			return embySkipMark{}, ctx.Err()
		}
		return embySkipMark{}, &embySegmentsError{"response_read_failed"}
	}
	if len(body) > embySegmentsMaxBody {
		return embySkipMark{}, &embySegmentsError{"response_too_large"}
	}
	var parsed embySegmentsResponse
	if json.Unmarshal(body, &parsed) != nil {
		return embySkipMark{}, &embySegmentsError{"invalid_response"}
	}
	if !validateEmbySegmentsIdentity(parsed, id, mediaType, season, episode, source == "native") {
		return embySkipMark{}, &embySegmentsError{"identity_mismatch"}
	}
	out := embySkipMarkFromResponse(parsed)
	out.Source = source // provenance comes from our endpoint, never a response label
	return out, nil
}
