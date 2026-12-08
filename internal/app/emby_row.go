package app

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// embyRow is one sideways shelf: where the pointer has pulled it to, and how
// far it may go. Every card of the row is draggable by the same offset, so a
// pull that starts on any poster carries the whole shelf — and a press that
// dragged is no click, which the framework keeps for us: the film under the
// pointer does not open when the pointer merely pulled the row.
type embyRow struct {
	at  ui.Point
	max float32 // how far left it may go, as a positive width
}

// attach makes el one handle of the row's drag.
func (r *embyRow) attach(el ui.Element, step float32) ui.Element {
	if r == nil || r.max <= 0 {
		return el
	}
	return el.Draggable(&r.at, ui.DraggableOptions{
		Axis:   ui.Horizontal,
		Rigid:  true,
		Bounds: &ui.Rect{X: -r.max, W: r.max},
		Snap:   embySnapToCard(r.max, step),
	})
}

// embyRowOf is key's row, made the first time it shows.
func (e *embyApp) embyRowOf(key string) *embyRow {
	if e.rows == nil {
		e.rows = map[string]*embyRow{}
	}
	r := e.rows[key]
	if r == nil {
		r = &embyRow{}
		e.rows[key] = r
	}
	return r
}

// embyDragRow is a row of cards the pointer pulls sideways: no bar, no
// scrollbar, and a throw that carries on and rests on a card's edge. w and h
// are a card's, which the clip needs before the cards are laid out.
//
// The row does not scroll: it is one strip held by an offset every card
// shares (embyRow.attach), so that the press that pulls it is the card's own
// press — a drag, not a click.
func (a *app) embyDragRow(c *ui.Context, key string, gap, w, h float32, n int, card func(i int, row *embyRow) ui.Element) ui.Element {
	r := a.emby.embyRowOf(key)
	clip := ui.Box(c.Key(key)).Height(h).Clip()
	view := clip.Bounds().W
	if view <= 0 {
		view, _ = a.roomSize(c)
	}
	total := float32(n)*w + float32(max(0, n-1))*gap
	r.max = max(0, total-view)
	// The strip is made inside the clip: an element takes its place in the
	// layout the moment it is made, so one made before the clip would take
	// the page's, and the shelf would leave the clip's height empty above it.
	clip.Children(func() {
		ui.Row(c.Key(key + "-track")).Width(total).Height(h).Gap(gap).AlignItems(ui.Start).Children(func() {
			for i := 0; i < n; i++ {
				card(i, r)
			}
		})
	})
	return clip
}

// embySnapToCard rests a thrown row on a card's edge, the way a shelf in the
// App Store comes to rest; past the end, it rests at the end.
func embySnapToCard(maxScroll, step float32) func(ui.Point) ui.Point {
	if maxScroll <= 0 || step <= 0 {
		return nil
	}
	steps := int(math.Round(float64(maxScroll / step)))
	return func(p ui.Point) ui.Point {
		i := math.Round(float64(-p.X / step))
		i = math.Max(0, math.Min(float64(steps), i))
		return ui.Point{X: -float32(i) * step}
	}
}
