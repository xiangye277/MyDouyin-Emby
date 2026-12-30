package app

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
	"douyin/internal/rexmeta"
)

// Optional export of MyGo's software-rendered frame. The fixture uses no
// profile, playback credentials, real gateway or bundled demo content. Supply
// the handoff reference-art folder only when exporting preview PNGs.
func TestEmbyRexRenderedPages(t *testing.T) {
	dir, artDir := os.Getenv("MYEMBY_RENDER_DIR"), os.Getenv("MYEMBY_REFERENCE_ART")
	if dir != "" {
		if !filepath.IsAbs(dir) || !filepath.IsAbs(artDir) {
			t.Fatal("use absolute export and art directories")
		}
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("REX_RESOURCES_MASTER_KEY", "")
	t.Setenv("REX_RESOURCE_KEY", "")
	t.Setenv("MYEMBY_GATEWAY_URL", "http://127.0.0.1:1")
	env, p, fake := rexHomeFixture(t, nil)
	// This static render fixture seeds several size variants of the same local
	// bitmaps. Retain future-section art; production keeps its bounded policy.
	p.img.keep = 1024
	p.manifest.Version = "0.1.14"
	fake.M = p.manifest
	env.a.ensurePluginRegistry().RegisterCustom(p.manifest, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.M, fake.Hist = man, hist
		return fake, nil
	})
	seedImage := func(name string, bmp *ui.Bitmap) {
		p.img.m[name] = &picture{bmp: bmp, url: name}
		for _, edge := range []int{wideCoverEdge, coverEdge, 480, 320, 256, 200, 192, 160} {
			p.img.m[embyImageVariantKey(name, edge)] = &picture{bmp: bmp, url: name}
		}
	}
	loadImage := func(name, path string) string {
		if dir != "" {
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			img, _, err := image.Decode(f)
			if err != nil {
				t.Fatal(err)
			}
			seedImage(name, ui.NewBitmap(img))
		}
		return name
	}
	load := func(name string) string {
		return loadImage(name, filepath.Join(artDir, "showcase-"+name+".jpg"))
	}
	widgetArt := filepath.Join(filepath.Dir(artDir), "RexWidgets_RexWidgets.bundle")
	exportFrame := func(page string, tt *ui.Tester) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		if dir == "" {
			return
		}
		f, err := os.Create(filepath.Join(dir, page+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	export := func(page string) { exportFrame(page, env.tt) }
	art := []string{"art-vbC0rzdrb7Ohc2TkbEbxtOABECe", "art-tlm8UkiQsitc8rSuIAscQDCnP8d", "art-5XNQBqnBwPA9yT0jZ0p3s8bbLh0", "art-vDKRMZGFTKP9nQolzeSB1rB1w6p", "art-9n2tJBplPbgR2ca05hS5CKXwP2c"}
	posters := []string{"496243", "603", "157336", "324786", "502356", "238", "274"}
	titles := []string{"寄生虫", "黑客帝国", "星际穿越", "血战钢锯岭", "超级马力欧兄弟", "教父", "沉默的羔羊"}
	var cards []plugin.CatalogCard
	for i, name := range titles {
		card := plugin.CatalogCard{ID: posters[i], Title: name, ContentKind: "movie", Playable: true,
			Year: []int{2019, 1999, 2014, 2016, 2023, 1972, 1991}[i], TMDBRating: []string{"8.5", "8.3", "8.5", "8.2", "7.6", "8.7", "8.3"}[i],
			Genres:    [][]string{{"喜剧", "惊悚"}, {"动作", "科幻"}, {"科幻", "冒险", "剧情"}, {"剧情", "战争"}, {"动画", "喜剧"}, {"剧情", "犯罪"}, {"悬疑", "惊悚"}}[i],
			PosterURL: load("movie-" + posters[i]), Badges: []plugin.CardBadge{{Text: []string{"4K", "Dolby", "4K", "1080P", "4K", "4K", "1080P"}[i], Position: "top_left"}}}
		if i < len(art) {
			card.BackdropURL = load(art[i])
		}
		cards = append(cards, card)
	}
	cards[2].EnglishTitle, cards[2].DurationSec = "Interstellar", 169*60
	cards[2].Description = "当地球濒临荒芜，前宇航员库珀越过虫洞，在时间的另一端寻找人类的新家园。爱，是唯一能穿越维度的东西。"
	cards[2].Badges = append(cards[2].Badges, plugin.CardBadge{Text: "HDR", Position: "top_left"})
	cards[2].TitleLogoURL = loadImage("interstellar-title-logo", filepath.Join(widgetArt, "HomeArtwork", "logo-0.png"))
	cards[2].TMDBID = "157336"
	// The RT/Trakt values below match the public-metadata smoke result recorded
	// on 2026-12-30. The UI render stays deterministic and makes no network call.
	ratings := map[string]string{"tmdb": "8.5", "trakt": "8.9", "rt-critics": "73%", "rt-audience": "87%"}
	p.rexRatings = map[string]map[string]string{"movie:157336": ratings, "tv:157336": ratings}
	p.rexMetadata = map[string]rexmeta.Result{"movie:157336": {Ratings: ratings}, "tv:157336": {Ratings: ratings}}
	p.rexRatingsAt = map[string]time.Time{"movie:157336": time.Now(), "tv:157336": time.Now()}
	cards[2].Area, cards[2].Language, cards[2].OriginalTitle = "美国 / 英国", "英语", "Interstellar"
	p.homeSections = []plugin.FeedSection{{ID: "latest:movies", Type: "latest", Title: "最近添加 · 电影", Cards: cards, More: "lib:movies"}, {ID: "latest:classic", Type: "latest", Title: "经典电影", Cards: cards, More: "lib:classic"}}
	resumeCards := append([]plugin.CatalogCard(nil), cards[:3]...)
	for i := range resumeCards {
		resumeCards[i].PositionSec = float64(800 + i*300)
		resumeCards[i].DurationSec = 7200
	}
	p.homeSections = append(p.homeSections, plugin.FeedSection{ID: "resume", Type: "resume", Title: "继续观看", Cards: resumeCards}, plugin.FeedSection{ID: "favorites", Type: "favorites", Title: "我的收藏", Cards: cards, More: "favorites"})
	if dir != "" {
		oldSources := embyRexEnhancementTestSources
		t.Cleanup(func() { embyRexEnhancementTestSources = oldSources; p.rexEnhance.cancel() })
		for i, card := range cards[:5] {
			for _, art := range []struct{ url, key string }{{fmt.Sprintf("https://image.tmdb.org/t/p/w500/fixture-%d.jpg", i), card.PosterURL}, {fmt.Sprintf("https://image.tmdb.org/t/p/w780/fixture-%d.jpg", i), card.BackdropURL}} {
				if entry := p.img.m[art.key]; entry != nil {
					seedImage(art.url, entry.bmp)
				}
			}
		}
		embyRexEnhancementTestSources = &embyRexEnhancementSources{
			module: func(_ context.Context, spec embyRexModuleSpec) ([]byte, error) {
				var items []map[string]any
				for i, card := range cards[:5] {
					kind, title := "movie", card.Title
					if spec.ID == "on-air" {
						kind, title = "tv", fmt.Sprintf("放送布局示例 %d", i+1)
					}
					items = append(items, map[string]any{"id": card.ID, "type": "tmdb", "title": title, "mediaType": kind, "posterPath": fmt.Sprintf("/fixture-%d.jpg", i), "backdropPath": fmt.Sprintf("/fixture-%d.jpg", i), "releaseDate": fmt.Sprintf("%d-01-01", card.Year)})
				}
				return json.Marshal(map[string]any{"result": items})
			},
			calendar: func(_ context.Context, id string) (rexmeta.TVCalendar, error) {
				return rexmeta.TVCalendar{TMDBID: id, Source: "tmdb", Status: "Returning Series", Next: &rexmeta.TVEpisode{ID: 102, Name: "排期布局示例 · 下一集", AirDate: "2027-01-06", SeasonNumber: 2, EpisodeNumber: 2}, Last: &rexmeta.TVEpisode{ID: 101, Name: "排期布局示例 · 上一集", AirDate: "2026-12-30", SeasonNumber: 2, EpisodeNumber: 1}, Seasons: []rexmeta.TVSeason{{ID: 11, Name: "第一季", AirDate: "2026-01-07", SeasonNumber: 1, EpisodeCount: 8}, {ID: 12, Name: "第二季", AirDate: "2026-12-30", SeasonNumber: 2, EpisodeCount: 8}}}, nil
			},
		}
		p.rexEnhance.cancel()
		p.rexEnhance = nil
	}
	p.rexHeroIndex = 2
	p.rexHeroHold = true
	env.tt.SetSize(1600, 1000)
	export("01-home")
	play, ok := env.tt.AccessByRole(ui.RoleButton, "播放")
	if !ok || play.Bounds.H != 52 || play.Bounds.X < env.a.pageLeft()-1 || play.Bounds.Y+play.Bounds.H > 672 {
		t.Fatalf("hero playback outside spec: %v", play.Bounds)
	}
	if !env.tt.HasText("2H 49M") || !env.tt.HasText("4K · HDR") {
		t.Fatal("missing source duration or specs")
	}
	if dir == "" {
		return
	}
	clickEmbySecondary(t, env, "显示设置")
	export("01d-unified-display-settings")
	clickEmbySecondary(t, env, "显示设置")
	env.tt.Press(1200, 220)
	env.tt.Move(800, 220)
	export("01b-hero-mouse-drag")
	env.tt.Release(800, 220)
	if p.rexHeroIndex != 3 || p.top() != nil {
		t.Fatal("visual mouse swipe did not reach the next hero without navigation")
	}
	export("01c-hero-after-drag")
	p.rexHeroIndex = 2
	env.tt.Frame()
	for i, y := range []float32{700, 1300, 2100} {
		p.homeScroll.Y = y
		export(fmt.Sprintf("13-default-home-composition-%d", i+1))
	}
	p.homeScroll.Y = 0
	// This board renders the same native components used by the real shelves,
	// with user-provided art only. It is not an HTML design mock or bundled data.
	for page := 0; page < 2; page++ {
		styles := embyRexCardStyles[page*5 : page*5+5]
		board := ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Background(embyRexBg).Padding(24).Gap(20).Children(func() {
				rawText(c, "REX · 原生卡片组件 / 本地参考素材验收").FontSize(26).FontWeight(700).TextColor(white)
				for row := 0; row < 2; row++ {
					ui.Row(c.Key(fmt.Sprintf("row:%d", row))).Gap(20).Children(func() {
						for col := 0; col < 3; col++ {
							i := row*3 + col
							if i >= len(styles) {
								continue
							}
							style := styles[i]
							ui.Column(c.Key(string(style))).Width(504).Height(530).Padding(18).Gap(12).Radius(20).Background(ui.Hex("#111116")).Border(1, ui.RGBA(255, 255, 255, .12)).Children(func() {
								rawText(c, fmt.Sprintf("%02d  %s", page*5+i+1, style)).FontSize(18).FontWeight(650).TextColor(white)
								items := append([]plugin.CatalogCard(nil), cards...)
								for n := range items {
									items[n].PositionSec, items[n].DurationSec = float64(400+n*300), 7200
								}
								sec := plugin.FeedSection{Title: "精选片单", Cards: items, More: "fixture-list"}
								embyRexCardsView(c, p, "board:"+string(style), sec, 468, style, nil, func(plugin.CatalogCard) {}, func() {})
							})
						}
					})
				}
			})
		}, 1600, 1200)
		exportFrame(fmt.Sprintf("20-cards-%d", page+1), board)
	}
	env.tt.SetSize(540, 720)
	export("12-compact-home")
	env.tt.SetSize(1600, 1000)
	env.tt.Frame()
	fake.mu.Lock()
	fake.detail = plugin.WorkDetail{Card: cards[2], Description: cards[2].Description,
		PremiereDate: "2014-11-07T00:00:00Z", OfficialRating: "PG-13",
		MediaSources: rexMediaFixtureSources(), DateCreated: "2026-12-30T12:00:00Z",
		People: []plugin.WorkPerson{
			// These template portraits are layout samples, not verified film
			// credits. Production names/roles come from the same server as images.
			{ID: "51329", Name: "头像示例 A", Type: "Director", ImageURL: loadImage("person-51329", filepath.Join(widgetArt, "TemplatePreviews", "person-51329.jpg"))},
			{ID: "33676", Name: "头像示例 B", Type: "Actor", Role: "角色示例", ImageURL: loadImage("person-33676", filepath.Join(widgetArt, "TemplatePreviews", "person-33676.jpg"))},
			{ID: "976", Name: "头像示例 C", Type: "Actor", Role: "角色示例", ImageURL: loadImage("person-976", filepath.Join(widgetArt, "TemplatePreviews", "person-976.jpg"))},
			{ID: "1247604", Name: "头像示例 D", Type: "Actor", Role: "角色示例", ImageURL: loadImage("person-1247604", filepath.Join(widgetArt, "TemplatePreviews", "person-1247604.jpg"))},
		},
		Backdrops: []plugin.GalleryImage{{URL: cards[2].BackdropURL}},
		Related:   []plugin.CatalogCard{cards[1], cards[3], cards[0]},
		Variants:  []plugin.SeasonVariant{{ID: cards[1].ID, Title: cards[1].Title, PosterURL: cards[1].PosterURL, Season: "1999"}, {ID: cards[3].ID, Title: cards[3].Title, PosterURL: cards[3].PosterURL, Season: "2016"}}}
	fake.episodes = []plugin.EpisodeItem{{ID: cards[2].ID, Token: cards[2].ID, Title: "正片", Number: 1}}
	fake.mu.Unlock()
	clickEmbySecondary(t, env, "查看详情")
	env.wait(t, "movie details", func() bool { return p.player != nil && p.player.detailLoaded })
	export("02-detail")
	p.player.footScroll.Y = 480
	export("02b-detail-information")
	p.player.footScroll.Y = 960
	export("02c-detail-people-backgrounds")
	rexCompleteDetailClick(t, env, p.player, "展开媒体信息", 1000)
	sourceRect := rexCompleteDetailReveal(t, env, p.player, "选择资源版本", 1000)
	p.player.footScroll.Y = max(0, p.player.footScroll.Y+sourceRect.Y-110)
	export("02d-detail-media-information")
	rexCompleteDetailClick(t, env, p.player, "选择资源版本", 1000)
	export("02e-detail-source-picker")
	clickEmbySecondary(t, env, "音频")
	export("02f-detail-audio-picker")
	clickEmbySecondary(t, env, "关闭资源选择")
	p.player.footScroll.Y = 0
	series := cards[2]
	series.Title = "星际探索 · 测试剧集"
	series.ContentKind = "series"
	series.TMDBID = "23456"
	series.EnglishTitle = "A Journey Through Space"
	series.DurationSec = 0
	pl := p.player
	pl.detail.Card = series
	pl.detail.TotalEpisodeCount = 4
	pl.card = series
	pl.episodes = []plugin.EpisodeItem{{ID: "one", Token: "one", Title: "远行", Track: "第一季", Key: "S1E01", Number: 1, Watched: true, ThumbnailURL: series.BackdropURL}, {ID: "two", Token: "two", Title: "信号", Track: "第一季", Key: "S1E02", Number: 2, DurationSec: 2400, PositionSec: 600, ThumbnailURL: series.BackdropURL}, {ID: "three", Token: "three", Title: "星云", Track: "第一季", Key: "S1E03", Number: 3, ThumbnailURL: series.BackdropURL}, {ID: "four", Token: "four", Title: "归途", Track: "第二季", Number: 1}}
	pl.epIdx = 1
	for i := range pl.episodes {
		pl.episodes[i].Description = fmt.Sprintf("第%d集简介布局示例，内容来自本地测试夹具，并非真实剧集元数据。", i+1)
		pl.episodes[i].MediaSources = rexMediaFixtureSources()[:2]
	}
	pl.resume = 10 * time.Minute
	export("03-episodes")
	env.a.embyRexOpenProgress(p, pl)
	export("03c-watch-progress")
	pl.rexProgress.open = false
	pl.footScroll.Y = 850
	env.wait(t, "detail calendar render", func() bool {
		return env.tt.HasText("追剧日历") && strings.Contains(strings.Join(env.tt.Texts(), " "), "2027-01-06")
	})
	export("03b-detail-calendar")
	pl.footScroll.Y = 0
	env.tt.SetSize(640, 720)
	export("04-narrow")
	env.tt.SetSize(1600, 1000)
	env.a.pluginSelectRoot(pluginRootCatalog)
	env.wait(t, "catalog frame", func() bool { return p.catalog.loaded && !p.catalog.loading })
	p.catalog.items = cards
	export("05-library")
	env.tt.SetSize(1280, 820)
	env.a.pluginSelectRoot(pluginRootMine)
	env.wait(t, "settings", func() bool { return p.settings.loaded })
	export("06-settings")
	env.a.embyOpenDataSettings(p)
	export("06b-data-source-settings")
	p.settings.open = false
	env.a.pluginSelectRoot(pluginRootWatching)
	for i, card := range cards[:3] {
		p.hist.Put(plugin.HistoryEntry{VariantID: card.ID, Title: card.Title, PosterURL: card.BackdropURL, ContentKind: card.ContentKind, DurationSec: 6300, PositionSec: float64(1040 * (i + 1)), Remarks: "继续观看"})
	}
	export("07-watching")
	p.rexResLoaded, p.rexResLoading, p.rexResRemote, p.rexResSourceChosen = false, false, false, true
	p.rexResJSON, p.rexResErr = nil, ""
	env.a.pluginSelectRoot(pluginRootResources)
	env.wait(t, "embedded resource library", func() bool { return p.rexResLoaded && !p.rexResLoading })
	export("08-resources")
	// Demonstrate all actual embedded brand assets without asserting that this
	// example film is currently available on those services in any region.
	platformBoard := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(36).Gap(26).Background(embyRexBg).Children(func() {
			rawText(c, "评分与平台标志组件验收（平台为布局夹具）").FontSize(24).TextColor(white)
			env.a.embyRexWorkRatings(c, p, "marks-rating", cards[2])
			for row := 0; row < 3; row++ {
				ui.Row(c.Key(row)).Gap(32).Children(func() {
					all := []string{"Netflix", "Disney+", "HBO Max", "Apple TV+", "Prime Video", "Hulu", "爱奇艺", "腾讯视频", "优酷", "芒果TV", "哔哩哔哩"}
					for i := row * 4; i < min(len(all), (row+1)*4); i++ {
						name := all[i]
						ui.Column(c.Key(name)).Width(200).Gap(12).Children(func() {
							if bmp := embyPlatformLogoBitmap(name); bmp != nil {
								ui.Image(c, bmp).Width(160).Height(44).Fit(ui.Contain)
							}
							rawText(c, name).FontSize(12).TextColor(embyRexMuted)
						})
					}
				})
			}
		})
	}, 1000, 420)
	exportFrame("21-rating-platform-marks", platformBoard)
	env.a.pluginSelectRoot(pluginRootLocal)
	p.rexLocalTab = 1
	env.wait(t, "cache panel", func() bool { return !p.rexHealth.busy && !p.rexHealth.at.IsZero() })
	export("09b-cache-management")
	p.rexLocalTab = 2
	export("09-local")
	env.a.pluginSelectRoot(pluginRootHome)
	env.a.pluginSearchFor(p, "星际")
	env.wait(t, "search", func() bool { return p.top() != nil && p.top().search.loaded })
	p.top().search.items = []plugin.CatalogCard{cards[2]}
	export("10-search")
	env.a.pluginSelectRoot(pluginRootHome)
	fake.mu.Lock()
	fake.episodes = pl.episodes
	fake.detail = pl.detail
	fake.stream = plugin.ResolvedStream{StreamURL: "fixture.mp4", URLKind: "mp4", Lines: []plugin.LineOption{{ID: "main", Label: "原片", URL: "fixture.mp4"}, {ID: "second", Label: "备用", URL: "second.mp4"}}}
	fake.mu.Unlock()
	env.a.pluginOpenCardWithPlayback(p, series, true)
	env.wait(t, "player stage", func() bool { return p.player != nil && p.player.pl.vp != nil && !p.player.loading })
	if !p.player.paused {
		env.a.pluginTogglePlayFor(p)
	}
	p.player.drawerOpen = true
	export("11-player")
	p.player.drawerOpen = false
	env.tt.Frame()
	clickEmbySecondary(t, env, "播放设置")
	export("11b-player-settings")
	env.tt.Key(0, ui.KeyEscape)
	env.tt.SetSize(680, 520)
	export("11c-player-compact")
	env.tt.SetSize(1280, 820)
	pl = p.player
	pl.remoteSkip.cancel()
	pl.remoteSkip.start("tv|23456|1|2")
	pl.remoteSkip.finish("tv|23456|1|2", embySkipMark{HasIntro: true, HasIntroStart: true, IntroStart: 20 * time.Second, IntroEnd: 70 * time.Second, HasCredits: true, CreditsStart: 1300 * time.Second}, nil)
	env.lastVideo().setPos(30 * time.Second)
	pl.skip = dramaSkip{}
	env.a.clear = false
	env.a.embyOnlineAutoSkip = false
	// The skip affordance deliberately yields while the seek-bar preview is
	// hovered. Move away from the controls used by the preceding screenshot.
	env.tt.Move(640, 300)
	env.tt.Frame()
	if !env.tt.HasText("跳过片头") {
		t.Fatalf("skip render not actionable: status=%+v pos=%v dur=%v loading=%v finished=%v", pl.remoteSkip.status(), pl.at(), pl.duration(), pl.loading, pl.finished)
	}
	export("11d-online-skip-button")
	// Render the no-key branch with deterministic metadata and local artwork;
	// this is a UI acceptance fixture, not evidence of an online catalogue.
	p.rexEnhance.cancel()
	p.rexEnhance = nil
	embyRexEnhancementTestSources = &embyRexEnhancementSources{
		module: func(context.Context, embyRexModuleSpec) ([]byte, error) { return nil, rexmeta.ErrTMDBNotConfigured },
		public: func(_ context.Context, section string) (rexmeta.PublicDiscovery, error) {
			out := rexmeta.PublicDiscovery{Source: "trakt", Title: "公开片单样本"}
			if section != "weekly" {
				return out, nil
			}
			for i, card := range cards[:5] {
				kind, title := "movie", card.Title
				out.Items = append(out.Items, rexmeta.DiscoveryItem{ID: card.ID, TMDBID: card.ID, Source: "trakt", Kind: kind, Title: title, Year: card.Year, Poster: fmt.Sprintf("https://image.tmdb.org/t/p/w500/fixture-%d.jpg", i)})
			}
			return out, nil
		},
	}
	embyInstallLibraryTestPlugin(env.a, p, func(_ context.Context, req plugin.LibraryMatchRequest) (plugin.LibraryMatchResult, error) {
		result := plugin.LibraryMatchResult{Scope: "render-library", LibraryRevision: "render-v1"}
		for _, ref := range req.Refs {
			match := plugin.LibraryIdentityMatch{Key: ref.Key, Status: "unmatched"}
			if ref.Kind == "movie" {
				for _, card := range cards[:5] {
					if card.ID == ref.TMDBID {
						card.TMDBID = ref.TMDBID
						card.ID = "native-" + card.ID
						match.Status = "exact"
						match.Cards = []plugin.CatalogCard{card}
						break
					}
				}
			}
			result.Matches = append(result.Matches, match)
		}
		return result, nil
	})
	p.homeSections = nil
	state := env.a.embyRexEnhancements(p)
	state.cache = nil
	for i := range cards[:5] {
		loadImage(fmt.Sprintf("https://image.tmdb.org/t/p/w500/fixture-%d.jpg", i), filepath.Join(artDir, "showcase-movie-"+posters[i]+".jpg"))
	}
	for _, spec := range embyRexDefaultModules {
		state.moduleShelf(spec, true)
	}
	state.jobs.Wait()
	for _, spec := range embyRexDefaultModules {
		shelf := state.moduleShelf(spec, false)
		state.librarySection(spec, shelf.Items, false)
	}
	state.libraryMatch.jobs.Wait()
	publicBoard := ui.NewTester(func(c *ui.Context) {
		ui.Scroll(c).Fill().Scrollbars(false).Background(embyRexBg).Padding(24).Children(func() {
			rawText(c, "模块候选已精确匹配本库 · 原生布局夹具").FontSize(14).TextColor(embyRexMuted)
			env.a.embyRexModuleHome(c, p, 1552)
		})
	}, 1600, 560)
	exportFrame("14-library-integrated-recommendations", publicBoard)
	if !publicBoard.HasText("本周趋势") || publicBoard.HasText("Trakt 热门电影") {
		t.Fatal("module/library fixture did not render its native weekly results")
	}
	// Feed the same renderer a complete, non-repeating set of fixture identities.
	// These sample associations are neither a release schedule nor real credits.
	artwork, err := filepath.Glob(filepath.Join(artDir, "showcase-art-*.jpg"))
	if err != nil || len(artwork) < 40 {
		t.Fatal("need local reference backdrops")
	}
	covers, err := filepath.Glob(filepath.Join(artDir, "showcase-movie-*.jpg"))
	if err != nil || len(covers) < 40 {
		t.Fatal("need local reference posters")
	}
	var mockWorks []plugin.CatalogCard
	for i := range 40 {
		card := plugin.CatalogCard{ID: fmt.Sprintf("sample-%d", i), Title: fmt.Sprintf("片单示例 %02d", i+1), ContentKind: "movie", Year: 2026, BackdropURL: loadImage(fmt.Sprintf("section-wide-%d", i), artwork[i]), PosterURL: loadImage(fmt.Sprintf("section-poster-%d", i), covers[i])}
		if i < 4 {
			card.PositionSec, card.DurationSec = float64(i+1)*550, 3900
		}
		if i >= 11 && i < 16 || i >= 28 {
			card.ContentKind = "series"
		}
		mockWorks = append(mockWorks, card)
	}
	sample := []plugin.FeedSection{{Type: "resume", Cards: mockWorks[:4]}, {Type: "latest", Title: "不能出现在首页的库名", Cards: mockWorks[16:20]}}
	selected := map[string]plugin.FeedSection{"now-playing": {Type: "cinema", Cards: mockWorks[4:11]}, "on-air": {Type: "rex-calendar", Cards: mockWorks[11:16]}, "weekly": {Type: "weekly", Cards: mockWorks[20:28]}, "anime-today": {Type: "daily-animation", Cards: mockWorks[28:40]}}
	var nav []plugin.EmbyHomeFacet
	for i, id := range []string{"51329", "33676", "976", "1247604"} {
		nav = append(nav, plugin.EmbyHomeFacet{Kind: "person", ID: id, Name: fmt.Sprintf("人物示例 %d", i+1), ImageURL: "person-" + id, Cards: mockWorks[i : i+2]})
	}
	for i, name := range []string{"动作", "剧情", "冒险", "悬疑", "科幻", "喜剧", "动画", "纪录片"} {
		nav = append(nav, plugin.EmbyHomeFacet{Kind: "genre", ID: name, Name: name, Cards: mockWorks[i+11 : i+14]})
	}
	for i, name := range []string{"光影工作室", "海岸影业", "森林映画", "长夜电影", "山河制作", "晴空影业"} {
		nav = append(nav, plugin.EmbyHomeFacet{Kind: "studio", ID: name, Name: name, Cards: mockWorks[i : i+3]})
	}
	model := embyHomeProject(sample, selected, embyHomeFacetCache{rows: nav}, "2026-12-31")
	for _, sz := range [][2]int{{1440, 3280}, {510, 3080}} {
		w, h := sz[0], sz[1]
		tt := ui.NewTester(func(c *ui.Context) {
			ui.Scroll(c).Fill().Scrollbars(false).Padding(24).Gap(20).Background(embyRexBg).Children(func() {
				rawText(c, "本地素材 · 十栏布局示例").FontSize(13).TextColor(embyRexMuted)
				env.a.embyHomeRender(c, p, state, model, float32(w-48))
			})
		}, w, h)
		exportFrame(fmt.Sprintf("15-ten-rows-%d", w), tt)
		for _, row := range embyHomeRows {
			if !tt.HasText(row.title) {
				t.Fatalf("missing %s", row.title)
			}
		}
		if tt.HasText("不能出现在首页的库名") {
			t.Fatal("raw library title escaped")
		}
	}
}
