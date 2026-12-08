package app

import (
	"fmt"
	"testing"
	"time"

	"douyin/internal/dy"
)

// TestDanmakuAreaFillsThePicture: 显示区域 is a share of the picture's height, so
// on the picture a 全屏 window shows it has to mean something. A ceiling under
// that height used to flatten it — at 1392 lines 3/4屏 and 满屏 both came to 24
// lanes and 半屏 to 22, and 24 lanes reached 720 lines of the 1392.
func TestDanmakuAreaFillsThePicture(t *testing.T) {
	t.Parallel()
	const picture = float32(1392) // the picture of a 2560×1440 window
	lanes := func(area float32) int {
		return (&app{dmStyle: danmakuStyle{Area: area, Size: dmSize}}).dmLaneCount(picture)
	}
	quarter, half, three, full := lanes(0.25), lanes(0.5), lanes(0.75), lanes(1)
	if !(quarter < half && half < three && three < full) {
		t.Fatalf("the areas do not step apart: 1/4=%d 半屏=%d 3/4=%d 满屏=%d", quarter, half, three, full)
	}
	laneH := float32((&app{dmStyle: danmakuStyle{Size: dmSize}}).dmLaneHeight())
	if covered, want := float32(full)*laneH, picture*0.9; covered < want {
		t.Fatalf("满屏 covers %.0f of %.0f lines, want %.0f: %d lanes", covered, picture, want, full)
	}
	if full > dmLanesMax {
		t.Fatalf("满屏 wants %d lanes, the field holds %d", full, dmLanesMax)
	}
	// A 4K picture at the smallest font is what the lane table is sized for.
	if got := (&app{dmStyle: danmakuStyle{Area: 1, Size: 12}}).dmLaneCount(2160); got > dmLanesMax {
		t.Fatalf("4K 满屏 wants %d lanes, the field holds %d", got, dmLanesMax)
	}
}

// TestDanmakuSpreadOverTheArea: a film has seconds between its comments, so a
// handful is on screen at a time. Given the picture's lanes, they have to
// reach across the area the user chose and not stack in its first rows, or
// 满屏 looks exactly like 1/4屏 and a setting made in a window looks like it
// did not follow the window into 全屏.
func TestDanmakuSpreadOverTheArea(t *testing.T) {
	t.Parallel()
	const w, picture = float32(1600), float32(1392)
	lanesOf := func(area float32) int {
		return (&app{dmStyle: danmakuStyle{Area: area, Size: dmSize, Speed: 1}}).dmLaneCount(picture)
	}
	reach := func(area float32, n int) (lowest, distinct int) {
		a := &app{dmStyle: danmakuStyle{Area: area, Size: dmSize, Speed: 1}}
		f := &dmField{}
		seen := map[int]bool{}
		for i := range n {
			d := dy.Danmaku{At: time.Second + time.Duration(i)*3*time.Second, Text: fmt.Sprintf("弹幕 %d", i)}
			if l := a.dmSetOff(f, d, w, flight, lanesOf(area)); l >= 0 {
				seen[l] = true
				lowest = max(lowest, l)
			}
		}
		return lowest, len(seen)
	}
	quarterLanes := lanesOf(0.25)
	fullLow, fullCount := reach(1, 8)
	if fullCount < 6 {
		t.Fatalf("满屏 put 8 comments in %d lanes", fullCount)
	}
	if fullLow < quarterLanes {
		t.Fatalf("满屏 reached lane %d of %d: the comments stayed in the top quarter", fullLow, lanesOf(1))
	}
	quarterLow, _ := reach(0.25, 8)
	if quarterLow >= fullLow {
		t.Fatalf("1/4屏 reached lane %d, 满屏 %d: the area does not confine them", quarterLow, fullLow)
	}
}
