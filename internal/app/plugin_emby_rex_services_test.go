package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
	"douyin/internal/rexmeta"
)

func TestEmbyRexEmbeddedRegistryNeedsNoGatewayKey(t *testing.T) {
	t.Setenv("MYEMBY_RESOURCE_SOURCE", "")
	t.Setenv("REX_RESOURCES_MASTER_KEY", "")
	t.Setenv("REX_RESOURCE_KEY", "")
	env, p, _ := rexHomeFixture(t, nil)
	env.a.pluginSelectRoot(pluginRootResources)
	env.wait(t, "embedded module registry", func() bool { return p.rexResLoaded && !p.rexResLoading })
	var doc embyRexResDoc
	if err := json.Unmarshal(p.rexResJSON, &doc); err != nil {
		t.Fatal(err)
	}
	if p.rexResErr != "" || p.rexResRemote || len(doc.Modules) != 31 {
		t.Fatalf("local registry: remote=%v count=%d error=%s", p.rexResRemote, len(doc.Modules), p.rexResErr)
	}
	protected, enabled := 0, 0
	for _, m := range doc.Modules {
		if m.Encrypted {
			protected++
			if m.Executable {
				t.Fatal("protected source executable")
			}
		}
		if m.Executable {
			enabled++
		}
	}
	if protected != 10 || enabled != 12 {
		t.Fatalf("registry states protected=%d enabled=%d", protected, enabled)
	}
	if env.tt.HasText("未配置 REX_RESOURCES_MASTER_KEY") {
		t.Fatal("local registry asked for remote gateway credentials")
	}
	clickEmbySecondary(t, env, "授权外部网关")
	env.tt.Frame()
	if !p.rexResRemote || !strings.Contains(p.rexResErr, "REX_RESOURCES_MASTER_KEY") {
		t.Fatal("explicit remote gateway no longer enforces its key")
	}
}

func TestEmbyRexEmbeddedResultsOpenLibrarySearch(t *testing.T) {
	t.Setenv("MYEMBY_RESOURCE_SOURCE", "")
	env, p, fake := rexHomeFixture(t, nil)
	old := embyEmbeddedRun
	var calls atomic.Int32
	embyEmbeddedRun = func(_ context.Context, owner *pluginApp, module, function string, params map[string]any) ([]byte, error) {
		calls.Add(1)
		if owner != p || module != "fixture.js" || function != "listTitles" {
			return nil, fmt.Errorf("unexpected input")
		}
		return []byte(`{"runtime":"embedded-go","result":[{"id":"movie.157336","type":"tmdb","title":"本地查找样例","releaseDate":"2014-11-07","posterPath":"/fixture.jpg"}]}`), nil
	}
	t.Cleanup(func() { embyEmbeddedRun = old })
	p.rexResLoaded, p.rexResSourceChosen = true, true
	p.rexResJSON = []byte(`{"modules":[{"index":0,"title":"内嵌样例","file":"fixture.js","functions":["listTitles"],"embedded":true,"executable":true,"functionStates":{"listTitles":{"executable":true}}}],"providers":[]}`)
	env.a.pluginSelectRoot(pluginRootResources)
	env.tt.Frame()
	clickEmbySecondary(t, env, "内嵌样例")
	clickEmbySecondary(t, env, "listTitles")
	env.wait(t, "module results", func() bool { return !p.rexResRunning && p.rexResOut != "" })
	clickEmbySecondary(t, env, "在媒体库查找 · 本地查找样例")
	env.wait(t, "local library search", func() bool { return p.top() != nil && p.top().query == "本地查找样例" })
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if calls.Load() != 1 || len(fake.resolveCalls) != 0 {
		t.Fatal("external TMDB identity was directly sent to playback")
	}
}

func TestEmbyRexNativeRatingsAndPlatformLogos(t *testing.T) {
	t.Setenv("MYEMBY_GATEWAY_URL", "")
	old := embyNativeMetadata
	var calls atomic.Int32
	embyNativeMetadata = func(_ context.Context, _ *pluginApp, card plugin.CatalogCard, typ string) rexmeta.Result {
		calls.Add(1)
		return rexmeta.Result{Ratings: map[string]string{"tmdb": "8.5", "trakt": "8.9", "rotten-critics": "73%", "rotten-audience": "87%"}, Platforms: []rexmeta.Platform{{Name: "Netflix", Source: "tmdb-watch-provider", Region: "CN", Kind: "flatrate"}}}
	}
	t.Cleanup(func() { embyNativeMetadata = old })
	env, p, _ := rexHomeFixture(t, []plugin.CatalogCard{{ID: "one", Title: "测试剧目", TMDBID: "157336", ContentKind: "movie", PosterURL: "fixture"}})
	env.wait(t, "native ratings and platform", func() bool { return !p.rexRatingBusy["movie:157336"] && env.tt.HasText("73%") })
	for _, name := range []string{"TMDB", "Trakt", "RT", "观众", "Netflix"} {
		if _, ok := env.tt.AccessByRole(ui.RoleImage, name); !ok {
			t.Fatalf("missing real source/platform image %q", name)
		}
	}
	for _, value := range []string{"8.5", "8.9", "73%", "87%"} {
		if !env.tt.HasText(value) {
			t.Fatalf("missing returned rating %s", value)
		}
	}
	env.tt.Frame()
	env.tt.Advance(time.Second)
	if calls.Load() != 1 {
		t.Fatalf("duplicate metadata requests: %d", calls.Load())
	}
	embyPauseMetadata(p)
	env.tt.Frame()
	if calls.Load() != 1 || !env.tt.HasText("8.9") {
		t.Fatal("temporary suspension discarded settled metadata")
	}
}

func TestEmbyRexResultMappingRejectsPrivateAndNonImageURLs(t *testing.T) {
	for _, url := range []string{"https://127.0.0.1/private", "file:///tmp/private", "https://example.invalid/video.mp4"} {
		raw := fmt.Sprintf(`{"result":[{"title":"title","posterPath":%q}]}`, url)
		items := embyRexResultItems(raw)
		if len(items) != 1 || items[0].Poster != "" {
			t.Fatalf("untrusted image source retained: %+v", items)
		}
	}
	if items := embyRexResultItems(`{"result":[{"id":"movie.101","type":"tmdb"}]}`); len(items) != 0 {
		t.Fatal("fabricated title from unresolved external identity")
	}
}

func TestEmbyRexIdentityResultsUseAuthorizedMetadata(t *testing.T) {
	raw := []byte(`{"result":[{"id":"movie.101","type":"tmdb"},{"id":"https://private.invalid","type":"tmdb"}]}`)
	calls := 0
	out := embyRexEnrichIdentities(context.Background(), raw, func(_ context.Context, path string, params map[string]any) (any, error) {
		calls++
		if path != "/movie/101" || params["language"] != "zh-CN" {
			t.Fatal("unexpected lookup")
		}
		return map[string]any{"id": 101, "title": "来自数据接口的片名", "poster_path": "/real.jpg", "release_date": "2020-01-01"}, nil
	})
	items := embyRexResultItems(string(out))
	if calls != 1 || len(items) != 1 || items[0].Title != "来自数据接口的片名" || items[0].TMDBID != "101" {
		t.Fatalf("identity resolution: %s", out)
	}
}

func TestEmbyRexMetadataPublishesFastSourceBeforeSlowOnes(t *testing.T) {
	t.Setenv("MYEMBY_GATEWAY_URL", "")
	old := embyNativeMetadataProgress
	release := make(chan struct{})
	done := make(chan struct{})
	var calls atomic.Int32
	embyNativeMetadataProgress = func(ctx context.Context, _ *rexmeta.Client, _ *pluginApp, _ plugin.CatalogCard, _ string, _ []string, publish func(rexmeta.Update)) {
		calls.Add(1)
		publish(rexmeta.Update{Source: "trakt", Result: rexmeta.Result{Ratings: map[string]string{"trakt": "8.9"}}})
		select {
		case <-release:
		case <-ctx.Done():
			close(done)
			return
		}
		publish(rexmeta.Update{Source: "tmdb", Result: rexmeta.Result{Ratings: map[string]string{"tmdb": "8.5"}}})
		publish(rexmeta.Update{Source: "rottenTomatoes", Result: rexmeta.Result{Ratings: map[string]string{"rotten-critics": "73%", "rotten-audience": "87%"}}})
		publish(rexmeta.Update{Source: "platforms", Result: rexmeta.Result{}, Complete: true})
		close(done)
	}
	t.Cleanup(func() { embyNativeMetadataProgress = old })
	env, p, _ := rexHomeFixture(t, []plugin.CatalogCard{{ID: "fast", Title: "分源结果", ContentKind: "movie", TMDBID: "157336", PosterURL: "fixture"}})
	t.Cleanup(func() {
		embyCancelMetadata(p)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("metadata worker did not stop")
		}
	})
	env.wait(t, "quick Trakt published", func() bool { return env.tt.HasText("8.9") })
	if !p.rexRatingBusy["movie:157336"] || env.tt.HasText("8.5") {
		t.Fatal("quick result waited for the complete metadata batch")
	}
	for range 4 {
		env.tt.Frame()
	}
	if calls.Load() != 1 {
		t.Fatal("repeated frames duplicated a pending metadata batch")
	}
	close(release)
	env.wait(t, "remaining sources published", func() bool { return !p.rexRatingBusy["movie:157336"] && env.tt.HasText("73%") })
	if !env.tt.HasText("8.9") || !env.tt.HasText("8.5") {
		t.Fatal("a later source erased the earlier rating")
	}
}

func TestEmbyRexMetadataRetriesOnlyFailedSources(t *testing.T) {
	t.Setenv("MYEMBY_GATEWAY_URL", "")
	old := embyNativeMetadataProgress
	requests := make(chan []string, 4)
	embyNativeMetadataProgress = func(_ context.Context, _ *rexmeta.Client, _ *pluginApp, _ plugin.CatalogCard, _ string, sources []string, publish func(rexmeta.Update)) {
		requests <- slices.Clone(sources)
		for i, source := range sources {
			result := rexmeta.Result{Ratings: map[string]string{}, Errors: map[string]string{}}
			if source == "trakt" {
				result.Ratings["trakt"] = "8.9"
			} else {
				result.Errors[source] = "tmdb_not_configured"
			}
			publish(rexmeta.Update{Source: source, Result: result, Complete: i == len(sources)-1})
		}
	}
	t.Cleanup(func() { embyNativeMetadataProgress = old })
	env, p, _ := rexHomeFixture(t, []plugin.CatalogCard{{ID: "work", Title: "来源失败", ContentKind: "movie", TMDBID: "100", PosterURL: "fixture"}})
	env.wait(t, "first source attempt", func() bool { return p.rexMetadataState["movie:100"] != nil && !p.rexRatingBusy["movie:100"] })
	first := <-requests
	if len(first) != 4 {
		t.Fatalf("first sources %v", first)
	}
	clickEmbySecondary(t, env, "评分来源状态")
	if !env.tt.HasText("缺少 TMDB 配置") {
		t.Fatal("partial failure was hidden behind the successful Trakt rating")
	}
	clickEmbySecondary(t, env, "重试缺失评分")
	env.wait(t, "selective retry", func() bool { return len(requests) > 0 && !p.rexRatingBusy["movie:100"] })
	retry := <-requests
	if slices.Contains(retry, "trakt") || len(retry) != 3 {
		t.Fatalf("successful source refetched or missing retry: %v", retry)
	}
	if !env.tt.HasText("8.9") {
		t.Fatal("retry discarded existing success")
	}
}

func TestEmbyRexIdentityHydrationIsBoundedConcurrentAndDeduplicated(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := make(chan string, 12)
	gate := make(chan struct{})
	done := make(chan []byte, 1)
	var active, maxActive, calls atomic.Int32
	lookup := func(ctx context.Context, path string, _ map[string]any) (any, error) {
		calls.Add(1)
		current := active.Add(1)
		defer active.Add(-1)
		for {
			previous := maxActive.Load()
			if previous >= current || maxActive.CompareAndSwap(previous, current) {
				break
			}
		}
		entered <- path
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		id, _ := strconv.Atoi(strings.TrimPrefix(path, "/movie/"))
		return map[string]any{"id": id, "title": fmt.Sprint("真实结果", id)}, nil
	}
	go func() {
		done <- embyRexEnrichIdentities(ctx, []byte(`{"result":[{"id":"movie.1"},{"id":"movie.2"},{"id":"movie.3"},{"id":"movie.1"},{"id":"movie.4"}]}`), lookup)
	}()
	for range 3 {
		select {
		case <-entered:
		case <-time.After(3 * time.Second):
			t.Fatal("identity lookups remained serial")
		}
	}
	if calls.Load() != 3 || maxActive.Load() != 3 {
		t.Fatalf("unbounded or serial hydration calls=%d concurrent=%d", calls.Load(), maxActive.Load())
	}
	close(gate)
	var raw []byte
	select {
	case raw = <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("identity hydration did not finish")
	}
	if calls.Load() != 4 || maxActive.Load() > 3 {
		t.Fatalf("duplicates fetched or concurrency overflow: %d/%d", calls.Load(), maxActive.Load())
	}
	items := embyRexResultItems(string(raw))
	if len(items) != 5 || items[0].TMDBID != "1" || items[3].TMDBID != "1" || items[4].TMDBID != "4" {
		t.Fatalf("display order changed: %s", raw)
	}
}
