package app

// Where a film plays is a mark, not a sentence: Netflix and Disney+ have a
// drawing everybody reads at a glance, the Chinese services have a wordmark in
// their own colour, and TMDB holds an official logo for most networks. A page
// draws whichever of those it has, and never a picture that is not cut out.

import (
	"bytes"
	"context"
	"image"
	"strconv"
	"strings"
	"time"

	"douyin/internal/badges"
	"douyin/internal/emby"
	"douyin/internal/meta"
	"github.com/egoist/mygo/ui"
)

// embyPlatform is a place a film plays: its name, the mark's colour when the
// mark is set by us, and the file the mark is drawn from when it is not.
type embyPlatform struct {
	Name string
	// Ink and Ground are the wordmark's own colours, for a platform whose
	// mark is a name in a plate rather than a drawing.
	Ink, Ground ui.Color
	// Badge is the Rex table's drawing of it, when the table has one.
	Badge string
	// Short is the name in the space a small mark has.
	Short string
	// Keys are the words a studio's name may carry when it is this platform:
	// a film credits "Walt Disney Animation Studios", which is Disney.
	Keys []string
}

// embyPlatforms are the platforms a page has a brand for: the mark's colours
// where it is set by us, and Rex's drawing where the table has one. A platform
// TMDB holds an official logo for does not need either — that logo is drawn
// first, and these are the fallback behind it.
var embyPlatforms = []embyPlatform{
	{Name: "Netflix", Badge: "p-netflix", Keys: []string{"netflix"}},
	{Name: "Disney+", Badge: "p-disney", Short: "Disney+", Keys: []string{"disney"}},
	{Name: "Apple TV+", Badge: "p-appletv", Short: "TV+", Keys: []string{"apple tv", "appletv"}},
	{Name: "Prime Video", Badge: "p-prime", Short: "Prime", Keys: []string{"amazon", "prime video"}},
	{Name: "HBO Max", Badge: "p-max", Short: "Max", Keys: []string{"hbo"}},
	{Name: "Paramount+", Badge: "p-paramount", Short: "P+", Keys: []string{"paramount"}},
	{Name: "Crunchyroll", Badge: "p-crunchyroll", Short: "Crunchy", Keys: []string{"crunchyroll"}},
	{Name: "Peacock", Badge: "p-peacock", Short: "Peacock", Keys: []string{"peacock"}},
	{Name: "Hulu", Badge: "p-hulu", Keys: []string{"hulu"}},
	{Name: "Crave", Badge: "p-crave", Keys: []string{"crave"}},

	// The Chinese services, in the colours each uses for itself.
	{Name: "爱奇艺", Short: "爱奇艺", Ink: white, Ground: ui.Hex("#00BE06"), Keys: []string{"iqiyi", "爱奇艺"}},
	{Name: "腾讯视频", Short: "腾讯", Ink: white, Ground: ui.Hex("#FF7A00"), Keys: []string{"tencent", "腾讯"}},
	{Name: "优酷", Short: "优酷", Ink: white, Ground: ui.Hex("#0EA6EA"), Keys: []string{"youku", "优酷"}},
	{Name: "芒果TV", Short: "芒果", Ink: white, Ground: ui.Hex("#FF6C00"), Keys: []string{"mango", "芒果"}},
	{Name: "哔哩哔哩", Short: "B站", Ink: white, Ground: ui.Hex("#FB7299"), Keys: []string{"bilibili", "哔哩"}},
	{Name: "央视频", Short: "央视频", Ink: white, Ground: ui.Hex("#C8102E"), Keys: []string{"cctv", "央视"}},
	{Name: "CCTV", Short: "CCTV", Ink: white, Ground: ui.Hex("#C8102E"), Keys: []string{"cctv"}},
	{Name: "央视", Short: "央视", Ink: white, Ground: ui.Hex("#C8102E"), Keys: []string{"央视"}},
	{Name: "湖南卫视", Short: "湖南", Ink: white, Ground: ui.Hex("#E4007F"), Keys: []string{"湖南卫视"}},
	{Name: "浙江卫视", Short: "浙江", Ink: white, Ground: ui.Hex("#0B4EA2"), Keys: []string{"浙江卫视"}},
	{Name: "江苏卫视", Short: "江苏", Ink: white, Ground: ui.Hex("#D71920"), Keys: []string{"江苏卫视"}},
	{Name: "东方卫视", Short: "东方", Ink: white, Ground: ui.Hex("#E60012"), Keys: []string{"东方卫视"}},
	{Name: "北京卫视", Short: "北京", Ink: white, Ground: ui.Hex("#004A99"), Keys: []string{"北京卫视"}},
	{Name: "TVB", Short: "TVB", Ink: white, Ground: ui.Hex("#E60012"), Keys: []string{"tvb"}},
	{Name: "MUBI", Short: "MUBI", Ink: white, Ground: ui.Hex("#001EFF"), Keys: []string{"mubi"}},
	{Name: "YouTube", Short: "YouTube", Ink: white, Ground: ui.Hex("#FF0000"), Keys: []string{"youtube"}},
	{Name: "Amazon", Short: "Amazon", Ink: white, Ground: ui.Hex("#00A8E1"), Keys: []string{"amazon"}},
	{Name: "HBO", Short: "HBO", Ink: white, Ground: ui.Hex("#5B2C86"), Keys: []string{"hbo"}},
	{Name: "Showtime", Short: "Showtime", Ink: white, Ground: ui.Hex("#B20710"), Keys: []string{"showtime"}},
	{Name: "AMC", Short: "AMC", Ink: white, Ground: ui.Hex("#FFC629"), Keys: []string{"amc"}},
	{Name: "Sky", Short: "Sky", Ink: white, Ground: ui.Hex("#0072C9"), Keys: []string{"sky"}},
	{Name: "BBC", Short: "BBC", Ink: white, Ground: ui.Hex("#FF0000"), Keys: []string{"bbc"}},
	{Name: "ITV", Short: "ITV", Ink: white, Ground: ui.Hex("#0A8F8B"), Keys: []string{"itv"}},
	{Name: "NHK", Short: "NHK", Ink: white, Ground: ui.Hex("#00427A"), Keys: []string{"nhk"}},
	{Name: "富士电视台", Short: "富士", Ink: white, Ground: ui.Hex("#E60012"), Keys: []string{"富士电视台", "fuji tv"}},
	{Name: "TBS", Short: "TBS", Ink: white, Ground: ui.Hex("#0057A8"), Keys: []string{"tbs"}},
	{Name: "日本电视台", Short: "NTV", Ink: white, Ground: ui.Hex("#004098"), Keys: []string{"nippon tv"}},
	{Name: "tvN", Short: "tvN", Ink: white, Ground: ui.Hex("#E3002B"), Keys: []string{"tvn"}},
	{Name: "JTBC", Short: "JTBC", Ink: white, Ground: ui.Hex("#00A0E9"), Keys: []string{"jtbc"}},
	{Name: "SBS", Short: "SBS", Ink: white, Ground: ui.Hex("#0B4EA2"), Keys: []string{"sbs"}},
	{Name: "KBS", Short: "KBS", Ink: white, Ground: ui.Hex("#005EB8"), Keys: []string{"kbs"}},
	{Name: "MBC", Short: "MBC", Ink: white, Ground: ui.Hex("#E60012"), Keys: []string{"mbc"}},
}

// embyPlatformOf finds the platform a name names, if any: a studio is often
// written as its parent holding ("Netflix International Pictures"), so a
// contained name counts.
func embyPlatformOf(name string) (embyPlatform, bool) {
	s := strings.ToLower(strings.TrimSpace(name))
	if s == "" {
		return embyPlatform{}, false
	}
	// Netflix is called Netflix everywhere; 爱奇艺 is written iQIYI by TMDB.
	alts := map[string]string{
		"iqiyi": "爱奇艺", "tencent": "腾讯视频", "tencent pictures": "腾讯视频",
		"youku": "优酷", "mango": "芒果TV", "mgtv": "芒果TV", "bilibili": "哔哩哔哩",
		"cctv-": "CCTV", "cctv ": "CCTV", "china central television": "CCTV",
	}
	for k, v := range alts {
		if strings.Contains(s, k) {
			for _, p := range embyPlatforms {
				if p.Name == v {
					return p, true
				}
			}
		}
	}
	for _, p := range embyPlatforms {
		if strings.Contains(s, strings.ToLower(p.Name)) {
			return p, true
		}
		for _, k := range p.Keys {
			if keyHolds(s, strings.ToLower(k)) {
				return p, true
			}
		}
	}
	return embyPlatform{}, false
}

// keyHolds reports whether a studio's name carries key as a word of its own. A
// plain substring would make 江苏稻草熊影业 a broadcast of 江苏卫视, and "Sky"
// a match for a studio called Strawsky: the letters have to stand alone.
func keyHolds(name, key string) bool {
	if key == "" {
		return false
	}
	for at := 0; at+len(key) <= len(name); {
		i := strings.Index(name[at:], key)
		if i < 0 {
			return false
		}
		start := at + i
		end := start + len(key)
		if standsAlone(name, start, end) {
			return true
		}
		at = start + 1
	}
	return false
}

// standsAlone is whether the span [start, end) of name is set apart: a letter
// on either side makes it part of a longer word, in either script.
func standsAlone(name string, start, end int) bool {
	before := rune(0)
	if start > 0 {
		before = []rune(name[:start])[len([]rune(name[:start]))-1]
	}
	var after rune
	if end < len(name) {
		after = []rune(name[end:])[0]
	}
	isWord := func(r rune) bool {
		return r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
	}
	return !isWord(before) && !isWord(after)
}

// embyMark is one platform as a page draws it: the name, the official logo
// TMDB holds for it when it holds one, and the mark of our own when it does
// not.
type embyMark struct {
	Name string
	// Logo is TMDB's file for the platform's own logo, "" when it has none.
	Logo string
	// Platform is the row's own entry: brand colours, and Rex's drawing.
	Platform embyPlatform
}

// embyPlatformsOf is the marks a page draws for a film: the networks it aired
// on, then the studios that made it, each with the logo its provider holds.
func embyPlatformsOf(it emby.Item, m *embyMatch) []embyMark {
	var (
		out  []embyMark
		seen = map[string]bool{}
	)
	add := func(name, logo string, network bool) {
		name = strings.TrimSpace(name)
		if name == "" || len(out) == 6 {
			return
		}
		p, known := embyPlatformOf(name)
		key := strings.ToLower(name)
		if known {
			key = strings.ToLower(p.Name)
		}
		// A mark is drawn per platform, not per spelling: Netflix is one mark
		// however many of its companies the film credits. A network is a
		// place the film plays, so its own logo is drawn even when the name
		// is not one this app has a brand for; a studio is a credit, and one
		// with neither a brand nor a logo is left to 详细信息.
		if seen[key] || (!known && (!network || logo == "")) {
			return
		}
		seen[key] = true
		// The name shown is the provider's own: a network called CCTV-8 is
		// channel 8, and calling it CCTV would say less than the server did.
		out = append(out, embyMark{Name: name, Logo: logo, Platform: p})
	}
	// A network is where a film plays; a studio is who made it.
	if w := embyDetailOf(m); w != nil {
		for _, n := range w.Networks {
			add(n, logoOf(w, n), true)
		}
		for _, c := range w.Companies {
			add(c, logoOf(w, c), false)
		}
	}
	for _, s := range it.Studios {
		add(s.Name, "", false)
	}
	return out
}

// logoOf is the official mark TMDB holds for name, "" when it holds none.
func logoOf(w *meta.Work, name string) string {
	if w == nil {
		return ""
	}
	for _, p := range w.Platforms {
		if strings.EqualFold(strings.TrimSpace(p.Name), strings.TrimSpace(name)) {
			return p.Logo
		}
	}
	return ""
}

// firstNonEmptyText is the first of its arguments that says something.
func firstNonEmptyText(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// embyPlatformBadge is the Rex table's badge by id, for the drawing of a mark.
func embyPlatformBadge(id string) (badges.Badge, bool) {
	set, err := badges.Default()
	if err != nil || set == nil {
		return badges.Badge{}, false
	}
	for _, b := range set.Badges {
		if b.ID == id {
			return b, true
		}
	}
	return badges.Badge{}, false
}

// embyPlatformRow draws the places a film plays as their own marks. The order
// is the most official first: the logo TMDB holds for the network, then Rex's
// drawing of it, then — for a platform nobody has a drawing of — its name set
// in its own colour. A picture with no transparency is never used: a logo is
// cut out, and anything else would sit on the banner as a rectangle.
func (a *app) embyPlatformRow(c *ui.Context, key string, it emby.Item, m *embyMatch, height float32) {
	list := embyPlatformsOf(it, m)
	if len(list) == 0 {
		return
	}
	ui.Row(c.Key(key)).Gap(10).AlignItems(ui.Center).Children(func() {
		for _, mk := range list {
			if bmp, onLight := a.embyPlatformMark(mk, height); bmp != nil {
				w, h := bmp.Size()
				if w <= 0 || h <= 0 {
					continue
				}
				ratio := float32(w) / float32(h)
				if onLight {
					// Ink darker than the banner: a light plate, so the
					// platform's own mark stays legible without being
					// recoloured.
					plate := ui.Box(c.Key(key+":p:"+mk.Platform.Short)).Height(height*1.5).
						Padding(height*0.22, height*0.34).Radius(height * 0.34).
						Background(ui.RGBA(255, 255, 255, 0.92)).AlignItems(ui.Center).Justify(ui.Center).
						Label(tl(mk.Name))
					plate.Children(func() {
						ui.Image(c, bmp).Height(height).AspectRatio(ratio).Fit(ui.Contain)
					})
					continue
				}
				ui.Image(c, bmp).Height(height).AspectRatio(ratio).Fit(ui.Contain).Label(tl(mk.Name))
				continue
			}
			p := mk.Platform
			if p.Ground.A == 0 {
				continue // a platform with no name of its own to set
			}
			pill := ui.Box(c.Key(key + ":w:" + p.Short)).Height(height).PaddingX(9).Radius(height * 0.3).
				Background(p.Ground).AlignItems(ui.Center).Justify(ui.Center).Label(tl(p.Name))
			pill.Children(func() {
				ui.Text(c, tl(p.Short)).FontSize(height * 0.46).FontWeight(800).
					TextColor(p.Ink).SingleLine()
			})
		}
	})
}

// embyPlatformMark is a platform's mark: TMDB's logo for it, else Rex's
// drawing, else nil for the row to set the name. onLight reports that the mark
// is dark ink, which a dark banner cannot show on its own.
func (a *app) embyPlatformMark(mk embyMark, height float32) (*ui.Bitmap, bool) {
	e := a.emby
	if e == nil {
		return nil, false
	}
	if mk.Logo != "" {
		if bmp, dark, ok := a.embyLogoImage(mk.Logo, height); ok {
			return bmp, dark
		}
	}
	p := mk.Platform
	if p.Badge == "" {
		return nil, false
	}
	if e.badgeArt == nil {
		e.badgeArt = map[string]*ui.Bitmap{}
	}
	key := p.Badge + "@" + shortHeight(height)
	if bmp, ok := e.badgeArt[key]; ok {
		return bmp, false
	}
	b, ok := embyPlatformBadge(p.Badge)
	if !ok {
		return nil, false
	}
	raw, ok := b.Picture()
	if !ok {
		return nil, false
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, false
	}
	bmp := ui.NewBitmap(img)
	e.badgeArt[key] = bmp
	return bmp, false
}

// embyLogoImage reads a logo TMDB holds — a network's or a studio's — and
// refuses one that is not cut out, since a rectangle of somebody's artwork is
// not a mark. dark reports ink that a dark banner cannot carry on its own.
func (a *app) embyLogoImage(url string, height float32) (bmp *ui.Bitmap, dark bool, ok bool) {
	e := a.emby
	if e == nil || e.img == nil || url == "" {
		return nil, false, false
	}
	s := &e.plat
	key := url + "@" + shortHeight(height)
	s.mu.Lock()
	if s.m == nil {
		s.m, s.dark, s.busy, s.bad = map[string]*ui.Bitmap{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	}
	if b, had := s.m[key]; had {
		d := s.dark[key]
		s.mu.Unlock()
		return b, d, true
	}
	if s.bad[url] || s.busy[key] {
		s.mu.Unlock()
		return nil, false, false
	}
	s.busy[key] = true
	s.mu.Unlock()

	svc := e.svc
	go func() {
		var (
			out  *ui.Bitmap
			dark bool
		)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if raw, err := svc.Image(ctx, url); err == nil {
			if img, _, derr := image.Decode(bytes.NewReader(raw)); derr == nil {
				if cut, _ := logoIsCutOut(img); cut {
					out = ui.NewBitmap(img)
					dark = logoIsDark(img)
				}
			}
		}
		a.post(func() {
			s.mu.Lock()
			s.busy[key] = false
			if out != nil {
				s.m[key] = out
				s.dark[key] = dark
			} else {
				s.bad[url] = true
			}
			s.mu.Unlock()
		})
	}()
	return nil, false, false
}

// shortHeight is height as a cache key: a pixel count, since a drawing is
// decoded once per size a page asks for.
func shortHeight(h float32) string {
	return strconv.Itoa(int(h + 0.5))
}
