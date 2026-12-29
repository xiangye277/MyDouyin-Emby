package app

import (
	"image"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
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
	p.manifest.Version = "0.1.7"
	load := func(name string) string {
		if dir != "" {
			f, err := os.Open(filepath.Join(artDir, "showcase-"+name+".jpg"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			img, _, err := image.Decode(f)
			if err != nil {
				t.Fatal(err)
			}
			p.img.m[name] = &picture{bmp: ui.NewBitmap(img), url: name}
		}
		return name
	}
	export := func(page string) {
		t.Helper()
		env.tt.Frame()
		env.tt.Frame()
		if dir == "" {
			return
		}
		f, err := os.Create(filepath.Join(dir, page+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, env.tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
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
	cards[2].Directors = []string{"克里斯托弗·诺兰"}
	cards[2].Actors = []string{"马修·麦康纳", "安妮·海瑟薇", "杰西卡·查斯坦"}
	p.homeSections = []plugin.FeedSection{{ID: "latest:movies", Type: "latest", Title: "最近添加 · 电影", Cards: cards, More: "lib:movies"}, {ID: "latest:classic", Type: "latest", Title: "经典电影", Cards: cards, More: "lib:classic"}}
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
	env.tt.SetSize(540, 720)
	export("12-compact-home")
	env.tt.SetSize(1600, 1000)
	env.tt.Frame()
	fake.mu.Lock()
	fake.detail = plugin.WorkDetail{Card: cards[2], Variants: []plugin.SeasonVariant{{ID: cards[1].ID, Title: cards[1].Title, PosterURL: cards[1].PosterURL, Season: "1999"}, {ID: cards[3].ID, Title: cards[3].Title, PosterURL: cards[3].PosterURL, Season: "2016"}}}
	fake.episodes = []plugin.EpisodeItem{{ID: "film", Token: "film", Title: "正片", Number: 1}}
	fake.mu.Unlock()
	clickEmbySecondary(t, env, "查看详情")
	env.wait(t, "movie details", func() bool { return p.player != nil && p.player.detailLoaded })
	export("02-detail")
	series := cards[2]
	series.Title = "星际探索 · 测试剧集"
	series.ContentKind = "series"
	series.EnglishTitle = "A Journey Through Space"
	series.DurationSec = 0
	pl := p.player
	pl.detail = plugin.WorkDetail{Card: series}
	pl.card = series
	pl.episodes = []plugin.EpisodeItem{{ID: "one", Token: "one", Title: "远行", Track: "第一季", Key: "S1E01", Number: 1, Watched: true, ThumbnailURL: series.BackdropURL}, {ID: "two", Token: "two", Title: "信号", Track: "第一季", Key: "S1E02", Number: 2, DurationSec: 2400, PositionSec: 600, ThumbnailURL: series.BackdropURL}, {ID: "three", Token: "three", Title: "星云", Track: "第一季", Key: "S1E03", Number: 3, ThumbnailURL: series.BackdropURL}, {ID: "four", Token: "four", Title: "归途", Track: "第二季", Number: 1}}
	pl.epIdx = 1
	pl.resume = 10 * time.Minute
	export("03-episodes")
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
	env.a.pluginSelectRoot(pluginRootWatching)
	for i, card := range cards[:3] {
		p.hist.Put(plugin.HistoryEntry{VariantID: card.ID, Title: card.Title, PosterURL: card.BackdropURL, ContentKind: card.ContentKind, DurationSec: 6300, PositionSec: float64(1040 * (i + 1)), Remarks: "继续观看"})
	}
	export("07-watching")
	showRexResourceFixture(env, p)
	export("08-resources")
	env.a.pluginSelectRoot(pluginRootLocal)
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
}
