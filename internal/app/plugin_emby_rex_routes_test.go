package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func rexHomeFixture(t *testing.T, cards []plugin.CatalogCard) (*pluginTestEnv, *pluginApp, *fakeEmbyDesktopPlugin) {
	t.Helper()
	env := newPluginTestEnv(t)
	fake := newFakeEmbyDesktopPlugin()
	fake.configured = true
	fake.homeOverride = []plugin.FeedSection{{ID: "latest:test", Title: "最近添加 · 电影", Type: "latest", More: "lib:movies", Cards: cards}}
	registerFakeEmbyDesktopAs(env.a, fake, "emby")
	env.a.switchMode(pluginMode("emby"))
	p := env.a.activePlugin()
	env.wait(t, "Rex shelves", func() bool { return p.homeLoaded && !p.dynChannelsLoading })
	return env, p, fake
}

func TestEmbyRexDockHomeAndLibrarySearch(t *testing.T) {
	env, p, _ := rexHomeFixture(t, []plugin.CatalogCard{{ID: "w", Title: "首页影片"}})
	cat := pluginDockCatalog(p)
	if !slices.Equal(cat.order, []string{"home", "catalog", "watching", "mine", "resources", "local"}) {
		t.Fatalf("unexpected MyEmby dock: %v", cat.order)
	}
	other := pluginDockCatalog(&pluginApp{id: "other", manifest: p.manifest})
	if !slices.Contains(other.order, dyDockHist) || !slices.Contains(other.order, dyDockLocalFav) {
		t.Fatal("host entries must stay available to other modes")
	}
	for _, route := range []struct{ label, query string }{{"搜索 " + p.displayLabel(), "推荐页搜索"}, {"搜索影视库", "影视库搜索"}} {
		if route.label == "搜索影视库" {
			clickEmbySecondary(t, env, "影视库")
			env.wait(t, "library via dock", func() bool { return p.root == pluginRootCatalog && p.catalog.loaded })
		}
		p.searchQuery = ""
		env.tt.Frame()
		rexResultsFocus(t, env, route.label)
		env.tt.Type(route.query)
		env.tt.Key(0, ui.KeyEnter)
		env.wait(t, "search from "+route.label, func() bool { return p.top() != nil && p.top().query == route.query && p.top().search.loaded })
		if len(p.stack) != 1 || !env.tt.HasText("沙丘 2") {
			t.Fatal("search must open exactly one results page")
		}
		clickEmbySecondary(t, env, "返回")
		if p.top() != nil {
			t.Fatal("search back did not restore the root")
		}
	}
}

func TestEmbyRexHeroIndependentActionsAndKeys(t *testing.T) {
	cards := []plugin.CatalogCard{{ID: "one", Title: "山海", ContentKind: "movie", PosterURL: "test-one"}, {ID: "two", Title: "晨星", ContentKind: "movie", PosterURL: "test-two"}}
	env, p, fake := rexHomeFixture(t, cards)
	clickEmbySecondary(t, env, "加入待看")
	if p.top() != nil || !p.watchlist.Has("one") {
		t.Fatal("watchlist click opened a page or did not add the selected work")
	}
	clickEmbySecondary(t, env, "移出待看")
	if p.watchlist.Has("one") {
		t.Fatal("could not remove the watchlist entry")
	}
	clickEmbySecondary(t, env, "收藏")
	env.wait(t, "confirmed favorite", func() bool { return p.rexHeroCollected["one"] })
	if p.top() != nil {
		t.Fatal("favorite click opened a page")
	}
	env.tt.Key(0, ui.KeyRight)
	env.tt.Frame()
	if p.rexHeroIndex != 1 {
		t.Fatal("right arrow did not advance")
	}
	clickEmbySecondary(t, env, "切换到第 1 个推荐")
	clickEmbySecondary(t, env, "暂停轮播")
	env.tt.Move(1000, 750)
	env.tt.Advance(10 * time.Second)
	if p.rexHeroIndex != 0 {
		t.Fatal("a paused hero advanced")
	}
	clickEmbySecondary(t, env, "继续轮播")
	env.tt.Move(1000, 750)
	env.tt.Frame()
	env.tt.Advance(9 * time.Second)
	if p.rexHeroIndex != 1 {
		t.Fatal("an active hero did not advance")
	}
	rexResultsFocus(t, env, "搜索 "+p.displayLabel())
	env.tt.Type("abc")
	env.tt.Key(0, ui.KeyLeft)
	env.tt.Advance(9 * time.Second)
	if p.rexHeroIndex != 1 {
		t.Fatal("editing the search field changed the carousel")
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.interactCalls) != 1 || fake.interactCalls[0].WorkID != "one" || !fake.interactCalls[0].On || len(fake.resolveCalls) != 0 {
		t.Fatal("hero actions were not independent")
	}
}

func TestEmbyRexCompactSearchAndResourceBack(t *testing.T) {
	env, p, _ := rexHomeFixture(t, []plugin.CatalogCard{{ID: "one", Title: "模拟影片", BackdropURL: "fixture"}})
	env.tt.SetSize(540, 680)
	env.tt.Frame()
	env.tt.Frame()
	checkField := func(label string) {
		t.Helper()
		field, ok := env.tt.AccessByRole(ui.RoleTextField, label)
		if !ok || field.Bounds.W < 90 || field.Bounds.X+field.Bounds.W > 540 {
			t.Fatalf("unusable compact search: %s %v", label, field.Bounds)
		}
	}
	checkField("搜索 " + p.displayLabel())
	showRexResourceFixture(env, p)
	env.tt.Frame()
	checkField("搜索资源库")
	clickEmbySecondary(t, env, "样例甲")
	if p.rexResModule == 0 || !env.a.pluginEscape() || p.rexResModule != 0 || p.root != pluginRootResources {
		t.Fatal("escape should only leave the module")
	}
}

func TestEmbyRexRatingsDontBlockOrDuplicate(t *testing.T) {
	var requests atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/ratings" || r.URL.Query().Get("tmdb") != "42" || r.URL.Query().Get("type") != "movie" {
			w.WriteHeader(400)
			return
		}
		requests.Add(1)
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, `{"ratings":{"trakt":{"rating":8.1}}}`)
	}))
	defer srv.Close()
	t.Setenv("MYEMBY_GATEWAY_URL", srv.URL)
	card := plugin.CatalogCard{ID: "work", Title: "山海", ContentKind: "movie", PosterURL: "test-art", TMDBID: "42", TMDBRating: "8.7"}
	env, p, fake := rexHomeFixture(t, []plugin.CatalogCard{card})
	fake.mu.Lock()
	fake.detail = plugin.WorkDetail{Card: card}
	fake.mu.Unlock()
	if !p.rexRatingBusy["movie:42"] || !env.tt.HasText("8.7") {
		close(release)
		t.Fatal("expected nonblocking local rating while waiting for gateway")
	}
	clickEmbySecondary(t, env, "查看详情")
	env.wait(t, "local details while ratings pending", func() bool { return p.player != nil && p.player.detailLoaded })
	close(release)
	env.wait(t, "remote rating", func() bool { return !p.rexRatingBusy["movie:42"] && env.tt.HasText("8.1") })
	if requests.Load() != 1 || !env.tt.HasText("8.7") {
		t.Fatal("home and details should share one request and retain local TMDB score")
	}
}

func TestEmbyRexBlockedHomeCopiesOnlyPublicError(t *testing.T) {
	env, p, _ := rexHomeFixture(t, nil)
	p.homeErr = "CLIENT_BLOCKED: sensitive-fixture-location"
	env.tt.Frame()
	clickEmbySecondary(t, env, "复制错误信息")
	if !strings.Contains(env.tt.Clipboard(), "CLIENT_BLOCKED") || strings.Contains(env.tt.Clipboard(), "sensitive-fixture") || env.tt.HasText("sensitive-fixture") || p.homeLoading {
		t.Fatal("blocked home disclosed raw server details or retried automatically")
	}
}

func TestEmbyRexMovieCreditsAndCollectionNavigation(t *testing.T) {
	film := plugin.CatalogCard{ID: "first", Title: "山海", ContentKind: "movie", Directors: []string{"林导"}, Genres: []string{"冒险"}}
	env, p, fake := rexHomeFixture(t, []plugin.CatalogCard{film})
	env.tt.SetSize(1280, 1000)
	fake.mu.Lock()
	fake.detail = plugin.WorkDetail{Card: film, Tags: []plugin.TagLink{{Label: "林导", Param: "person:77"}}, Variants: []plugin.SeasonVariant{{ID: "second", Title: "相似影片"}}}
	fake.episodes = []plugin.EpisodeItem{{ID: "f", Title: "正片", Token: "f", Number: 1}}
	fake.mu.Unlock()
	env.a.pluginOpenCardFor(p, film)
	env.wait(t, "film credits", func() bool { return p.player.detailLoaded && env.tt.HasText("演职人员") })
	original := p.player
	page := p.top()
	if env.tt.HasText("共 1 集") {
		t.Fatal("film should not render a single-episode rail")
	}
	// Credits, genres and related titles follow the large artwork. Reveal each
	// actual control instead of assuming the old short hero's scroll position.
	rexCompleteDetailReveal(t, env, original, "林导", 1000)
	creditsScroll := original.footScroll.Y
	rexCompleteDetailClick(t, env, original, "林导", 1000)
	env.wait(t, "person filmography", func() bool { return p.top().list == "person:77" && p.top().search.loaded })
	clickEmbySecondary(t, env, "返回")
	if p.top() != page || p.player != original || !original.detailOnly || original.footScroll.Y != creditsScroll {
		t.Fatal("person return lost the original detail or its scroll position")
	}
	rexCompleteDetailReveal(t, env, original, "冒险", 1000)
	genreScroll := original.footScroll.Y
	rexCompleteDetailClick(t, env, original, "冒险", 1000)
	env.wait(t, "genre list", func() bool { return p.top().browse != nil && p.top().search.loaded })
	if p.top().browse.Genre != "冒险" {
		t.Fatal("lost genre filter")
	}
	clickEmbySecondary(t, env, "返回")
	if p.top() != page || p.player != original || !original.detailOnly || original.footScroll.Y != genreScroll {
		t.Fatal("genre return lost the original detail or its scroll position")
	}
	fake.mu.Lock()
	fake.detail = plugin.WorkDetail{Card: plugin.CatalogCard{ID: "second", Title: "相似影片", ContentKind: "boxset"}}
	fake.episodes = []plugin.EpisodeItem{{ID: "a", Title: "甲", Number: 1, Token: "a"}, {ID: "b", Title: "乙", Number: 2, Token: "b"}}
	fake.mu.Unlock()
	rexCompleteDetailClick(t, env, original, "相似影片", 1000)
	env.wait(t, "collection", func() bool { return env.tt.HasText("共 2 部") })
	clickEmbySecondary(t, env, "返回")
	if p.top() != page || p.player != original || !p.player.detailOnly || !env.tt.HasText("山海") {
		t.Fatal("back from related work lost the original detail")
	}
}
