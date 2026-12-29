package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestParseSeasonEpisode(t *testing.T) {
	cases := []struct {
		in      string
		season  int
		episode int
		ok      bool
	}{
		{"S02E03", 2, 3, true},
		{"后翼弃兵 S01E01", 1, 1, true},
		{"s3e12 标题", 3, 12, true},
		{"第 2 季 第 3 集", 0, 0, false},
	}
	for _, tc := range cases {
		season, episode, ok := parseSeasonEpisode(tc.in)
		if season != tc.season || episode != tc.episode || ok != tc.ok {
			t.Fatalf("parseSeasonEpisode(%q) = %d,%d,%v; want %d,%d,%v", tc.in, season, episode, ok, tc.season, tc.episode, tc.ok)
		}
	}
}

func TestFetchGatewaySegmentsMovie(t *testing.T) {
	var got url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"source":"theintrodb.org","tmdb_id":157336,"type":"movie","intro":[{"start_ms":null,"end_ms":53000}],"credits":[{"start_ms":9524156,"end_ms":9839830}]}`))
	}))
	defer srv.Close()
	t.Setenv("MYEMBY_GATEWAY_URL", srv.URL)

	intro, credits, ok := fetchGatewaySegments(context.Background(), "157336", "movie", 0, 0)
	if !ok || intro != 53 || credits != 9524 {
		t.Fatalf("segments = %d,%d,%v; want 53,9524,true", intro, credits, ok)
	}
	if got.Get("tmdb") != "157336" || got.Get("type") != "movie" || got.Get("season") != "" {
		t.Fatalf("query = %v", got)
	}
}

func TestFetchGatewaySegmentsEpisodeQueryAndNullCredit(t *testing.T) {
	var got url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
		_, _ = w.Write([]byte(`{"type":"tv","season":2,"episode":3,"recap":[{"start_ms":0,"end_ms":0}],"credits":[{"start_ms":3387545,"end_ms":null}]}`))
	}))
	defer srv.Close()
	t.Setenv("MYEMBY_GATEWAY_URL", srv.URL)

	intro, credits, ok := fetchGatewaySegments(context.Background(), "87739", "tv", 2, 3)
	if !ok || intro != 0 || credits != 3387 {
		t.Fatalf("segments = %d,%d,%v; want 0,3387,true", intro, credits, ok)
	}
	if got.Get("season") != "2" || got.Get("episode") != "3" || got.Get("type") != "tv" {
		t.Fatalf("query = %v", got)
	}
}

func TestFetchGatewaySegmentsUnavailable(t *testing.T) {
	t.Setenv("MYEMBY_GATEWAY_URL", "http://127.0.0.1:1")
	if intro, credits, ok := fetchGatewaySegments(context.Background(), "157336", "movie", 0, 0); ok || intro != 0 || credits != 0 {
		t.Fatalf("unavailable gateway = %d,%d,%v; want 0,0,false", intro, credits, ok)
	}
}
