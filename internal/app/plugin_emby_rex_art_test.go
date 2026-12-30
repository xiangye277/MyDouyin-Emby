package app

import (
	"errors"
	"image"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func rexArtTestBitmap(w, h int) *ui.Bitmap {
	return ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, w, h)))
}

// This reproduces the rendering defect without alleging that sweep evicts a
// picture used in the current frame: a pending/failed cache entry is enough.
func TestEmbyRexTitleStableAcrossCacheChurn(t *testing.T) {
	a := &app{}
	p := &pluginApp{id: "emby", img: newImages(nil, nil)}
	card := plugin.CatalogCard{ID: "work", Title: "测试作品", TitleLogoURL: "logo"}
	p.img.m["logo"] = &picture{url: "logo", loading: true}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(600).Children(func() {
			a.embyRexTitleMark(c, p, "title", card, 560, 76, 38)
			rawText(c, "after-title")
		})
	}, 600, 300)
	defer p.img.clear()
	tt.Frame()
	before, ok := tt.Find("after-title")
	if !ok || !tt.HasText(card.Title) {
		t.Fatal("pending first image must show a readable title")
	}
	p.img.m["logo"] = &picture{url: "logo", bmp: rexArtTestBitmap(400, 100)}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleImage, card.Title); !ok {
		t.Fatal("loaded title image was not displayed")
	}
	if after, _ := tt.Find("after-title"); after != before {
		t.Errorf("image arrival moved the title slot: before=%v after=%v", before, after)
	}
	p.img.clear()
	p.img.m["logo"] = &picture{url: "logo", loading: true}
	for range 4 {
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleImage, card.Title); !ok {
			t.Fatal("same-source cache miss replaced the successful logo with text")
		}
		if after, _ := tt.Find("after-title"); after != before {
			t.Fatal("cache miss changed the title slot height")
		}
	}
	p.img.m["logo"] = &picture{url: "logo", failed: true}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleImage, card.Title); !ok {
		t.Fatal("retry failure replaced a successful same-source title image")
	}
	card.TitleLogoURL = "renewed-logo"
	p.img.m[card.TitleLogoURL] = &picture{url: card.TitleLogoURL, failed: true}
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleImage, card.Title); ok || !tt.HasText(card.Title) {
		t.Fatal("changed source reused artwork from the old URL")
	}
}

func TestEmbyRexTitleAsyncLoadFailureAndRenewedSource(t *testing.T) {
	a := &app{}
	posted := make(chan func(), 4)
	var fetches atomic.Int32
	im := newImages(func(string) ([]byte, error) {
		if fetches.Add(1) == 1 {
			return pngBytes(400, 100), nil
		}
		return nil, errors.New("image HTTP 404")
	}, func(fn func()) { posted <- fn })
	defer im.clear()
	p := &pluginApp{id: "emby", img: im}
	card := plugin.CatalogCard{ID: "work", Title: "异步标题", TitleLogoURL: "https://fixture.invalid/logo?signature=one"}
	tt := ui.NewTester(func(c *ui.Context) {
		a.embyRexTitleMark(c, p, "title", card, 400, 76, 38)
	}, 500, 200)
	tt.Frame()
	if !tt.HasText(card.Title) {
		t.Fatal("first request must show text before its callback")
	}
	(<-posted)()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleImage, card.Title); !ok {
		t.Fatal("successful asynchronous artwork was not shown")
	}
	im.clear()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleImage, card.Title); !ok {
		t.Fatal("clearing the shared cache flashed fallback text")
	}
	(<-posted)()
	for range 5 {
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleImage, card.Title); !ok {
			t.Fatal("failed reload flashed fallback text")
		}
	}
	if fetches.Load() != 2 {
		t.Fatal("failed artwork was fetched on every frame")
	}
	card.TitleLogoURL = "https://fixture.invalid/logo?signature=two"
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleImage, card.Title); ok || !tt.HasText(card.Title) {
		t.Fatal("renewed source must not borrow a bitmap from the old URL")
	}
	(<-posted)()
	tt.Frame()
	if fetches.Load() != 3 || !tt.HasText(card.Title) {
		t.Fatal("new failed source lost its readable fallback or retried unboundedly")
	}
}

func TestEmbyRexArtworkIdentityAndElementLifetime(t *testing.T) {
	im := newImages(nil, nil)
	defer im.clear()
	p := &pluginApp{id: "emby", img: im}
	card := plugin.CatalogCard{ID: "work", WorkID: "series", ContentKind: "series"}
	state := &embyRexArtState{}
	ready := func() {
		im.m["source"] = &picture{url: "source", bmp: rexArtTestBitmap(400, 100)}
		if state.bitmap(p, card, []string{"source"}, false) == nil {
			t.Fatal("valid title artwork was not retained")
		}
		im.m["source"] = &picture{url: "source", loading: true}
	}
	ready()
	card.ID = "other-work"
	if state.bitmap(p, card, []string{"source"}, false) != nil {
		t.Fatal("different work inherited a retained bitmap")
	}
	ready()
	p.rexAccountGen++
	if state.bitmap(p, card, []string{"source"}, false) != nil {
		t.Fatal("different account inherited a retained bitmap")
	}
	ready()
	p = &pluginApp{id: "emby", img: im, rexAccountGen: p.rexAccountGen}
	if state.bitmap(p, card, []string{"source"}, false) != nil {
		t.Fatal("different plugin owner inherited a retained bitmap")
	}
	ready()
	if state.bitmap(p, card, nil, false) != nil || state.bmp != nil || state.source != "" {
		t.Fatal("withdrawn source retained old artwork")
	}
	visible := true
	var owned *embyRexArtState
	tt := ui.NewTester(func(c *ui.Context) {
		if visible {
			host := ui.Box(c.Key("art-owner"))
			owned = ui.Local(host, "art", func() embyRexArtState { return embyRexArtState{} })
			im.m["source"] = &picture{url: "source", bmp: rexArtTestBitmap(400, 100)}
			owned.bitmap(p, card, []string{"source"}, false)
		}
	}, 400, 200)
	tt.Frame()
	if owned == nil || owned.bmp == nil {
		t.Fatal("element did not own its successful artwork")
	}
	visible = false
	tt.Frame()
	if owned.bmp != nil || owned.source != "" || owned.identity.owner != nil {
		t.Fatal("removed element kept its artwork or plugin owner alive")
	}
}

func TestEmbyRexBackdropRequiresDecodedLandscape(t *testing.T) {
	for _, test := range []struct {
		name      string
		card      plugin.CatalogCard
		backdrops []plugin.GalleryImage
		pictures  map[string][2]int
		want      string
	}{
		{name: "no sources"},
		{name: "portrait poster", card: plugin.CatalogCard{PosterURL: "poster"}, pictures: map[string][2]int{"poster": {200, 300}}},
		{name: "square poster", card: plugin.CatalogCard{PosterURL: "poster"}, pictures: map[string][2]int{"poster": {300, 300}}},
		{name: "misleading aspect", card: plugin.CatalogCard{PosterURL: "poster", CoverAspect: "16:9", Width: 1600, Height: 900}, pictures: map[string][2]int{"poster": {200, 300}}},
		{name: "mislabelled backdrop", card: plugin.CatalogCard{BackdropURL: "wrong", PosterURL: "poster"}, pictures: map[string][2]int{"wrong": {200, 300}, "poster": {200, 300}}},
		{name: "pending backdrop portrait poster", card: plugin.CatalogCard{BackdropURL: "pending", PosterURL: "poster"}, pictures: map[string][2]int{"pending": {}, "poster": {200, 300}}},
		{name: "real backdrop", card: plugin.CatalogCard{BackdropURL: "scene", PosterURL: "poster"}, pictures: map[string][2]int{"scene": {400, 225}, "poster": {200, 300}}, want: "scene"},
		{name: "detail backdrops", card: plugin.CatalogCard{BackdropURL: "wrong", PosterURL: "poster"}, backdrops: []plugin.GalleryImage{{URL: "wrong"}, {URL: " scene "}, {URL: "scene"}}, pictures: map[string][2]int{"wrong": {200, 300}, "scene": {400, 225}, "poster": {200, 300}}, want: "scene"},
		{name: "verified landscape poster", card: plugin.CatalogCard{PosterURL: "wide"}, pictures: map[string][2]int{"wide": {400, 225}}, want: "wide"},
	} {
		t.Run(test.name, func(t *testing.T) {
			im := newImages(nil, nil)
			defer im.clear()
			for source, size := range test.pictures {
				pic := &picture{url: source, loading: true}
				if size[0] > 0 && size[1] > 0 {
					pic.bmp, pic.loading = rexArtTestBitmap(size[0], size[1]), false
				}
				im.m[source] = pic
			}
			p, a := &pluginApp{id: "emby", img: im}, &app{}
			var got *ui.Bitmap
			tt := ui.NewTester(func(c *ui.Context) {
				got = a.embyRexBackdropBitmap(c, p, "background", test.card, test.backdrops)
			}, 400, 225)
			tt.Frame()
			if test.want == "" && got != nil || test.want != "" && got != im.m[test.want].bmp {
				t.Fatalf("background selected invalid or lower-priority artwork; want=%q", test.want)
			}
		})
	}
}

func TestEmbyRexBackdropKeepsPreferredSourceThroughCacheMiss(t *testing.T) {
	im := newImages(nil, nil)
	defer im.clear()
	p, a := &pluginApp{id: "emby", img: im}, &app{}
	card := plugin.CatalogCard{ID: "work", BackdropURL: "scene", PosterURL: "wide"}
	wide, scene := rexArtTestBitmap(400, 225), rexArtTestBitmap(640, 360)
	im.m["scene"] = &picture{url: "scene", loading: true}
	im.m["wide"] = &picture{url: "wide", bmp: wide}
	var got *ui.Bitmap
	tt := ui.NewTester(func(c *ui.Context) {
		got = a.embyRexBackdropBitmap(c, p, "background", card, nil)
	}, 400, 225)
	tt.Frame()
	if got != wide {
		t.Fatal("verified landscape fallback did not show while backdrop loads")
	}
	im.m["scene"] = &picture{url: "scene", bmp: scene}
	tt.Frame()
	if got != scene {
		t.Fatal("real backdrop did not replace the landscape fallback")
	}
	im.m["scene"] = &picture{url: "scene", loading: true}
	tt.Frame()
	if got != scene {
		t.Fatal("cache miss switched preferred backdrop back to the poster")
	}
	card.BackdropURL = ""
	tt.Frame()
	if got != wide {
		t.Fatal("withdrawn backdrop was retained rather than a current source")
	}
	card.PosterURL = ""
	tt.Frame()
	if got != nil {
		t.Fatal("no current source must produce a neutral background")
	}
}

func TestEmbyRexImagesSweepKeepsCurrentFrameArtwork(t *testing.T) {
	im := newImages(nil, nil)
	defer im.clear()
	bmp := rexArtTestBitmap(400, 100)
	im.keep, im.budget = 1, 1
	im.m["logo"] = &picture{url: "logo", bmp: bmp, bytes: 400 * 100 * 4}
	im.bytes = 400 * 100 * 4
	for range 8 {
		if im.getSized("logo", wideCoverEdge) != bmp {
			t.Fatal("visible artwork changed before sweep")
		}
		im.sweep()
		if im.m["logo"] == nil {
			t.Fatal("sweep evicted artwork used in its current frame")
		}
	}
	im.sweep() // A genuinely unvisited frame may evict it under pressure.
	if im.m["logo"] != nil || im.bytes != 0 {
		t.Fatal("stale artwork did not remain bounded by the shared cache")
	}
}
