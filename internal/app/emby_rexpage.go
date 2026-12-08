package app

import (
	"strconv"
	"strings"

	"douyin/internal/emby"
	"douyin/internal/rex"
	"github.com/egoist/mygo/ui"
)

// 发现's titles are pages of their own, built from what the feeds know: the
// wide picture, the film's own name art when the library holds it, what the
// ratings say, and — the reason the page exists — whether the server has the
// film at all, with the way to it when it does.

// embyOpenRexDetail opens a feed title's page, and asks the library whether it
// holds the film while the page is up.
func (a *app) embyOpenRexDetail(it rex.Item) {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	a.embyStopPlayer()
	title := it
	e.push(&embyPage{kind: embyPageRex, rex: &title})
	a.embyLookupRex(title)
}

// embyRexDetailView is a feed title's page.
func (a *app) embyRexDetailView(c *ui.Context) {
	e := a.emby
	p := e.top()
	if p == nil || p.rex == nil {
		return
	}
	it := *p.rex
	winW, _ := a.roomSize(c)
	inset := embyPageInset(winW)
	hit := a.rexHitOf(it)
	ui.Scroll(c.Key("emby-rex-detail")).Grow(1).Padding(10, inset+barGutter, 40, inset).Gap(appleSpaceLn).Children(func() {
		a.embyRexHero(c, e, it, hit)
		ui.Row(c.Key("emby-rex-facts")).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			if r := it.RatingText(); r != "" {
				a.embyFact(c, "评分 "+r, true)
			}
			if it.VoteCount > 0 {
				a.embyFact(c, "评分人数 "+strconv.Itoa(it.VoteCount), false)
			}
			if it.Rank > 0 {
				a.embyFact(c, "榜内第 "+strconv.Itoa(it.Rank), false)
			}
			if y := it.Year(); y > 0 {
				a.embyFact(c, strconv.Itoa(y), false)
			}
			if it.MediaType != "" {
				a.embyFact(c, onOff(it.IsSeries(), "剧集", "电影"), false)
			}
			if it.SeasonInfo != "" {
				a.embyFact(c, it.SeasonInfo, false)
			}
		})
		if it.Genres != "" {
			ui.Text(c, tl(it.Genres)).FontSize(appleCaption).TextColor(pal.muted).SingleLine()
		}
		a.embyRexAvailability(c, e, it, hit)
		if it.Description != "" {
			ui.Text(c, tl(it.Description)).FontSize(appleBody).LineHeight(1.6).TextColor(pal.muted).MaxLines(24)
		}
		if it.BgmURL != "" {
			if a.embyTextAction(c, "emby-rex-bgm", "在 Bangumi 看这一部") {
				c.OpenURL(it.BgmURL)
			}
		}
	})
}

// embyRexHero is the page's banner: the feed's wide picture, taken down into
// the page by the same ramp the slideshow uses, with the film's own name art
// over it once the library is known to hold it.
func (a *app) embyRexHero(c *ui.Context, e *embyApp, it rex.Item, hit *emby.Item) {
	winW, _ := a.roomSize(c)
	h := min(float32(420), max(float32(260), winW*0.3))
	bg := a.rexCli().Backdrop(it, 1280)
	logo := ""
	if hit != nil {
		if url := e.svc.ImageURL(*hit, "backdrop", embyHeroWidth); url != "" {
			bg = url
		}
		logo = e.svc.ImageURL(*hit, "logo", embyArtLogoEdge)
	}
	box := ui.Box(c.Key("emby-rex-hero")).Height(h).Radius(appleRPanel).Clip().Background(pal.well)
	box.Children(func() {
		if bg != "" {
			if bmp := a.embyHeroImg(bg); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
			}
		}
		ui.Box(c).Absolute().Top(0).Left(0).Bottom(0).Width(winW * 0.62).
			LinearGradient(ui.LinearGradient{From: ui.RGBA(0, 0, 0, 0.44), To: ui.RGBA(0, 0, 0, 0), Angle: 90})
		ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(h*0.86).
			Gradient(ui.RGBA(0, 0, 0, 0), pal.bg, 180)
		ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(h * 0.05).Background(pal.bg)
		a.embyTitleBlock(c, "emby-rex-words", logo, it.Title, rexCardMeta(it), "", h, winW)
	})
}

// embyRexAvailability is the page's answer to the only question a feed cannot
// answer: whether the server has the film, and the way into it when it does.
func (a *app) embyRexAvailability(c *ui.Context, e *embyApp, it rex.Item, hit *emby.Item) {
	panel := ui.Column(c.Key("emby-rex-have")).Padding(14, 16).Radius(appleRCard).
		Border(1, pal.cardBorder).Background(pal.raised).Gap(10)
	panel.Children(func() {
		switch {
		case hit == nil && !a.rexLookedUp(it):
			ui.Row(c.Key("emby-rex-have-wait")).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconRefresh).Size(14, 14).TextColor(pal.faint)
				ui.Text(c, tl("正在查你的库…")).FontSize(appleBody).TextColor(pal.faint)
			})
		case hit != nil:
			ui.Row(c.Key("emby-rex-have-row")).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconCheck).Size(15, 15).TextColor(pal.accent)
				ui.Column(c).Gap(1).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, tl("你的 Emby 库里有这一部")).FontSize(appleBody).FontWeight(600).
						TextColor(pal.strong).SingleLine()
					ui.Text(c, tl(hit.Name)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
				})
				if tvPrimaryButton(c, "emby-rex-open", "打开", 34) {
					a.embyOpenDetail(*hit)
				}
			})
		default:
			ui.Row(c.Key("emby-rex-miss")).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconInfo).Size(15, 15).TextColor(pal.faint)
				ui.Column(c).Gap(1).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, tl("你的 Emby 库里没有这一部")).FontSize(appleBody).FontWeight(600).
						TextColor(pal.muted).SingleLine()
					ui.Text(c, tl("订阅里有，服务器上还没有。")).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
				})
				if a.embyGhostButton(c, "emby-rex-search", "在库里搜", iconSearch) {
					a.embySearch(it.Title)
				}
			})
		}
	})
}

// rexLookedUp is whether the library has been asked about the title already,
// so a page says it is asking rather than that it has nothing.
func (a *app) rexLookedUp(it rex.Item) bool {
	e := a.emby
	if e == nil || e.disc.hits == nil {
		return false
	}
	h := e.disc.hits[it.Title]
	return h != nil && h.done
}

// embyRexTitleKey indexes the library's answer by the title asked of it.
func embyRexTitleKey(title string) string {
	return strings.TrimSpace(title)
}
