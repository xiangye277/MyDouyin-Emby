package app

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func (a *app) pluginEmbyRexPlayerView(c *ui.Context, p *pluginApp, pl *pluginPlayer) {
	if p == nil || pl == nil {
		return
	}
	prefix := "pl-" + p.id + "-rex-player"
	card := pl.detail.Card
	if strings.TrimSpace(card.Title) == "" {
		card = pl.card
	}
	title := pluginFirstNonEmpty(card.Title, pl.card.Title, pl.card.ID)
	winW, winH := a.roomSize(c)
	// The normal player sits inside the shell, to the right of the dock.
	// Use the same width for the breakpoint, bottom drawer and episode grid.
	contentW := max(float32(1), winW-a.pageLeft()-36)
	compact := contentW < 900
	drawerW := float32(330)
	if contentW < 1100 {
		drawerW = 280
	}
	showEpisodes := len(pl.episodes) > 1 || pl.episodesPartial || len(pl.detail.Variants) > 1
	ui.Column(c.Key(prefix+"-root")).Grow(1).MinWidth(0).MinHeight(0).Background(ui.Hex("#07090D")).
		Padding(54, 18, 14, 18).Gap(10).Children(func() {
		// Rex top line: back, title, current episode and quick actions.
		ui.Row(c.Key(prefix + ":top")).AlignItems(ui.Center).Gap(10).Children(func() {
			back := ui.ButtonBase(c.Key(prefix+":back")).Width(38).Height(38).Radius(999).
				AlignItems(ui.Center).FocusRing(false).Background(ui.RGBA(255, 255, 255, 0.08)).
				Border(1, ui.RGBA(255, 255, 255, 0.12)).Label("返回")
			back.Children(func() {
				ui.Icon(c, iconBack).Size(17, 17).TextColor(white)
			})
			if back.Clicked() {
				a.pluginPopFor(p)
			}
			ui.Column(c.Key(prefix + ":title-col")).Gap(1).Shrink(1).MinWidth(0).Children(func() {
				rawText(c, title).FontSize(17).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
				sub := pl.currentEpisodeTitle()
				if sub == "" {
					sub = embyRexMeta(card)
				}
				if sub != "" {
					rawText(c, sub).FontSize(11).TextColor(ui.RGBA(255, 255, 255, 0.48)).SingleLine()
				}
			})
			ui.Box(c).Grow(1)
			collectLbl := "收藏"
			collected := (pl.detail.Social != nil && pl.detail.Social.Collected) || (pl.card.Social != nil && pl.card.Social.Collected)
			if collected {
				collectLbl = "已收藏"
			}
			col := ui.ButtonBase(c.Key(prefix+":collect")).Height(32).PaddingX(14).Radius(999).Disabled(pl.interactBusy[plugin.InteractCollect]).
				AlignItems(ui.Center).FocusRing(false).Label(collectLbl).
				Background(onOff(collected, ui.Hex("#52B54B").Alpha(0.22), ui.RGBA(255, 255, 255, 0.08))).
				Border(1, onOff(collected, ui.Hex("#52B54B").Alpha(0.6), ui.RGBA(255, 255, 255, 0.12)))
			col.Children(func() {
				ui.Text(c, collectLbl).FontSize(12).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
			})
			if col.Clicked() {
				a.pluginPlayerInteract(p, pl, plugin.InteractCollect)
			}
			if showEpisodes || pl.drawerOpen {
				if a.embyRexPill(c, prefix+":drawer-toggle", onOff(pl.drawerOpen, "收起选集", "选集"), pl.drawerOpen) {
					pl.drawerOpen = !pl.drawerOpen
				}
			}
		})

		ui.Row(c.Key(prefix + ":body")).Grow(1).MinHeight(0).Gap(12).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c.Key(prefix + ":main")).Grow(1).MinWidth(0).MinHeight(0).Gap(10).Children(func() {
				ui.Box(c.Key(prefix+":stage-wrap")).Grow(1).MinHeight(0).MinWidth(0).Radius(16).Clip().
					Background(ui.RGB(0, 0, 0)).Border(1, ui.RGBA(255, 255, 255, 0.08)).Children(func() {
					a.pluginStage(c, p, pl, false)
				})
				if len(pl.lines) > 0 || pluginHasDanmaku(p, pl) {
					ui.Box(c.Key(prefix + ":footer-wrap")).Radius(14).Clip().Children(func() {
						a.pluginLineAndDanmakuBar(c, p, pl)
					})
				}
				if pl.switchingLineKey != "" {
					rawText(c, "正在切换播放线路…").FontSize(12).TextColor(embyRexMuted).SingleLine()
				}
				if len(pl.episodes) > 1 && (!compact || !pl.drawerOpen || winH >= 660) {
					ui.Row(c.Key(prefix + ":episode-nav")).AlignItems(ui.Center).Gap(8).Children(func() {
						if embyRexEpisodeStepButton(c, prefix+":previous", "‹ 上一集", !pl.loading && pl.epIdx > 0 && pl.epIdx < len(pl.episodes)) {
							a.pluginStepEpisodeFor(p, -1)
						}
						if embyRexEpisodeStepButton(c, prefix+":next", "下一集 ›", !pl.loading && pl.epIdx >= 0 && pl.epIdx+1 < len(pl.episodes)) {
							a.pluginStepEpisodeFor(p, 1)
						}
					})
				}
				if desc := strings.TrimSpace(card.Description); desc != "" && !compact && winH >= 620 {
					rawText(c, desc).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.50)).MaxLines(2)
				}
			})
			if pl.drawerOpen && !compact {
				ui.Row(c.Key(prefix + ":drawer-wrap")).Width(drawerW).Shrink(0).MinHeight(0).Radius(16).Clip().
					AlignItems(ui.Stretch).Children(func() {
					a.pluginDrawer(c, p, pl, drawerW)
				})
			}
		})
		if pl.drawerOpen && compact {
			h := min(float32(240), winH*0.35, max(float32(120), winH-410))
			ui.Row(c.Key(prefix + ":drawer-bottom")).FillWidth().Height(h).Shrink(0).Radius(16).Clip().
				AlignItems(ui.Stretch).Children(func() { a.pluginDrawer(c, p, pl, contentW) })
		}
	})
}

// The shared bar normally drops the last actions first. For Rex, reserve the
// source and track pickers before secondary tools. On a small stage, move this
// group above the transport rather than letting an ancestor clip the buttons.
func embyRexBarLayout(w float32, widths []float32) (show []bool, stacked bool) {
	widths[pluginPlayerBarSubtitle] = 80
	if widths[pluginPlayerBarSpeed] > 0 {
		widths[pluginPlayerBarSpeed] = 68
	}
	if widths[pluginPlayerBarLine] > 0 {
		widths[pluginPlayerBarLine] = 112 // 88 label + horizontal padding and gap
	}
	menus := [...]int{pluginPlayerBarSubtitle, pluginPlayerBarAudio, pluginPlayerBarLine, pluginPlayerBarSpeed}
	var menuW float32
	for _, i := range menus {
		menuW += widths[i]
		widths[i] = 0
	}
	base := float32(pluginPlayerBarBase)
	stacked = w > 0 && w < base+menuW+widths[pluginPlayerBarDrawer]
	if !stacked {
		base += menuW
	}
	show = fitBar(w, base, widths)
	for _, i := range menus {
		show[i] = true
	}
	return show, stacked
}

func embyRexEpisodeStepButton(c *ui.Context, key, label string, enabled bool) bool {
	b := ui.ButtonBase(c.Key(key)).Height(30).PaddingX(12).Radius(999).Center().Disabled(!enabled).
		Label(label).Background(embyRexSurface).Border(1, embyRexBorder)
	b.Children(func() { rawText(c, label).FontSize(12).TextColor(onOff(enabled, white, embyRexFaint)).SingleLine() })
	return enabled && b.Clicked()
}

func (a *app) embyRexPlayerEpisodeCell(c *ui.Context, key string, width float32, short, full string, ep plugin.EpisodeItem, current, watched bool) bool {
	progress := embyRexProgress(plugin.CatalogCard{ProgressPercent: ep.ProgressPercent, PositionSec: ep.PositionSec, DurationSec: ep.DurationSec})
	if watched {
		progress = 1
		full += " · 已看"
	}
	if current {
		full += " · 当前集"
	}
	b := ui.ButtonBase(c.Key(key)).Width(width).Height(36).PaddingX(5).Radius(8).Clip().Center().Label(full).Tooltip(full)
	b.Background(onOff(current, white, onOff(b.Hovered(), embyRexSurface2, embyRexSurface))).
		Border(1, onOff(current, white, embyRexBorder))
	b.Children(func() {
		rawText(c, short).FontSize(12.5).FontWeight(boldWeight(onOff(current, 700, 500))).TextColor(onOff(current, ui.Hex("#0A0A0A"), white)).SingleLine()
		if progress > 0 {
			ui.Box(c).Absolute().Left(0).Bottom(0).Width(width * float32(progress)).Height(2).Background(embyRexGreen)
		}
	})
	return b.Clicked()
}
