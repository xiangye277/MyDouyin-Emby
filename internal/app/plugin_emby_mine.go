package app

import (
	"github.com/egoist/mygo/ui"
)

// pluginEmbyMineView is MyEmby's Rex-style M3 "我的": connection state and
// settings groups, not the watch-history page. It reuses the existing plugin
// settings sheet and the gateway URL already used by the player.
func (a *app) pluginEmbyMineView(c *ui.Context, p *pluginApp) {
	if p == nil || p.id != "emby" {
		return
	}
	prefix := "pl-" + p.id + "-mine"
	connected := p.inst != nil && p.openErr == ""
	status, detail := "未连接", "打开插件设置配置 Emby 服务器"
	if connected {
		status, detail = "已连接", "HomeNAS · Emby 媒体库"
	}
	ui.Scroll(c.Key(prefix+"-scroll")).Grow(1).Padding(20, 24, 28, 24).Gap(18).Children(func() {
		ui.Column(c.Key(prefix + ":head")).Gap(2).Children(func() {
			rawText(c, "我的").FontSize(30).FontWeight(boldWeight(700)).TextColor(pal.strong).SingleLine()
			rawText(c, "MyEmby · HomeNAS").FontSize(12).TextColor(pal.muted).SingleLine()
		})

		ui.Column(c.Key(prefix+":status")).FillWidth().Padding(18, 20).Radius(20).
			Background(pal.raised).Border(1, pal.cardBorder).Gap(4).Children(func() {
			rawText(c, "Emby 连接").FontSize(12).TextColor(pal.muted).SingleLine()
			rawText(c, status).FontSize(22).FontWeight(boldWeight(700)).TextColor(pal.strong).SingleLine()
			rawText(c, detail).FontSize(12).TextColor(pal.muted).SingleLine()
		})

		rawText(c, "设置与状态").FontSize(13).FontWeight(boldWeight(700)).TextColor(pal.faint)
		a.pluginEmbyMineRow(c, p, prefix+":play", "播放与跳过", "片头片尾规则、播放偏好", "")
		a.pluginEmbyMineRow(c, p, prefix+":account", "账号与连接", "Emby 服务器地址、用户名与连接", "")
		a.pluginEmbyMineRow(c, p, prefix+":resources", "资源与模块", "网关 "+gatewayBaseURL()+" · 31 个模块资源", "")
		a.pluginEmbyMineRow(c, p, prefix+":data", "数据与同步", "观看进度与片头片尾规则保存在本机", "")
		a.pluginEmbyMineRow(c, p, prefix+":about", "关于 MyEmby", "插件版本 "+p.manifest.Version, "")
	})
}

func (a *app) pluginEmbyMineRow(c *ui.Context, p *pluginApp, key, title, subtitle, trailing string) {
	btn := ui.ButtonBase(c.Key(key)).FillWidth().Height(64).Padding(12, 16).Radius(16).
		AlignItems(ui.Center).FocusRing(false).Label(title)
	hovered := btn.Hovered()
	btn.Background(onOff(hovered, pal.hover, pal.raised)).Border(1, pal.cardBorder).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			rawText(c, title).FontSize(14).FontWeight(boldWeight(600)).
				TextColor(onOff(hovered, pal.accent, pal.strong)).SingleLine()
			rawText(c, subtitle).FontSize(11.5).TextColor(pal.muted).SingleLine()
		})
		if trailing != "" {
			ui.Text(c, trailing).FontSize(12).TextColor(pal.muted).SingleLine()
		}
	})
	if btn.Clicked() {
		a.pluginOpenSettings(p)
	}
}
