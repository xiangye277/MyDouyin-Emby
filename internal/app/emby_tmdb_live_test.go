package app

// The chain a viewer takes, against the real server and the real TMDB:
// settings, key, proxy, resolve, cache. It skips unless MYEMBY_REAL is set,
// because it spends the viewer's own TMDB quota and reaches the internet.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"douyin/internal/emby"
	"douyin/internal/meta"
	"github.com/egoist/mygo/ui"
)

func TestProbeRealTMDB(t *testing.T) {
	if os.Getenv("MYEMBY_REAL") == "" {
		t.Skip("MYEMBY_REAL is not set")
	}
	path := os.Getenv("MYEMBY_SETTINGS")
	if path == "" {
		path = os.ExpandEnv(`C:\Users\Administrator\AppData\Roaming\Douyin\settings.json`)
	}
	if _, err := os.Stat(path); err != nil {
		t.Skipf("no settings at %s", path)
	}
	// The app's own way in: the settings file, then ensureEmby, then the
	// resolve the detail page calls.
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.posted = make(chan func(), 64)
	a.mode = modeEmby
	a.cacheDir = t.TempDir()
	a.loadSettings(path)
	if a.embyTMDBKey == "" {
		t.Fatal("no key in the settings file, or the loader lost it")
	}
	t.Logf("key from settings: %d chars, prefix %q", len(a.embyTMDBKey), a.embyTMDBKey[:3])
	if a.embyCfg.Token == "" {
		t.Fatal("no session in the settings file")
	}
	e := a.ensureEmby()
	e.checked = true
	t.Cleanup(func() { a.embyStopPlayer() })
	if e.mt == nil || !e.mt.TMDBReady() {
		t.Fatal("the client has no key")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	views, err := e.svc.Views(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found, matched := 0, 0
	for _, v := range views {
		if found >= 4 {
			break
		}
		typ, kind := "Movie", meta.KindMovie
		if v.CollectionType == "tvshows" {
			typ, kind = "Series", meta.KindSeries
		} else if v.CollectionType != "movies" {
			continue
		}
		page, err := e.svc.Items(ctx, emby.ItemsQuery{ParentID: v.ID, Recursive: true,
			Limit: 2, IncludeTypes: []string{typ}, SortBy: "Random"})
		if err != nil || len(page.Items) == 0 {
			continue
		}
		for _, it := range page.Items {
			if found >= 4 {
				break
			}
			found++
			start := time.Now()
			m, err := a.embyResolve(ctx, it)
			if err != nil {
				t.Logf("%-22s %-7s FAILED: %v", it.Name, it.Type, err)
				continue
			}
			matched++
			t.Logf("%-22s %-7s → TMDB %d %q (%d) %.1f  logo=%v  %v",
				it.Name, it.Type, m.TMDB, m.Title, m.Year, m.Rating,
				m.Logo != "", time.Since(start).Round(time.Millisecond))
			if kind == meta.KindSeries {
				t.Logf("    seasons %d episodes %d, title art %s", m.Seasons, m.Episodes, m.Logo)
			}
			// The page's own rule: a Chinese name of the server's wins.
			if got := embyTitleOf(it, m); got != it.Name && !hasHanText(it.Name) {
				t.Logf("    title shown: %q", got)
			}
		}
	}
	if matched == 0 {
		t.Fatal("nothing resolved")
	}
	t.Logf("%d of %d resolved", matched, found)

	// The path the page takes: ensureMatch looks it up and keeps it.
	first := emby.Item{}
	for _, v := range views {
		if v.CollectionType != "movies" {
			continue
		}
		page, err := e.svc.Items(ctx, emby.ItemsQuery{ParentID: v.ID, Recursive: true,
			Limit: 1, IncludeTypes: []string{"Movie"}})
		if err == nil && len(page.Items) > 0 {
			first = page.Items[0]
			break
		}
	}
	if first.ID == "" {
		t.Fatal("no film to keep")
	}
	e.matches.drop(embyMatchID(first))
	a.embyEnsureMatch(first)
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(50 * time.Millisecond):
		}
		if _, ok := e.matches.get(embyMatchID(first)); ok {
			break
		}
	}
	kept, ok := e.matches.get(embyMatchID(first))
	if !ok {
		t.Fatalf("ensureMatch kept nothing for %q", first.Name)
	}
	t.Logf("ensureMatch kept: %q → TMDB %d %q", first.Name, kept.TMDB, kept.Title)
	if got := a.embyMatchFor(first); got == nil || got.TMDB != kept.TMDB {
		t.Fatal("the page would not find the match")
	}
	// And what the page draws: the cache writes and reads back.
	back := newEmbyMatches(e.matchesFile())
	n := 0
	for _, v := range e.matches.m {
		if got, ok := back.get(v.ItemID); ok && got.TMDB == v.TMDB {
			n++
		}
	}
	if n != len(e.matches.m) {
		t.Fatalf("the cache kept %d of %d", n, len(e.matches.m))
	}
	t.Logf("cache: %d matches, all read back", n)
}

// The page itself, drawn twice: once before the match lands and once after,
// which is the sequence a viewer sees.
func TestProbeRealPageDrawsTMDB(t *testing.T) {
	if os.Getenv("MYEMBY_REAL") == "" {
		t.Skip("MYEMBY_REAL is not set")
	}
	path := os.Getenv("MYEMBY_SETTINGS")
	if path == "" {
		path = os.ExpandEnv(`C:\Users\Administrator\AppData\Roaming\Douyin\settings.json`)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.posted = make(chan func(), 64)
	a.mode = modeEmby
	a.cacheDir = t.TempDir()
	a.loadSettings(path)
	e := a.ensureEmby()

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	views, err := e.svc.Views(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var it emby.Item
	for _, v := range views {
		if v.CollectionType != "tvshows" {
			continue
		}
		page, err := e.svc.Items(ctx, emby.ItemsQuery{ParentID: v.ID, Recursive: true,
			Limit: 1, IncludeTypes: []string{"Series"}})
		if err == nil && len(page.Items) > 0 {
			it = page.Items[0]
			break
		}
	}
	if it.ID == "" {
		t.Skip("no series on the server")
	}
	e.detail = embyDetail{item: it, loaded: true}
	// The page asks for the stills on one frame and draws them on the next,
	// so the tester is kept to advance its clock the way the window does.
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1280, 900).Children(func() { a.embyDetailView(c) })
	}, 1280, 900, ui.TesterOptions{})
	draw := func() []string {
		tt.Frame()
		return tt.Texts()
	}
	drain := func(until time.Duration) {
		stop := time.Now().Add(until)
		for time.Now().Before(stop) {
			select {
			case fn := <-a.posted:
				fn()
			case <-time.After(20 * time.Millisecond):
			}
			tt.Advance(250 * time.Millisecond)
		}
	}
	first := draw()
	t.Logf("first draw: %d texts, match row: %v", len(first), hasAmong(first, "TMDB "))
	// The match lands, the way the app's own post does.
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(30 * time.Millisecond):
		}
		if _, ok := e.matches.get(embyMatchID(it)); ok {
			break
		}
	}
	if _, ok := e.matches.get(embyMatchID(it)); !ok {
		t.Fatalf("%q was never matched", it.Name)
	}
	second := draw()
	// The stills land on a later frame.
	drain(6 * time.Second)
	second = draw()
	if _, ok := e.gallery[fmt.Sprint(func() int64 { m, _ := e.matches.get(embyMatchID(it)); return m.TMDB }())]; ok {
		if !hasAmong(second, "剧照") {
			t.Errorf("the stills are here but the page shows no row: %v", second)
		}
	} else {
		t.Logf("no stills came back for this title")
	}
	m, _ := e.matches.get(embyMatchID(it))
	t.Logf("second draw: match %d %q, logo %v", m.TMDB, m.Title, m.Logo != "")
	for _, want := range []string{"TMDB ", "更改", "取消匹配"} {
		if !hasAmong(second, want) {
			t.Errorf("the page does not show %q: %v", want, second)
		}
	}
	if got := a.embyLogoURL(e, it, m); got != m.Logo {
		t.Errorf("the page would draw logo %q, want TMDB's %q", got, m.Logo)
	}
}

func hasAmong(list []string, want string) bool {
	for _, s := range list {
		if strings.Contains(s, want) {
			return true
		}
	}
	return false
}
