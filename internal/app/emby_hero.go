package app

import (
	"fmt"
	"time"

	"douyin/internal/emby"
	"github.com/egoist/mygo/ui"
)

// The slideshow at the top of a page: one wide picture at a time, the film's
// own logo resting in its lower left, turning by itself every few seconds and
// by hand on its dots. The whole picture is the way in — a click opens the
// film's page — so there is no button over it: a banner with a play button in
// it is a banner with a hole in the middle of the picture.

const (
	embyHeroMax    float32 = 360   // a wide window holds it no taller
	embyHeroMin    float32 = 200   // a narrow one no shorter
	embyHeroShare  float32 = 0.275 // and its height follows the window's width
	embyHeroSlides         = 8     // how many pictures it may show
	embyHeroEvery          = 9 * time.Second
	embyHeroWidth          = 1280 // the widest backdrop asked for
)

// embySlide is one picture: what it draws and the page it opens.
type embySlide struct {
	key      string
	backdrop string
	logo     string // the film's own name art, "" when the server holds none
	title    string
	meta     string
	overview string
	open     func()
}

// embyHero is the slideshow's place: the pictures, which shows, and the timer
// that turns it. It lives on the emby app so a page keeps its picture while
// another is open.
type embyHero struct {
	slides []embySlide
	idx    int
	owner  string // the page that fills it, "home" or "disc"
	gen    int
	timer  bool
	hover  bool
}

// embyHeroShown is whether the page owner fills is the one on screen, which
// is when the slideshow may turn.
func (a *app) embyHeroShown(e *embyApp, owner string) bool {
	if a.mode != modeEmby || a.emby != e || len(e.stack) > 0 {
		return false
	}
	switch owner {
	case "home":
		return e.root == embyRootHome
	case "disc":
		return e.root == embyRootDiscover
	}
	return false
}

// embyHeroTurn arms the timer for the picture showing. It fires once: the
// build that draws the next picture arms the next. A pointer resting on the
// slideshow holds it.
func (a *app) embyHeroTurn(e *embyApp, owner string, n int) {
	h := &e.hero
	if n < 2 || h.timer || h.hover {
		return
	}
	h.timer = true
	gen, own := h.gen, owner
	time.AfterFunc(embyHeroEvery, func() {
		a.post(func() {
			if e.hero.gen != gen || e.hero.owner != own {
				return
			}
			e.hero.timer = false
			if !a.embyHeroShown(e, own) {
				return
			}
			e.hero.idx = (e.hero.idx + 1) % n
		})
	})
}

// embyHeroOpts is how a page wants its pictures drawn.
type embyHeroOpts struct {
	// Height overrides the window's own height, for a page whose banner is
	// the page's head rather than one block of it.
	Height float32
	// Bleed runs the picture to the window's sides and its top, with no
	// corner and no inset: the picture becomes the page, which is where a
	// backdrop shows what it has.
	Bleed bool
	// Words draws the line under the name and the synopsis. The home page's
	// slideshow says nothing but the name: a front page is a picture.
	Words bool
}

// embyHeroView draws the picture showing of the slides.
func (a *app) embyHeroView(c *ui.Context, e *embyApp, owner string, slides []embySlide, o embyHeroOpts) {
	if len(slides) == 0 {
		return
	}
	h := &e.hero
	if h.owner != owner {
		h.owner, h.idx, h.gen = owner, 0, h.gen+1
	}
	h.slides = slides
	if h.idx < 0 || h.idx >= len(slides) {
		h.idx = 0
	}
	winW, _ := a.roomSize(c)
	hh := o.Height
	if hh <= 0 {
		hh = min(embyHeroMax, max(embyHeroMin, winW*embyHeroShare))
	}
	s := slides[h.idx]
	key := "emby-hero:" + owner

	box := ui.Box(c.Key(key)).Height(hh).Clip().Background(pal.well)
	if o.Bleed {
		box.FillWidth()
	} else {
		box.Radius(appleRPanel)
	}
	box.Children(func() {
		btn := ui.ButtonBase(c.Key(key + "/open")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
			FocusRing(false).Label(tl(s.title))
		hover := btn.Hovered()
		btn.Children(func() {
			if bmp := a.embyHeroImg(s.backdrop); bmp != nil {
				img := ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				if hover {
					img.Opacity(1)
				} else {
					img.Opacity(0.94)
				}
			}
			// A corner of shade under the words, so the name stands on a
			// ground of its own whatever the picture behind it is doing.
			ui.Box(c).Absolute().Top(0).Left(0).Bottom(0).Width(winW * 0.62).
				LinearGradient(ui.LinearGradient{From: ui.RGBA(0, 0, 0, 0.44), To: ui.RGBA(0, 0, 0, 0), Angle: 90})
			// One ramp, from the page's own colour up into the picture: the
			// banner is the page, not a card standing on it, so there is no
			// second scrim to see the edge of.
			ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(hh*0.72).
				Gradient(ui.RGBA(0, 0, 0, 0), pal.bg, 180)
			ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(hh * 0.05).Background(pal.bg)
			meta, overview := "", ""
			if o.Words {
				meta, overview = s.meta, s.overview
			}
			a.embyTitleBlock(c, key+"/words", s.logo, s.title, meta, overview, hh, winW)
		})
		if btn.Clicked() && s.open != nil {
			s.open()
		}
		a.embyHeroDots(c, e, owner, len(slides), h.idx, hh)
	})
	h.hover = box.Hovered()
	a.embyHeroTurn(e, owner, len(slides))
}

// embyHeroDots are the pictures' count and which shows: a dot per picture
// under the ramp, and a dot taken shows that picture.
func (a *app) embyHeroDots(c *ui.Context, e *embyApp, owner string, n, cur int, hh float32) {
	if n < 2 {
		return
	}
	ui.Row(c.Key("emby-hero-dots:" + owner)).Absolute().Right(26).Bottom(22).Gap(6).
		AlignItems(ui.Center).Children(func() {
		for i := 0; i < n; i++ {
			on := i == cur
			b := ui.ButtonBase(c.Key("emby-hero-dot:"+owner+":"+fmt.Sprint(i))).
				Size(onOff(on, float32(18), float32(7)), 7).Radius(4).FocusRing(false).
				Background(onOff(on, ui.RGBA(255, 255, 255, 0.96), ui.RGBA(255, 255, 255, 0.42))).
				Label(tl("第 " + fmt.Sprint(i+1) + " 张"))
			if b.Clicked() {
				e.hero.idx = i
				e.hero.timer = false
				e.hero.gen++
			}
		}
	})
}

// embySlidesFromHome is the home page's pictures: the newest films and series
// that have a backdrop, so the slideshow never shows a bare card.
func (a *app) embySlidesFromHome(e *embyApp) []embySlide {
	seen := map[string]bool{}
	out := make([]embySlide, 0, embyHeroSlides)
	add := func(it emby.Item) {
		if len(out) >= embyHeroSlides || it.ID == "" || seen[it.ID] {
			return
		}
		if it.Type != "Movie" && it.Type != "Series" && it.Type != "BoxSet" {
			return
		}
		bg := e.svc.ImageURL(it, "backdrop", embyHeroWidth)
		if bg == "" {
			return
		}
		seen[it.ID] = true
		item := it
		out = append(out, embySlide{
			key:      item.ID,
			backdrop: bg,
			logo:     e.svc.ImageURL(item, "logo", embyArtLogoEdge),
			title:    embyItemTitle(item),
			meta:     embyItemMeta(item),
			overview: item.Overview,
			open:     func() { a.embyOpenDetail(item) },
		})
	}
	for _, it := range e.home.latest {
		add(it)
	}
	for _, it := range e.home.resume {
		add(it)
	}
	for _, it := range e.home.favorites {
		add(it)
	}
	return out
}

// embySlidesFromFeed is 发现's pictures: what the feeds put first, with the
// wide pictures TMDB keeps for them. A film the library holds shows its own
// logo and backdrop, so the page recommends with the server's own art.
func (a *app) embySlidesFromFeed(e *embyApp) []embySlide {
	s := e.disc.shelves["trending"]
	if s == nil || len(s.items) == 0 {
		return nil
	}
	cli := a.rexCli()
	seen := map[int]bool{}
	out := make([]embySlide, 0, embyHeroSlides)
	for _, it := range s.items {
		if len(out) >= embyHeroSlides {
			break
		}
		bg := cli.Backdrop(it, 1280)
		if bg == "" || seen[it.ID] {
			continue
		}
		seen[it.ID] = true
		item := it
		slide := embySlide{
			key:      fmt.Sprint(item.ID),
			backdrop: bg,
			title:    item.Title,
			meta:     rexCardMeta(item),
			overview: item.Description,
			open:     func() { a.embyOpenRexDetail(item) },
		}
		if hit := a.rexHitOf(item); hit != nil {
			if bg := e.svc.ImageURL(*hit, "backdrop", embyHeroWidth); bg != "" {
				slide.backdrop = bg
			}
			slide.logo = e.svc.ImageURL(*hit, "logo", embyArtLogoEdge)
		}
		out = append(out, slide)
	}
	return out
}
