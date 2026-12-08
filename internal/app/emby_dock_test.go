package app

// 在看 and 下载 were reported unclickable: the dock took the press, the root
// moved, and the window went on drawing 首页 because the view had no case for
// either page. These tests fail if that ever comes back.

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func timeNowForTest() time.Time { return time.Now() }

// embyAt mounts the whole Emby view at the size the window is.
func embyAt(t *testing.T, a *app, w, h int) *ui.Tester {
	t.Helper()
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(float32(w), float32(h)).Children(func() { a.embyView(c) })
	}, w, h, ui.TesterOptions{})
	tt.Frame()
	return tt
}

// dockAt mounts the dock alone, where every entry's name is unambiguous.
func dockAt(t *testing.T, a *app) *ui.Tester {
	t.Helper()
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1280, 900).Children(func() { a.embyDock(c, 900) })
	}, 1280, 900, ui.TesterOptions{})
	tt.Frame()
	return tt
}

func TestEveryDockEntryTakesARealPointer(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 32)
	cases := []struct {
		label string
		root  embyRootKind
	}{
		{"发现", embyRootDiscover},
		{"首页", embyRootHome},
		{"在看", embyRootWatching},
		{"下载", embyRootDownloads},
		{"媒体库", embyRootLibraries},
		{"搜索", embyRootSearch},
		{"收藏", embyRootFavorites},
		{"服务器", embyRootSetup},
	}
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			e.root, e.stack = embyRootHome, nil
			tt := dockAt(t, a)
			if err := tt.Click(tc.label); err != nil {
				t.Fatalf("%q is not the pointer's target: %v", tc.label, err)
			}
			tt.Frame()
			if e.root != tc.root {
				t.Fatalf("clicking %q left root %v, want %v", tc.label, e.root, tc.root)
			}
		})
	}
}

// TestEveryRootDrawsItsOwnPage is the one that matters: a root the view has no
// case for falls through to 首页, which looks exactly like a dock entry that
// does nothing.
func TestEveryRootDrawsItsOwnPage(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 32)
	a.mode = modeEmby
	e.home.loaded, e.libsLoaded = true, true

	homeMarks := []string{"我的 Emby", "最新添加", "服务器上没有媒体库"}
	cases := []struct {
		name  string
		root  embyRootKind
		marks []string
	}{
		{"首页", embyRootHome, homeMarks},
		{"在看", embyRootWatching, []string{"还没有记录", "总时长"}},
		{"下载", embyRootDownloads, []string{"还没有下载", "没有下载"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e.root, e.stack = tc.root, nil
			tt := embyAt(t, a, 1467, 820)
			shown := false
			for _, m := range tc.marks {
				if tt.HasText(m) {
					shown = true
					break
				}
			}
			if !shown {
				t.Fatalf("%s draws none of %v; it drew %q", tc.name, tc.marks, tt.Texts())
			}
		})
	}

	// No other page may be 首页 wearing another name: 我的 Emby is 首页's own
	// head, and a root the view has no case for falls through to it.
	for _, root := range []embyRootKind{
		embyRootDiscover, embyRootLibraries, embyRootSearch,
		embyRootFavorites, embyRootWatching, embyRootDownloads,
	} {
		e.root, e.stack = root, nil
		tt := embyAt(t, a, 1467, 820)
		if tt.HasText("我的 Emby") {
			t.Fatalf("%v draws 首页 instead of its own page: %q", root, tt.Texts())
		}
	}
}

func TestWatchingShowsWhatWasWatched(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 32)
	a.mode = modeEmby
	e.home.loaded, e.libsLoaded = true, true
	now := timeNowForTest()
	e.watch.Note(embyWatchEntry{
		ID: "i1", Name: "隐剑鬼爪", Kind: "movie", Genres: []string{"剧情"},
		Seconds: 3600, At: now,
	})
	e.watchingRead = false
	e.root, e.stack = embyRootWatching, nil
	tt := embyAt(t, a, 1467, 820)
	if !tt.HasText("隐剑鬼爪") {
		t.Fatalf("在看 does not list the film it was told about: %q", tt.Texts())
	}
	if !tt.HasText("1 小时") && !tt.HasText("60 分钟") {
		t.Fatalf("在看 does not count the hour: %q", tt.Texts())
	}
	if !tt.HasText("类型分布") {
		t.Fatalf("在看 draws no genre breakdown: %q", tt.Texts())
	}
}

func TestDownloadsShowTheQueue(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 32)
	a.mode = modeEmby
	e.home.loaded, e.libsLoaded = true, true
	e.dl.Add(embyDownload{ID: "itm_9", Name: "拔刺", URL: "http://127.0.0.1:9/x.mkv"})
	e.root, e.stack = embyRootDownloads, nil
	tt := embyAt(t, a, 1467, 820)
	if !tt.HasText("拔刺") {
		t.Fatalf("下载 does not list the film it was given: %q", tt.Texts())
	}
	if !tt.HasText("删除") {
		t.Fatalf("下载 offers no way to remove a download: %q", tt.Texts())
	}
}
