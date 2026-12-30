package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// All metadata and authentication in these tests comes from local fixtures.
// openTestEmby installs into t.TempDir; no installed profile or media is used.
func rexMetadataServer(t *testing.T, items map[string]map[string]any, latest []map[string]any) *httptest.Server {
	t.Helper()
	mock, _ := newMockEmbyServer(t, "/emby")
	t.Cleanup(mock.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const detailPrefix = "/emby/Users/u_admin_01/Items/"
		if latest != nil && strings.HasSuffix(r.URL.Path, "/Items/Latest") {
			_ = json.NewEncoder(w).Encode(latest)
			return
		}
		if strings.HasPrefix(r.URL.Path, detailPrefix) {
			if item, ok := items[strings.TrimPrefix(r.URL.Path, detailPrefix)]; ok {
				if r.Header.Get("X-Emby-Token") == "" {
					t.Error("metadata request omitted mock authentication")
				}
				_ = json.NewEncoder(w).Encode(item)
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/emby/Items/") && strings.HasSuffix(r.URL.Path, "/Similar") {
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]any{
				{"Id": "related", "Name": "Related fixture", "Type": "Movie", "ImageTags": map[string]string{"Primary": "related-p", "Logo": "related-logo"}},
			}})
			return
		}
		mock.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func assertRexImageURL(t *testing.T, raw, origin, path, tag, width, format string) {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil || u.Scheme+"://"+u.Host != origin || u.Path != path ||
		u.Query().Get("tag") != tag || u.Query().Get("maxWidth") != width ||
		u.Query().Get("format") != format || u.Query().Get("api_key") == "" {
		// URLs include the mock token; don't print them even on failure.
		t.Fatalf("incorrect authenticated artwork URL for expected path %s", path)
	}
}

func TestEmbyRexDetailCloneAndJSON(t *testing.T) {
	t.Parallel()
	in := WorkDetail{
		Card:         CatalogCard{ID: "one", TitleLogoURL: "logo.png", TMDBID: "999", SeriesTMDBID: "42"},
		People:       []WorkPerson{{ID: "p1", Name: "A", Type: "Actor", Role: "Lead", ImageURL: "person.png"}},
		Backdrops:    []GalleryImage{{URL: "backdrop.png", Width: 1920, Height: 1080}},
		PremiereDate: "2024-02-28T00:00:00Z", OfficialRating: "PG-13",
		Related: []CatalogCard{{ID: "related", Genres: []string{"Drama"}}},
	}
	got := cloneWorkDetail(in)
	if !reflect.DeepEqual(got, in) {
		t.Fatal("cloned detail lost source metadata")
	}
	in.People[0].Name = "changed"
	in.Backdrops[0].URL = "changed"
	in.Related[0].Genres[0] = "changed"
	if got.People[0].Name != "A" || got.Backdrops[0].URL != "backdrop.png" || got.Related[0].Genres[0] != "Drama" {
		t.Fatal("cloned detail aliases its source slices")
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var decoded WorkDetail
	if err := json.Unmarshal(raw, &decoded); err != nil || !reflect.DeepEqual(got, decoded) {
		t.Fatal("detail metadata did not survive JSON round trip")
	}
	for _, key := range []string{`"people"`, `"image_url"`, `"backdrops"`, `"premiere_date"`, `"official_rating"`, `"title_logo_url"`, `"series_tmdb_id"`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("JSON omitted %s", key)
		}
	}
	if len(got.Images) != 0 {
		t.Fatal("background artwork must not become gallery content")
	}
}

func TestEmbyRexEpisodeExplicitSeriesTMDBIdentity(t *testing.T) {
	for _, tc := range []struct{ name, parentTMDB, want string }{
		{"known-parent", "42", "42"},
		{"missing-parent-id", "", ""},
		{"invalid-parent-id", "-42", ""},
		{"mismatched-parent", "42", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			episode := map[string]any{"Id": "ep", "Name": "Episode fixture", "Type": "Episode", "SeriesId": "series",
				"ParentIndexNumber": 2, "IndexNumber": 3, "ProviderIds": map[string]string{"Tmdb": "999"}}
			series := map[string]any{"Id": "series", "Name": "Series fixture", "Type": "Series", "ProviderIds": map[string]string{"Tmdb": tc.parentTMDB}}
			if tc.name == "mismatched-parent" {
				series["Id"] = "different-series"
			}
			base := rexMetadataServer(t, map[string]map[string]any{"ep": episode, "series": series}, nil)
			var episodeRequests, parentRequests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/emby/Users/u_admin_01/Items/ep":
					episodeRequests.Add(1)
				case "/emby/Users/u_admin_01/Items/series":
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
			if initial.Detail.Card.SeriesTMDBID != "" || initial.Detail.Card.TMDBID != "999" || parentRequests.Load() != 0 {
				t.Fatal("base detail invented a parent identity or added a parent request")
			}
			detail, err := staged.EnrichDetail(context.Background(), initial.Enrichment)
			if err != nil {
				t.Fatal(err)
			}
			if detail.Card.TMDBID != "999" || detail.Card.SeriesTMDBID != tc.want || detail.Card.WorkID != "series" {
				t.Fatal("episode and parent series TMDB identities were conflated")
			}
			if parentRequests.Load() != 1 || episodeRequests.Load() != 1 {
				t.Fatalf("bridge added metadata requests: episode=%d parent=%d", episodeRequests.Load(), parentRequests.Load())
			}
		})
	}
}

func TestEmbyRexChildEnrichmentUsesOnlyVerifiedParent(t *testing.T) {
	for _, tc := range []struct {
		name, kind, childTMDB string
		parent, cached        bool
		wantParent, wantTMDB  int32
	}{
		{"episode", "Episode", "999", true, false, 1, 1},
		{"episode-no-own-id", "Episode", "", true, false, 1, 1},
		{"episode-no-parent", "Episode", "999", false, false, 0, 0},
		{"episode-wrong-parent", "Episode", "999", true, false, 1, 0},
		{"season-no-cached-parent", "Season", "999", true, false, 0, 0},
		{"season-cached-parent", "Season", "999", true, true, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := map[string]any{"Id": "child", "Name": "Native child title", "Type": tc.kind,
				"Overview": "Native child plot", "ProviderIds": map[string]string{"Tmdb": tc.childTMDB}}
			if tc.parent {
				item["SeriesId"] = "series"
			}
			parent := map[string]any{"Id": "series", "Name": "Native parent title", "Type": "Series", "ProviderIds": map[string]string{"Tmdb": "42"}}
			if tc.name == "episode-wrong-parent" {
				parent["Id"] = "other-series"
			}
			base := rexMetadataServer(t, map[string]map[string]any{"child": item, "series": parent}, nil)
			var parentCalls, metadataCalls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/emby/Users/u_admin_01/Items/series" {
					parentCalls.Add(1)
				}
				base.Config.Handler.ServeHTTP(w, r)
			}))
			t.Cleanup(srv.Close)
			tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				metadataCalls.Add(1)
				if r.URL.Path != "/3/tv/42" {
					t.Error("child metadata used an episode/season id or title instead of the verified parent")
				}
				// Even a wrong route receives complete mock data so this regression
				// never falls back to an external HTML or artwork request.
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": 42, "name": "TMDB parent title", "original_name": "Parent original title", "overview": "Parent plot",
					"images":   map[string]any{"logos": []map[string]string{{"file_path": "/parent-logo.png", "iso_639_1": "en"}}},
					"networks": []map[string]string{{"name": "Parent network", "logo_path": "/parent-network.png"}},
				})
			}))
			t.Cleanup(tmdb.Close)
			inst := openTestEmby(t, srv.URL, RegistryOptions{})
			if _, err := inst.(Configurable).CallAction(context.Background(), "set_tmdb_key", map[string]string{
				"value": "fixture-only-key", "tmdb_api_base": tmdb.URL,
			}); err != nil {
				t.Fatal(err)
			}
			staged := inst.(StagedEnrichment)
			if tc.cached {
				if _, err := staged.BaseDetail(context.Background(), "series"); err != nil {
					t.Fatal(err)
				}
				parentCalls.Store(0)
			}
			baseDetail, err := staged.BaseDetail(context.Background(), "child")
			if err != nil {
				t.Fatal(err)
			}
			detail, err := staged.EnrichDetail(context.Background(), baseDetail.Enrichment)
			if err != nil {
				t.Fatal(err)
			}
			if detail.Card.TMDBID != tc.childTMDB || detail.Card.Title != baseDetail.Detail.Card.Title ||
				detail.Card.TMDBTitle != "" || detail.Card.EnglishTitle != "" || detail.Card.Description != "Native child plot" {
				t.Fatal("parent enrichment overwrote the child's native identity/title/plot")
			}
			if parentCalls.Load() != tc.wantParent || metadataCalls.Load() != tc.wantTMDB {
				t.Fatalf("wrong source/request count: parent=%d metadata=%d", parentCalls.Load(), metadataCalls.Load())
			}
			if tc.wantTMDB > 0 {
				if detail.Card.SeriesTMDBID != "42" || detail.Card.TitleLogoURL != "https://image.tmdb.org/t/p/original/parent-logo.png" || len(detail.Card.Platforms) == 0 {
					t.Fatal("verified parent identity/artwork/platform fallback was lost")
				}
			} else if detail.Card.SeriesTMDBID != "" || detail.Card.TitleLogoURL != "" || len(detail.Card.Platforms) != 0 {
				t.Fatal("missing/unverified parent produced invented enrichment")
			}
		})
	}
}

func TestEmbyRexNativeLogoAndDetailMetadata(t *testing.T) {
	t.Parallel()
	const id = "feature /?+#"
	item := map[string]any{
		"Id": id, "Name": "作品", "OriginalTitle": "Original work", "Type": "Movie",
		"Overview": "真实简介", "ProductionYear": 2024, "ProductionLocations": []string{"Canada"},
		"PremiereDate": "2024-02-28T00:00:00Z", "OfficialRating": "PG-13",
		"RunTimeTicks": int64(7200 * 10_000_000), "Genres": []string{"Drama"},
		"ImageTags":        map[string]string{"Logo": "own-logo", "Primary": "poster"},
		"ParentLogoItemId": "parent", "ParentLogoImageTag": "parent-logo",
		"BackdropImageTags":    []string{"first", "", "third"},
		"ParentBackdropItemId": "parent", "ParentBackdropImageTags": []string{"parent-backdrop"},
		"People": []map[string]any{
			{"Id": "person /?+#", "Name": " 同名演员 ", "Type": "Actor", "Role": "Hero", "PrimaryImageTag": "person-photo"},
			{"Id": "person /?+#", "Name": " 同名演员 ", "Type": "Actor", "Role": "Hero", "PrimaryImageTag": "person-photo"},
			{"Id": "person-2", "Name": "同名演员", "Type": "Actor", "Role": "Guest"},
			{"Id": "writer", "Name": "编剧", "Type": "Writer", "Role": "Screenplay"},
			{"Name": "无人物ID", "Type": "Director", "PrimaryImageTag": "no-id"},
			{"Id": "blank", "Name": " "},
		},
		"MediaStreams": []map[string]any{{"Index": 0, "Type": "Video", "Codec": "hevc", "Width": 3840, "Height": 2160}},
	}
	srv := rexMetadataServer(t, map[string]map[string]any{id: item}, nil)
	inst := openTestEmby(t, srv.URL, RegistryOptions{})
	d, err := inst.Detail(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	assertRexImageURL(t, d.Card.TitleLogoURL, srv.URL, "/emby/Items/"+id+"/Images/Logo", "own-logo", "800", "png")
	if d.Card.OriginalTitle != "Original work" || d.Description != "真实简介" || d.Card.DurationSec != 7200 ||
		d.Card.Area != "Canada" || d.Card.Year != 2024 || !slices.Equal(d.Card.Genres, []string{"Drama"}) {
		t.Fatal("native item metadata was not retained")
	}
	if d.PremiereDate != "2024-02-28T00:00:00Z" || d.OfficialRating != "PG-13" {
		t.Fatal("detail omitted source premiere date or rating classification")
	}
	if len(d.People) != 4 || d.People[0].Name != "同名演员" || d.People[0].Role != "Hero" ||
		d.People[1].ID != "person-2" || d.People[1].Role != "Guest" || d.People[2].Type != "Writer" {
		t.Fatal("people lost source identity, credit type, role, or deduplication")
	}
	assertRexImageURL(t, d.People[0].ImageURL, srv.URL, "/emby/Items/person /?+#/Images/Primary", "person-photo", "300", "")
	if d.People[1].ImageURL != "" || d.People[3].ImageURL != "" {
		t.Fatal("missing person identity or image tag must not produce a photo URL")
	}
	var sameNameTags []string
	for _, tag := range d.Tags {
		if tag.Label == "编剧" && tag.Namespace == "actor" {
			t.Fatal("writer was mislabeled as an actor")
		}
		if tag.Label == "同名演员" {
			sameNameTags = append(sameNameTags, tag.Param)
		}
	}
	if !slices.Equal(sameNameTags, []string{"person:person /?+#", "person:person-2"}) {
		t.Fatal("person tags merged distinct people with the same name")
	}
	if len(d.Backdrops) != 2 || len(d.Images) != 0 {
		t.Fatal("detail artwork must remain separate from gallery content")
	}
	assertRexImageURL(t, d.Backdrops[0].URL, srv.URL, "/emby/Items/"+id+"/Images/Backdrop/0", "first", "1280", "")
	assertRexImageURL(t, d.Backdrops[1].URL, srv.URL, "/emby/Items/"+id+"/Images/Backdrop/2", "third", "1280", "")
	if len(d.Related) != 1 || d.Related[0].ID != "related" || len(d.Variants) != 1 {
		t.Fatal("related works must be mapped without removing existing variants")
	}
	assertRexImageURL(t, d.Related[0].TitleLogoURL, srv.URL, "/emby/Items/related/Images/Logo", "related-logo", "800", "png")
}

func TestEmbyRexArtworkFallbackAndMissingMetadata(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, parentID, parentTag string
		wantParent                bool
	}{
		{"parent", "parent /?+#", "parent-logo", true},
		{"missing tag", "parent", "", false},
		{"missing identity", "", "parent-logo", false},
		{"missing all", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			item := map[string]any{
				"Id": "sparse", "Name": "Sparse", "Type": "Movie",
				"ImageTags":        map[string]string{"Logo": " ", "Primary": "poster"},
				"ParentLogoItemId": tc.parentID, "ParentLogoImageTag": tc.parentTag,
				"ParentBackdropItemId": tc.parentID,
			}
			if tc.wantParent {
				item["ParentBackdropImageTags"] = []string{"parent-backdrop", "second-backdrop"}
			}
			srv := rexMetadataServer(t, map[string]map[string]any{"sparse": item}, nil)
			inst := openTestEmby(t, srv.URL, RegistryOptions{})
			d, err := inst.Detail(context.Background(), "sparse")
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantParent {
				assertRexImageURL(t, d.Card.TitleLogoURL, srv.URL, "/emby/Items/"+tc.parentID+"/Images/Logo", tc.parentTag, "800", "png")
				if len(d.Backdrops) != 2 {
					t.Fatal("explicit parent artwork was not mapped")
				}
				assertRexImageURL(t, d.Backdrops[1].URL, srv.URL, "/emby/Items/"+tc.parentID+"/Images/Backdrop/1", "second-backdrop", "1280", "")
			} else if d.Card.TitleLogoURL != "" || len(d.Backdrops) != 0 {
				t.Fatal("missing artwork must not invent URLs or use a poster as a title logo")
			}
			if len(d.People) != 0 || d.PremiereDate != "" || d.OfficialRating != "" || len(d.Images) != 0 || len(d.Card.Platforms) != 0 || d.Card.TMDBRating != "" {
				t.Fatal("sparse source must not invent detail metadata")
			}
		})
	}
}

func TestEmbyRexHeroUsesFullNativeMetadataWithoutTMDB(t *testing.T) {
	t.Parallel()
	latest := []map[string]any{{"Id": "hero", "Name": "List title", "Type": "Movie", "BackdropImageTags": []string{"list-backdrop"}}}
	full := map[string]any{
		"Id": "hero", "Name": "Full title", "Type": "Movie", "OriginalTitle": "Original title",
		"Overview": "Full overview", "ProviderIds": map[string]string{"Tmdb": "42"},
		"ProductionYear": 2025, "Genres": []string{"Drama"}, "ImageTags": map[string]string{"Logo": "full-logo"},
	}
	srv := rexMetadataServer(t, map[string]map[string]any{"hero": full}, latest)
	inst := openTestEmby(t, srv.URL, RegistryOptions{})
	home, err := inst.HomeFeed(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	var hero *CatalogCard
	for _, section := range home.Sections {
		if section.Type == "latest" && len(section.Cards) > 0 {
			card := section.Cards[0]
			hero = &card
			break
		}
	}
	if hero == nil {
		t.Fatal("missing hero fixture")
	}
	assertRexImageURL(t, hero.TitleLogoURL, srv.URL, "/emby/Items/hero/Images/Logo", "full-logo", "800", "png")
	if hero.Title != "Full title" || hero.OriginalTitle != "Original title" || hero.Description != "Full overview" ||
		hero.TMDBID != "42" || hero.Year != 2025 || !slices.Equal(hero.Genres, []string{"Drama"}) || hero.BackdropURL == "" {
		t.Fatal("hero must merge native full metadata before optional TMDB enrichment")
	}
}

func TestEmbyRexNativeLogoPrecedesTMDBFallback(t *testing.T) {
	t.Parallel()
	for _, native := range []bool{true, false} {
		t.Run(map[bool]string{true: "native", false: "fallback"}[native], func(t *testing.T) {
			t.Parallel()
			item := map[string]any{
				"Id": "hero", "Name": "Hero", "Type": "Movie", "ProviderIds": map[string]string{"Tmdb": "42"},
				"BackdropImageTags": []string{"backdrop"},
			}
			if native {
				item["ImageTags"] = map[string]string{"Logo": "native-logo"}
			}
			srv := rexMetadataServer(t, map[string]map[string]any{"hero": item}, []map[string]any{item})
			tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/3/movie/42" {
					t.Errorf("unexpected mock metadata path: %s", r.URL.Path)
					http.NotFound(w, r)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"title": "TMDB fixture", "images": map[string]any{"logos": []map[string]string{{"file_path": "/fixture-logo.png", "iso_639_1": "en"}}},
					// Avoid TMDB's HTML fallback; no external metadata is requested.
					"networks": []map[string]string{{"name": "Fixture network", "logo_path": "/fixture-network.png"}},
				})
			}))
			t.Cleanup(tmdb.Close)
			inst := openTestEmby(t, srv.URL, RegistryOptions{})
			if _, err := inst.(Configurable).CallAction(context.Background(), "set_tmdb_key", map[string]string{
				"value": "fixture-only-key", "tmdb_api_base": tmdb.URL,
			}); err != nil {
				t.Fatal(err)
			}
			d, err := inst.Detail(context.Background(), "hero")
			if err != nil {
				t.Fatal(err)
			}
			check := func(card CatalogCard) {
				t.Helper()
				if native {
					assertRexImageURL(t, card.TitleLogoURL, srv.URL, "/emby/Items/hero/Images/Logo", "native-logo", "800", "png")
				} else if card.TitleLogoURL != "https://image.tmdb.org/t/p/original/fixture-logo.png" {
					t.Fatal("missing native logo should accept the real enrichment result")
				}
			}
			check(d.Card)
			home, err := inst.HomeFeed(context.Background(), "")
			if err != nil {
				t.Fatal(err)
			}
			for _, section := range home.Sections {
				if section.Type == "latest" && len(section.Cards) > 0 {
					check(section.Cards[0])
					return
				}
			}
			t.Fatal("home omitted the fixture hero")
		})
	}
}
