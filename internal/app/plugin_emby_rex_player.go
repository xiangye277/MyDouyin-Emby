package app

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func (a *app) pluginEmbyRexPlayerView(c *ui.Context, p *pluginApp, pl *pluginPlayer) {
	if p == nil || pl == nil {
		return
	}
	prefix := "pl-" + p.id + "-rex-player"
	winW, winH := a.roomSize(c)
	contentW := max(float32(1), winW-a.pageLeft()-24)
	compact := contentW < 900
	drawerW := float32(330)
	if contentW < 1100 {
		drawerW = 280
	}
	// The reference package has no exact player screenshot. This is the Rex
	// visual language applied to the existing native stage, not a mock video.
	ui.Column(c.Key(prefix+"-root")).Grow(1).MinWidth(0).MinHeight(0).Background(ui.RGB(0, 0, 0)).
		Padding(48, 12, 12, 12).Gap(10).Children(func() {
		ui.Row(c.Key(prefix + ":body")).Grow(1).MinHeight(0).Gap(10).AlignItems(ui.Stretch).Children(func() {
			ui.Box(c.Key(prefix + ":stage-wrap")).Grow(1).MinHeight(0).MinWidth(0).Radius(14).Clip().Children(func() {
				a.pluginStage(c, p, pl, false)
			})
			if pl.drawerOpen && !compact {
				ui.Row(c.Key(prefix + ":drawer-wrap")).Width(drawerW).Shrink(0).MinHeight(0).
					AlignItems(ui.Stretch).Children(func() {
					a.pluginEmbyRexDrawer(c, p, pl, drawerW)
				})
			}
		})
		if pl.drawerOpen && compact {
			h := min(float32(240), winH*0.32, max(float32(120), winH-340))
			ui.Row(c.Key(prefix + ":drawer-bottom")).FillWidth().Height(h).Shrink(0).Radius(16).Clip().
				AlignItems(ui.Stretch).Children(func() { a.pluginEmbyRexDrawer(c, p, pl, contentW) })
		}
	})
}

// Transient view state belongs to the stage element, not the playback session.
// It cannot survive returning to details or replacing this player.
type embyRexPlayerUI struct {
	player       *pluginPlayer
	settingsOpen bool
}

func embyRexStageUI(stage ui.Element, pl *pluginPlayer) *embyRexPlayerUI {
	s := ui.Local(stage, "rex-player-ui", func() embyRexPlayerUI { return embyRexPlayerUI{player: pl} })
	if s.player != pl {
		*s = embyRexPlayerUI{player: pl}
	}
	return s
}

func embyRexTransportHeight(w float32, live bool) float32 {
	h := float32(52)
	if !live {
		h += 18
		if w < 520 {
			h += 24
		}
	}
	return h
}

const embyRexEpisodeHoverDelay = 250 * time.Millisecond

// A hover previews the existing episode panel without resizing the video.
// Only a deliberate click changes drawerOpen (the pinned side/bottom drawer).
// This state belongs to the opener element, not to the playback session.
type embyRexEpisodeHover struct {
	player        *pluginPlayer
	open, shut    bool
	nested        bool
	entered, left time.Time
	panel         ui.Rect
}

func (s *embyRexEpisodeHover) dismiss() {
	s.open, s.shut, s.nested = false, true, false
	s.entered, s.left = time.Time{}, time.Time{}
}

// The right-middle picture, not the whole rightmost strip of the window, is
// a second opener. Keep title/window actions, skip, seek, volume and fullscreen
// controls outside it. Reading the stage pointer adds no input-catching overlay.
func embyRexEpisodeRightHovered(stage ui.Element, pl *pluginPlayer) bool {
	if pl == nil || pl.pl.vp == nil || pl.pl.vp.Err() != nil || pl.detailOnly || pl.finished ||
		pl.isLive() || pl.isAudioStage() || len(pl.episodes) < 2 && !pl.episodesPartial {
		return false
	}
	bounds := stage.Bounds()
	x, y, over := stage.PointerPosition()
	band := min(float32(120), max(float32(56), bounds.W*.12))
	top := float32(88)
	bottom := max(float32(144), embyRexTransportHeight(bounds.W, false)+40)
	return over && bounds.W > band && bounds.H > top+bottom &&
		x >= bounds.W-band && x < bounds.W && y >= top && y < bounds.H-bottom
}

func (a *app) embyRexEpisodeHoverButton(c *ui.Context, p *pluginApp, pl *pluginPlayer, key string, width float32, active, rightOver, stageHovered bool) bool {
	label := onOff(pl.drawerOpen, "收起选集", "选集")
	b := ui.ButtonBase(c.Key(key)).Height(34).PaddingX(15).Radius(999).AlignItems(ui.Center).Label(label).
		Expanded(pl.drawerOpen)
	hot := b.Hovered() || b.FocusVisible()
	b.Background(onOff(pl.drawerOpen, white, onOff(hot, embyRexSurface2, embyRexSurface))).
		Border(1, onOff(b.FocusVisible(), embyRexGreen, onOff(pl.drawerOpen, white, onOff(hot, embyRexBorderHi, embyRexBorder))))
	b.Children(func() {
		ui.Text(c, label).FontSize(12.5).FontWeight(boldWeight(onOff(pl.drawerOpen, 700, 500))).
			TextColor(onOff(pl.drawerOpen, ui.Hex("#0A0A0A"), onOff(hot, white, ui.RGBA(255, 255, 255, .68)))).SingleLine()
	})
	s := ui.Local(b, "hover-preview", func() embyRexEpisodeHover { return embyRexEpisodeHover{player: pl} })
	if s.player != pl {
		*s = embyRexEpisodeHover{player: pl}
	}
	menuKey := key + ":preview"
	menus := a.bar()
	if b.Clicked() {
		pl.drawerOpen = !pl.drawerOpen // click/keyboard/touch keep the pinned drawer contract
		s.dismiss()
	}
	on := b.Hovered() || rightOver && stageHovered
	// A preview can cover the pointer that opened it, so hit-tested hover is
	// false during dismissal. Keep the geometric opener armed until the mouse
	// really leaves; otherwise Escape immediately reopens the edge preview.
	if !b.Hovered() && !rightOver {
		s.entered = time.Time{}
		if !s.open {
			s.shut = false
		}
	}
	otherMenu := !s.open && (len(menus.shown) > 0 || len(menus.showing) > 0)
	blocked := !active || pl.drawerOpen || pl.loading || pl.dragging || pl.seeking || menus.closing || otherMenu
	if blocked {
		s.dismiss()
	} else if !s.open {
		if on && !s.shut {
			if s.entered.IsZero() {
				s.entered = c.Now()
			}
			if wait := embyRexEpisodeHoverDelay - c.Now().Sub(s.entered); wait > 0 {
				c.After(wait)
			} else {
				s.open, s.left = true, time.Time{}
			}
		}
	} else {
		x, y, _ := b.PointerPosition()
		bounds := b.Bounds()
		// Include the short bridge between anchor and panel. Nested season
		// selection is an intentional interaction and holds its parent open.
		inside := on || rightOver || nearby(s.panel, bounds.X+x, bounds.Y+y, 12) || s.nested
		if inside {
			s.left = time.Time{}
		} else {
			if s.left.IsZero() {
				s.left = c.Now()
			}
			if wait := hoverGrace - c.Now().Sub(s.left); wait > 0 {
				c.After(wait)
			} else {
				s.dismiss()
			}
		}
	}
	wasOpen := s.open
	a.barPopover(c, menuKey, &s.open, func() ui.Element {
		return ui.PopoverBase(c.Key(menuKey), b, &s.open, func(panel ui.Element) {
			_, roomH := a.roomSize(c)
			w := min(float32(330), max(float32(1), width-24))
			h := min(float32(420), max(float32(80), roomH-240))
			panel.AttachTo(b, ui.AnchorBottomRight, ui.AnchorTopRight).MarginTop(8).
				Width(w).Height(h).Column().Label("选集预览").Radius(16).
				Shadow(0, 10, 28, -6, ui.RGBA(0, 0, 0, .6))
			if panel.Bounds().W > 0 {
				s.panel = panel.Bounds()
			}
			s.nested = a.pluginEmbyRexEpisodePanel(c, p, pl, w, menuKey+":content", "关闭选集预览", s.dismiss, s.dismiss)
		})
	})
	if wasOpen && !s.open {
		s.dismiss() // Escape/another menu must not immediately reopen under a stationary pointer
	}
	b.Expanded(pl.drawerOpen || s.open)
	return s.open
}

func (a *app) pluginEmbyRexStageHeader(c *ui.Context, p *pluginApp, pl *pluginPlayer, stage ui.Element, alpha float32, active bool) bool {
	if alpha <= .01 && !active {
		return false
	}
	w := stage.Bounds().W
	rightOver := embyRexEpisodeRightHovered(stage, pl)
	prefix := "pl-" + p.id + "-rex-header"
	padL, padR := float32(16), float32(16)
	if a.enlarged() {
		padL, padR = a.windowButtonsInset(c, 16)
	}
	row := ui.Row(c.Key(prefix)).Absolute().Top(0).Left(0).Right(0).Padding(14, padR, 24, padL).
		Gap(10).AlignItems(ui.Center).Opacity(alpha).ZIndex(15).
		Gradient(ui.RGBA(0, 0, 0, .65), ui.Transparent, 180)
	if !active {
		row.PassThrough()
	}
	previewOpen := false
	row.Children(func() {
		backLabel := "返回"
		if a.enlarged() {
			backLabel = onOff(a.videoFull(), "退出全屏", "退出网页全屏")
		}
		back := iconButton(c.Key(prefix+":back"), iconBack, 18, white, backLabel).
			Width(36).Height(36).Radius(18).Background(ui.RGBA(255, 255, 255, .10))
		if back.Clicked() {
			if a.enlarged() {
				a.setFullScreen(false)
			} else {
				a.pluginPopFor(p)
			}
		}
		ui.Column(c.Key(prefix + ":title")).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			rawText(c, pluginFirstNonEmpty(pl.detail.Card.Title, pl.card.Title, pl.card.ID)).FontSize(15).
				FontWeight(boldWeight(600)).TextColor(white).SingleLine()
			if sub := pl.currentEpisodeTitle(); sub != "" {
				rawText(c, sub).FontSize(11).TextColor(ui.RGBA(235, 235, 245, .6)).SingleLine()
			}
		})
		if w >= 620 {
			a.embyRexPlayerCollect(c, p, pl, prefix+":collect")
		}
		if len(pl.episodes) > 1 || pl.episodesPartial || len(pl.detail.Variants) > 1 || len(pl.detail.Related) > 0 || pl.drawerOpen {
			previewOpen = a.embyRexEpisodeHoverButton(c, p, pl, prefix+":episodes", w, active, rightOver, stage.Hovered())
		}
	})
	return active && (row.Hovered() || previewOpen)
}

func (a *app) embyRexPlayerCollect(c *ui.Context, p *pluginApp, pl *pluginPlayer, key string) {
	collected := (pl.detail.Social != nil && pl.detail.Social.Collected) || (pl.card.Social != nil && pl.card.Social.Collected)
	label := onOff(collected, "已收藏", "收藏")
	b := ui.ButtonBase(c.Key(key)).Height(30).PaddingX(12).Radius(15).Center().Label(label).
		Disabled(pl.interactBusy[plugin.InteractCollect]).Background(ui.RGBA(255, 255, 255, .10))
	b.Children(func() { rawText(c, label).FontSize(12).TextColor(white).SingleLine() })
	if b.Clicked() {
		a.pluginPlayerInteract(p, pl, plugin.InteractCollect)
	}
}

func (a *app) pluginEmbyRexControls(c *ui.Context, p *pluginApp, pl *pluginPlayer, s *embyRexPlayerUI, stage ui.Rect, at, dur time.Duration, alpha float32, active bool) {
	if alpha <= .01 && !active {
		return
	}
	prefix := "pl-" + p.id + "-rex-transport"
	narrow := stage.W < 520
	clock := func() {
		shown := at
		if pl.dragging {
			shown = time.Duration(float64(dur) * float64(pl.dragAt))
		}
		playerClock(c, biliClock(shown), biliClock(dur))
	}
	col := ui.Column(c.Key(prefix)).Absolute().Left(0).Right(0).Bottom(0).PaddingBottom(8).
		Opacity(alpha).Translate(0, (1-alpha)*8).
		Gradient(ui.Transparent, ui.RGBA(0, 0, 0, .76), 180)
	if !active {
		col.PassThrough()
	}
	col.Children(func() {
		if !pl.isLive() {
			a.pluginProgress(c, p, pl, at, dur)
			if narrow {
				ui.Row(c.Key(prefix + ":clock")).Height(24).PaddingX(14).AlignItems(ui.Center).Children(clock)
			}
		}
		ui.Row(c.Key(prefix + ":buttons")).Height(44).PaddingX(10).Gap(2).AlignItems(ui.Center).Children(func() {
			if iconButton(c.Key(prefix+":play"), onOff(pl.paused, iconPlay, iconPause), 18, white, onOff(pl.paused, "播放", "暂停")).Clicked() {
				a.pluginTogglePlayFor(p)
			}
			if len(pl.episodes) > 1 || pl.episodesPartial {
				prev := iconButton(c.Key(prefix+":prev"), iconBack, 16, onOff(pl.canPrev(), white, vid.faint), "上一集").Disabled(!pl.canPrev())
				next := iconButton(c.Key(prefix+":next"), iconNext, 16, onOff(pl.canNext(), white, vid.faint), "下一集").Disabled(!pl.canNext())
				if prev.Clicked() && pl.canPrev() {
					a.pluginStepEpisodeFor(p, -1)
				}
				if next.Clicked() && pl.canNext() {
					a.pluginStepEpisodeFor(p, 1)
				}
			}
			if !pl.isLive() && !narrow {
				clock()
			} else if pl.isLive() {
				rawText(c, "直播").FontSize(11).TextColor(white.Alpha(.7)).SingleLine()
			}
			ui.Box(c).Grow(1)
			a.pluginVolumeButton(c, p, pl)
			settings := iconButton(c.Key(prefix+":settings"), iconSettings, 17, white, "播放设置").Tooltip("播放设置").Expanded(s.settingsOpen)
			if settings.Clicked() {
				s.settingsOpen = !s.settingsOpen
			}
			a.pluginEmbyRexPlayerSettings(c, p, pl, s, settings, stage, at, dur)
			if iconButton(c.Key(prefix+":theater"), onOff(a.theater && !a.fullScreen(), iconUnfill, iconFillWindow), 16, white, onOff(a.theater && !a.fullScreen(), "退出网页全屏", "网页全屏")).Clicked() {
				a.toggleTheater()
			}
			if iconButton(c.Key(prefix+":full"), onOff(a.videoFull(), iconShrink, iconExpand), 17, white, onOff(a.videoFull(), "退出全屏", "全屏")).Clicked() {
				a.toggleFullScreen()
			}
		})
	})
}

func (a *app) pluginEmbyRexPlayerSettings(c *ui.Context, p *pluginApp, pl *pluginPlayer, s *embyRexPlayerUI, anchor ui.Element, stage ui.Rect, at, dur time.Duration) {
	prefix := "pl-" + p.id + "-rex-settings"
	a.barPopover(c, prefix, &s.settingsOpen, func() ui.Element {
		return ui.PopoverBase(c.Key(prefix), anchor, &s.settingsOpen, func(panel ui.Element) {
			panel.AttachTo(anchor, ui.AnchorTopRight, ui.AnchorBottomRight).MarginBottom(10).
				Width(min(float32(300), max(float32(220), stage.W-24))).Padding(14).Gap(10).Radius(18).
				Background(ui.Hex("#1C1C1E")).Border(1, ui.RGBA(255, 255, 255, .12)).
				Shadow(0, 10, 28, -6, ui.RGBA(0, 0, 0, .6)).Role(ui.RoleMenu)
			ui.Row(c.Key(prefix + ":head")).AlignItems(ui.Center).Children(func() {
				rawText(c, "播放设置").FontSize(14).FontWeight(boldWeight(600)).TextColor(white).Grow(1)
				if iconButton(c.Key(prefix+":close"), iconClose, 14, white, "关闭播放设置").Clicked() {
					s.settingsOpen = false
				}
			})
			ui.Scroll(c.Key(prefix + ":scroll")).Scrollbars(false).MaxHeight(max(float32(110), stage.H-150)).Label("播放设置选项").Gap(8).Children(func() {
				setting := func(key, label string, control func()) {
					ui.Row(c.Key(prefix + ":" + key)).MinHeight(32).Gap(10).AlignItems(ui.Center).Children(func() {
						rawText(c, label).FontSize(12).TextColor(ui.RGBA(235, 235, 245, .6)).Grow(1)
						control()
					})
				}
				setting("subtitle", "字幕", func() { a.pluginSubtitleMenu(c, p, pl) })
				if pl.hasAudioTracks() {
					setting("audio", "声音", func() { a.pluginAudioMenu(c, p, pl) })
				}
				if len(pl.lines) > 0 {
					setting("source", "播放线路", func() { a.pluginLineMenu(c, p, pl) })
				}
				if !pl.isLive() {
					setting("speed", "播放速度", func() { a.pluginSpeedMenu(c, p, pl) })
				}
				ui.Box(c).Height(1).Background(ui.RGBA(255, 255, 255, .10))
				if !pl.isLive() && !pl.isAudioStage() {
					status := pl.remoteSkip.status()
					note := map[string]string{"idle": "尚未请求在线时间点", "loading": "正在获取在线时间点…", "ready": "在线时间点已取得", "empty": "此作品暂无在线时间点", "unavailable": "缺少准确作品或季集身份", "error": "在线时间点暂不可用", "cancelled": "在线查询已取消"}[status.State]
					if status.State == "disabled" {
						note = "公共查询已关闭，仍使用服务器标记"
					}
					if status.State == "ready" && status.Source == "emby" {
						note = "已取得当前版本的 Emby 标记"
					}
					if status.State == "ready" && status.Source == "native" {
						note = "已取得 TheIntroDB 时间点"
					}
					if status.State == "ready" && status.HasIntro && !status.Mark.HasIntroStart {
						note = "仅片头结束点已知，可手动采用规则"
					}
					rawText(c, note).FontSize(11.5).TextColor(embyRexMuted)
					if !status.Loading && a.embyRexActionButton(c, prefix+":retry-skip", "重新获取时间点") {
						pl.remoteSkip.cancel()
						a.pluginStartRemoteSkipFetch(p, pl)
					}
					a.embyRexOnlineSkipSetting(c, prefix)
				}
				ui.Row(c.Key(prefix + ":tools")).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
					if !pl.isLive() && !pl.isAudioStage() {
						a.dramaSkipMenu(c, true, prefix+":skip", &pl.skip, at, dur, pl.skipHint(dur))
						if pl.currentEpisodeToken() != "" {
							a.pluginDownloadButton(c, p, pl)
						}
					}
					a.extPlayerButton(c, prefix+":ext", func() { a.pluginHandoffFor(p) })
					a.splitButton(c)
					winW, _ := a.roomSize(c)
					a.fitButton(c, prefix+":fit", a.fitFor(c, pl.pl.vp, stage.W, 0, a.drawerPanel(&pl.drawerOpen, sideW(winW))))
					if a.canShowRotateButton() {
						a.rotateVideoButton(c)
					}
					if toggleChip(c.Key(prefix+":clear"), "清屏", a.clear).Clicked() {
						a.setClear(!a.clear)
					}
					a.localBookmarkPill(c, prefix+":local-fav", pluginPlayerBookmarkItem(p, pl), 28, true)
					if pluginHasDanmaku(p, pl) {
						if chip(c.Key(prefix+":dm"), "弹幕", !a.dmHidden(p.mode())).Label(onOff(a.dmHidden(p.mode()), "开启弹幕", "关闭弹幕")).Clicked() {
							a.toggleDanmaku(p.mode())
							a.pluginEnsureDanmakuFor(p, pl)
						}
						a.danmakuSettingsButton(c, prefix+":dm-settings", &pl.dmSettingsOpen, nil)
					}
				})
				if stage.W < 620 {
					a.embyRexPlayerCollect(c, p, pl, prefix+":collect")
				}
			})
		})
	})
	if !s.settingsOpen {
		// A dismissed parent is no longer built, so its nested pickers cannot
		// observe barPopover.closing themselves. Do not leave a stale menu
		// pinning the HUD or reopening on a later player/settings visit.
		pl.lineOpen, pl.audioMenuOpen, pl.speedOpen, pl.subtitleOpen, pl.dmSettingsOpen = false, false, false, false, false
		pl.skip.open = false
	}
}

func (a *app) pluginEmbyRexDrawer(c *ui.Context, p *pluginApp, pl *pluginPlayer, width float32) {
	prefix := "pl-" + p.id + "-rex-episodes"
	a.pluginEmbyRexEpisodePanel(c, p, pl, width, prefix, "收起侧栏", func() { pl.drawerOpen = false }, nil)
}

// Both presentations use the same real episode/season/history UI. The hover
// preview owns only dismissal; the pinned drawer keeps its existing behavior.
func (a *app) pluginEmbyRexEpisodePanel(c *ui.Context, p *pluginApp, pl *pluginPlayer, width float32, prefix, closeLabel string, close, selected func()) bool {
	root := ui.Column(c.Key(prefix)).Width(width).Grow(1).Shrink(0).MinHeight(0).Radius(16).Clip().
		Background(ui.Hex("#1C1C1E")).Border(1, ui.RGBA(255, 255, 255, .10))
	state := ui.Local(root, "panels", func() struct{ season, related bool } { return struct{ season, related bool }{} })
	root.Children(func() {
		ui.Row(c.Key(prefix + ":header")).Height(48).PaddingX(14).Gap(8).AlignItems(ui.Center).Children(func() {
			rawText(c, "选集与季数").FontSize(14).FontWeight(boldWeight(600)).TextColor(white).Grow(1)
			if iconButton(c.Key(prefix+":close"), iconClose, 14, white, closeLabel).Clicked() {
				close()
			}
		})
		seasons, indices := pl.drawerEpisodes()
		ui.Row(c.Key(prefix+":season-row")).Padding(0, 14, 10, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			season := pluginFirstNonEmpty(pl.epSeason, "剧集")
			if len(seasons) == 1 {
				season = seasons[0]
			}
			if len(seasons) > 1 {
				b := ui.ButtonBase(c.Key(prefix + ":season")).Height(30).PaddingX(10).Radius(15).Row().Gap(7).AlignItems(ui.Center).
					Background(ui.RGBA(255, 255, 255, .08)).Label("选择播放季")
				b.Children(func() {
					rawText(c, season).FontSize(12).TextColor(white).SingleLine()
					ui.Icon(c, iconChevronDown).Size(12, 12).TextColor(white)
				})
				if b.Clicked() {
					state.season = !state.season
				}
				ui.PopoverBase(c.Key(prefix+":season-menu"), b, &state.season, func(panel ui.Element) {
					panel.AttachTo(b, ui.AnchorBottomLeft, ui.AnchorTopLeft).Width(min(width-28, 240)).Padding(6).Radius(12).
						Background(ui.Hex("#2C2C2E")).Border(1, ui.RGBA(255, 255, 255, .12))
					ui.Scroll(c.Key(prefix + ":season-list")).MaxHeight(230).Gap(2).Children(func() {
						for _, name := range seasons {
							if choice(c, name, pl.epSeason == name).Clicked() {
								pl.epSeason, pl.epGroup, pl.drawerScroll.Y = name, 0, 0
								state.season = false
							}
						}
					})
				})
			} else {
				rawText(c, season).FontSize(12).TextColor(white)
			}
			ui.Box(c).Grow(1)
			rawText(c, fmt.Sprintf("%d 集", len(indices))).FontSize(11).TextColor(ui.RGBA(235, 235, 245, .6)).SingleLine()
		})
		ui.Scroll(c.Key(prefix+":list")).Grow(1).MinHeight(0).Padding(0, 12, 12, 12).Gap(8).TrackScroll(&pl.drawerScroll).Children(func() {
			if pl.detailLoading && len(pl.episodes) == 0 {
				rawText(c, "正在加载剧集列表…").FontSize(12).TextColor(embyRexMuted)
				return
			}
			if len(pl.episodes) == 0 {
				rawText(c, "当前片源为单集或剧集列表为空").FontSize(12).TextColor(embyRexMuted)
			}
			groups := max(1, (len(indices)+pluginPlayerEpisodeGroupSize-1)/pluginPlayerEpisodeGroupSize)
			pl.epGroup = max(0, min(groups-1, pl.epGroup))
			if groups > 1 {
				ui.Row(c.Key(prefix + ":ranges")).Wrap().Gap(6).Children(func() {
					for group := range groups {
						label := fmt.Sprintf("%d-%d", group*pluginPlayerEpisodeGroupSize+1, min(len(indices), (group+1)*pluginPlayerEpisodeGroupSize))
						if a.embyRexPill(c, fmt.Sprintf("%s:range:%d", prefix, group), label, pl.epGroup == group) {
							pl.epGroup = group
						}
					}
				})
			}
			var saved plugin.HistoryEntry
			if p.hist != nil {
				saved, _ = p.hist.Get(pl.card.ID)
			}
			start := pl.epGroup * pluginPlayerEpisodeGroupSize
			for pos := start; pos < min(len(indices), start+pluginPlayerEpisodeGroupSize); pos++ {
				idx := indices[pos]
				ep := pl.episodes[idx]
				current := idx == pl.epIdx
				watched := ep.Watched || saved.Watched[ep.HistoryKey()]
				key := fmt.Sprintf("%s:episode:%d", prefix, idx)
				b := ui.ButtonBase(c.Key(key)).Height(64).Padding(6).Radius(10).Row().Gap(10).AlignItems(ui.Center).
					Label(pluginEpisodeLabel(ep, idx)).Border(1, onOff(current, white.Alpha(.65), ui.Transparent))
				b.Background(onOff(current, ui.RGBA(255, 255, 255, .10), onOff(b.Hovered(), ui.RGBA(255, 255, 255, .06), ui.Transparent)))
				b.Children(func() {
					ui.Box(c.Key(key + ":art")).Width(72).Height(44).Shrink(0).Radius(6).Clip().Center().Background(ui.RGBA(255, 255, 255, .06)).Children(func() {
						var image *ui.Bitmap
						if ep.ThumbnailURL != "" && p.img != nil {
							image = p.img.getSized(ep.ThumbnailURL, 160)
						}
						if image != nil {
							ui.Image(c, image).Fill().Fit(ui.Cover)
						} else {
							rawText(c, fmt.Sprintf("%02d", pos+1)).FontSize(18).TextColor(white.Alpha(.7))
						}
						progress := embyRexProgress(plugin.CatalogCard{ProgressPercent: ep.ProgressPercent, PositionSec: ep.PositionSec, DurationSec: ep.DurationSec})
						if watched {
							progress = 1
						}
						if progress > 0 {
							ui.Box(c).Absolute().Left(0).Bottom(0).Height(2).Width(72 * float32(progress)).Background(white)
						}
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
						rawText(c, pluginEpisodeShort(ep, idx)).FontSize(12.5).FontWeight(boldWeight(onOff(current, 600, 400))).TextColor(white).SingleLine()
						meta := onOff(current, "正在播放", onOff(watched, "已看", fmt.Sprintf("第 %d 集", max(1, ep.Number))))
						rawText(c, meta).FontSize(11).TextColor(ui.RGBA(235, 235, 245, .6)).SingleLine()
					})
				})
				if b.Clicked() && (!current || pl.finished || pl.errMsg != "") {
					a.pluginPlayEpisodeFor(p, idx)
					if selected != nil {
						selected()
					}
				}
			}
			if len(indices) > 1 && !pl.detailLoading && !pl.episodesPartial && !pl.isLive() && !pl.isAudioStage() && pl.stream.StreamURL != "" {
				ui.Row(c.Key(prefix + ":downloads")).Gap(6).Wrap().Children(func() {
					if episodePickPill(c.Key(prefix + ":pick")) {
						a.pluginPickEpisodes(p, pl, indices)
					}
					a.pluginDownloadAllPill(c.Key(prefix+":download"), p, pl, indices)
				})
			}
			if len(pl.detail.Related) > 0 || len(pl.detail.Variants) > 0 {
				b := ui.ButtonBase(c.Key(prefix + ":related")).Height(32).FillWidth().Row().AlignItems(ui.Center).Label("相关推荐")
				b.Children(func() {
					rawText(c, "相关推荐").FontSize(12).TextColor(embyRexMuted).Grow(1)
					ui.Icon(c, onOff(state.related, iconChevronDown, iconNext)).Size(12, 12).TextColor(embyRexMuted)
				})
				if b.Clicked() {
					state.related = !state.related
				}
				if state.related {
					a.pluginRelatedSection(c, p, pl, width)
				}
			}
			if _, ok := p.commentsCapable(); ok {
				if pl.comments == nil {
					pl.comments = newPluginComments(pl.card.ID)
				}
				a.pluginCommentsSection(c, p, pl.comments, "评论")
			}
		})
	})
	return state.season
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
