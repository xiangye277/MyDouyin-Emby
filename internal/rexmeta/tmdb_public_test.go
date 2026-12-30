package rexmeta

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func publicPage(typ, id, title string, rating float64, votes int64) string {
	kind := "Movie"
	if typ == "tv" {
		kind = "TVSeries"
	}
	target := publicTMDBBase + "/" + typ + "/" + id + "-observed-title"
	jsonld, _ := json.Marshal(map[string]any{"@context": "https://schema.org", "@type": kind, "name": title, "url": target, "datePublished": "2026-12-02", "aggregateRating": map[string]any{"@type": "AggregateRating", "bestRating": 10, "worstRating": 0, "ratingValue": rating, "ratingCount": votes}})
	return `<html><head><link rel="canonical" href="` + target + `"><script type="application/ld+json">` + string(jsonld) + `</script></head><body><div class="recommendations" data-percent="99"></div></body></html>`
}

func publicResponse(r *http.Request, body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
}

func publicClient(t *testing.T, fn roundTripFunc, opts Config) *Client {
	t.Helper()
	noEnv(t)
	opts.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "www.themoviedb.org" || r.Method != http.MethodGet || r.URL.User != nil || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.URL.Query().Has("api_key") {
			t.Error("public page request escaped its no-auth origin")
		}
		if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) > 4*time.Second {
			t.Error("public page has no four-second bound")
		}
		return fn(r)
	})}
	return New(opts)
}

func TestPublicTMDBVerifiedIdentityAndNoPrivateRequestFields(t *testing.T) {
	var requests atomic.Int32
	c := publicClient(t, func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		return publicResponse(r, publicPage("movie", "1137888", "The Man with the Bag", 6.417, 596)), nil
	}, Config{TMDBKey: "fixture-only-secret"})
	out, err := c.PublicTMDB(context.Background(), "movie", "001137888")
	if err != nil || out.TMDBID != "1137888" || out.Title != "The Man with the Bag" || out.Ratings["tmdb"] != "6.4" || out.Year != "2026" || !out.IdentityVerified || out.Provenance["tmdb"] != "tmdb-public-page" {
		t.Fatalf("public identity: %#v %v", out, err)
	}
	if out.EnglishTitle != "" || out.OriginalTitle != "" || len(out.Platforms) != 0 || out.TitleLogoURL != "" || requests.Load() != 1 {
		t.Fatal("public page guessed language, logos, platforms or fetched media")
	}
}

func TestFetchTMDBPublicFallbackProvenanceAndSourceIsolation(t *testing.T) {
	noEnv(t)
	var publicCalls atomic.Int32
	c := New(Config{TMDBFetch: func(context.Context, string, map[string]any) (any, error) { return nil, errors.New("tmdb_http_401") }, HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "www.themoviedb.org" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected native API/auth request")
		}
		publicCalls.Add(1)
		return publicResponse(r, publicPage("movie", "1137888", "The Man with the Bag", 6.417, 596)), nil
	})}})
	out := c.Fetch(context.Background(), Request{TMDBID: "1137888", IMDBID: "tt27899565", Title: "private local title", OriginalTitle: "private original", EnglishTitle: "private English", Year: "1900", Sources: []string{"tmdb", "platforms"}})
	if out.Errors["tmdb"] != "" || out.Errors["platforms"] != "tmdb_http_401" || out.Diagnostics["tmdb_api"] != "tmdb_http_401" || out.Diagnostics["tmdb_public"] != "" || out.Provenance["tmdb"] != "tmdb-public-page" || publicCalls.Load() != 1 {
		t.Fatalf("fallback source status: %#v", out)
	}
	if out.Title != "The Man with the Bag" || out.OriginalTitle != "" || out.EnglishTitle != "" || out.Year != "2026" || !out.IdentityVerified || len(out.Platforms) != 0 {
		t.Fatalf("private identity or invented platform escaped: %#v", out)
	}
	var snapshot Update
	c.FetchIncremental(context.Background(), Request{TMDBID: "1137888", Sources: []string{"tmdb"}}, func(u Update) { snapshot = u })
	copy := cloneResult(snapshot.Result)
	copy.Provenance["tmdb"] = "changed"
	copy.Diagnostics["tmdb_api"] = "changed"
	if snapshot.Result.Provenance["tmdb"] != "tmdb-public-page" || snapshot.Result.Diagnostics["tmdb_api"] != "tmdb_http_401" {
		t.Fatal("mutable provenance/diagnostic maps shared")
	}
}

func TestFetchMissingKeyDefaultsToPublicFallback(t *testing.T) {
	c := publicClient(t, func(r *http.Request) (*http.Response, error) {
		return publicResponse(r, publicPage("tv", "42", "Verified series", 8.21, 37)), nil
	}, Config{})
	out := c.Fetch(context.Background(), Request{TMDBID: "42", Type: "tv", Sources: []string{"tmdb"}})
	if out.Ratings["tmdb"] != "8.2" || out.Diagnostics["tmdb_api"] != "tmdb_not_configured" || out.Errors["tmdb"] != "" || out.Provenance["tmdb"] != "tmdb-public-page" {
		t.Fatalf("default missing-key fallback: %#v", out)
	}
}

func TestPublicTMDBRedirectsAreSameIdentityOnly(t *testing.T) {
	for _, tc := range []struct {
		name, target string
		want         bool
	}{
		{"canonical", publicTMDBBase + "/movie/42-title", true},
		{"relative", "/movie/42-title", true},
		{"other origin", "https://elsewhere.invalid/movie/42-title", false},
		{"other ID", publicTMDBBase + "/movie/420-title", false},
		{"other kind", publicTMDBBase + "/tv/42-title", false},
		{"auth query", publicTMDBBase + "/movie/42-title?api_key=secret", false},
		{"userinfo", "https://user:secret@www.themoviedb.org/movie/42-title", false},
		{"http", "http://www.themoviedb.org/movie/42-title", false},
		{"encoded", publicTMDBBase + "/movie/42-%2e%2e", false},
		{"challenge", publicTMDBBase + "/login", false},
		{"fragment", publicTMDBBase + "/movie/42-title#secret", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := publicClient(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					return &http.Response{StatusCode: 302, Header: http.Header{"Location": {tc.target}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
				}
				return publicResponse(r, publicPage("movie", "42", "Public title", 8, 20)), nil
			}, Config{})
			_, err := c.PublicTMDB(context.Background(), "movie", "42")
			if tc.want {
				if err != nil || calls != 2 {
					t.Fatalf("same-ID redirect failed: %v calls=%d", err, calls)
				}
			} else if err == nil || err.Error() != "tmdb_public_redirect_blocked" || calls != 1 {
				t.Fatalf("redirect escaped: %v calls=%d", err, calls)
			}
		})
	}
	calls := 0
	c := publicClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {publicTMDBBase + "/movie/42-hop" + fmt.Sprint(calls)}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	}, Config{})
	_, err := c.PublicTMDB(context.Background(), "movie", "42")
	if err == nil || err.Error() != "tmdb_public_redirect_blocked" || calls != 3 {
		t.Fatalf("redirect loop not bounded: %v calls=%d", err, calls)
	}
}

func TestPublicTMDBParserFailsClosed(t *testing.T) {
	base := publicPage("movie", "42", "Public title", 8.45, 10)
	for _, tc := range []struct{ name, body string }{
		{"canonical ID", strings.Replace(base, `href="https://www.themoviedb.org/movie/42-`, `href="https://www.themoviedb.org/movie/43-`, 1)},
		{"JSONLD ID", strings.Replace(base, `"url":"https://www.themoviedb.org/movie/42-`, `"url":"https://www.themoviedb.org/movie/43-`, 1)},
		{"wrong kind", strings.Replace(base, `"@type":"Movie"`, `"@type":"TVSeries"`, 1)},
		{"no canonical", strings.Replace(base, `rel="canonical"`, `rel="alternate"`, 1)},
		{"duplicate canonical", strings.Replace(base, `</head>`, `<link rel="canonical" href="https://www.themoviedb.org/movie/42"></head>`, 1)},
		{"duplicate main", strings.Replace(base, `</head>`, strings.TrimPrefix(strings.Split(base, `</head>`)[0], `<html><head>`)+`</head>`, 1)},
		{"no votes", strings.Replace(base, `"ratingCount":10`, `"ratingCount":0`, 1)},
		{"fractional votes", strings.Replace(base, `"ratingCount":10`, `"ratingCount":1.5`, 1)},
		{"wrong scale", strings.Replace(base, `"bestRating":10`, `"bestRating":100`, 1)},
		{"out of range", strings.Replace(base, `"ratingValue":8.45`, `"ratingValue":11`, 1)},
		{"NaN", strings.Replace(base, `"ratingValue":8.45`, `"ratingValue":"NaN"`, 1)},
		{"duplicate JSON key", strings.Replace(base, `"ratingValue":8.45`, `"ratingValue":99,"ratingValue":8.45`, 1)},
		{"rounded chart only", `<link rel="canonical" href="https://www.themoviedb.org/movie/42"><div data-percent="98"></div>`},
		{"challenge", `<html><title>Just a moment...</title><script>challenge()</script></html>`},
		{"malformed JSON", strings.Replace(base, `"ratingCount":10`, `"ratingCount":`, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := parsePublicTMDB([]byte(tc.body), "movie", "42", "CN")
			if err == nil || len(out.Ratings) != 0 || out.IdentityVerified {
				t.Fatalf("unsafe HTML accepted: %#v %v", out, err)
			}
		})
	}
	validGraph := strings.Replace(base, `<script type="application/ld+json">`, `<script type="application/ld+json">{"@graph":[`, 1)
	validGraph = strings.Replace(validGraph, `</script>`, `]}</script>`, 1)
	if out, err := parsePublicTMDB([]byte(validGraph), "movie", "42", "CN"); err != nil || out.Ratings["tmdb"] != "8.4" {
		t.Fatalf("verified graph unsupported: %#v %v", out, err)
	}
}

func TestPublicTMDBHTTPBoundsCancellationAndCookieIsolation(t *testing.T) {
	for _, mode := range []string{"403", "oversize", "gzip", "timeout", "transport"} {
		t.Run(mode, func(t *testing.T) {
			c := publicClient(t, func(r *http.Request) (*http.Response, error) {
				switch mode {
				case "403":
					response := publicResponse(r, "secret challenge")
					response.StatusCode = 403
					return response, nil
				case "oversize":
					return publicResponse(r, strings.Repeat("x", 200)), nil
				case "gzip":
					var b bytes.Buffer
					gz := gzip.NewWriter(&b)
					gz.Write([]byte(strings.Repeat("x", 200)))
					gz.Close()
					response := publicResponse(r, b.String())
					response.Header.Set("Content-Encoding", "gzip")
					return response, nil
				case "timeout":
					<-r.Context().Done()
					return nil, r.Context().Err()
				default:
					return nil, errors.New("https://private.invalid?api_key=secret")
				}
			}, Config{Timeout: 20 * time.Millisecond, MaxResponseBytes: 128})
			jar, _ := cookiejar.New(nil)
			u, _ := url.Parse(publicTMDBBase)
			jar.SetCookies(u, []*http.Cookie{{Name: "private", Value: "secret"}})
			c.http.Jar = jar
			out, err := c.PublicTMDB(context.Background(), "movie", "42")
			if err == nil || len(out.Ratings) != 0 || strings.Contains(err.Error(), "secret") {
				t.Fatalf("unsafe response: %#v %v", out, err)
			}
			want := map[string]string{"403": "tmdb_public_http_403", "oversize": "tmdb_public_response_too_large", "gzip": "tmdb_public_response_too_large", "timeout": "tmdb_public_timeout", "transport": "tmdb_public_request_failed"}[mode]
			if err.Error() != want {
				t.Fatalf("status %s: %v", mode, err)
			}
		})
	}
	var calls atomic.Int32
	c := publicClient(t, func(r *http.Request) (*http.Response, error) { calls.Add(1); return publicResponse(r, ""), nil }, Config{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.PublicTMDB(ctx, "movie", "42"); err == nil || err.Error() != "tmdb_public_canceled" {
		t.Fatalf("cancel: %v", err)
	}
	for _, id := range []string{"", "../42", "-1", "42?api_key=secret"} {
		if _, err := c.PublicTMDB(context.Background(), "movie", id); err == nil {
			t.Fatal("invalid identity accepted")
		}
	}
	if _, err := c.PublicTMDB(context.Background(), "person", "42"); err == nil {
		t.Fatal("unsupported kind accepted")
	}
	if calls.Load() != 0 {
		t.Fatal("invalid/canceled inputs reached network")
	}
}

func TestFetchPublicFailureRetainsAPIAndFallbackDiagnostics(t *testing.T) {
	c := publicClient(t, func(r *http.Request) (*http.Response, error) {
		response := publicResponse(r, "challenge")
		response.StatusCode = 403
		return response, nil
	}, Config{})
	out := c.Fetch(context.Background(), Request{TMDBID: "1399", Type: "tv", Sources: []string{"tmdb"}})
	if out.Errors["tmdb"] != "tmdb_not_configured" || out.Diagnostics["tmdb_api"] != "tmdb_not_configured" || out.Diagnostics["tmdb_public"] != "tmdb_public_http_403" || len(out.Ratings) != 0 || out.IdentityVerified {
		t.Fatalf("fallback failure lost: %#v", out)
	}
}

func TestFetchUnselectedTMDBDoesNotFetchPublicPage(t *testing.T) {
	noEnv(t)
	var calls atomic.Int32
	c := New(Config{HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, errors.New("unexpected network")
	})}})
	out := c.Fetch(context.Background(), Request{TMDBID: "42", Sources: []string{"platforms"}})
	if calls.Load() != 0 || out.Errors["platforms"] != "tmdb_not_configured" {
		t.Fatal("unselected TMDB spawned public fallback")
	}
}

func TestSafeTMDBDelegateCodesAndTransportClassification(t *testing.T) {
	noEnv(t)
	for _, code := range []string{"tmdb_http_401", "tmdb_http_403", "tmdb_http_404", "tmdb_http_429", "tmdb_http_503", "tmdb_invalid_base", "tmdb_invalid_json", "tmdb_origin_blocked", "tmdb_dns_failed", "tmdb_connect_failed", "tmdb_tls_failed"} {
		c := New(Config{TMDBFetch: func(context.Context, string, map[string]any) (any, error) { return nil, errors.New(code) }})
		if _, err := c.TMDBGet(context.Background(), "/movie/42", nil); err == nil || err.Error() != code {
			t.Fatalf("safe code lost: %s %v", code, err)
		}
	}
	for _, code := range []string{"tmdb_http_401?api_key=secret", "prefix tmdb_http_403 secret", "tmdb_http_999", "tmdb_http_099"} {
		if safeTMDBError(code) {
			t.Fatalf("unsafe code whitelisted: %q", code)
		}
	}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&net.DNSError{Name: "private.invalid", Err: "secret"}, "tmdb_dns_failed"},
		{&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("secret")}, "tmdb_connect_failed"},
		{context.DeadlineExceeded, "tmdb_timeout"},
	} {
		if got := requestError(context.Background(), "tmdb", tc.err); got.Error() != tc.want {
			t.Fatalf("transport classification: %v", got)
		}
	}
}

// Opt-in real HTTP verification, never called by ordinary package tests. A
// denied page is recorded without retries, alternate origins or challenge work.
func TestPublicTMDBLiveMetadataOnly(t *testing.T) {
	if os.Getenv("REX_PUBLIC_TMDB_SMOKE") != "1" {
		t.Skip("explicit public metadata-only smoke opt-in required")
	}
	noEnv(t)
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	t.Cleanup(tr.CloseIdleConnections)
	c := New(Config{HTTPClient: &http.Client{Transport: tr}, Timeout: 4 * time.Second})
	for _, tc := range []struct{ kind, id string }{{"movie", "1137888"}, {"tv", "1399"}} {
		t.Run(tc.kind+tc.id, func(t *testing.T) {
			start := time.Now()
			out, err := c.PublicTMDB(context.Background(), tc.kind, tc.id)
			if err != nil {
				t.Logf("public metadata kind=%s id=%s status=%s elapsedMs=%d mediaDownloads=0", tc.kind, tc.id, err.Error(), time.Since(start).Milliseconds())
				if tc.kind == "movie" {
					t.Error("previously available public movie did not return verified metadata")
				}
				return
			}
			if !out.IdentityVerified || out.TMDBID != tc.id || out.Type != tc.kind || out.Provenance["tmdb"] != "tmdb-public-page" || out.Ratings["tmdb"] == "" {
				t.Fatalf("unverified public result: %#v", out)
			}
			t.Logf("public metadata kind=%s id=%s rating=%s year=%s verified=%t elapsedMs=%d mediaDownloads=0", tc.kind, tc.id, out.Ratings["tmdb"], out.Year, out.IdentityVerified, time.Since(start).Milliseconds())
		})
	}
}
