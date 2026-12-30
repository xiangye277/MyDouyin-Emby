package plugin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEmbyMetadataIdentity013CloneAndJSON(t *testing.T) {
	t.Parallel()
	card := CatalogCard{ID: "episode", IMDBID: "tt1234567", SeriesIMDBID: "tt7654321"}
	cloned := cloneCatalogCard(card)
	if !reflect.DeepEqual(card, cloned) {
		t.Fatal("catalog clone omitted IMDb identities")
	}
	raw, err := json.Marshal(cloned)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"imdb_id":"tt1234567"`) || !strings.Contains(string(raw), `"series_imdb_id":"tt7654321"`) {
		t.Fatal("catalog JSON omitted IMDb identities")
	}
	var decoded CatalogCard
	if json.Unmarshal(raw, &decoded) != nil || !reflect.DeepEqual(decoded, card) {
		t.Fatal("catalog IMDb identities did not survive a JSON round trip")
	}
}

func TestEmbyMetadataIdentity013NativeIMDb(t *testing.T) {
	for _, tc := range []struct{ name, provider, id, want string }{
		{"canonical", "Imdb", "tt1234567", "tt1234567"},
		{"lowercase-provider", "imdb", "tt1234567890", "tt1234567890"},
		{"uppercase-provider", "IMDB", " TT1234567 ", "tt1234567"},
		{"brand-provider", "IMDb", "tt1234567", "tt1234567"},
		{"url-is-not-id", "Imdb", "https://www.imdb.com/title/tt1234567/", ""},
		{"too-short", "Imdb", "tt123", ""},
		{"zero", "Imdb", "tt0000000", ""},
		{"invalid", "Imdb", "tt1234567?secret=fixture", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			item := map[string]any{"Id": "movie", "Name": "Native movie", "Type": "Movie", "ProviderIds": map[string]string{tc.provider: tc.id}}
			srv := rexMetadataServer(t, map[string]map[string]any{"movie": item}, nil)
			inst := openTestEmby(t, srv.URL, RegistryOptions{})
			base, err := inst.(StagedEnrichment).BaseDetail(context.Background(), "movie")
			if err != nil {
				t.Fatal(err)
			}
			if base.Detail.Card.IMDBID != tc.want || base.Detail.Card.SeriesIMDBID != "" {
				t.Fatal("native metadata accepted an invalid IMDb identity or invented a parent")
			}
		})
	}
}

func TestEmbyMetadataIdentity013ParentIMDb(t *testing.T) {
	for _, tc := range []struct{ name, parentID, parentKind, parentIMDb, want string }{
		{"verified-parent", "series", "Series", "tt7654321", "tt7654321"},
		{"wrong-parent", "another-series", "Series", "tt7654321", ""},
		{"wrong-kind", "series", "Movie", "tt7654321", ""},
		{"missing-parent-imdb", "series", "Series", "", ""},
		{"invalid-parent-imdb", "series", "Series", "tt123", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			episode := map[string]any{"Id": "ep", "Name": "Native episode", "Type": "Episode", "SeriesId": "series", "ProviderIds": map[string]string{"Imdb": "tt1234567"}}
			parent := map[string]any{"Id": tc.parentID, "Name": "Native series", "Type": tc.parentKind, "ProviderIds": map[string]string{"Imdb": tc.parentIMDb}}
			base := rexMetadataServer(t, map[string]map[string]any{"ep": episode, "series": parent}, nil)
			var parentRequests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/emby/Users/u_admin_01/Items/series" {
					parentRequests.Add(1)
				}
				base.Config.Handler.ServeHTTP(w, r)
			}))
			t.Cleanup(srv.Close)
			inst := openTestEmby(t, srv.URL, RegistryOptions{})
			staged := inst.(StagedEnrichment)
			initial, err := staged.BaseDetail(context.Background(), "ep")
			if err != nil {
				t.Fatal(err)
			}
			if initial.Detail.Card.IMDBID != "tt1234567" || initial.Detail.Card.SeriesIMDBID != "" || parentRequests.Load() != 0 {
				t.Fatal("base metadata conflated episode and series identities")
			}
			detail, err := staged.EnrichDetail(context.Background(), initial.Enrichment)
			if err != nil {
				t.Fatal(err)
			}
			if detail.Card.IMDBID != "tt1234567" || detail.Card.SeriesIMDBID != tc.want || parentRequests.Load() != 1 {
				t.Fatal("parent IMDb must be validated independently without extra parent requests")
			}
		})
	}
}

func TestEmbyMetadataIdentity013TMDBSearchFailClosed(t *testing.T) {
	for _, tc := range []struct {
		name, kind, title, original, results, want string
		year                                       int
		wantSearch                                 int32
	}{
		{"exact-second-result", "Movie", "Fixture Film", "", `[{"id":1,"title":"Unrelated","release_date":"2024-01-01"},{"id":42,"title":"Fixture Film","release_date":"2024-01-01"}]`, "42", 2024, 1},
		{"original-title", "Movie", "本地片名", "Fixture Film", `[{"id":42,"title":"Other translation","original_title":"Fixture Film","release_date":"2024-01-01"}]`, "42", 2024, 1},
		{"wrong-title-same-year", "Movie", "Fixture Film", "", `[{"id":1,"title":"Unrelated","release_date":"2024-01-01"}]`, "", 2024, 1},
		{"wrong-year", "Movie", "Fixture Film", "", `[{"id":42,"title":"Fixture Film","release_date":"2023-01-01"}]`, "", 2024, 1},
		{"ambiguous-title-year", "Movie", "Fixture Film", "", `[{"id":1,"title":"Fixture Film","release_date":"2024-01-01"},{"id":42,"title":"Fixture Film","release_date":"2024-01-01"}]`, "", 2024, 1},
		{"wrong-media-kind", "Movie", "Fixture Film", "", `[{"id":42,"title":"Fixture Film","release_date":"2024-01-01","media_type":"tv"}]`, "", 2024, 1},
		{"invalid-result-id", "Movie", "Fixture Film", "", `[{"id":-42,"title":"Fixture Film","release_date":"2024-01-01"}]`, "", 2024, 1},
		{"missing-year", "Movie", "Fixture Film", "", `[{"id":42,"title":"Fixture Film","release_date":"2024-01-01"}]`, "", 0, 0},
		{"series-exact", "Series", "Fixture Series", "", `[{"id":42,"name":"Fixture Series","first_air_date":"2024-01-01"}]`, "42", 2024, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			item := map[string]any{"Id": "item", "Name": tc.title, "OriginalTitle": tc.original, "Type": tc.kind, "ProductionYear": tc.year}
			emby := rexMetadataServer(t, map[string]map[string]any{"item": item}, nil)
			var searches, details atomic.Int32
			mediaType := "movie"
			if tc.kind == "Series" {
				mediaType = "tv"
			}
			tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Has("api_key") || r.Header.Get("Authorization") != "Bearer fixture-opaque-token" {
					t.Error("enrichment did not honor explicit Bearer authorization")
				}
				if r.URL.Path == "/3/search/"+mediaType {
					searches.Add(1)
					_, _ = io.WriteString(w, `{"results":`+tc.results+`}`)
					return
				}
				details.Add(1)
				if tc.want == "" || r.URL.Path != "/3/"+mediaType+"/"+tc.want {
					t.Error("metadata enrichment chose an unverified or wrong identity")
				}
				// A complete fixture avoids any HTML/artwork network fallback.
				_, _ = io.WriteString(w, `{"id":42,"title":"Verified fixture","name":"Verified fixture","networks":[{"name":"Fixture studio"}]}`)
			}))
			t.Cleanup(tmdb.Close)
			inst := openTestEmby(t, emby.URL, RegistryOptions{})
			if _, err := inst.(Configurable).CallAction(context.Background(), "set_tmdb_key", map[string]string{"value": "Bearer fixture-opaque-token", "tmdb_api_base": tmdb.URL + "/3"}); err != nil {
				t.Fatal(err)
			}
			detail, err := inst.Detail(context.Background(), "item")
			if err != nil {
				t.Fatal(err)
			}
			wantDetail := int32(0)
			if tc.want != "" {
				wantDetail = 1
			}
			if detail.Card.TMDBID != tc.want || searches.Load() != tc.wantSearch || details.Load() != wantDetail {
				t.Fatal("TMDB fallback did not enforce exact title/year and unique identity")
			}
		})
	}
}

func TestEmbyMetadataIdentity013NativeSurvivesTMDBFailure(t *testing.T) {
	t.Parallel()
	item := map[string]any{"Id": "movie", "Name": "Native movie", "Type": "Movie", "Overview": "Native plot", "ProviderIds": map[string]string{"Tmdb": "42", "Imdb": "tt1234567"}}
	emby := rexMetadataServer(t, map[string]map[string]any{"movie": item}, nil)
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "private-fixture-token", http.StatusUnauthorized)
	}))
	t.Cleanup(tmdb.Close)
	inst := openTestEmby(t, emby.URL, RegistryOptions{})
	if _, err := inst.(Configurable).CallAction(context.Background(), "set_tmdb_key", map[string]string{"value": "private-fixture-token", "tmdb_api_base": tmdb.URL}); err != nil {
		t.Fatal(err)
	}
	detail, err := inst.Detail(context.Background(), "movie")
	if err != nil || detail.Card.Title != "Native movie" || detail.Card.Description != "Native plot" || detail.Card.IMDBID != "tt1234567" {
		t.Fatal("optional TMDB failure invalidated native metadata")
	}
	if _, err := inst.(TMDBMetadataProvider).RequestTMDB(context.Background(), "/movie/42", nil); err == nil || err.Error() != "tmdb_http_401" {
		t.Fatal("ratings bridge lost the safe upstream failure category")
	}
}
