package danmu

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMatchFileTellsTheSourceWhatItNeedsAndFallsBackToASearch(t *testing.T) {
	var matchBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/api/v2/match":
			json.Unmarshal(data, &matchBody)
			w.Write([]byte(`{"isMatched":false,"matches":[]}`))
		case "/api/v2/search/episodes":
			w.Write([]byte(`{"animes":[{"animeId":7,"animeTitle":"庆余年","episodes":[{"episodeId":11,"episodeTitle":"第三集"}]}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	c := New(Config{Sources: []string{srv.URL}})
	m, ok, err := c.MatchFile(context.Background(), MatchOptions{
		FileName: "庆余年 S02E03 2160p WEB-DL.mkv",
		Size:     4 << 30, Duration: 45 * time.Minute, Convert: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !ok || m.EpisodeID != 11 {
		t.Fatalf("matched %+v ok=%v, want the episode the search found", m, ok)
	}
	if matchBody["matchMode"] != "fileNameOnly" {
		t.Fatalf("the match call sent %v", matchBody)
	}
	if matchBody["chConvert"] != float64(1) {
		t.Fatalf("conversion was not asked for: %v", matchBody)
	}
	if matchBody["videoDuration"] != float64(2700) {
		t.Fatalf("duration was not sent: %v", matchBody)
	}
}

func TestEpisodeKeywordCutsTheReleaseTags(t *testing.T) {
	cases := map[string]string{
		"庆余年 S02E03 2160p WEB-DL.mkv":        "庆余年 S02E03",
		"葬送的芙莉莲 S01E05.1080p.BluRay.x265":   "葬送的芙莉莲 S01E05",
		"隐剑鬼爪.2004.1080p.BluRay.x265-FGT.mkv": "隐剑鬼爪 2004",
	}
	for in, want := range cases {
		if got := EpisodeKeyword(in); got != want {
			t.Fatalf("%q gave %q, want %q", in, got, want)
		}
	}
}

func TestAnEmptyNameIsNotSent(t *testing.T) {
	c := New(Config{Sources: []string{"https://x"}})
	if _, ok, err := c.MatchFile(context.Background(), MatchOptions{}); ok || err == nil {
		t.Fatal("an empty name must fail before any call")
	}
	if _, ok, err := c.MatchFile(context.Background(), MatchOptions{FileName: "  "}); ok || err == nil {
		t.Fatal("a blank name must fail before any call")
	}
}

func TestANormalizedSourceKeepsItsPath(t *testing.T) {
	// A self-hosted server keeps its token in the path, which must survive.
	got := NormalizeBase("dm.example.cc.cd/654321")
	if !strings.HasPrefix(got, "https://") || !strings.HasSuffix(got, "/654321") {
		t.Fatalf("normalised to %q", got)
	}
}
