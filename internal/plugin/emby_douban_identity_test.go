package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEmbyDoubanIdentityMatchesOnlyEnabledNativeMovies(t *testing.T) {
	t.Parallel()
	base, _ := newMockEmbyServer(t, "/emby")
	t.Cleanup(base.Close)
	var lookups, forbidden atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if strings.HasSuffix(r.URL.Path, "/Items") && q.Get("AnyProviderIdEquals") != "" {
			lookups.Add(1)
			if q.Get("ParentId") != "lib_movies" || q.Get("IncludeItemTypes") != "Movie" || q.Get("SearchTerm") != "" || q.Get("Limit") != "100" ||
				!strings.Contains(q.Get("AnyProviderIdEquals"), "douban.1292052") || !strings.Contains(q.Get("Fields"), "ProviderIds") {
				t.Error("Douban identity escaped enabled native movie metadata or became a title search")
			}
			items := []map[string]any{
				{"Id": "native-douban", "Type": "Movie", "Name": "原生电影", "ProviderIds": map[string]string{"DOUBAN": "0001292052"}},
				{"Id": "native-all-ids", "Type": "Movie", "Name": "三个ID一致", "ProviderIds": map[string]string{"Tmdb": "42", "Imdb": "tt1234567", "dOuBaN": "101"}},
				{"Id": "bad-douban", "Type": "Movie", "Name": "豆瓣ID冲突", "ProviderIds": map[string]string{"Tmdb": "43", "Douban": "999"}},
				{"Id": "bad-tmdb", "Type": "Movie", "Name": "TMDB冲突", "ProviderIds": map[string]string{"Tmdb": "777", "Douban": "103"}},
				{"Id": "bad-alias", "Type": "Movie", "Name": "大小写别名冲突", "ProviderIds": map[string]string{"Tmdb": "45", "Douban": "104", "DOUBAN": "999"}},
				{"Id": "bad-zero", "Type": "Movie", "Name": "无效豆瓣ID", "ProviderIds": map[string]string{"Tmdb": "46", "Douban": "0"}},
				{"Id": "wrong-kind", "Type": "Series", "Name": "同豆瓣ID剧集", "ProviderIds": map[string]string{"Douban": "1292052"}},
				{"Id": "unrelated-title", "Type": "Movie", "Name": "仅标题相同不能匹配", "ProviderIds": map[string]string{"Douban": "9999"}},
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": items, "TotalRecordCount": len(items)})
			return
		}
		if strings.Contains(r.URL.Path, "PlaybackInfo") || strings.Contains(r.URL.Path, "/Videos/") || strings.Contains(r.URL.Path, "/Images/") {
			forbidden.Add(1)
			http.NotFound(w, r)
			return
		}
		base.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	inst := openTestEmby(t, server.URL, RegistryOptions{})
	config := inst.(Configurable)
	for _, id := range []string{"lib_anime", "lib_series"} {
		if _, err := config.CallAction(context.Background(), "manage_libraries", map[string]string{"id": id, "enabled": "false"}); err != nil {
			t.Fatal(err)
		}
	}
	matcher := inst.(LibraryIdentityMatcher)
	req := LibraryMatchRequest{Refs: []LibraryIdentityRef{
		{Key: "douban-only", Kind: "movie", DoubanID: "1292052"},
		{Key: "all-ids", Kind: "movie", DoubanID: "101", TMDBID: "42", IMDBID: "tt1234567"},
		{Key: "douban-conflict", Kind: "movie", DoubanID: "102", TMDBID: "43"},
		{Key: "tmdb-conflict", Kind: "movie", DoubanID: "103", TMDBID: "44"},
		{Key: "alias-conflict", Kind: "movie", DoubanID: "104", TMDBID: "45"},
		{Key: "zero-conflict", Kind: "movie", DoubanID: "105", TMDBID: "46"},
		{Key: "absent", Kind: "movie", DoubanID: "106"},
	}}
	result, err := matcher.MatchLibraryItems(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if result.Partial || len(result.Matches) != len(req.Refs) || lookups.Load() != 1 || forbidden.Load() != 0 {
		t.Fatalf("unexpected native lookup budget calls=%d forbidden=%d", lookups.Load(), forbidden.Load())
	}
	for i, status := range []string{"exact", "exact", "conflict", "conflict", "conflict", "conflict", "unmatched"} {
		if result.Matches[i].Status != status {
			t.Fatalf("%s status=%s want=%s", req.Refs[i].Key, result.Matches[i].Status, status)
		}
	}
	card := result.Matches[0].Cards[0]
	if card.ID != "native-douban" || card.DoubanID != "1292052" || card.ContentKind != "movie" || card.Title != "原生电影" {
		t.Fatal("exact native movie identity was not preserved or normalized")
	}
	req.Scope = result.Scope
	if _, err := matcher.MatchLibraryItems(context.Background(), req); err != nil || lookups.Load() != 1 {
		t.Fatal("in-memory exact-result cache missed", err)
	}
	for _, bad := range []LibraryMatchRequest{
		{Scope: "another-account", Refs: req.Refs},
		{Refs: []LibraryIdentityRef{{Key: "tv", Kind: "tv", DoubanID: "1292052"}}},
		{Refs: []LibraryIdentityRef{{Key: "zero", Kind: "movie", DoubanID: "0"}}},
	} {
		if _, err := matcher.MatchLibraryItems(context.Background(), bad); err == nil || lookups.Load() != 1 {
			t.Fatal("invalid or cross-account identity made a native request")
		}
	}
	if _, err := config.CallAction(context.Background(), "manage_libraries", map[string]string{"id": "lib_movies", "enabled": "false"}); err != nil {
		t.Fatal(err)
	}
	empty, err := matcher.MatchLibraryItems(context.Background(), req)
	if err != nil || empty.LibraryRevision == result.LibraryRevision || lookups.Load() != 1 {
		t.Fatal("disabled library was queried or reused cached private cards", err)
	}
	for _, match := range empty.Matches {
		if match.Status != "unmatched" || len(match.Cards) != 0 {
			t.Fatal("disabled library card escaped the matcher")
		}
	}
}

func TestEmbyDoubanIdentityCardMappingAndClone(t *testing.T) {
	t.Parallel()
	base, _ := newMockEmbyServer(t, "/emby")
	t.Cleanup(base.Close)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/Items") && r.URL.Query().Get("ParentId") == "lib_movies" {
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]any{
				{"Id": "movie", "Name": "Movie", "Type": "Movie", "ProviderIds": map[string]string{"dOuBaN": "00123"}},
				{"Id": "series", "Name": "Series", "Type": "Series", "ProviderIds": map[string]string{"Douban": "123"}},
				{"Id": "zero", "Name": "Zero", "Type": "Movie", "ProviderIds": map[string]string{"Douban": "0"}},
				{"Id": "url", "Name": "URL", "Type": "Movie", "ProviderIds": map[string]string{"Douban": "https://movie.douban.com/subject/123/"}},
				{"Id": "alias", "Name": "Alias", "Type": "Movie", "ProviderIds": map[string]string{"Douban": "123", "DOUBAN": "456"}},
			}, "TotalRecordCount": 5})
			return
		}
		base.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	inst := openTestEmby(t, server.URL, RegistryOptions{})
	page, err := inst.BrowseCatalog(context.Background(), BrowseQuery{Kind: "lib:lib_movies", Page: 1, Limit: 24})
	if err != nil || len(page.Cards) != 5 {
		t.Fatal("native card mapping fixture failed", err)
	}
	for i, card := range page.Cards {
		want := ""
		if i == 0 {
			want = "123"
		}
		if card.DoubanID != want || cloneCatalogCard(card).DoubanID != want {
			t.Fatalf("card %s propagated invalid movie identity: %q", card.ID, card.DoubanID)
		}
	}
	encoded, err := json.Marshal(cloneCatalogCard(page.Cards[0]))
	if err != nil || !strings.Contains(string(encoded), `"douban_id":"123"`) {
		t.Fatal("clone/DTO did not preserve the public douban_id field")
	}
}

func TestEmbyDoubanIdentityRejectsMalformedRequestsAndResponses(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"0", "000", "00123", "-12", "+12", "12.0", "1e5", " 123", "123 ", "１２３", strings.Repeat("1", 20), "https://movie.douban.com/subject/123/"} {
		if validLibraryMatchRequest(LibraryMatchRequest{Refs: []LibraryIdentityRef{{Key: "movie", Kind: "movie", DoubanID: id}}}) {
			t.Fatalf("malformed Douban request accepted: %q", id)
		}
	}
	if !validLibraryMatchRequest(LibraryMatchRequest{Refs: []LibraryIdentityRef{{Key: "movie", Kind: "movie", DoubanID: "123"}}}) ||
		validLibraryMatchRequest(LibraryMatchRequest{Refs: []LibraryIdentityRef{{Key: "tv", Kind: "tv", DoubanID: "123", TMDBID: "42"}}}) {
		t.Fatal("Douban request must be a positive movie identity only")
	}
	dir := t.TempDir()
	writeDevPluginFiles(t, dir, `{"id":"douban-boundary","name":"Boundary","entry":"plugin.ts"}`, `
export function matchLibraryItems(req) {
  return {scope:"fixture", library_revision:"enabled", partial:false, matches:req.refs.map(ref => ({key:ref.key,status:"exact",
    cards:[{id:"native", title:"Native", content_kind:"movie", tmdb_id:"42", douban_id:ref.key === "zero" ? "0" : ref.key === "conflict" ? "456" : "000123"}]}))};
}`)
	inst, err := LoadDir(dir, RuntimeConfig{ProfileDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inst.Close() })
	matcher := inst.(LibraryIdentityMatcher)
	for _, key := range []string{"zero", "conflict"} {
		if _, err := matcher.MatchLibraryItems(context.Background(), LibraryMatchRequest{Refs: []LibraryIdentityRef{{Key: key, Kind: "movie", TMDBID: "42", DoubanID: "123"}}}); !errors.Is(err, errInvalidLibraryMatch) {
			t.Fatal("Go boundary trusted an invalid/conflicting Douban identity", err)
		}
	}
	result, err := matcher.MatchLibraryItems(context.Background(), LibraryMatchRequest{Refs: []LibraryIdentityRef{{Key: "valid", Kind: "movie", DoubanID: "123"}}})
	if err != nil || result.Matches[0].Cards[0].DoubanID != "123" {
		t.Fatal("Go boundary did not normalize valid native Douban identity", err)
	}
}
