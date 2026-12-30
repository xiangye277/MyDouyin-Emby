package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"strings"
	"sync"
	"time"

	"douyin/internal/plugin"
)

var embyLibraryIMDB = regexp.MustCompile(`^tt[0-9]{7,10}$`)

func embyLibraryIMDbID(raw string) string {
	if embyLibraryIMDB.MatchString(raw) && strings.Trim(raw[2:], "0") != "" {
		return raw
	}
	return ""
}

func embyLibraryTrustedModule(spec embyRexModuleSpec) bool {
	valid := func(want embyRexModuleSpec) bool {
		return spec.ID == want.ID && spec.File == want.File && spec.Function == want.Function && maps.EqualFunc(spec.Params, want.Params, func(x, y any) bool {
			switch value := x.(type) {
			case string:
				return value == y
			case int:
				return value == y
			}
			return false
		})
	}
	for _, want := range embyRexDefaultModules {
		if valid(want) {
			return true
		}
	}
	for _, network := range embyHomeNetworks {
		if valid(network.spec()) {
			return true
		}
	}
	for _, company := range embyHomeCompanies {
		if valid(company.companySpec()) {
			return true
		}
	}
	return false
}

type embyLibraryMatchSnapshot struct {
	Cards                  []plugin.CatalogCard
	Loading, Partial       bool
	Error                  string
	At                     time.Time
	Scope, LibraryRevision string
}

type embyLibraryMatchEntry struct {
	embyLibraryMatchSnapshot
	signature string
	run       uint64
	stop      context.CancelFunc
}

// Private library cards remain only in this account/instance-owned memory.
// They never enter the shared public discovery JSON or disk metadata cache.
type embyLibraryMatchState struct {
	mu       sync.Mutex
	jobs     sync.WaitGroup
	ctx      context.Context
	matcher  plugin.LibraryIdentityMatcher
	changed  func()
	now      func() time.Time
	slots    chan struct{}
	entries  map[string]*embyLibraryMatchEntry
	scope    string
	revision string
}

func newEmbyLibraryMatchState(ctx context.Context, matcher plugin.LibraryIdentityMatcher, changed func()) *embyLibraryMatchState {
	return &embyLibraryMatchState{ctx: ctx, matcher: matcher, changed: changed, now: time.Now,
		slots: make(chan struct{}, 1), entries: map[string]*embyLibraryMatchEntry{}}
}

func embyLibraryRefs(items []embyRexDiscoveryItem) []plugin.LibraryIdentityRef {
	seen := map[string]bool{}
	var refs []plugin.LibraryIdentityRef
	for _, item := range items {
		if item.Source != "" && item.Source != "tmdb" && item.Source != "trakt" && item.Source != "douban" {
			continue // MAL/Bangumi IDs or unverified crosswalks are not library identities
		}
		kind := item.Kind
		if kind == "series" {
			kind = "tv"
		}
		if kind != "movie" && kind != "tv" {
			continue
		}
		tmdb := embyRexCalendarID(item.TMDBID)
		if item.Source == "" || item.Source == "tmdb" {
			id := embyRexCalendarID(item.ID)
			if tmdb != "" && id != "" && tmdb != id {
				continue
			}
			tmdb = pluginFirstNonEmpty(tmdb, id)
		}
		imdb := embyLibraryIMDbID(strings.TrimSpace(item.IMDBID))
		douban := ""
		if item.Source == "douban" {
			if kind != "movie" || tmdb != "" || imdb != "" {
				continue
			}
			douban = embyRexCalendarID(item.ID)
		}
		if tmdb == "" && imdb == "" && douban == "" {
			continue // source IDs and titles are never guessed to be TMDB identities
		}
		key := kind + ":tmdb=" + tmdb + ":imdb=" + imdb
		if douban != "" {
			key = kind + ":douban=" + douban
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		refs = append(refs, plugin.LibraryIdentityRef{Key: key, Kind: kind, TMDBID: tmdb, IMDBID: imdb, DoubanID: douban})
		if len(refs) == 24 {
			break
		}
	}
	return refs
}

func embyLibraryExactCard(card plugin.CatalogCard, ref plugin.LibraryIdentityRef) bool {
	id := strings.TrimSpace(card.ID)
	if id == "" || id != card.ID || len(id) > 256 || strings.ContainsAny(id, "\r\n\x00") ||
		strings.Contains(id, "://") || strings.HasPrefix(strings.ToLower(id), "rex-external:") ||
		(ref.Kind == "movie" && card.ContentKind != "movie") || (ref.Kind == "tv" && card.ContentKind != "series") {
		return false
	}
	tmdb, imdb := embyRexCalendarID(card.TMDBID), embyLibraryIMDbID(strings.TrimSpace(card.IMDBID))
	if card.TMDBID != "" && tmdb == "" || card.IMDBID != "" && imdb == "" {
		return false
	}
	if ref.TMDBID != "" && tmdb != "" && ref.TMDBID != tmdb || ref.IMDBID != "" && imdb != "" && ref.IMDBID != imdb {
		return false
	}
	if ref.DoubanID != "" {
		return ref.Kind == "movie" && embyRexCalendarID(card.DoubanID) == ref.DoubanID
	}
	return ref.TMDBID != "" && ref.TMDBID == tmdb || ref.IMDBID != "" && ref.IMDBID == imdb
}

func embyLibraryMatchedCards(refs []plugin.LibraryIdentityRef, result plugin.LibraryMatchResult) ([]plugin.CatalogCard, error) {
	if result.Scope == "" || len(result.Scope) > 256 || result.LibraryRevision == "" || len(result.Matches) != len(refs) {
		return nil, errors.New("library_match_invalid")
	}
	byKey := make(map[string]plugin.LibraryIdentityMatch, len(refs))
	known := make(map[string]plugin.LibraryIdentityRef, len(refs))
	for _, ref := range refs {
		known[ref.Key] = ref
	}
	for _, match := range result.Matches {
		ref, ok := known[match.Key]
		if !ok || len(match.Cards) > 12 {
			return nil, errors.New("library_match_invalid")
		}
		if _, duplicate := byKey[match.Key]; duplicate {
			return nil, errors.New("library_match_invalid")
		}
		switch match.Status {
		case "exact":
			if len(match.Cards) == 0 {
				return nil, errors.New("library_match_invalid")
			}
			for _, card := range match.Cards {
				if !embyLibraryExactCard(card, ref) {
					return nil, errors.New("library_match_invalid")
				}
			}
		case "unmatched", "conflict", "incomplete":
			if len(match.Cards) != 0 {
				return nil, errors.New("library_match_invalid")
			}
		default:
			return nil, errors.New("library_match_invalid")
		}
		byKey[match.Key] = match
	}
	var cards []plugin.CatalogCard
	seen := map[string]bool{}
	for _, ref := range refs {
		for _, card := range byKey[ref.Key].Cards {
			if !seen[card.ID] {
				seen[card.ID] = true
				cards = append(cards, card) // native title/artwork/routing only; no external overlay
			}
		}
	}
	return cards, nil
}

func (s *embyLibraryMatchState) snapshot(key string, refs []plugin.LibraryIdentityRef, refresh bool) embyLibraryMatchSnapshot {
	if s == nil || s.matcher == nil || s.ctx.Err() != nil || len(refs) == 0 {
		return embyLibraryMatchSnapshot{}
	}
	raw, _ := json.Marshal(refs)
	digest := sha256.Sum256(raw)
	signature := hex.EncodeToString(digest[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.entries[key]
	if e == nil {
		if len(s.entries) >= 8 {
			oldest := ""
			var at time.Time
			for candidate, entry := range s.entries {
				if !entry.Loading && (oldest == "" || entry.At.Before(at)) {
					oldest, at = candidate, entry.At
				}
			}
			if oldest == "" {
				return embyLibraryMatchSnapshot{}
			}
			delete(s.entries, oldest)
		}
		e = &embyLibraryMatchEntry{}
		s.entries[key] = e
	}
	if e.signature != signature {
		if e.stop != nil {
			e.stop()
		}
		e.run++
		e.embyLibraryMatchSnapshot = embyLibraryMatchSnapshot{}
		e.signature = signature
	}
	ttl := 5 * time.Minute
	if e.Partial || e.Error != "" {
		ttl = time.Minute
	}
	if !e.Loading && (refresh || e.At.IsZero() || s.now().Sub(e.At) >= ttl) {
		e.Loading = true
		e.run++
		ctx, stop := context.WithTimeout(s.ctx, 20*time.Second)
		e.stop = stop
		s.jobs.Add(1)
		go s.load(ctx, stop, key, e, e.run, append([]plugin.LibraryIdentityRef(nil), refs...))
	}
	out := e.embyLibraryMatchSnapshot
	out.Cards = append([]plugin.CatalogCard(nil), e.Cards...)
	return out
}

func (s *embyLibraryMatchState) load(ctx context.Context, stop context.CancelFunc, key string, entry *embyLibraryMatchEntry, run uint64, refs []plugin.LibraryIdentityRef) {
	defer s.jobs.Done()
	defer stop()
	// One typed hook at a time; its TS helper already runs two native library
	// metadata requests concurrently. Do not multiply that bound by shelf count.
	var err error
	acquired := false
	select {
	case s.slots <- struct{}{}:
		acquired = true
		defer func() { <-s.slots }()
	case <-ctx.Done():
		err = ctx.Err()
	}
	s.mu.Lock()
	scope := s.scope
	s.mu.Unlock()
	var result plugin.LibraryMatchResult
	if acquired {
		result, err = s.matcher.MatchLibraryItems(ctx, plugin.LibraryMatchRequest{Scope: scope, Refs: refs})
	}
	var cards []plugin.CatalogCard
	if err == nil {
		if scope != "" && scope != result.Scope {
			err = errors.New("library_match_scope_changed")
		} else {
			cards, err = embyLibraryMatchedCards(refs, result)
		}
	}
	s.mu.Lock()
	if s.ctx.Err() != nil || s.entries[key] != entry || entry.run != run {
		s.mu.Unlock()
		return
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	scopeChanged := err != nil && (strings.Contains(err.Error(), "library_match_scope_changed") ||
		strings.Contains(err.Error(), "library_match_connection_changed") || strings.Contains(err.Error(), "library_match_libraries_changed"))
	if scopeChanged || err == nil && s.revision != "" && s.revision != result.LibraryRevision {
		for _, other := range s.entries {
			if other == entry {
				continue
			}
			if other.stop != nil {
				other.stop()
			}
			other.run++
			other.embyLibraryMatchSnapshot = embyLibraryMatchSnapshot{}
		}
		if scopeChanged {
			s.scope, s.revision = "", ""
		}
	}
	entry.Loading, entry.At, entry.stop = false, s.now(), nil
	entry.Error, entry.Cards, entry.Partial = "", nil, false
	if err != nil {
		entry.Error = "library_match_unavailable"
		if errors.Is(err, plugin.ErrUnsupported) {
			entry.Error = "library_match_unsupported"
		}
	} else {
		s.scope, s.revision = result.Scope, result.LibraryRevision
		entry.Scope, entry.LibraryRevision = result.Scope, result.LibraryRevision
		entry.Cards, entry.Partial = cards, result.Partial
	}
	s.mu.Unlock()
	if s.ctx.Err() == nil && s.changed != nil {
		s.changed()
	}
}

func (s *embyRexEnhancementState) librarySection(spec embyRexModuleSpec, items []embyRexDiscoveryItem, refresh bool) plugin.FeedSection {
	section := plugin.FeedSection{ID: "rex-library:" + spec.ID, Type: spec.SectionType, Title: spec.Title}
	if !embyLibraryTrustedModule(spec) {
		return section
	}
	s.mu.Lock()
	if s.libraryMatch == nil {
		matcher, _ := s.inst.(plugin.LibraryIdentityMatcher)
		s.libraryMatch = newEmbyLibraryMatchState(s.ctx, matcher, s.changed)
	}
	state := s.libraryMatch
	s.mu.Unlock()
	var allowed []embyRexDiscoveryItem
	for _, item := range items {
		if item.Source == "douban" && spec.ID != "now-playing" {
			continue
		}
		if (spec.ID == "now-playing" || strings.HasPrefix(spec.ID, "company:")) && item.Kind != "movie" {
			continue
		}
		if (spec.ID == "on-air" || spec.ID == "anime-today" || strings.HasPrefix(spec.ID, "network:")) && item.Kind != "tv" && item.Kind != "series" {
			continue
		}
		allowed = append(allowed, item)
	}
	section.Cards = state.snapshot(spec.ID, embyLibraryRefs(allowed), refresh).Cards
	// A real show network is useful even if the server has no Networks field.
	// Join only by the same verified identity. Never decorate a title match.
	for _, candidate := range allowed {
		if candidate.Source != "trakt" || candidate.Network == "" || candidate.Kind != "tv" {
			continue
		}
		refs := embyLibraryRefs([]embyRexDiscoveryItem{candidate})
		if len(refs) != 1 {
			continue
		}
		for i, card := range section.Cards {
			if len(card.Platforms) == 0 && embyLibraryExactCard(card, refs[0]) {
				section.Cards[i].Platforms = []plugin.PlatformLogo{{Name: candidate.Network}}
			}
		}
	}
	return section
}
