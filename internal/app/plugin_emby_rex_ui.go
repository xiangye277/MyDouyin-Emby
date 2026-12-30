package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func (a *app) pluginEmbyRexHomeView(c *ui.Context, p *pluginApp, innerW float32) {
	if p == nil {
		return
	}
	prefix := "pl-" + p.id + "-rex-home"
	left := max(float32(44), a.pageLeft())
	a.registerBackToTopScroll(&p.homeScroll)
	ui.Scroll(c.Key(prefix + "-scroll")).Grow(1).Scrollbars(false).Background(ui.Hex("#07090D")).
		TrackScroll(&p.homeScroll).Children(func() {
		ui.Column(c.Key(prefix + "-page")).Gap(0).Children(func() {
			hasCards := false
			for _, section := range p.homeSections {
				if section.Type != "chips" && len(section.Cards) > 0 {
					hasCards = true
					break
				}
			}
			if p.homeErr != "" || !hasCards || p.homeLoading && !p.homeHasMore {
				ui.Column(c.Key(prefix+":status")).Padding(topBarHeight+onOff(innerW < 920, float32(60), 20), 44, 18, left).Gap(10).Children(func() {
					switch {
					case p.homeErr != "":
						blocked := strings.Contains(strings.ToUpper(p.homeErr), "CLIENT_BLOCKED")
						if blocked {
							a.embyRexEmpty(c, prefix+":blocked", "服务器拒绝了当前客户端", "403 · 请先确认服务器规则，再到连接设置中检查兼容客户端名。")
							if a.embyRexActionButton(c, prefix+":copy-error", "复制错误信息") {
								// Never copy a raw URL or server credentials from the error.
								c.WriteClipboardThen("MyEmby · 403 CLIENT_BLOCKED · 服务器拒绝了当前客户端", func(err error) {
									a.toast = onOff(err == nil, "已复制错误信息", "无法写入剪贴板")
								})
							}
							if a.embyRexActionButton(c, prefix+":retry-blocked", "重试") {
								a.pluginLoadHomeWithSnapshot(p, false, true)
							}
						} else {
							if hasCards {
								rawText(c, onOff(p.rexHomeAppendFailed, "追加失败 · 已保留现有推荐", "刷新失败 · 正在显示上次加载的内容")).FontSize(13).TextColor(ui.Hex("#FFB86B")).SingleLine()
							}
							a.pluginErrorBanner(c, prefix+":load-error", "未能加载推荐，请检查连接后重试。", func() {
								a.pluginLoadHomeWithSnapshot(p, p.rexHomeAppendFailed, true)
							})
						}
						if (blocked || !hasCards) && p.hasCap(plugin.CapSettings) && a.embyRexActionButton(c, prefix+":settings", onOff(blocked, "打开兼容设置", "连接设置")) {
							a.pluginOpenSettings(p)
						}
					case p.homeLoading && hasCards:
						rawText(c, "正在刷新推荐…").FontSize(13).TextColor(embyRexMuted).SingleLine()
					case p.homeLoading && p.rexHomeSkeleton:
						embyRexHomeSkeleton(c, prefix, max(float32(1), innerW-left-44))
					case p.homeLoaded && !p.homeLoading && len(p.dynamicCatalogChannels()) == 0 && p.hasCap(plugin.CapSettings) && !p.dynChannelsLoading:
						ui.Column(c.Key(prefix+":connect")).Padding(72, 16).AlignItems(ui.Center).Gap(14).Children(func() {
							ui.Icon(c, iconFilm).Size(46, 46).TextColor(embyRexGreen)
							rawText(c, "连接你的 Emby 影像库").FontSize(24).FontWeight(boldWeight(700)).TextColor(white)
							rawText(c, "添加服务器或检查现有连接，即可浏览电影、剧集与继续观看。").FontSize(14).TextColor(embyRexMuted).MaxLines(3)
							ui.Row(c.Key(prefix + ":connect-actions")).Gap(10).Wrap().Children(func() {
								if a.embyRexPrimaryButton(c, prefix+":connect-settings", "添加服务器") {
									a.pluginOpenSettings(p)
								}
								if a.embyRexActionButton(c, prefix+":see-local", "浏览本地媒体") {
									a.pluginSelectRootFor(p, pluginRootLocal)
								}
							})
						})
					case p.homeLoaded && !p.homeLoading:
						a.embyRexEmpty(c, prefix+":empty", "暂无推荐内容", "检查 Emby 连接与媒体库，或刷新推荐。")
						ui.Row(c.Key(prefix + ":empty-actions")).Gap(8).Children(func() {
							if a.embyRexPrimaryButton(c, prefix+":refresh", "刷新推荐") {
								a.pluginLoadHomeFor(p, false)
							}
							if p.hasCap(plugin.CapSettings) && a.embyRexActionButton(c, prefix+":settings", "连接设置") {
								a.pluginOpenSettings(p)
							}
						})
					}
				})
			}
			if !hasCards {
				ui.Column(c.Key(prefix+":display-empty")).Padding(0, 44, 20, left).Children(func() {
					a.pluginEmbyRexDisplaySettings(c, prefix+":display")
					a.embyRexModuleHome(c, p, max(float32(1), innerW-left-44))
					a.embyRexHomeFooter(c, p, prefix)
				})
				return
			}
			a.pluginEmbyRexHomeHeroView(c, p, innerW)
			ui.Column(c.Key(prefix+"-sections")).Padding(14, 44, 44, left).Gap(28).Children(func() {
				a.pluginEmbyRexDisplaySettings(c, prefix+":display")
				a.embyRexModuleHome(c, p, max(float32(1), innerW-left-44))
				a.embyRexHomeFooter(c, p, prefix)
			})
		})
	})
}

func embyRexHomeShelfOrder(sections []plugin.FeedSection) []int {
	first := -1
	for i, sec := range sections {
		if len(sec.Cards) == 0 || sec.Type == "chips" || sec.Type == "resume" || sec.Type == "nextup" {
			continue
		}
		if strings.Contains(sec.CardAspect, "16:9") || sec.Type == "latest" {
			first = i
			break
		}
	}
	order := make([]int, 0, len(sections))
	if first >= 0 {
		order = append(order, first)
	}
	for i := range sections {
		if i != first {
			order = append(order, i)
		}
	}
	return order
}

func embyRexHomeSkeleton(c *ui.Context, prefix string, width float32) {
	phase := float32(c.Now().UnixMilli()%1400) / 1400
	if !c.Preferences().ReduceMotion {
		c.After(50 * time.Millisecond)
	}
	block := func(key string, w, h float32) {
		b := ui.Box(c.Key(prefix + ":skeleton:" + key)).Width(min(width, w)).Height(h).Radius(8).Background(embyRexSurface2)
		if !c.Preferences().ReduceMotion {
			b.LinearGradient(ui.LinearGradient{Angle: 100, Stops: []ui.GradientStop{
				{Color: embyRexSurface2, At: max(0, phase-0.22)}, {Color: ui.Hex("#2A303B"), At: phase}, {Color: embyRexSurface2, At: min(1, phase+0.22)},
			}})
		}
	}
	ui.Column(c.Key(prefix+":skeleton-hero")).FillWidth().Height(340).Padding(24, 20).Gap(10).
		Radius(16).Background(embyRexSurface).Children(func() {
		rawText(c, "正在加载推荐片单…").FontSize(12).TextColor(embyRexMuted).SingleLine()
		ui.Box(c).Grow(1)
		inner := max(float32(1), width-40)
		block("title", min(inner, 300), 42)
		block("meta", min(inner, 208), 12)
		block("description", min(inner, 540), 14)
		block("actions", min(inner, 192), 42)
	})
	ui.Row(c.Key(prefix + ":skeleton-rail")).Gap(12).Children(func() {
		for i := range 3 {
			w := max(float32(1), (width-24)/3)
			block(strconv.Itoa(i), w, min(float32(160), w*9/16))
		}
	})
}

func (a *app) pluginEmbyRexHomeHeroView(c *ui.Context, p *pluginApp, innerW float32) {
	cards := embyRexHeroCards(p)
	if len(cards) == 0 {
		ui.Box(c).Height(topBarHeight + onOff(innerW < 920, float32(44), 0))
		return
	}
	idx := p.rexHeroIndex % len(cards)
	if idx < 0 {
		idx = 0
	}
	prefix := "pl-" + p.id + "-rex-hero"
	hero := ui.Box(c.Key(prefix)).Label(tl("推荐主视觉"))
	drag := ui.Local(hero, "rex-hero-drag", func() embyRexHeroDrag { return embyRexHeroDrag{} })
	if !c.WindowActive() || p.settings.open {
		drag.reset()
	}
	if len(cards) > 1 && !p.inputFocused(c) && !p.settings.open && !a.hubUI.open && p.homeScroll.Y < 70 {
		step := func(delta int) {
			p.rexHeroIndex = (idx + len(cards) + delta) % len(cards)
			p.rexHeroNext = time.Time{}
		}
		c.OnShortcut(0, ui.KeyLeft, func() { step(-1) })
		c.OnShortcut(0, ui.KeyRight, func() { step(1) })
		if !c.Preferences().ReduceMotion && c.WindowActive() && !p.rexHeroHold && !hero.Hovered() && !drag.down {
			now := c.Now()
			if p.rexHeroNext.IsZero() {
				p.rexHeroNext = now.Add(8 * time.Second)
			} else if !now.Before(p.rexHeroNext) {
				step(1)
				idx = p.rexHeroIndex
				p.rexHeroNext = now.Add(8 * time.Second)
			}
			c.After(p.rexHeroNext.Sub(now))
		} else {
			p.rexHeroNext = time.Time{}
		}
	} else {
		p.rexHeroNext = time.Time{}
	}
	card := p.bindPoster(cards[idx])
	title := pluginFirstNonEmpty(card.TMDBTitle, card.Title, card.ID)
	heroH := min(float32(672), max(float32(400), innerW*0.44))
	if innerW < 640 {
		heroH = 502 // leave room for wrapped titles, ratings and actions
	}
	titleSize := min(float32(66), max(float32(36), innerW*0.043))
	left := max(float32(44), a.pageLeft())
	copyW := min(float32(760), max(float32(1), innerW-left-44))
	heroBounds := hero.Bounds() // copy geometry; Elements cannot escape a build pass
	hero.Width(innerW).Height(heroH).Clip().Background(ui.Hex("#06111D")).
		Cursor(onOff(drag.down && drag.axis == 1, ui.CursorGrabbing, ui.CursorGrab)).
		HandleInput(func(ev ui.InputEvent) bool { return drag.input(ev, p, heroBounds, innerW, len(cards)) }).Children(func() {
		drag.exclusions = drag.exclusions[:0]
		a.embyRexHeroArt(c, p, cards, idx, innerW, drag.offset)
		embyRexBackdropShade(c)
		copy := ui.Column(c.Key(prefix+":copy")).Absolute().Left(left).Width(copyW).Bottom(42).Gap(11).Translate(drag.offset*.2, 0)
		copy.Children(func() {
			ui.Column(c.Key(prefix + ":title-row")).Gap(8).Children(func() {
				a.embyRexTitleMark(c, p, prefix+":title", card, copyW, onOff(innerW < 640, float32(90), 130), titleSize)
			})
			embyRexWorkMeta(c, prefix, card)
			if desc := strings.TrimSpace(card.Description); desc != "" {
				rawText(c, desc).FontSize(15).LineHeight(1.55).TextColor(ui.RGBA(255, 255, 255, 0.74)).MaxLines(2).MaxWidth(min(copyW, 620))
			}
			a.embyRexWorkRatings(c, p, prefix, card)
			a.embyRexWorkPlatforms(c, p, prefix, card, copyW)
			actions := ui.Row(c.Key(prefix + ":actions")).Gap(10).AlignItems(ui.Center).Wrap()
			drag.exclusions = append(drag.exclusions, actions.Bounds())
			actions.Children(func() {
				if card.ContentKind != plugin.ContentKindList && card.ContentKind != "boxset" {
					play := ui.ButtonBase(c.Key(prefix + ":play")).Height(52).PaddingX(24).Radius(26).Center().Label("播放")
					play.Background(onOff(play.Hovered(), ui.Hex("#E2F5DE"), white)).Shadow(0, 8, 22, -5, ui.RGBA(0, 0, 0, 0.35))
					play.Children(func() {
						ui.Column(c).Gap(1).Children(func() {
							rawText(c, "▶  播放").FontSize(15).FontWeight(boldWeight(700)).TextColor(ui.Hex("#0A0A0A")).SingleLine()
							if specs := embyRexSpecs(card); specs != "" {
								rawText(c, specs).FontSize(10).TextColor(ui.Hex("#555555")).MaxWidth(110).SingleLine()
							}
						})
					})
					if play.Clicked() {
						a.pluginOpenCardWithPlayback(p, card, true)
					}
				}
				a.embyRexWatchlistButton(c, p, prefix+":add", card.ID, title, card, true)
				a.embyRexHeroCollectButton(c, p, prefix+":collect", card)
				if a.embyRexActionButton(c, prefix+":details", "查看详情") {
					a.pluginOpenCardFor(p, card)
				}
			})
		})
		// Long text fallbacks and wrapped controls must not collide with the
		// host's search/title bar in a narrow window. Geometry settles from the
		// previous layout, rather than assuming every title is one short line.
		hero.Height(max(heroH, copy.Bounds().H+topBarHeight+onOff(innerW < 920, float32(60), 20)+58))
		if len(cards) > 1 {
			dots := ui.Row(c.Key(prefix + ":dots")).Absolute().Left(left - 6).Bottom(10).Gap(1).AlignItems(ui.Center)
			drag.exclusions = append(drag.exclusions, dots.Bounds())
			dots.Children(func() {
				for i := range cards {
					i := i
					active := i == idx
					d := ui.ButtonBase(c.Key(fmt.Sprintf("%s:dot:%d", prefix, i))).Height(22).Width(18).Center().Radius(9).
						Label("切换到第 " + strconv.Itoa(i+1) + " 个推荐")
					size := onOff(active, float32(7), float32(6))
					d.Children(func() {
						ui.Box(c).Width(size).Height(size).Radius(999).Background(onOff(active, white, ui.RGBA(255, 255, 255, 0.36)))
					})
					if d.Clicked() {
						p.rexHeroIndex = i
						p.rexHeroNext = time.Time{}
					}
				}
				if !c.Preferences().ReduceMotion {
					label := onOff(p.rexHeroHold, "继续轮播", "暂停轮播")
					if iconButton(c.Key(prefix+":hold"), onOff(p.rexHeroHold, iconPlay, iconPause), 12, embyRexMuted, label).Clicked() {
						p.rexHeroHold = !p.rexHeroHold
						p.rexHeroNext = time.Time{}
					}
				}
			})
		}
	})
}

func (a *app) embyRexWatchlistButton(c *ui.Context, p *pluginApp, key, id, title string, card plugin.CatalogCard, round ...bool) {
	if p.watchlist == nil || strings.TrimSpace(id) == "" {
		return
	}
	onList := p.watchlist.Has(id)
	label := onOff(onList, "移出待看", "加入待看")
	clicked := false
	if len(round) > 0 && round[0] {
		b := ui.ButtonBase(c.Key(key)).Width(52).Height(52).Radius(26).Center().Label(label).Tooltip(label).
			Background(ui.RGBA(50, 50, 54, 0.46)).Border(1, onOff(onList, embyRexGreen, embyRexBorderHi))
		b.Children(func() { rawText(c, onOff(onList, "✓", "+")).FontSize(21).TextColor(white).SingleLine() })
		clicked = b.Clicked()
	} else {
		clicked = a.embyRexPill(c, key, onOff(onList, "已待看", label), onList)
	}
	if !clicked {
		return
	}
	var err error
	if onList {
		err = p.watchlist.Remove(id)
	} else {
		err = p.watchlist.Add(plugin.WatchlistEntry{Source: p.id, ID: id, Title: title, PosterURL: card.PosterURL, BackdropURL: card.BackdropURL, TMDBID: card.TMDBID, AddedAt: time.Now().UnixMilli()})
	}
	a.toast = onOff(err != nil, "未能保存待看状态", onOff(onList, "已移出待看", "已加入待看"))
}

func (a *app) embyRexHeroCollectButton(c *ui.Context, p *pluginApp, key string, card plugin.CatalogCard) {
	id := strings.TrimSpace(card.ID)
	inter, ok := p.inst.(plugin.Interactor)
	if !ok || !p.hasCap(plugin.CapInteract) || id == "" || card.ContentKind == plugin.ContentKindList {
		return
	}
	collected := card.Social != nil && card.Social.Collected
	if state, known := p.rexHeroCollected[id]; known {
		collected = state
	}
	busy := p.rexHeroCollectBusy[id]
	label := onOff(busy, "保存中…", onOff(collected, "已收藏", "收藏"))
	b := ui.ButtonBase(c.Key(key+":"+id)).Width(52).Height(52).Radius(26).Center().
		Disabled(busy).Label(label).Tooltip(onOff(collected, "取消收藏", label)).Background(ui.RGBA(50, 50, 54, 0.46)).Border(1, onOff(collected, embyRexGreen, embyRexBorderHi))
	b.Children(func() {
		rawText(c, onOff(busy, "…", onOff(collected, "♥", "♡"))).FontSize(19).TextColor(onOff(collected, embyRexGreen, white)).SingleLine()
	})
	if !b.Clicked() || busy {
		return
	}
	if p.rexHeroCollectBusy == nil {
		p.rexHeroCollectBusy = map[string]bool{}
	}
	p.rexHeroCollectBusy[id] = true
	want, gen := !collected, p.rexAccountGen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := inter.Interact(ctx, id, plugin.InteractCollect, want)
		a.postTab(p, func() {
			if !a.pluginAlive(p) || gen != p.rexAccountGen {
				return
			}
			delete(p.rexHeroCollectBusy, id)
			if err != nil {
				a.toast = "未能更新收藏"
				return
			}
			p.embyRexConfirmFavorite(id, want)
			a.toast = onOff(want, "已收藏", "已取消收藏")
		})
	}()
}

func (p *pluginApp) embyRexConfirmFavorite(id string, on bool) {
	if p.rexHeroCollected == nil {
		p.rexHeroCollected = make(map[string]bool)
	}
	p.rexHeroCollected[id] = on
	if p.rexFavorites != nil {
		p.rexFavorites.search.gen++
		p.rexFavorites = nil
	}
	// The hero can still be saving when its details open. Update the same
	// work, not the card that happens to occupy the same carousel position.
	for _, pg := range p.stack {
		if pl := pg.player; pl != nil && pl.card.ID == id {
			if pl.detail.Social == nil {
				pl.detail.Social = &plugin.NoteSocial{}
			}
			pl.detail.Social.Collected = on
			if pl.card.Social != nil {
				pl.card.Social.Collected = on
			}
		}
	}
}

func (a *app) pluginEmbyRexCatalogView(c *ui.Context, p *pluginApp) {
	if p == nil {
		return
	}
	prefix := "pl-" + p.id + "-rex-cat"
	winW, _ := a.roomSize(c)
	contentW := max(float32(1), winW-a.pageLeft()-48)
	dynChs := p.dynamicCatalogChannels()
	activeCh, hasDynCh := p.activeCatalogChannel()
	fgs := p.catalogFilterGroups()
	var sortGroup plugin.FilterGroup
	for _, group := range fgs {
		if group.Key == "sort" {
			sortGroup = group
			break
		}
	}
	a.registerBackToTopScroll(&p.catalog.scroll)
	ui.Scroll(c.Key(prefix+"-scroll")).Grow(1).Scrollbars(false).Background(ui.Hex("#07090D")).
		TrackScroll(&p.catalog.scroll).Padding(18, 24, 44, 24).Gap(14).Children(func() {
		ui.Column(c.Key(prefix + ":head")).Gap(3).Children(func() {
			ui.Row(c.Key(prefix + ":title-row")).Gap(10).AlignItems(ui.Baseline).Children(func() {
				rawText(c, "影视库").FontSize(32).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
			})
			sub := pluginFirstNonEmpty(activeCh.Title, "Emby 媒体库")
			if len(p.catalog.items) > 0 {
				sub += fmt.Sprintf(" · 已加载 %d 部", len(p.catalog.items))
			}
			rawText(c, sub).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.48)).SingleLine()
		})

		ui.Row(c.Key(prefix + ":tabs-row")).AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
			ui.ScrollHorizontal(c.Key(prefix + ":tabs")).Scrollbars(false).Grow(1).MinWidth(min(float32(180), contentW)).Height(40).Gap(6).Children(func() {
				for _, ch := range dynChs {
					chItem := ch
					lbl := pluginFirstNonEmpty(chItem.Title, chItem.ID)
					selected := hasDynCh && activeCh.ID == chItem.ID
					btn := ui.ButtonBase(c.Key(prefix + ":tab:" + chItem.ID)).Height(34).PaddingX(16).
						Radius(999).AlignItems(ui.Center).Label(lbl)
					btn.Background(onOff(selected, white, ui.RGBA(255, 255, 255, 0.06))).
						Border(1, onOff(selected, white, ui.RGBA(255, 255, 255, 0.10))).Children(func() {
						ui.Text(c, lbl).FontSize(12.5).FontWeight(boldWeight(onOff(selected, 700, 500))).
							TextColor(onOff(selected, ui.Hex("#0A0A0A"), ui.RGBA(255, 255, 255, 0.66))).SingleLine()
					})
					if btn.Clicked() && !selected {
						p.activeCatalogCh = chItem.ID
						p.resetCatalogFiltersForChannel(chItem)
						if p.catalog.loading {
							p.catalog.reset() // invalidate the old channel's in-flight request
						}
						pluginResetScrollAndSticky(&p.catalog.scroll, &p.catalog.sticky)
						a.pluginLoadCatalogFor(p, false)
					}
				}
			})
			if p.hasCap(plugin.CapSearch) {
				a.pluginContentSearch(c, p, "pl-"+p.id, 0, min(contentW, float32(206)), -1)
			}
			if len(sortGroup.Options) > 0 && a.embyRexActionButton(c, prefix+":sort-toggle", onOff(p.rexCatalogSortOpen, "收起排序", "排序 ˅")) {
				p.rexCatalogSortOpen = !p.rexCatalogSortOpen
			}
			if a.pluginEmbyRexViewToggle(c, prefix+":poster", "海报", !p.rexListView) {
				p.rexListView = false
			}
			if a.pluginEmbyRexViewToggle(c, prefix+":list", "列表", p.rexListView) {
				p.rexListView = true
			}
		})

		if len(fgs) > 0 && (p.rexCatalogSortOpen || len(fgs) > 1 || fgs[0].Key != "sort" || len(p.rexCatalogDraft) > 0) {
			ui.ScrollHorizontal(c.Key(prefix + ":filters")).Scrollbars(false).Height(38).Gap(6).AlignItems(ui.Center).Children(func() {
				for _, fg := range fgs {
					group := fg
					if group.Key == "sort" {
						if !p.rexCatalogSortOpen {
							continue
						}
						rawText(c, "排序方式").FontSize(12).TextColor(embyRexMuted).SingleLine()
					}
					curVal := p.catFilters[group.Key]
					if pending, ok := p.rexCatalogDraft[group.Key]; ok {
						curVal = pending
					}
					for _, opt := range group.Options {
						o := opt
						if a.pluginEmbyRexFilterPill(c, fmt.Sprintf("%s:filter:%s:%s", prefix, group.Key, o.Value), o.Label, curVal == o.Value) && curVal != o.Value {
							if o.Value == p.catFilters[group.Key] {
								delete(p.rexCatalogDraft, group.Key)
							} else {
								if p.rexCatalogDraft == nil {
									p.rexCatalogDraft = map[string]string{}
								}
								p.rexCatalogDraft[group.Key] = o.Value
							}
						}
					}
				}
			})
			if len(p.rexCatalogDraft) > 0 {
				ui.Row(c.Key(prefix + ":filter-actions")).Gap(8).AlignItems(ui.Center).Children(func() {
					rawText(c, "筛选尚未应用").FontSize(12).TextColor(embyRexMuted).SingleLine()
					if !p.catalog.loading && a.embyRexPrimaryButton(c, prefix+":apply-filters", "应用筛选") {
						if p.catFilters == nil {
							p.catFilters = map[string]string{}
						}
						for key, value := range p.rexCatalogDraft {
							p.catFilters[key] = value
						}
						p.rexCatalogDraft = nil
						pluginResetScrollAndSticky(&p.catalog.scroll, &p.catalog.sticky)
						a.pluginLoadCatalogFor(p, false)
					}
					if a.embyRexActionButton(c, prefix+":discard-filters", "撤销选择") {
						p.rexCatalogDraft = nil
					}
				})
			}
		}

		a.pluginErrorBanner(c, prefix+":catalog", p.catalog.err, func() {
			a.pluginLoadCatalogFor(p, len(p.catalog.items) > 0 && p.catalog.hasMore)
		})
		if (p.catalog.loading || p.dynChannelsLoading) && len(p.catalog.items) == 0 {
			rawText(c, "正在检索影视库…").FontSize(14).TextColor(ui.RGBA(255, 255, 255, 0.52)).Padding(18, 0)
			embyRexCatalogSkeleton(c, prefix, contentW, p.rexListView, a.embyRexDisplay.Size)
			return
		}
		if p.catalog.loaded && len(p.catalog.items) == 0 && p.catalog.err == "" {
			a.embyRexEmpty(c, prefix+":empty", "没有符合筛选条件的影视", "试试其他媒体库或筛选条件")
			if len(fgs) > 0 && a.embyRexActionButton(c, prefix+":reset-filters", "恢复默认筛选") {
				p.resetCatalogFiltersForChannel(activeCh)
				pluginResetScrollAndSticky(&p.catalog.scroll, &p.catalog.sticky)
				a.pluginLoadCatalogFor(p, false)
			}
			if a.embyRexActionButton(c, prefix+":refresh-empty", "刷新影视库") {
				a.pluginLoadCatalogFor(p, false)
			}
			return
		}
		if p.rexListView {
			a.pluginEmbyRexListView(c, p, p.catalog.items)
		} else {
			const gap = 16
			cols := embyRexPosterColumns(contentW, a.embyRexDisplay.Size)
			cardW := (contentW - gap*float32(cols-1)) / float32(cols)
			ui.Column(c.Key(prefix + ":grid")).Gap(22).Children(func() {
				for i := 0; i < len(p.catalog.items); i += cols {
					end := min(i+cols, len(p.catalog.items))
					ui.Row(c.Key(fmt.Sprintf("%s:row:%d", prefix, i))).Gap(gap).AlignItems(ui.Start).Children(func() {
						for j := i; j < end; j++ {
							a.pluginEmbyRexPosterTile(c, p, fmt.Sprintf("%s:tile:%d", prefix, j), p.catalog.items[j], cardW)
						}
					})
				}
			})
		}
		if len(p.catalog.items) > 0 {
			rawText(c, fmt.Sprintf("已加载 %d 部 · 第 %d 页", len(p.catalog.items), max(1, p.catalog.page-1))).FontSize(12).TextColor(embyRexMuted).SingleLine()
		}
		if p.catalog.hasMore {
			more := ui.ButtonBase(c.Key(prefix+":more")).Height(38).PaddingX(20).Radius(999).
				AlignItems(ui.Center).Disabled(p.catalog.loading || p.catalog.err != "").Label("加载更多").
				Background(ui.RGBA(255, 255, 255, 0.06)).Border(1, ui.RGBA(255, 255, 255, 0.10))
			more.Children(func() {
				ui.Text(c, onOff(p.catalog.loading, "加载中…", "加载更多")).FontSize(12.5).
					TextColor(ui.RGBA(255, 255, 255, 0.66)).SingleLine()
			})
			if more.Clicked() && !p.catalog.loading {
				a.pluginLoadCatalogFor(p, true)
			}
		}
	})
}

func embyRexCatalogSkeleton(c *ui.Context, key string, width float32, list bool, size string) {
	if list {
		ui.Column(c.Key(key + ":loading-rows")).Gap(8).Children(func() {
			for i := range 4 {
				ui.Box(c.Key(fmt.Sprintf("%s:loading-row:%d", key, i))).FillWidth().Height(56).Radius(8).Background(embyRexSurface)
			}
		})
		return
	}
	const gap = 16
	cols := embyRexPosterColumns(width, size)
	w := (width - gap*float32(cols-1)) / float32(cols)
	ui.Row(c.Key(key + ":loading-posters")).Gap(gap).Children(func() {
		for i := range cols {
			ui.Column(c.Key(fmt.Sprintf("%s:loading-poster:%d", key, i))).Width(w).Gap(7).Children(func() {
				ui.Box(c).Width(w).Height(w * 1.4).Radius(12).Background(embyRexSurface)
				ui.Box(c).Width(w * 0.67).Height(12).Radius(4).Background(embyRexSurface2)
			})
		}
	})
}

func (a *app) pluginEmbyRexPosterTile(c *ui.Context, p *pluginApp, key string, raw plugin.CatalogCard, w float32) {
	card := p.bindPoster(raw)
	title := pluginFirstNonEmpty(card.Title, card.ID)
	imgH := w * 1.4
	btn := ui.ButtonBase(c.Key(key)).Width(w).Height(imgH + 38).Label(title)
	hovered := btn.Hovered()
	btn.Children(func() {
		ui.Column(c.Key(key + ":body")).Gap(7).Children(func() {
			ui.Box(c.Key(key+":poster")).Width(w).Height(imgH).Radius(12).Clip().
				Background(embyRexSurface).Border(1, onOff(hovered, embyRexBorderHi, embyRexBorder)).Children(func() {
				if p.img != nil {
					if bmp := p.img.getSized(card.PosterURL, coverEdge); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
					}
				}
				if badge := embyRexSpecs(card); badge != "" {
					ui.Row(c).Absolute().Top(9).Left(9).Height(20).PaddingX(7).Radius(5).
						AlignItems(ui.Center).Background(ui.RGBA(0, 0, 0, 0.62)).Children(func() {
						rawText(c, badge).FontSize(10).FontWeight(boldWeight(700)).MaxWidth(max(float32(1), w-32)).TextColor(white).SingleLine()
					})
				}
				if card.Watched {
					ui.Box(c).Absolute().Right(9).Top(9).Size(21, 21).Center().Radius(11).Background(embyRexGreen).Children(func() { rawText(c, "✓").FontSize(12).TextColor(white) })
				} else if pct := embyRexProgress(card); pct > 0 {
					ui.Box(c).Absolute().Left(0).Bottom(0).Width(w * float32(pct)).Height(3).Background(embyRexGreen)
				}
			})
			ui.Column(c.Key(key+":text")).Gap(2).Padding(0, 2, 0, 2).Children(func() {
				rawText(c, title).FontSize(13.5).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
				ui.Row(c.Key(key + ":meta")).Gap(4).AlignItems(ui.Baseline).Children(func() {
					if sub := embyRexMetaBase(card); sub != "" {
						rawText(c, sub).FontSize(11).TextColor(embyRexMuted).Shrink(1).MinWidth(0).SingleLine()
					}
					rating := strings.TrimSpace(card.TMDBRating)
					if rating == "" {
						rating = strings.TrimSpace(card.Score)
					}
					if rating != "" && rating != "0" && rating != "0.0" {
						rawText(c, "★ "+rating).FontSize(11).FontWeight(boldWeight(600)).TextColor(ui.Hex("#FFC700")).SingleLine()
					}
				})
			})
		})
	})
	if btn.Clicked() {
		a.pluginOpenCardFor(p, card)
	}
}
