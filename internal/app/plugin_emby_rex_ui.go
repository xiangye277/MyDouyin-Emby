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

func embyRexHomeSubtitle(sec plugin.FeedSection) string {
	switch sec.Type {
	case "resume":
		return "Continue Watching"
	case "nextup":
		return "Up Next"
	case "latest":
		return "Recently Added"
	}
	title := strings.TrimSpace(sec.Title)
	switch {
	case strings.Contains(title, "继续观看"):
		return "Continue Watching"
	case strings.Contains(title, "接下来"):
		return "Up Next"
	case strings.Contains(title, "最近"):
		return "Recently Added"
	case strings.Contains(title, "收藏"):
		return "Favorites"
	}
	return "Discover"
}

func (a *app) pluginEmbyRexHomeView(c *ui.Context, p *pluginApp, innerW float32) {
	if p == nil {
		return
	}
	prefix := "pl-" + p.id + "-rex-home"
	left := max(float32(44), a.pageLeft())
	a.registerBackToTopScroll(&p.homeScroll)
	ui.Scroll(c.Key(prefix + "-scroll")).Grow(1).Background(ui.Hex("#07090D")).
		TrackScroll(&p.homeScroll).Children(func() {
		ui.Column(c.Key(prefix + "-page")).Gap(0).Children(func() {
			hasCards := false
			for _, section := range p.homeSections {
				if section.Type != "chips" && len(section.Cards) > 0 {
					hasCards = true
					break
				}
			}
			if p.homeErr != "" || !hasCards || p.homeLoading {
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
				return
			}
			a.pluginEmbyRexHomeHeroView(c, p, innerW)
			ui.Column(c.Key(prefix+"-sections")).Padding(14, 44, 44, left).Gap(28).Children(func() {
				for rank, idx := range embyRexHomeShelfOrder(p.homeSections) {
					sec := p.homeSections[idx]
					if sec.Type == "chips" || len(sec.Cards) == 0 {
						continue
					}
					a.pluginEmbyRexHomeSection(c, p, fmt.Sprintf("%s:sec:%d:%s", prefix, idx, sec.ID), sec, innerW-left-44, rank == 0)
				}
				if p.homeHasMore && !p.homeLoading && p.homeErr == "" && a.embyRexPrimaryButton(c, prefix+":more", "加载更多推荐") {
					a.pluginLoadHomeFor(p, true)
				}
				if !p.homeLoading && p.homeErr == "" && a.embyRexActionButton(c, prefix+":refresh-feed", "刷新推荐") {
					a.pluginLoadHomeWithSnapshot(p, false, true)
				}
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
	hero := ui.Box(c.Key(prefix))
	if len(cards) > 1 && !p.inputFocused(c) && !p.settings.open && !a.hubUI.open && p.homeScroll.Y < 70 {
		step := func(delta int) {
			p.rexHeroIndex = (idx + len(cards) + delta) % len(cards)
			p.rexHeroNext = time.Time{}
		}
		c.OnShortcut(0, ui.KeyLeft, func() { step(-1) })
		c.OnShortcut(0, ui.KeyRight, func() { step(1) })
		if !c.Preferences().ReduceMotion && c.WindowActive() && !p.rexHeroHold && !hero.Hovered() {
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
	hero.Width(innerW).Height(heroH).Clip().Background(ui.Hex("#06111D")).Children(func() {
		if p.img != nil {
			bmp := p.img.getSized(card.BackdropURL, wideCoverEdge)
			if bmp == nil {
				bmp = p.img.getSized(card.PosterURL, wideCoverEdge)
			}
			if bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
			}
		}
		embyRexBackdropShade(c)
		ui.Column(c.Key(prefix + ":copy")).Absolute().Left(left).Width(copyW).Bottom(42).Gap(11).Children(func() {
			ui.Row(c.Key(prefix + ":title-row")).Gap(16).AlignItems(ui.Baseline).Wrap().Children(func() {
				rawText(c, title).FontSize(titleSize).FontWeight(boldWeight(700)).TextColor(white).SingleLine().MaxWidth(copyW)
				if en := strings.TrimSpace(card.EnglishTitle); en != "" && !strings.EqualFold(en, title) {
					rawText(c, en).Italic().FontSize(onOff(innerW < 800, float32(17), 23)).TextColor(ui.RGBA(255, 255, 255, 0.72)).SingleLine().MaxWidth(copyW)
				}
			})
			embyRexWorkMeta(c, prefix, card)
			if desc := strings.TrimSpace(card.Description); desc != "" {
				rawText(c, desc).FontSize(15).LineHeight(1.55).TextColor(ui.RGBA(255, 255, 255, 0.74)).MaxLines(2).MaxWidth(min(copyW, 620))
			}
			a.embyRexWorkRatings(c, p, prefix, card)
			ui.Row(c.Key(prefix + ":actions")).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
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
		if len(cards) > 1 {
			ui.Row(c.Key(prefix + ":dots")).Absolute().Left(left - 6).Bottom(10).Gap(1).AlignItems(ui.Center).Children(func() {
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

func (a *app) pluginEmbyRexHomeSection(c *ui.Context, p *pluginApp, key string, sec plugin.FeedSection, width float32, featured bool) {
	watching := sec.Type == "resume" || sec.Type == "nextup"
	landscape := watching || (featured && sec.Type == "latest") || strings.Contains(sec.CardAspect, "16:9")
	const gap = 16
	cardW := max(float32(143), min(float32(215), (width-6*gap)/7))
	cardH := cardW*1.4 + 48
	if landscape {
		cols := onOff(watching, float32(4), 5)
		cardW = min(float32(380), max(float32(173), (width-(cols-1)*gap)/cols))
		cardH = cardW * 9 / 16
		if !watching {
			cardH += 43
		}
	}
	railH := cardH + 10
	ui.Column(c.Key(key)).Gap(10).Children(func() {
		ui.Row(c.Key(key + ":head")).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Row(c.Key(key + ":title")).Shrink(1).MinWidth(0).Gap(8).AlignItems(ui.Baseline).Children(func() {
				rawText(c, sec.Title).FontSize(23).FontWeight(boldWeight(700)).TextColor(white).SingleLine().Shrink(1).MinWidth(0)
				if width >= 560 {
					rawText(c, embyRexHomeSubtitle(sec)).Italic().FontSize(16).TextColor(embyRexMuted).SingleLine()
				}
			})
			ui.Box(c).Grow(1)
			if sec.More != "" {
				b := ui.ButtonBase(c.Key(key + ":more")).Height(28).PaddingX(8).Radius(999).
					AlignItems(ui.Center).Label("查看全部")
				b.Children(func() {
					ui.Text(c, "查看全部 ›").FontSize(13).TextColor(onOff(b.Hovered(), white, embyRexMuted)).SingleLine()
				})
				if b.Clicked() {
					a.pluginOpenListFor(p, sec.Title, sec.More)
				}
			}
		})
		ui.ScrollHorizontal(c.Key(key+":rail")).Height(railH).Gap(gap).Padding(0, 0, 8, 0).Children(func() {
			for i, raw := range sec.Cards {
				a.pluginEmbyRexHomeCard(c, p, fmt.Sprintf("%s:card:%d", key, i), raw, cardW, cardH, landscape, watching)
			}
		})
	})
}

func (a *app) pluginEmbyRexHomeCard(c *ui.Context, p *pluginApp, key string, raw plugin.CatalogCard, w, h float32, landscape, watching bool) {
	card := p.bindPoster(raw)
	title := pluginFirstNonEmpty(card.Title, card.ID)
	btn := ui.ButtonBase(c.Key(key)).Width(w).Height(h).Radius(12).Clip().Label(title)
	btn.Children(func() {
		if watching {
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(embyRexSurface)
			if p.img != nil {
				if bmp := p.img.getSized(pluginFirstNonEmpty(card.BackdropURL, card.PosterURL), wideCoverEdge); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				}
			}
			ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(96).
				Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.90), 180)
			ui.Column(c.Key(key + ":copy")).Absolute().Left(14).Right(14).Bottom(12).Gap(2).Children(func() {
				rawText(c, title).FontSize(15).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
				sub := pluginFirstNonEmpty(card.Remarks, embyRexMeta(card))
				if sub != "" {
					rawText(c, sub).FontSize(11).TextColor(ui.RGBA(255, 255, 255, 0.66)).SingleLine()
				}
			})
			if pct := embyRexProgress(card); pct > 0 {
				ui.Box(c).Absolute().Left(0).Bottom(0).Height(3).Width(w * float32(pct)).Background(ui.Hex("#FFFFFF"))
			}
		} else {
			imgH := onOff(landscape, h-43, h-48)
			art := onOff(landscape, pluginFirstNonEmpty(card.BackdropURL, card.PosterURL), card.PosterURL)
			ui.Column(c.Key(key + ":body")).Width(w).Gap(7).Children(func() {
				ui.Box(c.Key(key+":poster")).Width(w).Height(imgH).Radius(12).Clip().Background(embyRexSurface).Border(1, onOff(btn.Hovered(), embyRexBorderHi, embyRexBorder)).Children(func() {
					if p.img != nil {
						if bmp := p.img.getSized(art, onOff(landscape, wideCoverEdge, coverEdge)); bmp != nil {
							ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
						}
					}
				})
				ui.Column(c.Key(key+":text")).Gap(2).Padding(0, 2, 0, 2).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
						rawText(c, title).FontSize(14).FontWeight(boldWeight(700)).TextColor(onOff(btn.Hovered(), embyRexGreen, white)).Grow(1).Shrink(1).MinWidth(0).SingleLine()
						if specs := embyRexSpecs(card); landscape && specs != "" {
							rawText(c, specs).FontSize(10).TextColor(embyRexMuted).MaxWidth(w * .34).SingleLine()
						}
					})
					ui.Row(c.Key(key + ":meta")).Gap(4).AlignItems(ui.Baseline).Children(func() {
						if sub := embyRexMetaBase(card); sub != "" {
							rawText(c, sub).FontSize(11).TextColor(embyRexMuted).Shrink(1).MinWidth(0).SingleLine()
						}
						if score := pluginFirstNonEmpty(card.TMDBRating, card.Score); score != "" && score != "0" && score != "0.0" {
							rawText(c, "★ "+score).FontSize(11).TextColor(ui.Hex("#FFC700")).SingleLine()
						}
					})
				})
			})
		}
	})
	if btn.Clicked() {
		a.pluginOpenCardFor(p, card)
	}
}

func embyRexProgress(card plugin.CatalogCard) float64 {
	if card.ProgressPercent > 0 {
		return min(1, card.ProgressPercent/100)
	}
	if card.PositionSec > 0 && card.DurationSec > 0 {
		return min(1, card.PositionSec/card.DurationSec)
	}
	return 0
}

func (a *app) pluginEmbyRexDetailView(c *ui.Context, p *pluginApp, pl *pluginPlayer) {
	if p == nil || pl == nil {
		return
	}
	card := pl.detail.Card
	if strings.TrimSpace(card.Title) == "" {
		card = pl.card
	}
	card = p.bindPoster(card)
	title := pluginFirstNonEmpty(card.TMDBTitle, card.Title, card.ID)
	platforms := embyDisplayPlatforms(card.Platforms)
	winW, _ := a.roomSize(c)
	left := max(float32(44), a.pageLeft())
	copyW := max(float32(1), winW-left-44)
	heroH := min(float32(560), max(float32(420), winW*0.42))
	if winW < 680 {
		heroH = 530
	}
	titleSize := min(float32(54), max(float32(32), winW*0.04))
	prefix := "pl-" + p.id + "-rex-detail"
	ui.Scroll(c.Key(prefix + "-scroll")).Grow(1).Background(ui.Hex("#07090D")).Children(func() {
		ui.Column(c.Key(prefix + "-page")).Gap(0).Children(func() {
			ui.Box(c.Key(prefix + ":backdrop")).Width(winW).Height(heroH).Clip().
				Background(ui.Hex("#0B0D12")).Children(func() {
				if p.img != nil {
					bmp := p.img.getSized(card.BackdropURL, wideCoverEdge)
					if bmp == nil {
						bmp = p.img.getSized(card.PosterURL, wideCoverEdge)
					}
					if bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
					}
				}
				embyRexBackdropShade(c)
				ui.Column(c.Key(prefix + ":copy")).Absolute().Left(left).Width(min(float32(860), copyW)).Bottom(32).Gap(7).Children(func() {
					rawText(c, title).FontSize(titleSize).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
					if en := strings.TrimSpace(card.EnglishTitle); en != "" && !strings.EqualFold(en, title) {
						rawText(c, en).Italic().FontSize(19).TextColor(ui.RGBA(255, 255, 255, 0.72)).SingleLine()
					}
					embyRexWorkMeta(c, prefix, card)
					a.embyRexWorkRatings(c, p, prefix, card)
					if desc := strings.TrimSpace(card.Description); desc != "" {
						rawText(c, desc).FontSize(13).TextColor(ui.RGBA(255, 255, 255, 0.72)).MaxLines(2).MaxWidth(860)
					}
					ui.Row(c.Key(prefix + ":actions")).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
						playLabel, playSub := "播放", ""
						switch {
						case len(pl.episodes) == 0 && pl.detailLoading:
							playLabel = "正在加载…"
						case len(pl.episodes) == 0:
							playLabel = "暂无可播放内容"
						default:
							if len(pl.episodes) > 1 {
								playSub = pl.currentEpisodeTitle()
							}
							if pl.resume > 0 {
								playLabel = "继续播放"
								if playSub != "" {
									playSub += " · "
								}
								playSub += formatClock(pl.resume)
							}
						}
						ready := len(pl.episodes) > 0
						ink := onOff(ready, ui.Hex("#0A0A0A"), embyRexMuted)
						play := ui.ButtonBase(c.Key(prefix + ":play")).Height(52).PaddingX(20).Radius(26).Gap(10).
							AlignItems(ui.Center).Disabled(!ready).Background(onOff(ready, white, embyRexSurface)).Label(strings.TrimSpace(playLabel + " " + playSub))
						play.Children(func() {
							if ready {
								rawText(c, "▶").FontSize(14).TextColor(ink).SingleLine()
							}
							ui.Column(c).Gap(2).Children(func() {
								rawText(c, playLabel).FontSize(14).FontWeight(boldWeight(700)).TextColor(ink).SingleLine()
								if playSub != "" {
									rawText(c, playSub).FontSize(11).TextColor(ui.Hex("#555555")).MaxWidth(min(float32(240), max(float32(60), copyW-62))).SingleLine()
								}
							})
						})
						if play.Clicked() && ready {
							a.pluginPlayEpisodeAtFor(p, max(0, min(pl.epIdx, len(pl.episodes)-1)), pl.resume)
						}
						a.embyRexWatchlistButton(c, p, prefix+":watchlist", pluginFirstNonEmpty(card.ID, pl.card.ID), title, card)
						collected := (pl.detail.Social != nil && pl.detail.Social.Collected) || (pl.card.Social != nil && pl.card.Social.Collected)
						collectLabel := onOff(collected, "取消收藏", "收藏")
						collect := ui.ButtonBase(c.Key(prefix+":collect")).Width(44).Height(44).Radius(999).
							Center().Tooltip(collectLabel).Background(ui.RGBA(255, 255, 255, 0.12)).
							Border(1, onOff(collected, embyRexGreen, embyRexBorderHi)).Disabled(pl.interactBusy[plugin.InteractCollect] || p.rexHeroCollectBusy[card.ID]).Label(collectLabel)
						collect.Children(func() {
							ui.Text(c, onOff(collected, "♥", "♡")).FontSize(18).TextColor(onOff(collected, embyRexGreen, white)).SingleLine()
						})
						if collect.Clicked() {
							a.pluginPlayerInteract(p, pl, plugin.InteractCollect)
						}
						isWatched := pl.detail.Card.Watched || pl.card.Watched || (pl.detail.Social != nil && pl.detail.Social.Liked)
						watched := ui.ButtonBase(c.Key(prefix+":watched")).Width(44).Height(44).Radius(999).
							Center().Background(ui.RGBA(255, 255, 255, 0.12)).Disabled(pl.interactBusy[plugin.InteractWatched]).
							Border(1, onOff(isWatched, embyRexGreen, embyRexBorderHi)).Label(onOff(isWatched, "取消已看", "标记已看"))
						watched.Children(func() {
							ui.Text(c, "✓").FontSize(18).TextColor(onOff(isWatched, embyRexGreen, white)).SingleLine()
						})
						if watched.Clicked() {
							a.pluginPlayerInteract(p, pl, plugin.InteractWatched)
						}
						if id := pluginFirstNonEmpty(card.ID, pl.card.ID); id != "" && strings.EqualFold(card.ContentKind, "series") {
							subscribed := embyCoreSubscribed(a, id)
							if a.embyRexPill(c, prefix+":subscribe", onOff(subscribed, "已订阅", "订阅剧集"), subscribed) {
								entry := plugin.WatchlistEntry{Source: p.id, ID: id, Title: title, PosterURL: card.PosterURL, BackdropURL: card.BackdropURL, TMDBID: card.TMDBID, AddedAt: time.Now().UnixMilli()}
								if setEmbyCoreSubscription(a, entry, !subscribed) {
									a.toast = onOff(subscribed, "已取消订阅", "已订阅")
								} else {
									a.toast = "未能更新订阅"
								}
							}
						}
					})
					if len(platforms) > 0 {
						ui.Row(c.Key(prefix + ":platforms")).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
							rawText(c, "平台信息").FontSize(11).TextColor(ui.RGBA(255, 255, 255, 0.42)).SingleLine()
							for i, platform := range platforms {
								if i >= 5 {
									break
								}
								name := strings.TrimSpace(platform.Name)
								if bmp := embyPlatformLogoBitmap(name); bmp != nil {
									ui.Row(c).Height(28).PaddingX(8).Radius(6).AlignItems(ui.Center).
										Background(ui.Hex("#0F1115")).Children(func() {
										ui.Image(c, bmp).Width(70).Height(18).Fit(ui.Contain)
									})
									continue
								}
								if name != "" {
									ui.Text(c, name).FontSize(11).TextColor(ui.RGBA(255, 255, 255, 0.70)).SingleLine()
								}
							}
						})
					}
				})
			})
			ui.Column(c.Key(prefix+":episodes")).Padding(18, 44, 20, left).Gap(12).Children(func() {
				// A film has a playable source, not a season of one episode.
				if len(pl.episodes) == 1 && (card.ContentKind == "movie" || card.ContentKind == "video") {
					return
				}
				collection := card.ContentKind == "boxset"
				ui.Row(c.Key(prefix + ":episodes-head")).AlignItems(ui.Baseline).Gap(10).Children(func() {
					rawText(c, onOff(collection, "合集内容", "选集")).FontSize(22).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
					count := len(pl.episodes)
					if count > 0 {
						rawText(c, fmt.Sprintf("共 %d %s", count, onOff(collection, "部", "集"))).FontSize(12).TextColor(embyRexMuted).SingleLine()
					}
				})
				if len(pl.episodes) == 0 {
					if pl.detailLoading {
						rawText(c, "正在加载选集…").FontSize(13).TextColor(embyRexMuted).SingleLine()
					} else if pl.detailErr != "" {
						a.pluginErrorBanner(c, prefix+":episodes", "选集加载失败，请检查连接后重试。", func() { a.pluginLoadDetailAndEpisodes(p, pl, false) })
					} else {
						a.embyRexEmpty(c, prefix+":episodes-empty", "暂无可播放内容", "")
					}
					return
				}
				seasons := []string{}
				seen := map[string]bool{}
				for _, ep := range pl.episodes {
					season := pluginFirstNonEmpty(ep.Track, "未分季")
					if !seen[season] {
						seen[season] = true
						seasons = append(seasons, season)
					}
				}
				season := pl.rexDetailSeason
				if !seen[season] {
					idx := max(0, min(pl.epIdx, len(pl.episodes)-1))
					season = pluginFirstNonEmpty(pl.episodes[idx].Track, "未分季")
				}
				if len(seasons) > 1 {
					ui.ScrollHorizontal(c.Key(prefix + ":seasons")).Height(38).Gap(6).Children(func() {
						for _, label := range seasons {
							if a.embyRexPill(c, prefix+":season:"+label, label, label == season) {
								pl.rexDetailSeason = label
							}
						}
					})
				}
				ui.ScrollHorizontal(c.Key(prefix+":episodes-rail:"+season)).Height(144).Gap(12).Padding(0, 0, 8, 0).Children(func() {
					for i, ep := range pl.episodes {
						if pluginFirstNonEmpty(ep.Track, "未分季") != season {
							continue
						}
						epTitle := pluginFirstNonEmpty(ep.Title, ep.Key, fmt.Sprintf("第 %d 集", ep.Number))
						current := i == pl.epIdx
						progress := embyRexProgress(plugin.CatalogCard{ProgressPercent: ep.ProgressPercent, PositionSec: ep.PositionSec, DurationSec: ep.DurationSec})
						if current && pl.resume > 0 && ep.DurationSec > 0 && !ep.Watched {
							progress = min(1, pl.resume.Seconds()/ep.DurationSec)
						}
						if ep.Watched {
							progress = 1
						}
						b := ui.ButtonBase(c.Key(fmt.Sprintf("%s:ep:%d", prefix, i))).Width(228).Height(128).
							Radius(12).Clip().Background(embyRexSurface).Label(epTitle)
						b.Children(func() {
							if p.img != nil {
								bmp := p.img.getSized(ep.ThumbnailURL, wideCoverEdge)
								if bmp == nil {
									bmp = p.img.getSized(card.BackdropURL, wideCoverEdge)
								}
								if bmp != nil {
									ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
								}
							}
							ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(72).
								Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.92), 180)
							ui.Column(c.Key(fmt.Sprintf("%s:ep-copy:%d", prefix, i))).Absolute().Left(12).Right(12).Bottom(10).Gap(2).Children(func() {
								rawText(c, epTitle).FontSize(14).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
								sub := ep.Key
								if current {
									sub = strings.TrimPrefix(sub+onOff(collection, " · 当前影片", " · 当前集"), " · ")
								}
								if ep.Watched {
									sub = strings.TrimPrefix(sub+" · 已看", " · ")
								} else if progress > 0 {
									sub = strings.TrimPrefix(sub+fmt.Sprintf(" · %.0f%%", progress*100), " · ")
								}
								if sub != "" {
									rawText(c, sub).FontSize(11).TextColor(ui.RGBA(255, 255, 255, 0.62)).SingleLine()
								}
							})
							if progress > 0 {
								ui.Box(c).Absolute().Bottom(0).Left(0).Width(228 * float32(progress)).Height(3).Background(embyRexGreen)
							}
							if current || b.Hovered() {
								ui.Box(c).Absolute().Top(0).Bottom(0).Left(0).Right(0).Radius(12).Border(1, onOff(current, white, embyRexBorderHi))
							}
						})
						if b.Clicked() {
							a.pluginPlayEpisodeFor(p, i)
						}
					}
				})
			})
			a.embyRexWorkExtras(c, p, pl, card, left, copyW)
		})
	})
	back := ui.ButtonBase(c.Key(prefix+":back")).Absolute().Top(16).Left(left).Width(40).Height(40).
		Radius(999).Center().Background(ui.RGBA(0, 0, 0, 0.58)).
		Border(1, ui.RGBA(255, 255, 255, 0.20)).Label("返回")
	back.Children(func() {
		ui.Icon(c, iconBack).Size(18, 18).TextColor(white)
	})
	if back.Clicked() {
		a.pluginPopFor(p)
	}
}

// Emby's variants are similar works, not extra seasons. Use the metadata
// supplied by the library, including person ids to disambiguate equal names.
func (a *app) embyRexWorkExtras(c *ui.Context, p *pluginApp, pl *pluginPlayer, card plugin.CatalogCard, left, width float32) {
	const key = "pl-emby-rex-detail:extras"
	ui.Column(c.Key(key)).Padding(0, 44, 44, left).Gap(22).Children(func() {
		people := make(map[string]string)
		for _, tag := range pl.detail.Tags {
			if strings.HasPrefix(tag.Param, "person:") {
				people[tag.Label] = tag.Param
			}
		}
		if len(card.Actors)+len(card.Directors) > 0 {
			ui.Column(c.Key(key + ":cast")).Gap(12).Children(func() {
				rawText(c, "演职人员").FontSize(21).FontWeight(boldWeight(700)).TextColor(white)
				ui.ScrollHorizontal(c.Key(key + ":people")).Height(63).Gap(12).Children(func() {
					seen := make(map[string]bool)
					for _, group := range []struct {
						role  string
						names []string
					}{{"导演", card.Directors}, {"演员", card.Actors}} {
						for _, name := range group.names {
							name = strings.TrimSpace(name)
							if name == "" || seen[name] {
								continue
							}
							seen[name] = true
							b := ui.ButtonBase(c.Key(key + ":person:" + name)).Height(52).PaddingX(11).Gap(9).Radius(12).AlignItems(ui.Center).Label(name).Tooltip("查找作品 · " + name)
							b.Background(onOff(b.Hovered(), embyRexSurface2, embyRexSurface)).Children(func() {
								ui.Box(c).Size(34, 34).Center().Radius(17).Background(embyRexGreen.Alpha(.14)).Children(func() { ui.Icon(c, iconUser).Size(18, 18).TextColor(embyRexGreen) })
								ui.Column(c).Gap(2).Children(func() {
									rawText(c, name).FontSize(13).FontWeight(boldWeight(600)).TextColor(white).MaxWidth(176).SingleLine()
									rawText(c, group.role).FontSize(11).TextColor(embyRexMuted).SingleLine()
								})
							})
							if b.Clicked() {
								if id := people[name]; id != "" {
									a.pluginOpenListFor(p, name, id)
								} else {
									pg := &pluginPage{kind: pluginPageSearch, title: name, query: name, search: newPluginCardList()}
									p.push(pg)
									a.pluginLoadSearchPage(p, pg, false)
								}
							}
						}
					}
				})
			})
		}
		if len(card.Genres) > 0 {
			ui.Row(c.Key(key + ":genres")).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
				rawText(c, "类型").FontSize(14).TextColor(embyRexMuted)
				for i, genre := range card.Genres {
					if strings.TrimSpace(genre) != "" && a.embyRexActionButton(c, fmt.Sprintf("%s:genre:%d", key, i), genre) {
						pg := &pluginPage{kind: pluginPageSearch, title: genre, list: "genre:" + genre, browse: &plugin.BrowseQuery{Genre: genre}, search: newPluginCardList()}
						p.push(pg)
						a.pluginLoadSearchPage(p, pg, false)
					}
				}
			})
		}
		if len(pl.detail.Variants) > 0 || len(pl.detail.Related) > 0 {
			related := plugin.FeedSection{Title: "相似作品", Cards: pl.detail.Related}
			if len(related.Cards) == 0 {
				for _, v := range pl.detail.Variants {
					if v.ID == "" || v.ID == card.ID {
						continue
					}
					year, _ := strconv.Atoi(v.Season)
					related.Cards = append(related.Cards, plugin.CatalogCard{ID: v.ID, Title: v.Title, PosterURL: v.PosterURL, Year: year, Remarks: v.Remarks})
				}
			}
			if len(related.Cards) > 0 {
				a.pluginEmbyRexHomeSection(c, p, key+":related", related, width, false)
			}
		}
	})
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
	ui.Scroll(c.Key(prefix+"-scroll")).Grow(1).Background(ui.Hex("#07090D")).
		TrackScroll(&p.catalog.scroll).Padding(18, 24, 44, 24).Gap(14).Children(func() {
		ui.Column(c.Key(prefix + ":head")).Gap(3).Children(func() {
			rawText(c, "LIBRARY · 影视库").FontSize(10.5).FontWeight(boldWeight(700)).
				TextColor(ui.RGBA(255, 255, 255, 0.38)).SingleLine()
			ui.Row(c.Key(prefix + ":title-row")).Gap(10).AlignItems(ui.Baseline).Children(func() {
				rawText(c, "影视库").FontSize(32).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
				rawText(c, "Library").FontSize(16).TextColor(ui.RGBA(255, 255, 255, 0.48)).SingleLine()
			})
			sub := pluginFirstNonEmpty(activeCh.Title, "Emby 媒体库")
			if len(p.catalog.items) > 0 {
				sub += fmt.Sprintf(" · 已加载 %d 部", len(p.catalog.items))
			}
			rawText(c, sub).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.48)).SingleLine()
		})

		ui.Row(c.Key(prefix + ":tabs-row")).AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
			ui.ScrollHorizontal(c.Key(prefix + ":tabs")).Grow(1).MinWidth(min(float32(180), contentW)).Height(40).Gap(6).Children(func() {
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
			ui.ScrollHorizontal(c.Key(prefix + ":filters")).Height(38).Gap(6).AlignItems(ui.Center).Children(func() {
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
			embyRexCatalogSkeleton(c, prefix, contentW, p.rexListView)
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
			cols := max(1, min(7, int((contentW+gap)/(150+gap))))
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

func embyRexCatalogSkeleton(c *ui.Context, key string, width float32, list bool) {
	if list {
		ui.Column(c.Key(key + ":loading-rows")).Gap(8).Children(func() {
			for i := range 4 {
				ui.Box(c.Key(fmt.Sprintf("%s:loading-row:%d", key, i))).FillWidth().Height(56).Radius(8).Background(embyRexSurface)
			}
		})
		return
	}
	const gap = 16
	cols := max(1, min(7, int((width+gap)/(150+gap))))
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
