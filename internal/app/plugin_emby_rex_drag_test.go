package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func rexDragFixture(t *testing.T) (*ui.Tester, **embyRexRailState, *ui.ScrollState, *int) {
	t.Helper()
	var drag *embyRexRailState
	var parent ui.ScrollState
	clicks := new(int)
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c.Key("page")).Fill().TrackScroll(&parent).Children(func() {
			rail, d := embyRexRail(c, "rail", &parent)
			drag = d
			rail.Height(130).Gap(20).Children(func() {
				for i := range 8 {
					b := ui.ButtonBase(c.Key(fmt.Sprint(i))).Width(140).Height(100).Label(fmt.Sprintf("card%d", i)).Background(ui.Hex("#333333"))
					if d.Clicked(b) {
						*clicks++
					}
				}
			})
			ui.Box(c).Height(900).Shrink(0)
		})
	}, 420, 350)
	return tt, &drag, &parent, clicks
}

func TestEmbyRexRailDragOnCardDoesNotClick(t *testing.T) {
	tt, drag, _, clicks := rexDragFixture(t)
	tt.Press(90, 50)
	tt.Move(50, 50)
	tt.Move(20, 50)
	tt.Key(0, ui.KeyA) // unrelated keys while held must not un-suppress the drag
	tt.Release(10, 50) // final movement and release arrive before a new layout
	if got := (*drag).Scroll.X; got < 79 || got > 81 {
		t.Fatalf("drag offset = %v; want 80 without coordinate feedback", got)
	}
	if *clicks != 0 || (*drag).held {
		t.Fatalf("drag clicked or remained held: %d/%v", *clicks, (*drag).held)
	}
	tt.Press(40, 50)
	tt.Move(42, 51)
	tt.Release(42, 51)
	if *clicks != 1 {
		t.Fatalf("small click after a drag = %d; want 1", *clicks)
	}
}

func TestEmbyRexRailVerticalDragGoesToParent(t *testing.T) {
	tt, drag, parent, clicks := rexDragFixture(t)
	tt.Press(90, 80)
	tt.Move(88, 40)
	tt.Release(88, 20)
	if parent.Y < 59 || parent.Y > 61 || (*drag).Scroll.X != 0 || *clicks != 0 {
		t.Fatalf("vertical gesture: parent=%v rail=%v clicks=%d", parent.Y, (*drag).Scroll.X, *clicks)
	}
}

func TestEmbyRexRailBlankBoundsCancelAndKeyboard(t *testing.T) {
	tt, drag, _, clicks := rexDragFixture(t)
	tt.Press(150, 60) // gap between cards
	tt.Move(-150, 60)
	tt.Release(-150, 60)
	if (*drag).Scroll.X < 299 || *clicks != 0 {
		t.Fatalf("blank drag = %v, clicks=%d", (*drag).Scroll.X, *clicks)
	}
	tt.Press(80, 50)
	tt.Move(-2000, 50)
	tt.CancelPress()
	if (*drag).Scroll.X != (*drag).Scroll.MaxX || (*drag).held || *clicks != 0 {
		t.Fatalf("edge/cancel = %+v, clicks=%d", (*drag), *clicks)
	}
	// The dragged card retains focus. Enter is still an activation, not a
	// delayed mouse click, and must not inherit the drag's suppression.
	tt.Key(0, ui.KeyEnter)
	if *clicks != 1 {
		t.Fatalf("keyboard activation after drag = %d", *clicks)
	}
}

func TestEmbyRexRailWheelAndTouchStayNative(t *testing.T) {
	tt, drag, parent, clicks := rexDragFixture(t)
	tt.Scroll(80, 50, 100, 0)
	if (*drag).Scroll.X == 0 {
		t.Fatal("horizontal touchpad no longer scrolls")
	}
	tt.Scroll(80, 50, 0, 60)
	if parent.Y == 0 {
		t.Fatal("vertical wheel no longer reaches the parent")
	}
	parent.Y = 0
	(*drag).Scroll.X = 0
	tt.Frame()
	tt.FingerDown(120, 50)
	tt.FingerMove(60, 50)
	tt.FingerMove(40, 50)
	tt.FingerUp(40, 50)
	if (*drag).Scroll.X == 0 || *clicks != 0 {
		t.Fatalf("native touch = %v, clicks=%d", (*drag).Scroll.X, *clicks)
	}
}

func TestEmbyRexRailIndependentStateAndBlur(t *testing.T) {
	var states [2]*embyRexRailState
	clicks := 0
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			for i := range states {
				rail, drag := embyRexRail(c, fmt.Sprintf("rail%d", i), nil)
				states[i] = drag
				rail.Height(120).Children(func() {
					for j := range 5 {
						b := ui.ButtonBase(c.Key(j)).Width(140).Height(100).Label(fmt.Sprintf("%d:%d", i, j))
						if drag.Clicked(b) {
							clicks++
						}
					}
				})
			}
		})
	}, 420, 350)
	tt.Press(90, 50)
	tt.Move(20, 50)
	tt.Release(20, 50)
	if states[0].Scroll.X == 0 || states[1].Scroll.X != 0 {
		t.Fatal("rail offsets are not independent")
	}
	tt.PressButton(1, 90, 160)
	tt.Move(20, 160)
	tt.ReleaseButton(1, 20, 160)
	if states[1].Scroll.X != 0 {
		t.Fatal("secondary button must not pan")
	}
	tt.Press(90, 160)
	tt.Move(40, 160)
	tt.SetFocused(false)
	if states[1].held || clicks != 0 {
		t.Fatal("window blur did not cancel the held drag")
	}
	tt.SetFocused(true)
	tt.ClickAt(30, 160)
	if clicks != 1 {
		t.Fatal("click after canceled drag was lost")
	}
}

func TestEmbyRexRailHidesIndicatorsButKeepsEdgeDragAndFocusReveal(t *testing.T) {
	var drag *embyRexRailState
	tt := ui.NewTester(func(c *ui.Context) {
		theme := *c.Theme()
		theme.Scrollbar = ui.RGB(240, 20, 30)
		c.SetTheme(&theme)
		rail, state := embyRexRail(c, "hidden-rail", nil)
		drag = state
		rail.Width(420).Height(130).Gap(20).Background(ui.Hex("#000000")).Children(func() {
			for i := range 8 {
				b := ui.ButtonBase(c.Key(i)).Width(140).Height(100).Label(fmt.Sprintf("item%d", i)).Background(ui.Hex("#333333"))
				drag.Clicked(b)
			}
		})
	}, 420, 150)
	tt.Move(200, 120)
	img := tt.Image()
	for y := 100; y < 130; y++ {
		for x := 0; x < 420; x++ {
			pixel := img.RGBAAt(x, y)
			if pixel.R > pixel.G+20 && pixel.R > pixel.B+20 {
				t.Fatalf("hidden rail painted a scrollbar at %d,%d: %v", x, y, pixel)
			}
		}
	}
	// The former scrollbar region is content, not a hidden track hit target.
	tt.Press(400, 126)
	tt.Move(350, 126)
	tt.Release(350, 126)
	if drag.Scroll.X < 49 || drag.Scroll.X > 51 {
		t.Fatalf("bottom-edge drag was intercepted by a scrollbar: %g", drag.Scroll.X)
	}
	drag.Scroll.X = 0
	tt.Frame()
	if err := tt.Click("item0"); err != nil {
		t.Fatal(err)
	}
	for range 7 {
		tt.Key(0, ui.KeyTab)
	}
	if drag.Scroll.X <= 0 {
		t.Fatal("hidden scrollbars disabled keyboard focus reveal")
	}
}
