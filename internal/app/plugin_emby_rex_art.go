package app

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

type embyRexArtIdentity struct {
	owner      *pluginApp
	account    uint64
	item, work string
	kind       string
}

// One element owns at most one successful bitmap. This is not a second image
// cache: removing the element closes the holder, and changing account, work or
// source discards it. A momentary miss in the bounded shared cache must not
// alternate an already displayed title between artwork and fallback text.
type embyRexArtState struct {
	identity embyRexArtIdentity
	source   string
	bmp      *ui.Bitmap
}

func (s *embyRexArtState) Close() error {
	*s = embyRexArtState{}
	return nil
}

func (s *embyRexArtState) bitmap(p *pluginApp, card plugin.CatalogCard, sources []string, landscape bool) *ui.Bitmap {
	if p == nil {
		_ = s.Close()
		return nil
	}
	identity := embyRexArtIdentity{owner: p, account: p.rexAccountGen,
		item: pluginFirstNonEmpty(card.ID, card.WorkID, card.TMDBID, card.Title),
		work: card.WorkID, kind: card.ContentKind}
	if s.identity != identity {
		*s = embyRexArtState{identity: identity}
	}
	// Empty means the source was withdrawn, not permission to invent artwork
	// or keep a URL the current metadata no longer supplies. Auth/signature
	// changes also count as source changes; do not strip URL query parameters.
	if !slices.Contains(sources, s.source) {
		s.source, s.bmp = "", nil
	}
	for _, source := range sources {
		if source == "" {
			continue
		}
		var bmp *ui.Bitmap
		if p.img != nil {
			bmp = p.img.getSized(source, wideCoverEdge)
		}
		if bmp == nil && source == s.source {
			bmp = s.bmp
		}
		if bmp != nil {
			w, h := bmp.Size()
			if w > 0 && h > 0 && (!landscape || w > h) {
				s.source, s.bmp = source, bmp
				return bmp
			}
		}
	}
	s.source, s.bmp = "", nil
	return nil
}

// Source labels and CoverAspect are only hints: the Emby landscape endpoint
// can fall back to Primary, and even a mislabelled Backdrop can be portrait.
// Prefer real backdrop sources, then accept a poster only after its decoded
// bitmap proves it is landscape. Until then the caller's neutral surface shows.
func (a *app) embyRexBackdropBitmap(c *ui.Context, p *pluginApp, key string, card plugin.CatalogCard, backdrops []plugin.GalleryImage) *ui.Bitmap {
	sources := make([]string, 0, len(backdrops)+2)
	add := func(raw string) {
		if source := strings.TrimSpace(raw); source != "" && !slices.Contains(sources, source) {
			sources = append(sources, source)
		}
	}
	add(card.BackdropURL)
	for _, backdrop := range backdrops {
		add(backdrop.URL)
	}
	add(card.PosterURL)
	// The zero-size state owner contributes no layout or input target. ui.Local
	// calls Close when this artwork slot leaves the tree, including navigation.
	host := ui.Box(c.Key(key+":art-state")).Absolute().Size(0, 0).PassThrough()
	state := ui.Local(host, "loaded-art", func() embyRexArtState { return embyRexArtState{} })
	return state.bitmap(p, card, sources, true)
}
