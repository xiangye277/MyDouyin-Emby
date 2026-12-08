package app

// Pictures of whole MyEmby pages, for a README: the layout is judged by eye and
// this writes the eye\'s copy. It needs the real server, so it runs only when
// asked: MYEMBY_SHOT_PAGE=<dir> go test -run TestShotPages.

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/emby"
	"github.com/egoist/mygo/ui"
)

// pumpFrames draws and runs the app\'s posts for d, so the pictures a page
// asked for have arrived before its picture is taken.
func pumpFrames(a *app, tt *ui.Tester, d time.Duration) {
	stop := time.Now().Add(d)
	for time.Now().Before(stop) {
		tt.Frame()
		select {
		case fn := <-a.posted:
			fn()
		default:
		}
		time.Sleep(8 * time.Millisecond)
	}
}

func writeShot(t *testing.T, tt *ui.Tester, dir, name string) {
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

func TestShotPages(t *testing.T) {
	dir := os.Getenv("MYEMBY_SHOT_PAGE")
	if dir == "" {
		t.Skip("MYEMBY_SHOT_PAGE is not set")
	}
	path := os.Getenv("MYEMBY_SETTINGS")
	if path == "" {
		path = os.ExpandEnv(`C:\Users\Administrator\AppData\Roaming\Douyin\settings.json`)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.posted = make(chan func(), 256)
	a.mode = modeEmby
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
			Limit: 10, IncludeTypes: []string{"Movie"}, SortBy: "DateCreated", SortOrder: "Descending"})
		if err != nil {
			continue
		}
		for _, it := range page.Items {
			if it.ImageTags["Primary"] != "" && it.Name != "" {
				pick = it
				break
			}
		}
		if pick.ID != "" {
			break
		}
	}

	// 首页: the board the app itself builds.
	a.embySelectRoot(e, embyRootHome)
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1440, 900).Children(func() { a.embyView(c) })
	}, 1440, 900, ui.TesterOptions{})
	pumpFrames(a, tt, 14*time.Second)
	writeShot(t, tt, dir, "home.png")

	// 媒体库: every library on the server.
	a.embySelectRoot(e, embyRootLibraries)
	pumpFrames(a, tt, 8*time.Second)
	writeShot(t, tt, dir, "libraries.png")

	// 在看: the viewing log.
	a.embySelectRoot(e, embyRootWatching)
	pumpFrames(a, tt, 6*time.Second)
	writeShot(t, tt, dir, "watching.png")

	// 详情: one film with its banner, cast, stills and facts.
	if pick.ID != "" {
		t.Logf("detail of %q", pick.Name)
		a.embyOpenDetail(pick)
		pumpFrames(a, tt, 16*time.Second)
		writeShot(t, tt, dir, "detail.png")
	}
}
