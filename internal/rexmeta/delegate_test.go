package rexmeta

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAuthorizedTMDBDelegatePrecedesKeysForAllPaths(t *testing.T) {
	noEnv(t)
	t.Setenv("TMDB_API_KEY", "unused-env-fixture-key")
	var calls atomic.Int32
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "api.themoviedb.org" {
			t.Error("delegate mode made a direct TMDB request")
		}
		if r.Host == "api.trakt.tv" {
			io.WriteString(w, `[]`)
		} else {
			http.Error(w, "unavailable", 503)
		}
	})
	c := New(Config{TMDBKey: "unused-config-fixture-key", HTTPClient: hc, TMDBFetch: func(ctx context.Context, path string, params map[string]any) (any, error) {
		calls.Add(1)
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 12*time.Second {
			t.Error("delegate did not receive bounded context")
		}
		if params["language"] != "zh-CN" || params["api_key"] != nil || params["Authorization"] != nil {
			t.Error("delegate params missing default language or carrying credentials")
		}
		switch path {
		case "/movie/1":
			return map[string]any{"id": 1, "title": "Authorized Title", "vote_average": 7.456, "vote_count": 100}, nil
		case "/movie/1/watch/providers":
			return json.RawMessage(`{"id":1,"results":{"CN":{"flatrate":[{"provider_id":7,"provider_name":"Authorized Provider","logo_path":"/real.png"}]}}}`), nil
		case "/trending/all/day":
			if params["page"] != "2" {
				t.Error("delegate query params were not normalized")
			}
			return json.RawMessage(`{"results":[{"id":1}],"page":2}`), nil
		default:
			t.Errorf("unexpected delegated path: %s", path)
			return nil, errors.New("unexpected fixture path")
		}
	}})
	if c.tmdbKey != "" {
		t.Fatal("TMDB key retained despite authorized delegate")
	}
	got := c.Fetch(context.Background(), Request{TMDBID: "1", RTSlug: "explicit_title"})
	if got.Ratings["tmdb"] != "7.5" || got.Title != "Authorized Title" || len(got.Platforms) != 1 || got.Platforms[0].Name != "Authorized Provider" || got.Errors["tmdb"] != "" || got.Errors["platforms"] != "" {
		t.Fatalf("delegated aggregation = %#v", got)
	}
	params := map[string]any{"page": 2}
	data, err := c.TMDBGet(context.Background(), "trending/all/day", params)
	if err != nil || data.(map[string]any)["page"] != float64(2) || calls.Load() != 3 || params["page"] != 2 || len(params) != 1 {
		t.Fatalf("runtime delegation = %#v, %v, calls=%d", data, err, calls.Load())
	}
}

func TestAuthorizedTMDBDelegateMissingCredentialsAndErrorRedaction(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"sentinel", ErrTMDBNotConfigured, "tmdb_not_configured"},
		{"wrapped sentinel", fmt.Errorf("sensitive-wrapper-fixture: %w", ErrTMDBNotConfigured), "tmdb_not_configured"},
		{"bridge code", errors.New("tmdb_not_configured"), "tmdb_not_configured"},
		{"secret transport", errors.New("https://api.themoviedb.org/3/movie/1?api_key=sensitive-fixture"), "tmdb_request_failed"},
		{"oversize", errors.New("tmdb_response_too_large"), "tmdb_response_too_large"},
		{"timeout", context.DeadlineExceeded, "tmdb_timeout"},
		{"cancel", context.Canceled, "tmdb_canceled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var direct atomic.Int32
			c := New(Config{TMDBKey: "must-not-fallback", HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				direct.Add(1)
				return nil, errors.New("should not be called")
			})}, TMDBFetch: func(context.Context, string, map[string]any) (any, error) { return nil, tc.err }})
			data, err := c.TMDBGet(context.Background(), "/movie/1", nil)
			if err == nil || err.Error() != tc.want || data != nil || direct.Load() != 0 || strings.Contains(err.Error(), "sensitive") {
				t.Fatalf("delegate error = %v, data=%#v", err, data)
			}
			if tc.want == "tmdb_not_configured" && !errors.Is(err, ErrTMDBNotConfigured) {
				t.Fatal("missing credentials sentinel identity lost")
			}
		})
	}
}

func TestAuthorizedTMDBDelegateValidatesBoundsAndRequests(t *testing.T) {
	var calls atomic.Int32
	c := New(Config{TMDBFetch: func(context.Context, string, map[string]any) (any, error) {
		calls.Add(1)
		return map[string]any{"data": strings.Repeat("x", 300)}, nil
	}, MaxResponseBytes: 64})
	for _, path := range []string{"https://elsewhere.invalid/", "/movie/../1", "/movie/1?api_key=x"} {
		if _, err := c.TMDBGet(context.Background(), path, nil); err == nil || err.Error() != "tmdb_invalid_path" {
			t.Errorf("invalid delegated path accepted: %q %v", path, err)
		}
	}
	if _, err := c.TMDBGet(context.Background(), "/movie/1", map[string]any{"api_key": "override"}); err == nil || err.Error() != "tmdb_auth_override_blocked" || calls.Load() != 0 {
		t.Fatalf("delegate auth override not rejected: %v", err)
	}
	if _, err := c.TMDBGet(context.Background(), "/movie/1", nil); err == nil || err.Error() != "tmdb_response_too_large" || calls.Load() != 1 {
		t.Fatalf("delegate response bound: %v", err)
	}
	for _, data := range []any{make(chan int), json.RawMessage(`{"id":`)} {
		c = New(Config{TMDBFetch: func(context.Context, string, map[string]any) (any, error) { return data, nil }})
		if _, err := c.TMDBGet(context.Background(), "/movie/1", nil); err == nil || err.Error() != "tmdb_invalid_json" {
			t.Fatalf("delegate invalid JSON not rejected: %v", err)
		}
	}
	c = New(Config{Timeout: 30 * time.Millisecond, TMDBFetch: func(ctx context.Context, _ string, _ map[string]any) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}})
	if _, err := c.TMDBGet(context.Background(), "/movie/1", nil); err == nil || err.Error() != "tmdb_timeout" {
		t.Fatalf("delegate timeout = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.TMDBGet(ctx, "/movie/1", nil); err == nil || err.Error() != "tmdb_canceled" {
		t.Fatalf("delegate canceled context = %v", err)
	}
}
