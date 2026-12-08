package app

// A picture of a banner, for looking at: the composition of a film's name over
// its backdrop is judged by eye, and this writes the eye's copy. It needs the
// real server, so it runs only when asked: MYEMBY_SHOT=<dir> go test -run Shot.

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/emby"
	"douyin/internal/meta"
	"github.com/egoist/mygo/ui"
)

// drainShots runs the app's posts and redraws for a while, so the pictures a
// page asked for (logos, marks) arrive before its picture is taken.
func drainShots(t *testing.T, a *app, tt *ui.Tester, within time.Duration) {
	t.Helper()
	stop := time.Now().Add(within)
	for time.Now().Before(stop) {
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(20 * time.Millisecond):
		}
		tt.Frame()
	}
}

// pump runs the app's posts and redraws until want says the pictures are in.
func pumpShots(t *testing.T, a *app, tt *ui.Tester, want func() bool) {
	t.Helper()
	deadline := time.Now().Add(40 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(10 * time.Millisecond):
		}
		tt.Frame()
		if want() {
			return
		}
	}
	t.Fatal("the pictures never came")
}

func shotAt(t *testing.T, tt *ui.Tester, dir, name string) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s", filepath.Join(dir, name))
}

func TestShotBanners(t *testing.T) {
	dir := os.Getenv("MYEMBY_SHOT")
	if dir == "" {
		t.Skip("MYEMBY_SHOT is not set")
	}
	path := os.Getenv("MYEMBY_SETTINGS")
	if path == "" {
		path = os.ExpandEnv(`C:\Users\Administrator\AppData\Roaming\Douyin\settings.json`)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.posted = make(chan func(), 128)
	a.mode = modeEmby
	// No disk cache: a shot is taken once, and a worker still writing when
	// the test ends would fail the temporary directory's cleanup.
	a.cacheDir = ""
	a.loadSettings(path)
	e := a.ensureEmby()

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	views, err := e.svc.Views(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var pick emby.Item
	for _, v := range views {
		if v.CollectionType != "movies" {
			continue
		}
		page, err := e.svc.Items(ctx, emby.ItemsQuery{ParentID: v.ID, Recursive: true,
			Limit: 40, IncludeTypes: []string{"Movie"}, SortBy: "DateCreated", SortOrder: "Descending"})
		if err != nil {
			continue
		}
		for _, it := range page.Items {
			if it.ImageTags["Logo"] != "" && len(it.BackdropImageTags) > 0 && it.Name != "" {
				pick = it
				break
			}
		}
		if pick.ID != "" {
			break
		}
	}
	if pick.ID == "" {
		t.Skip("no film with both a name art and a backdrop")
	}
	t.Logf("banner of %q (%s)", pick.Name, pick.Type)
	logo := e.svc.ImageURL(pick, "logo", embyArtLogoEdge)
	back := e.svc.ImageURL(pick, "backdrop", embyHeroWidth)

	// The name art, the shade plate, and the picture, loaded as a page does.
	ready := func(h float32) func() bool {
		return func() bool {
			return a.embyHeroImg(back) != nil && a.embyLogoPlate(logo, h) != nil
		}
	}
	pumpShots(t, a, ui.NewTesterWith(func(c *ui.Context) {}, 100, 100, ui.TesterOptions{}), ready(embyHeroLogoH(embyHeroH)))

	// The platform row, with the marks TMDB really holds: Disney's, CCTV-8's
	// and iQIYI's. This is the row a page draws, taken from its own drawings.
	if strip := os.Getenv("MYEMBY_SHOT_MARKS"); strip != "" {
		w := &meta.Work{Kind: meta.KindMovie, TMDB: 1, Title: "魔法秘境",
			Companies: []string{"Walt Disney Animation Studios"},
			Networks:  []string{"CCTV-8", "iQIYI"},
			Platforms: []meta.Platform{
				{Name: "CCTV-8", Logo: "https://image.tmdb.org/t/p/w300/2aXk02xBwG2Nhu4lftabfqSpwY3.png"},
				{Name: "iQIYI", Logo: "https://image.tmdb.org/t/p/w300/fNxBFqWr7eWEgNeBDvvCxsSItXx.png"},
				{Name: "Walt Disney Animation Studios", Logo: "https://image.tmdb.org/t/p/w300/tzsMJBJZINu7GHzrpYzpReWhh66.png"},
				{Name: "Netflix"},
			}}
		mk := &embyMatch{ItemID: "x", Kind: "movie", TMDB: 1, Title: w.Title, Detail: w}
		tt0 := ui.NewTesterWith(func(c *ui.Context) {
			ui.Box(c).Size(900, 120).Background(ui.RGB(12, 12, 14)).Children(func() {
				ui.Column(c).Padding(24, 0, 0, 24).Children(func() {
					a.embyPlatformRow(c, "emby-hero-platforms", emby.Item{ID: "x"}, mk, 26)
				})
			})
		}, 900, 120, ui.TesterOptions{})
		tt0.Frame()
		drainShots(t, a, tt0, 20*time.Second)
		tt0.Frame()
		shotAt(t, tt0, dir, "platforms.png")
	}

	// The detail page, whole: the picture is the page's head.
	e.detail = embyDetail{item: pick, loaded: true}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1440, 900).Background(pal.bg).Children(func() { a.embyDetailView(c) })
	}, 1440, 900, ui.TesterOptions{})
	tt.Frame()
	pumpShots(t, a, tt, ready(embyHeroLogoH(embyDetailHeroH(900))))
	drainShots(t, a, tt, 12*time.Second)
	tt.Frame()
	shotAt(t, tt, dir, "detail.png")

	// The home page: a picture, a name, and the shelves under them.
	e.home.loaded = true
	e.home.latest = []emby.Item{pick}
	e.board = embyBoard{Sections: []embyBoardSection{
		{Widgets: []embyWidget{{Kind: embyWidgetBanner, Source: "banner"}}},
		{Title: "继续观看", Widgets: []embyWidget{{Kind: embyWidgetShelf, Source: "resume", Limit: 8}}},
		{Title: "最新添加", Widgets: []embyWidget{{Kind: embyWidgetShelf, Source: "latest", Limit: 8}}},
	}}
	tt2 := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1440, 900).Background(pal.bg).Children(func() { a.embyHomeView(c) })
	}, 1440, 900, ui.TesterOptions{})
	tt2.Frame()
	pumpShots(t, a, tt2, func() bool { return len(e.hero.slides) > 0 && a.embyHeroImg(back) != nil })
	tt2.Frame()
	shotAt(t, tt2, dir, "home.png")

	// 发现, with the library's own shelves above the anime feeds.
	a.embyLoadDiscoverLibs()
	tt3 := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1440, 1400).Background(pal.bg).Children(func() { a.embyDiscoverView(c) })
	}, 1440, 1400, ui.TesterOptions{})
	tt3.Frame()
	pumpShots(t, a, tt3, func() bool {
		s := e.embyLibShelfOf("lib-latest")
		return s != nil && s.loaded && len(s.items) > 0
	})
	tt3.Frame()
	shotAt(t, tt3, dir, "discover.png")
}

// TestShotOffline draws the same pages from two files on disk, for when the
// server cannot be reached: MYEMBY_SHOT_SRC names a folder holding backdrop.jpg
// and logo.png.
func TestShotOffline(t *testing.T) {
	dir, src := os.Getenv("MYEMBY_SHOT"), os.Getenv("MYEMBY_SHOT_SRC")
	if dir == "" || src == "" {
		t.Skip("MYEMBY_SHOT and MYEMBY_SHOT_SRC are not set")
	}
	backdrop, err := os.ReadFile(filepath.Join(src, "backdrop.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	logo, err := os.ReadFile(filepath.Join(src, "logo.png"))
	if err != nil {
		t.Fatal(err)
	}
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 128)
	a.mode = modeEmby
	it := film()
	it.Name = "名侦探柯南：独眼的残像"
	it.Overview = "雪山上的天文台，一场关于独眼的谜案。"
	it.ProductionYear = 2025
	it.CommunityRating = 7.2
	it.Studios = []emby.Studio{{Name: "Netflix"}, {Name: "爱奇艺"}}
	a.embyCfg = e.cfg
	backURL := e.svc.ImageURL(it, "backdrop", embyHeroWidth)
	logoURL := e.svc.ImageURL(it, "logo", embyArtLogoEdge)
	if b, derr := ui.DecodeBitmap(backdrop); derr == nil {
		e.img.m["@hero:"+backURL] = &picture{bmp: b}
	}
	e.img.m["@hero:"+logoURL] = &picture{bmp: ui.NewBitmap(logoPlateImage(logo, int(embyHeroLogoH(embyDetailHeroH(900))+0.5), pal.dark))}
	e.logo.m = map[string]*ui.Bitmap{}
	for _, h := range []float32{embyHeroLogoH(embyDetailHeroH(900)), embyHeroLogoH(embyHomeHeroH(1440))} {
		if plate := logoPlateImage(logo, int(h+0.5), pal.dark); plate != nil {
			e.logo.m[fmt.Sprintf("%s@%d", logoURL, int(h+0.5))] = ui.NewBitmap(plate)
		}
	}
	e.mt = nil

	e.detail = embyDetail{item: it, loaded: true}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1440, 900).Background(pal.bg).Children(func() { a.embyDetailView(c) })
	}, 1440, 900, ui.TesterOptions{})
	tt.Frame()
	shotAt(t, tt, dir, "offline-detail.png")

	e.home.loaded = true
	e.home.latest = []emby.Item{it}
	e.board = embyBoard{Sections: []embyBoardSection{
		{Widgets: []embyWidget{{Kind: embyWidgetBanner, Source: "banner"}}},
		{Title: "最新添加", Widgets: []embyWidget{{Kind: embyWidgetShelf, Source: "latest", Limit: 8}}},
	}}
	tt2 := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1440, 760).Background(pal.bg).Children(func() { a.embyHomeView(c) })
	}, 1440, 760, ui.TesterOptions{})
	tt2.Frame()
	shotAt(t, tt2, dir, "offline-home.png")
}
