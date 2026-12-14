package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"douyin/internal/plugin"
	"github.com/egoist/mygo/ui"
)

// fakeSetupPlugin is an Instance that carries a connection form, so the
// settings card can be driven without a server.
type fakeSetupPlugin struct {
	plugin.BaseInstance
	mu      sync.Mutex
	got     map[string]string
	form    plugin.SetupForm
	stored  map[string]string
	connect int
}

var errSetupNoServer = errors.New("服务器地址不能为空")

func (f *fakeSetupPlugin) SetupForm() plugin.SetupForm { return f.form }

func (f *fakeSetupPlugin) SetupValues() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for k, v := range f.stored {
		out[k] = v
	}
	return out
}

func (f *fakeSetupPlugin) Connect(_ context.Context, values map[string]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.TrimSpace(values["server"]) == "" {
		return errSetupNoServer
	}
	f.got = values
	f.connect++
	f.stored = map[string]string{"server": values["server"], "username": values["username"]}
	return nil
}

func (f *fakeSetupPlugin) snapshot() (map[string]string, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.got, f.connect
}

func TestPluginSetupCardRendersAndConnects(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	manifest := plugin.Manifest{
		ID:           "setuptest",
		Name:         "SetupTest",
		Label:        "设置测试",
		Group:        plugin.GroupVODDrama,
		Capabilities: []string{plugin.CapSetup, plugin.CapCookieAuth},
		Setup: &plugin.SetupForm{
			Title:       "连接测试服务器",
			Hint:        "填服务器地址与账号",
			SubmitLabel: "连接",
			SecretKeys:  []string{"token"},
			Fields: []plugin.SetupField{
				{Key: "server", Label: "服务器地址", Placeholder: "http://192.168.1.10:8096", Required: true},
				{Key: "username", Label: "用户名", Placeholder: "账号"},
				{Key: "token", Label: "令牌", Kind: "password"},
			},
		},
	}
	fake := &fakeSetupPlugin{
		form:   *manifest.Setup,
		stored: map[string]string{},
	}
	reg := env.a.ensurePluginRegistry()
	reg.RegisterCustom(manifest, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(manifest)

	// Entering the mode first puts its card at the top of the group, so the
	// fields are on screen; openModeSettings also marks the dialog as already
	// open, so the first frame keeps the group instead of resetting it.
	env.a.switchMode(pluginMode("setuptest"))
	env.a.openModeSettings(pluginMode("setuptest"))
	env.tt.SetSize(1280, 1400)
	env.tt.Frame()
	env.tt.Frame()
	for _, want := range []string{"连接测试服务器", "服务器地址", "用户名", "令牌", "连接"} {
		if !env.tt.HasText(want) {
			t.Fatalf("setup card missing %q: %q", want, env.tt.Texts())
		}
	}

	// The row label and the field share a name, so the field is found by the
	// placeholder it was declared with.
	var field ui.Rect
	for _, info := range env.tt.AccessAll() {
		if info.Placeholder == "http://192.168.1.10:8096" {
			field = info.Bounds
			break
		}
	}
	if field.W == 0 || field.H == 0 {
		t.Fatalf("server field not found: %q", env.tt.Texts())
	}
	env.tt.ClickAt(field.X+field.W/2, field.Y+field.H/2)
	env.tt.Type("http://emby.lan:8096")
	env.tt.Frame()
	if got := env.a.pluginSetupDraft["setuptest"]["server"]; got != "http://emby.lan:8096" {
		t.Fatalf("draft server = %q", got)
	}

	// A required field left empty is the plugin's call; here the fake rejects
	// it, and the error must land in the card instead of a toast.
	env.a.setPluginSetupDraft("setuptest", "server", "")
	env.a.pluginSetupConnect("setuptest")
	env.wait(t, "setup error", func() bool { return env.a.pluginSetupErr["setuptest"] != "" })
	if !strings.Contains(env.a.pluginSetupErr["setuptest"], "服务器") {
		t.Fatalf("connect error = %q", env.a.pluginSetupErr["setuptest"])
	}

	env.a.setPluginSetupDraft("setuptest", "server", "http://emby.lan:8096")
	env.a.setPluginSetupDraft("setuptest", "username", "admin")
	env.a.pluginSetupConnect("setuptest")
	env.wait(t, "setup connect", func() bool {
		got, n := fake.snapshot()
		return n > 0 && got != nil && env.a.pluginSetupOK["setuptest"] != ""
	})
	got, n := fake.snapshot()
	if n != 1 || got["server"] != "http://emby.lan:8096" || got["username"] != "admin" {
		t.Fatalf("connect values = %+v (calls=%d)", got, n)
	}
	// The card keeps the values it was given, so reopening the dialog shows them.
	if env.a.pluginSetupDraft["setuptest"]["server"] == "" {
		t.Fatal("draft did not keep the connected server")
	}
}

func TestPluginSetupSnapshotSeedsDraftFromStore(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	manifest := plugin.Manifest{
		ID: "setuptest2", Name: "SetupTest2", Label: "设置测试二", Group: plugin.GroupVODDrama,
		Capabilities: []string{plugin.CapSetup},
		Setup: &plugin.SetupForm{Fields: []plugin.SetupField{
			{Key: "server", Label: "服务器地址"},
			{Key: "token", Label: "令牌", Kind: "password"},
		}},
	}
	fake := &fakeSetupPlugin{form: *manifest.Setup, stored: map[string]string{"server": "http://saved:8096", "token": "t-9"}}
	reg := env.a.ensurePluginRegistry()
	reg.RegisterCustom(manifest, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(manifest)
	reg.Open("setuptest2")
	env.a.seedPluginSetupDraft("setuptest2", map[string]string{"server": "http://saved:8096"})
	if got := env.a.pluginSetupDraft["setuptest2"]["server"]; got != "http://saved:8096" {
		t.Fatalf("seeded draft = %q", got)
	}
	if _, ok := env.a.pluginSetupDraft["setuptest2"]["token"]; ok {
		t.Fatal("the draft must not carry a stored token")
	}
}

// TestPluginSetupFieldsOnConnectionsPage checks the second entrance: 频道与账号
// lists the same fields, so a user who looks for an account finds them there.
func TestPluginSetupFieldsOnConnectionsPage(t *testing.T) {
	t.Parallel()
	env := newPluginTestEnv(t)
	manifest := plugin.Manifest{
		ID: "setuptest3", Name: "SetupTest3", Label: "设置测试三", Group: plugin.GroupVODDrama,
		Capabilities: []string{plugin.CapSetup},
		Setup: &plugin.SetupForm{Title: "连接 Emby 服务器", Fields: []plugin.SetupField{
			{Key: "server", Label: "服务器地址", Placeholder: "http://192.168.1.10:8096", Required: true},
			{Key: "password", Label: "密码", Kind: "password"},
			{Key: "tmdb", Label: "TMDB 密钥"},
			{Key: "danmaku", Label: "弹幕源"},
		}},
	}
	fake := &fakeSetupPlugin{form: *manifest.Setup, stored: map[string]string{}}
	reg := env.a.ensurePluginRegistry()
	reg.RegisterCustom(manifest, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.BaseInstance = plugin.BaseInstance{M: man, Hist: hist}
		return fake, nil
	})
	internPluginManifest(manifest)

	env.a.settingsOpen, env.a.settingsWasOpen = true, true
	env.a.settingsPage = settingsChannels
	env.tt.SetSize(1280, 1400)
	env.tt.Frame()
	for _, want := range []string{"各模式连接与密钥", "连接 Emby 服务器", "服务器地址", "密码", "TMDB 密钥", "弹幕源"} {
		if !env.tt.HasText(want) {
			t.Fatalf("频道与账号 missing %q: %q", want, env.tt.Texts())
		}
	}
	// The password field must not echo anything that was stored.
	var passwordBoxes int
	for _, info := range env.tt.AccessAll() {
		if info.Password {
			passwordBoxes++
			if info.Value != "" {
				t.Fatalf("password field shows %q", info.Value)
			}
		}
	}
	if passwordBoxes == 0 {
		t.Skip("this ui build does not mark password inputs")
	}
}
