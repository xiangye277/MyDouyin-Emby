package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func nativeFacetFixture(id, kind string) map[string]any {
	item := map[string]any{
		"Id": id, "Name": "Native " + id, "Type": kind, "ProductionYear": 2025,
		"Genres": []string{"剧情", "冒险"}, "GenreItems": []map[string]string{{"Id": "genre-drama", "Name": "剧情"}},
		"People": []map[string]string{
			{"Id": "person-a", "Name": "本库演员", "Type": "Actor", "PrimaryImageTag": "portrait"},
			{"Id": "person-a", "Name": "本库演员", "Type": "Actor", "PrimaryImageTag": "portrait"},
			{"Name": "没有人物ID", "Type": "Actor"},
			{"Id": "person-editor", "Name": "剪辑人员", "Type": "Editor"},
		},
		"Studios": []map[string]string{{"Id": "studio-1", "Name": "真实公司"}},
	}
	if kind == "Series" {
		item["Studios"] = []map[string]string{{"Id": "series-studio", "Name": "剧集制作公司不是平台"}}
		item["Networks"] = []map[string]string{{"Id": "network-1", "Name": "明确播出网络", "PrimaryImageTag": "network-logo"}}
	}
	return item
}

func TestEmbyHomeFacetsNativeAssociationsBoundedAndScoped(t *testing.T) {
	t.Parallel()
	base, _ := newMockEmbyServer(t, "/emby")
	t.Cleanup(base.Close)
	var calls, forbidden atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/Views") {
			var libraries []map[string]string
			for i := range 6 {
				libraries = append(libraries, map[string]string{"Id": fmt.Sprint("facet-", i), "Name": "库", "CollectionType": "movies"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": libraries})
			return
		}
		q := r.URL.Query()
		if strings.HasSuffix(r.URL.Path, "/Items") && q.Get("IncludeItemTypes") == "Movie,Series" {
			calls.Add(1)
			if q.Get("Limit") != "24" || q.Get("StartIndex") != "0" || q.Get("SearchTerm") != "" || q.Get("PersonIds") != "" || q.Get("StudioIds") != "" ||
				q.Get("ParentId") == "facet-5" || !strings.Contains(q.Get("Fields"), "People") || !strings.Contains(q.Get("Fields"), "Studios") {
				t.Error("facet sample was unbounded, searched text, queried individual associations, or entered a disabled library")
			}
			library := q.Get("ParentId")
			items := []map[string]any{nativeFacetFixture(library+"-movie", "Movie"), nativeFacetFixture(library+"-series", "Series")}
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": items, "TotalRecordCount": 99})
			return
		}
		if strings.Contains(r.URL.Path, "/Persons") || strings.Contains(r.URL.Path, "/Studios") || strings.Contains(r.URL.Path, "/Images/") || strings.Contains(r.URL.Path, "PlaybackInfo") {
			forbidden.Add(1)
			http.NotFound(w, r)
			return
		}
		base.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	inst := openTestEmby(t, server.URL, RegistryOptions{})
	config := inst.(Configurable)
	if _, err := config.CallAction(context.Background(), "manage_libraries", map[string]string{"id": "facet-5", "enabled": "false"}); err != nil {
		t.Fatal(err)
	}
	provider := inst.(EmbyHomeFacetProvider)
	result, err := provider.EmbyHomeFacets(context.Background(), EmbyHomeFacetRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 4 || forbidden.Load() != 0 || !result.Partial || !result.HasMore || result.NextLibraryOffset != 4 || len(result.Movies) != 4 || len(result.Series) != 4 {
		t.Fatalf("bounded sample calls=%d result=%+v", calls.Load(), result)
	}
	facets := map[string]EmbyHomeFacet{}
	for _, facet := range result.Facets {
		facets[facet.Kind+":"+facet.ID] = facet
		if facet.Name == "没有人物ID" || facet.Name == "剪辑人员" || facet.Name == "剧集制作公司不是平台" {
			t.Fatalf("unverified person/network association admitted: %+v", facet)
		}
	}
	person, studio, network := facets["person:person-a"], facets["studio:studio-1"], facets["network:network-1"]
	if person.SampleCount != 8 || len(person.Cards) != 8 || !strings.Contains(person.ImageURL, "/Items/person-a/Images/Primary") ||
		studio.SampleCount != 4 || network.SampleCount != 4 || len(facets) != 5 {
		t.Fatalf("incorrect native associations person=%+v studio=%+v network=%+v", person, studio, network)
	}
	// Calls within this account/revision reuse memory, and mutating returned data
	// cannot modify the sample or another facet's card in a subsequent request.
	result.Movies[0].Title = "mutated"
	result.Facets[0].Cards[0].Title = "mutated"
	warm, err := provider.EmbyHomeFacets(context.Background(), EmbyHomeFacetRequest{Scope: result.Scope})
	if err != nil || calls.Load() != 4 || warm.Movies[0].Title == "mutated" {
		t.Fatal("warm native sample was fetched again or aliased caller data")
	}
	next, err := provider.EmbyHomeFacets(context.Background(), EmbyHomeFacetRequest{Scope: result.Scope, LibraryOffset: 4})
	if err != nil || calls.Load() != 5 || next.HasMore || next.NextLibraryOffset != 5 || len(next.Movies) != 1 || !next.Partial {
		t.Fatal("next enabled-library batch did not preserve its bounded cursor")
	}
	before := calls.Load()
	if _, err := provider.EmbyHomeFacets(context.Background(), EmbyHomeFacetRequest{Scope: "other-account"}); err == nil || calls.Load() != before {
		t.Fatal("wrong account scope reached the library")
	}
	if _, err := config.CallAction(context.Background(), "manage_libraries", map[string]string{"id": "facet-0", "enabled": "false"}); err != nil {
		t.Fatal(err)
	}
	changed, err := provider.EmbyHomeFacets(context.Background(), EmbyHomeFacetRequest{Scope: result.Scope})
	if err != nil || changed.LibraryRevision == result.LibraryRevision || changed.HasMore || calls.Load() != before+4 {
		t.Fatal("changed library revision reused stale scope samples")
	}
	for _, card := range changed.Movies {
		if strings.HasPrefix(card.ID, "facet-0-") {
			t.Fatal("disabled library survived in facet associations")
		}
	}
	// Same item IDs on another connection must not reuse this account's samples.
	other := httptest.NewServer(server.Config.Handler)
	t.Cleanup(other.Close)
	if _, err := config.CallAction(context.Background(), "test_and_save", map[string]string{
		"server_url": other.URL, "auth_mode": "password", "username": "alice", "password": "super_secret_pw_99!",
	}); err != nil {
		t.Fatal(err)
	}
	before = calls.Load()
	if _, err := provider.EmbyHomeFacets(context.Background(), EmbyHomeFacetRequest{Scope: result.Scope}); err == nil || calls.Load() != before {
		t.Fatal("retired connection scope queried the new account")
	}
	newAccount, err := provider.EmbyHomeFacets(context.Background(), EmbyHomeFacetRequest{})
	if err != nil || newAccount.Scope == result.Scope || calls.Load() != before+4 {
		t.Fatal("new connection reused the previous account's in-memory sample", err)
	}
}

func TestEmbyHomeFacetsReuseNativeHomeObservations(t *testing.T) {
	t.Parallel()
	base, _ := newMockEmbyServer(t, "/emby")
	t.Cleanup(base.Close)
	var latest, samples atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if strings.HasSuffix(r.URL.Path, "/Items/Latest") {
			latest.Add(1)
			if !strings.Contains(q.Get("Fields"), "Studios") {
				t.Error("native home did not request lightweight studio associations")
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{nativeFacetFixture(q.Get("ParentId")+"-movie", "Movie")})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/Items") && q.Get("IncludeItemTypes") == "Movie,Series" {
			samples.Add(1)
			http.Error(w, "facets must reuse the native page", http.StatusInternalServerError)
			return
		}
		base.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	inst := openTestEmby(t, server.URL, RegistryOptions{})
	basePage, err := inst.(StagedEnrichment).BaseHomeFeed(context.Background(), "")
	if err != nil || latest.Load() != 3 {
		t.Fatal("native base fixture did not load its known library rows", err)
	}
	result, err := inst.(EmbyHomeFacetProvider).EmbyHomeFacets(context.Background(), EmbyHomeFacetRequest{Scope: basePage.Enrichment.Scope})
	if err != nil || samples.Load() != 0 || len(result.Movies) != 3 || !result.Partial {
		t.Fatalf("home observation reused incorrectly: samples=%d movies=%d err=%v", samples.Load(), len(result.Movies), err)
	}
}

func TestEmbyHomeFacetsEmptyAndPartialFailuresDoNotInventData(t *testing.T) {
	t.Parallel()
	base, _ := newMockEmbyServer(t, "/emby")
	t.Cleanup(base.Close)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/Items") && r.URL.Query().Get("IncludeItemTypes") == "Movie,Series" {
			if r.URL.Query().Get("ParentId") == "lib_movies" {
				http.Error(w, "private-server-error", http.StatusServiceUnavailable)
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{"Items": []any{}, "TotalRecordCount": 0})
			}
			return
		}
		base.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	inst := openTestEmby(t, server.URL, RegistryOptions{})
	result, err := inst.(EmbyHomeFacetProvider).EmbyHomeFacets(context.Background(), EmbyHomeFacetRequest{})
	if err != nil || !result.Partial || len(result.Facets)+len(result.Movies)+len(result.Series) != 0 {
		t.Fatal("partial native failure became fabricated facets or lost its partial state", err)
	}
}

func TestEmbyHomeFacetsOptionalBoundsAndAssociationIntegrity(t *testing.T) {
	t.Parallel()
	for _, req := range []EmbyHomeFacetRequest{{Scope: " scope"}, {LibraryOffset: -1}, {LibraryOffset: 100001}, {Scope: strings.Repeat("s", 257)}} {
		if validHomeFacetRequest(req) {
			t.Fatal("invalid facet request accepted")
		}
	}
	for _, id := range []string{"", "rex-external:42", "https://fixture.invalid/item", " a", "a\n"} {
		if validHomeFacetCard(CatalogCard{ID: id, ContentKind: "movie"}) {
			t.Fatal("invalid native facet card accepted")
		}
	}
	dir := t.TempDir()
	writeDevPluginFiles(t, dir, `{"id":"facet-fixture","name":"Fixture","entry":"plugin.ts"}`, `
export function homeFeed() { return {sections: []}; }
export function embyHomeFacets(req) {
  const native = {id:"native", title:"Native", content_kind:"movie"};
  return {scope:"scope", library_revision:"revision", movies:[native], series:[],
    next_library_offset:req.library_offset, has_more:false, partial:false,
    facets:[{kind:"person", id:"person", name:"Person", sample_count:1,
      cards:[{...native, id:req.library_offset === 1 ? "not-in-sample" : "native", title:"Injected"}]}]};
}`)
	inst, err := LoadDir(dir, RuntimeConfig{ProfileDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inst.Close() })
	provider := inst.(EmbyHomeFacetProvider)
	result, err := provider.EmbyHomeFacets(context.Background(), EmbyHomeFacetRequest{})
	if err != nil || result.Facets[0].Cards[0].Title != "Native" {
		t.Fatal("association could override its native sample card", err)
	}
	if _, err := provider.EmbyHomeFacets(context.Background(), EmbyHomeFacetRequest{Scope: "unknown-card"}); !errors.Is(err, errInvalidHomeFacets) {
		t.Fatal("mismatched result scope was accepted", err)
	}
	if _, err := provider.EmbyHomeFacets(context.Background(), EmbyHomeFacetRequest{LibraryOffset: 1}); !errors.Is(err, errInvalidHomeFacets) {
		t.Fatal("association injected a card outside the native sample", err)
	}
	plainDir := t.TempDir()
	writeDevPluginFiles(t, plainDir, `{"id":"plain-facet","name":"Plain","entry":"plugin.ts"}`, `export function homeFeed(){return {sections:[]}}`)
	plain, err := LoadDir(plainDir, RuntimeConfig{ProfileDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = plain.Close() })
	if _, err := plain.(EmbyHomeFacetProvider).EmbyHomeFacets(context.Background(), EmbyHomeFacetRequest{}); !errors.Is(err, ErrUnsupported) {
		t.Fatal("absent facet export did not remain optional", err)
	}
}
