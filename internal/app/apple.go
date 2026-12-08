package app

import (
	"strings"

	"douyin/internal/emby"
	"douyin/internal/rex"
	"github.com/egoist/mygo/ui"
)

// Apple's design language, as the Emby pages take it: one type scale, one set
// of corner radii, materials that read as translucent instead of painted, and
// controls that answer the pointer with a short, eased move. The numbers are
// the ones Apple's own documentation gives a macOS window: a 13 pt body, a 15
// pt headline, a 22 pt title and a 32 pt large title, corners from 10 to 22
// and a 4 pt spacing grid.
const (
	appleR       float32 = 10 // a control: chip, field, button
	appleRCard   float32 = 14 // a poster or a picture
	appleRPanel  float32 = 20 // a sheet, a hero, a module card
	appleSpace   float32 = 16
	appleSpaceLn float32 = 28 // between sections

	appleBody     float32 = 13
	appleHeadline float32 = 15
	appleTitle    float32 = 22
	appleLarge    float32 = 32
	appleCaption  float32 = 11.5
)

// appleLargeTitle is a page's title, as iOS and macOS show one: large, tight,
// with a quiet line under it.
func appleLargeTitle(c *ui.Context, title, subtitle string) {
	ui.Column(c.Key("apple-large-title")).Gap(4).Children(func() {
		ui.Text(c, tl(title)).FontSize(appleLarge).FontWeight(700).TextColor(pal.strong).SingleLine()
		if subtitle != "" {
			ui.Text(c, tl(subtitle)).FontSize(appleBody).TextColor(pal.muted).SingleLine()
		}
	})
}

// appleSectionHead is a section's title with, where there is more, the way to
// it: "查看全部" and a chevron, as App Store rows end.
func (a *app) appleSectionHead(c *ui.Context, key, title, subtitle string, more func()) {
	ui.Row(c.Key("apple-head:" + key)).AlignItems(ui.End).Gap(8).Children(func() {
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, tl(title)).FontSize(appleTitle - 3).FontWeight(700).TextColor(pal.strong).SingleLine()
			if subtitle != "" {
				ui.Text(c, tl(subtitle)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
			}
		})
		if more != nil {
			b := ui.ButtonBase(c.Key("apple-more:" + key)).Height(24).PaddingX(4).Row().Gap(2).AlignItems(ui.Center).
				FocusRing(false).Label(tl(title + "：查看全部"))
			b.Children(func() {
				ui.Text(c, tl("查看全部")).FontSize(appleCaption + 0.5).FontWeight(600).
					TextColor(onOff(b.Hovered(), pal.accent, pal.muted)).SingleLine()
				ui.Icon(c, iconNext).Size(11, 11).TextColor(onOff(b.Hovered(), pal.accent, pal.faint))
			})
			if b.Clicked() {
				more()
			}
		}
	})
}

// appleSegmented is a segmented control as iOS draws one: a filled track, the
// chosen segment a raised pill that slides under the pointer, every segment a
// press. It replaces a row of chips where the choices are few and exclusive.
func (a *app) appleSegmented(c *ui.Context, key string, labels []string, cur int, onPick func(int)) {
	track := ui.Row(c.Key(key)).Padding(2).Gap(2).Radius(appleR).AlignItems(ui.Center).
		Background(onOff(pal.dark, ui.RGBA(255, 255, 255, 0.08), ui.RGBA(17, 20, 30, 0.06))).
		Border(1, pal.hairline)
	track.Children(func() {
		for i, label := range labels {
			i, label := i, label
			on := i == cur
			b := ui.ButtonBase(c.Key(key + ":" + strconvItoa(i))).Height(26).PaddingX(11).Radius(appleR - 3).Center().
				FocusRing(false).Label(tl(label))
			switch {
			case on:
				b.Background(onOff(pal.dark, ui.Hex("#4a4a4f"), ui.Hex("#ffffff")))
				if !pal.dark {
					b.Shadow(0, 1, 3, 0, ui.RGBA(15, 23, 42, 0.12))
				}
			case b.Hovered():
				b.Background(pal.press)
			}
			b.Children(func() {
				ui.Text(c, tl(label)).FontSize(appleCaption + 1).FontWeight(onOff(on, 600, 500)).
					TextColor(onOff(on, onOff(pal.dark, white, pal.strong), pal.muted)).SingleLine()
			})
			if b.Clicked() && !on {
				onPick(i)
			}
		}
	})
}

// embyWordmark is MyEmby's lockup: the badge, the name set tight as a
// wordmark rather than as a title, and what the mode is for under it.
func (a *app) embyWordmark(c *ui.Context, size float32) {
	ui.Row(c.Key("emby-wordmark")).Gap(size * 0.32).AlignItems(ui.Center).Children(func() {
		ui.Image(c, embyLogo).Size(size, size)
		ui.Column(c).Gap(2).Children(func() {
			ui.Text(c, "MyEmby").FontSize(size * 0.5).FontWeight(700).LetterSpacing(-size * 0.014).
				TextColor(pal.strong).SingleLine()
			ui.Text(c, tl("你的电影与剧集")).FontSize(max(11, size*0.2)).FontWeight(500).
				TextColor(pal.muted).SingleLine()
		})
	})
}

// appleMaterial is the surface a card floats on: a translucent fill, a hairline
// and a soft shadow, so that the picture behind reads through it a little.
func appleMaterial(e ui.Element, radius float32) ui.Element {
	return e.Radius(radius).Background(onOff(pal.dark, ui.RGBA(28, 28, 32, 0.72), ui.RGBA(255, 255, 255, 0.82))).
		Border(0.5, onOff(pal.dark, ui.RGBA(255, 255, 255, 0.1), ui.RGBA(15, 23, 42, 0.08))).
		Shadow(0, 8, 22, -10, onOff(pal.dark, ui.RGBA(0, 0, 0, 0.5), ui.RGBA(15, 23, 42, 0.16)))
}

// strconvItoa keeps apple.go free of a strconv import for one call.
func strconvItoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [8]byte
	n := len(b)
	for i > 0 {
		n--
		b[n] = byte('0' + i%10)
		i /= 10
	}
	return string(b[n:])
}

// rexPosterCard is one poster of a 发现 module: Apple's card — 2:3 art with a
// gentle radius, the title under it, the year and the rating quiet, and the
// whole card rising a little under the pointer.
func (a *app) rexPosterCard(c *ui.Context, key string, cli *rex.Client, it rex.Item, width float32, onOpen func()) ui.Element {
	return a.rexPosterCardIn(c, key, cli, it, width, nil, onOpen)
}

// rexPosterCardIn is the card in a row: row attaches the drag to the card's
// press, so a pull from the poster moves the shelf and opens nothing.
func (a *app) rexPosterCardIn(c *ui.Context, key string, cli *rex.Client, it rex.Item, width float32, row *embyRow, onOpen func()) ui.Element {
	wrap := ui.Column(c.Key(key)).Width(width).Shrink(0).AlignItems(ui.Stretch).Gap(6)
	wrap.Children(func() {
		b := ui.ButtonBase(c.Key("open")).Column().AlignItems(ui.Stretch).Gap(6).FocusRing(false).Label(tl(it.Title))
		hover := b.Hovered()
		b.Children(func() {
			cover := ui.Box(c).AspectRatio(2.0/3.0).Radius(appleRCard).Clip().Background(pal.well).
				Border(1, onOff(hover, pal.cardHoverBd, pal.cardBorder)).
				AnimatePose(ui.Pose{Y: onOff(hover, float32(-4), 0)}, ui.Snappy)
			if hover {
				cover.Shadow(0, 14, 30, -10, pal.cardShadow)
			}
			cover.Children(func() {
				if url := cli.Poster(it, 342); url != "" {
					if bmp := a.embyImg(url, 342); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
					}
				}
				if it.Rating > 0 {
					ui.Box(c).Absolute().Top(7).Left(7).Height(20).PaddingX(7).Radius(6).
						Background(ui.RGBA(0, 0, 0, 0.62)).Center().Children(func() {
						ui.Text(c, tl(it.RatingText())).FontSize(10.5).FontWeight(700).TextColor(white).SingleLine()
					})
				}
				if it.Rank > 0 && it.Rank <= 3 {
					ui.Box(c).Absolute().Top(7).Right(7).Height(20).PaddingX(7).Radius(6).
						Background(pal.accent).Center().Children(func() {
						ui.Text(c, tl("No."+strconvItoa(it.Rank))).FontSize(10.5).FontWeight(700).TextColor(white).SingleLine()
					})
				}
				if hit := a.rexHitOf(it); hit != nil {
					ui.Box(c).Absolute().Bottom(7).Left(7).Height(18).PaddingX(6).Radius(5).
						Background(ui.RGBA(0, 0, 0, 0.66)).Center().Children(func() {
						ui.Text(c, tl("在库")).FontSize(10).FontWeight(700).TextColor(ui.Hex("#8fe08a")).SingleLine()
					})
				}
			})
			ui.Text(c, tl(it.Title)).FontSize(appleBody).FontWeight(600).LineHeight(1.3).
				TextColor(onOff(hover, pal.accent, pal.text)).MaxLines(2)
			if meta := rexCardMeta(it); meta != "" {
				ui.Text(c, tl(meta)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
			}
		})
		if row != nil {
			row.attach(b, width+16)
		}
		if b.Clicked() && onOpen != nil {
			onOpen()
		}
	})
	return wrap
}

// rexCardMeta is the quiet line under a card's title: the year, the form, and
// how many have rated it.
func rexCardMeta(it rex.Item) string {
	var parts []string
	if y := it.Year(); y > 0 {
		parts = append(parts, strconvItoa(y))
	}
	if it.IsSeries() {
		parts = append(parts, "剧集")
	} else if it.MediaType == "movie" {
		parts = append(parts, "电影")
	}
	if it.VoteCount > 0 {
		parts = append(parts, strconvItoa(it.VoteCount)+" 人评分")
	} else if it.SeasonInfo != "" {
		parts = append(parts, it.SeasonInfo)
	}
	return strings.Join(parts, " · ")
}

// rexHitOf is the library's copy of a title, once 发现 has asked.
func (a *app) rexHitOf(it rex.Item) *emby.Item {
	e := a.emby
	if e == nil || e.disc.hits == nil {
		return nil
	}
	if hit := e.disc.hits[it.Title]; hit != nil && hit.done {
		return hit.item
	}
	return nil
}

// embyImg reads a picture from anywhere the page shows one — the library's
// own server or a module's host — through the mode's cache.
func (a *app) embyImg(url string, w int) *ui.Bitmap {
	e := a.emby
	if e == nil || e.img == nil || url == "" {
		return nil
	}
	return e.img.getSized(url, w)
}
