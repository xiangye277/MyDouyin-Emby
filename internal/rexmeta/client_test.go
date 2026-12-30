package rexmeta

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// All tests rewrite fixed public URLs to this local server. Any unexpected
// original origin fails before transport, so tests never reach real services.
func mockHTTP(t *testing.T, handler http.HandlerFunc) *http.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	local, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{Proxy: nil}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.User != nil || r.Method != http.MethodGet {
			return nil, errors.New("unexpected test request")
		}
		switch r.URL.Host {
		case "api.themoviedb.org", "api.trakt.tv", "www.rottentomatoes.com":
		case "www.themoviedb.org":
			// Legacy API fixtures explicitly model the newly enabled public
			// fallback as unavailable. Public-page tests supply their own
			// exact-ID HTML transport and assert that the fallback is requested.
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("public fixture unavailable")), Request: r}, nil
		default:
			t.Error("attempted unexpected upstream host")
			return nil, errors.New("unexpected test origin")
		}
		clone := r.Clone(r.Context())
		u := *r.URL
		u.Scheme, u.Host = local.Scheme, local.Host
		clone.URL, clone.Host = &u, r.URL.Host
		return transport.RoundTrip(clone)
	})}
}

func noEnv(t *testing.T) {
	t.Helper()
	t.Setenv("TMDB_API_KEY", "")
	t.Setenv("TRAKT_CLIENT_ID", "")
	t.Setenv("MYEMBY_REGION", "")
	profile := t.TempDir()
	t.Setenv("APPDATA", profile)
	t.Setenv("LOCALAPPDATA", profile)
}

func TestConfigEnvironmentAndMissingTMDBSentinel(t *testing.T) {
	noEnv(t)
	var hits atomic.Int32
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1); http.Error(w, "unused", 500) })
	c := New(Config{HTTPClient: hc})
	if _, err := c.TMDBGet(context.Background(), "/movie/1", nil); !errors.Is(err, ErrTMDBNotConfigured) {
		t.Fatalf("missing key error = %v", err)
	}
	if hits.Load() != 0 || c.traktClientID != DefaultTraktClientID || c.region != "CN" {
		t.Fatal("missing-key fallback must not make a network request")
	}
	t.Setenv("TMDB_API_KEY", " env-key ")
	t.Setenv("TRAKT_CLIENT_ID", " env-client ")
	t.Setenv("MYEMBY_REGION", " us ")
	c = New(Config{})
	if c.tmdbKey != "env-key" || c.traktClientID != "env-client" || c.region != "US" {
		t.Fatal("environment values were not normalized")
	}
	c = New(Config{TMDBKey: "config-key", TraktClientID: "config-client", Region: "gb", Timeout: time.Minute, MaxResponseBytes: 30 << 20})
	if c.tmdbKey != "config-key" || c.traktClientID != "config-client" || c.region != "GB" || c.timeout != 30*time.Second || c.maxBody != 8<<20 {
		t.Fatal("explicit config precedence or upper bounds changed")
	}
}

func TestFetchRealRatingsLogosAndRegionalPlatforms(t *testing.T) {
	noEnv(t)
	var ratingHits atomic.Int32
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host + r.URL.Path {
		case "api.themoviedb.org/3/tv/42":
			if r.URL.Query().Get("api_key") != "fixture-key" || r.URL.Query().Get("include_image_language") != "zh,en,null" {
				t.Error("missing configured TMDB key or image languages")
			}
			io.WriteString(w, `{"id":42,"name":"测试剧集","original_name":"Original Series","original_language":"fr","first_air_date":"2020-03-04","vote_average":8.485,"vote_count":500,"images":{"logos":[{"file_path":"/en.png","iso_639_1":"en","vote_average":10},{"file_path":"/zh-low.png","iso_639_1":"zh","vote_average":1},{"file_path":"/zh.png","iso_639_1":"zh","vote_average":8}]},"translations":{"translations":[{"iso_639_1":"en","iso_3166_1":"US","data":{"name":"Exact Series"}}]},"networks":[{"id":7,"name":"Original Network","logo_path":"/network.png","origin_country":"GB"}],"production_companies":[{"id":900,"name":"NOT A BROADCASTER","logo_path":"/studio.png"}]}`)
		case "api.themoviedb.org/3/tv/42/watch/providers":
			io.WriteString(w, `{"id":42,"results":{"CN":{"flatrate":[{"provider_id":9,"provider_name":"China Only"}]},"US":{"link":"https://www.themoviedb.org/tv/42/watch?locale=US","flatrate":[{"provider_id":8,"provider_name":"Actual Provider","logo_path":"/provider.png"},{"provider_id":8,"provider_name":"Duplicate","logo_path":"/provider.png"}],"rent":[{"provider_id":8,"provider_name":"Actual Provider","logo_path":"/provider.png"}]}}}`)
		case "api.trakt.tv/search/tmdb/42":
			if r.URL.Query().Get("type") != "show" || r.Header.Get("trakt-api-version") != "2" || r.Header.Get("trakt-api-key") != "fixture-client" {
				t.Error("invalid Trakt scope or headers")
			}
			io.WriteString(w, `[{"type":"movie","movie":{"ids":{"tmdb":42,"trakt":1}}},{"type":"show","show":{"ids":{"tmdb":99,"trakt":2}}},{"type":"show","show":{"ids":{"tmdb":42,"trakt":321,"slug":"must-not-use-slug"}}}]`)
		case "api.trakt.tv/shows/321/ratings":
			ratingHits.Add(1)
			io.WriteString(w, `{"rating":8.963,"votes":1234}`)
		case "www.rottentomatoes.com/tv/exact_series":
			io.WriteString(w, `<media-scorecard><rt-text slot="critics-score">73%</rt-text><rt-text slot="audienceScore"><span>87%</span></rt-text></media-scorecard>`)
		default:
			t.Errorf("unexpected fixture path %s %s", r.Host, r.URL.Path)
			http.NotFound(w, r)
		}
	})
	c := New(Config{TMDBKey: "fixture-key", TraktClientID: "fixture-client", Region: "us", HTTPClient: hc})
	got := c.Fetch(context.Background(), Request{TMDBID: "0042", Type: "tv", RTSlug: "exact_series"})
	wantRatings := map[string]string{"tmdb": "8.5", "trakt": "8.96", "rotten-critics": "73%", "rotten-audience": "87%"}
	if !reflect.DeepEqual(got.Ratings, wantRatings) || len(got.Errors) != 0 || ratingHits.Load() != 1 {
		t.Fatalf("ratings/errors = %#v / %#v", got.Ratings, got.Errors)
	}
	if got.TMDBID != "42" || got.Title != "测试剧集" || got.EnglishTitle != "Exact Series" || got.Year != "2020" || got.TitleLogoURL != "https://image.tmdb.org/t/p/original/zh.png" {
		t.Fatalf("unexpected identity/logo: %#v", got)
	}
	if len(got.Platforms) != 3 {
		t.Fatalf("platforms = %#v", got.Platforms)
	}
	network, provider, rental := got.Platforms[0], got.Platforms[1], got.Platforms[2]
	if network.Source != "tmdb-network" || network.Region != "GB" || network.Kind != "network" || network.ID != 7 {
		t.Errorf("network = %#v", network)
	}
	if provider.Source != "tmdb-watch-provider" || provider.Region != "US" || provider.Kind != "flatrate" || provider.LogoURL != "https://image.tmdb.org/t/p/w500/provider.png" || rental.Kind != "rent" {
		t.Errorf("availability = %#v", got.Platforms[1:])
	}
	if got.RatingArtwork["rotten-critics"] != "fresh" || got.RatingArtwork["rotten-audience"] != "upright" {
		t.Fatalf("artwork = %#v", got.RatingArtwork)
	}
}

func TestFetchMissingKeyPreservesOtherSources(t *testing.T) {
	noEnv(t)
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "api.themoviedb.org" {
			t.Error("missing TMDB credential still made an HTTP request")
		}
		switch r.URL.Path {
		case "/search/tmdb/1":
			if r.Header.Get("trakt-api-key") != DefaultTraktClientID {
				t.Error("public Trakt ID not used")
			}
			io.WriteString(w, `[{"type":"movie","movie":{"ids":{"tmdb":1,"trakt":9}}}]`)
		case "/movies/9/ratings":
			io.WriteString(w, `{"rating":7.5,"votes":20}`)
		case "/m/explicit_title":
			io.WriteString(w, `<rt-text slot="criticsScore">0%</rt-text><rt-text slot="audience-score">59%</rt-text>`)
		default:
			http.NotFound(w, r)
		}
	})
	got := New(Config{HTTPClient: hc}).Fetch(context.Background(), Request{TMDBID: "1", RTSlug: "explicit_title"})
	if got.Errors["tmdb"] != "tmdb_not_configured" || got.Errors["platforms"] != "tmdb_not_configured" || len(got.Ratings) != 3 || got.Ratings["trakt"] != "7.5" {
		t.Fatalf("partial result = %#v", got)
	}
	if got.RatingArtwork["rotten-critics"] != "rotten" || got.RatingArtwork["rotten-audience"] != "spilled" || len(got.Platforms) != 0 || got.TitleLogoURL != "" {
		t.Fatal("missing metadata or low-score states were fabricated")
	}
}

func TestTraktStrictIdentityAndVoteValidation(t *testing.T) {
	for _, tc := range []struct {
		name, rows, ratings, wantErr string
	}{
		{"wrong type", `[{"type":"show","show":{"ids":{"tmdb":1,"trakt":9}}}]`, ``, "trakt_no_exact_match"},
		{"wrong id", `[{"type":"movie","movie":{"ids":{"tmdb":2,"trakt":9}}}]`, ``, "trakt_no_exact_match"},
		{"slug only", `[{"type":"movie","movie":{"ids":{"tmdb":1,"slug":"guess"}}}]`, ``, "trakt_no_exact_match"},
		{"ambiguous", `[{"type":"movie","movie":{"ids":{"tmdb":1,"trakt":9}}},{"type":"movie","movie":{"ids":{"tmdb":1,"trakt":10}}}]`, ``, "trakt_ambiguous_match"},
		{"no votes", `[{"type":"movie","movie":{"ids":{"tmdb":1,"trakt":9}}}]`, `{"rating":9.9,"votes":0}`, "trakt_rating_unavailable"},
		{"out of range", `[{"type":"movie","movie":{"ids":{"tmdb":1,"trakt":9}}}]`, `{"rating":99,"votes":50}`, "trakt_rating_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/search/") {
					io.WriteString(w, tc.rows)
				} else if tc.ratings != "" {
					io.WriteString(w, tc.ratings)
				} else {
					t.Error("ratings requested for unverified Trakt identity")
					http.NotFound(w, r)
				}
			})
			value, err := New(Config{HTTPClient: hc}).traktRating(context.Background(), "movie", "1")
			if err == nil || err.Error() != tc.wantErr || value != "" {
				t.Fatalf("value/error = %q / %v", value, err)
			}
		})
	}
}

func TestTMDBGetAuthQueryAndNativeJSON(t *testing.T) {
	for _, key := range []string{"fixture-api-key", "eyJfixture.payload.signature", "Bearer fixture-read-token"} {
		t.Run(key, func(t *testing.T) {
			hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				if r.URL.Path != "/3/discover/movie" || q.Get("page") != "2" || q.Get("with_genres") != "18,35" || q.Get("language") != "en-US" || q.Get("include_adult") != "false" {
					t.Error("incorrect relative path or typed query mapping")
				}
				if key == "fixture-api-key" {
					if q.Get("api_key") != key || r.Header.Get("Authorization") != "" {
						t.Error("v3 API key auth changed")
					}
				} else if q.Has("api_key") || r.Header.Get("Authorization") != "Bearer "+strings.TrimPrefix(key, "Bearer ") {
					t.Error("read token must be a header, not a URL parameter")
				}
				io.WriteString(w, `{"page":2,"results":[{"id":10}]}`)
			})
			c := New(Config{TMDBKey: key, HTTPClient: hc})
			data, err := c.TMDBGet(context.Background(), "discover/movie", map[string]any{"page": float64(2), "with_genres": []any{18, 35}, "include_adult": false, "language": "en-US"})
			if err != nil || data.(map[string]any)["page"] != float64(2) {
				t.Fatalf("native JSON = %#v, %v", data, err)
			}
		})
	}
}

func TestTMDBGetRejectsUnsafePathsAndAuthOverrides(t *testing.T) {
	var hits atomic.Int32
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1); io.WriteString(w, `{}`) })
	c := New(Config{TMDBKey: "fixture-key", HTTPClient: hc})
	for _, path := range []string{"", "https://elsewhere.invalid/movie", "//elsewhere.invalid/x", "/../movie/1", "/movie/%2e%2e/1", "/movie/1?api_key=x", "/movie\\1", "/movie/#x", "/movie//1", "/movie/./1"} {
		if _, err := c.TMDBGet(context.Background(), path, nil); err == nil || err.Error() != "tmdb_invalid_path" {
			t.Errorf("unsafe path accepted: %q: %v", path, err)
		}
	}
	for _, params := range []map[string]any{
		{"api_key": "different"}, {" Authorization ": "different"}, {"ACCESS_TOKEN": "different"},
	} {
		if _, err := c.TMDBGet(context.Background(), "/movie/1", params); err == nil || err.Error() != "tmdb_auth_override_blocked" {
			t.Errorf("auth override accepted: %v", err)
		}
	}
	for _, params := range []map[string]any{{"x": math.NaN()}, {"x": map[string]any{}}, {"x": []any{[]any{1}}}, {"x": strings.Repeat("x", 4097)}, {"bad\nkey": 1}} {
		if _, err := c.TMDBGet(context.Background(), "/movie/1", params); err == nil || err.Error() != "tmdb_invalid_params" {
			t.Errorf("invalid query accepted: %v", err)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("invalid inputs reached HTTP transport")
	}
}

func TestHTTPBoundsRedirectsAndRedaction(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		handler    http.HandlerFunc
	}{
		{"status", "tmdb_http_403", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "fixture-secret", http.StatusForbidden) }},
		{"bad json", "tmdb_invalid_json", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "fixture-secret is not JSON") }},
		{"oversize", "tmdb_response_too_large", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, strings.Repeat("x", 65)) }},
		{"same origin redirect", "tmdb_redirect_blocked", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/another-path", 302) }},
		{"cross origin redirect", "tmdb_redirect_blocked", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://elsewhere.invalid/?fixture-secret", 307)
		}},
		{"header timeout", "tmdb_timeout", func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }},
		{"body timeout", "tmdb_timeout", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"data":"`)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1); tc.handler(w, r) })
			hc.CheckRedirect = func(*http.Request, []*http.Request) error { t.Error("caller redirect callback ran"); return nil }
			c := New(Config{TMDBKey: "fixture-secret", HTTPClient: hc, Timeout: 100 * time.Millisecond, MaxResponseBytes: 64})
			_, err := c.TMDBGet(context.Background(), "/movie/1", nil)
			if err == nil || err.Error() != tc.want || strings.Contains(err.Error(), "fixture-secret") || hits.Load() != 1 {
				t.Fatalf("HTTP error = %v, hits = %d", err, hits.Load())
			}
		})
	}
	secret := "fixture-secret-never-logged"
	c := New(Config{TMDBKey: secret, HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("transport failed for %s Authorization=%s", r.URL, secret)
	})}})
	if _, err := c.TMDBGet(context.Background(), "/movie/1", nil); err == nil || err.Error() != "tmdb_request_failed" || strings.Contains(err.Error(), secret) {
		t.Fatalf("transport error was not redacted: %v", err)
	}
}

func TestHTTPDecodedGzipLimitAndCookieIsolation(t *testing.T) {
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	io.WriteString(gz, `{"data":"`+strings.Repeat("x", 4096)+`"}`)
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse(tmdbBase)
	jar.SetCookies(u, []*http.Cookie{{Name: "private-session", Value: "fixture-secret"}})
	for _, manual := range []bool{false, true} {
		t.Run(fmt.Sprint("manual=", manual), func(t *testing.T) {
			var hc *http.Client
			if manual {
				hc = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					if r.Header.Get("Cookie") != "" {
						t.Error("cookie jar leaked to provider")
					}
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Encoding": {"gzip"}}, Body: io.NopCloser(bytes.NewReader(compressed.Bytes())), Request: r}, nil
				})}
			} else {
				hc = mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
					if r.Header.Get("Cookie") != "" {
						t.Error("cookie jar leaked to provider")
					}
					w.Header().Set("Content-Encoding", "gzip")
					w.Write(compressed.Bytes())
				})
			}
			hc.Jar = jar
			c := New(Config{TMDBKey: "fixture-key", HTTPClient: hc, MaxResponseBytes: 128})
			_, err := c.TMDBGet(context.Background(), "/movie/1", nil)
			if err == nil || err.Error() != "tmdb_response_too_large" || hc.Jar != jar {
				t.Fatalf("decoded limit or client ownership failed: %v", err)
			}
		})
	}
}

func TestFetchTimeoutDoesNotDiscardIndependentRT(t *testing.T) {
	noEnv(t)
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host {
		case "api.themoviedb.org":
			<-r.Context().Done()
		case "api.trakt.tv":
			io.WriteString(w, `[]`)
		case "www.rottentomatoes.com":
			io.WriteString(w, `<rt-text slot="criticsScore">81%</rt-text><rt-text slot="audienceScore">88%</rt-text>`)
		}
	})
	got := New(Config{TMDBKey: "fixture-key", HTTPClient: hc, Timeout: 200 * time.Millisecond}).Fetch(context.Background(), Request{TMDBID: "1", RTSlug: "explicit_title"})
	if got.Errors["tmdb"] != "tmdb_timeout" || got.Errors["platforms"] != "tmdb_timeout" || got.Ratings["rotten-critics"] != "81%" || got.Ratings["rotten-audience"] != "88%" {
		t.Fatalf("slow TMDB discarded independent RT: %#v", got)
	}
}

func TestFetchInvalidIdentityAndCanceledContext(t *testing.T) {
	noEnv(t)
	var hits atomic.Int32
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1); io.WriteString(w, `{}`) })
	c := New(Config{TMDBKey: "fixture-key", HTTPClient: hc})
	if got := c.Fetch(context.Background(), Request{TMDBID: "1", Type: "person"}); got.Errors["request"] != "invalid_media_type" {
		t.Fatalf("unexpected invalid type result: %#v", got)
	}
	for _, id := range []string{"", "../42", "-1", "+1", "123.4", "9999999999999999999999999"} {
		got := c.Fetch(context.Background(), Request{TMDBID: id})
		if got.TMDBID != "" || got.Errors["tmdb"] != "tmdb_id_required" || len(got.Ratings) != 0 {
			t.Fatalf("invalid ID accepted: %#v", got)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("unidentifiable request contacted providers")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.TMDBGet(ctx, "/movie/1", nil); err == nil || err.Error() != "tmdb_canceled" {
		t.Fatalf("cancel result = %v", err)
	}
}

func TestPlatformRegionNoFallbackAndIdentityMismatch(t *testing.T) {
	for _, body := range []string{
		`{"id":1,"results":{"US":{"flatrate":[{"provider_id":8,"provider_name":"US only"}]}}}`,
		`{"id":2,"results":{"CN":{"flatrate":[{"provider_id":8,"provider_name":"Wrong title"}]}}}`,
	} {
		hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) })
		p, err := New(Config{TMDBKey: "fixture-key", Region: "CN", HTTPClient: hc}).watchProviders(context.Background(), "movie", "1")
		if err == nil || len(p) != 0 {
			t.Fatalf("invented availability: %#v, %v", p, err)
		}
	}
	if imageURL("//elsewhere.invalid/logo.png", "w500") != "" || imageURL("/../logo.png", "w500") != "" || providerURL("http://www.themoviedb.org/title") != "" || providerURL("https://elsewhere.invalid/title") != "" {
		t.Fatal("untrusted artwork/link became a metadata URL")
	}
}

func TestTMDBEnglishTitleAndLogoAreNotGuessed(t *testing.T) {
	var d tmdbDetail
	if err := json.Unmarshal([]byte(`{"original_language":"ko","original_title":"기생충","alternative_titles":{"titles":[{"iso_3166_1":"FR","title":"Not English"}]},"images":{"logos":[{"iso_639_1":"fr","file_path":"/fr.png","vote_average":10},{"iso_639_1":null,"file_path":"/neutral.png","vote_average":2}]}}`), &d); err != nil {
		t.Fatal(err)
	}
	if d.englishTitle() != "" || d.logoURL() != "https://image.tmdb.org/t/p/original/neutral.png" {
		t.Fatal("guessed English title or wrong logo language")
	}
	d.AlternativeTitles.Results = []tmdbAlternative{{Country: "US", Title: "Verified English"}}
	if d.englishTitle() != "Verified English" {
		t.Fatal("TV alternative_titles.results not supported")
	}
}

func TestTMDBDetailIdentityMismatchIsRejected(t *testing.T) {
	for _, body := range []string{`{"id":2,"vote_average":9,"vote_count":100}`, `{"id":1,"media_type":"tv","vote_average":9,"vote_count":100}`} {
		hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) })
		d, err := New(Config{TMDBKey: "fixture-key", HTTPClient: hc}).detail(context.Background(), "movie", "1")
		if d != nil || err == nil || err.Error() != "tmdb_identity_mismatch" {
			t.Fatalf("wrong TMDB identity accepted: %#v, %v", d, err)
		}
	}
}
