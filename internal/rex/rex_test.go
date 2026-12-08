package rex

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// feed is a server of the four feeds' shapes, served from one switch so a
// test can say which of them answers, and with what.
func feed(t *testing.T, routes map[string]string) (*Client, *[]string) {
	t.Helper()
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		asked = append(asked, name)
		body, ok := routes[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return New(Config{Base: srv.URL + "/", Client: srv.Client()}), &asked
}

const dailyFeed = `{
  "星期一": [
    {"bangumi_name": "甲", "tmdb_info": {"id": 11, "type": "tmdb", "title": "甲动画", "posterPath": "/a.jpg", "rating": 8.1, "mediaType": "tv", "releaseDate": "2026-10-01"}},
    {"bangumi_name": "乙没匹配"}
  ],
  "星期二": [{"bangumi_name": "丙", "tmdb_info": {"id": 12, "title": "丙动画", "mediaType": "tv"}}]
}`

const listFeed = `[
  {"bangumi_name": "顶一", "bangumi_rank": 1, "tmdb_info": {"id": 21, "title": "顶一动画", "posterPath": "/b.jpg", "mediaType": "tv", "rating": 9.2, "genreTitle": "Animation", "releaseDate": "2025-04-06"}},
  {"bangumi_name": "顶二", "bangumi_rank": 2}
]`

func TestDailyFlattensAndFallsBackToTheFeedName(t *testing.T) {
	c, _ := feed(t, map[string]string{"latest.json": dailyFeed})
	items, err := c.Daily(context.Background(), "星期一")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("%d items", len(items))
	}
	if items[0].Title != "甲动画" || items[0].ID != 11 || items[0].Rating != 8.1 {
		t.Fatalf("the matched one is %+v", items[0])
	}
	if items[0].Year() != 2026 || !items[0].IsSeries() {
		t.Fatalf("year %d series %v", items[0].Year(), items[0].IsSeries())
	}
	if items[1].Title != "乙没匹配" {
		t.Fatalf("the unmatched one is %q, want the feed's own name", items[1].Title)
	}
}

func TestDailyFallsBackThroughTheArchive(t *testing.T) {
	// 今天 is not in latest.json, which the feed does serve: the archive of
	// some day back has it, as bangumi.js tries the last week's files.
	routes := map[string]string{
		"latest.json": `{"星期一": []}`,
	}
	routes["bangumi_enriched_"+time.Now().Format("20060102")+".json"] = dailyFeed
	c, asked := feed(t, routes)
	items, err := c.Daily(context.Background(), "星期二")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Title != "丙动画" {
		t.Fatalf("the archive gave %+v", items)
	}
	if len(*asked) < 2 {
		t.Fatalf("asked only %v", *asked)
	}
}

func TestDailySaysNothingRatherThanFailing(t *testing.T) {
	c, _ := feed(t, map[string]string{"latest.json": `{"星期一": []}`})
	items, err := c.Daily(context.Background(), "星期日")
	if err != nil {
		t.Fatalf("a day with nothing failed: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("got %d items for an empty day", len(items))
	}
	// Every feed missing is still not an error at the page: it shows nothing.
	c2, _ := feed(t, nil)
	if items, err := c2.Daily(context.Background(), "星期日"); err != nil || len(items) != 0 {
		t.Fatalf("no feeds at all: %v %d", err, len(items))
	}
}

func TestListReadsRankAndTheFeedsName(t *testing.T) {
	c, _ := feed(t, map[string]string{"latest_bangumi_rank.json": listFeed})
	items, err := c.Load(context.Background(), Modules()[2], "")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("%d items", len(items))
	}
	if items[0].Rank != 1 || items[0].Title != "顶一动画" || items[0].Genres != "Animation" {
		t.Fatalf("first is %+v", items[0])
	}
	if items[1].Title != "顶二" || items[1].Rank != 2 {
		t.Fatalf("second is %+v", items[1])
	}
}

func TestPicturesComeFromPaths(t *testing.T) {
	c := New(Config{})
	it := Item{PosterPath: "/x.jpg", BackdropPath: "/y.jpg"}
	if got, want := c.Poster(it, 342), "https://image.tmdb.org/t/p/w342/x.jpg"; got != want {
		t.Fatalf("poster %q, want %q", got, want)
	}
	if got := c.Backdrop(Item{}, 780); got != "" {
		t.Fatalf("no backdrop gave %q", got)
	}
}

// TestCachedForAsLongAsTheModuleSays: the page switches days back and forth,
// and a module that declares a lifetime is not fetched again within it.
func TestCachedForAsLongAsTheModuleSays(t *testing.T) {
	c, asked := feed(t, map[string]string{"latest_bangumi_trending.json": listFeed})
	m := Modules()[1] // 近期注目, 30 分钟
	for i := 0; i < 3; i++ {
		if _, err := c.Load(context.Background(), m, ""); err != nil {
			t.Fatal(err)
		}
	}
	if len(*asked) != 1 {
		t.Fatalf("fetched %v", *asked)
	}
	c.Forget()
	if _, err := c.Load(context.Background(), m, ""); err != nil {
		t.Fatal(err)
	}
	if len(*asked) != 2 {
		t.Fatalf("after Forget fetched %v", *asked)
	}
	// A parameter is part of the key: another day is another answer.
	c2, asked2 := feed(t, map[string]string{"latest.json": dailyFeed})
	if _, err := c2.Load(context.Background(), Modules()[0], "星期一"); err != nil {
		t.Fatal(err)
	}
	if _, err := c2.Load(context.Background(), Modules()[0], "星期二"); err != nil {
		t.Fatal(err)
	}
	if len(*asked2) != 2 {
		t.Fatalf("two days fetched %v", *asked2)
	}
}

func TestModulesDeclareTheirShape(t *testing.T) {
	mods := Modules()
	if len(mods) != 8 {
		t.Fatalf("%d modules", len(mods))
	}
	seen := map[string]bool{}
	for _, m := range mods {
		if m.ID == "" || m.Title == "" || m.Cache <= 0 || m.load == nil {
			t.Fatalf("module %+v is incomplete", m)
		}
		if seen[m.ID] {
			t.Fatalf("duplicate id %q", m.ID)
		}
		seen[m.ID] = true
	}
	if p := mods[0].Param; p == nil || len(p.Options) != 8 || p.Options[0].Value != "今天" {
		t.Fatalf("每日播出's 星期 is %+v", p)
	}
	if p := mods[4].Param; p == nil || len(p.Options) != 4 {
		t.Fatalf("分类 is %+v", p)
	}
}
