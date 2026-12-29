package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func embySecondaryEnv(t *testing.T, root pluginRootKind) (*pluginTestEnv, *pluginApp, *fakeEmbyDesktopPlugin) {
	t.Helper()
	env := newPluginTestEnv(t)
	fake := newFakeEmbyDesktopPlugin()
	fake.configured = true
	m := registerFakeEmbyDesktopAs(env.a, fake, "emby")
	if root == pluginRootMine {
		env.a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
			fake.M, fake.Hist = man, hist
			return &embyPlaybackSettingsFake{fake}, nil
		})
	}
	env.a.switchMode(pluginMode("emby"))
	p := env.a.activePlugin()
	env.wait(t, "Emby home", func() bool { return len(p.homeSections) > 0 })
	env.a.pluginSelectRoot(root)
	env.wait(t, "Emby secondary route", func() bool { return p.root == root && p.top() == nil })
	return env, p, fake
}

func clickEmbySecondary(t *testing.T, env *pluginTestEnv, name string) {
	t.Helper()
	button, ok := env.tt.AccessByRole(ui.RoleButton, name)
	if !ok || button.Bounds.W <= 0 || button.Bounds.H <= 0 {
		t.Fatalf("missing button %q", name)
	}
	r := button.Bounds
	env.tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	env.tt.Frame()
}

func TestEmbyRexSecondaryFavoritesClick(t *testing.T) {
	env, p, fake := embySecondaryEnv(t, pluginRootWatching)
	clickEmbySecondary(t, env, "收藏")
	if p.rexWatchingTab != 2 {
		t.Fatalf("favorites click left tab at %d", p.rexWatchingTab)
	}
	env.wait(t, "favorites loaded", func() bool { return env.tt.HasText("收藏影片") })
	clickEmbySecondary(t, env, "刷新收藏")
	env.wait(t, "favorites refreshed", func() bool { return env.tt.HasText("收藏影片") && !p.rexFavorites.search.loading })
	fake.mu.Lock()
	n := 0
	for _, q := range fake.browseCalls {
		if q.Filters["list"] == "favorites" && q.Page == 1 {
			n++
		}
	}
	fake.mu.Unlock()
	if n != 2 {
		t.Fatalf("got %d favorites queries, want initial and refresh", n)
	}
	clickEmbySecondary(t, env, "收藏影片")
	if p.player == nil || !p.player.detailOnly {
		t.Fatal("favorite did not open details")
	}
}

// The shared fake has only connection settings. Add Emby's playback section
// to the returned schema, including the schema returned after a save.
type embyPlaybackSettingsFake struct{ *fakeEmbyDesktopPlugin }

func (f embyPlaybackSettingsFake) SettingsSchema(ctx context.Context) (plugin.SettingsSchema, error) {
	s, err := f.fakeEmbyDesktopPlugin.SettingsSchema(ctx)
	s.Sections = append(s.Sections, plugin.SettingsSection{ID: "playback", Title: "播放与语言偏好", Fields: []plugin.SettingField{{
		Key: "audio_lang", Kind: plugin.SettingKindSelect, Label: "默认音轨语言", ActionID: "set_audio_lang", Value: "zh",
		Options: []plugin.FilterOption{{Value: "zh", Label: "中文"}, {Value: "orig", Label: "原声"}},
	}}})
	return s, err
}

func (f embyPlaybackSettingsFake) CallAction(ctx context.Context, id string, payload map[string]string) (plugin.ActionResult, error) {
	r, err := f.fakeEmbyDesktopPlugin.CallAction(ctx, id, payload)
	s, _ := f.SettingsSchema(ctx)
	s.Sections[1].Fields[0].Value = payload["value"]
	r.Schema = &s
	return r, err
}

func TestEmbyRexSecondaryPlaybackSettings(t *testing.T) {
	env, p, fake := embySecondaryEnv(t, pluginRootMine)
	env.wait(t, "connection status", func() bool { return p.settings.loaded && !p.settings.loading })
	clickEmbySecondary(t, env, "播放与语言偏好")
	env.wait(t, "playback group", func() bool { return p.settings.open && !p.settings.loading })
	if !env.tt.HasText("默认音轨语言") {
		t.Fatal("playback section did not render")
	}
	if env.tt.HasText("服务器连接") || env.tt.HasText("插件主题选择") {
		t.Fatal("playback shortcut exposed all settings")
	}
	clickEmbySecondary(t, env, "原声")
	env.wait(t, "saved language", func() bool { return !p.settings.busy && p.settings.drafts["audio_lang"] == "orig" })
	fake.mu.Lock()
	saved := len(fake.actionCalls) == 1 && fake.actionCalls[0].ActionID == "set_audio_lang" && fake.actionCalls[0].Payload["key"] == "audio_lang"
	fake.mu.Unlock()
	if !saved || len(p.settings.schema.Sections) != 2 || env.tt.HasText("服务器连接") {
		t.Fatal("playback save changed dialog scope or schema")
	}
	clickEmbySecondary(t, env, "关闭插件设置")
	clickEmbySecondary(t, env, "连接设置")
	env.wait(t, "all settings restored", func() bool { return !p.settings.loading && env.tt.HasText("服务器连接") })
}

func TestEmbyRexSecondaryLocalDrop(t *testing.T) {
	env, p, _ := embySecondaryEnv(t, pluginRootLocal)
	dir := filepath.Join(t.TempDir(), "hidden-folder")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "sample.MKV")
	sub := filepath.Join(dir, "caption.srt")
	for _, path := range []string{file, sub} {
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	env.a.dls().jobs = []*dyDownloadJob{
		{Platform: platformPlugin, Series: "emby", Title: sub, Dst: sub, Completed: true},
		{Platform: platformPlugin, Series: "emby", Title: "https://hidden-server/item", Dst: filepath.Join(dir, "missing.mp4"), Completed: true},
	}
	env.tt.Frame()
	if env.tt.HasText("播放下载") || env.tt.HasText("hidden-") || !env.tt.HasText("caption.srt") {
		t.Fatal("unsafe download title or invalid play action")
	}
	clickEmbySecondary(t, env, "离线缓存")
	env.wait(t, "cache tab", func() bool { return p.rexLocalTab == 1 && !p.rexCoverCounting })
	clickEmbySecondary(t, env, "导入")
	r, ok := env.tt.Find("选择本地文件或拖入文件")
	if !ok || !env.tt.DropFiles(r.X+2, r.Y+2, file, file, sub, dir) {
		t.Fatal("drop missed import panel")
	}
	env.wait(t, "dropped files", func() bool { return !p.rexImportPicking && env.tt.HasText("sample.MKV") })
	if len(p.rexPickedFiles) != 2 || env.tt.HasText("hidden-folder") || !env.tt.HasText("caption.srt") {
		t.Fatal("drop must deduplicate files and hide directories")
	}
	p.rexLocalQuery = "字幕"
	env.tt.Frame()
	if env.tt.HasText("播放 ›") || env.tt.HasText("sample.MKV") {
		t.Fatal("subtitle search leaked a playback action")
	}
	clickEmbySecondary(t, env, "移出本次导入")
	if _, err := os.Stat(sub); err != nil || len(p.rexPickedFiles) != 1 {
		t.Fatal("removing an import must preserve the file")
	}
	clickEmbySecondary(t, env, "清空本地搜索")
	if !slices.Contains(env.tt.Texts(), "sample.MKV") {
		t.Fatal("clear search did not restore the file")
	}
}
