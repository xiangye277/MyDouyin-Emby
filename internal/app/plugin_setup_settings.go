package app

import (
	"context"
	"fmt"
	"strings"

	"douyin/internal/plugin"
	"github.com/egoist/mygo/ui"
)

// pluginSetupRows renders the connection form a plugin declared in
// manifest.setup inside 设置 → 各模式专属. The plugin owns validation and the
// login itself (its connect hook); this card only collects the fields, shows
// the outcome, and leaves the values in the encrypted setup store.
func (a *app) pluginSetupRows(c *ui.Context, row func(string, string, func()), m plugin.Manifest) {
	if !m.HasSetup() {
		return
	}
	id := strings.TrimSpace(m.ID)
	form, stored, ok := a.pluginSetupSnapshot(id)
	if !ok || len(form.Fields) == 0 {
		return
	}
	a.seedPluginSetupDraft(id, stored)

	title := strings.TrimSpace(form.Title)
	if title == "" {
		title = pluginDisplayLabel(m) + "连接"
	}
	note := strings.TrimSpace(form.Hint)
	if note == "" {
		note = "账号与密钥只在本机保存，密码类字段用系统加密后落盘"
	}
	if busy := a.pluginSetupBusy[id]; busy {
		note = "正在连接服务器…"
	}
	if errText := a.pluginSetupErr[id]; errText != "" {
		note = errText
	} else if okText := a.pluginSetupOK[id]; okText != "" {
		note = okText
	}
	state := "未连接"
	if server := strings.TrimSpace(stored["server"]); server != "" {
		state = server
		if user := strings.TrimSpace(stored["username"]); user != "" {
			state = user + " · " + server
		}
	}
	row(title, note, func() {
		ui.Row(c).Height(24).PaddingX(8).Radius(6).AlignItems(ui.Center).
			Background(onOff(a.pluginSetupErr[id] != "", tvOKColor.Alpha(0.14), pal.press)).Children(func() {
			ui.Text(c, tl(state)).FontSize(12).TextColor(onOff(a.pluginSetupErr[id] != "", tvOKColor, pal.muted))
		})
	})

	for _, field := range form.Fields {
		field := field
		key := "plugin-setup:" + id + ":" + field.Key
		hidden := strings.EqualFold(strings.TrimSpace(field.Kind), "password")
		label := strings.TrimSpace(field.Label)
		if label == "" {
			label = field.Key
		}
		hint := strings.TrimSpace(field.Hint)
		if field.Required && hint == "" {
			hint = "必填"
		}
		row(label, hint, func() {
			val := ""
			if draft := a.pluginSetupDraft[id]; draft != nil {
				val = draft[field.Key]
			}
			// A password field never echoes what is stored: the hint says one is
			// saved, and an empty submit keeps it.
			shown := val
			placeholder := field.Placeholder
			if hidden && stored[field.Key] != "" && val == "" {
				placeholder = "已保存，留空则不变"
			}
			if a.pluginSetupBoxes == nil {
				a.pluginSetupBoxes = map[string]*ui.Handle{}
			}
			box := a.pluginSetupBoxes[key]
			if box == nil {
				box = &ui.Handle{}
				a.pluginSetupBoxes[key] = box
			}
			ui.Row(c.Key(key+"-wrap")).Width(250).Height(32).PaddingX(10).Radius(8).AlignItems(ui.Center).
				Background(pal.searchTint).Border(1, pal.searchBorder).Children(func() {
				in := ui.TextInputBase(c.Key(key), &shown).Bind(box).Grow(1).MinWidth(0).
					FontSize(12.5).Label(tl(label))
				if hidden {
					in = in.Password()
				}
				in = in.Placeholder(tl(placeholder))
				if in.Changed() {
					a.setPluginSetupDraft(id, field.Key, shown)
					a.setPluginSetupErr(id, "")
					a.setPluginSetupNote(id, "")
				}
			})
		})
	}

	submit := strings.TrimSpace(form.SubmitLabel)
	if submit == "" {
		submit = "连接"
	}
	row(submit, "保存到本机并立即校验，成功了才会覆盖原来的登录", func() {
		busy := a.pluginSetupBusy[id]
		label := submit
		if busy {
			label = "连接中…"
		}
		if ui.Button(c.Key("plugin-setup-submit:"+id), tl(label)).Disabled(busy).Clicked() {
			a.pluginSetupConnect(id)
		}
	})
}

func (a *app) pluginSetupSnapshot(id string) (plugin.SetupForm, map[string]string, bool) {
	reg := a.ensurePluginRegistry()
	if reg == nil {
		return plugin.SetupForm{}, nil, false
	}
	return reg.SetupSnapshot(id)
}

func (a *app) seedPluginSetupDraft(id string, stored map[string]string) {
	if a.pluginSetupSeeded == nil {
		a.pluginSetupSeeded = map[string]bool{}
	}
	if a.pluginSetupSeeded[id] {
		return
	}
	draft := map[string]string{}
	for k, v := range stored {
		draft[k] = v
	}
	if a.pluginSetupDraft == nil {
		a.pluginSetupDraft = map[string]map[string]string{}
	}
	a.pluginSetupDraft[id] = draft
	a.pluginSetupSeeded[id] = true
}

// pluginSetupConnect runs the plugin's connect hook off the UI thread, then
// rebuilds the mode from the new session. The store is written by the runtime
// only after the hook returns without an error, so a wrong password changes
// nothing.
func (a *app) pluginSetupConnect(id string) {
	id = strings.TrimSpace(id)
	if id == "" || a.pluginSetupBusy[id] {
		return
	}
	m, ok := a.lookupPluginManifest(id)
	if !ok || !m.HasSetup() {
		return
	}
	draft := a.pluginSetupDraft[id]
	values := make(map[string]string, len(m.Setup.Fields))
	for _, field := range m.Setup.Fields {
		values[field.Key] = strings.TrimSpace(draft[field.Key])
	}
	p := a.ensurePlugin(id)
	if p == nil || p.inst == nil {
		a.setPluginSetupErr(id, "插件没有加载，先在插件市场里安装")
		return
	}
	inst := p.inst
	if a.pluginSetupBusy == nil {
		a.pluginSetupBusy = map[string]bool{}
	}
	if a.pluginSetupErr == nil {
		a.pluginSetupErr = map[string]string{}
	}
	if a.pluginSetupOK == nil {
		a.pluginSetupOK = map[string]string{}
	}
	a.pluginSetupBusy[id] = true
	a.pluginSetupErr[id] = ""
	a.pluginSetupOK[id] = ""
	go func() {
		host, ok := inst.(plugin.SetupHost)
		var err error
		if !ok {
			err = fmt.Errorf("这个插件没有声明连接表单")
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), pluginRequestTimeout)
			err = host.Connect(ctx, values)
			cancel()
		}
		a.post(func() {
			a.pluginSetupBusy[id] = false
			if err != nil {
				a.pluginSetupErr[id] = err.Error()
				return
			}
			a.pluginSetupOK[id] = "已连接"
			a.pluginSetupSeeded[id] = false
			if pp := a.plugins[id]; pp != nil {
				pp.authChecked = false
				pp.authInfo = plugin.AuthInfo{}
				pp.homeLoaded = false
				pp.homeSections = nil
				pp.homeSeenSec = nil
				pp.catalog = nil
				a.pluginRefreshAuthFor(pp)
			}
			a.toast = pluginDisplayLabel(m) + "已连接"
		})
	}()
}

func (a *app) setPluginSetupErr(id, text string) {
	if a.pluginSetupErr == nil {
		a.pluginSetupErr = map[string]string{}
	}
	a.pluginSetupErr[id] = text
}

// pluginSetupRowsEveryMode renders the connection cards of every installed
// plugin that declared manifest.setup. 频道与账号 shows them beside the account
// overview, so a server address, its account and the plugin's own keys (TMDB,
// danmaku source) sit where a user looks for an account.
func (a *app) pluginSetupRowsEveryMode(c *ui.Context, s *settingsUI) {
	var with []plugin.Manifest
	for _, pm := range a.pluginManifests() {
		if pm.HasSetup() {
			with = append(with, pm)
		}
	}
	if len(with) == 0 {
		return
	}
	s.group("各模式连接与密钥", func() {
		for _, pm := range with {
			a.pluginSetupRows(c, s.row, pm)
		}
	})
}

func (a *app) setPluginSetupDraft(id, key, value string) {
	if a.pluginSetupDraft == nil {
		a.pluginSetupDraft = map[string]map[string]string{}
	}
	if a.pluginSetupDraft[id] == nil {
		a.pluginSetupDraft[id] = map[string]string{}
	}
	a.pluginSetupDraft[id][key] = value
}

func (a *app) setPluginSetupNote(id, text string) {
	if a.pluginSetupOK == nil {
		a.pluginSetupOK = map[string]string{}
	}
	a.pluginSetupOK[id] = text
}
