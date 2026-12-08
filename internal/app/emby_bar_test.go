package app

import (
	"fmt"
	"testing"
	"time"

	"douyin/internal/danmu"
	"douyin/internal/emby"
	"github.com/egoist/mygo/ui"
)

// embyTestPicture is a 16:9 picture of an hour, for the player's bar.
type embyTestPicture struct{ fakeHGVideoPlayer }

func (p *embyTestPicture) Size() (int, int) { return 1920, 1080 }

// embyBarFixture is a player on the stage with a film of an hour, and the
// bar over it, in a window 1280 wide.
func embyBarFixture(t *testing.T, tracks ...emby.MediaStream) (*app, *embyPlayer, func(*testing.T) *ui.Tester) {
	t.Helper()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, volume: 0.6})
	item := emby.Item{ID: "i1", Name: "沙丘", Type: "Movie", RunTimeTicks: 3600 * 10_000_000}
	src := emby.MediaSource{ID: "s1", MediaStreams: append([]emby.MediaStream{
		{Index: 0, Type: "Video", Codec: "hevc", Width: 1920, Height: 1080},
		{Index: 1, Type: "Audio", Codec: "eac3", Channels: 6, Language: "eng", DisplayTitle: "EAC3 5.1"},
	}, tracks...)}
	p := &embyPlayer{
		item:         item,
		source:       src,
		episodes:     []emby.Item{{ID: "e1"}, {ID: "e2"}, {ID: "e3"}},
		epIdx:        1,
		known:        time.Hour,
		subIdx:       -1,
		audioIdx:     1,
		qualityFirst: true,
		pl:           players{vp: &embyTestPicture{fakeHGVideoPlayer: fakeHGVideoPlayer{dur: time.Hour, pos: 12 * time.Minute, playing: true}}},
	}
	a.mode = modeEmby
	e := a.ensureEmby()
	e.cfg = emby.Config{ServerURL: "http://127.0.0.1:9", Token: "tok", UserID: "u1", UserName: "alice"}
	e.svc.SetConfig(e.cfg)
	p.svc = e.svc
	e.player = p
	tester := func(t *testing.T) *ui.Tester {
		return embyBarTesterAt(a, p, 1280, 660)
	}
	return a, p, tester
}

// TestEmbyBarHasOneControlPerThing: the bar carries one control for each
// thing it does, the comments and the captions among them — a chip with a
// gear beside it for each was the mess this replaced.
func TestEmbyBarHasOneControlPerThing(t *testing.T) {
	_, p, tester := embyBarFixture(t)
	tt := tester(t)
	tt.Frame()

	want := []string{"弹幕：弹幕", "字幕：字幕", "清晰度：原画", "倍速：倍速", "静音", "网页全屏", "全屏", "上一集", "下一集"}
	for _, label := range want {
		if _, ok := tt.Find(label); !ok {
			t.Errorf("%q is not on the bar", label)
		}
	}
	for _, gone := range []string{"弹幕设置", "字幕设置"} {
		if _, ok := tt.Find(gone); ok {
			t.Errorf("%q is still on the bar: the settings belong in their panel", gone)
		}
	}
	if p.menuOpen() {
		t.Fatal("a menu opened by itself")
	}
}

// TestEmbyBarHidesWhileItPlays: the bar leaves the picture alone while the
// film plays on, and any movement brings it back.
func TestEmbyBarHidesWhileItPlays(t *testing.T) {
	_, p, tester := embyBarFixture(t)
	p.paused = false
	tt := tester(t)
	tt.Frame()
	bar, ok := tt.Find("进度")
	if !ok {
		t.Fatal("the bar is not up at first")
	}
	settle := func(d time.Duration) {
		tt.Advance(d)
		tt.Frame()
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
	}
	tt.Move(bar.X+bar.W/2, bar.Y-200) // over the picture, off the bar
	settle(controlsHideAfter + 300*time.Millisecond)
	if _, ok := tt.Find("进度"); ok {
		t.Fatal("the bar stayed over the picture while the film played")
	}
	if got := tt.Cursor(); got != ui.CursorNone {
		t.Fatalf("the pointer still shows over a picture with no bar: %v", got)
	}
	tt.Move(bar.X+bar.W/2+40, bar.Y-200)
	settle(250 * time.Millisecond)
	if _, ok := tt.Find("进度"); !ok {
		t.Fatal("moving the pointer did not bring the bar back")
	}

	// Paused, the bar stays: the picture is what the viewer looks at, and
	// what to do with it has to be in reach.
	p.paused = true
	settle(controlsHideAfter + 300*time.Millisecond)
	if _, ok := tt.Find("进度"); !ok {
		t.Fatal("the bar went while the film was paused")
	}
}

// TestEmbyBarMenusTakeTurns: the bar has one menu at a time, so that a
// picture is never covered by two panels at once.
func TestEmbyBarMenusTakeTurns(t *testing.T) {
	_, p, tester := embyBarFixture(t)
	tt := tester(t)
	tt.Frame()
	if err := tt.Click("字幕：字幕"); err != nil {
		t.Fatalf("字幕: %v", err)
	}
	tt.Frame()
	if !p.subOpen {
		t.Fatal("the subtitle menu did not open")
	}
	if err := tt.Click("清晰度：原画"); err != nil {
		t.Fatalf("清晰度: %v", err)
	}
	tt.Frame()
	if !p.qualityOpen || p.subOpen {
		t.Fatalf("quality=%v subtitle=%v: the two menus are down at once", p.qualityOpen, p.subOpen)
	}
	if err := tt.Click("清晰度：原画"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.qualityOpen {
		t.Fatal("pressing the chip again did not put its menu away")
	}
}

// TestEmbySubtitleMenuHoldsItsSettings: the track list and how the words look
// are one panel, and a film with forty tracks does not make it run off the
// picture.
func TestEmbySubtitleMenuHoldsItsSettings(t *testing.T) {
	var tracks []emby.MediaStream
	for i := 0; i < 39; i++ {
		tracks = append(tracks, emby.MediaStream{Index: 2 + i, Type: "Subtitle", Codec: "subrip",
			Language: "chi", DisplayTitle: fmt.Sprintf("中文字幕 %d", i)})
	}
	a, p, tester := embyBarFixture(t, tracks...)
	tt := tester(t)
	tt.Frame()
	if err := tt.Click("字幕：字幕"); err != nil {
		t.Fatalf("字幕: %v", err)
	}
	tt.Frame()

	list, ok := tt.Find("字幕轨道列表")
	if !ok {
		t.Fatal("39 subtitle tracks are not listed")
	}
	if list.H > 220 {
		t.Fatalf("the track list is %v high: it runs off the picture", list.H)
	}
	for _, label := range []string{"显示字幕开关", "字号：大", "样式：半透明底", "位置：较高", "−0.5 秒"} {
		if _, ok := tt.Find(label); !ok {
			t.Errorf("%q is not in the subtitle panel", label)
		}
	}
	// The settings change the picture as they are picked.
	for _, name := range []string{"字号：大", "样式：半透明底", "位置：较高"} {
		if err := tt.Click(name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		tt.Frame()
	}
	if a.subSize != 1.25 || a.captionStyle() != subBox || a.subPos != subPositions[2].val {
		t.Fatalf("size=%v style=%q pos=%v", a.subSize, a.subStyle, a.subPos)
	}
	if err := tt.Click("显示字幕开关"); err != nil {
		t.Fatal(err)
	}
	if !a.subtitlesOff {
		t.Fatal("显示字幕 did not turn them off")
	}
	if err := tt.Click("−0.5 秒"); err != nil {
		t.Fatal(err)
	}
	if a.subDelay != -500*time.Millisecond {
		t.Fatalf("字幕时间偏移 = %v", a.subDelay)
	}
	// A track picked shows the words again.
	if err := tt.Click("中文字幕 3 · 内嵌文本"); err != nil {
		t.Fatalf("a track: %v", err)
	}
	if a.subtitlesOff || p.subIdx != 5 {
		t.Fatalf("off=%v idx=%d after picking a track", a.subtitlesOff, p.subIdx)
	}
}

// TestEmbyDanmakuMenuHoldsItsSettings: likewise the comments: the switch,
// where they came from, and how they look, in one panel.
func TestEmbyDanmakuMenuHoldsItsSettings(t *testing.T) {
	a, p, tester := embyBarFixture(t)
	p.dm.loaded, p.dm.comments = true, make([]danmu.Comment, 3)
	tt := tester(t)
	tt.Frame()
	if err := tt.Click("弹幕：弹幕"); err != nil {
		t.Fatalf("弹幕: %v", err)
	}
	tt.Frame()
	if !p.dm.menuOpen {
		t.Fatal("the danmaku menu did not open")
	}
	for _, label := range []string{"显示弹幕开关", "字号：大", "区域：满屏", "透明：55%", "合并重复弹幕"} {
		if _, ok := tt.Find(label); !ok {
			t.Errorf("%q is not in the danmaku panel", label)
		}
	}
	if err := tt.Click("区域：满屏"); err != nil {
		t.Fatal(err)
	}
	if a.danmakuStyle().Area != 1 {
		t.Fatalf("显示区域 = %v after 满屏", a.danmakuStyle().Area)
	}
	if err := tt.Click("显示弹幕开关"); err != nil {
		t.Fatal(err)
	}
	if !a.dmOff {
		t.Fatal("显示弹幕 did not turn them off")
	}
}

// embyBarTesterAt is the stage and its bar at a window w×h.
func embyBarTesterAt(a *app, p *embyPlayer, w, h int) *ui.Tester {
	return ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(float32(w), float32(h)).Children(func() { a.embyStage(c, p) })
	}, w, h, ui.TesterOptions{})
}

// TestEmbyBarKeepsTheWayOutWhenNarrow: the window's least size while a film
// plays is 400 wide, and there the bar has to still carry 全屏 — the menus go,
// the way out does not.
func TestEmbyBarKeepsTheWayOutWhenNarrow(t *testing.T) {
	a, p, _ := embyBarFixture(t)
	tt := embyBarTesterAt(a, p, 400, 240)
	tt.Frame()
	full, ok := tt.Find("全屏")
	if !ok {
		t.Fatal("400 wide: the bar has no way out of a full screen")
	}
	if full.X+full.W > 400 {
		t.Fatalf("400 wide: 全屏 runs off the picture: %+v", full)
	}
	// What the bar gives up first is gone; 弹幕 and 字幕 are its first two, and
	// 183 left of the row is room for them.
	for _, gone := range []string{"清晰度：原画", "倍速：倍速", "音轨：EAC3 5.1", "网页全屏", "上一集"} {
		if _, ok := tt.Find(gone); ok {
			t.Errorf("400 wide: %q is still crammed on the bar", gone)
		}
	}
}
