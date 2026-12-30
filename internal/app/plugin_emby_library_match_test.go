package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/plugin"
)

type embyLibraryTestPlugin struct {
	plugin.Instance
	match func(context.Context, plugin.LibraryMatchRequest) (plugin.LibraryMatchResult, error)
}

func (f *embyLibraryTestPlugin) MatchLibraryItems(ctx context.Context, req plugin.LibraryMatchRequest) (plugin.LibraryMatchResult, error) {
	return f.match(ctx, req)
}

func embyInstallLibraryTestPlugin(a *app, p *pluginApp, match func(context.Context, plugin.LibraryMatchRequest) (plugin.LibraryMatchResult, error)) {
	wrapped := &embyLibraryTestPlugin{Instance: p.inst, match: match}
	a.ensurePluginRegistry().RegisterCustom(p.manifest, func(plugin.Manifest, plugin.RuntimeConfig, *plugin.HistoryStore) (plugin.Instance, error) {
		return wrapped, nil
	})
	p.inst = wrapped
	p.rexEnhance.cancel()
	p.rexEnhance = nil
}

func embyLibraryTestResult(req plugin.LibraryMatchRequest, scope, revision string) plugin.LibraryMatchResult {
	out := plugin.LibraryMatchResult{Scope: scope, LibraryRevision: revision}
	for _, ref := range req.Refs {
		kind := "movie"
		if ref.Kind == "tv" {
			kind = "series"
		}
		id := pluginFirstNonEmpty(ref.TMDBID, ref.IMDBID)
		out.Matches = append(out.Matches, plugin.LibraryIdentityMatch{Key: ref.Key, Status: "exact", Cards: []plugin.CatalogCard{
			{ID: "library-" + kind + "-" + id, Title: "Native " + id, ContentKind: kind, TMDBID: ref.TMDBID, IMDBID: ref.IMDBID},
		}})
	}
	return out
}

func TestEmbyLibraryRefsRequireTrustedObservedIdentities(t *testing.T) {
	items := []embyRexDiscoveryItem{
		{ID: "42", Kind: "movie", Title: "not a search query"},
		{ID: "42", Kind: "movie", Source: "tmdb"},
		{ID: "42", Kind: "tv", Source: "tmdb"},
		{ID: "900", Kind: "movie", Source: "trakt", TMDBID: "43", IMDBID: "tt1234567"},
		{ID: "800", Kind: "movie", Source: "trakt"},
		{ID: "100", Kind: "tv", Source: "bangumi", TMDBID: "44"},
		{ID: "101", Kind: "tv", Source: "jikan", TMDBID: "45"},
		{ID: "46", Kind: "movie", Source: "tmdb", TMDBID: "47"},
		{ID: "900", Kind: "movie", Source: "trakt", IMDBID: "tt0000000"},
	}
	refs := embyLibraryRefs(items)
	if len(refs) != 3 || refs[0].TMDBID != "42" || refs[1].Kind != "tv" || refs[2].TMDBID != "43" || refs[2].IMDBID != "tt1234567" {
		t.Fatalf("observed identities = %+v", refs)
	}
	for i := range 40 {
		items = append(items, embyRexDiscoveryItem{ID: fmt.Sprint(1000 + i), Kind: "movie", Source: "tmdb"})
	}
	if len(embyLibraryRefs(items)) != 24 {
		t.Fatal("native match request exceeded the 24-reference limit")
	}
	for _, id := range []string{"tt12345", "tt0000000", "tt12345678901", "1234567"} {
		if embyLibraryIMDbID(id) != "" {
			t.Fatal("invalid IMDb identity accepted")
		}
	}
	for _, spec := range embyRexDefaultModules {
		if !embyLibraryTrustedModule(spec) {
			t.Fatal("built-in module allowlist rejected its own entrypoint")
		}
		spec.Function = "untrustedFunction"
		if embyLibraryTrustedModule(spec) {
			t.Fatal("untrusted module entrypoint could label its result type=tmdb")
		}
	}
	if embyRexDefaultModules[1].Title != "本周趋势" || embyRexDefaultModules[2].Title != "正在播出" {
		t.Fatal("home titles no longer describe the weekly or dated query")
	}
}

func TestEmbyLibraryResultsRevalidateNativeProviderIdentity(t *testing.T) {
	refs := embyLibraryRefs([]embyRexDiscoveryItem{{ID: "42", Kind: "movie", IMDBID: "tt1234567"}})
	request := plugin.LibraryMatchRequest{Refs: refs}
	for _, tc := range []struct {
		name string
		edit func(*plugin.LibraryMatchResult)
	}{
		{"scope", func(r *plugin.LibraryMatchResult) { r.Scope = "" }},
		{"revision", func(r *plugin.LibraryMatchResult) { r.LibraryRevision = "" }},
		{"unknown key", func(r *plugin.LibraryMatchResult) { r.Matches[0].Key = "other" }},
		{"kind", func(r *plugin.LibraryMatchResult) { r.Matches[0].Cards[0].ContentKind = "series" }},
		{"wrong provider", func(r *plugin.LibraryMatchResult) { r.Matches[0].Cards[0].TMDBID = "43" }},
		{"conflicting IMDb", func(r *plugin.LibraryMatchResult) { r.Matches[0].Cards[0].IMDBID = "tt7654321" }},
		{"external ID", func(r *plugin.LibraryMatchResult) { r.Matches[0].Cards[0].ID = "rex-external:tmdb:movie:42" }},
		{"URL ID", func(r *plugin.LibraryMatchResult) { r.Matches[0].Cards[0].ID = "https://fixture.invalid/42" }},
		{"unmatched with cards", func(r *plugin.LibraryMatchResult) { r.Matches[0].Status = "unmatched" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := embyLibraryTestResult(request, "scope", "libraries")
			tc.edit(&result)
			if cards, err := embyLibraryMatchedCards(refs, result); err == nil || len(cards) != 0 {
				t.Fatal("bad exact-match response became a playable default card")
			}
		})
	}
	result := embyLibraryTestResult(request, "scope", "libraries")
	result.Matches[0].Cards[0].Title = "Native title, not the discovery title"
	result.Matches[0].Cards[0].PosterURL = "https://fixture.invalid/native-art?api_key=mock"
	cards, err := embyLibraryMatchedCards(refs, result)
	if err != nil || len(cards) != 1 || cards[0].Title != result.Matches[0].Cards[0].Title || cards[0].PosterURL != result.Matches[0].Cards[0].PosterURL {
		t.Fatal("exact match discarded native presentation or replaced it with external metadata")
	}
}

func TestEmbyLibraryMatchCachesWithFakeClockAndBoundsEntries(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var calls atomic.Int32
	partial, fail := false, false
	matcher := &embyLibraryTestPlugin{match: func(_ context.Context, req plugin.LibraryMatchRequest) (plugin.LibraryMatchResult, error) {
		calls.Add(1)
		if fail {
			return plugin.LibraryMatchResult{}, errors.New("private upstream details must not escape")
		}
		r := embyLibraryTestResult(req, "scope", "libraries")
		r.Partial = partial
		return r, nil
	}}
	s := newEmbyLibraryMatchState(ctx, matcher, nil)
	now := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	refs := embyLibraryRefs([]embyRexDiscoveryItem{{ID: "42", Kind: "movie"}})
	if !s.snapshot("popular", refs, false).Loading {
		t.Fatal("match did not start asynchronously")
	}
	s.jobs.Wait()
	for range 50 {
		if snap := s.snapshot("popular", refs, false); snap.Loading || len(snap.Cards) != 1 {
			t.Fatal("warm match missed its in-memory result")
		}
	}
	now = now.Add(4 * time.Minute)
	s.snapshot("popular", refs, false)
	if calls.Load() != 1 {
		t.Fatal("positive cache refetched before five minutes")
	}
	now = now.Add(time.Minute + time.Second)
	partial = true
	s.snapshot("popular", refs, false)
	s.jobs.Wait()
	if calls.Load() != 2 || !s.snapshot("popular", refs, false).Partial {
		t.Fatal("expired result did not refresh")
	}
	now = now.Add(59 * time.Second)
	s.snapshot("popular", refs, false)
	if calls.Load() != 2 {
		t.Fatal("partial cache created a per-frame query storm")
	}
	now = now.Add(2 * time.Second)
	fail = true
	s.snapshot("popular", refs, false)
	s.jobs.Wait()
	if snap := s.snapshot("popular", refs, false); snap.Error != "library_match_unavailable" || len(snap.Cards) != 0 || strings.Contains(snap.Error, "private") {
		t.Fatal("failed match retained unsafe cards or exposed raw error details")
	}
	fail, partial = false, false
	for i := range 12 {
		now = now.Add(time.Second)
		s.snapshot(fmt.Sprint(i), refs, false)
		s.jobs.Wait()
	}
	if len(s.entries) > 8 {
		t.Fatal("library match cache grew without a bound")
	}
}

func TestEmbyLibraryMatchCancellationReplacementAndRevision(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	started, release := make(chan context.Context, 1), make(chan struct{})
	var calls atomic.Int32
	revision := "libraries-a"
	matcher := &embyLibraryTestPlugin{match: func(ctx context.Context, req plugin.LibraryMatchRequest) (plugin.LibraryMatchResult, error) {
		if calls.Add(1) == 1 {
			started <- ctx
			<-release // deliberately ignores cancellation, as a late backend may
		}
		return embyLibraryTestResult(req, "scope", revision), nil
	}}
	s := newEmbyLibraryMatchState(ctx, matcher, nil)
	first := embyLibraryRefs([]embyRexDiscoveryItem{{ID: "42", Kind: "movie"}})
	second := embyLibraryRefs([]embyRexDiscoveryItem{{ID: "43", Kind: "movie"}})
	s.snapshot("popular", first, false)
	var old context.Context
	select {
	case old = <-started:
	case <-time.After(giveUp):
		t.Fatal("match did not start")
	}
	s.snapshot("popular", second, false)
	if old.Err() != context.Canceled {
		t.Fatal("changed candidate identity did not cancel the old lookup")
	}
	close(release)
	s.jobs.Wait()
	if snap := s.snapshot("popular", second, false); len(snap.Cards) != 1 || snap.Cards[0].TMDBID != "43" {
		t.Fatal("late old candidate replaced the current match")
	}
	revision = "libraries-b"
	s.snapshot("top-rated", first, false)
	s.jobs.Wait()
	s.mu.Lock()
	oldCards := len(s.entries["popular"].Cards)
	s.mu.Unlock()
	if oldCards != 0 || s.revision != revision {
		t.Fatal("new enabled-library revision kept an old shelf's private cards")
	}
	stop()
	if snap := s.snapshot("top-rated", first, false); len(snap.Cards) != 0 || snap.Loading {
		t.Fatal("cancelled account exposed cached native cards")
	}
}

func TestEmbyLibraryMatchNoMatcherNeverRendersExternalFallback(t *testing.T) {
	s := newEmbyRexEnhancementState(embyRexEnhancementSources{}, nil)
	defer s.cancel()
	items := []embyRexDiscoveryItem{{ID: "42", Kind: "movie", Title: "external title"}}
	section := s.librarySection(embyRexDefaultModules[0], items, false)
	if len(section.Cards) != 0 {
		t.Fatal("missing native matcher produced an external search card")
	}
	unknown := embyRexDefaultModules[0]
	unknown.File = "untrusted.js"
	if len(s.librarySection(unknown, items, false).Cards) != 0 {
		t.Fatal("unapproved module was admitted to default library shelves")
	}
}
