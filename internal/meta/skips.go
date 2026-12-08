package meta

// Opening and closing credits, from the three databases that collect them.
// A viewer who has been told where the opening ends skips it, and a series
// keeps that answer for every later episode of the same shape. The answers
// are read without insisting on a shape: each site names the seconds its own
// way, and a new field must not break the skip.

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

// Segment is a stretch of a film to skip, or to offer skipping.
type Segment struct {
	Kind  string // "intro", "credits", "recap", "preview", "outro"
	Start time.Duration
	End   time.Duration
	From  string // the database that said so
}

// skipsReady reports whether any credit database is worth asking.
func (c *Client) skipsReady() bool { return c != nil }

// SkipSources are the databases asked, in the order their answers are taken:
// the one with the most films first.
var SkipSources = []struct {
	Name string
	URL  string // the query is appended
}{
	{"theintrodb", "https://api.theintrodb.org/v2/media"},
	{"introdb", "https://api.introdb.app/segments"},
	{"publicmetadb", "https://publicmetadb.com/api/external/skips"},
}

// Skips asks every credit database for an episode's opening and closing, and
// returns what any of them knows. A database that fails is skipped: none of
// them is required for the film to play.
func (c *Client) Skips(ctx context.Context, imdb string, season, episode int) []Segment {
	if imdb == "" {
		return nil
	}
	var out []Segment
	seen := map[string]bool{}
	for _, s := range SkipSources {
		q := url.Values{}
		if strings.HasPrefix(imdb, "tt") {
			q.Set("imdb_id", imdb)
		} else {
			q.Set("imdb_id", "tt"+imdb)
		}
		if season > 0 {
			q.Set("season", strconv.Itoa(season))
			q.Set("episode", strconv.Itoa(episode))
		}
		body, err := c.getRaw(ctx, s.URL+"?"+q.Encode())
		if err != nil {
			continue
		}
		for _, seg := range decodeSegments(body, s.Name) {
			key := seg.Kind + strconv.Itoa(int(seg.Start.Seconds()/2))
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, seg)
		}
	}
	return out
}

// getRaw reads a URL as bytes, for the answers whose shape is not fixed.
func (c *Client) getRaw(ctx context.Context, raw string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MyEmby/1.0")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("meta: %s: %s", raw, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

// decodeSegments walks a database's answer and takes every object that names
// a start and an end: the sites nest them differently, but none renames the
// seconds.
func decodeSegments(body []byte, from string) []Segment {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return nil
	}
	var out []Segment
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			if seg, ok := segmentFrom(x, from); ok {
				out = append(out, seg)
				return
			}
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
	return out
}

// segmentFrom reads one object as a segment, from the names the three
// databases use.
func segmentFrom(m map[string]any, from string) (Segment, bool) {
	start, okS := secondsOf(m, "start_sec", "start", "start_time", "startSeconds", "start_time_ms")
	end, okE := secondsOf(m, "end_sec", "end", "end_time", "endSeconds", "end_time_ms")
	if !okS || !okE || end <= start {
		return Segment{}, false
	}
	kind := "intro"
	for _, k := range []string{"type", "kind", "segment_type", "label", "name"} {
		if s, ok := m[k].(string); ok && s != "" {
			kind = strings.ToLower(s)
			break
		}
	}
	kind = normalizeKind(kind)
	return Segment{Kind: kind, Start: start, End: end, From: from}, true
}

// normalizeKind folds the names the databases use into the four a player
// offers to skip.
func normalizeKind(k string) string {
	switch {
	case strings.Contains(k, "intro"), strings.Contains(k, "opening"), strings.Contains(k, "op"):
		return "intro"
	case strings.Contains(k, "credit"), strings.Contains(k, "outro"), strings.Contains(k, "ed"),
		strings.Contains(k, "ending"), strings.Contains(k, "end"):
		return "credits"
	case strings.Contains(k, "recap"), strings.Contains(k, "previously"):
		return "recap"
	case strings.Contains(k, "preview"), strings.Contains(k, "next"):
		return "preview"
	}
	return "intro"
}

// secondsOf reads a number of seconds under any of the names given, as a
// duration. Milliseconds are taken as such.
func secondsOf(m map[string]any, names ...string) (time.Duration, bool) {
	for _, n := range names {
		v, ok := m[n]
		if !ok {
			continue
		}
		var f float64
		switch x := v.(type) {
		case float64:
			f = x
		case string:
			f, _ = strconv.ParseFloat(x, 64)
		case json.Number:
			f, _ = x.Float64()
		default:
			continue
		}
		if strings.HasSuffix(n, "_ms") {
			f /= 1000
		}
		if f < 0 || f > 6*3600 {
			continue
		}
		return time.Duration(f * float64(time.Second)), true
	}
	return 0, false
}
