package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/plugin"
)

func TestEmbyRexDataSettingsRouteAndSkipPreference(t *testing.T) {
	env, p, _ := embySecondaryEnv(t, pluginRootMine)
	env.tt.SetSize(1400, 1100)
	env.tt.Frame()
	clickEmbySecondary(t, env, "数据源与缓存")
	env.wait(t, "data settings", func() bool { return p.settings.embyDataOnly && env.tt.HasText("数据源与功能状态") })
	if env.tt.HasText("Account & Connection") || env.tt.HasText("服务器连接") {
		t.Fatal("data category leaked decorative English or connection form")
	}
	// The playback category exposes the same preference without mutating the
	// plugin's declarative schema, credentials or language drafts.
	clickEmbySecondary(t, env, "播放")
	env.wait(t, "playback settings", func() bool { return env.tt.HasText("在线片头片尾") && env.tt.HasText("默认音轨语言") })
	clickEmbySecondary(t, env, "自动跳过")
	if !env.a.embyOnlineAutoSkip {
		t.Fatal("online skip toggle did not apply")
	}
	clickEmbySecondary(t, env, "显示跳过按钮")
	if env.a.embyOnlineAutoSkip {
		t.Fatal("manual-only preference did not apply")
	}
}

func TestEmbyRexPublicCacheUIClearsOnlyCache(t *testing.T) {
	env, p, _ := embySecondaryEnv(t, pluginRootLocal)
	env.a.cacheDir = t.TempDir()
	env.a.embyPublicCache = nil
	cache := env.a.embyPublicCacheHandle()
	t.Cleanup(cache.close)
	cache.put(context.Background(), cache.generation(), "public:CN:v1:source", "movie:42:trakt", map[string]string{"rating": "8.1"}, time.Hour)
	media := filepath.Join(env.a.cacheDir, "user-video.mp4")
	if err := os.WriteFile(media, []byte("user fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	clickEmbySecondary(t, env, "缓存管理")
	env.wait(t, "cache usage", func() bool { return !p.rexHealth.busy && p.rexHealth.metadata.Entries == 1 })
	clickEmbySecondary(t, env, "清理公共资料")
	env.wait(t, "cache clear", func() bool { return !p.rexHealth.busy && p.rexHealth.metadata.Entries == 0 && p.rexHealth.notice != "" })
	if _, err := os.Stat(media); err != nil {
		t.Fatal("clearing cache affected user media")
	}
}

func TestEmbyRexOnlineSkipPreferencePersists(t *testing.T) {
	root := t.TempDir()
	for _, k := range []string{"APPDATA", "LOCALAPPDATA", "HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(k, root)
	}
	file := filepath.Join(root, "settings.json")
	a := &app{}
	a.loadSettings(file)
	if a.embyOnlineAutoSkip {
		t.Fatal("online auto skip must be opt-in")
	}
	before := a.current()
	a.embyOnlineAutoSkip = true
	a.saveSettings()
	if before.equal(a.current()) {
		t.Fatal("preference omitted from equality")
	}
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
	b := &app{}
	b.loadSettings(file)
	if !b.embyOnlineAutoSkip {
		t.Fatal("online preference did not survive restart")
	}
}

func embySkipPlaybackFixture(t *testing.T) (*pluginTestEnv, *pluginApp) {
	t.Helper()
	env, p, _ := rexPlaybackFixture(t)
	env.a.pluginOpenCardWithPlayback(p, plugin.CatalogCard{ID: "series", ContentKind: "series"}, true)
	env.wait(t, "skip test player", func() bool {
		return p.player != nil && p.player.detailLoaded && p.player.pl.vp != nil && !p.player.loading
	})
	pl := p.player
	pl.remoteSkip.start("tv|42|1|1")
	pl.remoteSkip.finish("tv|42|1|1", embySkipMark{HasIntro: true, HasIntroStart: true, IntroStart: 20 * time.Second, IntroEnd: 60 * time.Second, HasCredits: true, CreditsStart: 1200 * time.Second}, nil)
	return env, p
}

func TestEmbyRexOnlineSkipButtonActuallySeeks(t *testing.T) {
	env, p := embySkipPlaybackFixture(t)
	pl := p.player
	env.lastVideo().setPos(10 * time.Second)
	env.tt.Frame()
	if env.tt.HasText("跳过片头") {
		t.Fatal("offered remote skip before real intro interval")
	}
	env.lastVideo().setPos(25 * time.Second)
	env.tt.Frame()
	if env.lastVideo().Position() != 25*time.Second {
		t.Fatal("default mode auto skipped without consent")
	}
	if err := env.tt.Click("跳过片头"); err != nil {
		t.Fatal(err)
	}
	if env.lastVideo().Position() != 60*time.Second {
		t.Fatal("skip button did not seek actual player")
	}
	pl.seeking = false
	env.lastVideo().setPos(1250 * time.Second)
	env.tt.Frame()
	if err := env.tt.Click("跳过片尾"); err != nil {
		t.Fatal(err)
	}
	env.wait(t, "next episode", func() bool { return pl.epIdx == 1 && !pl.loading && pl.pl.vp != nil })
}

func TestEmbyRexOnlineAutoSkipRespectsManualRules(t *testing.T) {
	env, p := embySkipPlaybackFixture(t)
	pl := p.player
	env.a.embyOnlineAutoSkip = true
	pl.skip.IntroSec = 45
	pl.skip.pendingIntro = 45 * time.Second
	env.lastVideo().setPos(25 * time.Second)
	env.a.pluginTick(p, pl, 25*time.Second, 1440*time.Second)
	if env.lastVideo().Position() != 45*time.Second {
		t.Fatal("online mark overrode manual intro")
	}
	pl.skip.OutroSec = 30
	pl.seeking = false
	env.lastVideo().setPos(1250 * time.Second)
	env.a.pluginTick(p, pl, 1250*time.Second, 1440*time.Second)
	if pl.epIdx != 0 || pl.finished {
		t.Fatal("online credits overrode manual outro")
	}
	pl.skip.IntroSec = 0
	pl.skip.OutroSec = 0
	pl.seeking = false
	env.a.pluginTick(p, pl, 1250*time.Second, 1440*time.Second)
	env.wait(t, "online credits next", func() bool { return pl.epIdx == 1 && !pl.loading && pl.pl.vp != nil })
}
