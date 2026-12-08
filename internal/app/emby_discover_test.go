package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"douyin/internal/rex"
	"github.com/egoist/mygo/ui"
)

// rexFeed is the modules' data, served as the feed serves it: a schedule by
// weekday, and three lists.
func rexFeed(t *testing.T) *rex.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		name := strings.TrimPrefix(r.URL.Path, "/")
		switch name {
		case "latest.json":
			fmt.Fprint(w, `{"星期一":[{"bangumi_name":"甲","tmdb_info":{"id":1,"title":"模块里的甲","posterPath":"/a.jpg","mediaType":"tv","rating":8.6,"releaseDate":"2026-10-01"}}],
				"星期二":[],"星期三":[],"星期四":[],"星期五":[],"星期六":[],"星期日":[]}`)
		default:
			fmt.Fprint(w, `[{"bangumi_name":"乙","bangumi_rank":3,"tmdb_info":{"id":2,"title":"模块里的乙","posterPath":"/b.jpg","mediaType":"movie","rating":7.9,"releaseDate":"2024-05-01"}}]`)
		}
	}))
	t.Cleanup(srv.Close)
	return rex.New(rex.Config{Base: srv.URL + "/", Client: srv.Client()})
}

// TestEmbyDiscoverListsTheModules: 发现 is the Rex modules, each a shelf with
// what it loaded, and the page says where the data comes from.
func TestEmbyDiscoverListsTheModules(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 64) // the modules answer on their own goroutines
	a.rexC = rexFeed(t)
	p := stub("推荐", 1)
	a.pages = []*page{p}
	a.mode = modeEmby

	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1280, 800).Children(func() { a.embyDiscoverView(c) })
	}, 1280, 800, ui.TesterOptions{})
	tt.Frame()
	waitUntil(t, a, tt, "the modules to load", func() bool {
		return e.disc.shelves != nil && allShelvesLoaded(e)
	})
	tt.Frame()
	for _, want := range []string{"发现", "每日播出", "近期注目", "排行榜", "年度新番", "分类"} {
		if !tt.HasText(want) {
			t.Errorf("%q is not on 发现", want)
		}
	}
	if !tt.HasText("模块里的甲") && !tt.HasText("模块里的乙") {
		t.Fatalf("no module card: %v", e.disc.shelves)
	}
	if !tt.HasText("模块数据来自 Rex 的公开订阅；海报为 TMDB 图片。播放由你的 Emby 服务器提供。") {
		t.Error("the page does not say where the data comes from")
	}
	// A module that failed leaves its own shelf empty, not the page.
	if s := e.disc.shelves["daily"]; s == nil || !s.loaded {
		t.Fatalf("每日播出 did not load: %+v", s)
	}
}

func allShelvesLoaded(e *embyApp) bool {
	for _, m := range rex.Modules() {
		s := e.disc.shelves[m.ID]
		if s == nil || !s.loaded {
			return false
		}
	}
	return true
}

// TestEmbySameTitleIsOneFilm: the library's name for a film and the module's
// have to be recognized as one, or 发现 would never open what it lists.
func TestEmbySameTitleIsOneFilm(t *testing.T) {
	same := [][2]string{
		{"沙丘", "沙丘"},
		{"沙丘", "沙丘 2021"},
		{"Spider-Man: No Way Home", "Spider Man No Way Home"},
		{"蜘蛛侠：崭新之日", "蜘蛛侠 : 崭新之日"},
		{"进击的巨人 (2013)", "进击的巨人"},
	}
	for _, c := range same {
		if !embySameTitle(c[0], c[1]) {
			t.Errorf("%q and %q are one film", c[0], c[1])
		}
	}
	different := [][2]string{
		{"沙丘", "沙丘2"},
		{"蜘蛛侠：崭新之日", "蜘蛛侠：纵横宇宙"},
		{"进击的巨人", "进击的巨人 最终季"},
	}
	for _, c := range different {
		if embySameTitle(c[0], c[1]) {
			t.Errorf("%q and %q are another film", c[0], c[1])
		}
	}
}
