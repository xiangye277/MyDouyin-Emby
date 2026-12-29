package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

// MyEmby Rex design layer. All pages share one dark, glassy visual language;
// business data and existing interaction handlers stay untouched.
var (
	embyRexBg       = ui.Hex("#07090D")
	embyRexSurface  = ui.Hex("#11141C")
	embyRexSurface2 = ui.Hex("#171B25")
	embyRexBorder   = ui.RGBA(255, 255, 255, 0.08)
	embyRexBorderHi = ui.RGBA(255, 255, 255, 0.18)
	embyRexMuted    = ui.RGBA(255, 255, 255, 0.54)
	embyRexFaint    = ui.RGBA(255, 255, 255, 0.34)
	embyRexGreen    = ui.Hex("#52B54B")
)

func (a *app) embyRexPageHeader(c *ui.Context, prefix, title, english, subtitle string, right func()) {
	ui.Row(c.Key(prefix + ":page-head")).AlignItems(ui.Center).Gap(12).Children(func() {
		ui.Column(c.Key(prefix + ":page-head-copy")).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c.Key(prefix + ":page-head-title")).Gap(10).AlignItems(ui.Baseline).Children(func() {
				rawText(c, title).FontSize(32).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
				if english != "" {
					rawText(c, english).FontSize(16).TextColor(ui.RGBA(255, 255, 255, 0.42)).SingleLine()
				}
			})
			if subtitle != "" {
				rawText(c, subtitle).FontSize(12).TextColor(embyRexMuted).SingleLine()
			}
		})
		if right != nil {
			right()
		}
	})
}

func (a *app) embyRexPill(c *ui.Context, key, label string, active bool) bool {
	b := ui.ButtonBase(c.Key(key)).Height(34).PaddingX(15).Radius(999).
		AlignItems(ui.Center).Label(label)
	hot := b.Hovered() || b.FocusVisible()
	b.Background(onOff(active, white, onOff(hot, embyRexSurface2, embyRexSurface))).
		Border(1, onOff(b.FocusVisible(), embyRexGreen, onOff(active, white, onOff(hot, embyRexBorderHi, embyRexBorder))))
	b.Children(func() {
		ui.Text(c, label).FontSize(12.5).FontWeight(boldWeight(onOff(active, 700, 500))).
			TextColor(onOff(active, ui.Hex("#0A0A0A"), onOff(hot, white, ui.RGBA(255, 255, 255, 0.68)))).SingleLine()
	})
	return b.Clicked()
}

func (a *app) embyRexActionButton(c *ui.Context, key, label string) bool {
	b := ui.ButtonBase(c.Key(key)).Height(34).PaddingX(15).Radius(999).
		AlignItems(ui.Center).Label(label)
	hot := b.Hovered() || b.FocusVisible()
	b.Background(onOff(hot, embyRexSurface2, embyRexSurface)).Border(1, onOff(hot, embyRexBorderHi, embyRexBorder))
	b.Children(func() {
		ui.Text(c, label).FontSize(12.5).FontWeight(boldWeight(600)).
			TextColor(onOff(hot, white, ui.RGBA(255, 255, 255, 0.72))).SingleLine()
	})
	return b.Clicked()
}

func (a *app) embyRexPrimaryButton(c *ui.Context, key, label string) bool {
	b := ui.ButtonBase(c.Key(key)).Height(36).PaddingX(18).Radius(999).
		AlignItems(ui.Center).Label(label)
	b.Background(onOff(b.Hovered() || b.FocusVisible(), ui.Hex("#DDEEDC"), white))
	b.Children(func() {
		ui.Text(c, label).FontSize(12.5).FontWeight(boldWeight(700)).TextColor(ui.Hex("#0A0A0A")).SingleLine()
	})
	return b.Clicked()
}

func (a *app) embyRexEmpty(c *ui.Context, key, title, subtitle string) {
	ui.Column(c.Key(key)).FillWidth().Padding(34, 28).Radius(18).Gap(6).
		Background(embyRexSurface).Border(1, embyRexBorder).AlignItems(ui.Center).Children(func() {
		rawText(c, title).FontSize(16).FontWeight(boldWeight(700)).TextColor(ui.RGBA(255, 255, 255, 0.78)).SingleLine()
		if subtitle != "" {
			rawText(c, subtitle).FontSize(12.5).TextColor(embyRexMuted).SingleLine()
		}
	})
}

func (a *app) embyRexWideCard(c *ui.Context, p *pluginApp, key string, raw plugin.CatalogCard, w, h float32, onPick func(plugin.CatalogCard)) {
	card := p.bindPoster(raw)
	title := pluginFirstNonEmpty(card.Title, card.ID)
	btn := ui.ButtonBase(c.Key(key)).Width(w).Height(h).Radius(14).Clip().
		Background(embyRexSurface).Label(title)
	btn.Children(func() {
		if p.img != nil {
			bmp := p.img.getSized(card.BackdropURL, wideCoverEdge)
			if bmp == nil {
				bmp = p.img.getSized(card.PosterURL, wideCoverEdge)
			}
			if bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
			}
		}
		ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(100).
			Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.94), 180)
		ui.Column(c.Key(key + ":copy")).Absolute().Left(15).Right(15).Bottom(12).Gap(2).Children(func() {
			rawText(c, title).FontSize(15).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
			sub := pluginFirstNonEmpty(card.Remarks, embyRexMeta(card))
			if sub != "" {
				rawText(c, sub).FontSize(11).TextColor(ui.RGBA(255, 255, 255, 0.64)).SingleLine()
			}
		})
		if pct := embyRexProgress(card); pct > 0 {
			ui.Box(c).Absolute().Left(0).Bottom(0).Height(3).Width(w * float32(pct)).Background(white)
		}
		if btn.Hovered() || btn.FocusVisible() {
			ui.Box(c).Absolute().Top(0).Left(0).Bottom(0).Right(0).Radius(14).
				Background(ui.RGBA(255, 255, 255, 0.04)).Border(2, onOff(btn.FocusVisible(), embyRexGreen, embyRexBorderHi))
		}
	})
	if btn.Clicked() {
		if onPick != nil {
			onPick(card)
		} else {
			a.pluginOpenCardFor(p, card)
		}
	}
}

func (a *app) pluginEmbyRexMineView(c *ui.Context, p *pluginApp) {
	if p == nil || p.id != "emby" {
		return
	}
	prefix := "pl-" + p.id + "-rex-mine"
	if _, ok := p.inst.(plugin.Configurable); ok && !p.settings.loaded && !p.settings.loading && p.settings.err == "" {
		a.pluginLoadSettingsSchema(p)
	}
	connected := p.openErr == "" && p.settings.loaded && !p.settings.loading && p.settings.err == "" && strings.EqualFold(strings.TrimSpace(p.settings.schema.StatusTone), "ok")
	status := "未连接"
	detail := "打开插件设置配置 Emby 服务器"
	if p.settings.loading {
		status, detail = "正在检查连接…", "正在读取 Emby 的连接状态"
	} else if p.settings.err != "" || p.openErr != "" {
		status, detail = "连接状态不可用", "打开连接设置检查配置并重试"
	} else if connected {
		status = "已连接"
		detail = "Emby 媒体库 · 可浏览、搜索与播放"
	}
	libCount := 0
	for _, ch := range p.dynamicCatalogChannels() {
		if strings.HasPrefix(ch.ID, "lib:") {
			libCount++
		}
	}
	subCount := len(embyCoreSubscriptions(a))
	ui.Scroll(c.Key(prefix+"-scroll")).Grow(1).Background(embyRexBg).
		Padding(20, 24, 36, 24).Gap(18).Children(func() {
		a.embyRexPageHeader(c, prefix, "我的", "Settings", "MyEmby · 连接、播放偏好与数据", nil)

		ui.Column(c.Key(prefix+":status")).FillWidth().Padding(20, 22).Radius(20).
			Background(embyRexSurface).Border(1, embyRexBorder).Gap(12).Children(func() {
			ui.Row(c.Key(prefix + ":status-top")).AlignItems(ui.Center).Gap(10).Children(func() {
				dot := embyRexGreen
				if !connected {
					dot = ui.Hex("#FF9F43")
				}
				ui.Box(c.Key(prefix + ":status-dot")).Width(9).Height(9).Radius(999).Background(dot)
				ui.Column(c.Key(prefix + ":status-copy")).Grow(1).Gap(2).Children(func() {
					rawText(c, "EMBY CONNECTION").FontSize(10).FontWeight(boldWeight(700)).
						TextColor(embyRexFaint).SingleLine()
					rawText(c, status).FontSize(24).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
					rawText(c, detail).FontSize(12).TextColor(embyRexMuted).SingleLine()
				})
				if a.embyRexActionButton(c, prefix+":status-settings", "连接设置") {
					a.pluginOpenSettings(p)
				}
			})
			ui.Row(c.Key(prefix + ":status-stats")).Gap(26).Wrap().Children(func() {
				stat := func(label, value string) {
					ui.Column(c).Gap(2).Children(func() {
						rawText(c, value).FontSize(18).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
						rawText(c, label).FontSize(11).TextColor(embyRexMuted).SingleLine()
					})
				}
				stat("媒体库", fmt.Sprintf("%d", libCount))
				stat("订阅", fmt.Sprintf("%d", subCount))
				stat("已加载片单", fmt.Sprintf("%d", len(p.homeSections)))
				stat("插件版本", p.manifest.Version)
			})
		})

		group := func(title, english string, rows func()) {
			ui.Column(c.Key(prefix + ":group:" + title)).Gap(8).Children(func() {
				ui.Row(c.Key(prefix + ":group-head:" + title)).Gap(8).AlignItems(ui.Baseline).Children(func() {
					rawText(c, title).FontSize(14).FontWeight(boldWeight(700)).TextColor(ui.RGBA(255, 255, 255, 0.82)).SingleLine()
					rawText(c, english).FontSize(11.5).TextColor(embyRexFaint).SingleLine()
				})
				ui.Column(c.Key(prefix+":group-body:"+title)).Gap(1).Radius(14).Clip().
					Background(embyRexBorder).Border(1, embyRexBorder).Children(rows)
			})
		}
		row := func(key, icon, title, subtitle, trailing string, onPick func()) {
			btn := ui.ButtonBase(c.Key(prefix+":"+key)).FillWidth().Height(60).Padding(10, 16).
				AlignItems(ui.Center).Gap(12).Label(title)
			hovered := btn.Hovered() || btn.FocusVisible()
			btn.Background(onOff(hovered, embyRexSurface2, embyRexSurface)).Children(func() {
				ui.Row(c).Width(32).Height(32).Radius(9).Center().Background(ui.RGBA(255, 255, 255, 0.06)).Children(func() {
					ui.Text(c, icon).FontSize(14).TextColor(ui.RGBA(255, 255, 255, 0.72)).SingleLine()
				})
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
					rawText(c, title).FontSize(13.5).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
					rawText(c, subtitle).FontSize(11.5).TextColor(embyRexMuted).SingleLine()
				})
				if trailing != "" {
					ui.Text(c, trailing).FontSize(11.5).TextColor(embyRexMuted).SingleLine()
				}
				ui.Text(c, "›").FontSize(17).TextColor(embyRexFaint).SingleLine()
			})
			if btn.Clicked() && onPick != nil {
				onPick()
			}
		}

		group("账户与连接", "Account & Connection", func() {
			row("account", "◎", "连接与账号", "Emby 服务器地址、用户名、兼容客户端名", "", func() { a.pluginOpenSettings(p) })
		})
		group("播放", "Playback", func() {
			row("play", "▶", "播放与语言偏好", "播放策略、常用音轨与字幕语言", "", func() {
				a.pluginOpenSettings(p)
				p.settings.embyPlaybackOnly = true
			})
			a.embyRexSimpleRow(c, prefix+":skip-info", "片头片尾规则", "在播放具体影片或剧集时，从播放器的「片头片尾」菜单设置。", "")
		})
		group("数据与资源", "Library & Data", func() {
			row("catalog", "▦", "影视库", "浏览已连接服务器的媒体库", "", func() { a.pluginSelectRootFor(p, pluginRootCatalog) })
			row("local", "▣", "本地与离线", "下载、封面缓存和本地媒体导入", "", func() { a.pluginSelectRootFor(p, pluginRootLocal) })
		})
		group("模块", "Modules", func() {
			row("resources", "▤", "Rex 资源库", "浏览模块目录与函数", "", func() { a.pluginSelectRootFor(p, pluginRootResources) })
		})
		group("追剧提醒", "Tracking", func() {
			row("subs", "✦", "订阅剧集", "查看已订阅的剧集", fmt.Sprintf("%d 项", subCount), func() {
				p.rexWatchingTab = 3
				a.pluginSelectRootFor(p, pluginRootWatching)
			})
			row("calendar", "▣", "追剧日历", "查看订阅剧集的播出排期", "", func() {
				p.rexWatchingTab = 5
				a.pluginSelectRootFor(p, pluginRootWatching)
			})
		})
		group("宿主记录", "MyDouyin", func() {
			row("history", "◷", "历史记录", "查看宿主中保存的浏览和播放记录", "", a.openHubHistory)
			if !a.localFavDockOff {
				row("bookmarks", "☆", "本地收藏", "查看保存在本机的收藏，不与 Emby 收藏同步", "", a.openHubBookmarks)
			}
		})
		group("关于", "About", func() {
			a.embyRexSimpleRow(c, prefix+":about", "MyEmby", "Windows Emby 媒体库客户端", p.manifest.Version)
		})
	})
}

func (a *app) pluginEmbyRexWatchingView(c *ui.Context, p *pluginApp) {
	if p == nil || p.id != "emby" {
		return
	}
	if p.rexWatchingTab < 0 || p.rexWatchingTab >= len(embyWatchingTabs) {
		p.rexWatchingTab = 0
	}
	prefix := "pl-" + p.id + "-rex-watching"
	winW, _ := a.roomSize(c)
	contentW := max(float32(1), winW-a.pageLeft()-48)
	wideCols := max(1, min(4, int((contentW+14)/(300+14))))
	wideW := (contentW - 14*float32(wideCols-1)) / float32(wideCols)
	wideH := min(float32(208), wideW*9/16)
	posterCols := max(1, min(7, int((contentW+14)/(160+14))))
	posterW := (contentW - 14*float32(posterCols-1)) / float32(posterCols)
	ui.Scroll(c.Key(prefix+"-scroll")).Grow(1).Background(embyRexBg).
		Padding(20, 24, 36, 24).Gap(18).Children(func() {
		a.embyRexPageHeader(c, prefix, "在看", "Watching", "继续观看、待看、收藏、订阅、下载与日历", nil)
		ui.ScrollHorizontal(c.Key(prefix + ":tabs")).Height(40).Gap(6).Children(func() {
			for i, label := range embyWatchingTabs {
				i := i
				if a.embyRexPill(c, fmt.Sprintf("%s:tab:%d", prefix, i), label, i == p.rexWatchingTab) {
					p.rexWatchingTab = i
				}
			}
		})

		empty := func(title, sub string) {
			a.embyRexEmpty(c, prefix+":empty", title, sub)
		}

		switch p.rexWatchingTab {
		case 0:
			if p.hist == nil {
				empty("还没有在看的内容", "在详情页点击播放后，观看进度会出现在这里")
				return
			}
			hist := p.hist.List()
			if len(hist) == 0 {
				empty("还没有在看的内容", "在详情页点击播放后，观看进度会出现在这里")
				return
			}
			ui.Column(c.Key(prefix + ":history-grid")).Gap(14).Children(func() {
				for i := 0; i < len(hist); i += wideCols {
					end := min(i+wideCols, len(hist))
					ui.Row(c.Key(fmt.Sprintf("%s:history-row:%d", prefix, i))).Gap(14).Children(func() {
						for j := i; j < end; j++ {
							e := hist[j]
							card := plugin.CatalogCard{ID: e.VariantID, Title: e.Title, PosterURL: e.PosterURL, ContentKind: e.ContentKind, Remarks: e.Remarks, PositionSec: e.PositionSec, DurationSec: e.DurationSec, ProgressPercent: pluginPercent(e.PositionSec, e.DurationSec)}
							a.embyRexWideCard(c, p, fmt.Sprintf("%s:hist:%d", prefix, j), card, wideW, wideH, func(plugin.CatalogCard) {
								a.pluginOpenHistoryEntryFor(p, e)
							})
						}
					})
				}
			})
		case 1:
			if p.watchlist == nil {
				empty("待看列表不可用", "请重新打开 MyEmby 后再试")
				return
			}
			items := p.watchlist.List()
			if len(items) == 0 {
				empty("还没有待看内容", "在详情页点击“加入待看”后，会出现在这里")
				return
			}
			ui.Column(c.Key(prefix + ":later-grid")).Gap(14).Children(func() {
				for i := 0; i < len(items); i += wideCols {
					end := min(i+wideCols, len(items))
					ui.Row(c.Key(fmt.Sprintf("%s:later-row:%d", prefix, i))).Gap(14).Children(func() {
						for j := i; j < end; j++ {
							it := items[j]
							card := plugin.CatalogCard{ID: it.ID, Title: it.Title, PosterURL: it.PosterURL, BackdropURL: it.BackdropURL, TMDBID: it.TMDBID}
							a.embyRexWideCard(c, p, fmt.Sprintf("%s:later:%d", prefix, j), card, wideW, wideH, nil)
						}
					})
				}
			})
		case 2:
			if p.inst == nil {
				empty("暂时无法读取收藏", "请检查 Emby 连接后重试")
				return
			}
			if p.rexFavorites == nil {
				p.rexFavorites = &pluginPage{kind: pluginPageSearch, title: "收藏", list: "favorites", search: newPluginCardList()}
			}
			pg := p.rexFavorites
			l := pg.search
			refresh := !l.loading && a.embyRexActionButton(c, prefix+":favorites-refresh", "刷新收藏")
			if refresh || (!l.loaded && !l.loading && l.err == "") {
				a.pluginLoadSearchPage(p, pg, false)
			}
			if l.loading {
				rawText(c, "正在加载收藏…").FontSize(13).TextColor(embyRexMuted).SingleLine()
				if len(l.items) == 0 {
					return
				}
			}
			favs := l.items
			if l.err != "" {
				a.pluginErrorBanner(c, prefix+":favorites-error", l.err, func() { a.pluginLoadSearchPage(p, pg, len(l.items) > 0 && l.hasMore) })
				if len(favs) == 0 {
					favs = embyRexCollected(p)
					if len(favs) > 0 {
						rawText(c, "暂显示推荐页中已知的收藏").FontSize(12).TextColor(embyRexMuted).SingleLine()
					}
				}
			}
			if len(favs) == 0 && l.loaded && l.err == "" {
				empty("还没有收藏", "在详情页点击收藏后，会出现在这里")
				return
			}
			a.embyRexPosterGrid(c, p, prefix+":fav", favs, posterCols, posterW)
			if l.hasMore && !l.loading && l.err == "" && a.embyRexActionButton(c, prefix+":favorites-more", "加载更多收藏") {
				a.pluginLoadSearchPage(p, pg, true)
			}
		case 3:
			subs := embyCoreSubscriptions(a)
			if len(subs) == 0 {
				empty("暂无订阅内容", "在详情页订阅剧集后，会出现在这里")
				return
			}
			ui.Column(c.Key(prefix + ":subs")).Gap(8).Children(func() {
				for i, item := range subs {
					it := item
					card := plugin.CatalogCard{ID: it.ID, Title: it.Title, PosterURL: it.PosterURL, BackdropURL: it.BackdropURL, TMDBID: it.TMDBID}
					a.embyRexRow(c, p, fmt.Sprintf("%s:sub:%d", prefix, i), card, "已订阅", func() { a.pluginOpenCardFor(p, card) })
				}
			})
		case 4:
			var jobs []*dyDownloadJob
			for _, j := range a.dls().jobs {
				if j != nil && j.Platform == platformPlugin && j.Series == p.id {
					jobs = append(jobs, j)
				}
			}
			if len(jobs) == 0 {
				empty("暂无下载内容", "在详情页选择清晰度下载后，会出现在这里")
				return
			}
			ui.Column(c.Key(prefix + ":downloads")).Gap(8).Children(func() {
				for i, j := range jobs {
					a.embyRexDownloadRow(c, fmt.Sprintf("%s:dl:%d", prefix, i), j)
				}
			})
		case 5:
			if !p.rexCalendarLoading {
				refresh := a.embyRexActionButton(c, prefix+":calendar-refresh", "刷新排期")
				if refresh || time.Since(p.rexCalendarAt) >= 10*time.Minute {
					p.rexCalendarLoading = true
					p.rexCalendarGen++
					gen := p.rexCalendarGen
					dir := a.pluginProfileDir()
					go func() {
						rows := embyCalendarForSubscriptions(embySubscriptionsInDir(dir))
						a.postTab(p, func() {
							if a.pluginAlive(p) && p.rexCalendarGen == gen {
								p.rexCalendarRows, p.rexCalendarAt, p.rexCalendarLoading = rows, time.Now(), false
							}
						})
					}()
				}
			}
			rows := p.rexCalendarRows
			if p.rexCalendarLoading {
				rawText(c, "正在加载排期…").FontSize(13).TextColor(embyRexMuted).SingleLine()
				if len(rows) == 0 {
					return
				}
			}
			if len(rows) == 0 {
				empty("暂无追剧日历", "订阅剧集并补全 TMDB ID 后，可以看到播出排期")
				return
			}
			ui.Column(c.Key(prefix + ":calendar")).Gap(8).Children(func() {
				for i, row := range rows {
					var details []string
					if row.Season > 0 || row.Episode > 0 {
						details = append(details, fmt.Sprintf("S%dE%d", row.Season, row.Episode))
					}
					if row.Status != "" {
						details = append(details, row.Status)
					}
					if row.Err != "" {
						details = []string{row.Err}
					}
					card := plugin.CatalogCard{ID: row.ID, Title: row.Title, PosterURL: row.PosterURL, TMDBID: row.TMDBID, ContentKind: "series", Remarks: strings.Join(details, " · ")}
					a.embyRexRow(c, p, fmt.Sprintf("%s:cal:%d", prefix, i), card, pluginFirstNonEmpty(row.Date, "待定"), func() { a.pluginOpenCardFor(p, card) })
				}
			})
		}
	})
}

func (a *app) embyRexRow(c *ui.Context, p *pluginApp, key string, raw plugin.CatalogCard, badge string, onPick func()) {
	card := p.bindPoster(raw)
	title := pluginFirstNonEmpty(card.Title, card.ID)
	btn := ui.ButtonBase(c.Key(key)).FillWidth().Height(68).Padding(10, 14).Radius(14).
		AlignItems(ui.Center).Gap(12).Label(title).
		Background(embyRexSurface).Border(1, embyRexBorder)
	if btn.Hovered() || btn.FocusVisible() {
		btn.Background(embyRexSurface2).Border(1, embyRexBorderHi)
	}
	btn.Children(func() {
		a.pluginSmallCover(c, p, card.PosterURL, 36, 54)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			rawText(c, title).FontSize(14).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
			sub := pluginFirstNonEmpty(card.Remarks, embyRexMeta(card))
			if sub != "" {
				rawText(c, sub).FontSize(11.5).TextColor(embyRexMuted).SingleLine()
			}
		})
		if badge != "" {
			ui.Row(c).Height(24).PaddingX(10).Radius(999).AlignItems(ui.Center).
				Background(embyRexGreen.Alpha(0.16)).Children(func() {
				ui.Text(c, badge).FontSize(11).FontWeight(boldWeight(600)).TextColor(embyRexGreen).SingleLine()
			})
		}
		ui.Text(c, "›").FontSize(18).TextColor(embyRexFaint).SingleLine()
	})
	if btn.Clicked() && onPick != nil {
		onPick()
	}
}

func (a *app) embyRexSimpleRow(c *ui.Context, key, title, subtitle, trailing string) {
	ui.Column(c.Key(key)).FillWidth().Padding(14, 16).Radius(14).Gap(3).
		Background(embyRexSurface).Border(1, embyRexBorder).Children(func() {
		rawText(c, title).FontSize(14).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
		if subtitle != "" {
			rawText(c, subtitle).FontSize(11.5).TextColor(embyRexMuted).SingleLine()
		}
		if trailing != "" {
			rawText(c, trailing).FontSize(11.5).TextColor(embyRexMuted).SingleLine()
		}
	})
}

func pluginPercent(pos, dur float64) float64 {
	if pos > 0 && dur > 0 {
		return pos / dur * 100
	}
	return 0
}

func (a *app) embyRexDownloadRow(c *ui.Context, key string, j *dyDownloadJob) {
	title := embyLocalTitle("未命名下载", j.Title, j.Dst)
	status := "未完成"
	switch {
	case j.Error != "":
		status = "失败"
	case j.cancel != nil:
		status = "下载中"
	case j.queued:
		status = "排队中"
	case j.Completed:
		status = "完成"
	}
	kind := embyRexFileKind(j.Dst)
	meta := ""
	playable := false
	if status == "完成" && !j.Album {
		meta = "本地文件不可用"
		if embyLocalPath(j.Dst) {
			if info, err := os.Stat(j.Dst); err == nil && info.Mode().IsRegular() {
				meta = embyRexFileMeta(info.Size(), info.ModTime())
				playable = kind == "视频" || kind == "音频"
			}
		}
	}
	ui.Row(c.Key(key)).FillWidth().Padding(12, 16).Gap(12).AlignItems(ui.Center).
		Radius(14).Background(embyRexSurface).Border(1, embyRexBorder).Children(func() {
		rawText(c, kind).FontSize(11).TextColor(embyRexGreen).SingleLine()
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			rawText(c, title).FontSize(14).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
			if meta != "" {
				rawText(c, meta).FontSize(11.5).TextColor(embyRexMuted).SingleLine()
			}
		})
		rawText(c, status).FontSize(12).TextColor(embyRexMuted).SingleLine()
		if playable && a.embyRexActionButton(c, key+":play", "播放下载") {
			a.playLocalDownloadedVideo(j.Dst, title, "")
		}
	})
}

func embyRexFileMeta(size int64, mod time.Time) string {
	return fmt.Sprintf("%.1f MiB · %s", float64(size)/(1024*1024), mod.Format("2006-01-02 15:04"))
}

func embyRexFileKind(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if localVideoExts[ext] {
		return "视频"
	}
	switch ext {
	case ".mp3", ".flac", ".m4a", ".aac", ".ogg", ".wav":
		return "音频"
	case ".srt", ".ass", ".ssa", ".vtt", ".sub":
		return "字幕"
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".avif":
		return "图片"
	default:
		return "文件"
	}
}

func (a *app) embyRexPosterGrid(c *ui.Context, p *pluginApp, key string, cards []plugin.CatalogCard, cols int, cardW float32) {
	ui.Column(c.Key(key)).Gap(18).Children(func() {
		for i := 0; i < len(cards); i += cols {
			end := min(i+cols, len(cards))
			ui.Row(c.Key(fmt.Sprintf("%s:row:%d", key, i))).Gap(14).AlignItems(ui.Start).Children(func() {
				for j := i; j < end; j++ {
					a.pluginEmbyRexPosterTile(c, p, fmt.Sprintf("%s:tile:%d", key, j), cards[j], cardW)
				}
			})
		}
	})
}

func (a *app) pluginEmbyRexLocalView(c *ui.Context, p *pluginApp) {
	if p == nil || p.id != "emby" {
		return
	}
	if p.rexLocalTab < 0 || p.rexLocalTab >= len(embyLocalTabs) {
		p.rexLocalTab = 0
	}
	prefix := "pl-" + p.id + "-rex-local"
	ui.Scroll(c.Key(prefix+"-scroll")).Grow(1).Background(embyRexBg).
		Padding(20, 24, 36, 24).Gap(16).Children(func() {
		a.embyRexPageHeader(c, prefix, "本地", "Local", "MyEmby · 本机媒体与离线内容", nil)
		winW, _ := a.roomSize(c)
		compact := winW-a.pageLeft() < 620
		var tools ui.Element
		if compact {
			tools = ui.Column(c.Key(prefix + ":stacked-search")).Gap(8)
		} else {
			tools = ui.Row(c.Key(prefix + ":tabs-search")).AlignItems(ui.Center).Gap(10)
		}
		tools.Children(func() {
			ui.ScrollHorizontal(c.Key(prefix + ":tabs")).Grow(1).MinWidth(0).Height(40).Gap(6).Children(func() {
				for i, label := range embyLocalTabs {
					i := i
					if a.embyRexPill(c, fmt.Sprintf("%s:tab:%d", prefix, i), label, i == p.rexLocalTab) {
						p.rexLocalTab = i
					}
				}
			})
			field := ui.Row(c.Key(prefix+":search-field")).Height(36).Radius(999).Padding(0, 14).
				AlignItems(ui.Center).Background(embyRexSurface).Border(1, embyRexBorder)
			if compact {
				field.FillWidth()
			} else {
				field.Width(260)
			}
			field.Children(func() {
				in := ui.TextInputBase(c.Key(prefix+":search"), &p.rexLocalQuery).Grow(1).MinWidth(0).
					Label("搜索本地文件").Placeholder("过滤本地文件与任务").FontSize(12.5)
				if in.Focused() {
					field.Border(1, embyRexGreen)
				}
				if p.rexLocalQuery != "" && iconButton(c.Key(prefix+":clear"), iconClose, 12, embyRexMuted, "清空本地搜索").Clicked() {
					p.rexLocalQuery = ""
				}
			})
		})

		query := strings.ToLower(strings.TrimSpace(p.rexLocalQuery))
		match := func(s string) bool {
			return query == "" || strings.Contains(strings.ToLower(s), query)
		}
		switch p.rexLocalTab {
		case 1:
			if !p.rexCoverCounting && time.Since(p.rexCoverUsageAt) > 30*time.Second {
				p.rexCoverCounting = true
				cacheDir, id := a.cacheDir, p.id
				go func() {
					count, size := embyCoverCacheUsage(cacheDir, id)
					a.postTab(p, func() {
						if a.pluginAlive(p) {
							p.rexCoverCount, p.rexCoverBytes = count, size
							p.rexCoverUsageAt, p.rexCoverCounting = time.Now(), false
						}
					})
				}()
			}
			ui.Column(c.Key(prefix+":cache")).FillWidth().Padding(22, 22).Radius(18).Gap(10).
				Background(embyRexSurface).Border(1, embyRexBorder).Children(func() {
				rawText(c, "离线缓存").FontSize(18).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
				rawText(c, "只清理应用自身的 Emby 封面缓存，不删除下载文件或用户媒体。").FontSize(12.5).TextColor(embyRexMuted).MaxLines(2)
				if p.rexCoverCounting {
					rawText(c, "正在统计封面缓存…").FontSize(12).TextColor(embyRexMuted).SingleLine()
					return
				}
				if p.rexCoverCount == 0 {
					a.embyRexEmpty(c, prefix+":cache-empty", "暂无离线缓存", "此处仅统计封面缓存")
					return
				}
				if !match("封面缓存 图片") {
					a.embyRexEmpty(c, prefix+":cache-no-match", "没有匹配的缓存", "")
					return
				}
				a.embyRexSimpleRow(c, prefix+":cover-usage", "封面缓存", fmt.Sprintf("%d 个文件 · %.1f MiB", p.rexCoverCount, float64(p.rexCoverBytes)/(1024*1024)), "")
				if a.embyRexActionButton(c, prefix+":clear-covers", "清理封面缓存") {
					if a.cacheDir == "" {
						a.toast = "当前没有可清理的缓存"
					} else if !clearEmbyCoverCache(a.cacheDir, p.id) {
						a.toast = "缓存清理失败"
					} else {
						a.toast = "已清理 Emby 封面缓存"
						p.rexCoverCount, p.rexCoverBytes, p.rexCoverUsageAt = 0, 0, time.Now()
					}
				}
			})
		case 2:
			panel := ui.Column(c.Key(prefix+":import")).FillWidth().Padding(22, 22).Radius(18).Gap(10).
				Background(embyRexSurface).Border(1, embyRexBorder)
			if !p.rexImportPicking && !a.lv.picking {
				if panel.FileDragOver() {
					panel.Border(2, embyRexGreen).Background(embyRexSurface2)
				}
				if paths := slices.Clone(panel.DroppedFiles()); len(paths) > 0 {
					a.embyImportLocalFiles(p, func() ([]string, error) { return paths, nil })
				}
			}
			panel.Children(func() {
				ui.Row(c.Key(prefix + ":import-head")).AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
					ui.Column(c).Grow(1).Gap(3).Children(func() {
						rawText(c, "导入本地媒体").FontSize(18).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
						rawText(c, "可添加视频文件夹，或为本次会话拖入音视频、字幕和图片。").FontSize(12.5).TextColor(embyRexMuted).MaxLines(2)
					})
					if p.rexImportPicking || a.lv.picking {
						rawText(c, "正在选择或读取本地媒体…").FontSize(12).TextColor(embyRexMuted).SingleLine()
						return
					}
					if a.embyRexPrimaryButton(c, prefix+":pick-files", "选择本地文件") {
						a.embyPickLocalFiles(p)
					}
					if !p.rexImportPicking && a.embyRexActionButton(c, prefix+":pick-folders", "选择本地文件夹") {
						a.pickLocalFolders()
					}
				})
				if !p.rexImportLoading && !slices.Equal(p.rexImportFolders, a.lv.store.Folders) {
					p.rexImportFolders = slices.Clone(a.lv.store.Folders)
					p.rexImportLoading, p.rexImportScanErr = true, false
					p.rexImportFiles = nil
					folders := p.rexImportFolders
					go func() {
						files, err := scanLocal(folders)
						a.postTab(p, func() {
							if a.pluginAlive(p) {
								p.rexImportFiles, p.rexImportLoading, p.rexImportScanErr = files, false, err != nil
							}
						})
					}()
				}
				shown := 0
				seen := make(map[string]bool)
				var removePicked string
				for i, file := range p.rexPickedFiles {
					pathKey := embyLocalPathKey(file.path)
					name := filepath.Base(file.path)
					kind := embyRexFileKind(name)
					if seen[pathKey] || !match(name+" "+kind) {
						continue
					}
					shown++
					seen[pathKey] = true
					meta := embyRexFileMeta(file.size, file.mod)
					key := fmt.Sprintf("%s:picked:%d", prefix, i)
					ui.Row(c.Key(key + ":actions")).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
							if a.embyRexLocalFileRow(c, key, name, kind, meta, kind == "视频" || kind == "音频") {
								a.playLocalDownloadedVideo(file.path, name, "")
							}
						})
						if a.embyRexActionButton(c, key+":remove", "移出本次导入") {
							removePicked = file.path
						}
					})
				}
				if removePicked != "" {
					p.rexPickedFiles = slices.DeleteFunc(p.rexPickedFiles, func(file localFile) bool { return file.path == removePicked })
					a.toast = "已移出本次导入，原文件未删除"
				}
				for i, file := range p.rexImportFiles {
					pathKey := embyLocalPathKey(file.path)
					name := filepath.Base(file.path)
					if seen[pathKey] || !match(name+" 视频") {
						continue
					}
					shown++
					seen[pathKey] = true
					meta := embyRexFileMeta(file.size, file.mod)
					if a.embyRexLocalFileRow(c, fmt.Sprintf("%s:folder-video:%d", prefix, i), name, "视频", meta, true) {
						a.playLocalDownloadedVideo(file.path, name, "")
					}
				}
				items := embyLocalImportItems(a)
				for i, item := range items {
					if item.Kind != "file" {
						continue
					}
					dst := localFileURLPath(item.URI)
					pathKey := embyLocalPathKey(dst)
					if dst == "" || seen[pathKey] {
						continue
					}
					name := filepath.Base(dst)
					title := embyLocalTitle("本地文件", item.DisplayName, item.Title, name)
					kind := embyRexFileKind(name)
					if !match(strings.Join([]string{title, name, kind}, " ")) {
						continue
					}
					shown++
					seen[pathKey] = true
					meta, playable := "本地文件不可用", false
					if info, err := os.Stat(dst); err == nil && info.Mode().IsRegular() {
						meta = embyRexFileMeta(info.Size(), info.ModTime())
						playable = kind == "视频" || kind == "音频"
					}
					if a.embyRexLocalFileRow(c, fmt.Sprintf("%s:local-item:%d", prefix, i), title, kind, meta, playable) {
						a.playLocalDownloadedVideo(dst, title, "")
					}
				}
				if p.rexImportScanErr {
					rawText(c, "部分文件夹无法读取").FontSize(12).TextColor(embyRexMuted).SingleLine()
				}
				if p.rexImportLoading {
					rawText(c, "正在扫描本地视频…").FontSize(12).TextColor(embyRexMuted).SingleLine()
				} else if shown == 0 && !p.rexImportPicking {
					if query == "" {
						a.embyRexEmpty(c, prefix+":import-empty", "选择本地文件或拖入文件", "单独导入的文件只在本次会话中保留")
					} else {
						a.embyRexEmpty(c, prefix+":import-empty", "暂无匹配的本地媒体", "请更换关键词或清空搜索")
					}
				}
			})
		default:
			count := 0
			ui.Column(c.Key(prefix + ":jobs")).Gap(8).Children(func() {
				for _, j := range a.dls().jobs {
					if j == nil || j.Platform != platformPlugin || j.Series != p.id {
						continue
					}
					title := embyLocalTitle("未命名下载", j.Title, j.Dst)
					if !match(strings.Join([]string{title, embyLocalTitle("", j.Dst), embyRexFileKind(j.Dst)}, " ")) {
						continue
					}
					count++
					a.embyRexDownloadRow(c, fmt.Sprintf("%s:job:%d", prefix, count), j)
				}
				if count == 0 && query != "" {
					a.embyRexEmpty(c, prefix+":empty-dl", "没有匹配的下载", "请更换关键词或清空搜索")
				} else if count == 0 {
					a.embyRexEmpty(c, prefix+":empty-dl", "暂无下载内容", "在详情页下载影片后，会出现在这里")
				}
			})
		}
	})
}

func (a *app) embyRexLocalFileRow(c *ui.Context, key, name, kind, metadata string, playable bool) bool {
	b := ui.ButtonBase(c.Key(key)).FillWidth().Height(54).Padding(8, 14).Gap(12).Radius(10).
		AlignItems(ui.Center).Disabled(!playable).Label(name).Background(embyRexSurface2).Border(1, embyRexBorder)
	if playable && (b.Hovered() || b.FocusVisible()) {
		b.Background(embyRexGreen.Alpha(0.12)).Border(1, embyRexGreen.Alpha(0.65))
	}
	b.Children(func() {
		rawText(c, kind).FontSize(11).TextColor(embyRexGreen).SingleLine()
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			rawText(c, name).FontSize(13).TextColor(white).SingleLine()
			if metadata != "" {
				rawText(c, metadata).FontSize(11).TextColor(embyRexMuted).SingleLine()
			}
		})
		if playable {
			rawText(c, "播放 ›").FontSize(11.5).TextColor(embyRexMuted).SingleLine()
		}
	})
	return playable && b.Clicked()
}
