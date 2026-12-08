package app

import (
	"github.com/egoist/mygo/ui"
)

// A film's name on the two pages that are its own — the slideshow and its
// detail — is the film's own logotype: the art the server holds for it, which
// is the name as it was drawn, whatever language that drawing is in. Where the
// server holds none, the name is set as a logotype of our own.
//
// The art carries its own shade, baked in (emby_logoart.go), so the name and
// the ground it stands on are one picture and cannot part company. What is left
// for the page is the room it takes and the words under it.
//
// Everywhere else a name is the plain name, in Chinese only.

const (
	// embyTitleGap is between the name and the line under it, and between
	// that line and the synopsis.
	embyTitleGap float32 = 10
	// embyArtLogoEdge is the widest the art is asked for, in pixels, when the
	// page only has a small place for it.
	embyArtLogoEdge = 800
)

// heroPadX is a banner's words inset from its sides.
func heroPadX(winW float32) float32 {
	return min(40, max(24, winW*0.022))
}

// heroPadY is how far a banner's last line stands above its bottom edge.
func heroPadY(hh float32) float32 {
	return min(30, max(18, hh*0.062))
}

// heroArtMaxW is the widest a name may be: a wordmark running the length of the
// banner stops being a name and becomes a border.
func heroArtMaxW(winW float32) float32 {
	return min(980, max(360, winW*0.66))
}

// heroWord is the ink of a banner's words.
func heroWord() ui.Color {
	if pal.dark {
		return white
	}
	return pal.strong
}

// heroLine is the line under the name: the year, the length, the score.
func heroLine() ui.Color {
	if pal.dark {
		return ui.RGBA(255, 255, 255, 0.86)
	}
	return ui.RGBA(17, 20, 30, 0.72)
}

// heroSoft is the synopsis under that, quieter still.
func heroSoft() ui.Color {
	if pal.dark {
		return ui.RGBA(255, 255, 255, 0.72)
	}
	return ui.RGBA(17, 20, 30, 0.62)
}

// embyTitleArt draws the film's name h high, held to maxW wide, and the name as
// a logotype of ours when the art cannot be read.
func (a *app) embyTitleArt(c *ui.Context, logoURL, name string, h, maxW float32) {
	if h <= 0 {
		return
	}
	if plate := a.embyLogoPlate(logoURL, h); plate != nil {
		if pw, ph := plate.Size(); pw > 0 && ph > 0 {
			ratio := float32(pw) / float32(ph)
			// The plate is the name with the shade's room around it, so a
			// name h high means a plate taller than h: it overflows the box
			// it is given, which is what lets the shade soften into the
			// picture instead of stopping at a rectangle.
			drawH := h * (1 + embyLogoHalfT + embyLogoHalfB)
			if maxW > 0 {
				if w := drawH * ratio; w > maxW {
					s := maxW / w
					drawH, h = drawH*s, h*s
				}
			}
			ui.Box(c.Key("emby-art")).Height(h).Children(func() {
				ui.Image(c, plate).Absolute().Left(-h * embyLogoHalfX).Bottom(-h * embyLogoHalfB).
					Height(drawH).AspectRatio(ratio).Fit(ui.Contain)
			})
			return
		}
	}
	// Until the plate is made — or when there is no art at all — the name is
	// set by us, in the same room, so nothing moves when the art arrives.
	ui.Row(c).Height(h).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(name)).FontSize(max(20, min(38, h*0.52))).FontWeight(900).LineHeight(1.06).
			TextColor(heroWord()).MaxLines(1).MaxWidth(onOff(maxW > 0, maxW, 560)).
			TextShadow(0, 2, 12, ui.RGBA(0, 0, 0, 0.5))
	})
}

// embyTitleBlock is a banner's words: the room the name takes, the line under
// it, and the synopsis — all pinned to the banner's floor, inside the ramp that
// takes the picture down into the page.
func (a *app) embyTitleBlock(c *ui.Context, key, logoURL, name, meta, overview string, hh, winW float32) {
	h := embyHeroLogoH(hh)
	padX := heroPadX(winW)
	ui.Column(c.Key(key)).Absolute().Left(0).Right(0).Bottom(0).
		Padding(hh*0.12, padX, heroPadY(hh), padX).Gap(embyTitleGap).Justify(ui.End).Children(func() {
		a.embyTitleArt(c, logoURL, name, h, heroArtMaxW(winW))
		if meta != "" {
			ui.Text(c, tl(meta)).FontSize(12.5).FontWeight(500).TextColor(heroLine()).SingleLine()
		}
		if overview != "" {
			ui.Text(c, tl(overview)).FontSize(13.5).LineHeight(1.55).MaxLines(2).
				TextColor(heroSoft()).MaxWidth(min(600, max(320, winW*0.46)))
		}
	})
}
