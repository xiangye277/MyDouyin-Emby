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
	click("第二季")
	click("S2E02")
	env.wait(t, "second season player", func() bool { return pl.pl.vp != nil && !pl.loading })
	if pl.epIdx != 2 || !pl.rexFromDetail || pl.epSeason != "第二季" || pl.detailOnly {
		t.Fatal("episode rail lost its global episode index or return target")
	}
	click("选集")
	click("未分季")
	click("特别篇")
	env.wait(t, "unseasoned episode", func() bool { return pl.epIdx == 3 && !pl.loading && pl.pl.vp != nil })
	env.lastVideo().setPos(127 * time.Second)
	click("返回")
	if p.top() != page || !pl.detailOnly || pl.pl.vp != nil || pl.drawerOpen || pl.resume != 127*time.Second || !env.tt.HasText("继续播放") {
		t.Fatal("back must retain the same detail, not an open drawer or live player")
	}
	click("特别篇")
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
		progress := barTarget(t, env.tt, "进度")
		theater := onOff(env.a.theater, "退出网页全屏", "网页全屏")
		for _, label := range []string{"字幕：字幕", "音轨", "切换线路", "倍速：倍速", "音量", theater, "全屏"} {
			r := barTarget(t, env.tt, label)
			if r.X < progress.X-13 || r.X+r.W > progress.X+progress.W+13 || r.Y+r.H > float32(h) || (w <= 960 && r.Y+r.H > close.Y) {
				t.Fatalf("%dx%d: %s %v clipped by stage %v or drawer %v", w, h, label, r, progress, close)
			}
		}
	}
	for _, check := range []struct{ button, item string }{
		{"音轨", "配音音轨"}, {"字幕：字幕", "关闭字幕"}, {"倍速：倍速", "1.5x"}, {"音量", "音量大小"}, {"切换线路", "备用线路"},
	} {
		hoverOver(env.tt, barTarget(t, env.tt, check.button))
		barTarget(t, env.tt, check.item)
	}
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
	for _, label := range []string{"切换线路", "音轨", "字幕：字幕", "倍速：倍速", "音量", "退出全屏", "切换侧栏"} {
		barTarget(t, env.tt, label)
	}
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
