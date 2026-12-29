package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"douyin/internal/plugin"
)

func TestEmbyRexPlaybackBackKeepsDetailAndResume(t *testing.T) {
	a := &app{}
	pl := &pluginPlayer{rexFromDetail: true, epIdx: 1, resume: 42 * time.Second}
	list := &pluginPage{kind: pluginPageSearch}
	detail := &pluginPage{kind: pluginPagePlayer, player: pl}
	p := &pluginApp{id: "emby", player: pl, stack: []*pluginPage{list, detail}}
	if !a.pluginPopFor(p) || p.top() != detail || p.player != pl || !pl.detailOnly {
		t.Fatal("first back must return to the same detail")
	}
	if pl.epIdx != 1 || pl.resume != 42*time.Second {
		t.Fatalf("back lost the selected episode or resume: %d at %v", pl.epIdx, pl.resume)
	}
	if !a.pluginPopFor(p) || p.top() != list || p.player != nil {
		t.Fatal("second back must return to the original list")
	}
}

func TestEmbyRexDirectPlaybackBackDoesNotInventDetail(t *testing.T) {
	a := &app{}
	pl := &pluginPlayer{}
	p := &pluginApp{id: "emby", player: pl, stack: []*pluginPage{{kind: pluginPagePlayer, player: pl}}}
	if !a.pluginPopFor(p) || p.top() != nil || p.player != nil {
		t.Fatal("direct playback must pop without inserting a detail page")
	}
}

func TestEmbyRexEscapeClosesEpisodeDrawerFirst(t *testing.T) {
	pl := &pluginPlayer{drawerOpen: true, rexFromDetail: true}
	page := &pluginPage{kind: pluginPagePlayer, player: pl}
	p := &pluginApp{id: "emby", player: pl, stack: []*pluginPage{page}}
	a := &app{mode: pluginMode("emby"), plugins: map[string]*pluginApp{"emby": p}}
	if !a.pluginEscape() || pl.drawerOpen || pl.detailOnly || p.top() != page {
		t.Fatal("first Escape should close only the episode drawer")
	}
	if !a.pluginEscape() || !pl.detailOnly || p.top() != page {
		t.Fatal("second Escape should return to detail")
	}
}

func TestClearEmbyCoverCacheIsScoped(t *testing.T) {
	root := t.TempDir()
	mustWrite := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	embyCover := filepath.Join(root, "plugin-covers", "emby", "a.img")
	otherCover := filepath.Join(root, "plugin-covers", "other", "b.img")
	download := filepath.Join(root, "downloads", "movie.mkv")
	mustWrite(embyCover)
	mustWrite(otherCover)
	mustWrite(download)
	if count, size := embyCoverCacheUsage(root, "emby"); count != 1 || size != 1 {
		t.Fatalf("Emby usage = %d files, %d bytes; want 1 file, 1 byte", count, size)
	}
	if !clearEmbyCoverCache(root, "emby") {
		t.Fatal("clearEmbyCoverCache returned false")
	}
	if _, err := os.Stat(embyCover); !os.IsNotExist(err) {
		t.Fatalf("emby cover still exists: %v", err)
	}
	if _, err := os.Stat(otherCover); err != nil {
		t.Fatalf("other plugin cover was removed: %v", err)
	}
	if _, err := os.Stat(download); err != nil {
		t.Fatalf("download was removed: %v", err)
	}
	if count, size := embyCoverCacheUsage(root, "emby"); count != 0 || size != 0 {
		t.Fatalf("after clearing: %d files, %d bytes; want zero", count, size)
	}
}

func TestEmbyRexFileKind(t *testing.T) {
	for name, want := range map[string]string{
		"Movie.MKV": "视频", "track.flac": "音频", "caption.ASS": "字幕",
		"cover.webp": "图片", "README": "文件", "": "文件",
	} {
		if got := embyRexFileKind(name); got != want {
			t.Errorf("file kind for %q = %q, want %q", name, got, want)
		}
	}
}

func TestEmbyRexResourceFiltersCombineProviderAndQuery(t *testing.T) {
	mods := []embyRexModule{
		{Title: "Trends", Providers: []string{"one"}, Functions: []string{"RouteTrending"}},
		{Title: "Trending", Providers: []string{"two"}},
		{Title: "Season", Providers: []string{"one"}},
	}
	got := embyRexFilterModules(mods, "one", " TRENDING ")
	if len(got) != 1 || got[0].Title != "Trends" {
		t.Fatalf("combined filter got %v", got)
	}
}

func TestEmbyRexResourceCallParams(t *testing.T) {
	for _, raw := range []string{"", "{}", "{ }"} {
		got, err := embyRexCallParams(raw, "routeTrendsHub")
		if err != nil || got["hub_source"] != "trakt" || got["page"] != 1 {
			t.Fatalf("default params for %q: %v, %v", raw, got, err)
		}
	}
	got, err := embyRexCallParams(`{"page":2}`, "routeTrendsHub")
	if err != nil || len(got) != 1 || got["page"] != float64(2) {
		t.Fatalf("custom params were changed: %v, %v", got, err)
	}
	for _, raw := range []string{"null", "[]", "42", "{"} {
		if _, err := embyRexCallParams(raw, "routeTrendsHub"); err == nil {
			t.Errorf("accepted invalid object %q", raw)
		}
	}
}

func TestEmbyDisplayPlatformsDoesNotInventAvailability(t *testing.T) {
	if got := embyDisplayPlatforms(nil); len(got) != 0 {
		t.Fatalf("missing metadata produced platforms: %v", got)
	}
	got := embyDisplayPlatforms([]plugin.PlatformLogo{{Name: " Netflix "}, {Name: "NETFLIX"}, {Name: ""}})
	if len(got) != 1 || got[0].Name != "Netflix" {
		t.Fatalf("platform cleanup got %v; want a single Netflix", got)
	}
}

func TestEmbyRexHeroPrefersWorksWithBackdrops(t *testing.T) {
	p := &pluginApp{homeSections: []plugin.FeedSection{
		{Type: "resume", Cards: []plugin.CatalogCard{{ID: "resume", BackdropURL: "resume.jpg"}}},
		{Type: "latest", Cards: []plugin.CatalogCard{
			{ID: "poster", PosterURL: "poster.jpg"},
			{ID: "episode", ContentKind: "episode", BackdropURL: "episode.jpg"},
			{ID: "work", BackdropURL: "work.jpg"},
			{ID: "work", PosterURL: "duplicate.jpg"},
		}},
	}}
	cards := embyRexHeroCards(p)
	if len(cards) != 2 || cards[0].ID != "work" || cards[1].ID != "poster" {
		t.Fatalf("unexpected hero cards: %v", cards)
	}
}

func TestEmbyRexHomeShelfOrderKeepsAllSections(t *testing.T) {
	cards := []plugin.CatalogCard{{ID: "item"}}
	got := embyRexHomeShelfOrder([]plugin.FeedSection{
		{Type: "resume", Cards: cards, CardAspect: "16:9"},
		{Type: "latest"},
		{Type: "latest", Cards: cards},
		{Type: "favorites", Cards: cards},
	})
	if !slices.Equal(got, []int{2, 0, 1, 3}) {
		t.Fatalf("shelf order = %v", got)
	}
}

func TestEmbyEpisodeDrawerKeepsUnseasonedEpisode(t *testing.T) {
	pl := &pluginPlayer{pluginID: "emby", epIdx: 1, episodes: []plugin.EpisodeItem{
		{Track: "第 1 季"}, {}, {Track: "第 2 季"},
	}}
	seasons, indices := pl.drawerEpisodes()
	if !slices.Equal(seasons, []string{"第 1 季", "未分季", "第 2 季"}) || !slices.Equal(indices, []int{1}) {
		t.Fatalf("unexpected drawer groups: %v, %v", seasons, indices)
	}
	pl.epSeason = "第 2 季"
	_, indices = pl.drawerEpisodes()
	if !slices.Equal(indices, []int{2}) {
		t.Fatalf("season filter lost source index: %v", indices)
	}
}

func TestRexMasterKeyParsing(t *testing.T) {
	t.Setenv("REX_RESOURCES_MASTER_KEY", "ab"+"cd")
	t.Setenv("REX_RESOURCE_KEY", "")
	if got := rexMasterKey(); len(got) == 32 {
		t.Fatalf("short hex must not be accepted: %d", len(got))
	}
	t.Setenv("REX_RESOURCES_MASTER_KEY", strings.Repeat("44", 32))
	if got := rexMasterKey(); len(got) != 32 {
		t.Fatalf("valid 32-byte hex = %d", len(got))
	}
}

func TestEmbyAvailableRootsIncludesMine(t *testing.T) {
	emby := &pluginApp{
		id: "emby",
		manifest: plugin.Manifest{
			ID:           "emby",
			Capabilities: []string{plugin.CapHome, plugin.CapCatalog},
		},
	}
	if !slices.Contains(emby.availableRoots(), pluginRootMine) {
		t.Fatalf("emby roots = %v; want pluginRootMine", emby.availableRoots())
	}
	if !slices.Contains(emby.availableRoots(), pluginRootWatching) {
		t.Fatalf("emby roots = %v; want pluginRootWatching", emby.availableRoots())
	}
	if !slices.Contains(emby.availableRoots(), pluginRootResources) {
		t.Fatalf("emby roots = %v; want pluginRootResources", emby.availableRoots())
	}
	if !slices.Contains(emby.availableRoots(), pluginRootLocal) {
		t.Fatalf("emby roots = %v; want pluginRootLocal", emby.availableRoots())
	}
	other := &pluginApp{
		id: "other",
		manifest: plugin.Manifest{
			ID:           "other",
			Capabilities: []string{plugin.CapHome, plugin.CapCatalog},
		},
	}
	if slices.Contains(other.availableRoots(), pluginRootMine) {
		t.Fatalf("other roots = %v; must not include pluginRootMine", other.availableRoots())
	}
}

func TestEmbyRexCollectedFiltersAndDeduplicates(t *testing.T) {
	p := &pluginApp{homeSections: []plugin.FeedSection{
		{Cards: []plugin.CatalogCard{
			{ID: "a", Title: "A", Social: &plugin.NoteSocial{Collected: true}},
			{ID: "b", Title: "B"},
			{ID: "a", Title: "A again", Social: &plugin.NoteSocial{Collected: true}},
		}},
		{Cards: []plugin.CatalogCard{
			{ID: "c", Title: "C", Social: &plugin.NoteSocial{Collected: true}},
		}},
	}}
	got := embyRexCollected(p)
	if len(got) != 2 || got[0].ID != "a" || got[1].ID != "c" {
		t.Fatalf("collected = %+v; want ids a,c", got)
	}
}
