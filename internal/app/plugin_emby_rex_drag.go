package app

import "github.com/egoist/mygo/ui"

const embyRexDragSlop float32 = 7

// embyRexRailState belongs to one rail, not to a card or to the window. The
// optional parent receives vertical mouse drags; touch and wheel input retain
// mygo's native scroll chaining. No Context or Element survives a frame here.
type embyRexRailState struct {
	Scroll ui.ScrollState
	parent *ui.ScrollState
	held   bool
}

type embyRexRailPress struct {
	on, blocked bool
	axis        byte
	x, y        float32
	scrollX     float32
	parentY     float32
}

// embyRexRail creates a horizontal viewport and its element-local state. Give
// the returned element a height/gap and build its children normally. Call
// drag.Clicked(button), rather than button.Clicked(), on each actionable child:
// this makes a drag starting on the card pan the rail without opening it.
// Include the work/account identity in key when the data source changes.
func embyRexRail(c *ui.Context, key string, parent *ui.ScrollState) (ui.Element, *embyRexRailState) {
	// Hide only the indicators and their hit targets. Native wheel, touch,
	// keyboard focus and accessibility scrolling remain enabled.
	rail := ui.ScrollHorizontal(c.Key(key)).Scrollbars(false)
	s := ui.Local(rail, "rex-rail", func() embyRexRailState { return embyRexRailState{} })
	s.parent = parent
	rail.TrackScroll(&s.Scroll)
	s.bind(rail, false)
	return rail, s
}

// Clicked preserves native keyboard/accessibility activation and small mouse
// clicks. A moved/canceled pointer gesture is consumed, including when its
// release returns to the card it started on. It does not start playback itself.
func (s *embyRexRailState) Clicked(button ui.Element) bool {
	if s == nil {
		return button.Clicked()
	}
	press := s.bind(button, true)
	clicked := button.Clicked() // consume even a suppressed click
	blocked := press.blocked
	_, stillPressed := button.PressedButton()
	if !stillPressed && !press.on {
		// The release has been applied by mygo, including one outside this
		// button which produced no Clicked. A later accessibility activation
		// is independent and need not begin with a pointer/key event.
		press.blocked = false
	}
	return clicked && !blocked
}

// Bind makes a non-actionable image/tile inside the rail draggable as well.
func (s *embyRexRailState) Bind(element ui.Element) {
	if s != nil {
		s.bind(element, true)
	}
}

func (s *embyRexRailState) bind(element ui.Element, content bool) *embyRexRailPress {
	press := ui.Local(element, "rex-rail-press", func() embyRexRailPress { return embyRexRailPress{} })
	element.Cursor(onOff(s.held, ui.CursorGrabbing, ui.CursorGrab))
	// Freeze the translation of the frame which installed this handler.
	// A PointerUp can deliver a final Move and Up before another layout; the
	// first event changes Scroll.X/Y but both still use the same drawn box.
	shownX, shownY := s.Scroll.X, float32(0)
	if s.parent != nil {
		shownY = s.parent.Y
	}
	element.HandleInput(func(ev ui.InputEvent) bool {
		// A later keyboard activation or native touch tap must not inherit the
		// suppression of a previous mouse drag on the same focused card.
		if ev.Kind == ui.InputKeyDown {
			if !press.on {
				press.blocked = false
			}
			return false
		}
		if ev.Kind == ui.InputPointerDown && ev.Pointer != ui.PointerMouse {
			press.blocked = false
			return false
		}
		if ev.Pointer != ui.PointerMouse || ev.Button != 0 {
			return false
		}
		x, y := ev.X, ev.Y
		// Input coordinates are relative to the moving card. Remove the
		// viewport's translation so scrolling cannot feed back into the drag.
		if content {
			x -= shownX
		}
		if s.parent != nil {
			y -= shownY
		}
		switch ev.Kind {
		case ui.InputPointerDown:
			*press = embyRexRailPress{on: true, x: x, y: y, scrollX: s.Scroll.X}
			if s.parent != nil {
				press.parentY = s.parent.Y
			}
			s.held = true
			return true // capture moves/releases even outside the viewport
		case ui.InputPointerMove, ui.InputPointerUp:
			if !press.on {
				return false
			}
			if !ev.Canceled {
				s.move(press, x-press.x, y-press.y)
			}
			if ev.Kind == ui.InputPointerUp {
				press.on, s.held = false, false
				press.blocked = press.blocked || ev.Canceled
			}
			return true
		}
		return false // wheel, keyboard, touch and zoom remain native
	})
	return press
}

func (s *embyRexRailState) move(p *embyRexRailPress, dx, dy float32) {
	if p.axis == 0 {
		ax, ay := max(dx, -dx), max(dy, -dy)
		if max(ax, ay) < embyRexDragSlop {
			return
		}
		p.blocked = true
		p.axis = 'y'
		if ax > ay {
			p.axis = 'x'
		}
	}
	if p.axis == 'x' {
		s.Scroll.X = max(0, min(s.Scroll.MaxX, p.scrollX-dx))
	} else if s.parent != nil {
		s.parent.Y = max(0, min(s.parent.MaxY, p.parentY-dy))
	}
}
