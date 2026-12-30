package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/plugin"
	"douyin/internal/rexmeta"
	"github.com/egoist/mygo/ui"
)

func TestEmbyRexHomeTenRolesAndNativeDedupe(t *testing.T) {
	want := []string{"继续观看", "正在热映", "正在播出", "沉浸探索", "本周趋势", "今日动漫", "热门人物", "播出平台", "分类浏览", "电影公司"}
	var names []string
	for _, role := range embyHomeRows {
		names = append(names, role.title)
	}
	if !slices.Equal(names, want) {
		t.Fatalf("home order: %v", names)
	}
	film := plugin.CatalogCard{ID: "film", ContentKind: "movie", Title: "A", TMDBID: "42", Genres: []string{"喜剧", "冒险"}}
	series := plugin.CatalogCard{ID: "show", ContentKind: "series", Title: "B", TMDBID: "42"}
	copy := film
	copy.ID = "film-copy"
	base := []plugin.FeedSection{{ID: "latest:films", Type: "latest", Title: "最近添加 · 喜剧片", Cards: []plugin.CatalogCard{film, series, {ID: "native", Title: "C", ContentKind: "movie"}}}, {Type: "nextup", Cards: []plugin.CatalogCard{{ID: "next", WorkID: "one-show"}}}, {Type: "resume", Cards: []plugin.CatalogCard{{ID: "resume", WorkID: "one-show", PositionSec: 112}}}}
	matched := map[string]plugin.FeedSection{"now-playing": {Cards: []plugin.CatalogCard{copy}}, "on-air": {Cards: []plugin.CatalogCard{series}}, "anime-today": {Cards: []plugin.CatalogCard{series}}, "weekly": {Cards: []plugin.CatalogCard{film, series}}}
	out := embyHomeProject(base, matched, embyHomeFacetCache{}, "2026-12-31")
	for id, wantID := range map[string]string{"resume": "resume", "anime-today": "show", "now-playing": "film-copy", "immersive": "native"} {
		if got := out.sections[id].Cards; len(got) != 1 || got[0].ID != wantID {
			t.Fatalf("%s: %+v", id, got)
		}
	}
	if len(out.sections["on-air"].Cards) != 0 || len(out.sections["weekly"].Cards) != 0 || len(out.facets["genre"]) != 2 || len(base[0].Cards) != 3 {
		t.Fatal("duplicate work, missing genre or mutated upstream")
	}
	if out.sections["resume"].Cards[0].PositionSec != 112 {
		t.Fatal("next-up replaced the actual resume position")
	}
}

func TestEmbyRexHomeRealPlatformAndCompanyRecipes(t *testing.T) {
	for _, spec := range []embyRexModuleSpec{embyHomeNetworks[0].spec(), embyHomeNetworks[1].spec(), embyHomeNetworks[2].spec(), embyHomeNetworks[3].spec(), embyHomeCompanies[0].companySpec()} {
		var calls atomic.Int32
		expected := map[string]string{"network:iqiyi": "1330", "network:tencent": "2007|3353", "network:youku": "1419", "network:mango": "1631", "company:14714": "14714"}[spec.ID]
		run := embyHomeModuleRunner(func(_ context.Context, path string, q map[string]any) (any, error) {
			calls.Add(1)
			kind := "tv"
			if strings.HasPrefix(spec.ID, "network:") {
				if path != "/discover/tv" || q["with_networks"] != expected {
					t.Errorf("network mapping wrong: %s %+v", path, q)
				}
			} else {
				kind = "movie"
				if path != "/discover/movie" || q["with_companies"] != expected {
					t.Errorf("company mapping wrong: %s %+v", path, q)
				}
			}
			return map[string]any{"results": []any{map[string]any{"id": 440, "media_type": kind, "title": "影院样本", "name": "剧集样本", "genre_ids": []int{18}, "poster_path": "/item.jpg"}}}, nil
		}, "CN", time.Now)
		raw, err := run(context.Background(), spec)
		if err != nil {
			t.Fatalf("%s: %v", spec.ID, err)
		}
		items, err := embyHomeParseItems(spec, raw)
		if err != nil || len(items) != 1 || items[0].ID != "440" || calls.Load() != 1 {
			t.Fatalf("%s items=%+v err=%v calls=%d", spec.ID, items, err, calls.Load())
		}
	}
	bad := embyHomeNetworks[0].spec()
	bad.Params["sort_by"] = "unknown"
	if embyLibraryTrustedModule(bad) {
		t.Fatal("unverified platform was accepted")
	}
}

func TestEmbyRexHomeCinemaVerifiedDoubanOnly(t *testing.T) {
	items := []embyRexDiscoveryItem{{ID: "12345", Source: "douban", Kind: "movie"}, {ID: "12346", Source: "douban", Kind: "tv"}, {ID: "12347", Source: "douban", Kind: "movie", TMDBID: "42"}, {ID: "0", Source: "douban", Kind: "movie"}}
	refs := embyLibraryRefs(items)
	if len(refs) != 1 || refs[0].DoubanID != "12345" || refs[0].TMDBID != "" {
		t.Fatalf("bad cinema evidence: %+v", refs)
	}
	card := plugin.CatalogCard{ID: "native", ContentKind: "movie", TMDBID: "12345"}
	if embyLibraryExactCard(card, refs[0]) {
		t.Fatal("TMDB numeric collision was accepted")
	}
	card.DoubanID = "12345"
	if !embyLibraryExactCard(card, refs[0]) {
		t.Fatal("verified native ID rejected")
	}
}

func TestEmbyRexHomeFacetIndexPreservesPeopleAndNetworkIdentity(t *testing.T) {
	film := plugin.CatalogCard{ID: "one", ContentKind: "movie", Title: "Sample", Genres: []string{"剧情"}, Platforms: []plugin.PlatformLogo{{Name: "iQIYI"}}}
	other := plugin.CatalogCard{ID: "two", ContentKind: "movie", Title: "Another"}
	index := embyHomeFacetIndex([]plugin.EmbyHomeFacet{
		{ID: "person1", Kind: "person", Name: "同名", Cards: []plugin.CatalogCard{film}},
		{ID: "person2", Kind: "person", Name: "同名", Cards: []plugin.CatalogCard{film, other}},
		{ID: "person2", Kind: "person", Name: "同名", Cards: []plugin.CatalogCard{other}},
		{ID: "iqiyi", Kind: "network", Name: "爱奇艺", Cards: []plugin.CatalogCard{other}},
		{ID: "studio", Kind: "studio", Name: "电影制作", Cards: []plugin.CatalogCard{film}},
		{ID: "2", Kind: "genre", Name: "剧情", Cards: []plugin.CatalogCard{film}},
	}, []plugin.CatalogCard{film, other})
	if len(index["person"]) != 2 || index["person"][0].ID != "person2" || index["person"][0].SampleCount != 2 || len(index["genre"]) != 1 || len(index["studio"]) != 1 || len(index["network"]) != 1 || len(index["network"][0].Cards) != 2 {
		t.Fatalf("incorrect grouping: %+v", index)
	}
}

type embyHomeCalendarFake struct{ calls atomic.Int32 }

func (f *embyHomeCalendarFake) HomeFeed(context.Context, rexmeta.HomeFeedRequest) (rexmeta.HomeFeed, error) {
	return rexmeta.HomeFeed{}, errors.New("unexpected unrelated movie lookup")
}
func (f *embyHomeCalendarFake) HomeCalendar(_ context.Context, r rexmeta.HomeFeedRequest) (rexmeta.HomeFeed, rexmeta.HomeFeed, error) {
	f.calls.Add(1)
	day := embyHomeDay(r.Now)
	item := rexmeta.HomeFeedItem{AirDate: day, DiscoveryItem: rexmeta.DiscoveryItem{Source: "trakt", ID: "61", Kind: "series", Title: "Today", Category: "animation", TMDBID: "62"}}
	wrong := item
	wrong.AirDate = "2026-12-29"
	return rexmeta.HomeFeed{Section: "on-air", AsOfDate: day, Source: "trakt", Items: []rexmeta.HomeFeedItem{item}}, rexmeta.HomeFeed{Section: "anime-today", AsOfDate: day, Source: "trakt", Items: []rexmeta.HomeFeedItem{item, wrong}}, nil
}
func TestEmbyRexHomeCalendarSharesAndExpiresAcrossShanghaiMidnight(t *testing.T) {
	f := &embyHomeCalendarFake{}
	now := time.Date(2026, 12, 30, 15, 59, 59, 0, time.UTC)
	provider := embyHomePublicProvider(f, "CN", func() time.Time { return now })
	for wave := range 2 {
		for _, id := range []string{"on-air", "anime-today"} {
			feed, err := provider(context.Background(), id)
			if err != nil || len(feed.Items) != 1 || feed.Items[0].ID != "61" {
				t.Fatalf("%s: %+v %v", id, feed, err)
			}
		}
		if f.calls.Load() != int32(wave+1) {
			t.Fatal("calendar was duplicated or stale after midnight")
		}
		now = now.Add(2 * time.Second)
	}
}

func TestEmbyRexHomeFacetDrillDownOpensNativeDetails(t *testing.T) {
	env, p, fake := rexHomeFixture(t, []plugin.CatalogCard{{ID: "local-1", ContentKind: "movie", Title: "本库作品", Genres: []string{"集中分类样例"}}})
	env.tt.SetSize(1280, 1600)
	env.tt.Frame()
	env.tt.Frame()
	if !env.tt.HasText("分类浏览") || env.tt.HasText("最近添加 · 电影") || env.tt.HasText("加载更多推荐") {
		t.Fatal("library labels escaped into editorial home")
	}
	clickEmbySecondary(t, env, "集中分类样例")
	if _, ok := env.tt.AccessByRole(ui.RoleButton, "关闭片单"); !ok {
		t.Fatal("category has no real sheet")
	}
	clickEmbySecondary(t, env, "关闭片单")
	clickEmbySecondary(t, env, "集中分类样例")
	for _, node := range env.tt.AccessAll() {
		if node.Name == "本库作品" && node.Role == ui.RoleButton && node.Bounds.H == 68 {
			r := node.Bounds
			env.tt.ClickAt(r.X+10, r.Y+10)
			break
		}
	}
	env.wait(t, "category opened native detail", func() bool { return p.player != nil && p.player.detailOnly && p.player.card.ID == "local-1" })
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.resolveCalls) != 0 {
		t.Fatal("browse started playback")
	}
}

func TestEmbyRexHomeSubscriptionLinksMatchAllEmbeddedIDs(t *testing.T) {
	body, err := embyEmbeddedResources()
	if err != nil {
		t.Fatal(err)
	}
	var doc embyRexResDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	protected := 0
	for _, m := range doc.Modules {
		link := embyRexSubscriptionLink(m)
		if link == "" || seen[link] || link != fmt.Sprintf("https://rex.778477.xyz/api/modules/%s/raw", m.ID) {
			t.Fatal("invalid import link")
		}
		seen[link] = true
		if m.Encrypted {
			protected++
			if m.Executable {
				t.Fatal("envelope was incorrectly reported as native JS")
			}
		}
	}
	if protected != 10 || len(seen) != 31 || embyRexSubscriptionLink(embyRexModule{ID: "../../bad", Embedded: true}) != "" {
		t.Fatal("subscription scope incorrect")
	}
}
