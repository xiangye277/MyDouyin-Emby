package plugin

import (
	"context"
	"errors"
	"strings"

	"github.com/MoeForge/moejs"
)

// EmbyHomeFacetProvider supplies small, native-library association samples.
// SampleCount is not a global popularity score or a complete library count.
// Every card remains a real Emby item; callers may show its normal detail page.
type EmbyHomeFacetProvider interface {
	EmbyHomeFacets(context.Context, EmbyHomeFacetRequest) (EmbyHomeFacetResult, error)
}

type EmbyHomeFacetRequest struct {
	Scope         string `json:"scope,omitempty"`
	LibraryOffset int    `json:"library_offset"`
}

type EmbyHomeFacet struct {
	Kind        string        `json:"kind"` // person, genre, studio, network
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	ImageURL    string        `json:"image_url,omitempty"`
	SampleCount int           `json:"sample_count"`
	Cards       []CatalogCard `json:"cards"`
}

type EmbyHomeFacetResult struct {
	Scope             string          `json:"scope"`
	LibraryRevision   string          `json:"library_revision"`
	Facets            []EmbyHomeFacet `json:"facets"`
	Movies            []CatalogCard   `json:"movies"`
	Series            []CatalogCard   `json:"series"`
	NextLibraryOffset int             `json:"next_library_offset"`
	HasMore           bool            `json:"has_more"`
	Partial           bool            `json:"partial"`
}

var _ EmbyHomeFacetProvider = (*scriptInstance)(nil)

var errInvalidHomeFacets = errors.New("plugin: invalid native home facets")

func validHomeFacetRequest(req EmbyHomeFacetRequest) bool {
	return req.Scope == strings.TrimSpace(req.Scope) && len(req.Scope) <= 256 && req.LibraryOffset >= 0 && req.LibraryOffset <= 100000
}

func validHomeFacetCard(card CatalogCard) bool {
	return card.ID != "" && card.ID == strings.TrimSpace(card.ID) && len(card.ID) <= 256 &&
		!strings.ContainsAny(card.ID, "\r\n\x00") && !strings.Contains(card.ID, "://") &&
		!strings.HasPrefix(card.ID, "rex-external:") && (card.ContentKind == "movie" || card.ContentKind == "series")
}

func (s *scriptInstance) EmbyHomeFacets(ctx context.Context, req EmbyHomeFacetRequest) (EmbyHomeFacetResult, error) {
	hook := s.stagedHook("embyHomeFacets")
	if !hook.ok {
		return EmbyHomeFacetResult{}, ErrUnsupported
	}
	if !validHomeFacetRequest(req) {
		return EmbyHomeFacetResult{}, errInvalidHomeFacets
	}
	var out EmbyHomeFacetResult
	if err := s.callHook(ctx, hook, func(rt *moejs.Runtime) ([]moejs.Value, error) {
		value, err := rt.FromGo(req)
		return []moejs.Value{value}, err
	}, &out); err != nil {
		return EmbyHomeFacetResult{}, err
	}
	if out.Scope == "" || len(out.Scope) > 256 || (req.Scope != "" && req.Scope != out.Scope) || out.LibraryRevision == "" || len(out.LibraryRevision) > 65536 ||
		len(out.Facets) > 48 || len(out.Movies)+len(out.Series) > 96 || out.NextLibraryOffset < req.LibraryOffset || out.NextLibraryOffset > req.LibraryOffset+4 ||
		(out.HasMore && out.NextLibraryOffset <= req.LibraryOffset) {
		return EmbyHomeFacetResult{}, errInvalidHomeFacets
	}
	known := map[string]CatalogCard{}
	for group, cards := range [][]CatalogCard{out.Movies, out.Series} {
		for i := range cards {
			card := &cards[i]
			if !validHomeFacetCard(*card) || (group == 0 && card.ContentKind != "movie") || (group == 1 && card.ContentKind != "series") {
				return EmbyHomeFacetResult{}, errInvalidHomeFacets
			}
			if _, duplicate := known[card.ID]; duplicate {
				return EmbyHomeFacetResult{}, errInvalidHomeFacets
			}
			*card = cloneCatalogCard(*card)
			known[card.ID] = *card
		}
	}
	seen := map[string]bool{}
	for i := range out.Facets {
		facet := &out.Facets[i]
		switch facet.Kind {
		case "person", "genre", "studio", "network":
		default:
			return EmbyHomeFacetResult{}, errInvalidHomeFacets
		}
		key := facet.Kind + ":" + facet.ID
		if facet.ID == "" || len(facet.ID) > 512 || facet.Name == "" || len([]rune(facet.Name)) > 120 || len(facet.ImageURL) > 4096 || seen[key] ||
			len(facet.Cards) == 0 || len(facet.Cards) > 12 || facet.SampleCount < len(facet.Cards) || facet.SampleCount > len(known) {
			return EmbyHomeFacetResult{}, errInvalidHomeFacets
		}
		seen[key] = true
		ids := map[string]bool{}
		for j, card := range facet.Cards {
			native, exists := known[card.ID]
			if !exists || ids[card.ID] || (facet.Kind == "studio" && native.ContentKind != "movie") || (facet.Kind == "network" && native.ContentKind != "series") {
				return EmbyHomeFacetResult{}, errInvalidHomeFacets
			}
			ids[card.ID] = true
			// Associations cannot inject a different card behind the same ID.
			facet.Cards[j] = cloneCatalogCard(native)
		}
	}
	return out, nil
}
