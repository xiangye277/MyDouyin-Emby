package app

import (
	"fmt"
	"testing"
	"time"

	"douyin/internal/plugin"
)

// Use the production route ID; emby_test renders the generic plugin player.
func rexPlaybackFixture(t *testing.T) (*pluginTestEnv, *pluginApp, *fakeEmbyDesktopPlugin) {
	t.Helper()
	env := newPluginTestEnv(t)
	fake := newFakeEmbyDesktopPlugin()
	fake.configured = true
	fake.homeOverride = []plugin.FeedSection{}
	fake.episodes = []plugin.EpisodeItem{
		{ID: "a", Token: "a", Title: "S1E01", Track: "第一季", Number: 1},
		{ID: "b", Token: "b", Title: "S2E01", Track: "第二季", Number: 1},
		{ID: "c", Token: "c", Title: "S2E02", Track: "第二季", Number: 2},
		{ID: "d", Token: "d", Title: "特别篇", Number: 1},
	}
	fake.stream = plugin.ResolvedStream{
		StreamURL: "original.mp4", URLKind: "mp4", Label: "原片直连 · 影音测试长线路名称",
		Lines: []plugin.LineOption{
			{ID: "original", URL: "original.mp4", Label: "原片直连 · 影音测试长线路名称"},
			{ID: "alternate", URL: "alternate.mp4", Label: "备用线路"},
		},
		AudioTracks: []plugin.AudioTrack{
			{ID: "first", Label: "原声音轨", Default: true},
			{ID: "second", Label: "配音音轨", StreamURL: "dub.mp4"},
		},
	}
	registerFakeEmbyDesktopAs(env.a, fake, "emby")
	env.a.switchMode(pluginMode("emby"))
	return env, env.a.activePlugin(), fake
}

func TestPluginEmbyRexPlaybackDetailNeverCheckpoints(t *testing.T) {
	env, p, fake := rexPlaybackFixture(t)
	card := plugin.CatalogCard{ID: "series", ContentKind: "series"}
	env.a.pluginOpenCardFor(p, card)
	env.wait(t, "details", func() bool { return p.player.detailLoaded })
	if env.a.pluginPlaying() {
		t.Fatal("a detail page must not consume the player shortcuts")
	}
	env.a.pluginCheckpointFor(p, true)
	env.a.pluginPopFor(p)
	if _, ok := p.hist.Get(card.ID); ok {
		t.Fatal("viewing details created a play record")
	}
	p.hist.Put(plugin.HistoryEntry{VariantID: card.ID, EpisodeToken: "b", EpisodeNum: 1, PositionSec: 63, DurationSec: 1440})
	before, _ := p.hist.Get(card.ID)
	env.a.pluginOpenCardFor(p, card)
	env.wait(t, "resumable details", func() bool { return p.player.detailLoaded })
	if p.player.epIdx != 1 || p.player.resume != 63*time.Second {
		t.Fatal("did not recover the correct season and resume point")
	}
	// Cancel before the async resolve can return to the UI thread.
	env.a.pluginPlayEpisodeFor(p, 2)
	env.a.pluginPopFor(p)
	env.a.pluginPopFor(p)
	if after, ok := p.hist.Get(card.ID); !ok || after.UpdatedAt != before.UpdatedAt || after.EpisodeToken != "b" || after.PositionSec != 63 || after.DurationSec != 1440 {
		t.Fatal("cancelled playback or backing through details rewrote watch history")
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.progressEvs) != 0 {
		t.Fatal("an unopened stream must not report remote progress")
	}
}

func TestPluginEmbyRexPlaybackSeasonAndReturn(t *testing.T) {
	env, p, _ := rexPlaybackFixture(t)
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "series", ContentKind: "series"})
	env.wait(t, "episode cards", func() bool { return p.player.detailLoaded && env.tt.HasText("S1E01") })
	page := p.top()
	pl := p.player
	click := func(label string) {
		t.Helper()
		if err := env.tt.Click(label); err != nil {
			t.Fatal(err)
		}
		env.tt.Frame()
	}
	// Every season count uses the same compact dropdown, including this small
	// three-season fixture. Browsing it must not alter the primary play target.
	rexCompleteDetailClick(t, env, pl, "选择季", 820)
	click("第二季")
	if pl.rexDetailSeason != "第二季" || pl.epIdx != 0 || pl.pl.vp != nil || !pl.detailOnly {
		t.Fatal("season dropdown changed playback instead of filtering episodes")
	}
	rexCompleteDetailClick(t, env, pl, "S2E02", 820)
	env.wait(t, "second season player", func() bool { return pl.pl.vp != nil && !pl.loading })
	if pl.epIdx != 2 || !pl.rexFromDetail || pl.epSeason != "第二季" || pl.detailOnly {
		t.Fatal("episode rail lost its global episode index or return target")
	}
	click("选集")
	click("选择播放季")
	click("未分季")
	click("特别篇")
	env.wait(t, "unseasoned episode", func() bool { return pl.epIdx == 3 && !pl.loading && pl.pl.vp != nil })
	env.lastVideo().setPos(127 * time.Second)
	click("返回")
	if p.top() != page || !pl.detailOnly || pl.pl.vp != nil || pl.drawerOpen || pl.resume != 127*time.Second || !env.tt.HasText("继续播放") {
		t.Fatal("back must retain the same detail, not an open drawer or live player")
	}
	rexCompleteDetailClick(t, env, pl, "特别篇", 820)
	env.wait(t, "resumed episode", func() bool { return pl.pl.vp != nil && !pl.loading })
	if env.lastVideo().Position() != 127*time.Second {
		t.Fatal("reselecting the current detail card restarted playback")
	}
	click("返回")
	saved, ok := p.hist.Get("series")
	if !ok || saved.EpisodeToken != "d" || saved.PositionSec != 127 || saved.DurationSec != 1440 {
		t.Fatal("player back lost the real episode position or duration")
	}
	click("返回")
	if after, _ := p.hist.Get("series"); p.top() != nil || after.DurationSec != saved.DurationSec || after.UpdatedAt != saved.UpdatedAt {
		t.Fatal("second back rewrote the record from the released player")
	}
}

func TestPluginEmbyRexPlaybackControlsAndDrawer(t *testing.T) {
	env, p, _ := rexPlaybackFixture(t)
	env.a.pluginOpenCardWithPlayback(p, plugin.CatalogCard{ID: "series", ContentKind: "series"}, true)
	pl := p.player
	env.wait(t, "direct playback", func() bool { return pl.detailLoaded && pl.pl.vp != nil })
	if !pl.paused {
		env.a.pluginTogglePlayFor(p)
	}
	for _, size := range [][2]int{{1280, 820}, {960, 620}, {680, 520}, {400, 480}} {
		w, h := size[0], size[1]
		env.tt.SetSize(w, h)
		pl.drawerOpen = true
		env.tt.Frame()
		env.tt.Frame()
		close := barTarget(t, env.tt, "收起侧栏")
		if close.X+close.W > float32(w)-16 || close.Y+close.H > float32(h) {
			t.Fatalf("%dx%d: drawer close outside content: %v", w, h, close)
		}
		stage := barTarget(t, env.tt, "播放器舞台")
		theater := onOff(env.a.theater, "退出网页全屏", "网页全屏")
		for _, label := range []string{"进度", "播放设置", "音量", theater, "全屏"} {
			r := barTarget(t, env.tt, label)
			if r.X < stage.X || r.X+r.W > stage.X+stage.W || r.Y < stage.Y || r.Y+r.H > stage.Y+stage.H {
				t.Fatalf("%dx%d: %s %v clipped by stage %v or drawer %v", w, h, label, r, stage, close)
			}
		}
		rexPlayerClick(t, env, "播放设置")
		for _, label := range []string{"字幕：字幕", "音轨", "切换线路", "倍速：倍速"} {
			rexPlayerSettingsTarget(t, env, label, w, h)
		}
		rexPlayerClick(t, env, "关闭播放设置")
	}
	env.tt.SetSize(960, 620)
	env.tt.Frame()
	env.tt.Frame()
	for _, check := range []struct{ button, item string }{
		{"音轨", "配音音轨"}, {"字幕：字幕", "关闭字幕"}, {"倍速：倍速", "1.5x"}, {"切换线路", "备用线路"},
	} {
		rexPlayerClick(t, env, "播放设置")
		hoverOver(env.tt, rexPlayerSettingsTarget(t, env, check.button, 960, 620))
		barTarget(t, env.tt, check.item)
		rexPlayerDismissMenus(env)
	}
	hoverOver(env.tt, barTarget(t, env.tt, "音量"))
	barTarget(t, env.tt, "音量大小")
	rexPlayerDismissMenus(env)
	env.tt.Move(0, 0)
	env.tt.Frame()
	env.tt.Advance(time.Second)
	env.tt.SetSize(960, 620) // Return from auto theater before testing the full-screen button.
	env.tt.Frame()
	env.tt.Frame()
	if err := env.tt.Click("全屏"); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	env.tt.Frame()
	if !env.a.videoFull() || pl.drawerOpen || env.tt.HasText("选集与季数") {
		t.Fatal("full screen did not switch to the unobstructed video stage")
	}
	for _, label := range []string{"播放设置", "音量", "退出全屏", "选集"} {
		barTarget(t, env.tt, label)
	}
	rexPlayerClick(t, env, "播放设置")
	for _, label := range []string{"切换线路", "音轨", "字幕：字幕", "倍速：倍速"} {
		rexPlayerSettingsTarget(t, env, label, 960, 620)
	}
	rexPlayerDismissMenus(env)
	env.a.pluginEscape()
	env.tt.Frame()
	if env.a.enlarged() || !pl.drawerOpen || p.player != pl {
		t.Fatal("leaving full screen must restore the normal drawer and player")
	}
}

func TestPluginEmbyRexPlaybackRangeWithinSeason(t *testing.T) {
	pl := &pluginPlayer{pluginID: "emby"}
	for _, s := range []string{"第一季", "第二季"} {
		for i := 1; i <= 60; i++ {
			pl.episodes = append(pl.episodes, plugin.EpisodeItem{Track: s, Number: i, Title: fmt.Sprint(i)})
		}
	}
	for _, idx := range []int{60, 109, 110, 119, 0} {
		pl.setEpisodeIndex(idx)
		_, indices := pl.drawerEpisodes()
		if pl.epGroup != (idx%60)/pluginPlayerEpisodeGroupSize || indices[idx%60] != idx {
			t.Fatalf("global episode %d selected wrong range %d in %s", idx, pl.epGroup, pl.epSeason)
		}
	}
}

func TestPluginEmbyRexPlaybackRelatedTitlesAndReturn(t *testing.T) {
	for _, useRelated := range []bool{false, true} {
		t.Run(fmt.Sprintf("related=%v", useRelated), func(t *testing.T) {
			env, p, fake := rexPlaybackFixture(t)
			fake.mu.Lock()
			fake.detail = plugin.WorkDetail{
				Card: plugin.CatalogCard{ID: "series", Title: "原剧集", ContentKind: "series"},
				Variants: []plugin.SeasonVariant{
					{ID: "other-a", Title: "相似影片甲", Season: "2024"},
					{ID: "other-b", Title: "相似影片乙", Season: "2024"},
				},
			}
			if useRelated {
				fake.detail.Related = []plugin.CatalogCard{{ID: "other-a", Title: "相似影片甲", Year: 2024}, {ID: "other-b", Title: "相似影片乙", Year: 2024}}
			}
			fake.mu.Unlock()
			env.a.pluginOpenCardWithPlayback(p, plugin.CatalogCard{ID: "series", ContentKind: "series"}, true)
			original, page := p.player, p.top()
			env.wait(t, "original player", func() bool { return original.detailLoaded && original.pl.vp != nil })
			original.drawerOpen = true
			env.tt.Frame()
			if env.tt.HasText("多季 / 版本切换") {
				t.Fatal("Emby similar works were rendered as seasons or versions")
			}
			rexPlayerClick(t, env, "选择播放季")
			if !env.tt.HasText("第一季") || !env.tt.HasText("第二季") {
				t.Fatal("drawer lost real episode seasons")
			}
			rexPlayerClick(t, env, "第一季")
			rexPlayerClick(t, env, "相关推荐")
			if !env.tt.HasText("相似影片甲") || !env.tt.HasText("相似影片乙") {
				t.Fatal("drawer lost real episode seasons or related titles")
			}
			env.lastVideo().setPos(127 * time.Second)
			fake.mu.Lock()
			fake.detail = plugin.WorkDetail{Card: plugin.CatalogCard{ID: "other-a", Title: "相似影片甲", ContentKind: "movie"}}
			fake.mu.Unlock()
			clickEmbySecondary(t, env, "相似影片甲")
			env.wait(t, "related detail", func() bool { return p.player != original && p.player.detailLoaded })
			if len(p.stack) != 2 || !p.player.detailOnly || original.pl.vp != nil {
				t.Fatal("related navigation replaced the original page or kept its player running")
			}
			clickEmbySecondary(t, env, "返回")
			if p.player != original || p.top() != page || !original.detailOnly || original.resume != 127*time.Second || original.drawerOpen {
				t.Fatal("return from a related work lost the original detail and resume point")
			}
			clickEmbySecondary(t, env, fmt.Sprintf("继续播放 %s · %s", original.currentEpisodeTitle(), formatClock(original.resume)))
			env.wait(t, "original playback resumed", func() bool { return original.pl.vp != nil && !original.loading })
			if p.player != original || original.detailOnly || env.lastVideo().Position() != 127*time.Second || original.duration() != 24*time.Minute {
				t.Fatal("resuming the retained detail did not restore position and duration")
			}
		})
	}
}
