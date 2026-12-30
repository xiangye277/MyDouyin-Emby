package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/netproxy"
	"douyin/internal/plugin"
	"douyin/internal/rexmeta"
)

func TestEmbyMetadataProxyPrecedenceAndReuse(t *testing.T) {
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy"} {
		t.Setenv(key, "")
	}
	if err := netproxy.SetRuntimeSystemProxy("http://127.0.0.1:18111"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = netproxy.SetRuntimeSystemProxy("") })
	req, _ := http.NewRequest("GET", "https://public.example/metadata", nil)
	proxy, _ := embyMetadataProxy(false, "")(req)
	if proxy == nil || proxy.Port() != "18111" {
		t.Fatal("native metadata ignored system proxy")
	}
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:18112")
	proxy, _ = embyMetadataProxy(false, "")(req)
	if proxy == nil || proxy.Port() != "18112" {
		t.Fatal("native route differs from plugin environment precedence")
	}
	proxy, _ = embyMetadataProxy(false, "http://127.0.0.1:18113")(req)
	if proxy == nil || proxy.Port() != "18113" {
		t.Fatal("explicit proxy lost")
	}
	proxy, err := embyMetadataProxy(true, "http://user:private@127.0.0.1:18113")(req)
	if proxy != nil || err != nil {
		t.Fatal("explicit direct policy did not bypass proxies")
	}
	_, err = embyMetadataProxy(false, "invalid-private-proxy")(req)
	if err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal("invalid route was ignored or disclosed")
	}
	p := &pluginApp{manifest: plugin.Manifest{Network: plugin.NetworkPolicy{ProxyPolicy: "system"}}, proxyURL: "http://127.0.0.1:18113"}
	if embyMetadataHTTPClient(p) != embyMetadataHTTPClient(p) {
		t.Fatal("metadata cards do not share connection pool")
	}
}

func TestEmbyMetadataClientActuallyUsesConfiguredProxy(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("X-Emby-Token") != "" || r.Header.Get("Cookie") != "" {
			t.Error("private media headers leaked into public metadata")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer server.Close()
	p := &pluginApp{manifest: plugin.Manifest{Network: plugin.NetworkPolicy{ProxyPolicy: "system"}}, proxyURL: server.URL}
	req, _ := http.NewRequest("GET", "http://unresolved-metadata.example/fixture", nil)
	resp, err := embyMetadataHTTPClient(p).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if hits.Load() != 1 {
		t.Fatal("native client bypassed the configured route")
	}
}

func TestEmbyMetadataIMDBOnlyAndParentIdentity(t *testing.T) {
	card := embyRexMetadataIdentityCard(plugin.CatalogCard{ContentKind: "episode", TMDBID: "999", IMDBID: "tt9999999", SeriesTMDBID: "42", SeriesIMDBID: "tt1234567", Title: "Private episode"})
	if card.TMDBID != "42" || card.IMDBID != "tt1234567" || card.Title != "" {
		t.Fatal("episode provider identity leaked into show query")
	}
	if key := embyMetadataKey(plugin.CatalogCard{IMDBID: "tt1234567"}, "movie"); key != "movie:imdb:tt1234567" {
		t.Fatalf("IMDb-only blocked: %s", key)
	}
	out, ok := embyPublicSourceProjection("tmdb", rexmeta.Result{TMDBID: "42", Type: "movie", IdentityVerified: true, Title: "Public Title", Year: "2026", Ratings: map[string]string{"tmdb": "6.4"}, Provenance: map[string]string{"tmdb": "tmdb-public-page"}})
	if !ok || !out.IdentityVerified || out.Title != "Public Title" || out.Provenance["tmdb"] != "tmdb-public-page" {
		t.Fatal("verified public identity was discarded")
	}
	old := embyNativeMetadataProgress
	t.Cleanup(func() { embyNativeMetadataProgress = old })
	var queried string
	embyNativeMetadataProgress = func(_ context.Context, _ *rexmeta.Client, _ *pluginApp, card plugin.CatalogCard, _ string, sources []string, publish func(rexmeta.Update)) {
		queried = card.IMDBID
		for _, source := range sources {
			publish(rexmeta.Update{Source: source, Result: rexmeta.Result{Type: "movie", IMDBID: card.IMDBID, Ratings: map[string]string{"trakt": "7.2"}}})
		}
	}
	p := &pluginApp{id: "emby", inst: newFakeEmbyDesktopPlugin()}
	a := &app{posted: make(chan func(), 16), plugins: map[string]*pluginApp{"emby": p}}
	a.embyRexMetadataFor(p, plugin.CatalogCard{IMDBID: "tt1234567"}, "movie")
	embyPublicDrainRatings(t, a, p, "movie:imdb:tt1234567")
	if queried != "tt1234567" || p.rexRatings["movie:imdb:tt1234567"]["trakt"] != "7.2" {
		t.Fatal("IMDb-only request did not reach live coordinator")
	}
}

func TestEmbyMetadataChangedIMDbRevalidatesCachedTrakt(t *testing.T) {
	old := embyNativeMetadataProgress
	t.Cleanup(func() { embyNativeMetadataProgress = old })
	embyNativeMetadataProgress = func(_ context.Context, _ *rexmeta.Client, _ *pluginApp, card plugin.CatalogCard, _ string, sources []string, publish func(rexmeta.Update)) {
		if card.IMDBID != "tt1234567" {
			t.Error("new identifier was not passed")
		}
		for _, source := range sources {
			publish(rexmeta.Update{Source: source, Result: rexmeta.Result{Errors: map[string]string{"trakt": "trakt_identity_conflict"}}})
		}
	}
	inst := newFakeEmbyDesktopPlugin()
	card := plugin.CatalogCard{TMDBID: "42", Title: "Original"}
	entry := &embyRexMetadataState{instance: inst, card: card, identity: embyMetadataIdentity(card), at: map[string]time.Time{}, result: rexmeta.Result{Ratings: map[string]string{"trakt": "8.1"}, Provenance: map[string]string{"trakt": "trakt-tmdb"}}}
	for _, source := range embyMetadataSources {
		entry.at[source] = time.Now()
	}
	p := &pluginApp{id: "emby", inst: inst, rexMetadataState: map[string]*embyRexMetadataState{"movie:42": entry}}
	a := &app{posted: make(chan func(), 16), plugins: map[string]*pluginApp{"emby": p}}
	card.IMDBID = "tt1234567"
	if out := a.embyRexMetadataFor(p, card, "movie"); out.Ratings["trakt"] != "" {
		t.Fatal("new IMDb identity retained unchecked old rating")
	}
	embyPublicDrainRatings(t, a, p, "movie:42")
	if entry.result.Errors["trakt"] != "trakt_identity_conflict" {
		t.Fatal("identifier change did not revalidate source")
	}
	dst := rexmeta.Result{Title: "private label", OriginalTitle: "private original", EnglishTitle: "private English", Year: "1999"}
	embyMetadataMergeSource(&dst, "tmdb", rexmeta.Result{IdentityVerified: true, Title: "Public name"})
	if !dst.IdentityVerified || dst.Title != "Public name" || dst.OriginalTitle != "" || dst.EnglishTitle != "" || dst.Year != "" {
		t.Fatal("verified identity retained unverified old fields")
	}
}
