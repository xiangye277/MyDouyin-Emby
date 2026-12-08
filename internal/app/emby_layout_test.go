package app

import (
	"strings"
	"testing"

	"douyin/internal/emby"
	"github.com/egoist/mygo/ui"
)

// seedHero puts a plain picture in the banner cache, so a test measures the
// page rather than the server.
func seedHero(a *app, e *embyApp, it emby.Item) string {
	url := e.svc.ImageURL(it, "backdrop", embyHeroWidth)
	e.img.m["@hero:"+url] = whiteBar(1600, 900)
	return url
}

// TestTheFrontPageIsAPictureAndAName: the home page's banner carries the film's
// name and nothing else — no synopsis, no run time, no score. What the page
// says about a film it says under its picture, on the film's own page.
func TestTheFrontPageIsAPictureAndAName(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 16)
	it := film()
	e.home.loaded = true
	e.home.latest = []emby.Item{it}
	// A board of the picture alone: a shelf under it says the year, and the
	// year under the picture is not over it.
	e.board = embyBoard{Sections: []embyBoardSection{{Widgets: []embyWidget{
		{Kind: embyWidgetBanner, Source: "banner"},
	}}}}
	seedHero(a, e, it)
	logoURL := e.svc.ImageURL(it, "logo", embyArtLogoEdge)
	seedPlate(e, logoURL, embyHeroLogoH(embyHomeHeroH(1280)), ui.NewBitmap(logoPlateImage(pngOf(t, redBarImage(300, 100)), int(embyHeroLogoH(embyHomeHeroH(1280))+0.5), pal.dark)))

	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1280, 900).Background(ui.RGB(0, 0, 0)).Children(func() { a.embyHomeView(c) })
	}, 1280, 900, ui.TesterOptions{})
	tt.Frame()

	texts := tt.Texts()
	for _, unwanted := range []string{
		it.Overview, // the synopsis
		"2004",      // the year, which is a fact about the film
		"4K",        // the badge row of its file
	} {
		if hasAmong(texts, unwanted) {
			t.Errorf("the front page says %q over the picture: %q", unwanted, texts)
		}
	}
	if !hasAmong(texts, it.Name) {
		t.Errorf("the front page does not name the film: %q", texts)
	}
}

// TestThePagesHeadRunsToTheWindowsEdge: a page's picture starts at the very
// top of the page's body and spans its width. A banner inset by a margin is a
// card of a picture, and a backdrop is the picture.
func TestThePagesHeadRunsToTheWindowsEdge(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 16)
	a.mode = modeEmby
	it := film()
	seedHero(a, e, it)
	e.detail = embyDetail{item: it, loaded: true}

	w, h := 1200, 800
	third := int(float32(h) * 0.3)
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(float32(w), float32(h)).Background(ui.RGB(0, 0, 0)).Children(func() { a.embyDetailView(c) })
	}, w, h, ui.TesterOptions{})
	tt.Frame()
	img := tt.Image()
	// The seeded picture is white: the page's own ground is black. The top
	// row must be picture on both sides, and down the middle.
	// The seeded picture is white and the page's ground is black; the shades
	// over it darken it, so "the picture" is "not the page's ground".
	grey := func(x, y int) int {
		r, _, _, _ := img.At(x, y).RGBA()
		return int(r >> 8)
	}
	for _, x := range []int{1, w / 2, w - 2} {
		if grey(x, 1) < 40 {
			t.Fatalf("the page's top edge is not the picture at x=%d (%d)", x, grey(x, 1))
		}
	}
	if grey(4, third) < 40 {
		t.Errorf("the picture stops before a third of the window (%d)", grey(4, third))
	}
	if grey(4, 2) < 40 || grey(4, third/2) < 40 {
		t.Errorf("the picture does not start at the very top (%d, %d)", grey(4, 2), grey(4, third/2))
	}
}

// TestAPlatformIsAMarkNotAWord: where a film plays is drawn as the platform's
// own mark — Rex's drawing where the table has one, a wordmark in the
// platform's colour where it does not.
func TestAPlatformIsAMarkNotAWord(t *testing.T) {
	a, _ := signedInEmby(t)
	a.posted = make(chan func(), 8)
	it := film()
	it.Studios = []emby.Studio{{Name: "Netflix"}, {Name: "爱奇艺"}}
	m := &embyMatch{ItemID: "i1", Kind: "movie", TMDB: 1, Title: it.Name}

	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(700, 120).Background(ui.RGB(0, 0, 0)).Children(func() {
			a.embyPlatformRow(c, "emby-hero-platforms", it, m, 20)
		})
	}, 700, 120, ui.TesterOptions{})
	tt.Frame()
	// Netflix's mark is a drawing in the Rex table, so it draws as an image
	// with its name for the reader; 爱奇艺 has no drawing and is set in its
	// own green.
	if !tt.HasText("爱奇艺") {
		t.Errorf("the Chinese platform shows no wordmark: %q", tt.Texts())
	}
	// The marks are found by the names the server and TMDB write, whatever
	// case and whatever holding company they are written as.
	for _, name := range []string{"Netflix", "netflix international pictures", "iQIYI", "腾讯视频"} {
		if _, ok := embyPlatformOf(name); !ok {
			t.Errorf("%q is not read as a platform", name)
		}
	}
	if len(embyPlatformsOf(emby.Item{Studios: []emby.Studio{{Name: "Netflix"}, {Name: "Netflix"}}}, nil)) != 1 {
		t.Error("a platform named twice is drawn twice")
	}
}

// TestDiscoverShowsTheLibraryNotOnlyAnime: 发现 opens with this library's own
// films and series, and the anime feeds come after, under a head that says what
// they are.
func TestDiscoverShowsTheLibraryNotOnlyAnime(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 32)
	a.mode = modeEmby
	e.disc.lib = map[string]*embyLibShelf{}
	for _, spec := range embyLibShelves() {
		e.disc.lib[spec.ID] = &embyLibShelf{loaded: true, items: []emby.Item{film()}}
	}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1280, 1600).Background(ui.RGB(0, 0, 0)).Children(func() { a.embyDiscoverView(c) })
	}, 1280, 1600, ui.TesterOptions{})
	tt.Frame()

	texts := tt.Texts()
	for _, want := range []string{"最新添加", "高分佳作", "动漫订阅"} {
		if !hasAmong(texts, want) {
			t.Errorf("发现 does not show %q: %q", want, texts)
		}
	}
	// The anime head comes after the library's shelves, not before them.
	at := func(s string) int {
		for i, x := range texts {
			if strings.Contains(x, s) {
				return i
			}
		}
		return -1
	}
	if at("动漫订阅") < at("最新添加") {
		t.Error("the anime feeds are drawn before the library's own shelves")
	}
}
