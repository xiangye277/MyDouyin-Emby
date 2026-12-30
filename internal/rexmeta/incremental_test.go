package rexmeta

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var incrementalSources = []string{"tmdb", "trakt", "rottenTomatoes", "platforms"}

func incrementalFixture(t *testing.T, w http.ResponseWriter, r *http.Request) string {
	t.Helper()
	source, body := "", ""
	switch r.Host + r.URL.Path {
	case "api.themoviedb.org/3/tv/1":
		source = "tmdb"
		body = `{"id":1,"name":"Known Title","original_name":"Known Title","original_language":"en","first_air_date":"2020-01-01","vote_average":8.3,"vote_count":200,"networks":[{"id":2,"name":"Network","origin_country":"GB"}]}`
	case "api.themoviedb.org/3/tv/1/watch/providers":
		source = "platforms"
		body = `{"id":1,"results":{"CN":{"flatrate":[{"provider_id":3,"provider_name":"Provider"}]}}}`
	case "api.trakt.tv/search/tmdb/1":
		source = "trakt"
		body = `[{"type":"show","show":{"ids":{"tmdb":1,"trakt":9}}}]`
	case "api.trakt.tv/shows/9/ratings":
		source = "trakt"
		body = `{"rating":7.5,"votes":20}`
	case "www.rottentomatoes.com/tv/known_title":
		source = "rottenTomatoes"
		body = `<media-scorecard><rt-text slot="criticsScore">81%</rt-text><rt-text slot="audienceScore">88%</rt-text></media-scorecard>`
	default:
		t.Errorf("unexpected isolated fixture request: %s %s", r.Host, r.URL.Path)
	}
	if w != nil {
		io.WriteString(w, body)
	}
	return source
}

func receiveUpdate(t *testing.T, updates <-chan Update) Update {
	t.Helper()
	select {
	case u := <-updates:
		return u
	case <-time.After(3 * time.Second):
		t.Fatal("source did not publish while other sources were gated")
		return Update{}
	}
}

func receiveResult(t *testing.T, results <-chan Result) Result {
	t.Helper()
	select {
	case result := <-results:
		return result
	case <-time.After(3 * time.Second):
		t.Fatal("fetch did not return")
		return Result{}
	}
}

func TestFetchIncrementalEachSourcePublishesBeforeOtherGates(t *testing.T) {
	for _, firstSource := range incrementalSources {
		t.Run(firstSource, func(t *testing.T) {
			noEnv(t)
			gates := map[string]chan struct{}{}
			for _, source := range incrementalSources {
				gates[source] = make(chan struct{})
			}
			close(gates[firstSource])
			var release sync.Once
			releaseOthers := func() {
				release.Do(func() {
					for _, source := range incrementalSources {
						if source != firstSource {
							close(gates[source])
						}
					}
				})
			}
			defer releaseOthers()
			hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
				source := incrementalFixture(t, nil, r)
				select {
				case <-gates[source]:
					incrementalFixture(t, w, r)
				case <-r.Context().Done():
				}
			})
			updates, results := make(chan Update, 8), make(chan Result, 1)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c := New(Config{TMDBKey: "fixture-key", HTTPClient: hc})
			go func() {
				results <- c.FetchIncremental(ctx, Request{TMDBID: "1", Type: "tv", RTSlug: "known_title"}, func(u Update) { updates <- u })
			}()
			first := receiveUpdate(t, updates)
			if first.Source != firstSource || first.Complete {
				t.Fatalf("first update = %#v; all other sources are still gated", first)
			}
			switch firstSource {
			case "tmdb", "trakt":
				if first.Result.Ratings[firstSource] == "" {
					t.Fatal("source published without its acquired rating")
				}
			case "rottenTomatoes":
				if first.Result.Ratings["rotten-critics"] != "81%" {
					t.Fatal("RT result was held behind another source")
				}
			case "platforms":
				if len(first.Result.Platforms) != 1 || first.Result.Platforms[0].Name != "Provider" {
					t.Fatal("watch providers were held behind another source")
				}
			}
			select {
			case <-results:
				t.Fatal("fetch returned before unreleased sources settled")
			default:
			}
			// Hosts own snapshots: neither their mutations nor later worker
			// results may alter one another's maps or platform slices.
			first.Result.Ratings["caller-only"] = "not-a-rating"
			first.Result.RatingArtwork["caller-only"] = "not-artwork"
			first.Result.Errors["caller-only"] = "not-an-error"
			if len(first.Result.Platforms) != 0 {
				first.Result.Platforms[0].Name = "caller-modified"
			}
			frozen := cloneResult(first.Result)
			releaseOthers()
			result := receiveResult(t, results)
			seen, completed := map[string]bool{first.Source: true}, 0
			var last Update
			for i := 1; i < len(incrementalSources); i++ {
				u := receiveUpdate(t, updates)
				if seen[u.Source] {
					t.Fatalf("duplicate source publication: %s", u.Source)
				}
				seen[u.Source] = true
				if u.Complete {
					completed++
					if i != len(incrementalSources)-1 {
						t.Fatal("a source reported completion with other sources pending")
					}
				}
				last = u
			}
			if completed != 1 || !reflect.DeepEqual(result, last.Result) || !reflect.DeepEqual(first.Result, frozen) {
				t.Fatal("completion or snapshot isolation contract violated")
			}
			if len(result.Ratings) != 4 || len(result.Errors) != 0 || result.RatingArtwork["caller-only"] != "" {
				t.Fatalf("caller mutation contaminated final result: %#v", result)
			}
			if len(result.Platforms) != 2 || result.Platforms[0].Name != "Network" || result.Platforms[1].Name != "Provider" {
				t.Fatalf("platform identity/order changed: %#v", result.Platforms)
			}
			result.Ratings["tmdb"] = "caller-change"
			result.Platforms[0].Name = "caller-change"
			if last.Result.Ratings["tmdb"] != "8.3" || last.Result.Platforms[0].Name != "Network" {
				t.Fatal("returned result shares mutable storage with a published snapshot")
			}
		})
	}
}

func TestFetchIncrementalSourceSelection(t *testing.T) {
	for _, source := range incrementalSources {
		t.Run(source, func(t *testing.T) {
			noEnv(t)
			var hits atomic.Int32
			hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if got := incrementalFixture(t, w, r); got != source {
					t.Errorf("unselected source requested: %s", got)
				}
			})
			var updates []Update
			c := New(Config{TMDBKey: "fixture-key", HTTPClient: hc})
			req := Request{TMDBID: "1", Type: "tv", RTSlug: "known_title", Sources: []string{source, source}}
			result := c.FetchIncremental(context.Background(), req, func(u Update) { updates = append(updates, u) })
			wantHits := int32(1)
			if source == "trakt" {
				wantHits = 2
			}
			if len(updates) != 1 || updates[0].Source != source || !updates[0].Complete || hits.Load() != wantHits || len(result.Errors) != 0 {
				t.Fatalf("selection/deduplication result: updates=%#v hits=%d result=%#v", updates, hits.Load(), result)
			}
			if legacy := c.Fetch(context.Background(), req); !reflect.DeepEqual(legacy, result) {
				t.Fatal("Fetch and FetchIncremental final values differ")
			}
		})
	}
}

func TestFetchIncrementalInvalidOrEmptySelectionDoesNoWork(t *testing.T) {
	for _, tc := range []struct {
		name, code string
		sources    []string
	}{
		{"empty", "", []string{}},
		{"unknown", "invalid_sources", []string{"tmdb", "unknown"}},
		{"URL", "invalid_sources", []string{"https://untrusted.invalid"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			noEnv(t)
			hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) { t.Error("selection contacted a source") })
			updates := []Update{}
			result := New(Config{TMDBKey: "fixture-key", HTTPClient: hc}).FetchIncremental(context.Background(), Request{TMDBID: "1", Sources: tc.sources}, func(u Update) { updates = append(updates, u) })
			if len(updates) != 1 || updates[0].Source != "request" || !updates[0].Complete || result.Errors["request"] != tc.code || len(result.Ratings) != 0 {
				t.Fatalf("selection validation = %#v %#v", result, updates)
			}
		})
	}
}

func TestFetchIncrementalSourceSelectionJSONPreservesEmpty(t *testing.T) {
	for _, sources := range [][]string{nil, {}, {"trakt"}} {
		body, err := json.Marshal(Request{Sources: sources})
		if err != nil {
			t.Fatal(err)
		}
		var request Request
		if err := json.Unmarshal(body, &request); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(request.Sources, sources) {
			t.Fatal("JSON round trip changed no-sources to all-sources")
		}
	}
}

func TestFetchIncrementalKnownEnglishTitleWithoutTMDB(t *testing.T) {
	noEnv(t)
	var searches atomic.Int32
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "www.rottentomatoes.com" {
			t.Error("RT-only refresh requested an unselected source")
		}
		switch r.URL.Path {
		case "/search":
			searches.Add(1)
			if r.URL.Query().Get("search") != "Known English" {
				t.Error("known English title was lost or guessed")
			}
			io.WriteString(w, `<search-page-media-row releaseyear="2020"><a href="/m/canonical">Known English</a></search-page-media-row>`)
		case "/m/canonical":
			io.WriteString(w, `<media-scorecard tomatometerscore="82" audiencescore="91"></media-scorecard>`)
		default:
			t.Error("unverified RT slug requested")
		}
	})
	c := New(Config{HTTPClient: hc})
	result := c.Fetch(context.Background(), Request{Title: "中文标题", OriginalTitle: "원래 제목", EnglishTitle: "Known English", Year: "2020", Sources: []string{"rottenTomatoes"}})
	if result.Ratings["rotten-critics"] != "82%" || result.Ratings["rotten-audience"] != "91%" || len(result.Errors) != 0 || searches.Load() != 1 || result.OriginalTitle != "원래 제목" || result.EnglishTitle != "Known English" {
		t.Fatalf("known independent identity = %#v", result)
	}
	missing := c.Fetch(context.Background(), Request{TMDBID: "1", Sources: []string{"rottenTomatoes"}})
	if len(missing.Errors) != 1 || missing.Errors["rottenTomatoes"] != "rt_identity_required" || searches.Load() != 1 {
		t.Fatalf("RT-only missing identity triggered a hidden fetch: %#v", missing)
	}
}

func TestFetchIncrementalCancellationReturnsPartialWithoutLateCallbacks(t *testing.T) {
	noEnv(t)
	gate, entered, exited := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var release sync.Once
	releaseDelegate := func() { release.Do(func() { close(gate) }) }
	defer releaseDelegate()
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
		if source := incrementalFixture(t, w, r); source != "trakt" {
			t.Error("cancellation test contacted an unselected source")
		}
	})
	c := New(Config{HTTPClient: hc, TMDBFetch: func(context.Context, string, map[string]any) (any, error) {
		close(entered)
		defer close(exited)
		<-gate // Simulate a late host callback, even after its context expires.
		return map[string]any{"id": 1, "vote_average": 9, "vote_count": 20}, nil
	}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	updates, results := make(chan Update, 8), make(chan Result, 1)
	var callbacks atomic.Int32
	go func() {
		results <- c.FetchIncremental(ctx, Request{TMDBID: "1", Type: "tv", Sources: []string{"tmdb", "trakt"}}, func(u Update) {
			callbacks.Add(1)
			updates <- u
		})
	}()
	first := receiveUpdate(t, updates)
	if first.Source != "trakt" || first.Complete || first.Result.Ratings["trakt"] != "7.5" {
		t.Fatalf("independent data unavailable before cancellation: %#v", first)
	}
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("delegate did not enter")
	}
	cancel()
	result := receiveResult(t, results)
	last := receiveUpdate(t, updates)
	if last.Complete || last.Source != "tmdb" || result.Ratings["trakt"] != "7.5" || result.Ratings["tmdb"] != "" || result.Errors["tmdb"] != "tmdb_canceled" {
		t.Fatalf("cancellation lost data or claimed completion: %#v %#v", result, last)
	}
	count := callbacks.Load()
	releaseDelegate()
	select {
	case <-exited:
	case <-time.After(3 * time.Second):
		t.Fatal("delegate did not leave")
	}
	if callbacks.Load() != count || count != 2 {
		t.Fatal("callback ran after FetchIncremental returned")
	}
}

func TestFetchIncrementalCanceledContextDoesNotStartSources(t *testing.T) {
	noEnv(t)
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) { t.Error("canceled request reached transport") })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var updates []Update
	result := New(Config{TMDBKey: "fixture-key", HTTPClient: hc}).FetchIncremental(ctx, Request{TMDBID: "1", RTSlug: "known_title"}, func(u Update) {
		if u.Complete {
			t.Error("canceled update claimed completion")
		}
		updates = append(updates, u)
	})
	if len(updates) != 4 || len(result.Ratings) != 0 || result.Errors["tmdb"] != "tmdb_canceled" || result.Errors["platforms"] != "tmdb_canceled" || result.Errors["trakt"] != "trakt_canceled" || result.Errors["rottenTomatoes"] != "rt_canceled" {
		t.Fatalf("pre-canceled result: %#v", result)
	}
}

func TestFetchIncrementalCallbacksAreSerialAndFinishBeforeReturn(t *testing.T) {
	noEnv(t)
	gate := make(chan struct{})
	var release sync.Once
	releaseCallback := func() { release.Do(func() { close(gate) }) }
	defer releaseCallback()
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) { incrementalFixture(t, w, r) })
	updates, results := make(chan Update, 8), make(chan Result, 1)
	var active, calls atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		result := New(Config{TMDBKey: "fixture-key", HTTPClient: hc}).FetchIncremental(ctx, Request{TMDBID: "1", Type: "tv", RTSlug: "known_title"}, func(u Update) {
			if active.Add(1) != 1 {
				t.Error("callbacks overlapped")
			}
			defer active.Add(-1)
			calls.Add(1)
			updates <- u
			<-gate
		})
		if active.Load() != 0 {
			t.Error("fetch returned while a callback was still executing")
		}
		results <- result
	}()
	first := receiveUpdate(t, updates)
	if first.Complete {
		t.Fatal("first callback already reported complete")
	}
	select {
	case <-results:
		t.Fatal("fetch returned before callback gate was released")
	default:
	}
	releaseCallback()
	result := receiveResult(t, results)
	if calls.Load() != 4 || len(result.Ratings) != 4 {
		t.Fatal("not all serial callbacks completed")
	}
}

func TestFetchIncrementalRTRetryNeedsNewVerifiedIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, initialRows, english, wantError string
		wantSearches                          int32
	}{
		{"new English", ``, "Verified English", "", 2},
		{"no new identity", ``, "", "rt_no_exact_match", 1},
		{"ambiguity is final", `<search-page-media-row releaseyear="2020"><a href="/m/one">Localized</a></search-page-media-row><search-page-media-row releaseyear="2020"><a href="/m/two">Localized</a></search-page-media-row>`, "Verified English", "rt_ambiguous_match", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			noEnv(t)
			gate := make(chan struct{})
			var release sync.Once
			releaseTMDB := func() { release.Do(func() { close(gate) }) }
			defer releaseTMDB()
			var searches atomic.Int32
			hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.Host + r.URL.Path {
				case "api.themoviedb.org/3/movie/1":
					select {
					case <-gate:
						io.WriteString(w, `{"id":1,"title":"Localized","release_date":"2020-01-01","vote_average":8,"vote_count":30,"translations":{"translations":[{"iso_639_1":"en","iso_3166_1":"US","data":{"title":"`+tc.english+`"}}]}}`)
					case <-r.Context().Done():
					}
				case "www.rottentomatoes.com/search":
					searches.Add(1)
					switch r.URL.Query().Get("search") {
					case "Localized":
						io.WriteString(w, tc.initialRows)
					case "Verified English":
						io.WriteString(w, `<search-page-media-row releaseyear="2020"><a href="/m/verified">Verified English</a></search-page-media-row>`)
					default:
						t.Error("RT guessed another identity")
					}
				case "www.rottentomatoes.com/m/verified":
					io.WriteString(w, `<media-scorecard tomatometerscore="82" audiencescore="91"></media-scorecard>`)
				default:
					t.Errorf("unexpected retry request: %s %s", r.Host, r.URL.Path)
				}
			})
			updates, results := make(chan Update, 8), make(chan Result, 1)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go func() {
				results <- New(Config{TMDBKey: "fixture-key", HTTPClient: hc}).FetchIncremental(ctx, Request{TMDBID: "1", Title: "Localized", Year: "2020", Sources: []string{"tmdb", "rottenTomatoes"}}, func(u Update) { updates <- u })
			}()
			first := receiveUpdate(t, updates)
			if first.Source != "rottenTomatoes" || first.Complete || first.Result.Errors["rottenTomatoes"] == "" {
				t.Fatalf("initial RT outcome was hidden behind TMDB: %#v", first)
			}
			releaseTMDB()
			result := receiveResult(t, results)
			if searches.Load() != tc.wantSearches || result.Errors["rottenTomatoes"] != tc.wantError {
				t.Fatalf("unsafe/unnecessary retry: searches=%d result=%#v", searches.Load(), result)
			}
			if tc.wantError == "" && (result.Ratings["rotten-critics"] != "82%" || result.Ratings["rotten-audience"] != "91%") {
				t.Fatal("new verified identity did not produce real RT scores")
			}
			if tc.wantError != "" && result.Ratings["rotten-critics"] != "" {
				t.Fatal("no-match or ambiguity fabricated scores")
			}
		})
	}
}

func TestFetchIncrementalRTRetryWhenTMDBArrivesFirst(t *testing.T) {
	noEnv(t)
	gate := make(chan struct{})
	var release sync.Once
	releaseSearch := func() { release.Do(func() { close(gate) }) }
	defer releaseSearch()
	var searches atomic.Int32
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host + r.URL.Path {
		case "api.themoviedb.org/3/movie/1":
			io.WriteString(w, `{"id":1,"title":"Localized","release_date":"2020-01-01","vote_average":8,"vote_count":30,"translations":{"translations":[{"iso_639_1":"en","iso_3166_1":"US","data":{"title":"Verified English"}}]}}`)
		case "www.rottentomatoes.com/search":
			searches.Add(1)
			if r.URL.Query().Get("search") == "Localized" {
				select {
				case <-gate:
				case <-r.Context().Done():
				}
				return
			}
			if r.URL.Query().Get("search") != "Verified English" {
				t.Error("unexpected identity search")
			}
			io.WriteString(w, `<search-page-media-row releaseyear="2020"><a href="/m/verified">Verified English</a></search-page-media-row>`)
		case "www.rottentomatoes.com/m/verified":
			io.WriteString(w, `<media-scorecard tomatometerscore="82" audiencescore="91"></media-scorecard>`)
		default:
			t.Error("unexpected retry request")
		}
	})
	updates, results := make(chan Update, 8), make(chan Result, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		results <- New(Config{TMDBKey: "fixture-key", HTTPClient: hc}).FetchIncremental(ctx, Request{TMDBID: "1", Title: "Localized", Year: "2020", Sources: []string{"tmdb", "rottenTomatoes"}}, func(u Update) { updates <- u })
	}()
	first := receiveUpdate(t, updates)
	if first.Source != "tmdb" || first.Complete || first.Result.Ratings["tmdb"] != "8.0" {
		t.Fatalf("TMDB was held behind RT search: %#v", first)
	}
	releaseSearch()
	result := receiveResult(t, results)
	if searches.Load() != 2 || len(result.Errors) != 0 || result.Ratings["rotten-critics"] != "82%" {
		t.Fatalf("out-of-order identity retry failed: %#v", result)
	}
	miss, success := receiveUpdate(t, updates), receiveUpdate(t, updates)
	if miss.Source != "rottenTomatoes" || miss.Complete || miss.Result.Errors["rottenTomatoes"] != "rt_no_exact_match" || success.Source != "rottenTomatoes" || !success.Complete {
		t.Fatal("RT retry did not publish honest intermediate/final outcomes")
	}
}
