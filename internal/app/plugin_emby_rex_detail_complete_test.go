package app

import (
	"fmt"
	"image"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func rexCompleteDetailFixture(t *testing.T, detail plugin.WorkDetail, episodes []plugin.EpisodeItem) (*pluginTestEnv, *pluginApp, *fakeEmbyDesktopPlugin) {
	t.Helper()
	t.Setenv("MYEMBY_GATEWAY_URL", "http://127.0.0.1:1")
	env, p, fake := rexHomeFixture(t, nil)
	fake.mu.Lock()
	fake.detail, fake.episodes = detail, episodes
	fake.mu.Unlock()
	// In-memory images only: no installed profile, remote Emby or media request.
	for _, key := range []string{"detail-art", "detail-art-2", "detail-logo", "person-a", "person-b"} {
		for _, edge := range []int{wideCoverEdge, coverEdge, 256, 200} {
			p.img.m[embyImageVariantKey(key, edge)] = &picture{bmp: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 320, 180))), url: key}
		}
	}
	env.a.pluginOpenCardFor(p, detail.Card)
	env.wait(t, "complete detail", func() bool { return p.player != nil && p.player.detailLoaded })
	return env, p, fake
}

func rexCompleteDetailReveal(t *testing.T, env *pluginTestEnv, pl *pluginPlayer, label string, height int) ui.Rect {
	t.Helper()
	for range 4 {
		env.tt.Frame()
		r, ok := env.tt.Find(label)
		if !ok {
			t.Fatalf("missing detail control %q", label)
		}
		if r.W > 0 && r.H > 0 && r.Y >= 64 && r.Y+r.H <= float32(height)-24 {
			return r
		}
		pl.footScroll.Y = max(0, pl.footScroll.Y+r.Y-float32(height)/2)
	}
	t.Fatalf("could not reveal detail control %q", label)
	return ui.Rect{}
}

func rexCompleteDetailClick(t *testing.T, env *pluginTestEnv, pl *pluginPlayer, label string, height int) {
	t.Helper()
	r := rexCompleteDetailReveal(t, env, pl, label, height)
	if err := env.tt.Click(label); err != nil {
		t.Fatalf("click %q at %v: %v", label, r, err)
	}
	env.tt.Frame()
}

func TestEmbyRexCompleteDetailFactsAndIdentity(t *testing.T) {
	card := plugin.CatalogCard{ID: "film", Title: "测试", ContentKind: "movie", Area: "英国", Language: "英语", OriginalTitle: "Original", DurationSec: 93 * 60, PosterURL: "poster-only"}
	detail := plugin.WorkDetail{PremiereDate: "2023-10-22T00:00:00Z", OfficialRating: "TV-PG", TotalEpisodeCount: 8,
		People:    []plugin.WorkPerson{{ID: "1", Name: "同名", Type: "Actor", Role: "甲"}, {ID: "2", Name: "同名", Type: "Actor", Role: "乙"}, {ID: "1", Name: "同名", Type: "Director", ImageURL: "face"}},
		Backdrops: []plugin.GalleryImage{{URL: " a "}, {URL: ""}, {URL: "a"}, {URL: "b"}},
	}
	people := embyRexDetailPeople(detail, card)
	if len(people) != 2 || people[0].ID != "1" || people[1].ID != "2" || people[0].ImageURL != "face" || !strings.Contains(people[0].Caption, "导演") {
		t.Fatalf("lost IDs or merged different people: %+v", people)
	}
	facts := embyRexDetailFacts(card, detail)
	joined := fmt.Sprint(facts)
	for _, want := range []string{"英国", "英语", "Original", "2023-10-22", "TV-PG", "93 分钟"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing real metadata %q: %v", want, facts)
		}
	}
	if strings.Contains(joined, "总集数") || strings.Contains(embyRexDetailSummary(card, detail, []plugin.EpisodeItem{{}}, false), "集") {
		t.Fatal("film was presented as a season")
	}
	if urls := embyRexDetailBackdrops(card, detail); strings.Join(urls, ",") != "a,b" {
		t.Fatalf("background URLs not deduplicated: %v", urls)
	}
	if len(embyRexDetailBackdrops(card, plugin.WorkDetail{})) != 0 || embyRexDetailDate("not-a-date") != "" {
		t.Fatal("invented background or date")
	}
	fallback := plugin.WorkDetail{Tags: []plugin.TagLink{{Label: "同名", Param: "person:1"}, {Label: "同名", Param: "person:2"}}}
	card.Actors = []string{"同名"}
	if p := embyRexDetailPeople(fallback, card); len(p) != 1 || p[0].ID != "" {
		t.Fatal("ambiguous legacy person must fall back to a name search")
	}
}

// This layout matrix runs on every ordinary test invocation. It is deliberately
// independent of MYEMBY_RENDER_DIR and does not substitute text presence for
// checking control geometry and actual pointer activation.
func TestEmbyRexCompleteDetailResponsive(t *testing.T) {
	longTitle := strings.Repeat("跨越山海的漫长旅程", 5)
	longDesc := strings.Repeat("这是一段用来验证完整简介与窗口换行的本地测试文字。", 35) + "最后一句也必须可以阅读。"
	detail := plugin.WorkDetail{Card: plugin.CatalogCard{ID: "long", Title: longTitle, EnglishTitle: strings.Repeat("A Long Journey Through the World ", 4), ContentKind: "series", Area: "中国 / 英国", Language: "中文 / English", TMDBRating: "8.6", Description: longDesc, BackdropURL: "detail-art", OriginalTitle: "Original journey", Platforms: []plugin.PlatformLogo{{Name: "Netflix"}, {Name: "真实的很长很长的平台名称"}}}, Description: longDesc, PremiereDate: "2023-10-22", OfficialRating: "TV-PG", TotalEpisodeCount: 1}
	env, p, fake := rexCompleteDetailFixture(t, detail, []plugin.EpisodeItem{{ID: "episode", Token: "episode", Title: "第一集", Track: "第一季", Number: 1}})
	pl := p.player
	for _, size := range [][2]int{{1600, 1000}, {1280, 820}, {960, 620}, {640, 720}, {400, 480}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			pl.footScroll.Y, pl.descOpen = 0, false
			env.tt.SetSize(size[0], size[1])
			env.tt.Frame()
			env.tt.Frame()
			for _, label := range []string{"播放", "加入待看", "收藏", "更多详情操作", "展开完整简介"} {
				r := rexCompleteDetailReveal(t, env, pl, label, size[1])
				if r.W <= 0 || r.H <= 0 || r.X < env.a.pageLeft()-1 || r.X+r.W > float32(size[0])-12 {
					t.Fatalf("%q overflows detail width: %v", label, r)
				}
			}
			rexCompleteDetailClick(t, env, pl, "更多详情操作", size[1])
			for _, label := range []string{"标记已看", "订阅剧集"} {
				node, ok := env.tt.AccessByRole(ui.RoleButton, label)
				if !ok || node.Bounds.W <= 0 || node.Bounds.H <= 0 || node.Bounds.X < 0 || node.Bounds.X+node.Bounds.W > float32(size[0]) {
					t.Fatalf("More action %q is inaccessible: %+v", label, node)
				}
			}
			env.tt.Key(0, ui.KeyEscape)
			env.tt.Frame()
			collapsedY := pl.footScroll.MaxY
			rexCompleteDetailClick(t, env, pl, "展开完整简介", size[1])
			if !pl.descOpen || pl.footScroll.MaxY <= collapsedY || !env.tt.HasText("最后一句也必须可以阅读。") {
				t.Fatal("full synopsis did not expand in the page flow")
			}
			rexCompleteDetailClick(t, env, pl, "收起简介", size[1])
			if pl.descOpen {
				t.Fatal("synopsis did not collapse")
			}
		})
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.resolveCalls) != 0 || env.lastVideo() != nil {
		t.Fatal("browsing and expanding details started playback")
	}
}

func TestEmbyRexCompleteDetailReferenceHierarchy(t *testing.T) {
	detail := plugin.WorkDetail{Card: plugin.CatalogCard{ID: "reference-layout", Title: "大图详情构图", EnglishTitle: "Do not render an extra English subtitle", OriginalTitle: "Library original name", ContentKind: "series", Area: "英国", TMDBRating: "8.6", BackdropURL: "detail-art", Genres: []string{"纪录片"}},
		Description: "这是一段用于验证原图信息顺序的真实字段测试简介。", PremiereDate: "2023-10-22", OfficialRating: "TV-PG", TotalEpisodeCount: 2,
		People:    []plugin.WorkPerson{{ID: "person", Name: "人物布局测试", Type: "Actor", ImageURL: "person-a"}},
		Backdrops: []plugin.GalleryImage{{URL: "detail-art"}}, Related: []plugin.CatalogCard{{ID: "related", Title: "相关作品测试", ContentKind: "movie"}},
	}
	episodes := []plugin.EpisodeItem{{ID: "one", Token: "one", Title: "第一集", Track: "第一季", Number: 1}, {ID: "two", Token: "two", Title: "第二集", Track: "第二季", Number: 1}}
	env, p, fake := rexCompleteDetailFixture(t, detail, episodes)
	pl := p.player
	for _, size := range [][2]int{{1600, 1000}, {1280, 820}, {640, 720}, {400, 480}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			pl.footScroll.Y = 0
			env.tt.SetSize(size[0], size[1])
			env.tt.Frame()
			env.tt.Frame()
			bounds := func(label string) ui.Rect {
				t.Helper()
				r, ok := env.tt.Find(label)
				if !ok || r.W <= 0 || r.H <= 0 {
					t.Fatalf("missing layout landmark %q: %v", label, r)
				}
				return r
			}
			title := bounds(detail.Card.Title)
			meta := bounds(embyRexDetailSummary(detail.Card, detail, episodes, false))
			rating, synopsis, season := bounds("8.6"), bounds(detail.Description), bounds("选择季")
			play, ok := env.tt.AccessByRole(ui.RoleButton, "播放 第一集")
			if !ok || play.Bounds.H < 52 {
				t.Fatalf("missing full-size play control: %+v", play)
			}
			if env.tt.HasText(detail.Card.EnglishTitle) {
				t.Fatal("extra English subtitle was rendered")
			}
			if size[0] >= 1280 {
				if title.Y < float32(size[1])*.55 || season.Y < float32(size[1])*.80 || season.Y > float32(size[1])*.86 {
					t.Fatalf("hero no longer occupies about 80%% of the viewport: title=%v season=%v", title, season)
				}
				if !(title.Y < meta.Y && meta.Y < rating.Y && rating.Y < synopsis.Y && synopsis.Y < season.Y) || play.Bounds.X <= meta.X+meta.W || play.Bounds.Y < float32(size[1])*.60 {
					t.Fatalf("wide reference order/right-hand play changed: title=%v meta=%v rating=%v synopsis=%v play=%v season=%v", title, meta, rating, synopsis, play.Bounds, season)
				}
			} else if !(title.Y < meta.Y && meta.Y < play.Bounds.Y && play.Bounds.Y+play.Bounds.H <= synopsis.Y && synopsis.Y < rating.Y && rating.Y < season.Y) {
				t.Fatalf("narrow order must be title/meta, play, synopsis, ratings, season: title=%v meta=%v play=%v synopsis=%v rating=%v season=%v", title, meta, play.Bounds, synopsis, rating, season)
			}
			if season.H > 36 || season.W > 240 {
				t.Fatalf("season dropdown is not compact: %v", season)
			}
			if _, ok := env.tt.AccessByRole(ui.RoleButton, "第二季"); ok {
				t.Fatal("unopened season dropdown leaked a per-season pill button")
			}
			// MyGo culls off-screen text geometry. Reveal the real fields and
			// compare document coordinates, rather than accepting zero-size nodes
			// as proof that the final information section remains usable.
			documentY := func(label string) float32 {
				r := rexCompleteDetailReveal(t, env, pl, label, size[1])
				return pl.footScroll.Y + r.Y
			}
			relatedY := documentY("相似作品")
			informationY := documentY("影片信息")
			if informationY <= relatedY || documentY(detail.Card.OriginalTitle) <= informationY || documentY("TV-PG") <= informationY {
				t.Fatal("real metadata must remain available in the final quiet information section")
			}
		})
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.resolveCalls) != 0 || env.lastVideo() != nil {
		t.Fatal("layout inspection started playback")
	}
}

func TestEmbyRexCompleteDetailSynopsisRestoresArtwork(t *testing.T) {
	detail := plugin.WorkDetail{Card: plugin.CatalogCard{ID: "synopsis-flow", Title: "简介收起还原大图", ContentKind: "movie", BackdropURL: "detail-art"},
		Description: strings.Repeat("展开的真实简介应向下增长而不是吞掉主图留白。", 100)}
	env, p, _ := rexCompleteDetailFixture(t, detail, []plugin.EpisodeItem{{ID: "film", Token: "film", Title: "正片"}})
	pl := p.player
	env.tt.SetSize(1600, 1000)
	env.tt.Frame()
	env.tt.Frame()
	before, ok := env.tt.Find(detail.Card.Title)
	if !ok || before.H <= 0 {
		t.Fatal("title missing before synopsis expansion")
	}
	rexCompleteDetailClick(t, env, pl, "展开完整简介", 1000)
	rexCompleteDetailClick(t, env, pl, "收起简介", 1000)
	pl.footScroll.Y = 0
	env.tt.Frame()
	after, ok := env.tt.Find(detail.Card.Title)
	if !ok || after.H <= 0 || after.Y < before.Y-1 || after.Y > before.Y+1 {
		t.Fatalf("closing synopsis reused expanded height and shifted the artwork: before=%v after=%v", before, after)
	}
}

func TestEmbyRexCompleteDetailPeopleAndBackgroundNavigation(t *testing.T) {
	detail := plugin.WorkDetail{Card: plugin.CatalogCard{ID: "people", Title: "人物测试", ContentKind: "movie", Description: "测试简介", BackdropURL: "detail-art"},
		People:    []plugin.WorkPerson{{ID: "11", Name: "同名演员", Type: "Actor", Role: "角色甲", ImageURL: "person-a"}, {ID: "22", Name: "同名演员", Type: "Actor", Role: "角色乙", ImageURL: "person-b"}},
		Backdrops: []plugin.GalleryImage{{URL: "detail-art"}, {URL: "detail-art-2"}},
	}
	env, p, _ := rexCompleteDetailFixture(t, detail, []plugin.EpisodeItem{{ID: "film", Token: "film", Title: "正片", Number: 1}})
	pl, page := p.player, p.top()
	env.tt.SetSize(1280, 1000)
	env.tt.Frame()
	rexCompleteDetailReveal(t, env, pl, "同名演员", 1000)
	var actors []ui.AccessInfo
	for _, node := range env.tt.AccessAll() {
		if node.Role == ui.RoleButton && node.Name == "同名演员" {
			actors = append(actors, node)
		}
	}
	if len(actors) != 2 || actors[1].Bounds.W <= 0 || !env.tt.HasText("角色甲") || !env.tt.HasText("角色乙") {
		t.Fatalf("missing distinct people or roles: %+v", actors)
	}
	beforeScroll := pl.footScroll.Y
	r := actors[1].Bounds
	env.tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	env.wait(t, "second person's works", func() bool { return p.top() != page && p.top().list == "person:22" && p.top().search.loaded })
	clickEmbySecondary(t, env, "返回")
	if p.top() != page || p.player != pl || pl.footScroll.Y != beforeScroll {
		t.Fatal("person return lost detail state")
	}
	rexCompleteDetailClick(t, env, pl, "查看背景图 2", 1000)
	if !env.a.picViewer.open || env.a.picViewer.idx != 1 || len(env.a.picViewer.pics) != 2 || p.top() != page {
		t.Fatal("background did not open in an independent image viewer")
	}
	env.tt.Key(0, ui.KeyEscape)
	env.tt.Frame()
	if env.a.picViewer.open || p.top() != page || !pl.detailOnly {
		t.Fatal("image viewer Escape must leave the detail intact")
	}
}

func TestEmbyRexCompleteDetailUnavailableAndActions(t *testing.T) {
	detail := plugin.WorkDetail{Card: plugin.CatalogCard{ID: "unavailable", Title: "没有片源的真实资料", ContentKind: "movie"}, OfficialRating: "PG", Backdrops: []plugin.GalleryImage{{URL: "detail-art"}}}
	env, p, fake := rexCompleteDetailFixture(t, detail, nil)
	pl := p.player
	button, ok := env.tt.AccessByRole(ui.RoleButton, "暂无可播放内容")
	if !ok || !button.Disabled || p.top().kind != pluginPagePlayer || !pl.detailOnly {
		t.Fatal("no-source metadata must remain a detail with a disabled play button")
	}
	for _, invented := range []string{"暴力轻微", "性内容", "Netflix", "共 1 集"} {
		if env.tt.HasText(invented) {
			t.Fatalf("invented unsupported detail data: %s", invented)
		}
	}
	rexCompleteDetailClick(t, env, pl, "加入待看", 820)
	if !p.watchlist.Has("unavailable") || p.player != pl {
		t.Fatal("watchlist action changed route or failed")
	}
	rexCompleteDetailClick(t, env, pl, "移出待看", 820)
	if p.watchlist.Has("unavailable") {
		t.Fatal("watchlist could not be removed")
	}
	rexCompleteDetailClick(t, env, pl, "收藏", 820)
	env.wait(t, "favorite confirmation", func() bool { return pl.detail.Social != nil && pl.detail.Social.Collected })
	rexCompleteDetailClick(t, env, pl, "取消收藏", 820)
	env.wait(t, "unfavorite confirmation", func() bool { return !pl.detail.Social.Collected })
	rexCompleteDetailClick(t, env, pl, "标记已看", 820)
	env.wait(t, "watched confirmation", func() bool { return pl.card.Watched })
	rexCompleteDetailClick(t, env, pl, "取消已看", 820)
	env.wait(t, "unwatched confirmation", func() bool { return !pl.card.Watched })
	p.manifest.Capabilities = []string{plugin.CapDetail, plugin.CapHome, plugin.CapCatalog}
	// ensurePluginFor refreshes the manifest from the registry on every frame;
	// model a source that actually declares no interaction capability there.
	env.a.ensurePluginRegistry().RegisterCustom(p.manifest, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.M, fake.Hist = man, hist
		return fake, nil
	})
	env.tt.Frame()
	if node, ok := env.tt.AccessByRole(ui.RoleButton, "收藏"); ok {
		t.Fatalf("unsupported interaction is still presented as an actionable button: cap=%v node=%+v texts=%q", p.hasCap(plugin.CapInteract), node, env.tt.Texts())
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.resolveCalls) != 0 || len(fake.interactCalls) != 4 {
		t.Fatalf("detail actions invoked playback or wrong interactions: %d / %v", len(fake.resolveCalls), fake.interactCalls)
	}
}

func TestEmbyRexCompleteDetailRetryIsReachable(t *testing.T) {
	env, p, fake := rexHomeFixture(t, nil)
	fake.mu.Lock()
	fake.detail = plugin.WorkDetail{Card: plugin.CatalogCard{ID: "retry", Title: "选集失败", ContentKind: "series"}}
	fake.episodeErr = fmt.Errorf("fixture episode failure")
	fake.mu.Unlock()
	env.a.pluginOpenCardFor(p, fake.detail.Card)
	env.wait(t, "episode failure", func() bool { return p.player != nil && p.player.detailErr != "" })
	if r, ok := env.tt.Find("重试"); !ok || r.X+r.W > 1280 || r.Y+r.H > 820 {
		t.Fatalf("retry is outside default window: %v", r)
	}
	fake.mu.Lock()
	fake.episodeErr = nil
	fake.episodes = []plugin.EpisodeItem{{ID: "e", Token: "e", Title: "重试后的剧集", Number: 1}}
	fake.mu.Unlock()
	if err := env.tt.Click("重试"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "retry completion", func() bool { return p.player.detailErr == "" && len(p.player.episodes) == 1 })
}

func TestEmbyRexCompleteDetailLogoAndManySeasons(t *testing.T) {
	detail := plugin.WorkDetail{Card: plugin.CatalogCard{ID: "many-seasons", Title: "多季剧集与透明剧名", ContentKind: "series", TitleLogoURL: "detail-logo"}, TotalEpisodeCount: 20}
	episodes := []plugin.EpisodeItem{}
	for i := 1; i <= 20; i++ {
		episodes = append(episodes, plugin.EpisodeItem{ID: fmt.Sprint(i), Token: fmt.Sprint(i), Number: 1, Track: fmt.Sprintf("第%d季", i), Title: fmt.Sprintf("S%dE1", i)})
	}
	env, p, fake := rexCompleteDetailFixture(t, detail, episodes)
	pl := p.player
	for _, size := range [][2]int{{1600, 1000}, {640, 720}, {400, 480}} {
		env.tt.SetSize(size[0], size[1])
		pl.footScroll.Y = 0
		env.tt.Frame()
		logo, ok := env.tt.AccessByRole(ui.RoleImage, detail.Card.Title)
		if !ok || logo.Bounds.W <= 0 || logo.Bounds.H <= 0 || math.Abs(float64(logo.Bounds.W/logo.Bounds.H-320.0/180.0)) > .001 || logo.Bounds.X+logo.Bounds.W > float32(size[0]) {
			t.Fatalf("detail logo lost its identity, aspect or viewport at %v: %+v", size, logo)
		}
	}
	env.tt.SetSize(1280, 820)
	env.tt.Frame()
	rexCompleteDetailClick(t, env, pl, "选择季", 820)
	env.tt.Key(0, ui.KeyEnd)
	env.tt.Key(0, ui.KeyEnter)
	env.tt.Frame()
	_, oldEpisode := env.tt.AccessByRole(ui.RoleButton, "S1E1")
	_, selectedEpisode := env.tt.AccessByRole(ui.RoleButton, "S20E1")
	// Browsing a season filters its episode buttons, but leaves the primary
	// resume/play target alone until an episode is actually activated.
	if pl.rexDetailSeason != "第20季" || !selectedEpisode || oldEpisode || pl.epIdx != 0 {
		t.Fatalf("season picker did not filter the rail: season=%q texts=%q", pl.rexDetailSeason, env.tt.Texts())
	}
	p.img.m["detail-logo"] = &picture{url: "detail-logo"}
	env.tt.Frame()
	if _, ok := env.tt.AccessByRole(ui.RoleImage, detail.Card.Title); !ok {
		t.Fatal("same-source cache churn replaced an already displayed title logo")
	}
	pl.card.TitleLogoURL, pl.detail.Card.TitleLogoURL = "", ""
	env.tt.Frame()
	if _, ok := env.tt.AccessByRole(ui.RoleImage, detail.Card.Title); ok || !env.tt.HasText(detail.Card.Title) {
		t.Fatal("explicitly removed source must return to the readable title")
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.resolveCalls) != 0 {
		t.Fatal("selecting a season or losing artwork must not start playback")
	}
}
