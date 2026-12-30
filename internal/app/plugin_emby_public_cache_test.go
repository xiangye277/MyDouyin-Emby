package app

import (
	"context"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/plugin"
	"douyin/internal/rexmeta"
)

func embyPublicFixtureMetadata() rexmeta.Result {
	return rexmeta.Result{
		TMDBID: "42", Type: "movie", Region: "CN",
		Title: "private-request-title", OriginalTitle: "private-original-title", EnglishTitle: "private-english-title", Year: "2020",
		TitleLogoURL:  "https://image.tmdb.org/t/p/original/fixture-logo.png",
		Ratings:       map[string]string{"tmdb": "8.1", "trakt": "8.2", "rotten-critics": "91%", "rotten-audience": "88%"},
		RatingArtwork: map[string]string{"tmdb": "tmdb", "trakt": "trakt", "rotten-critics": "certified-fresh", "rotten-audience": "verified-hot"},
		Platforms: []rexmeta.Platform{
			{ID: 1, Name: "Fixture Network", Source: "tmdb-network", Kind: "network", Region: "US"},
			{ID: 2, Name: "Fixture Provider", Source: "tmdb-watch-provider", Kind: "flatrate", Region: "CN"},
			{ID: 3, Name: "private-library-label", Source: "emby", Kind: "private"},
		},
		Errors: map[string]string{"unrelated": "private-upstream-error"},
	}
}

func embyPublicAssertNoPrivateFixture(t *testing.T, data []byte) {
	t.Helper()
	for _, marker := range []string{"private-request-title", "private-original-title", "private-english-title", "private-library-label", "private-upstream-error"} {
		if strings.Contains(string(data), marker) {
			t.Fatal("public cache retained a private request field or upstream error")
		}
	}
}

func embyPublicAssertDiskProjection(t *testing.T, root string) {
	t.Helper()
	files := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files++
		embyPublicAssertNoPrivateFixture(t, body)
		return nil
	})
	if err != nil || files == 0 {
		t.Fatalf("temporary public cache was not inspectable: files=%d error=%v", files, err)
	}
}

func TestEmbyPublicCacheSourceProjection(t *testing.T) {
	for _, source := range embyMetadataSources {
		t.Run(source, func(t *testing.T) {
			input := embyPublicFixtureMetadata()
			out, ok := embyPublicSourceProjection(source, input)
			if !ok || out.TMDBID != "42" || out.Type != "movie" || out.Region != "CN" {
				t.Fatal("successful source lost its public identity")
			}
			if out.Title != "" || out.OriginalTitle != "" || out.EnglishTitle != "" || out.Year != "" || len(out.Errors) != 0 {
				t.Fatal("source projection retained request identity text or errors")
			}
			wantRatings, wantArt := map[string]string{}, map[string]string{}
			for _, key := range embyMetadataSourceRating(source) {
				if value := input.Ratings[key]; value != "" {
					wantRatings[key], wantArt[key] = value, input.RatingArtwork[key]
				}
			}
			if !maps.Equal(out.Ratings, wantRatings) || !maps.Equal(out.RatingArtwork, wantArt) {
				t.Fatal("source projection mixed another provider's ratings/artwork")
			}
			wanted := map[string]string{"tmdb": "tmdb-network", "platforms": "tmdb-watch-provider"}[source]
			if (len(out.Platforms) == 1) != (wanted != "") {
				t.Fatal("projection mixed provider/platform rows")
			}
			for _, row := range out.Platforms {
				if row.Source != wanted {
					t.Fatal("projection crossed a platform source")
				}
			}
			if (out.TitleLogoURL != "") != (source == "tmdb") {
				t.Fatal("title logo crossed source ownership")
			}
			input.Ratings["tmdb"] = "mutated"
			input.Platforms[0].Name = "mutated"
			if out.Ratings["tmdb"] == "mutated" || len(out.Platforms) > 0 && out.Platforms[0].Name == "mutated" {
				t.Fatal("projection aliases mutable input")
			}
			body, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			embyPublicAssertNoPrivateFixture(t, body)
			cache := &embyPublicCache{root: t.TempDir()}
			defer cache.close()
			cache.put(context.Background(), cache.generation(), "public:CN:v1:source", "movie:42:"+source, out, time.Hour)
			var cached rexmeta.Result
			if _, hit := cache.get("public:CN:v1:source", "movie:42:"+source, &cached); !hit {
				t.Fatal("projected public result did not persist")
			}
			embyPublicAssertDiskProjection(t, cache.root)
		})
	}
	for _, source := range embyMetadataSources {
		for _, failed := range []string{source, "request"} {
			in := embyPublicFixtureMetadata()
			in.Errors[failed] = "private-upstream-error"
			if _, ok := embyPublicSourceProjection(source, in); ok {
				t.Fatal("failed source/request was eligible for positive persistence")
			}
		}
	}
}

func TestEmbyPublicCacheWarmTimeClearEpochAndClose(t *testing.T) {
	root, ns, key := t.TempDir(), "public:CN:v1:source", "movie:42:trakt"
	cache := &embyPublicCache{root: root}
	defer cache.close()
	value, _ := embyPublicSourceProjection("trakt", embyPublicFixtureMetadata())
	cache.put(context.Background(), cache.generation(), ns, key, value, time.Hour)
	var got rexmeta.Result
	first, hit := cache.get(ns, key, &got)
	if !hit || !first.Hit || first.StoredAt.IsZero() || !first.ExpiresAt.After(first.StoredAt) {
		t.Fatal("initial cache entry has no original freshness metadata")
	}
	cache.close()
	warm := &embyPublicCache{root: root}
	defer warm.close()
	second, hit := warm.get(ns, key, &got)
	if !hit || !second.StoredAt.Equal(first.StoredAt) || !second.ExpiresAt.Equal(first.ExpiresAt) || got.Ratings["trakt"] != "8.2" {
		t.Fatal("warm process reset the entry's original freshness or lost its value")
	}
	oldEpoch := warm.generation()
	if err := warm.clear(); err != nil || warm.generation() == oldEpoch || warm.stats().Entries != 0 {
		t.Fatal("clear did not remove entries and advance generation")
	}
	warm.put(context.Background(), oldEpoch, ns, key, value, time.Hour)
	if _, hit := warm.get(ns, key, &got); hit {
		t.Fatal("a pre-clear worker repopulated the cache with its old epoch")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	warm.put(ctx, warm.generation(), ns, key, value, time.Hour)
	if warm.stats().Entries != 0 {
		t.Fatal("canceled worker populated public cache")
	}
	warm.put(context.Background(), warm.generation(), ns, key, value, time.Hour)
	if _, hit := warm.get(ns, key, &got); !hit {
		t.Fatal("current generation could not store data after clear")
	}
	warm.close()
	warm.put(context.Background(), warm.generation(), ns, "movie:99:trakt", value, time.Hour)
	if _, hit := warm.get(ns, key, &got); hit || warm.stats().Entries != 0 {
		t.Fatal("closed handle reopened its store")
	}
	reopened := &embyPublicCache{root: root}
	defer reopened.close()
	if _, hit := reopened.get(ns, key, &got); !hit || reopened.stats().Entries != 1 {
		t.Fatal("close deleted settled data or admitted a post-close write")
	}
}

func TestEmbyPublicCacheSharedWindowsClearEpoch(t *testing.T) {
	host := &app{cacheDir: t.TempDir()}
	left := &app{host: host, cacheDir: host.cacheDir}
	right := &app{host: host, cacheDir: host.cacheDir}
	// The first request may come from a detached tab before the main window
	// ever renders MyEmby. Ownership must still belong to the host app.
	leftCache := left.embyPublicCacheHandle()
	rightCache := right.embyPublicCacheHandle()
	if leftCache == nil || leftCache != rightCache || leftCache != host.embyPublicCacheHandle() {
		t.Fatal("windows sharing a directory opened distinct cache handles/stores")
	}
	defer leftCache.close()
	if left.embyPublicCache != nil || right.embyPublicCache != nil || host.embyPublicCache != leftCache {
		t.Fatal("a child window can accidentally own/close the host's shared cache")
	}
	const ns, key = "public:CN:v1:source", "movie:42:trakt"
	value, _ := embyPublicSourceProjection("trakt", embyPublicFixtureMetadata())
	oldEpoch := rightCache.generation()
	rightCache.put(context.Background(), oldEpoch, ns, key, value, time.Hour)
	if err := leftCache.clear(); err != nil {
		t.Fatal(err)
	}
	rightCache.put(context.Background(), oldEpoch, ns, key, value, time.Hour)
	var got rexmeta.Result
	if _, hit := host.embyPublicCacheHandle().get(ns, key, &got); hit || rightCache.stats().Entries != 0 {
		t.Fatal("another window's pre-clear worker repopulated the shared directory")
	}
	rightCache.put(context.Background(), rightCache.generation(), ns, key, value, time.Hour)
	if _, hit := leftCache.get(ns, key, &got); !hit || got.Ratings["trakt"] != "8.2" {
		t.Fatal("windows cannot observe a current-generation shared write")
	}
}

func embyPublicDrainRatings(t *testing.T, a *app, p *pluginApp, key string) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for p.rexRatingBusy[key] {
		select {
		case fn := <-a.posted:
			fn()
		case <-deadline.C:
			t.Fatal("isolated rating worker did not finish")
		}
	}
}

func TestEmbyPublicCacheRatingsWarmCoordinator(t *testing.T) {
	t.Setenv("MYEMBY_GATEWAY_URL", "")
	t.Setenv("TMDB_API_KEY", "")
	t.Setenv("MYEMBY_REGION", "CN")
	old := embyNativeMetadataProgress
	defer func() { embyNativeMetadataProgress = old }()
	var calls atomic.Int32
	embyNativeMetadataProgress = func(_ context.Context, _ *rexmeta.Client, _ *pluginApp, _ plugin.CatalogCard, _ string, sources []string, publish func(rexmeta.Update)) {
		calls.Add(1)
		for _, source := range sources {
			publish(rexmeta.Update{Source: source, Result: embyPublicFixtureMetadata()})
		}
	}
	root := t.TempDir()
	newHost := func() (*app, *pluginApp) {
		p := &pluginApp{id: "emby", inst: newFakeEmbyDesktopPlugin()}
		a := &app{cacheDir: root, posted: make(chan func(), 16), plugins: map[string]*pluginApp{"emby": p}}
		t.Cleanup(func() { embyCancelMetadata(p); a.embyPublicCacheHandle().close() })
		return a, p
	}
	a, p := newHost()
	card := plugin.CatalogCard{TMDBID: "42", Title: "private-request-title", ContentKind: "movie"}
	a.embyRexMetadataFor(p, card, "movie")
	embyPublicDrainRatings(t, a, p, "movie:42")
	if calls.Load() != 1 {
		t.Fatal("cold coordinator did not request metadata exactly once")
	}
	storedAt := map[string]time.Time{}
	for _, source := range embyMetadataSources {
		var out rexmeta.Result
		entry, hit := a.embyPublicCache.get("public:CN:v1:source", "identity-v2:movie:42::"+source, &out)
		if !hit {
			t.Fatalf("source %s was not independently persisted", source)
		}
		storedAt[source] = entry.StoredAt
	}
	a.embyPublicCache.close()
	warmApp, warmPlugin := newHost()
	warmApp.embyRexMetadataFor(warmPlugin, card, "movie")
	embyPublicDrainRatings(t, warmApp, warmPlugin, "movie:42")
	if calls.Load() != 1 {
		t.Fatal("second app instance fetched an already persisted metadata source")
	}
	for _, source := range embyMetadataSources {
		if !warmPlugin.rexMetadataState["movie:42"].at[source].Equal(storedAt[source]) {
			t.Fatalf("warm source %s reset its original StoredAt", source)
		}
	}
	embyPublicAssertDiskProjection(t, root)
}
