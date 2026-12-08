package app

import (
	"testing"
	"time"

	"douyin/internal/emby"
)

// TestCaptionSettingsDefaults: 字幕样式, 字幕位置 and 字幕时间偏移 say what they
// stand for, and nothing chosen means the plain look the players always had.
func TestCaptionSettingsDefaults(t *testing.T) {
	t.Parallel()
	a := &app{}
	if got := a.captionStyle(); got != subStroke {
		t.Fatalf("字幕样式 defaults to %q, want 描边", got)
	}
	if got := a.captionPosition(); got != subPositions[0].val {
		t.Fatalf("字幕位置 defaults to %v, want 靠下", got)
	}
	if got := a.captionTime(10 * time.Second); got != 10*time.Second {
		t.Fatalf("字幕时间偏移 moved the cues by %v with nothing set", got-10*time.Second)
	}
	a.subDelay = 500 * time.Millisecond
	if got := a.captionTime(10 * time.Second); got != 9500*time.Millisecond {
		t.Fatalf("a later 字幕时间偏移 shows the words of %v at 10s", got)
	}

	// A plate stands behind 半透明底's words alone; the others read on their
	// own outline or shadow.
	a.subStyle = subBox
	if a.captionLook(700).plate.A == 0 {
		t.Fatal("半透明底 draws no plate")
	}
	for _, style := range []string{subStroke, subNone} {
		a.subStyle = style
		if got := a.captionLook(700).plate.A; got != 0 {
			t.Fatalf("%s draws a plate behind the words: %v", style, got)
		}
	}

	// The panel names a half second as one, not as none.
	if got := captionDelayText(500 * time.Millisecond); got != "+0.5 秒" {
		t.Fatalf("0.5 s reads %q", got)
	}
	if got := captionDelayText(-1500 * time.Millisecond); got != "−1.5 秒" {
		t.Fatalf("-1.5 s reads %q", got)
	}

	// Higher is higher, and larger is larger.
	a.subStyle, a.subPos = subStroke, 0
	low := a.captionBottom(96, 1000)
	a.subPos = 0.22
	if high := a.captionBottom(96, 1000); high <= low {
		t.Fatalf("字幕位置 较高 sits at %v, 靠下 at %v", high, low)
	}
	a.subSize = 0.8
	small := a.captionLook(700).size
	a.subSize = 1.5
	if large := a.captionLook(700).size; large <= small {
		t.Fatalf("字幕大小 特大 is %v, 小 is %v", large, small)
	}
}

// TestPickingASubtitleShowsItAgain: 显示字幕 off, then a track picked, must show
// the words — otherwise choosing a track looks broken.
func TestPickingASubtitleShowsItAgain(t *testing.T) {
	t.Parallel()
	a, e := signedInEmby(t)
	p := &embyPlayer{item: emby.Item{ID: "i1"}, svc: e.svc, subIdx: -1}
	e.player = p
	a.subtitlesOff = true
	a.embyPickSubtitle(p, 1)
	if a.subtitlesOff {
		t.Fatal("picking a subtitle track left the captions off")
	}
}
