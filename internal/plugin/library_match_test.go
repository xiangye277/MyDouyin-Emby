package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEmbyLibraryMatchUsesExactEnabledLibraryMetadata(t *testing.T) {
	base, _ := newMockEmbyServer(t, "/emby")
	defer base.Close()
	var lookups, forbidden atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/PlaybackInfo") || strings.Contains(r.URL.Path, "/Videos/") || strings.Contains(r.URL.Path, "/Images/") {
			forbidden.Add(1)
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		if strings.HasSuffix(r.URL.Path, "/Items") && q.Get("AnyProviderIdEquals") != "" {
			lookups.Add(1)
			if q.Get("SearchTerm") != "" || q.Get("Limit") != "100" || q.Get("StartIndex") != "0" || q.Get("ParentId") == "lib_anime" || !strings.Contains(q.Get("Fields"), "ProviderIds") {
				t.Error("identity lookup used title search, a disabled library, or unbounded native query")
			}
			items := []map[string]any{}
			if q.Get("ParentId") == "lib_movies" && q.Get("IncludeItemTypes") == "Movie" {
				items = append(items,
					map[string]any{"Id": "native-movie", "Name": "Native movie title", "Type": "Movie", "ProviderIds": map[string]string{"TMDB": "00042", "IMDB": "tt1234567"}},
					map[string]any{"Id": "conflicting-movie", "Name": "Conflict", "Type": "Movie", "ProviderIds": map[string]string{"Tmdb": "43", "Imdb": "tt7654321"}},
					map[string]any{"Id": "wrong-kind", "Name": "Wrong kind", "Type": "Series", "ProviderIds": map[string]string{"Tmdb": "42"}})
			}
			if q.Get("ParentId") == "lib_series" && q.Get("IncludeItemTypes") == "Series" {
				items = append(items, map[string]any{"Id": "native-series", "Name": "Native series title", "Type": "Series", "ProviderIds": map[string]string{"Tmdb": "42"}})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": items, "TotalRecordCount": len(items)})
			return
		}
		base.Config.Handler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	inst := openTestEmby(t, srv.URL, RegistryOptions{})
	config := inst.(Configurable)
	if _, err := config.CallAction(context.Background(), "toggle_library", map[string]string{"id": "lib_anime", "enabled": "false"}); err != nil {
		t.Fatal(err)
	}
	matcher := inst.(LibraryIdentityMatcher)
	req := LibraryMatchRequest{Refs: []LibraryIdentityRef{
		{Key: "movie", Kind: "movie", TMDBID: "42"},
		{Key: "series", Kind: "tv", TMDBID: "42"},
		{Key: "conflict", Kind: "movie", TMDBID: "43", IMDBID: "tt1234567"},
	}}
	result, err := matcher.MatchLibraryItems(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if result.Scope == "" || result.LibraryRevision == "" || result.Partial || len(result.Matches) != 3 ||
		result.Matches[0].Status != "exact" || result.Matches[0].Cards[0].ID != "native-movie" ||
		result.Matches[1].Status != "exact" || result.Matches[1].Cards[0].ID != "native-series" || result.Matches[2].Status != "conflict" {
		t.Fatal("native identity lookup conflated provider kinds or failed to reject conflicts")
	}
	if lookups.Load() != 4 || forbidden.Load() != 0 {
		t.Fatalf("native metadata calls=%d forbidden=%d", lookups.Load(), forbidden.Load())
	}
	if card := result.Matches[0].Cards[0]; card.TMDBID != "42" || card.IMDBID != "tt1234567" {
		t.Fatal("case-insensitive provider proof was lost while projecting the native card")
	}
	if inst.(*scriptInstance).cached("connection:"+result.Scope+":item:native-movie", nil) != "" {
		t.Fatal("library match populated the unrelated shared item-summary cache")
	}
	req.Scope = result.Scope
	if _, err := matcher.MatchLibraryItems(context.Background(), req); err != nil || lookups.Load() != 4 {
		t.Fatal("same-identity short-lived matcher cache missed")
	}
	if _, err := config.CallAction(context.Background(), "toggle_library", map[string]string{"id": "lib_movies", "enabled": "false"}); err != nil {
		t.Fatal(err)
	}
	next, err := matcher.MatchLibraryItems(context.Background(), req)
	if err != nil || next.LibraryRevision == result.LibraryRevision || next.Matches[0].Status != "unmatched" || len(next.Matches[0].Cards) != 0 || next.Matches[1].Status != "exact" {
		t.Fatal("enabled-library change reused stale native match results")
	}
	before := lookups.Load()
	req.Scope = "another-account-scope"
	if _, err := matcher.MatchLibraryItems(context.Background(), req); err == nil || lookups.Load() != before {
		t.Fatal("wrong connection scope reached native library lookup")
	}
}

func TestLibraryMatchRequestRejectsAmbiguousIdentities(t *testing.T) {
	valid := LibraryMatchRequest{Refs: []LibraryIdentityRef{{Key: "one", Kind: "movie", IMDBID: "tt1234567"}}}
	if !validLibraryMatchRequest(valid) {
		t.Fatal("valid observed IMDb reference was rejected")
	}
	for _, id := range []string{"tt0000000", "tt12345", "tt12345678901", "42", "https://private.invalid"} {
		req := LibraryMatchRequest{Refs: []LibraryIdentityRef{{Key: "one", Kind: "movie", IMDBID: id}}}
		if validLibraryMatchRequest(req) {
			t.Fatal("invalid IMDb reference was accepted")
		}
	}
	for _, req := range []LibraryMatchRequest{
		{},
		{Refs: []LibraryIdentityRef{{Key: "one", Kind: "person", TMDBID: "42"}}},
		{Refs: []LibraryIdentityRef{{Key: "one", Kind: "movie", TMDBID: "0"}}},
		{Refs: []LibraryIdentityRef{{Key: "one", Kind: "movie", TMDBID: "42"}, {Key: "one", Kind: "tv", TMDBID: "42"}}},
	} {
		if validLibraryMatchRequest(req) {
			t.Fatal("ambiguous identity request was accepted")
		}
	}
}
