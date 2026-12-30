package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

// These are different Rex widget compositions, not skins on a single tile.
// Names/geometries come from the supplied TemplatePreviews: poster-full,
// backdrop-full, watch-progress-full, poster-wall, poster-collage,
// backdrop-feature, list, cover-wide and stack-medium.
type embyRexCardStyle string

const (
	rexPoster    embyRexCardStyle = "海报横滑"
	rexLandscape embyRexCardStyle = "横图横滑"
	rexWatch     embyRexCardStyle = "继续观看"
	rexWall      embyRexCardStyle = "双排海报墙"
	rexCollage   embyRexCardStyle = "海报拼贴"
	rexFeature   embyRexCardStyle = "横图特写"
	rexList      embyRexCardStyle = "图文列表"
	rexCompact   embyRexCardStyle = "紧凑列表"
	rexCover     embyRexCardStyle = "封面卡片"
	rexStack     embyRexCardStyle = "叠放片单"
)

var embyRexCardStyles = []embyRexCardStyle{rexPoster, rexLandscape, rexWatch, rexWall, rexCollage, rexFeature, rexList, rexCompact, rexCover, rexStack}

func init() {
	for zh, en := range map[string]string{
		"海报横滑": "Poster rail", "横图横滑": "Backdrop rail", "继续观看": "Continue watching",
		"双排海报墙": "Poster wall", "海报拼贴": "Poster collage", "横图特写": "Backdrop feature",
		"图文列表": "Artwork list", "紧凑列表": "Compact list", "封面卡片": "Cover cards", "叠放片单": "Poster stack",
		"暂无封面":    "No artwork",
		"媒体库原始顺序": "Original library order", "打开片单 · %s": "Open list · %s", "%d 部预览 · 查看全部": "%d preview titles · View all",
		"看到 %s": "Watched to %s", " · 剩余 %s": " · %s remaining", "已观看 %.0f%%": "Watched %.0f%%",
	} {
		if _, exists := enText[zh]; !exists {
			enText[zh] = en
		}
	}
}

type embyRexCardGeometry struct {
	width, height, imageHeight float32
	group                      int
}

func embyRexCardLayout(style embyRexCardStyle, width float32) embyRexCardGeometry {
	width = max(120, width)
	poster := min(float32(202), max(float32(132), (width-6*16)/7))
	wide := min(float32(366), max(float32(240), (width-3*16)/4))
	switch style {
	case rexPoster:
		return embyRexCardGeometry{poster, poster*1.5 + 52, poster * 1.5, 1}
	case rexWatch:
		return embyRexCardGeometry{wide, wide*90/151 + 52, wide * 90 / 151, 1}
	case rexLandscape:
		w := min(float32(366), max(float32(173), (width-4*16)/5))
		return embyRexCardGeometry{w, w*9/16 + 52, w * 9 / 16, 1}
	case rexFeature:
		w := min(float32(500), max(float32(300), (width-16)/2))
		return embyRexCardGeometry{w, w * 9 / 16, w * 9 / 16, 1}
	case rexWall:
		w := min(float32(160), poster)
		return embyRexCardGeometry{w, w*3 + 12, w * 1.5, 2}
	case rexCollage:
		w := min(float32(366), max(float32(280), width))
		return embyRexCardGeometry{w, w * 424 / 366, 0, 12}
	case rexList:
		return embyRexCardGeometry{min(float32(420), max(float32(300), width)), 330, 0, 4}
	case rexCompact:
		return embyRexCardGeometry{min(float32(350), max(float32(260), width)), 322, 0, 6}
	case rexCover:
		return embyRexCardGeometry{wide, wide * .58, wide * .58, 1}
	case rexStack:
		return embyRexCardGeometry{min(float32(340), max(float32(260), width)), 310, 0, 3}
	}
	return embyRexCardLayout(rexPoster, width)
}

func (a *app) pluginEmbyRexHomeSection(c *ui.Context, p *pluginApp, key string, sec plugin.FeedSection, width float32, featured bool) {
	if p == nil {
		return
	}
	a.pluginEmbyRexHomeSectionWithScroll(c, p, key, sec, width, featured, &p.homeScroll)
}

// Detail pages pass their own scroll state; a rail must never move the home
// page which happens to be underneath it in the navigation stack.
func (a *app) pluginEmbyRexHomeSectionWithScroll(c *ui.Context, p *pluginApp, key string, sec plugin.FeedSection, width float32, featured bool, parent *ui.ScrollState, planned ...embyRexCardStyle) {
	if p == nil || len(sec.Cards) == 0 {
		return
	}
	style := a.embyRexDisplay.cardStyle(sec, featured)
	if parent == &p.homeScroll {
		style = a.embyRexDisplay.cardStyle(sec, featured, p.homeSections)
	}
	if a.embyRexDisplay.Style == "" && len(planned) > 0 {
		style = planned[0]
	}
	key = fmt.Sprintf("%s:account:%d", key, p.rexAccountGen)
	section := ui.Column(c.Key(key)).Gap(12)
	section.Children(func() {
		ui.Row(c.Key(key + ":head")).AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
			ui.Row(c.Key(key + ":title")).Shrink(1).MinWidth(0).Gap(8).AlignItems(ui.Baseline).Children(func() {
				rawText(c, sec.Title).FontSize(onOff(width < 560, float32(19), 23)).FontWeight(boldWeight(700)).TextColor(white).SingleLine().Shrink(1).MinWidth(0)
			})
			ui.Box(c).Grow(1)
			if sec.More != "" {
				b := ui.ButtonBase(c.Key(key + ":more")).Height(30).PaddingX(6).Radius(15).Center().Label(tl("查看全部"))
				b.Children(func() { rawText(c, tl("查看全部")+" ›").FontSize(13).TextColor(embyRexMuted).SingleLine() })
				if b.Clicked() {
					a.pluginOpenListFor(p, sec.Title, sec.More)
				}
			}
		})
		embyRexCardsView(c, p, key, sec, width, style, parent, func(card plugin.CatalogCard) {
			a.pluginOpenCardFor(p, card)
		}, func() { a.pluginOpenListFor(p, sec.Title, sec.More) }, a.embyRexDisplay.Size)
	})
}

// embyRexCardsView takes callbacks so every composition uses identical routes
// and can be exercised with offline data, without starting a media resolver.
func embyRexCardsView(c *ui.Context, p *pluginApp, key string, sec plugin.FeedSection, width float32, style embyRexCardStyle, parent *ui.ScrollState, open func(plugin.CatalogCard), openList func(), sizes ...string) {
	size := ""
	if len(sizes) > 0 {
		size = sizes[0]
	}
	g := embyRexSizedCardLayout(style, width, size)
	if style == rexCollage {
		g.height = embyRexCollageHeight(g.width, min(g.group, len(sec.Cards)))
	}
	rail, drag := embyRexRail(c, key+":rail:"+string(style)+":"+size, parent)
	rail.Height(g.height+6).Gap(16).Padding(3, 4).Children(func() {
		for first := 0; first < len(sec.Cards); first += g.group {
			end := min(len(sec.Cards), first+g.group)
			cards := sec.Cards[first:end]
			itemKey := fmt.Sprintf("%s:group:%d:%s:%s", key, first, style, pluginFirstNonEmpty(cards[0].ID, cards[0].Title))
			switch style {
			case rexWall:
				ui.Column(c.Key(itemKey)).Width(g.width).Gap(12).Children(func() {
					for i, raw := range cards {
						card := p.bindPoster(raw)
						b := embyRexCardButton(c, fmt.Sprintf("%s:%d:%s", itemKey, i, card.ID), card.Title, g.width, g.imageHeight, 5)
						b.Children(func() { embyRexArtwork(c, p, "art", card, false, g.width, g.imageHeight, 5) })
						if drag.Clicked(b) {
							open(card)
						}
					}
				})
			case rexCollage:
				embyRexCollageCard(c, p, itemKey, sec.Title, cards, g, drag, open)
			case rexList, rexCompact:
				if sec.Type == "weekly" && style == rexList {
					embyHomeWeeklyGroup(c, p, itemKey, cards, g, drag, open)
				} else {
					embyRexListCard(c, p, itemKey, sec.Title, cards, first, g, style == rexCompact, drag, open)
				}
			case rexStack:
				embyRexStackCard(c, p, itemKey, sec, g, drag, openList)
				return // one real list, with a three-poster preview, not copies
			default:
				card := p.bindPoster(cards[0])
				b := embyRexWorkCard(c, p, itemKey, card, g, style)
				if drag.Clicked(b) {
					open(card)
				}
			}
		}
	})
}

func embyRexCardButton(c *ui.Context, key, title string, w, h, radius float32) ui.Element {
	return ui.ButtonBase(c.Key(key)).Width(w).Height(h).Shrink(0).Radius(radius).
		FocusRingColor(white).FocusRingOffset(-3).Label(rawStr(title)).Tooltip(rawStr(title))
}

// Artwork remains fixed-aspect even when absent. It never loads the supplied
// reference pictures as pretend library media; only this card's URLs are used.
func embyRexArtwork(c *ui.Context, p *pluginApp, key string, card plugin.CatalogCard, landscape bool, w, h, radius float32) ui.Element {
	art := ui.Box(c.Key(key)).Width(w).Height(h).Radius(radius).Clip().Background(ui.Hex("#1C1C1E")).Border(1, ui.RGBA(255, 255, 255, .1))
	art.Children(func() {
		url := card.PosterURL
		if landscape {
			url = pluginFirstNonEmpty(card.BackdropURL, card.PosterURL)
		}
		var bmp *ui.Bitmap
		if p != nil && p.img != nil && url != "" {
			bmp = p.img.getSized(url, onOff(landscape, wideCoverEdge, coverEdge))
		}
		if bmp != nil {
			ui.Image(c, bmp).Absolute().Left(0).Top(0).Right(0).Bottom(0).Fit(ui.Cover)
		} else {
			ui.Column(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().Gap(5).Children(func() {
				ui.Icon(c, iconFilm).Size(min(float32(26), w*.22), min(float32(26), w*.22)).TextColor(ui.RGBA(235, 235, 245, .35))
				if w >= 100 {
					rawText(c, tl("暂无封面")).FontSize(11).TextColor(embyRexMuted).SingleLine()
				}
			})
		}
	})
	return art
}

func embyRexWorkCard(c *ui.Context, p *pluginApp, key string, card plugin.CatalogCard, g embyRexCardGeometry, style embyRexCardStyle) ui.Element {
	title := pluginFirstNonEmpty(card.Title, card.ID)
	b := embyRexCardButton(c, key, title, g.width, g.height, onOff(style == rexCover, float32(20), 13))
	b.Children(func() {
		if style == rexFeature || style == rexCover {
			embyRexArtwork(c, p, "art", card, true, g.width, g.height, onOff(style == rexCover, float32(20), 13))
			ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(onOff(style == rexCover, float32(20), 13)).Clip().
				Gradient(ui.RGBA(0, 0, 0, onOff(style == rexCover, float32(.28), 0)), ui.RGBA(0, 0, 0, .88), 180)
			if style == rexCover {
				ui.Column(c.Key("cover-title")).Absolute().Left(18).Right(18).Top(16).Bottom(16).Center().Gap(6).Children(func() {
					shown := false
					if p != nil && p.img != nil && card.TitleLogoURL != "" {
						if logo := p.img.getSized(card.TitleLogoURL, 360); logo != nil {
							ui.Image(c, logo).Width(g.width * .62).Height(g.height * .42).Fit(ui.Contain)
							shown = true
						}
					}
					if !shown {
						rawText(c, title).FontSize(23).FontWeight(boldWeight(700)).TextColor(white).MaxLines(2).MaxWidth(g.width - 36)
					}
					rawText(c, embyRexMetaBase(card)).FontSize(11).TextColor(ui.RGBA(255, 255, 255, .7)).SingleLine().MaxWidth(g.width - 36)
				})
			} else {
				ui.Column(c.Key("feature-copy")).Absolute().Left(g.width * .0465).Right(g.width * .0465).Bottom(16).Gap(4).Children(func() {
					embyRexCardRating(c, card, 12)
					rawText(c, title).FontSize(22).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
					rawText(c, embyRexMetaBase(card)).FontSize(12).TextColor(ui.RGBA(255, 255, 255, .65)).SingleLine()
					if card.Description != "" && g.width >= 340 {
						rawText(c, card.Description).FontSize(12).TextColor(ui.RGBA(255, 255, 255, .6)).MaxLines(2)
					}
				})
			}
			return
		}
		ui.Column(c.Key("body")).Width(g.width).Gap(8).Children(func() {
			art := ui.Box(c.Key("image")).Width(g.width).Height(g.imageHeight).Radius(onOff(style == rexPoster, float32(12), 13)).Clip()
			art.Children(func() {
				embyRexArtwork(c, p, "art", card, style != rexPoster, g.width, g.imageHeight, onOff(style == rexPoster, float32(12), 13))
				if style == rexWatch {
					ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(70).Gradient(ui.Transparent, ui.RGBA(0, 0, 0, .85), 180)
					if text := embyRexWatchTime(card); text != "" {
						rawText(c, tl(text)).Absolute().Left(10).Right(10).Bottom(20).FontSize(12).TextColor(white).SingleLine()
					}
					if embyRexHasProgress(card) {
						ui.Box(c.Key("progress-track")).Absolute().Left(10).Right(10).Bottom(10).Height(2).Radius(1).Background(ui.RGBA(255, 255, 255, .33)).Children(func() {
							ui.Box(c.Key("progress-fill")).Width(max(0, (g.width-20)*float32(embyRexProgress(card)))).Height(2).Background(white)
						})
					}
				}
				if specs := embyRexSpecs(card); specs != "" {
					rawText(c, specs).Absolute().Left(8).Top(8).Padding(3, 5).Radius(5).Background(ui.RGBA(0, 0, 0, .55)).FontSize(9).TextColor(white).SingleLine().MaxWidth(g.width - 16)
				}
			})
			ui.Column(c.Key("copy")).Gap(3).PaddingX(1).Children(func() {
				rawText(c, title).FontSize(13).FontWeight(boldWeight(600)).TextColor(white).SingleLine().MaxWidth(g.width - 2)
				ui.Row(c).Gap(5).AlignItems(ui.Baseline).Children(func() {
					meta := embyRexMetaBase(card)
					if style == rexWatch {
						meta = pluginFirstNonEmpty(card.Remarks, meta)
					}
					if meta != "" {
						rawText(c, meta).FontSize(11).TextColor(embyRexMuted).SingleLine().Shrink(1).MinWidth(0)
					}
					if style != rexWatch {
						embyRexCardRating(c, card, 11)
					}
				})
			})
		})
	})
	return b
}

func embyRexCardRating(c *ui.Context, card plugin.CatalogCard, size float32) {
	if score := strings.TrimSpace(pluginFirstNonEmpty(card.TMDBRating, card.Score)); score != "" && score != "0" && score != "0.0" {
		rawText(c, "★ "+score).FontSize(size).TextColor(ui.Hex("#FFC700")).SingleLine().Shrink(0)
	}
}

func embyRexCollageHeight(width float32, count int) float32 {
	rows := max(1, (count+3)/4)
	return (float32(rows-1)*129.625 + 110.625 + 54) * width / 366
}

func embyRexCollageCard(c *ui.Context, p *pluginApp, key, title string, cards []plugin.CatalogCard, g embyRexCardGeometry, drag *embyRexRailState, open func(plugin.CatalogCard)) {
	g.height = embyRexCollageHeight(g.width, len(cards))
	panel := ui.Box(c.Key(key)).Width(g.width).Height(g.height).Shrink(0).Radius(20).Clip().Background(ui.Hex("#222222")).Border(1, ui.RGBA(255, 255, 255, .1))
	drag.Bind(panel)
	panel.Children(func() {
		scale := g.width / 366
		// The template's staggered 2:3 mosaic tiles. Missing entries remain
		// absent rather than repeating posters to manufacture a collection.
		for i, raw := range cards {
			card := p.bindPoster(raw)
			row, col := i/4, i%4
			x := (float32(col)*92.75 + []float32{-8, 12, -6}[row]) * scale
			y := (float32(row)*129.625 + 6) * scale
			w, h := 73.75*scale, 110.625*scale
			b := embyRexCardButton(c, fmt.Sprintf("tile:%d:%s", i, card.ID), card.Title, w, h, 7).Absolute().Left(x).Top(y)
			b.Children(func() { embyRexArtwork(c, p, "art", card, false, w, h, 7) })
			if drag.Clicked(b) {
				open(card)
			}
		}
		ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(80*scale).Gradient(ui.Transparent, ui.RGBA(0, 0, 0, .9), 180)
		rawText(c, title).Absolute().Left(16).Right(16).Bottom(18).FontSize(20).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
	})
}

func embyRexListCard(c *ui.Context, p *pluginApp, key, title string, cards []plugin.CatalogCard, start int, g embyRexCardGeometry, compact bool, drag *embyRexRailState, open func(plugin.CatalogCard)) {
	panel := ui.Column(c.Key(key)).Width(g.width).Height(g.height).Shrink(0).Padding(16).Gap(onOff(compact, float32(4), 6)).Radius(20).Clip().Background(ui.Hex("#1C1C1E")).Border(1, ui.RGBA(255, 255, 255, .1))
	drag.Bind(panel)
	panel.Children(func() {
		rawText(c, title).FontSize(15).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
		if compact {
			rawText(c, tl("媒体库原始顺序")).FontSize(10).TextColor(embyRexMuted).SingleLine()
		}
		for i, raw := range cards {
			card := p.bindPoster(raw)
			b := embyRexCardButton(c, fmt.Sprintf("row:%d:%s", i, card.ID), card.Title, g.width-32, onOff(compact, float32(34), 58), 7)
			b.Row().AlignItems(ui.Center).Gap(9).Children(func() {
				if compact {
					rawText(c, fmt.Sprintf("%02d", start+i+1)).Width(24).FontSize(15).Italic().TextColor(embyRexMuted).SingleLine()
				} else {
					embyRexArtwork(c, p, "thumb", card, true, 72, 46, 7)
				}
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
					rawText(c, card.Title).FontSize(12).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
					if !compact {
						rawText(c, embyRexMetaBase(card)).FontSize(10).TextColor(embyRexMuted).SingleLine()
					}
				})
				embyRexCardRating(c, card, 11)
			})
			if drag.Clicked(b) {
				open(card)
			}
			if i < len(cards)-1 {
				ui.Box(c).Height(1).FillWidth().Background(ui.RGBA(255, 255, 255, .06))
			}
		}
	})
}

func embyRexStackCard(c *ui.Context, p *pluginApp, key string, sec plugin.FeedSection, g embyRexCardGeometry, drag *embyRexRailState, openList func()) {
	b := embyRexCardButton(c, key, tl("打开片单 · "+sec.Title), g.width, g.height, 20).Clip().Background(ui.Hex("#1C1C1E")).Border(1, ui.RGBA(255, 255, 255, .1))
	b.Children(func() {
		stackH := g.height * .65
		frontW := stackH * .75
		for i := min(3, len(sec.Cards)) - 1; i >= 0; i-- {
			card := p.bindPoster(sec.Cards[i])
			scale := 1 - float32(i)*.1
			w, h := frontW*scale, stackH*scale
			ui.Box(c.Key(fmt.Sprintf("cover:%d", i))).Absolute().Left(g.width*.5-w/2+float32(i)*18-18).Top(18+(stackH-h)/2).Width(w).Height(h).
				Shadow(0, 5, 14, 0, ui.RGBA(0, 0, 0, .4)).Children(func() { embyRexArtwork(c, p, "art", card, false, w, h, 10) })
		}
		ui.Column(c).Absolute().Left(16).Right(16).Bottom(20).Gap(5).AlignItems(ui.Center).Children(func() {
			rawText(c, sec.Title).FontSize(17).FontWeight(boldWeight(600)).TextColor(white).SingleLine().MaxWidth(g.width - 32)
			rawText(c, fmt.Sprintf(tl("%d 部预览 · 查看全部"), len(sec.Cards))).FontSize(11).TextColor(embyRexMuted).SingleLine()
		})
	})
	if drag.Clicked(b) && sec.More != "" && openList != nil {
		openList()
	}
}

// Kept for call sites that want one work card rather than a whole shelf.
func (a *app) pluginEmbyRexHomeCard(c *ui.Context, p *pluginApp, key string, raw plugin.CatalogCard, w, h float32, landscape, watching bool) {
	style := rexPoster
	if landscape {
		style = rexLandscape
	}
	if watching {
		style = rexWatch
	}
	g := embyRexCardLayout(style, w)
	g.width, g.height = w, h
	g.imageHeight = h - 52
	card := p.bindPoster(raw)
	if b := embyRexWorkCard(c, p, key, card, g, style); b.Clicked() {
		a.pluginOpenCardFor(p, card)
	}
}

func embyRexHasProgress(card plugin.CatalogCard) bool {
	return card.Watched || embyRexPositiveFinite(card.ProgressPercent) || embyRexPositiveFinite(card.PositionSec)
}

func embyRexPositiveFinite(n float64) bool {
	return n > 0 && !math.IsNaN(n) && !math.IsInf(n, 0)
}

func embyRexProgress(card plugin.CatalogCard) float64 {
	if card.Watched {
		return 1
	}
	if embyRexPositiveFinite(card.ProgressPercent) {
		return min(1, card.ProgressPercent/100)
	}
	if embyRexPositiveFinite(card.PositionSec) && embyRexPositiveFinite(card.DurationSec) {
		return min(1, card.PositionSec/card.DurationSec)
	}
	return 0
}

func embyRexWatchTime(card plugin.CatalogCard) string {
	if card.Watched {
		return "已看完"
	}
	if card.PositionSec > 0 && !math.IsInf(card.PositionSec, 0) && !math.IsNaN(card.PositionSec) {
		text := "看到 " + clock(time.Duration(card.PositionSec)*time.Second)
		if card.DurationSec >= card.PositionSec && !math.IsInf(card.DurationSec, 0) {
			text += " · 剩余 " + clock(time.Duration(card.DurationSec-card.PositionSec)*time.Second)
		}
		return text
	}
	if p := embyRexProgress(card); p > 0 {
		return fmt.Sprintf("已观看 %.0f%%", p*100)
	}
	return "" // NextUp and missing progress are not fabricated as zero progress.
}
