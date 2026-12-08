package app

// A film's name in a banner is one picture: the art, and the shade it stands
// in, baked together. Drawn as two layers they come apart — a soft copy grown
// several times the art's size drifts away from it the moment the banner
// resizes, and at a third of full strength it reads as a grey slab under a
// sticker. Baked into one bitmap the shade is the art's own shape at the art's
// own place: it cannot drift, and there is no second thing to see.

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
)

const (
	// embyLogoShare is the name's height against the banner's. A third is a
	// name you have to look for on a wide picture; a name is the banner's
	// subject, so it takes nearly half of it.
	embyLogoShare float32 = 0.46
	embyLogoFloor float32 = 64
	embyLogoCeil  float32 = 210
	// The room the shade takes around the name, as a share of the name's
	// height. It is tighter below, where the page's own line follows.
	embyLogoHalfX float32 = 0.50
	embyLogoHalfT float32 = 0.50
	embyLogoHalfB float32 = 0.15
	embyShadeDark float32 = 0.58
	// embyShadeStep is how far the shade is brought down before it is
	// blurred: a blur this wide is cheap at a third of the size, and the way
	// back up softens it further.
	embyShadeStep = 3
	// embyShadeBlurShare is the blur in the plate, as a share of the name's
	// height: at a third of the size the shade is built, so the rounding here
	// is a third of the softness seen. A name wants a contact shadow, a few
	// pixels wide — not the cloud that a wider blur puts around the letters,
	// which reads as a sheet the name was pasted on.
	embyShadeBlurShare float32 = 1.0 / 90.0
)

// embyHeroLogoH is how tall a name is drawn in a banner hh high.
func embyHeroLogoH(hh float32) float32 {
	if hh <= 0 {
		return embyLogoFloor
	}
	return min(embyLogoCeil, max(embyLogoFloor, hh*embyLogoShare))
}

// logoArt is the plates by the art's address and the height it was made for,
// and the art's own bytes, kept so that resizing the window remakes the plate
// without fetching the picture again.
type logoArt struct {
	mu   sync.Mutex
	m    map[string]*ui.Bitmap
	raw  map[string][]byte
	busy map[string]bool
	// dark are the marks drawn in ink rather than light.
	dark map[string]bool
	// bad are the addresses whose art is not a logo: a picture with no
	// transparency is a photograph, and drawn over a still it reads as a
	// rectangle of somebody else's picture.
	bad map[string]bool
}

// clear forgets every plate, for a session that changed servers.
func (s *logoArt) clear() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.m, s.raw, s.busy, s.bad = nil, nil, nil, nil
	s.mu.Unlock()
}

// embyLogoPlate is the film's name as one picture: the art, and the shade it
// stands in, drawn together. Nil while it is being made, and when the art
// cannot be read.
func (a *app) embyLogoPlate(url string, h float32) *ui.Bitmap {
	e := a.emby
	if e == nil || e.img == nil || url == "" || h < 8 {
		return nil
	}
	px := int(h + 0.5)
	key := fmt.Sprintf("%s@%d", url, px)

	s := &e.logo
	s.mu.Lock()
	if s.m == nil {
		s.m, s.raw, s.busy = map[string]*ui.Bitmap{}, map[string][]byte{}, map[string]bool{}
		s.bad = map[string]bool{}
	}
	if bmp, ok := s.m[key]; ok {
		s.mu.Unlock()
		return bmp
	}
	if s.bad[url] {
		s.mu.Unlock()
		return nil
	}
	if s.busy[key] {
		s.mu.Unlock()
		return nil
	}
	s.busy[key] = true
	raw := s.raw[url]
	s.mu.Unlock()

	// Whether the ink is lifted is the window's choice, read here on the
	// drawing thread: the banner's ground is dark in one appearance and light
	// in the other, and a worker must not read a global the frame writes.
	liftDark := pal.dark
	svc := e.svc
	go func() {
		if raw == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if b, err := svc.Image(ctx, url); err == nil {
				raw = b
			}
		}
		var bmp *ui.Bitmap
		if raw != nil {
			bmp = logoPlateBitmap(raw, px, liftDark)
		}
		a.post(func() {
			s.mu.Lock()
			s.busy[key] = false
			if bmp != nil {
				s.m[key] = bmp
				s.raw[url] = raw
			} else if raw != nil {
				// The bytes came, the art is not a logo: remember that, so
				// the page draws its own name instead of asking again.
				s.bad[url] = true
			}
			s.mu.Unlock()
		})
	}()
	return nil
}

// logoAlphaFloor is the least share of a picture that must be transparent for
// it to be a logo. A title art is drawn on nothing; a photograph, a poster or a
// screenshot is drawn on itself, and over a still it is a rectangle with edges
// of its own — which is exactly the seam a banner must not have.
const logoAlphaFloor float32 = 0.03

// logoIsCutOut reports whether img is art with a transparent ground, and how
// much of it is transparent: a logo has room around its letters, so a real one
// is a third empty or more.
func logoIsCutOut(img image.Image) (bool, float32) {
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return false, 0
	}
	var clear, all int
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			all++
			if a>>8 < 16 {
				clear++
			}
		}
	}
	if all == 0 {
		return false, 0
	}
	share := float32(clear) / float32(all)
	return share >= logoAlphaFloor, share
}

// logoPlateBitmap composes data into a plate px tall holding the name at its
// own height, with the shade around it: the plate is the name plus the shade's
// room on each side, so a page places the plate and the name lands where it
// should.
func logoPlateBitmap(data []byte, px int, liftDark bool) *ui.Bitmap {
	if plate := logoPlateImage(data, px, liftDark); plate != nil {
		return ui.NewBitmap(plate)
	}
	return nil
}

// logoPlateImage is logoPlateBitmap's pixels, for a test that reads them.
func logoPlateImage(data []byte, px int, liftDark bool) *image.RGBA {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	if ok, _ := logoIsCutOut(img); !ok {
		// Not a logo: the page sets the name itself rather than drawing a
		// picture of a name on top of a picture.
		return nil
	}
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return nil
	}
	lw := int(float64(px)*float64(b.Dx())/float64(b.Dy()) + 0.5)
	if lw < 2 {
		lw = 2
	}
	left := int(float32(px)*embyLogoHalfX + 0.5)
	top := int(float32(px)*embyLogoHalfT + 0.5)
	bottom := int(float32(px)*embyLogoHalfB + 0.5)
	pw, ph := lw+2*left, px+top+bottom
	plate := image.NewRGBA(image.Rect(0, 0, pw, ph))

	// A name drawn in black is invisible on a dark banner, and putting a light
	// cloud behind it is worse than not drawing it: at a glance the name is a
	// white sticker. So the ink is lifted instead — the glyphs keep their
	// shapes and their coloured parts, and only the dark, colourless ink turns
	// white. Then the shade can be a shade: it darkens the picture under the
	// letters and never adds light to it.
	if liftDark && logoIsDark(img) {
		img = liftedLogo(img)
	}
	shade := color.RGBA{0, 0, 0, 255}
	strength := embyShadeDark
	sw, sh := max(8, pw/embyShadeStep), max(8, ph/embyShadeStep)
	small := image.NewRGBA(image.Rect(0, 0, sw, sh))
	draw.ApproxBiLinear.Scale(small,
		image.Rect(sw*left/pw, sh*top/ph, sw*(left+lw)/pw, sh*(top+px)/ph),
		img, b, draw.Src, nil)
	blurRGBA(small, max(1, int(float32(px)*embyShadeBlurShare+0.5)))
	for i := 0; i < len(small.Pix); i += 4 {
		alpha := float32(small.Pix[i+3]) / 255 * strength
		small.Pix[i], small.Pix[i+1], small.Pix[i+2] = shade.R, shade.G, shade.B
		small.Pix[i+3] = uint8(alpha*255 + 0.5)
	}
	draw.ApproxBiLinear.Scale(plate, plate.Bounds(), small, small.Bounds(), draw.Over, nil)

	// The art itself, whole, over its own shade.
	draw.ApproxBiLinear.Scale(plate, image.Rect(left, top, left+lw, top+px), img, b, draw.Over, nil)
	return plate
}

// liftedLogo is the art with its dark, colourless ink turned white: the same
// glyphs, the same colours, drawn so that a black name reads on a dark banner
// without anything behind it.
func liftedLogo(img image.Image) image.Image {
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			r, g, blue, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			rr, gg, bb, aa := uint8(r>>8), uint8(g>>8), uint8(blue>>8), uint8(a>>8)
			if aa == 0 {
				continue
			}
			// The ink is what is both dark and colourless: a red line is dark
			// by luminance and is not lifted, which is what keeps a title
			// art's own colours.
			lum := 0.2126*float64(rr) + 0.7152*float64(gg) + 0.0722*float64(bb)
			hi, lo := rr, rr
			if gg > hi {
				hi = gg
			}
			if bb > hi {
				hi = bb
			}
			if gg < lo {
				lo = gg
			}
			if bb < lo {
				lo = bb
			}
			sat := float64(hi-lo) / 255.0
			if lum < 150 && sat < 0.35 {
				out.SetRGBA(x, y, color.RGBA{255, 255, 255, aa})
				continue
			}
			out.SetRGBA(x, y, color.RGBA{rr, gg, bb, aa})
		}
	}
	return out
}

// logoIsDark reports whether the art is ink rather than light: the shade's
// colour is the opposite of the name's, so a name always has something behind
// it that it can be read against.
func logoIsDark(img image.Image) bool {
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return false
	}
	stepX, stepY := max(1, b.Dx()/64), max(1, b.Dy()/64)
	var sum, n float64
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A < 128 {
				continue
			}
			sum += 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
			n++
		}
	}
	if n == 0 {
		return false
	}
	return sum/n < 96
}

// blurRGBA blurs img in place, rounds times over, a box blur: at this size the
// difference from a Gaussian is not one the eye finds.
func blurRGBA(img *image.RGBA, rounds int) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	tmp := make([]uint8, len(img.Pix))
	for range rounds {
		boxPass(img.Pix, tmp, w, h, true)
		boxPass(tmp, img.Pix, w, h, false)
	}
}

// boxPass averages each pixel with its neighbours along one axis.
func boxPass(src, dst []uint8, w, h int, rows bool) {
	for y := range h {
		for x := range w {
			var r, g, b, a, c int
			for d := -1; d <= 1; d++ {
				sx, sy := x, y
				if rows {
					sx = min(w-1, max(0, x+d))
				} else {
					sy = min(h-1, max(0, y+d))
				}
				i := 4 * (sy*w + sx)
				r += int(src[i])
				g += int(src[i+1])
				b += int(src[i+2])
				a += int(src[i+3])
				c++
			}
			o := 4 * (y*w + x)
			dst[o] = uint8(r / c)
			dst[o+1] = uint8(g / c)
			dst[o+2] = uint8(b / c)
			dst[o+3] = uint8(a / c)
		}
	}
}
