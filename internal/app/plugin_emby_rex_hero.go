package app

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func init() {
	enText["推荐主视觉"] = "Featured titles"
}

// embyRexTitleMark uses the title's own transparent artwork, never a service
// logo or a poster. Text is the fallback until this source first succeeds.
// The slot has the same height before and after loading, including two-line
// text, so asynchronous artwork never moves metadata or the page's scroll end.
func (a *app) embyRexTitleMark(c *ui.Context, p *pluginApp, key string, card plugin.CatalogCard, width, maxHeight, fontSize float32) {
	title := pluginFirstNonEmpty(card.TMDBTitle, card.Title, card.ID)
	width, maxHeight = max(1, width), max(1, maxHeight)
	fontSize = max(1, fontSize)
	const lineHeight = float32(1.2)
	slot := ui.Column(c.Key(key + ":slot")).Width(width).Height(max(maxHeight, 2*fontSize*lineHeight)).Shrink(0).Justify(ui.End).AlignItems(ui.Start)
	state := ui.Local(slot, "loaded-title", func() embyRexArtState { return embyRexArtState{} })
	var sources []string
	if source := strings.TrimSpace(card.TitleLogoURL); source != "" {
		sources = []string{source}
	}
	bmp := state.bitmap(p, card, sources, false)
	slot.Children(func() {
		if bmp != nil {
			bw, bh := bmp.Size()
			scale := min(min(width, 480)/float32(bw), maxHeight/float32(bh))
			ui.Image(c.Key(key+":logo"), bmp).Size(float32(bw)*scale, float32(bh)*scale).
				Fit(ui.Contain).Label(rawStr(title)).PassThrough()
			return
		}
		rawText(c.Key(key+":text"), title).FontSize(fontSize).LineHeight(lineHeight).FontWeight(boldWeight(700)).
			TextColor(white).MaxWidth(width).MaxLines(2)
	})
}

// The hero captures the art/title region, not its independent action controls.
// Its pointer capture receives release/cancel outside the original bounds too.
type embyRexHeroDrag struct {
	down        bool
	axis        int // 0 undecided, 1 horizontal, 2 page scrolling
	x, y        float32
	startScroll float32
	offset      float32
	index       int
	exclusions  []ui.Rect
}

func (s *embyRexHeroDrag) reset() {
	s.down, s.axis, s.offset = false, 0, 0
}

func (s *embyRexHeroDrag) input(ev ui.InputEvent, p *pluginApp, bounds ui.Rect, width float32, count int) bool {
	if p == nil || ev.Button != 0 || ev.Pointer != ui.PointerMouse {
		return false
	}
	move := func() {
		dx, dy := ev.X+bounds.X-s.x, ev.Y+bounds.Y-s.y
		if s.axis == 0 && math.Hypot(float64(dx), float64(dy)) >= 8 {
			if math.Abs(float64(dx)) > math.Abs(float64(dy)) {
				s.axis = 1
			} else {
				s.axis = 2
			}
		}
		switch s.axis {
		case 1:
			if count > 1 {
				s.offset = max(-width*.9, min(width*.9, dx))
			}
		case 2:
			p.homeScroll.Y = min(p.homeScroll.MaxY, max(0, s.startScroll-dy))
		}
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		if p.settings.open || p.top() != nil {
			return false
		}
		x, y := bounds.X+ev.X, bounds.Y+ev.Y
		for _, r := range s.exclusions {
			if x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H {
				return false
			}
		}
		s.down, s.axis, s.offset = true, 0, 0
		s.x, s.y, s.startScroll, s.index = x, y, p.homeScroll.Y, p.rexHeroIndex
		p.rexHeroNext = time.Time{}
		return true
	case ui.InputPointerMove:
		if s.down {
			move()
			return true
		}
	case ui.InputPointerUp:
		if !s.down {
			return false
		}
		if !ev.Canceled {
			move()
			if s.axis == 1 && count > 1 && math.Abs(float64(s.offset)) >= float64(min(110, max(44, width*.12))) {
				delta := 1
				if s.offset > 0 {
					delta = -1
				}
				p.rexHeroIndex = (s.index + count + delta) % count
			}
		}
		s.reset()
		p.rexHeroNext = time.Time{}
		return true
	}
	return false
}

func (a *app) embyRexHeroArt(c *ui.Context, p *pluginApp, cards []plugin.CatalogCard, index int, width, offset float32) {
	if p == nil || len(cards) == 0 {
		return
	}
	for _, delta := range []int{-1, 0, 1} {
		if delta != 0 && offset == 0 {
			continue
		}
		card := p.bindPoster(cards[(index+len(cards)+delta)%len(cards)])
		key := "rex-hero-art:" + strconv.Itoa(delta)
		bmp := a.embyRexBackdropBitmap(c, p, key, card, nil)
		if bmp != nil {
			ui.Image(c.Key(key+":image"), bmp).Absolute().Top(0).Left(float32(delta)*width + offset).
				Width(width).Bottom(0).Fit(ui.Cover).PassThrough()
		}
	}
}
