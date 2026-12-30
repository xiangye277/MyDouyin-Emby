package rex

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MoeForge/moejs"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func reply(req *http.Request, ct, body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {ct}}, Body: io.NopCloser(strings.NewReader(body)), Request: req, ContentLength: int64(len(body))}
}

func tmdbFixture(context.Context, string, map[string]any) (any, error) {
	item := map[string]any{"id": 101, "name": "Fixture Show", "title": "Fixture Movie", "poster_path": "/poster.jpg", "backdrop_path": "/backdrop.jpg", "genre_ids": []int{16}, "genres": []map[string]any{{"id": 16}}, "vote_average": 8.4, "release_date": "2026-01-02", "first_air_date": "2026-01-02", "overview": "Fixture only"}
	return map[string]any{"id": 101, "title": "Fixture Movie", "name": "Fixture Show", "poster_path": "/poster.jpg", "backdrop_path": "/backdrop.jpg", "vote_average": 8.4, "release_date": "2026-01-02", "first_air_date": "2026-01-02", "genres": []map[string]any{{"id": 16}}, "results": []any{item}, "total_pages": 1}, nil
}

func TestEmbeddedRegistryAll31(t *testing.T) {
	r := New(Config{})
	mods := r.Modules()
	if len(mods) != 31 {
		t.Fatalf("modules=%d", len(mods))
	}
	files, err := assets.ReadDir("embedded/modules")
	if err != nil || len(files) != 31 {
		t.Fatalf("files=%d err=%v", len(files), err)
	}
	ready, compiled, protected, verified := 0, 0, 0, 0
	for _, m := range mods {
		if !m.Embedded || (!m.Compiled && !m.Encrypted) {
			t.Errorf("%s embedded=%v compiled=%v reason=%s", m.File, m.Embedded, m.Compiled, m.Reason)
		}
		if m.Encrypted {
			protected++
			if m.Compiled || m.Executable || m.Status != "protected_source" {
				t.Errorf("protected module executable: %s", m.File)
			}
		} else {
			compiled++
			if !m.MetadataValid {
				t.Errorf("plaintext metadata not available: %s: %s", m.File, m.Reason)
			}
		}
		if m.Executable {
			ready++
		}
		if !m.Executable && m.Reason == "" {
			t.Errorf("missing unsupported reason: %s", m.File)
		}
		if m.Executable && !m.MetadataValid {
			t.Errorf("executable without metadata: %s", m.File)
		}
		for _, state := range m.FunctionStates {
			if state.Executable {
				verified++
				if !state.Verified || state.Verification != "offline_fixture" {
					t.Errorf("unverified function executable: %s", m.File)
				}
			}
		}
	}
	if ready < 10 {
		t.Fatalf("only %d metadata-ready modules", ready)
	}
	if compiled != 21 || protected != 10 {
		t.Fatalf("compiled=%d protected=%d", compiled, protected)
	}
	if ready != 12 || verified != 22 {
		t.Fatalf("ready modules=%d verified functions=%d", ready, verified)
	}
	b, err := r.Resources()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Count     int      `json:"count"`
		Providers []any    `json:"providers"`
		Modules   []Module `json:"modules"`
		Runtime   string   `json:"runtime"`
	}
	if json.Unmarshal(b, &doc) != nil || doc.Count != 31 || len(doc.Providers) != 20 || len(doc.Modules) != 31 || doc.Runtime != "embedded-go" {
		t.Fatalf("resource shape count=%d providers=%d modules=%d", doc.Count, len(doc.Providers), len(doc.Modules))
	}
	if strings.Contains(string(b), "REXENC") || strings.Contains(string(b), `"kb"`) || strings.Contains(string(b), "const DEFAULT_TRAKT_ID") {
		t.Fatal("source or envelope exposed in registry")
	}
	mods[0].Title = "changed"
	if r.Modules()[0].Title == "changed" {
		t.Fatal("registry leaked mutable state")
	}
	t.Logf("31 assets embedded; 21 plaintext sources compiled and metadata checked; 10 protected assets retained; %d modules have approved metadata functions", ready)
}

func TestRuntimeRealTMDBModules(t *testing.T) {
	for _, tc := range []struct {
		file, fn string
		params   map[string]any
	}{
		{"13_ALLINONE.js", "loadPlatformList", map[string]any{"sort_by": "netflix", "mediaType": "movie", "sortBy": "top", "page": 2}},
		{"14_全能电影榜.js", "loadGeneralMovies", map[string]any{"sort_by": "popular"}},
		{"14_全能电影榜.js", "loadYearlyBestMovies", map[string]any{"sort_by": "2026"}},
		{"14_全能电影榜.js", "loadGenreMovies", map[string]any{"sort_by": "878"}},
		{"15_即映_热映.js", "loadUpcoming", map[string]any{}},
		{"03_anime.js", "loadTmdbAnimeRanking", map[string]any{}},
		{"12_qqyszq.js", "loadGlobalList", map[string]any{}},
		{"12_qqyszq.js", "loadGenreRank", map[string]any{}},
		{"16_今天看什么.js", "loadHistoryToday", map[string]any{}},
		{"17_variety_hub_ultimate_v4_fix.js", "loadVarietyUltimate", map[string]any{"listType": "hot"}},
		{"22_drama.js", "loadTvCalendar", map[string]any{}},
		{"22_drama.js", "loadVarietyCalendar", map[string]any{"mode": "trending"}},
		{"25_media_lists.js", "tmdbTopRated", map[string]any{}},
		{"25_media_lists.js", "tmdbUpcomingMovies", map[string]any{}},
		{"25_media_lists.js", "tmdbDiscoverByNetwork", map[string]any{"with_networks": "213"}},
		{"25_media_lists.js", "tmdbCompanies", map[string]any{"with_companies": "1"}},
	} {
		t.Run(tc.file+"/"+tc.fn, func(t *testing.T) {
			var calls atomic.Int32
			r := New(Config{TMDBGet: func(ctx context.Context, path string, p map[string]any) (any, error) {
				calls.Add(1)
				if !validTMDBPath(path) {
					return nil, errors.New("invalid")
				}
				return tmdbFixture(ctx, path, p)
			}})
			b, err := r.Run(context.Background(), tc.file, tc.fn, tc.params)
			if err != nil {
				t.Fatal(err)
			}
			var out struct {
				Module   string           `json:"module"`
				Function string           `json:"function"`
				Result   []map[string]any `json:"result"`
				Warnings map[string]int   `json:"warnings"`
			}
			if json.Unmarshal(b, &out) != nil || out.Module != tc.file || out.Function != tc.fn || len(out.Result) == 0 || calls.Load() == 0 || len(out.Warnings) > 0 {
				t.Fatalf("run not real: %s calls=%d", b, calls.Load())
			}
			id := out.Result[0]["id"]
			if out.Result[0]["tmdbId"] != float64(101) && id != float64(101) && id != "101" && id != "movie.101" && id != "tv.101" {
				t.Fatalf("bad result %s", b)
			}
		})
	}
}

func TestRuntimeRealTraktAndHTML(t *testing.T) {
	for _, source := range []string{"trakt", "rt"} {
		t.Run(source, func(t *testing.T) {
			var calls atomic.Int32
			client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls.Add(1)
				if source == "trakt" {
					if req.URL.Host != "api.trakt.tv" || req.Header.Get("trakt-api-version") != "2" || req.Header.Get("trakt-api-key") == "" {
						return nil, errors.New("unexpected_request")
					}
					return reply(req, "application/json", `[{"watchers":12,"movie":{"title":"Fixture Movie","ids":{"tmdb":101}}}]`), nil
				}
				if req.URL.Host != "www.rottentomatoes.com" {
					return nil, errors.New("unexpected_request")
				}
				return reply(req, "text/html", `<div><score-board tomatometerscore="77" audiencescore="88"></score-board><span data-qa="discovery-media-list-item-title">Fixture Movie</span></div>`), nil
			})}
			r := New(Config{HTTPClient: client, TMDBGet: tmdbFixture})
			b, err := r.Run(context.Background(), "05_MakkaPakka-ALL.js", "routeTrendsHub", map[string]any{"hub_source": source, "traktType": "movies", "page": 1})
			if err != nil {
				t.Fatal(err)
			}
			var out struct {
				Result []map[string]any `json:"result"`
			}
			// This supplied module deliberately wraps all routes in identityRoute.
			if json.Unmarshal(b, &out) != nil || len(out.Result) != 1 || calls.Load() != 1 || out.Result[0]["id"] != "movie.101" || out.Result[0]["type"] != "tmdb" {
				t.Fatalf("run=%s calls=%d", b, calls.Load())
			}
		})
	}
}

func TestRuntimeJikanQueryParameters(t *testing.T) {
	var queries atomic.Int32
	r := New(Config{TMDBGet: tmdbFixture, HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "api.jikan.moe" || req.URL.Query().Get("page") != "3" || req.URL.Query().Get("filter") != "airing" {
			return nil, errors.New("query_missing")
		}
		queries.Add(1)
		return reply(req, "application/json", `{"data":[{"title":"Fixture","title_japanese":"Fixture","title_english":"Fixture"}]}`), nil
	})}})
	b, err := r.Run(context.Background(), "03_anime.js", "loadMalRanking", map[string]any{"page": 3, "sort_by": "airing"})
	if err != nil || queries.Load() != 1 || !strings.Contains(string(b), `"tmdbId":101`) {
		t.Fatalf("result=%s calls=%d err=%v", b, queries.Load(), err)
	}
}

func TestRuntimeOtherMetadataModules(t *testing.T) {
	for _, tc := range []struct {
		file, fn, host, body string
		params               map[string]any
	}{
		{"03_anime.js", "loadAniListRanking", "graphql.anilist.co", `{"data":{"Page":{"media":[{"title":{"native":"Fixture","english":"Fixture"},"seasonYear":2026}]}}}`, map[string]any{}},
		{"04_zjrllogvar.js", "loadTmdbItems", "gist.githubusercontent.com", `[{"tmdb_id":101,"isMovie":true}]`, map[string]any{"sort_by": "今天播出的国漫"}},
		{"04_zjrllogvar.js", "loadWeekTmdbItems", "gist.githubusercontent.com", `{"Monday":[{"tmdb_id":101,"isMovie":true}]}`, map[string]any{"weekday": "Monday", "sort_by": "fixture.json"}},
		{"07_makkapakka_hub_list_2.0.js", "loadDouban", "raw.githubusercontent.com", `{"fixture":[{"tmdbId":101,"mediaType":"movie"}]}`, map[string]any{"channel": "fixture", "page": 1}},
	} {
		t.Run(tc.file+"/"+tc.fn, func(t *testing.T) {
			var calls atomic.Int32
			r := New(Config{TMDBGet: tmdbFixture, HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host != tc.host {
					return nil, errors.New("unexpected_request")
				}
				if tc.host == "graphql.anilist.co" {
					b, err := io.ReadAll(req.Body)
					if err != nil || req.Method != "POST" || !strings.Contains(string(b), `"query"`) {
						return nil, errors.New("missing_graphql_query")
					}
				}
				calls.Add(1)
				return reply(req, "application/json", tc.body), nil
			})}})
			b, err := r.Run(context.Background(), tc.file, tc.fn, tc.params)
			if err != nil {
				t.Fatal(err)
			}
			var out struct {
				Result   []map[string]any `json:"result"`
				Warnings map[string]int   `json:"warnings"`
			}
			if json.Unmarshal(b, &out) != nil || len(out.Result) == 0 || noMetadataResult(b) || calls.Load() != 1 || len(out.Warnings) > 0 {
				t.Fatalf("not metadata result %s calls=%d", b, calls.Load())
			}
			id := out.Result[0]["id"]
			if id != float64(101) && id != "101" && id != "movie.101" && id != "tv.101" {
				t.Fatalf("missing source identity: %s", b)
			}
		})
	}
}

func TestRuntimeMissingCredentialsAndPolicy(t *testing.T) {
	r := New(Config{})
	for _, tc := range []struct {
		file, fn, code string
		params         map[string]any
	}{
		{"../server.mjs", "load", "module_not_embedded", nil},
		{"13_ALLINONE.js", "x);globalThis", "invalid_function", nil},
		{"13_ALLINONE.js", "buildItem", "function_not_declared", nil},
		{"23_zyplay.js", "loadResource", "function_not_supported", nil},
		{"06_lmtdjycRex.js", "load", "protected_module_requires_authorized_plaintext", nil},
		{"05_MakkaPakka-ALL.js", "routeTrendsHub", "tmdb_not_configured", map[string]any{"hub_source": "imdb"}},
	} {
		t.Run(tc.code, func(t *testing.T) {
			_, err := r.Run(context.Background(), tc.file, tc.fn, tc.params)
			if err == nil || !strings.Contains(err.Error(), tc.code) {
				t.Fatalf("err=%v want %s", err, tc.code)
			}
		})
	}
	if _, err := r.Run(context.Background(), "13_ALLINONE.js", "loadPlatformList", map[string]any{"large": strings.Repeat("x", maxParamsBytes)}); err == nil {
		t.Fatal("oversized params accepted")
	}
}

func TestRuntimeParameterDefaultsAndRedaction(t *testing.T) {
	params := map[string]any{"page": 3, "nested": []any{[]any{map[string]any{"apiKey": "fixture-sensitive", "normal": "keep"}}}, "traktClientId": "fixture-sensitive"}
	r := New(Config{TMDBGet: tmdbFixture})
	b, err := r.Run(context.Background(), "13_ALLINONE.js", "loadPlatformList", params)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "fixture-sensitive") {
		t.Fatal("sensitive parameter echoed")
	}
	var out struct {
		Params map[string]any `json:"params"`
	}
	if json.Unmarshal(b, &out) != nil || out.Params["page"] != float64(3) || out.Params["sort_by"] != "netflix" {
		t.Fatalf("defaults/overrides incorrect: %s", b)
	}
	if params["traktClientId"] != "fixture-sensitive" {
		t.Fatal("caller parameters mutated")
	}
}

func runFixtureScript(t *testing.T, s *session, source string, out any) error {
	t.Helper()
	script, err := moejs.CompileScript("fixture", source)
	if err != nil {
		t.Fatal(err)
	}
	return s.runScript(script, out)
}

func TestWidgetStorageAndNoRawNetwork(t *testing.T) {
	s, err := newSession(context.Background(), Config{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	var result []any
	err = runFixtureScript(t, s, `(async()=>{ Widget.storage.setItem('a',4); const a=Widget.storage.getItem('a'); Widget.storage.set('b',{x:1}); const b=Widget.storage.get('b').x; Widget.storage.clear(); let fetchBlocked=false; try { await fetch('https://api.trakt.tv/movies/trending') } catch(e) { fetchBlocked=true } let evalBlocked=false;try { eval('1+1') }catch(e){evalBlocked=true}return [a,b,Widget.storage.getItem('a'),fetchBlocked,evalBlocked,typeof process,typeof require] })()`, &result)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 7 || result[0] != "4" || result[1] != float64(1) || result[2] != nil || result[3] != true || result[4] != true || result[5] != "undefined" || result[6] != "undefined" {
		t.Fatalf("result=%v", result)
	}
	var bounded bool
	if err = runFixtureScript(t, s, `(()=>{try{Widget.storage.set('large','x'.repeat(200000));return false}catch(e){return true}})()`, &bounded); err != nil || !bounded {
		t.Fatalf("storage bound=%v %v", bounded, err)
	}
}

func TestRuntimeInterruptAndOutputLimits(t *testing.T) {
	t.Run("cpu", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		s, err := newSession(ctx, Config{}, false)
		if err != nil {
			t.Fatal(err)
		}
		defer s.close()
		start := time.Now()
		err = runFixtureScript(t, s, `while(true){}`, nil)
		if err == nil || time.Since(start) > 2*time.Second {
			t.Fatalf("interrupt err=%v elapsed=%v", err, time.Since(start))
		}
	})
	t.Run("memory", func(t *testing.T) {
		s, err := newSession(context.Background(), Config{MemoryLimit: 8 << 20}, false)
		if err != nil {
			t.Fatal(err)
		}
		defer s.close()
		err = runFixtureScript(t, s, `new Array(4000000).fill('x')`, nil)
		if !errors.Is(err, moejs.ErrMemoryLimit) {
			t.Fatalf("memory err=%v", err)
		}
	})
	t.Run("output", func(t *testing.T) {
		s, err := newSession(context.Background(), Config{}, false)
		if err != nil {
			t.Fatal(err)
		}
		defer s.close()
		var out json.RawMessage
		if err = runFixtureScript(t, s, `'x'.repeat(2200000)`, &out); err == nil {
			t.Fatal("oversized output accepted")
		}
	})
}
