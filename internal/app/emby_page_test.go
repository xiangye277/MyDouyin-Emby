package app

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"douyin/internal/emby"
	"github.com/egoist/mygo/ui"
)

// redBar is a bitmap holding an opaque red bar on transparent ground, which
// stands in for a film's logotype.
func redBar(w, h int) *picture {
	return &picture{bmp: ui.NewBitmap(redBarImage(w, h))}
}

func redBarImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := h / 3; y < h*2/3; y++ {
		for x := w / 8; x < w*7/8; x++ {
			img.Set(x, y, color.RGBA{230, 30, 30, 255})
		}
	}
	return img
}

// film is a library item with the pictures and the file a page draws from.
func film() emby.Item {
	return emby.Item{
		ID: "i1", Name: "隐剑鬼爪", Type: "Movie", ProductionYear: 2004,
		Overview:          "德川幕府末期，一名剑客的故事。",
		ImageTags:         map[string]string{"Primary": "p", "Logo": "l"},
		BackdropImageTags: []string{"b"},
		Path:              "/media/visual_189fast/movie/爱情片/隐剑鬼爪 (2004)/隐剑鬼爪.2004.strm",
		MediaSources: []emby.MediaSource{{
			Container: "matroska", Bitrate: 24980000,
			MediaStreams: []emby.MediaStream{
				{Type: "Video", Codec: "hevc", Width: 3840, Height: 2160, VideoRangeType: "HDR10"},
				{Type: "Audio", Codec: "dts", Profile: "DTS-HD MA", Channels: 6},
			},
		}},
	}
}

// TestEmbyHeroIsTheWayIn: the slideshow has no buttons over the picture; the
// picture itself opens the film's page.
func TestEmbyHeroIsTheWayIn(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 16)
	e.home.loaded = true
	e.home.latest = []emby.Item{film()}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1280, 900).Children(func() { a.embyHomeView(c) })
	}, 1280, 900, ui.TesterOptions{})
	tt.Frame()
	if tt.HasText("播放") || tt.HasText("详情") {
		t.Fatalf("the slideshow still carries buttons: %q", tt.Texts())
	}
	if err := tt.Click("隐剑鬼爪"); err != nil {
		t.Fatalf("the picture is not clickable: %v", err)
	}
	tt.Frame()
	if len(e.stack) != 1 || e.stack[0].kind != embyPageDetail {
		t.Fatalf("a click on the picture opened %+v", e.stack)
	}
}

// seedPlate puts a made plate in the cache a page reads, so a banner test does
// not need the server the art came from.
func seedPlate(e *embyApp, url string, h float32, bmp *ui.Bitmap) {
	if e.logo.m == nil {
		e.logo.m = map[string]*ui.Bitmap{}
	}
	e.logo.m[fmt.Sprintf("%s@%d", url, int(h+0.5))] = bmp
}

// whiteBar is a picture with no features, so what a test measures on it is what
// the page drew over it.
func whiteBar(w, h int) *picture {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	return &picture{bmp: ui.NewBitmap(img)}
}

// pngOf encodes a picture, for the plate maker, which reads bytes.
func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestTheNameCarriesItsOwnShade: the plate is the art and its shade at once.
// The shade is the art's own shape, so it is strongest where the art is and
// gone at the plate's edge — a layer would end at the edge of its box.
func TestTheNameCarriesItsOwnShade(t *testing.T) {
	h := 100
	plate := logoPlateImage(pngOf(t, redBarImage(300, 100)), h, pal.dark)
	if plate == nil {
		t.Fatal("no plate was made")
	}
	b := plate.Bounds()
	left := int(float32(h)*embyLogoHalfX + 0.5)
	top := int(float32(h)*embyLogoHalfT + 0.5)
	if b.Dx() != 300+2*left {
		t.Errorf("the plate is %d wide, want the art plus the shade's room (%d)", b.Dx(), 300+2*left)
	}
	if b.Dy() != h+top+int(float32(h)*embyLogoHalfB+0.5) {
		t.Errorf("the plate is %d tall, want the art plus the shade's room", b.Dy())
	}
	// Where the art's own ink starts: the fixture's bar is the middle third
	// of its canvas, and the shade is the ink's shape, so it begins there.
	inkTop := -1
	for y := top; y < top+h; y++ {
		if _, _, _, a := plate.At(left+150, y).RGBA(); a > 0xffff/2 {
			inkTop = y
			break
		}
	}
	if inkTop < 0 {
		t.Fatal("the art was not drawn into the plate")
	}
	// The shade above the ink: there, a shade rather than a black bar.
	_, _, _, a := plate.At(left+150, inkTop-4).RGBA()
	if a == 0 {
		t.Fatal("the name has no shade above it")
	}
	if a > 0xffff*3/4 {
		t.Errorf("the shade is nearly solid (%d): it would read as a box", a>>8)
	}
	// It fades out: a shade has no edge to see.
	_, _, _, near := plate.At(left+150, inkTop-3).RGBA()
	_, _, _, far := plate.At(left+150, 1).RGBA()
	if far >= near {
		t.Errorf("the shade does not fade upward (near %d, far %d)", near>>8, far>>8)
	}
	if far > 0xffff*3/20 {
		t.Errorf("the shade reaches the plate's edge at %d, so it has an edge", far>>8)
	}
	// The art itself is whole, in colour.
	r, g, bb, _ := plate.At(left+150, top+h/2).RGBA()
	if r>>8 < 200 || g>>8 > 60 || bb>>8 > 60 {
		t.Errorf("the art is not drawn whole: %d,%d,%d", r>>8, g>>8, bb>>8)
	}
}

// TestTheBannerDrawsTheNameAtItsOwnSize: the name is a third of the banner, not
// a corner mark — the height of the red bar the art draws is the height the
// page asked the plate for.
func TestTheBannerDrawsTheNameAtItsOwnSize(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 8)
	it := film()
	logoURL := e.svc.ImageURL(it, "logo", embyArtLogoEdge)
	seedPlate(e, logoURL, embyHeroLogoH(embyHeroH), ui.NewBitmap(logoPlateImage(pngOf(t, redBarImage(300, 100)), int(embyHeroLogoH(embyHeroH)+0.5), pal.dark)))
	e.img.m["@hero:"+e.svc.ImageURL(it, "backdrop", embyHeroWidth)] = whiteBar(1600, 900)
	e.detail = embyDetail{item: it, loaded: true}

	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1200, 700).Background(ui.RGB(0, 0, 0)).Children(func() { a.embyDetailHero(c, e, it, embyHeroH) })
	}, 1200, 700, ui.TesterOptions{})
	tt.Frame()
	img := tt.Image()

	// The bar's own extent, top to bottom, is the name's height.
	top, bottom := -1, -1
	for y := 0; y < embyHeroH; y++ {
		found := false
		for x := 0; x < 1200; x += 2 {
			if isRedBar(img.At(x, y)) {
				found = true
				break
			}
		}
		if found {
			if top < 0 {
				top = y
			}
			bottom = y
		}
	}
	if top < 0 {
		t.Fatal("the banner draws no name")
	}
	// The words stand on the banner's floor, not floating in its middle: the
	// last row of controls is the padding's distance above the bottom edge.
	_, btnBottom := -1, -1
	for y := 0; y < embyHeroH; y++ {
		for x := 0; x < 1200; x += 2 {
			if isAccent(img.At(x, y)) {
				btnBottom = y
				break
			}
		}
	}
	if btnBottom < 0 {
		t.Fatal("the banner draws no controls")
	}
	if gap := float32(embyHeroH - btnBottom); gap > 40 || gap < 8 {
		t.Errorf("the controls end %.0f px above the banner's floor, want the padding's own", gap)
	}
	got := float32(bottom - top + 1)
	want := embyHeroLogoH(embyHeroH) * 1 / 3 // the bar is the middle third of the art
	if got < want*0.8 || got > want*1.25 {
		t.Fatalf("the name's bar is %.0f px tall, want about %.0f", got, want)
	}
}

// isAccent reports whether a pixel is the accent the play button is painted in.
func isAccent(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	rr, gg, bb := int(r>>8), int(g>>8), int(b>>8)
	return rr > 230 && gg > 25 && gg < 80 && bb > 50 && bb < 120
}

// isRedBar reports whether a pixel is the red the fixture's art is made of.
// The accent's pink is not it: that would count the play button as a name.
func isRedBar(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	rr, gg, bb := int(r>>8), int(g>>8), int(b>>8)
	return rr > 180 && gg < 60 && bb < 60
}

// TestEmbyHeroShowsTheFilmsOwnWords: the picture shows the film's name, and
// turns by itself.
func TestEmbyHeroShowsTheFilmsOwnWords(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 16)
	e.home.loaded = true
	second := film()
	second.ID, second.Name = "i2", "另一部"
	e.home.latest = []emby.Item{film(), second}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1280, 900).Children(func() { a.embyHomeView(c) })
	}, 1280, 900, ui.TesterOptions{})
	tt.Frame()
	if !tt.HasText("隐剑鬼爪") {
		t.Fatalf("the picture shows no name: %q", tt.Texts())
	}
	if len(e.hero.slides) != 2 {
		t.Fatalf("the slideshow holds %d pictures", len(e.hero.slides))
	}
	// The timer is armed, and the slideshow turns when it fires.
	if !e.hero.timer {
		t.Fatal("the slideshow does not arm its timer")
	}
}

// TestEmbySpecsSayWhatTheFileIs: a page names the picture, its codec, its
// transfer, its rate, its sound and its container.
func TestEmbySpecsSayWhatTheFileIs(t *testing.T) {
	got := strings.Join(embySpecs(film()), " · ")
	for _, want := range []string{"4K", "HEVC", "HDR10", "25.0 Mbps", "DTS-HD MA 5.1", "MKV"} {
		if !strings.Contains(got, want) {
			t.Errorf("the specs lack %q: %s", want, got)
		}
	}
}

// TestEmbyEpisodeSaysItsNumber: a chip says the episode's number, and its name
// only where the server gave one.
func TestEmbyEpisodeSaysItsNumber(t *testing.T) {
	named := emby.Item{IndexNumber: 3, Name: "双帝之战"}
	if got := embyEpisodeLabel(named, 3); got != "第 3 集 · 双帝之战" {
		t.Errorf("a named episode reads %q", got)
	}
	for _, it := range []emby.Item{
		{IndexNumber: 3},
		{IndexNumber: 3, Name: "Episode 3"},
		{IndexNumber: 3, Name: "第 3 集"},
		{IndexNumber: 3, Name: "3"},
	} {
		if got := embyEpisodeLabel(it, 3); got != "第 3 集" {
			t.Errorf("%q reads %q, want just the number", it.Name, got)
		}
	}
	if got := embyEpisodeLabel(emby.Item{}, 7); got != "第 7 集" {
		t.Errorf("an episode with no index reads %q", got)
	}
}

// darkInk is a cut-out name drawn in black, the case that used to get a white
// cloud behind it: 《观相》 is one.
func darkInk(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := h / 3; y < h*2/3; y++ {
		for x := w / 6; x < w*5/6; x++ {
			img.Set(x, y, color.RGBA{18, 18, 18, 255})
		}
	}
	return img
}

// TestADarkNameIsLiftedAndNeverHaloed: a name drawn in black cannot be read on
// a dark banner, and the answer is not a light cloud behind it — that is a
// sticker, and at a glance an opaque one. The ink is lifted to white instead,
// and the shade stays a shade.
func TestADarkNameIsLiftedAndNeverHaloed(t *testing.T) {
	h := 120
	plate := logoPlateImage(pngOf(t, darkInk(360, 120)), h, true)
	if plate == nil {
		t.Fatal("a cut-out name made no plate")
	}
	left := int(float32(h)*embyLogoHalfX + 0.5)
	top := int(float32(h)*embyLogoHalfT + 0.5)
	// Where the ink is: now light.
	r, g, b, _ := plate.At(left+180, top+h/2).RGBA()
	if r>>8 < 200 || g>>8 < 200 || b>>8 < 200 {
		t.Errorf("the dark ink was not lifted: %d,%d,%d", r>>8, g>>8, b>>8)
	}
	// Around it: a shade, so the picture behind is darker, never lighter. The
	// shadow is a contact one, so it is found a couple of pixels out, not ten.
	inkTop := top + h/3
	var pr, pg, pb, pa uint32
	for dy := 2; dy <= 8 && pa == 0; dy++ {
		pr, pg, pb, pa = plate.At(left+180, inkTop-dy).RGBA()
	}
	if pa == 0 {
		t.Fatal("the name has no shade around it")
	}
	// The shade is black, with the plate's own ground under it: no white ring.
	if pr>>8 > 40 || pg>>8 > 40 || pb>>8 > 40 {
		t.Errorf("the shade is not black: %d,%d,%d", pr>>8, pg>>8, pb>>8)
	}
	// In a light window the ink stays as it was drawn: white on white would be
	// the same nothing the dark window had.
	light := logoPlateImage(pngOf(t, darkInk(360, 120)), h, false)
	lr, lg, lb, _ := light.At(left+180, top+h/2).RGBA()
	if lr>>8 > 80 || lg>>8 > 80 || lb>>8 > 80 {
		t.Errorf("the ink was lifted in a light window: %d,%d,%d", lr>>8, lg>>8, lb>>8)
	}
}

// TestTheShadeHugsTheName: a wide blur puts a cloud around the letters, which
// is what makes a name look pasted on. The shade stays a few pixels wide.
func TestTheShadeHugsTheName(t *testing.T) {
	h := 160
	plate := logoPlateImage(pngOf(t, redBarImage(400, 160)), h, true)
	if plate == nil {
		t.Fatal("no plate")
	}
	left := int(float32(h)*embyLogoHalfX + 0.5)
	top := int(float32(h)*embyLogoHalfT + 0.5)
	// The fixture's bar begins a third of the way down its own canvas.
	inkTop := top + h/3
	// Six pixels above the ink: nearly nothing, since the shade is a contact
	// shadow rather than a cloud.
	_, _, _, near := plate.At(left+200, inkTop-6).RGBA()
	if near>>8 > 60 {
		t.Errorf("the shade reaches %d six pixels above the ink, so it is a cloud", near>>8)
	}
	_, _, _, at := plate.At(left+200, inkTop-2).RGBA()
	if at>>8 < 40 {
		t.Errorf("the shade is %d two pixels above the ink, so there is no shadow", at>>8)
	}
}
