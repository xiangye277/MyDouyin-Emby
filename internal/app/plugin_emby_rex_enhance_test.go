package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
	"douyin/internal/rexmeta"
)

func rexEnhancementSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(giveUp):
		t.Fatal("enhancement did not reach its gate")
	}
}

func rexEnhancementTestInstall(t *testing.T, sources embyRexEnhancementSources) {
	t.Helper()
	old := embyRexEnhancementTestSources
	embyRexEnhancementTestSources = &sources
	t.Cleanup(func() { embyRexEnhancementTestSources = old })
}

func TestEmbyRexDiscoveryStrictIdentitiesAndImages(t *testing.T) {
	raw := []byte(`{"result":[
	{"id":"empty","type":"text","title":"暂无更新"},
	{"id":42,"tmdbId":42,"type":"tmdb","mediaType":"movie","title":"真实片名","posterPath":"/valid.jpg","backdropPath":"/wide.jpg","releaseDate":"2020-01-02"},
	{"id":"42","type":"tmdb","mediaType":"movie","title":"同ID重复"},
	{"id":"42","type":"tmdb","mediaType":"tv","title":"同数字不同类型","posterPath":"https://private.invalid/secret","backdropPath":"https://image.tmdb.org@private.invalid/wide.jpg"},
	{"id":"movie.43","tmdbId":44,"type":"tmdb","mediaType":"movie","title":"身份冲突"},
	{"id":"https://private.invalid","type":"tmdb","mediaType":"movie","title":"URL不是身份"},
	{"id":44,"type":"tmdb","mediaType":"movie","title":"","posterPath":"/a.jpg"},
	{"id":45,"type":"tmdb","mediaType":"person","title":"不是作品"},
	{"id":"movie.46","type":"tmdb","mediaType":"movie","title":"规范化身份","posterPath":"https://image.tmdb.org/t/p/w500/%2e%2e/private","releaseDate":"2027-02-30"}
	]}`)
	items, err := embyRexDiscoveryItems(raw)
	if err != nil || len(items) != 3 || items[0].ID != "42" || items[0].Poster != "https://image.tmdb.org/t/p/w500/valid.jpg" || items[0].Backdrop != "https://image.tmdb.org/t/p/w780/wide.jpg" || items[0].Date != "2020-01-02" || items[1].Kind != "tv" || items[1].Poster != "" || items[1].Backdrop != "" || items[2].ID != "46" || items[2].Poster != "" || items[2].Date != "" {
		t.Fatalf("strict cards=%+v error=%v", items, err)
	}
	for _, body := range []string{`{}`, `{"result":{}}`, `not json`, `{"result":[{"id":"error","type":"text","title":"加载异常"}]}`} {
		if _, err := embyRexDiscoveryItems([]byte(body)); err == nil {
			t.Fatalf("accepted malformed response %s", body)
		}
	}
}

func TestEmbyRexEnhancementRealModulesIndependentBoundedAndCached(t *testing.T) {
	changed, blocked := make(chan struct{}, 10), make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	open := func() { once.Do(func() { close(release) }) }
	var active, maximum, calls atomic.Int32
	run := embyHomeModuleRunner(func(_ context.Context, path string, params map[string]any) (any, error) {
		switch path {
		case "/movie/now_playing":
			if params["region"] != "CN" {
				t.Error("module leaked US default instead of configured region")
			}
		case "/trending/all/week":
		case "/tv/on_the_air":
			if params["timezone"] != embyHomeZone {
				t.Error("time zone missing")
			}
		case "/discover/tv":
			if params["with_genres"] != "16" || params["air_date.gte"] != "2026-12-31" || params["air_date.lte"] != "2026-12-31" {
				t.Errorf("not the current animation day: %+v", params)
			}
		default:
			return nil, fmt.Errorf("unexpected path %s", path)
		}
		item := map[string]any{"id": 42, "media_type": "movie", "title": "测试电影", "name": "测试剧集", "poster_path": "/real.jpg", "backdrop_path": "/real-wide.jpg", "release_date": "2026-01-01", "first_air_date": "2026-01-01"}
		return map[string]any{"results": []any{item}}, nil
	}, "CN", func() time.Time { return time.Date(2026, 12, 30, 19, 0, 0, 0, time.UTC) })
	s := newEmbyRexEnhancementState(embyRexEnhancementSources{module: func(ctx context.Context, spec embyRexModuleSpec) ([]byte, error) {
		calls.Add(1)
		n := active.Add(1)
		for {
			old := maximum.Load()
			if n <= old || maximum.CompareAndSwap(old, n) {
				break
			}
		}
		defer active.Add(-1)
		if spec.ID == "weekly" {
			blocked <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return run(ctx, spec)
	}}, func() { changed <- struct{}{} })
	t.Cleanup(func() { open(); s.cancel(); s.jobs.Wait() })
	for _, spec := range embyRexDefaultModules {
		if !s.moduleShelf(spec, false).Loading {
			t.Fatal("module did not schedule independently")
		}
	}
	rexEnhancementSignal(t, blocked)
	rexEnhancementSignal(t, changed)
	rexEnhancementSignal(t, changed)
	rexEnhancementSignal(t, changed)
	if !s.moduleShelf(embyRexDefaultModules[1], false).Loading || len(s.moduleShelf(embyRexDefaultModules[0], false).Items) != 1 || len(s.moduleShelf(embyRexDefaultModules[2], false).Items) != 1 {
		t.Fatal("one held source blocked other rows")
	}
	for range 20 {
		for _, spec := range embyRexDefaultModules {
			s.moduleShelf(spec, false)
		}
	}
	if calls.Load() != 4 || maximum.Load() > 2 {
		t.Fatalf("calls=%d peak=%d", calls.Load(), maximum.Load())
	}
	open()
	s.jobs.Wait()
	for _, spec := range embyRexDefaultModules {
		if shelf := s.moduleShelf(spec, false); shelf.Loading || len(shelf.Items) != 1 {
			t.Fatalf("shelf=%+v", shelf)
		} else if spec.ID == "weekly" {
			if shelf.Items[0].ID != "42" || shelf.Items[0].Kind != "movie" || shelf.Items[0].Title != "" {
				t.Fatal("typed weekly ID was lost or an external title was invented")
			}
		} else if shelf.Items[0].Backdrop != "https://image.tmdb.org/t/p/w780/real-wide.jpg" {
			t.Fatalf("real module backdrop was dropped: %+v", shelf.Items[0])
		}
	}
	if calls.Load() != 4 {
		t.Fatal("successful shelves did not cache")
	}
}

func TestEmbyRexDiscoveryRolesAndBackdropSafety(t *testing.T) {
	wantRoles := []string{"cinema", "weekly", "rex-calendar", "daily-animation"}
	wantStyles := []embyRexCardStyle{rexPoster, rexList, rexLandscape, rexWall}
	items := []embyRexDiscoveryItem{{ID: "42", Kind: "movie", Title: "真实横图", Poster: embyRexDiscoveryPoster("/poster.jpg"), Backdrop: embyRexDiscoveryBackdrop("/wide.jpg")}, {ID: "43", Kind: "movie", Title: "仅有竖海报", Poster: embyRexDiscoveryPoster("/poster2.jpg")}}
	for i, spec := range embyRexDefaultModules {
		sec := embyRexDiscoverySection(spec, items)
		style := (embyRexDisplayPrefs{}).cardStyle(sec, false)
		if sec.Type != wantRoles[i] || style != wantStyles[i] {
			t.Fatalf("%s role=%s style=%s", spec.ID, sec.Type, style)
		}
		shown := embyRexDiscoveryForStyle(sec, style)
		if shown.Cards[0].BackdropURL != items[0].Backdrop || shown.Cards[1].BackdropURL != "" || ((style == rexList || style == rexLandscape) && shown.Cards[1].PosterURL != "") || sec.Cards[1].PosterURL == "" {
			t.Fatal("missing backdrop fell back to a cropped poster or source was mutated")
		}
		if poster := embyRexDiscoveryForStyle(sec, rexPoster); poster.Cards[1].PosterURL != items[1].Poster {
			t.Fatal("global poster override lost genuine poster")
		}
		g := embyRexSizedCardLayout(style, 1200, "")
		switch style {
		case rexFeature:
			if g.group != 1 || g.height != g.imageHeight || math.Abs(float64(g.imageHeight/g.width-9.0/16)) > .001 {
				t.Fatalf("feature shape=%+v", g)
			}
		case rexList:
			if g.group != 4 || g.imageHeight != 0 || g.height < 4*58 {
				t.Fatalf("list shape=%+v", g)
			}
		case rexLandscape:
			if g.group != 1 || g.height <= g.imageHeight || math.Abs(float64(g.imageHeight/g.width-9.0/16)) > .001 {
				t.Fatalf("landscape shape=%+v", g)
			}
		}
	}
	for _, bad := range []string{"https://127.0.0.1/wide.jpg", "http://image.tmdb.org/t/p/w780/a.jpg", "https://image.tmdb.org:443/t/p/w780/a.jpg", "https://image.tmdb.org/t/p/w780/a.jpg?api_key=x", "https://image.tmdb.org/t/p/w780/%2e%2e/private", "https://image.tmdb.org/t/p/w780/../private", "https://image.tmdb.org/t/p/w500/poster.jpg", "file:///private"} {
		if embyRexDiscoveryBackdrop(bad) != "" {
			t.Fatalf("accepted backdrop %q", bad)
		}
	}
}

func TestEmbyRexEnhancementDefaultRoleShapes(t *testing.T) {
	// First create an ordinary offline fixture, then seed in-memory images before
	// activating sources. No fixture URL can accidentally issue a real request.
	env, p, _ := rexHomeFixture(t, nil)
	rexEnhancementTestInstall(t, embyRexEnhancementSources{module: func(_ context.Context, spec embyRexModuleSpec) ([]byte, error) {
		rows := make([]map[string]any, 4)
		base := map[string]int{"now-playing": 100, "weekly": 200, "on-air": 300, "anime-today": 400}[spec.ID]
		for i := range rows {
			rows[i] = map[string]any{"id": base + i, "type": "tmdb", "mediaType": onOff(base >= 300, "tv", "movie"), "title": "External candidate", "posterPath": "/shape-poster.jpg", "backdropPath": "/shape-wide.jpg"}
		}
		return json.Marshal(map[string]any{"result": rows})
	}})
	posterURL, wideURL := embyRexDiscoveryPoster("/shape-poster.jpg"), embyRexDiscoveryBackdrop("/shape-wide.jpg")
	embyInstallLibraryTestPlugin(env.a, p, func(_ context.Context, req plugin.LibraryMatchRequest) (plugin.LibraryMatchResult, error) {
		result := embyLibraryTestResult(req, "fixture-scope", "fixture-libraries")
		for i := range result.Matches {
			card := &result.Matches[i].Cards[0]
			var id int
			_, _ = fmt.Sscan(card.TMDBID, &id)
			section := map[int]string{1: "now-playing", 2: "weekly", 3: "on-air", 4: "anime-today"}[id/100]
			card.Title = fmt.Sprintf("%s-shape-%d", section, id%100)
			card.PosterURL, card.BackdropURL = posterURL, wideURL
		}
		return result, nil
	})
	p.img.m[posterURL] = &picture{bmp: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 200, 300))), url: posterURL}
	p.img.m[wideURL] = &picture{bmp: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 640, 360))), url: wideURL}
	p.rexEnhance.cancel()
	p.rexEnhance = nil
	t.Cleanup(func() { p.rexEnhance.cancel() })
	env.tt.SetSize(1600, 2400)
	env.wait(t, "four scheduled module rows", func() bool {
		return env.tt.HasText("now-playing-shape-0") && env.tt.HasText("weekly-shape-3") && env.tt.HasText("on-air-shape-0") && env.tt.HasText("anime-today-shape-0")
	})
	var bounds []ui.Rect
	for _, label := range []string{"now-playing-shape-0", "weekly-shape-0", "on-air-shape-0"} {
		button, ok := env.tt.AccessByRole(ui.RoleButton, label)
		if !ok {
			t.Fatalf("missing shaped card %s", label)
		}
		bounds = append(bounds, button.Bounds)
	}
	if bounds[0].W >= bounds[0].H || bounds[1].H >= bounds[2].H || bounds[2].W <= bounds[2].H {
		t.Fatalf("roles collapsed to one shape: poster/list/landscape=%v", bounds)
	}
	if picture := p.img.m[wideURL]; picture == nil || picture.bmp == nil {
		t.Fatal("actual backdrop fixture was not available to wide layouts")
	}
}

func TestEmbyRexCalendarDeduplicatesAndRetriesOnlyExpiredFailures(t *testing.T) {
	started, release := make(chan struct{}, 1), make(chan struct{})
	var once sync.Once
	open := func() { once.Do(func() { close(release) }) }
	var calls atomic.Int32
	s := newEmbyRexEnhancementState(embyRexEnhancementSources{calendar: func(ctx context.Context, id string) (rexmeta.TVCalendar, error) {
		n := calls.Add(1)
		if n == 1 {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return rexmeta.TVCalendar{}, ctx.Err()
			}
		}
		if n == 2 {
			return rexmeta.TVCalendar{}, errors.New("unsafe upstream error https://secret.invalid?api_key=private")
		}
		return rexmeta.TVCalendar{TMDBID: id, Source: "tmdb", Next: &rexmeta.TVEpisode{ID: 7, SeasonNumber: 2, EpisodeNumber: 3, AirDate: "2027-01-04"}, Seasons: []rexmeta.TVSeason{{ID: 2, SeasonNumber: 2, AirDate: "2026-12-01"}}}, nil
	}}, nil)
	t.Cleanup(func() { open(); s.cancel(); s.jobs.Wait() })
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	for range 20 {
		if !s.calendarSnapshot("42", false).Loading {
			t.Fatal("calendar did not start")
		}
	}
	rexEnhancementSignal(t, started)
	if calls.Load() != 1 {
		t.Fatal("same-ID request was duplicated")
	}
	open()
	s.jobs.Wait()
	cached := s.calendarSnapshot("42", false)
	if cached.Data.Next == nil || cached.Loading || calls.Load() != 1 {
		t.Fatalf("cache=%+v calls=%d", cached, calls.Load())
	}
	cached.Data.Next.AirDate = "mutated"
	cached.Data.Seasons[0].AirDate = "mutated"
	if fresh := s.calendarSnapshot("42", false); fresh.Data.Next.AirDate == "mutated" || fresh.Data.Seasons[0].AirDate == "mutated" {
		t.Fatal("snapshot exposed mutable cache")
	}
	now = now.Add(11 * time.Minute)
	s.calendarSnapshot("42", false)
	s.jobs.Wait()
	failed := s.calendarSnapshot("42", false)
	if calls.Load() != 2 || failed.Error != "metadata_request_failed" || failed.Data.Next == nil {
		t.Fatalf("stale failure=%+v calls=%d", failed, calls.Load())
	}
	for range 20 {
		s.calendarSnapshot("42", false)
	}
	if calls.Load() != 2 {
		t.Fatal("failed source hammered inside negative TTL")
	}
	now = now.Add(61 * time.Second)
	s.calendarSnapshot("42", false)
	s.jobs.Wait()
	if calls.Load() != 3 || s.calendarSnapshot("42", false).Error != "" {
		t.Fatal("expired failure did not retry")
	}
}

func TestEmbyRexEnhancementCanceledLateResultsCannotRepopulate(t *testing.T) {
	started, release := make(chan struct{}, 1), make(chan struct{})
	var once sync.Once
	open := func() { once.Do(func() { close(release) }) }
	var notifications atomic.Int32
	s := newEmbyRexEnhancementState(embyRexEnhancementSources{module: func(context.Context, embyRexModuleSpec) ([]byte, error) {
		started <- struct{}{}
		<-release
		return []byte(`{"result":[{"id":42,"type":"tmdb","mediaType":"movie","title":"旧账号晚结果"}]}`), nil
	}}, func() { notifications.Add(1) })
	t.Cleanup(func() { open(); s.cancel(); s.jobs.Wait() })
	s.moduleShelf(embyRexDefaultModules[0], false)
	rexEnhancementSignal(t, started)
	s.cancel()
	open()
	s.jobs.Wait()
	if len(s.moduleShelf(embyRexDefaultModules[0], false).Items) != 0 || notifications.Load() != 0 {
		t.Fatal("canceled state repopulated")
	}
}

func TestEmbyRexEnhancementAccountAndInstanceInvalidate(t *testing.T) {
	rexEnhancementTestInstall(t, embyRexEnhancementSources{})
	p := &pluginApp{id: "emby", inst: newFakeEmbyDesktopPlugin()}
	a := &app{}
	first := a.embyRexEnhancements(p)
	p.rexAccountGen++
	second := a.embyRexEnhancements(p)
	if first == second || first.ctx.Err() == nil || first.current(p) {
		t.Fatal("account switch retained old metadata state")
	}
	p.inst = newFakeEmbyDesktopPlugin()
	third := a.embyRexEnhancements(p)
	defer third.cancel()
	if second == third || second.ctx.Err() == nil || second.current(p) {
		t.Fatal("new plugin instance reused old metadata state")
	}
}

func TestEmbyRexEnhancementOrdinaryUITestsAreOffline(t *testing.T) {
	old := embyRexEnhancementTestSources
	embyRexEnhancementTestSources = nil
	t.Cleanup(func() { embyRexEnhancementTestSources = old })
	a, p := &app{}, &pluginApp{id: "emby", inst: newFakeEmbyDesktopPlugin()}
	s := a.embyRexEnhancements(p)
	defer s.cancel()
	if !s.disabled || s.moduleShelf(embyRexDefaultModules[0], false).Loading || s.calendarSnapshot("42", false).Loading {
		t.Fatal("ordinary UI fixture issued metadata requests")
	}
}

func TestEmbyRexEnhancementDefaultHomeOpensExactLibraryCard(t *testing.T) {
	rexEnhancementTestInstall(t, embyRexEnhancementSources{module: func(_ context.Context, spec embyRexModuleSpec) ([]byte, error) {
		if spec.ID != "now-playing" {
			return []byte(`{"result":[]}`), nil
		}
		return []byte(`{"result":[{"id":42,"type":"tmdb","mediaType":"movie","title":"模块推荐样例"}]}`), nil
	}})
	env, p, fake := rexHomeFixture(t, nil)
	embyInstallLibraryTestPlugin(env.a, p, func(_ context.Context, req plugin.LibraryMatchRequest) (plugin.LibraryMatchResult, error) {
		result := embyLibraryTestResult(req, "fixture-scope", "fixture-libraries")
		for i := range result.Matches {
			result.Matches[i].Cards[0].Title = "本库推荐样例"
		}
		return result, nil
	})
	p.rexEnhance.cancel()
	p.rexEnhance = nil
	t.Cleanup(func() { p.rexEnhance.cancel() })
	env.tt.SetSize(1280, 1400)
	env.wait(t, "exact library module recommendation", func() bool { return env.tt.HasText("本库推荐样例") })
	if env.tt.HasText("模块推荐样例") || env.tt.HasText("来自内嵌模块与公开元数据 · 点击作品在媒体库查找") {
		t.Fatal("external candidate title or source instructions leaked into default home")
	}
	if len(p.homeSections) != 0 && len(p.homeSections[0].Cards) != 0 {
		t.Fatal("module projection mutated the critical base feed")
	}
	if err := env.tt.Click("本库推荐样例"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "native library detail", func() bool {
		return p.top() != nil && p.top().kind == pluginPagePlayer && p.player != nil && p.player.card.ID == "library-movie-42"
	})
	if p.top().query != "" {
		t.Fatal("exact match was routed through title search")
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.resolveCalls) != 0 {
		t.Fatal("opening native details unexpectedly started playback")
	}
}

func TestEmbyRexEnhancementDoesNotBlockLocalHome(t *testing.T) {
	started, release := make(chan struct{}, 4), make(chan struct{})
	var once sync.Once
	open := func() { once.Do(func() { close(release) }) }
	t.Cleanup(open)
	rexEnhancementTestInstall(t, embyRexEnhancementSources{module: func(ctx context.Context, _ embyRexModuleSpec) ([]byte, error) {
		started <- struct{}{}
		select {
		case <-release:
			return []byte(`{"result":[]}`), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}})
	env, p, _ := rexHomeFixture(t, []plugin.CatalogCard{{ID: "library-home", Title: "本地影库已可用", ContentKind: "movie"}})
	t.Cleanup(func() {
		open()
		if p.rexEnhance != nil {
			p.rexEnhance.cancel()
			p.rexEnhance.jobs.Wait()
		}
	})
	rexEnhancementSignal(t, started)
	for range 5 {
		env.tt.Frame()
	}
	if !p.homeLoaded || p.homeLoading || p.homeErr != "" || !env.tt.HasText("本地影库已可用") || len(p.homeSections[0].Cards) != 1 {
		t.Fatal("background metadata blocked or replaced local home")
	}
}

func TestEmbyRexEnhancementMissingCredentialRemainsInHealthState(t *testing.T) {
	rexEnhancementTestInstall(t, embyRexEnhancementSources{module: func(context.Context, embyRexModuleSpec) ([]byte, error) { return nil, rexmeta.ErrTMDBNotConfigured }})
	env, p, _ := rexHomeFixture(t, nil)
	t.Cleanup(func() { p.rexEnhance.cancel() })
	env.wait(t, "background source health state", func() bool {
		return p.rexEnhance != nil && p.rexEnhance.missing() && p.rexEnhance.moduleShelf(embyRexDefaultModules[0], false).Error == "tmdb_not_configured"
	})
	for _, text := range env.tt.Texts() {
		if text == "配置 TMDB 数据接口后可加载推荐与追剧日历" || strings.Contains(text, "此推荐来源暂时不可用") || strings.Contains(text, "公开数据源") {
			t.Fatal("metadata configuration/error banner leaked into the native-only home")
		}
	}
}

func TestEmbyRexEnhancementDetailActualCalendarAndSubscriptionCache(t *testing.T) {
	var calls atomic.Int32
	rexEnhancementTestInstall(t, embyRexEnhancementSources{
		module: func(context.Context, embyRexModuleSpec) ([]byte, error) { return []byte(`{"result":[]}`), nil },
		calendar: func(_ context.Context, id string) (rexmeta.TVCalendar, error) {
			calls.Add(1)
			return rexmeta.TVCalendar{TMDBID: id, Source: "tmdb", Status: "Returning Series", Next: &rexmeta.TVEpisode{ID: 7, SeasonNumber: 2, EpisodeNumber: 3, AirDate: "2027-01-04", Name: "下一集样例"}, Last: &rexmeta.TVEpisode{ID: 6, SeasonNumber: 2, EpisodeNumber: 2, AirDate: "2026-12-28"}, Seasons: []rexmeta.TVSeason{{ID: 2, Name: "第二季", SeasonNumber: 2, AirDate: "2026-12-21"}}}, nil
		},
	})
	card := plugin.CatalogCard{ID: "emby-series", Title: "日历样例", ContentKind: "series", TMDBID: "42"}
	env, p, _ := rexCompleteDetailFixture(t, plugin.WorkDetail{Card: card}, []plugin.EpisodeItem{{ID: "ep", Token: "ep", Number: 1, Title: "可播放第一集"}})
	t.Cleanup(func() { p.rexEnhance.cancel() })
	env.wait(t, "real next last season dates", func() bool { return env.tt.HasText("下一集 · S2E3 · 2027-01-04 · 下一集样例") })
	for _, text := range []string{"上次播出 · S2E2 · 2026-12-28", "第二季 · 首播 2026-12-21", "来源：TMDB · 播出日期不代表媒体库已上架"} {
		if !env.tt.HasText(text) {
			t.Fatalf("missing calendar field %q", text)
		}
	}
	rows := env.a.embyRexSubscribedCalendar(p, []plugin.WatchlistEntry{{ID: card.ID, Source: "emby", TMDBID: "42", Title: card.Title}, {ID: "second-library-id", Source: "emby", TMDBID: "42"}})
	if len(rows) != 2 || rows[0].ID != card.ID || rows[0].Date != "2027-01-04" || calls.Load() != 1 || p.rexCalendarLoading {
		b, _ := json.Marshal(rows)
		t.Fatalf("subscription cache=%s calls=%d", b, calls.Load())
	}
}
