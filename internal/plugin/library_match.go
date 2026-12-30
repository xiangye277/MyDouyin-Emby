package plugin

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/MoeForge/moejs"
)

// LibraryIdentityRef contains observed provider identities, never title-search
// guesses. The same numeric TMDB identity in movie and tv names different works.
type LibraryIdentityRef struct {
	Key      string `json:"key"`
	Kind     string `json:"kind"`
	TMDBID   string `json:"tmdb_id,omitempty"`
	IMDBID   string `json:"imdb_id,omitempty"`
	DoubanID string `json:"douban_id,omitempty"`
}

type LibraryMatchRequest struct {
	// Empty captures the current connection once. A nonempty scope must match
	// it exactly; callers also discard results after an account generation change.
	Scope string               `json:"scope,omitempty"`
	Refs  []LibraryIdentityRef `json:"refs"`
}

type LibraryIdentityMatch struct {
	Key    string        `json:"key"`
	Status string        `json:"status"` // exact, unmatched, conflict, incomplete
	Cards  []CatalogCard `json:"cards"`
}

type LibraryMatchResult struct {
	Scope           string                 `json:"scope"`
	LibraryRevision string                 `json:"library_revision"`
	Partial         bool                   `json:"partial"`
	Matches         []LibraryIdentityMatch `json:"matches"`
}

// LibraryIdentityMatcher is optional. It only queries native catalog metadata;
// it must never resolve media, start playback, or return external discovery IDs.
type LibraryIdentityMatcher interface {
	MatchLibraryItems(context.Context, LibraryMatchRequest) (LibraryMatchResult, error)
}

var _ LibraryIdentityMatcher = (*scriptInstance)(nil)

var (
	errInvalidLibraryMatch = errors.New("plugin: invalid library identity match")
	libraryTMDBID          = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)
	libraryIMDBID          = regexp.MustCompile(`^tt[0-9]{7,10}$`)
)

func validLibraryMatchRequest(req LibraryMatchRequest) bool {
	if len(req.Scope) > 256 || req.Scope != strings.TrimSpace(req.Scope) || len(req.Refs) == 0 || len(req.Refs) > 24 {
		return false
	}
	seen := make(map[string]bool)
	for _, ref := range req.Refs {
		if ref.Key == "" || len(ref.Key) > 200 || ref.Key != strings.TrimSpace(ref.Key) || seen[ref.Key] ||
			(ref.Kind != "movie" && ref.Kind != "tv") || (ref.TMDBID == "" && ref.IMDBID == "" && ref.DoubanID == "") ||
			(ref.TMDBID != "" && !libraryTMDBID.MatchString(ref.TMDBID)) ||
			(ref.IMDBID != "" && (!libraryIMDBID.MatchString(ref.IMDBID) || strings.Trim(ref.IMDBID[2:], "0") == "")) ||
			(ref.DoubanID != "" && (ref.Kind != "movie" || !libraryTMDBID.MatchString(ref.DoubanID))) {
			return false
		}
		seen[ref.Key] = true
	}
	return true
}

func (s *scriptInstance) MatchLibraryItems(ctx context.Context, req LibraryMatchRequest) (LibraryMatchResult, error) {
	hook := s.stagedHook("matchLibraryItems")
	if !hook.ok {
		return LibraryMatchResult{}, ErrUnsupported
	}
	if !validLibraryMatchRequest(req) {
		return LibraryMatchResult{}, errInvalidLibraryMatch
	}
	req.Refs = append([]LibraryIdentityRef(nil), req.Refs...)
	var out LibraryMatchResult
	if err := s.callHook(ctx, hook, func(rt *moejs.Runtime) ([]moejs.Value, error) {
		arg, err := rt.FromGo(req)
		return []moejs.Value{arg}, err
	}, &out); err != nil {
		return LibraryMatchResult{}, err
	}
	if out.Scope == "" || len(out.Scope) > 256 || req.Scope != "" && out.Scope != req.Scope || out.LibraryRevision == "" || len(out.Matches) != len(req.Refs) {
		return LibraryMatchResult{}, errInvalidLibraryMatch
	}
	refs := make(map[string]LibraryIdentityRef)
	for _, ref := range req.Refs {
		refs[ref.Key] = ref
	}
	for i := range out.Matches {
		match := &out.Matches[i]
		ref, exists := refs[match.Key]
		if !exists || len(match.Cards) > 12 {
			return LibraryMatchResult{}, errInvalidLibraryMatch
		}
		delete(refs, match.Key)
		switch match.Status {
		case "exact":
			if len(match.Cards) == 0 {
				return LibraryMatchResult{}, errInvalidLibraryMatch
			}
		case "unmatched", "conflict", "incomplete":
			if len(match.Cards) != 0 {
				return LibraryMatchResult{}, errInvalidLibraryMatch
			}
		default:
			return LibraryMatchResult{}, errInvalidLibraryMatch
		}
		for j := range match.Cards {
			card := &match.Cards[j]
			if strings.TrimSpace(card.ID) == "" || card.ID != strings.TrimSpace(card.ID) || strings.Contains(card.ID, "://") ||
				strings.HasPrefix(strings.ToLower(card.ID), "rex-external:") ||
				(ref.Kind == "movie" && card.ContentKind != "movie") || (ref.Kind == "tv" && card.ContentKind != "series") {
				return LibraryMatchResult{}, errInvalidLibraryMatch
			}
			tmdb := strings.TrimLeft(card.TMDBID, "0")
			douban := strings.TrimLeft(card.DoubanID, "0")
			if (card.TMDBID != "" && !libraryTMDBID.MatchString(tmdb)) ||
				(card.IMDBID != "" && (!libraryIMDBID.MatchString(card.IMDBID) || strings.Trim(card.IMDBID[2:], "0") == "")) ||
				(card.DoubanID != "" && (card.ContentKind != "movie" || !libraryTMDBID.MatchString(douban))) ||
				(ref.TMDBID != "" && tmdb != "" && tmdb != ref.TMDBID) ||
				(ref.IMDBID != "" && card.IMDBID != "" && card.IMDBID != ref.IMDBID) ||
				(ref.DoubanID != "" && douban != "" && douban != ref.DoubanID) ||
				!((ref.TMDBID != "" && tmdb == ref.TMDBID) || (ref.IMDBID != "" && card.IMDBID == ref.IMDBID) || (ref.DoubanID != "" && douban == ref.DoubanID)) {
				return LibraryMatchResult{}, errInvalidLibraryMatch
			}
			card.DoubanID = douban
			*card = cloneCatalogCard(*card)
		}
	}
	return out, nil
}
