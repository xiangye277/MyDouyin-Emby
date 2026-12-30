package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/rexmeta"
)

func embyPublicFixtureDiscovery(id, suffix string) rexmeta.PublicDiscovery {
	source := map[string]string{"now-playing": "douban", "weekly": "trakt", "on-air": "trakt", "anime-today": "trakt"}[id]
	tmdb := onOff(source == "douban", "", "99")
	return rexmeta.PublicDiscovery{Source: source, Title: "Fixture " + source, Items: []rexmeta.DiscoveryItem{
		{Source: source, ID: "42", TMDBID: tmdb, Kind: "movie", Title: "Public fixture " + suffix, Year: 2020, Score: "8.4"},
		{Source: "emby", ID: "43", Kind: "movie", Title: "Mismatched source must not survive"},
		{Source: source, ID: "not-a-provider-id", Kind: "movie", Title: "Invalid ID"},
	}}
}

func embyPublicDiscoveryState(t *testing.T, cache *embyPublicCache, sources embyRexEnhancementSources) *embyRexEnhancementState {
	t.Helper()
	s := newEmbyRexEnhancementState(sources, nil)
	s.cache, s.cacheRegion = cache, "public:CN:v1:discovery"
	t.Cleanup(func() { s.cancel(); s.jobs.Wait() })
	return s
}

func TestEmbyPublicDiscoveryNoKeyAllDefaultsAndWarmRefresh(t *testing.T) {
	root := t.TempDir()
	cache := &embyPublicCache{root: root}
	defer cache.close()
	var moduleCalls, publicCalls atomic.Int32
	s := embyPublicDiscoveryState(t, cache, embyRexEnhancementSources{
		module: func(context.Context, embyRexModuleSpec) ([]byte, error) {
			moduleCalls.Add(1)
			return nil, rexmeta.ErrTMDBNotConfigured
		},
		public: func(_ context.Context, id string) (rexmeta.PublicDiscovery, error) {
			publicCalls.Add(1)
			return embyPublicFixtureDiscovery(id, "cold"), nil
		},
	})
	storedAt := map[string]time.Time{}
	for _, spec := range embyRexDefaultModules {
		s.moduleShelf(spec, false)
		s.jobs.Wait() // make missingUntil deterministic before the next default
		shelf := s.moduleShelf(spec, false)
		wantSource := onOff(spec.ID == "now-playing", "douban", "trakt")
		if shelf.Loading || shelf.Error != "" || shelf.Source != wantSource || shelf.PrimaryError != "tmdb_not_configured" || len(shelf.Items) != 1 {
			t.Fatalf("default %s did not reach its independently identified public fallback", spec.ID)
		}
		if shelf.Items[0].Source != wantSource || shelf.Items[0].ID != "42" || shelf.Items[0].TMDBID != onOff(wantSource == "douban", "", "99") {
			t.Fatal("public provider identity was relabeled or conflated with a linked TMDB ID")
		}
		section := embyRexDiscoverySection(spec, shelf.Items)
		if len(section.Cards) != 1 || section.Cards[0].ID != "rex-external:"+wantSource+":movie:42" || section.Cards[0].TMDBID != "" {
			t.Fatal("external provider ID escaped into a playable/library or guessed TMDB identity")
		}
		var snapshot embyPublicDiscoverySnapshot
		entry, hit := cache.get(s.cacheRegion, "home-v3:"+embyHomeDay(s.now())+":"+spec.ID, &snapshot)
		if !hit {
			t.Fatalf("default %s was not persisted", spec.ID)
		}
		storedAt[spec.ID] = entry.StoredAt
	}
	if moduleCalls.Load() != 1 || publicCalls.Load() != 4 || !s.missing() {
		t.Fatalf("missing key should suppress only module work: module=%d public=%d", moduleCalls.Load(), publicCalls.Load())
	}
	s.cancel()
	s.jobs.Wait()
	cache.close()
	warmCache := &embyPublicCache{root: root}
	defer warmCache.close()
	var warmModules, warmPublic atomic.Int32
	warm := embyPublicDiscoveryState(t, warmCache, embyRexEnhancementSources{
		module: func(context.Context, embyRexModuleSpec) ([]byte, error) {
			warmModules.Add(1)
			return nil, rexmeta.ErrTMDBNotConfigured
		},
		public: func(_ context.Context, id string) (rexmeta.PublicDiscovery, error) {
			warmPublic.Add(1)
			return embyPublicFixtureDiscovery(id, "refreshed"), nil
		},
	})
	for _, spec := range embyRexDefaultModules {
		warm.moduleShelf(spec, false)
		warm.jobs.Wait()
		shelf := warm.moduleShelf(spec, false)
		if !shelf.Cached || shelf.Loading || len(shelf.Items) != 1 || !shelf.At.Equal(storedAt[spec.ID]) {
			t.Fatal("second state did not restore cached rows with their original StoredAt")
		}
	}
	if warmModules.Load() != 0 || warmPublic.Load() != 0 {
		t.Fatal("warm discovery state called module/public adapters")
	}
	warm.moduleShelf(embyRexDefaultModules[0], true)
	warm.jobs.Wait()
	shelf := warm.moduleShelf(embyRexDefaultModules[0], false)
	if warmModules.Load() != 1 || warmPublic.Load() != 1 || shelf.Cached || len(shelf.Items) != 1 || !strings.HasSuffix(shelf.Items[0].Title, "refreshed") {
		t.Fatal("explicit refresh did not bypass both memory and persistent caches")
	}
}

func TestEmbyPublicDiscoveryClearRejectsInflightCacheWrite(t *testing.T) {
	cache := &embyPublicCache{root: t.TempDir()}
	defer cache.close()
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	s := embyPublicDiscoveryState(t, cache, embyRexEnhancementSources{module: func(ctx context.Context, _ embyRexModuleSpec) ([]byte, error) {
		close(started)
		select {
		case <-release:
			return []byte(`{"result":[{"id":42,"type":"tmdb","mediaType":"movie","title":"Public fixture"}]}`), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}})
	spec := embyRexDefaultModules[0]
	s.moduleShelf(spec, false)
	rexEnhancementSignal(t, started)
	if err := cache.clear(); err != nil {
		t.Fatal(err)
	}
	unblock()
	s.jobs.Wait()
	var cached embyPublicDiscoverySnapshot
	if _, hit := cache.get(s.cacheRegion, "home-v3:"+embyHomeDay(s.now())+":"+spec.ID, &cached); hit || cache.stats().Entries != 0 {
		t.Fatal("pre-clear discovery response repopulated persistent cache")
	}
}

func TestEmbyPublicDiscoveryFailureUsesStableCodes(t *testing.T) {
	for _, tc := range []struct {
		index int
		err   error
		want  string
	}{
		{0, errors.New("trakt_http_403"), "trakt_http_403"},
		{1, errors.New("jikan_http_429"), "jikan_http_429"},
		{2, errors.New("bangumi_invalid_json"), "bangumi_invalid_json"},
		{0, context.DeadlineExceeded, "metadata_timeout"},
		{1, errors.New("unsafe https://private.invalid/?api_key=fixture-private-value"), "metadata_request_failed"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			cache := &embyPublicCache{root: t.TempDir()}
			defer cache.close()
			var calls atomic.Int32
			s := embyPublicDiscoveryState(t, cache, embyRexEnhancementSources{
				module: func(context.Context, embyRexModuleSpec) ([]byte, error) { return nil, rexmeta.ErrTMDBNotConfigured },
				public: func(context.Context, string) (rexmeta.PublicDiscovery, error) {
					calls.Add(1)
					return rexmeta.PublicDiscovery{}, tc.err
				},
			})
			spec := embyRexDefaultModules[tc.index]
			s.moduleShelf(spec, false)
			s.jobs.Wait()
			shelf := s.moduleShelf(spec, false)
			if shelf.Error != tc.want || shelf.PrimaryError != "tmdb_not_configured" || len(shelf.Items) != 0 || cache.stats().Entries != 0 {
				t.Fatal("public failure lost its stable code or was positively persisted")
			}
			for range 10 {
				s.moduleShelf(spec, false)
			}
			if calls.Load() != 1 {
				t.Fatal("public error caused a per-frame retry storm")
			}
		})
	}
}
