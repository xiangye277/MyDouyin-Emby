package app

// Two things a mark must be: cut out, and the platform's own. A picture with no
// transparency is a photograph, and a photograph over a still is a rectangle;
// a platform with no drawing of its own is a name in its own colour, not a
// picture of some other film.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"douyin/internal/meta"
	"github.com/egoist/mygo/ui"
)

// cutOut is a bar with a transparent ground: what a logo is.
func cutOut(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := h / 3; y < h*2/3; y++ {
		for x := w / 6; x < w*5/6; x++ {
			img.Set(x, y, color.RGBA{240, 240, 240, 255})
		}
	}
	return img
}

// filled is the same shape with no transparency: a still, a poster, a frame.
func filled(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{240, 240, 240, 255})
		}
	}
	return img
}

func markPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// drainPosts runs the app's queued callbacks until the queue has been quiet for
// a moment, so a worker's fetch has time to post its answer.
func drainPosts(a *app, within time.Duration) {
	deadline := time.Now().Add(within)
	quiet := 0
	for time.Now().Before(deadline) {
		select {
		case fn := <-a.posted:
			fn()
			quiet = 0
		case <-time.After(10 * time.Millisecond):
			quiet++
			if quiet >= 20 { // 200 ms with nothing to run
				return
			}
		}
	}
}

// TestALogoMustBeCutOut: the plate is made from a cut-out and not from a
// picture that fills its own frame.
func TestALogoMustBeCutOut(t *testing.T) {
	if plate := logoPlateImage(markPNG(t, cutOut(300, 100)), 90, true); plate == nil {
		t.Fatal("a cut-out art made no plate")
	}
	if plate := logoPlateImage(markPNG(t, filled(300, 100)), 90, true); plate != nil {
		t.Fatal("a picture with no transparency was used as a logo")
	}
	if ok, share := logoIsCutOut(filled(40, 40)); ok || share != 0 {
		t.Fatalf("a filled picture is %v cut out (%f)", ok, share)
	}
	if ok, share := logoIsCutOut(cutOut(40, 40)); !ok || share < 0.2 {
		t.Fatalf("a cut-out is %v cut out (%f)", ok, share)
	}
}

// TestAPictureThatIsNotALogoIsNotAskedForAgain: the page draws its own name and
// stops asking, instead of fetching the same unsuitable picture every frame.
func TestAPictureThatIsNotALogoIsNotAskedForAgain(t *testing.T) {
	var served int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served++
		w.Header().Set("Content-Type", "image/png")
		w.Write(markPNG(t, filled(120, 40)))
	}))
	defer srv.Close()
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 32)
	e.cfg.ServerURL = srv.URL
	e.svc.SetConfig(e.cfg)

	url := srv.URL + "/Items/i1/Images/Logo"
	for i := 0; i < 3; i++ {
		a.embyLogoPlate(url, 90)
		drainPosts(a, 2*time.Second)
	}
	if got := served; got != 1 {
		t.Fatalf("the unsuitable art was fetched %d times", got)
	}
	if !e.logo.bad[url] {
		t.Fatal("the art was not remembered as unusable")
	}
}

// TestAPlatformsOwnLogoIsUsed: the mark TMDB holds for a network is what the
// row draws, and it is only drawn when it is cut out.
func TestAPlatformsOwnLogoIsUsed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		switch r.URL.Path {
		case "/cut.png":
			w.Write(markPNG(t, cutOut(240, 90)))
		default:
			w.Write(markPNG(t, filled(240, 90)))
		}
	}))
	defer srv.Close()
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 32)
	e.cfg.ServerURL = srv.URL
	e.svc.SetConfig(e.cfg)

	// A mark that is cut out is kept, with the ink's lightness measured.
	bmp, dark, ok := a.embyLogoImage(srv.URL+"/cut.png", 20)
	if ok || bmp != nil {
		t.Fatal("a mark was returned before it was loaded")
	}
	drainPosts(a, 2*time.Second)
	bmp, dark, ok = a.embyLogoImage(srv.URL+"/cut.png", 20)
	if !ok || bmp == nil {
		t.Fatal("a cut-out mark was not loaded")
	}
	if dark {
		t.Error("light ink was read as dark")
	}
	// A mark that fills its frame is refused.
	a.embyLogoImage(srv.URL+"/filled.png", 20)
	drainPosts(a, 2*time.Second)
	if _, _, ok := a.embyLogoImage(srv.URL+"/filled.png", 20); ok {
		t.Fatal("a picture with no transparency was used as a mark")
	}
}

// TestTheRowDrawsTheProvidersMarkAndNotAWord: a network with an official logo
// is drawn as that logo; a studio with neither a brand nor a logo is left to
// 详细信息 rather than set as a word.
func TestTheRowDrawsTheProvidersMarkAndNotAWord(t *testing.T) {
	a, _ := signedInEmby(t)
	a.posted = make(chan func(), 16)
	it := film()
	w := &meta.Work{
		Kind: meta.KindSeries, TMDB: 1, Title: it.Name,
		Networks:  []string{"CCTV-8", "爱奇艺"},
		Companies: []string{"Straw Bear 江苏稻草熊影业", "Netflix"},
		Platforms: []meta.Platform{
			{Name: "CCTV-8", Logo: "http://127.0.0.1:9/cctv8.png"},
			{Name: "爱奇艺", Logo: "http://127.0.0.1:9/iqiyi.png"},
			{Name: "Straw Bear 江苏稻草熊影业", Logo: "http://127.0.0.1:9/sb.png"},
			{Name: "Netflix"},
		},
	}
	m := &embyMatch{ItemID: "i1", Kind: "series", TMDB: 1, Title: it.Name, Detail: w}
	marks := embyPlatformsOf(it, m)
	// Netflix is a brand with Rex's drawing, so it is drawn even without a
	// logo; the Chinese network is drawn from TMDB's logo; the studio is a
	// credit and has no brand, so it is not a mark.
	var names []string
	for _, mk := range marks {
		names = append(names, mk.Name)
	}
	for _, want := range []string{"CCTV-8", "爱奇艺", "Netflix"} {
		found := false
		for _, n := range names {
			if n == want {
				found = true
			}
		}
		if !found {
			t.Errorf("%q is not in the row: %v", want, names)
		}
	}
	for _, n := range names {
		if n == "Straw Bear 江苏稻草熊影业" {
			t.Errorf("a credit with no mark was drawn as one: %v", names)
		}
	}
	// The row itself draws without a server: the marks that have no image yet
	// fall back to Rex's drawing or the platform's own colour.
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(700, 120).Background(ui.RGB(0, 0, 0)).Children(func() {
			a.embyPlatformRow(c, "emby-hero-platforms", it, m, 20)
		})
	}, 700, 120, ui.TesterOptions{})
	tt.Frame()
	texts := tt.Texts()
	if !hasAmong(texts, "爱奇艺") && !hasAmong(texts, "CCTV-8") {
		t.Fatalf("the row drew neither platform: %q", texts)
	}
}

// TestABrandWithNoProviderLogoDrawsRexsMark: Netflix's own logo is a drawing
// Rex bundles, and a page that has neither TMDB's file nor a colour still draws
// something better than a word.
func TestABrandWithNoProviderLogoDrawsRexsMark(t *testing.T) {
	a, _ := signedInEmby(t)
	a.posted = make(chan func(), 8)
	bmp, _ := a.embyPlatformMark(embyMark{Name: "Netflix", Platform: embyPlatform{Name: "Netflix", Badge: "p-netflix"}}, 24)
	if bmp == nil {
		t.Fatal("Netflix has no mark though the table holds one")
	}
	if w, h := bmp.Size(); w <= 0 || h <= 0 {
		t.Fatalf("the mark is %dx%d", w, h)
	}
	// A brand the table has no drawing of falls through to its wordmark.
	if bmp, _ := a.embyPlatformMark(embyMark{Name: "某平台", Platform: embyPlatform{Name: "某平台"}}, 24); bmp != nil {
		t.Fatalf("a mark appeared from nothing: %v", bmp)
	}
}
