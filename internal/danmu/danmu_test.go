package danmu

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeAggregator answers the four calls a source makes, recording how often
// each was asked.
type fakeAggregator struct {
	t    *testing.T
	srv  *httptest.Server
	seen map[string]int
	// down makes every call fail, as a source that is off the air does.
	down bool
	// unmatchable answers the match call with no matches at all.
	unmatchable bool
}

func newFakeAggregator(t *testing.T) *fakeAggregator {
	f := &fakeAggregator{t: t, seen: map[string]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v2/match", func(w http.ResponseWriter, r *http.Request) {
		f.seen["match"]++
		if f.down {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		var body struct {
			FileName string `json:"fileName"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("match body: %v", err)
		}
		if !strings.Contains(body.FileName, "蜘蛛侠") || f.unmatchable {
			writeJSON(w, map[string]any{"isMatched": false, "matches": []any{}})
			return
		}
		writeJSON(w, map[string]any{
			"isMatched": true,
			"matches": []map[string]any{{
				"episodeId": 206502, "animeId": 9682029,
				"animeTitle": "蜘蛛侠：崭新之日(2026)【电影】from tencent",
				"episodeTitle": "【qq】 蜘蛛侠：崭新之日（原声版）",
				"shift":        1.5,
			}},
		})
	})
	mux.HandleFunc("/api/v2/search/anime", func(w http.ResponseWriter, r *http.Request) {
		f.seen["search"]++
		if got := r.URL.Query().Get("keyword"); got != "蜘蛛侠" {
			t.Errorf("keyword = %q", got)
		}
		writeJSON(w, map[string]any{"animes": []map[string]any{
			{"animeId": 9682029, "animeTitle": "蜘蛛侠：崭新之日(2026)【电影】from tencent", "type": "电影", "episodeCount": 2},
			{"animeId": 8993804, "animeTitle": "蜘蛛侠：纵横宇宙(2023)【电影】from tencent", "type": "电影", "episodeCount": 2},
		}})
	})
	mux.HandleFunc("/api/v2/bangumi/9682029", func(w http.ResponseWriter, r *http.Request) {
		f.seen["bangumi"]++
		writeJSON(w, map[string]any{"bangumi": map[string]any{
			"animeId": 9682029,
			"episodes": []map[string]any{
				{"episodeId": 206502, "episodeTitle": "【qq】 原声版", "episodeNumber": "1"},
				{"episodeId": 206503, "episodeTitle": "【qq】 普通话版", "episodeNumber": "2"},
			},
		}})
	})
	mux.HandleFunc("/api/v2/comment/206502", func(w http.ResponseWriter, r *http.Request) {
		f.seen["comment"]++
		if got := r.URL.Query().Get("format"); got != "xml" {
			t.Errorf("format = %q, want xml", got)
		}
		if got := r.URL.Query().Get("withRelated"); got != "true" {
			t.Errorf("withRelated = %q, want true", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte("<?xml version=\"1.0\" ?>\n<i>\n" +
			"<d p=\"12.50,1,25,16777215,1751533608,0,0,1\">第二句</d>\n" +
			"<d p=\"3.25,4,25,16711680,1751533608,0,0,2\">第一句</d>\n" +
			"<d p=\"9.00,1,25,16777215,1751533608,0,0,3\">   </d>\n" +
			"<d p=\"bad,1,25,16777215,1751533608,0,0,4\">坏行</d>\n" +
			"</i>\n"))
	})
	mux.HandleFunc("/api/v2/comment/", func(w http.ResponseWriter, r *http.Request) {
		f.seen["comment-empty"]++
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"count":0,"comments":[]}`))
	})
	// A source answers under its token, as /654321/api/v2/...: mounting the
	// mux behind the prefix is what proves the base address is used as it was
	// given.
	f.srv = httptest.NewServer(http.StripPrefix("/654321", mux))
	t.Cleanup(f.srv.Close)
	return f
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func TestNormalizeBase(t *testing.T) {
	cases := map[string]string{
		"https://dm.jayking.cc.cd/654321":  "https://dm.jayking.cc.cd/654321",
		"https://dm.19660716.xyz/654321/":  "https://dm.19660716.xyz/654321",
		" dm.19660716.xyz/654321 ":          "https://dm.19660716.xyz/654321",
		"https://dm.example/654321?x=1#y":   "https://dm.example/654321",
		"":                                  "",
		"   ":                               "",
	}
	for in, want := range cases {
		if got := NormalizeBase(in); got != want {
			t.Errorf("NormalizeBase(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMatchReadsTheEpisodeAndItsShift(t *testing.T) {
	f := newFakeAggregator(t)
	c := New(Config{Sources: []string{f.srv.URL + "/654321"}})
	m, ok, err := c.Match(context.Background(), "蜘蛛侠：崭新之日.2026.2160p.mkv")
	if err != nil || !ok {
		t.Fatalf("Match = %+v, %v, %v", m, ok, err)
	}
	if m.EpisodeID != 206502 || m.AnimeID != 9682029 {
		t.Fatalf("match = %+v", m)
	}
	if m.Shift != 1500*time.Millisecond {
		t.Fatalf("shift = %v, want 1.5s", m.Shift)
	}
	if !strings.Contains(m.Anime, "蜘蛛侠") {
		t.Fatalf("anime title = %q", m.Anime)
	}
}

// TestMatchFallsThroughAFailingSource: a source that is down must cost a
// request, not the feature.
func TestMatchFallsThroughAFailingSource(t *testing.T) {
	dead := newFakeAggregator(t)
	dead.down = true
	live := newFakeAggregator(t)
	c := New(Config{Sources: []string{dead.srv.URL + "/654321", live.srv.URL + "/654321"}})
	m, ok, err := c.Match(context.Background(), "蜘蛛侠：崭新之日.mkv")
	if err != nil || !ok {
		t.Fatalf("Match = %+v, %v, %v", m, ok, err)
	}
	if m.Source != live.srv.URL+"/654321" {
		t.Fatalf("source = %q, want the live one", m.Source)
	}
	if dead.seen["match"] != 1 {
		t.Fatalf("dead source asked %d times", dead.seen["match"])
	}
}

// TestMatchReportsNothingForAnUnknownFile: a film no source knows is not an
// error, it is simply no comments.
func TestMatchReportsNothingForAnUnknownFile(t *testing.T) {
	f := newFakeAggregator(t)
	c := New(Config{Sources: []string{f.srv.URL + "/654321"}})
	if _, ok, err := c.Match(context.Background(), "some.other.film.2024.mkv"); ok || err != nil {
		t.Fatalf("Match = %v, %v, want no match and no error", ok, err)
	}
}

func TestCommentsParsesAndOrdersTheXML(t *testing.T) {
	f := newFakeAggregator(t)
	c := New(Config{Sources: []string{f.srv.URL + "/654321"}})
	cues, err := c.Comments(context.Background(), Match{Source: f.srv.URL + "/654321", EpisodeID: 206502})
	if err != nil {
		t.Fatal(err)
	}
	if len(cues) != 2 {
		t.Fatalf("cues = %d, want 2 (the blank and the unparsable line dropped)", len(cues))
	}
	if cues[0].Text != "第一句" || cues[0].At != 3250*time.Millisecond {
		t.Fatalf("first cue = %+v", cues[0])
	}
	if cues[0].Mode != 4 {
		t.Fatalf("mode = %d, want 4", cues[0].Mode)
	}
	if cues[1].Text != "第二句" || cues[1].At != 12500*time.Millisecond {
		t.Fatalf("second cue = %+v", cues[1])
	}
}

// TestCommentsOfAnUnindexedEpisodeAreEmpty: the aggregator answers 404 with an
// empty list, which must read as no comments rather than a broken source.
func TestCommentsOfAnUnindexedEpisodeAreEmpty(t *testing.T) {
	f := newFakeAggregator(t)
	c := New(Config{Sources: []string{f.srv.URL + "/654321"}})
	cues, err := c.Comments(context.Background(), Match{Source: f.srv.URL + "/654321", EpisodeID: 999})
	if err != nil {
		t.Fatalf("Comments: %v", err)
	}
	if len(cues) != 0 {
		t.Fatalf("cues = %d, want none", len(cues))
	}
}

func TestSearchAndEpisodes(t *testing.T) {
	f := newFakeAggregator(t)
	c := New(Config{Sources: []string{f.srv.URL + "/654321"}})
	animes, err := c.Search(context.Background(), "蜘蛛侠")
	if err != nil {
		t.Fatal(err)
	}
	if len(animes) != 2 || animes[0].ID != 9682029 || animes[0].Episodes != 2 {
		t.Fatalf("animes = %+v", animes)
	}
	eps, err := c.Episodes(context.Background(), animes[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 2 || eps[0].ID != 206502 || eps[1].Number != "2" {
		t.Fatalf("episodes = %+v", eps)
	}
}

// TestTwoSourcesReportTheSameFilmOnce: the same title on both aggregators is
// one search result, not two.
func TestTwoSourcesReportTheSameFilmOnce(t *testing.T) {
	a := newFakeAggregator(t)
	b := newFakeAggregator(t)
	c := New(Config{Sources: []string{a.srv.URL + "/654321", b.srv.URL + "/654321"}})
	animes, err := c.Search(context.Background(), "蜘蛛侠")
	if err != nil {
		t.Fatal(err)
	}
	if len(animes) != 2 {
		t.Fatalf("animes = %d, want 2 without repeats: %+v", len(animes), animes)
	}
}
