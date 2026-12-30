package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MoeForge/moejs"
)

// All servers, credentials, plugin installs and profiles in these tests are
// disposable fixtures. No installed profile or real metadata/media is used.
func openTMDBBridgeFixture(t *testing.T, handler http.HandlerFunc, key string) (*scriptInstance, *httptest.Server) {
	t.Helper()
	emby, _ := newMockEmbyServer(t, "/emby")
	t.Cleanup(emby.Close)
	tmdb := httptest.NewServer(handler)
	t.Cleanup(tmdb.Close)
	inst := openTestEmby(t, emby.URL, RegistryOptions{})
	_, err := inst.(Configurable).CallAction(context.Background(), "set_tmdb_key", map[string]string{
		"value": key, "tmdb_api_base": tmdb.URL,
	})
	if err != nil {
		t.Fatal("configure fixture TMDB:", err)
	}
	return inst.(*scriptInstance), tmdb
}

func TestTMDBMetadataBridgeHomeDiscoveryRangeFilters(t *testing.T) {
	var hits atomic.Int32
	inst, _ := openTMDBBridgeFixture(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		q := r.URL.Query()
		if q.Get("air_date.gte") != "2026-12-31" || q.Get("air_date.lte") != "2026-12-31" || q.Get("with_genres") != "16" || q.Get("vote_count.gte") != "2" {
			t.Error("home query lost its day or genre")
		}
		_, _ = io.WriteString(w, `{"results":[]}`)
	}, "fixture-tmdb-range")
	if _, err := inst.RequestTMDB(context.Background(), "/discover/tv", map[string]any{"air_date.gte": "2026-12-31", "air_date.lte": "2026-12-31", "with_genres": "16", "vote_count.gte": "2"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []struct{ path, key string }{{"/movie/1", "air_date.gte"}, {"/discover/tv", "api_key.gte"}, {"/discover/tv", "unknown.key"}, {"/discover/tv", "air_date.gte.more"}} {
		if _, err := inst.RequestTMDB(context.Background(), bad.path, map[string]any{bad.key: "abc"}); err == nil {
			t.Fatalf("accepted %s", bad.key)
		}
	}
	if hits.Load() != 1 {
		t.Fatal("invalid filters reached the network")
	}
}

func TestTMDBMetadataBridgeUnsupported(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeDevPluginFiles(t, dir, `{"id":"plain","name":"Plain","label":"Plain","entry":"plugin.ts"}`, `export function homeFeed() { return { sections: [] }; }`)
	inst, err := LoadDir(dir, RuntimeConfig{ProfileDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inst.Close() })
	provider, ok := inst.(TMDBMetadataProvider)
	if !ok {
		t.Fatal("scriptInstance must expose the optional bridge")
	}
	if out, err := provider.RequestTMDB(context.Background(), "/movie/42", nil); out != nil || !errors.Is(err, ErrUnsupported) {
		t.Fatalf("missing export: out=%s err=%v", out, err)
	}
	if _, err := inst.HomeFeed(context.Background(), ""); err != nil {
		t.Fatal("optional bridge must not affect other plugin hooks:", err)
	}
}

func TestTMDBMetadataBridgeNotConfigured(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	inst, _ := openTMDBBridgeFixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = io.WriteString(w, `{}`)
	}, "")
	if out, err := inst.RequestTMDB(context.Background(), "/movie/42", nil); out != nil || !errors.Is(err, ErrTMDBNotConfigured) || err.Error() != "tmdb_not_configured" {
		t.Fatalf("missing key: out=%s err=%v", out, err)
	}
	if requests.Load() != 0 {
		t.Fatal("unconfigured metadata must not reach the network")
	}
}

func TestTMDBMetadataBridgeUsesConfiguredAuthorization(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		bearer    bool
	}{
		{"api-key", "fixture-only-tmdb-key", false},
		{"bearer", "eyJfixture-only.mock-token.signature", true},
		{"explicit-bearer", "Bearer fixture-opaque-access-token", true},
		{"explicit-bearer-case", "bEaReR eyJfixture-only.mock-token.signature", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var requests atomic.Int32
			inst, _ := openTMDBBridgeFixture(t, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Method != http.MethodGet || r.URL.Path != "/3/search/movie" {
					t.Error("unexpected delegated method or path")
				}
				query := r.URL.Query()
				if query.Get("language") != "zh-CN" || query.Get("query") != "Fixture film & title" || query.Get("page") != "2" || query.Get("include_adult") != "false" {
					t.Error("delegated query was not preserved")
				}
				if tc.bearer {
					token := tc.key
					if strings.HasPrefix(strings.ToLower(token), "bearer ") {
						token = strings.TrimSpace(token[len("bearer "):])
					}
					if query.Has("api_key") || r.Header.Get("Authorization") != "Bearer "+token {
						t.Error("fixture bearer authorization not applied privately")
					}
				} else if query.Get("api_key") != tc.key || r.Header.Get("Authorization") != "" {
					t.Error("fixture API key not applied privately")
				}
				_, _ = io.WriteString(w, `{"results":[{"id":42,"title":"Fixture film"}],"page":2}`)
			}, tc.key)
			out, err := inst.RequestTMDB(context.Background(), "/search/movie", map[string]any{
				"query": "Fixture film & title", "page": 2, "include_adult": false,
			})
			if err != nil {
				t.Fatal(err)
			}
			var data struct {
				Results []struct{ ID int } `json:"results"`
				Page    int                `json:"page"`
			}
			if json.Unmarshal(out, &data) != nil || len(data.Results) != 1 || data.Results[0].ID != 42 || data.Page != 2 || requests.Load() != 1 {
				t.Fatal("unexpected delegated metadata result")
			}
			if strings.Contains(string(out), tc.key) {
				t.Fatal("metadata bridge returned the fixture credential")
			}
		})
	}
}

func TestTMDBMetadataBridgePreservesArrayEndpoints(t *testing.T) {
	t.Parallel()
	inst, _ := openTMDBBridgeFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/3/configuration/languages" {
			t.Error("unexpected array metadata endpoint")
		}
		_, _ = io.WriteString(w, `[{"iso_639_1":"zh","english_name":"Chinese","name":"中文"}]`)
	}, "fixture-only-tmdb-key")
	out, err := inst.RequestTMDB(context.Background(), "/configuration/languages", nil)
	if err != nil {
		t.Fatal(err)
	}
	var languages []struct {
		Code string `json:"iso_639_1"`
		Name string `json:"name"`
	}
	if json.Unmarshal(out, &languages) != nil || len(languages) != 1 || languages[0].Code != "zh" || languages[0].Name != "中文" {
		t.Fatal("array metadata result was not preserved")
	}
}

func TestTMDBMetadataBridgeRejectsPathsAndAuthOverrides(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	inst, _ := openTMDBBridgeFixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = io.WriteString(w, `{}`)
	}, "fixture-only-tmdb-key")
	hook := resolveOneHook(inst.compiled.entry, "requestTMDB")
	for _, path := range []string{"", "/", "movie/42", "https://other.invalid/3/movie/42", "//other.invalid/movie/42", "/../movie/42", "/movie/../42", "/movie/./42", "/movie//42", "/movie/%2e%2e/42", "/movie/%252e%252e/42", "/movie\\42", "/movie/42?api_key=x", "/movie/42#fragment", "/movie/42\n"} {
		if out, err := inst.RequestTMDB(context.Background(), path, nil); out != nil || !errors.Is(err, errTMDBInvalidPath) {
			t.Errorf("invalid path %q: err=%v", path, err)
		}
		// Exercise the JS guard independently, including final newlines which
		// JavaScript's $ regexp anchor otherwise allows before end-of-input.
		err := inst.callHook(context.Background(), hook, func(*moejs.Runtime) ([]moejs.Value, error) {
			return []moejs.Value{moejs.String(path)}, nil
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "tmdb_invalid_path") {
			t.Errorf("JS export accepted invalid path %q", path)
		}
	}
	for _, name := range []string{"api_key", "API_KEY", "access_token", "authorization", "auth", "token", "session_id", "request_token", "api_key&x", "query\n"} {
		if out, err := inst.RequestTMDB(context.Background(), "/movie/42", map[string]any{name: "override"}); out != nil || !errors.Is(err, errTMDBInvalidParams) {
			t.Errorf("invalid parameter %q: err=%v", name, err)
		}
	}
	for _, value := range []any{map[string]any{"nested": "value"}, []string{"a", "b"}, strings.Repeat("x", 4097)} {
		if _, err := inst.RequestTMDB(context.Background(), "/movie/42", map[string]any{"query": value}); !errors.Is(err, errTMDBInvalidParams) {
			t.Errorf("invalid parameter value: err=%v", err)
		}
	}
	if requests.Load() != 0 {
		t.Fatal("rejected paths or parameters reached the network")
	}
}

func TestTMDBMetadataBridgeScrubsErrorsAndEchoedCredentials(t *testing.T) {
	const key = "fixture-only-tmdb-key"
	for _, tc := range []struct {
		name string
		code int
		body string
		want string
	}{
		{"http-401", http.StatusUnauthorized, `{"message":"` + key + `"}`, "tmdb_http_401"},
		{"http-403", http.StatusForbidden, key, "tmdb_http_403"},
		{"http-429", http.StatusTooManyRequests, key, "tmdb_http_429"},
		{"http-500", http.StatusInternalServerError, key, "tmdb_http_500"},
		{"invalid-json", http.StatusOK, "not JSON " + key, "tmdb_invalid_json"},
		{"echoed-key", http.StatusOK, `{"debug":"` + key + `"}`, "tmdb_request_failed"},
		{"escaped-key", http.StatusOK, `{"debug":"\u0066ixture-only-tmdb-key"}`, "tmdb_request_failed"},
		{"primitive", http.StatusOK, `"not metadata"`, "tmdb_invalid_json"},
		{"null", http.StatusOK, `null`, "tmdb_invalid_json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inst, tmdb := openTMDBBridgeFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.code)
				_, _ = io.WriteString(w, tc.body)
			}, key)
			out, err := inst.RequestTMDB(context.Background(), "/movie/42", nil)
			if out != nil || err == nil || err.Error() != tc.want {
				t.Fatalf("upstream failure must return only %s, got %v", tc.want, err)
			}
			if strings.Contains(err.Error(), key) || strings.Contains(err.Error(), tmdb.URL) {
				t.Fatal("metadata failure leaked transport or credential information")
			}
		})
	}
}

func TestTMDBMetadataBridgeKeepsOriginAndRedirectRestrictions(t *testing.T) {
	t.Parallel()
	var redirected atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirected.Add(1)
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(target.Close)
	var requests atomic.Int32
	inst, _ := openTMDBBridgeFixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Redirect(w, r, target.URL+"/3/movie/42", http.StatusFound)
	}, "fixture-only-tmdb-key")
	if _, err := inst.RequestTMDB(context.Background(), "/movie/42", nil); err == nil || (err.Error() != "tmdb_redirect_blocked" && err.Error() != "tmdb_request_failed") || redirected.Load() != 0 {
		t.Fatal("metadata delegation must not follow redirects")
	}
	if err := inst.net.origins.setCommitted(nil); err != nil {
		t.Fatal(err)
	}
	before := requests.Load()
	if _, err := inst.RequestTMDB(context.Background(), "/movie/42", nil); err == nil || (err.Error() != "tmdb_origin_blocked" && err.Error() != "tmdb_request_failed") || requests.Load() != before {
		t.Fatal("metadata delegation must not approve an unapproved configured origin")
	}
}

func TestTMDBMetadataBridgeLimitsResponseBody(t *testing.T) {
	t.Parallel()
	inst, _ := openTMDBBridgeFixture(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":"`+strings.Repeat("x", maxTMDBMetadataBytes)+`"}`)
	}, "fixture-only-tmdb-key")
	if out, err := inst.RequestTMDB(context.Background(), "/movie/42", nil); out != nil || !errors.Is(err, errTMDBResponseLarge) {
		t.Fatalf("oversized body: err=%v", err)
	}
}

func TestTMDBMetadataBridgeContextCoversBodyRead(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	stopped := make(chan struct{})
	inst, _ := openTMDBBridgeFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":`)
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
		close(stopped)
	}, "fixture-only-tmdb-key")
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	result := make(chan error, 1)
	go func() {
		_, err := inst.RequestTMDB(ctx, "/movie/42", nil)
		result <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("mock body read did not start")
	}
	cancel(errors.New("private-fixture-context-cause"))
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) || err.Error() != context.Canceled.Error() {
			t.Fatal("bridge must preserve cancellation without exposing a private context cause")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("metadata body read ignored cancellation")
	}
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("metadata upstream body was not closed")
	}
}

func TestTMDBMetadataBridgeNormalizesV3Base(t *testing.T) {
	for _, prefix := range []string{"", "/3", "/3/", "/proxy", "/proxy/3/"} {
		t.Run(prefix, func(t *testing.T) {
			t.Parallel()
			var requests atomic.Int32
			want := "/3/movie/42"
			if strings.HasPrefix(prefix, "/proxy") {
				want = "/proxy" + want
			}
			inst, srv := openTMDBBridgeFixture(t, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.URL.Path != want {
					t.Errorf("normalized metadata path=%s, want=%s", r.URL.Path, want)
				}
				_, _ = io.WriteString(w, `{"id":42}`)
			}, "fixture-only-key")
			if _, err := inst.CallAction(context.Background(), "set_tmdb_api_base", map[string]string{"value": srv.URL + prefix}); err != nil {
				t.Fatal(err)
			}
			if _, err := inst.RequestTMDB(context.Background(), "/movie/42", nil); err != nil || requests.Load() != 1 {
				t.Fatalf("normalized base request failed: %v", err)
			}
		})
	}
}

func TestTMDBMetadataBridgeRejectsInvalidBase(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	inst, srv := openTMDBBridgeFixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = io.WriteString(w, `{}`)
	}, "fixture-only-key")
	for _, base := range []string{"ftp://example.invalid", "not a URL", srv.URL + "/../3", srv.URL + "/%2e%2e/3", srv.URL + "/3?api_key=private-fixture", srv.URL + "/3#private-fixture", srv.URL + "/a//3", srv.URL + "/a\\b", "http://private-fixture:password@127.0.0.1:1"} {
		// Only the disposable fixture store is altered, to cover stale or invalid
		// stored preferences that cannot be submitted by current settings UI.
		prefs, err := json.Marshal(map[string]string{"tmdbApiBase": base})
		if err != nil {
			t.Fatal(err)
		}
		inst.kvSet("prefs", string(prefs))
		if out, err := inst.RequestTMDB(context.Background(), "/movie/42", nil); out != nil || err == nil || err.Error() != "tmdb_invalid_base" {
			t.Fatalf("invalid fixture base did not return a safe configuration error: %v", err)
		}
	}
	if requests.Load() != 0 {
		t.Fatal("invalid base reached the network")
	}
}

func TestTMDBMetadataBridgeScriptTimeout(t *testing.T) {
	for _, body := range []bool{false, true} {
		t.Run(map[bool]string{false: "headers", true: "body"}[body], func(t *testing.T) {
			t.Parallel()
			inst, _ := openTMDBBridgeFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if body {
					_, _ = io.WriteString(w, `{"data":`)
					w.(http.Flusher).Flush()
				}
				<-r.Context().Done()
			}, "fixture-only-key")
			inst.poolMu.Lock()
			workers := inst.idle
			inst.idle = nil
			inst.stopIdleTimerLocked()
			inst.poolMu.Unlock()
			for _, worker := range workers {
				worker.close()
			}
			inst.testMaxTimeout = 50 * time.Millisecond
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if out, err := inst.RequestTMDB(ctx, "/movie/42", nil); out != nil || err == nil || err.Error() != "tmdb_timeout" {
				t.Fatalf("script timeout returned an unsafe or wrong error: %v", err)
			}
		})
	}
}

func TestTMDBMetadataBridgeRejectsEmbeddedErrorCodes(t *testing.T) {
	t.Parallel()
	for _, message := range []string{"private-fixture tmdb_http_401", "tmdb_http_401 private-fixture", "tmdb_http_999", "prefix tmdb_not_configured", "tmdb_timeout?token=private-fixture"} {
		dir := t.TempDir()
		literal, _ := json.Marshal(message)
		writeDevPluginFiles(t, dir, `{"id":"errorfixture","name":"Fixture","label":"Fixture","entry":"plugin.ts"}`, `export function requestTMDB() { throw new Error(`+string(literal)+`); }`)
		inst, err := LoadDir(dir, RuntimeConfig{ProfileDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = inst.Close() })
		if out, err := inst.(TMDBMetadataProvider).RequestTMDB(context.Background(), "/movie/42", nil); out != nil || !errors.Is(err, errTMDBRequestFailed) {
			t.Fatalf("non-exact error code was not safely rejected: %v", err)
		}
	}
}
