package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func init() {
	for zh, en := range map[string]string{
		"剧情简介": "Synopsis", "暂无剧情简介": "No synopsis provided", "展开完整简介": "Read full synopsis", "收起简介": "Collapse synopsis",
		"影片信息": "Title information", "作品类型": "Content type", "原名": "Original title", "首播日期": "First aired", "上映日期": "Release date", "国家 / 地区": "Country / region",
		"语言": "Language", "片长": "Runtime", "内容分级": "Content rating", "总集数": "Total episodes", "画质与音效": "Video and audio",
		"媒体库未提供更多元信息": "No further metadata provided by the library", "媒体库未提供演职人员": "No cast or crew provided by the library",
		"电影": "Movie", "剧集": "Series", "视频": "Video", "合集": "Collection", "影视作品": "Title", "演职人员": "Cast and crew",
		"导演": "Director", "演员": "Actor", "编剧": "Writer", "制片人": "Producer", "作曲": "Composer", "嘉宾": "Guest star", "人物": "Person",
		"查找作品 · %s": "Find titles · %s", "背景图与剧照": "Backgrounds and stills", "来自媒体库的背景图片": "Background artwork from your library",
		"查看背景图 %d": "View background %d", "暂无背景图片": "No background artwork provided", "相似作品": "More like this",
		"暂无相似作品": "No related titles provided", "类型": "Genres", "平台信息": "Platform information",
		"正在加载详情…": "Loading details…", "详情或选集加载失败，请重试。": "Details or episodes could not be loaded. Try again.",
		"正在加载…": "Loading…", "暂无可播放内容": "No playable sources", "播放": "Play", "继续播放": "Resume",
		"加入待看": "Add to watchlist", "移出待看": "Remove from watchlist", "已加入待看": "Added to watchlist", "已移出待看": "Removed from watchlist", "未能保存待看状态": "Could not save watchlist status",
		"收藏": "Favorite", "取消收藏": "Unfavorite", "标记已看": "Mark watched", "取消已看": "Mark unwatched", "保存中…": "Saving…",
		"订阅剧集": "Subscribe", "已订阅": "Subscribed", "已取消订阅": "Unsubscribed", "未能更新订阅": "Could not update subscription",
		"选集": "Episodes", "合集内容": "Collection titles", "未分季": "Unseasoned", "选择季": "Choose season", "定位当前集": "Show current episode",
		"共 %d 集": "%d episodes", "共 %d 部": "%d titles", "本季 %d 集": "%d episodes in this season", "已加载 %d 集": "%d episodes loaded",
		"正在加载选集…": "Loading episodes…", "仅显示已加载的选集": "Only loaded episodes are shown", "重新加载选集": "Reload episodes",
		"第 %d 集": "Episode %d", "当前集": "Current episode", "当前影片": "Current title", "已看": "Watched", "%d 分钟": "%d min", "返回": "Back",
	} {
		if _, exists := enText[zh]; !exists {
			enText[zh] = en
		}
	}
}

type embyRexDetailFlow struct {
	collapsedHeight float32
	expanded        bool
}

// Rex's artwork occupies the first screen; the summary sits at its lower edge.
// MinHeight, rather than a fixed box or absolute copy, lets long titles and the
// expanded synopsis grow naturally. Episodes share the artwork beneath it.
func (a *app) pluginEmbyRexDetailView(c *ui.Context, p *pluginApp, pl *pluginPlayer) {
	if p == nil || pl == nil {
		return
	}
	card := pl.detail.Card
	if strings.TrimSpace(card.Title) == "" {
		card = pl.card
	}
	card = p.bindPoster(card)
	winW, winH := a.roomSize(c)
	left := max(float32(24), a.pageLeft())
	right := onOff(winW < 680, float32(18), float32(36))
	width := max(float32(1), winW-left-right)
	wide := width >= 960
	prefix := fmt.Sprintf("pl-%s-rex-detail:%d:%s:%p", p.id, p.rexAccountGen, card.ID, pl)
	ui.Scroll(c.Key(prefix + ":scroll")).Grow(1).MinWidth(0).Scrollbars(false).TrackScroll(&pl.footScroll).Background(embyRexBg).Children(func() {
		ui.Column(c.Key(prefix + ":page")).Width(winW).Gap(0).Children(func() {
			ui.Box(c.Key(prefix + ":hero")).Width(winW).Clip().Background(embyRexSurface).Children(func() {
				if bmp := a.embyRexBackdropBitmap(c, p, prefix+":background", card, pl.detail.Backdrops); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).PassThrough()
				}
				embyRexDetailShade(c)
				ui.Column(c.Key(prefix + ":hero-flow")).Width(winW).ZIndex(1).Children(func() {
					heroHeight := max(float32(420), winH*.82)
					summary := ui.Column(c.Key(prefix + ":summary")).Width(winW).MinHeight(heroHeight)
					flow := ui.Local(summary, "collapsed-copy", func() embyRexDetailFlow {
						return embyRexDetailFlow{collapsedHeight: onOff(wide, float32(180), float32(300))}
					})
					summary.Children(func() {
						copy := ui.Column(c.Key(prefix + ":summary-content")).Width(width).Gap(14)
						// Retain the collapsed artwork lead-in while expanding. An
						// end-aligned min-height alone would let the extra text eat the
						// picture above it instead of growing the scrollable page.
						if !pl.descOpen && !flow.expanded && copy.Bounds().H > 0 {
							flow.collapsedHeight = copy.Bounds().H
						}
						// Bounds belong to the previous frame. Do not mistake the
						// expanded paragraph for a new collapsed size on closing.
						flow.expanded = pl.descOpen
						summary.Padding(max(float32(112), heroHeight-22-flow.collapsedHeight), right, 22, left)
						copy.Children(func() {
							copyWidth := onOff(wide, width-320, width)
							heading := func() {
								ui.Column(c.Key(prefix + ":heading")).Width(copyWidth).MinWidth(0).Gap(8).Children(func() {
									a.embyRexTitleMark(c, p, prefix+":title", card, copyWidth, onOff(wide, float32(76), float32(72)), onOff(wide, float32(38), float32(30)))
									if meta := embyRexDetailSummary(card, pl.detail, pl.episodes, pl.episodesPartial); meta != "" {
										rawText(c, meta).FontSize(13).TextColor(ui.RGBA(255, 255, 255, .76)).MaxWidth(copyWidth)
									}
								})
							}
							if wide {
								ui.Row(c.Key(prefix + ":hero-row")).Width(width).Gap(28).AlignItems(ui.End).Children(func() {
									ui.Column(c.Key(prefix + ":copy")).Width(copyWidth).MinWidth(0).Gap(8).Children(func() {
										heading()
										a.embyRexWorkRatings(c, p, prefix, card)
										a.embyRexWorkPlatforms(c, p, prefix, card, copyWidth)
										embyRexDetailSynopsis(c, pl, card, prefix, copyWidth)
									})
									ui.Column(c.Key(prefix + ":play-column")).Width(292).Gap(10).Children(func() {
										a.embyRexDetailActions(c, p, pl, card, prefix, 292)
									})
								})
							} else {
								heading()
								a.embyRexDetailActions(c, p, pl, card, prefix, width)
								embyRexDetailSynopsis(c, pl, card, prefix, copyWidth)
								a.embyRexWorkRatings(c, p, prefix, card)
								a.embyRexWorkPlatforms(c, p, prefix, card, width)
							}
						})
					})
					ui.Column(c.Key(prefix+":episode-region")).Width(winW).Padding(0, right, 18, left).Children(func() {
						a.embyRexDetailEpisodes(c, p, pl, card, prefix, width)
					})
				})
			})
			ui.Column(c.Key(prefix+":body")).Width(winW).Padding(14, right, 44, left).Gap(22).Children(func() {
				a.embyRexDetailMediaView(c, p, pl, prefix, width)
				a.embyRexDetailCalendar(c, p, pl, card, prefix, width)
				a.embyRexDetailPeople(c, p, pl, card, prefix, width)
				a.embyRexDetailGenres(c, p, card, prefix)
				a.embyRexDetailBackdrops(c, p, pl, card, prefix, width)
				a.embyRexDetailRelated(c, p, pl, card, prefix, width)
				embyRexDetailInformation(c, card, pl.detail, prefix, width)
			})
		})
	})
	// Loading/retry controls stay reachable even when the artwork fills a short
	// window. They never move the artwork's lower summary or start playback.
	if pl.detailLoading || pl.detailErr != "" {
		ui.Column(c.Key(prefix + ":status")).Absolute().Top(68).Left(left).Right(right).ZIndex(2).Gap(8).Children(func() {
			if pl.detailLoading {
				ui.Text(c, tl(onOff(pl.detail.Card.ID != "", "基础资料已显示，正在加载选集…", "正在加载详情…"))).FontSize(12).TextColor(embyRexMuted)
			}
			if pl.detailErr != "" {
				a.pluginErrorBanner(c, prefix+":error", tl("详情或选集加载失败，请重试。"), func() { a.pluginLoadDetailAndEpisodes(p, pl, false) })
			}
		})
	}
	back := ui.ButtonBase(c.Key(prefix+":back")).Absolute().Top(16).Left(left).Width(40).Height(40).
		Radius(999).Center().Background(ui.RGBA(0, 0, 0, .58)).Border(1, ui.RGBA(255, 255, 255, .20)).Label(tl("返回")).Tooltip(tl("返回"))
	back.Children(func() { ui.Icon(c, iconBack).Size(18, 18).TextColor(white) })
	if back.Clicked() {
		a.pluginPopFor(p)
	}
	a.embyRexProgressDialog(c, p, pl, prefix)
}

func embyRexDetailShade(c *ui.Context) {
	ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).PassThrough().LinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{Color: ui.RGBA(0, 0, 0, .18), At: 0}, {Color: ui.Transparent, At: .34},
		{Color: ui.RGBA(0, 0, 0, .12), At: .54}, {Color: ui.RGBA(0, 0, 0, .62), At: .78},
		{Color: ui.RGBA(0, 0, 0, .78), At: .94}, {Color: embyRexBg, At: 1},
	}})
}

func embyRexDetailSynopsis(c *ui.Context, pl *pluginPlayer, card plugin.CatalogCard, key string, width float32) {
	ui.Column(c.Key(key + ":synopsis")).Width(width).Gap(5).Children(func() {
		desc := strings.TrimSpace(pluginFirstNonEmpty(pl.detail.Description, card.Description))
		if desc == "" {
			ui.Text(c, tl("暂无剧情简介")).FontSize(14).TextColor(embyRexMuted)
			return
		}
		text := rawText(c, desc).FontSize(14).LineHeight(1.5).TextColor(ui.RGBA(255, 255, 255, .86)).MaxWidth(width).MaxLines(onOff(pl.descOpen, 0, 3)).Selectable()
		if pl.descOpen || text.Truncated() {
			if embyRexDetailQuietButton(c, key+":synopsis-toggle", onOff(pl.descOpen, "收起简介", "展开完整简介"), true) {
				pl.descOpen = !pl.descOpen
			}
		}
	})
}

func embyRexDetailKind(card plugin.CatalogCard) string {
	if kind := strings.TrimSpace(card.KindLabel); kind != "" {
		return kind
	}
	switch strings.ToLower(card.ContentKind) {
	case "movie":
		return tl("电影")
	case "series", "episode", "season":
		return tl("剧集")
	case "boxset", plugin.ContentKindList:
		return tl("合集")
	case "video":
		return tl("视频")
	}
	return tl("影视作品")
}

func embyRexDetailDate(value string) string {
	value = strings.TrimSpace(value)
	for _, layout := range []string{time.RFC3339Nano, time.DateOnly} {
		if date, err := time.Parse(layout, value); err == nil {
			return date.Format(time.DateOnly)
		}
	}
	return ""
}

func embyRexDetailSummary(card plugin.CatalogCard, detail plugin.WorkDetail, episodes []plugin.EpisodeItem, partial bool) string {
	parts := []string{embyRexDetailKind(card)}
	if date := embyRexDetailDate(detail.PremiereDate); date != "" {
		parts = append(parts, date)
	} else if card.Year > 0 {
		parts = append(parts, strconv.Itoa(card.Year))
	}
	if area := strings.TrimSpace(card.Area); area != "" {
		parts = append(parts, area)
	}
	switch card.ContentKind {
	case "series", "episode", "season":
		if detail.TotalEpisodeCount > 0 {
			parts = append(parts, fmt.Sprintf(tl("共 %d 集"), detail.TotalEpisodeCount))
		} else if len(episodes) > 0 {
			parts = append(parts, fmt.Sprintf(tl(onOff(partial, "已加载 %d 集", "共 %d 集")), len(episodes)))
		}
	case "boxset":
		if len(episodes) > 0 {
			parts = append(parts, fmt.Sprintf(tl("共 %d 部"), len(episodes)))
		}
	default:
		if card.DurationSec >= 60 {
			parts = append(parts, fmt.Sprintf(tl("%d 分钟"), int(card.DurationSec/60)))
		}
	}
	return strings.Join(parts, " · ")
}

func embyRexDetailQuietButton(c *ui.Context, key, label string, enabled bool) bool {
	b := ui.ButtonBase(c.Key(key)).Height(30).PaddingX(8).Radius(8).AlignItems(ui.Center).Disabled(!enabled).Label(tl(label))
	b.Background(onOff(b.Hovered(), embyRexSurface2, ui.Transparent)).Children(func() {
		ui.Text(c, tl(label)).FontSize(12).TextColor(onOff(enabled, white, embyRexMuted)).SingleLine()
	})
	return enabled && b.Clicked()
}

func embyRexDetailPill(c *ui.Context, key, label string, active, busy bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(36).PaddingX(13).Radius(18).Center().Disabled(busy).
		Label(tl(label)).Tooltip(tl(onOff(busy, "保存中…", label))).Border(1, onOff(active, embyRexGreen, embyRexBorderHi))
	b.Background(onOff(active, embyRexGreen.Alpha(.18), onOff(b.Hovered(), embyRexSurface2, ui.RGBA(255, 255, 255, .08)))).Children(func() {
		ui.Text(c, tl(onOff(busy, "保存中…", label))).FontSize(12).TextColor(onOff(active, embyRexGreen, white)).SingleLine()
	})
	return b
}

func embyRexDetailAction(c *ui.Context, key, label string, icon *ui.SVG, active, busy bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Size(38, 38).Radius(19).Center().Disabled(busy).
		Label(tl(label)).Tooltip(tl(onOff(busy, "保存中…", label)))
	b.Background(onOff(active, ui.RGBA(255, 255, 255, .18), onOff(b.Hovered(), ui.RGBA(255, 255, 255, .12), ui.Transparent))).Children(func() {
		ui.Icon(c, icon).Size(19, 19).TextColor(onOff(busy, embyRexMuted, white))
	})
	return b
}

func (a *app) embyRexDetailActions(c *ui.Context, p *pluginApp, pl *pluginPlayer, card plugin.CatalogCard, key string, width float32) {
	ui.Column(c.Key(key + ":actions")).Width(width).MinWidth(0).Gap(10).Children(func() {
		label, sub := "播放", ""
		ready := len(pl.episodes) > 0
		if !ready {
			label = onOff(pl.detailLoading, "正在加载…", "暂无可播放内容")
		} else {
			if len(pl.episodes) > 1 {
				sub = pl.currentEpisodeTitle()
			}
			if pl.resume > 0 {
				label = "继续播放"
				sub = strings.TrimPrefix(sub+" · "+formatClock(pl.resume), " · ")
			}
		}
		play := ui.ButtonBase(c.Key(key+":play")).Width(width).MinHeight(52).Padding(9, 16).Radius(26).Center().Gap(10).
			Disabled(!ready).Background(onOff(ready, white, embyRexSurface2)).Label(rawStr(strings.TrimSpace(tl(label) + " " + sub)))
		play.Children(func() {
			if ready {
				rawText(c, "▶").FontSize(14).TextColor(ui.Hex("#0A0A0A"))
			}
			ui.Column(c).MinWidth(0).Shrink(1).Gap(2).Children(func() {
				ui.Text(c, tl(label)).FontSize(14).FontWeight(boldWeight(700)).TextColor(onOff(ready, ui.Hex("#0A0A0A"), embyRexMuted)).MaxWidth(max(float32(1), width-56))
				if sub != "" {
					rawText(c, sub).FontSize(11).TextColor(ui.Hex("#555555")).MaxWidth(max(float32(1), width-56)).MaxLines(2)
				}
			})
		})
		if play.Clicked() && ready {
			a.pluginPlayEpisodeAtFor(p, max(0, min(pl.epIdx, len(pl.episodes)-1)), pl.resume)
		}
		ui.Row(c.Key(key + ":secondary-actions")).Width(width).Gap(12).Justify(ui.Center).Wrap().Children(func() {
			id := pluginFirstNonEmpty(card.ID, pl.card.ID)
			title := pluginFirstNonEmpty(card.Title, card.TMDBTitle, id)
			if p.watchlist != nil && id != "" {
				onList := p.watchlist.Has(id)
				if embyRexDetailAction(c, key+":watchlist", onOff(onList, "移出待看", "加入待看"), onOff(onList, iconCheck, iconPlus), onList, false).Clicked() {
					var err error
					if onList {
						err = p.watchlist.Remove(id)
					} else {
						err = p.watchlist.Add(plugin.WatchlistEntry{Source: p.id, ID: id, Title: title, PosterURL: card.PosterURL, BackdropURL: card.BackdropURL, TMDBID: card.TMDBID, AddedAt: time.Now().UnixMilli()})
					}
					a.toast = tl(onOff(err != nil, "未能保存待看状态", onOff(onList, "已移出待看", "已加入待看")))
				}
			}
			if _, ok := p.inst.(plugin.Interactor); ok && p.hasCap(plugin.CapInteract) && id != "" {
				collected := (pl.detail.Social != nil && pl.detail.Social.Collected) || (pl.card.Social != nil && pl.card.Social.Collected)
				if embyRexDetailAction(c, key+":collect", onOff(collected, "取消收藏", "收藏"), onOff(collected, iconHeartFill, iconHeart), collected, pl.interactBusy[plugin.InteractCollect] || p.rexHeroCollectBusy[id]).Clicked() {
					a.pluginPlayerInteract(p, pl, plugin.InteractCollect)
				}
				if card.ContentKind == "movie" || card.ContentKind == "video" {
					watched := pl.detail.Card.Watched || pl.card.Watched || (pl.detail.Social != nil && pl.detail.Social.Liked)
					if embyRexDetailAction(c, key+":watched", onOff(watched, "取消已看", "标记已看"), iconCheck, watched, pl.interactBusy[plugin.InteractWatched]).Clicked() {
						a.pluginPlayerInteract(p, pl, plugin.InteractWatched)
					}
				}
			}
			a.embyRexDetailMore(c, p, pl, card, key)
		})
	})
}

func embyRexDetailHeading(c *ui.Context, title string) {
	ui.Text(c, tl(title)).FontSize(17).FontWeight(boldWeight(600)).TextColor(white)
}

func (a *app) embyRexDetailEpisodes(c *ui.Context, p *pluginApp, pl *pluginPlayer, card plugin.CatalogCard, key string, width float32) {
	film := card.ContentKind == "movie" || card.ContentKind == "video"
	if film && len(pl.episodes) <= 1 {
		return // A film's source is not a season containing one episode.
	}
	collection := card.ContentKind == "boxset"
	section := ui.Column(c.Key(key + ":episodes")).Width(width).Gap(10)
	rangeState := ui.Local(section, "episode-range", func() struct {
		season string
		group  int
	} { return struct {
		season string
		group  int
	}{} })
	section.Children(func() {
		if len(pl.episodes) == 0 {
			embyRexDetailHeading(c, onOff(collection, "合集内容", "选集"))
			ui.Text(c, tl(onOff(pl.detailLoading, "正在加载选集…", "暂无可播放内容"))).FontSize(13).TextColor(embyRexMuted)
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
			season = pluginFirstNonEmpty(pl.episodes[max(0, min(pl.epIdx, len(pl.episodes)-1))].Track, "未分季")
		}
		indices := []int{}
		currentLocal := -1
		for i, ep := range pl.episodes {
			if collection || pluginFirstNonEmpty(ep.Track, "未分季") == season {
				if i == pl.epIdx {
					currentLocal = len(indices)
				}
				indices = append(indices, i)
			}
		}
		locate := false
		if rangeState.season != season {
			rangeState.season, rangeState.group = season, max(0, currentLocal)/30
		}
		ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
			if collection {
				embyRexDetailHeading(c, "合集内容")
				rawText(c, fmt.Sprintf(tl("共 %d 部"), len(indices))).FontSize(12).TextColor(embyRexMuted)
			} else {
				if embyRexDetailSeasonSelect(c.Key(key+":season-select"), &season, seasons, width).Changed() {
					pl.rexDetailSeason = season
				}
				rawText(c, fmt.Sprintf(tl("本季 %d 集"), len(indices))).FontSize(12).TextColor(embyRexMuted)
			}
			if currentLocal >= 0 {
				locate = embyRexDetailQuietButton(c, key+":locate", "定位当前集", true)
			}
			if pl.episodesPartial {
				ui.Text(c, tl("仅显示已加载的选集")).FontSize(12).TextColor(embyRexMuted)
				if embyRexDetailQuietButton(c, key+":reload-episodes", "重新加载选集", !pl.detailLoading) {
					a.pluginLoadDetailAndEpisodes(p, pl, false)
				}
			}
		})
		if locate {
			rangeState.group = max(0, currentLocal) / 30
		}
		if len(indices) > 30 {
			ranges, rangeDrag := embyRexRail(c, key+":episode-ranges:"+season, &pl.footScroll)
			ranges.Height(40).Gap(8).Children(func() {
				for start := 0; start < len(indices); start += 30 {
					group := start / 30
					label := fmt.Sprintf(tl("区间 %d–%d"), start+1, min(len(indices), start+30))
					b := embyRexDetailPill(c, fmt.Sprintf("%s:range:%d", key, group), label, rangeState.group == group, false)
					if rangeDrag.Clicked(b) {
						rangeState.group = group
					}
				}
			})
		}
		visible := embyRexDetailRange(indices, rangeState.group, 30)
		cardW := min(float32(280), max(float32(180), width*.84))
		imageH := cardW * 9 / 16
		rail, drag := embyRexRail(c, fmt.Sprintf("%s:episodes-rail:%s:%d", key, season, rangeState.group), &pl.footScroll)
		initial := ui.Local(rail, "initial-position", func() bool { return true })
		if (locate || *initial) && currentLocal >= 0 {
			drag.Scroll.X = float32(currentLocal%30) * (cardW + 12)
		}
		*initial = false
		rail.Height(imageH+102).Gap(12).Padding(0, 0, 8, 0).Children(func() {
			for _, i := range visible {
				ep := pl.episodes[i]
				title := pluginFirstNonEmpty(ep.Title, ep.Key)
				if title == "" {
					title = fmt.Sprintf(tl("第 %d 集"), max(1, ep.Number))
				}
				current := i == pl.epIdx
				progress := embyRexProgress(plugin.CatalogCard{ProgressPercent: ep.ProgressPercent, PositionSec: ep.PositionSec, DurationSec: ep.DurationSec})
				if current && pl.resume > 0 && ep.DurationSec > 0 && !ep.Watched {
					progress = min(1, pl.resume.Seconds()/ep.DurationSec)
				}
				if ep.Watched {
					progress = 1
				}
				b := ui.ButtonBase(c.Key(fmt.Sprintf("%s:ep:%d", key, i))).Width(cardW).Height(imageH + 94).Column().Gap(5).Label(rawStr(title)).Tooltip(rawStr(title))
				b.Children(func() {
					ui.Box(c).Width(cardW).Height(imageH).Radius(12).Clip().Background(embyRexSurface).Border(1, onOff(current, white, onOff(b.Hovered(), embyRexBorderHi, embyRexBorder))).Children(func() {
						if p.img != nil {
							if bmp := p.img.getSized(pluginFirstNonEmpty(ep.ThumbnailURL, card.BackdropURL), wideCoverEdge); bmp != nil {
								ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
							}
						}
						if current || b.Hovered() {
							ui.Box(c).Absolute().Top(10).Left(10).Size(28, 28).Radius(14).Center().Background(ui.RGBA(0, 0, 0, .65)).Children(func() { rawText(c, "▶").FontSize(12).TextColor(white) })
						}
						if ep.DurationSec > 0 {
							rawText(c, formatClock(time.Duration(ep.DurationSec*float64(time.Second)))).Absolute().Right(9).Bottom(9).Padding(2, 5).Radius(4).Background(ui.RGBA(0, 0, 0, .65)).FontSize(10).TextColor(white)
						}
						if progress > 0 {
							ui.Box(c).Absolute().Bottom(0).Left(0).Height(3).Width(cardW * float32(progress)).Background(white)
						}
					})
					rawText(c, title).FontSize(13).FontWeight(boldWeight(600)).TextColor(white).MaxWidth(cardW).SingleLine()
					parts := []string{}
					if ep.DurationSec > 0 {
						parts = append(parts, fmt.Sprintf(tl("%d 分钟"), int(ep.DurationSec/60)))
					}
					if ep.Key != "" && ep.Key != title {
						parts = append(parts, ep.Key)
					}
					if current {
						parts = append(parts, tl(onOff(collection, "当前影片", "当前集")))
					}
					if ep.Watched {
						parts = append(parts, tl("已看"))
					} else if progress > 0 {
						parts = append(parts, fmt.Sprintf("%.0f%%", progress*100))
					}
					rawText(c, strings.Join(parts, " · ")).FontSize(11).TextColor(embyRexMuted).SingleLine().MaxWidth(cardW)
					if ep.Description != "" {
						rawText(c, ep.Description).FontSize(12).LineHeight(1.4).TextColor(embyRexMuted).MaxLines(2).MaxWidth(cardW)
					}
				})
				if drag.Clicked(b) {
					a.pluginPlayEpisodeFor(p, i)
				}
			}
		})
	})
}

func embyRexDetailSeasonSelect(c *ui.Context, selected *string, seasons []string, width float32) ui.Element {
	sel := ui.SelectBase(c, selected)
	trigger := sel.Trigger.Height(34).MinWidth(0).MaxWidth(min(width, 240)).Padding(0, 4).Gap(8).
		AlignItems(ui.Center).Label(tl("选择季")).Tooltip(tl("选择季"))
	trigger.Children(func() {
		rawText(c, tl(*selected)).FontSize(19).FontWeight(boldWeight(600)).TextColor(white).SingleLine().Shrink(1).MinWidth(0)
		ui.Icon(c, iconChevronDown).Size(18, 18).Shrink(0).TextColor(white)
	})
	sel.Popup(func(panel ui.Element) {
		panel.MinWidth(min(width, 180)).MaxWidth(min(width, 280)).Margin(6, 0, 0, 0).Padding(6).Radius(12).
			Background(embyRexSurface).Border(1, embyRexBorderHi).Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, .2))
		ui.Scroll(c).Shrink(1).Scrollbars(false).Children(func() {
			for _, season := range seasons {
				item := sel.Item(season).MinHeight(36).Padding(8, 12).Radius(7)
				if item.Highlighted() || season == *selected {
					item.Background(embyRexSurface2)
				}
				item.Children(func() { rawText(c, tl(season)).FontSize(14).TextColor(white).SingleLine() })
			}
		})
	})
	return trigger
}

type embyRexDetailPerson struct {
	ID, Name, ImageURL, Caption string
}

func embyRexPersonCaption(person plugin.WorkPerson) string {
	kind := strings.TrimSpace(person.Type)
	if label := map[string]string{"actor": "演员", "director": "导演", "writer": "编剧", "producer": "制片人", "composer": "作曲", "gueststar": "嘉宾"}[strings.ToLower(kind)]; label != "" {
		kind = tl(label)
	}
	role := strings.TrimSpace(person.Role)
	if kind == "" {
		return pluginFirstNonEmpty(role, tl("人物"))
	}
	if role == "" || strings.EqualFold(role, kind) {
		return kind
	}
	return kind + " · " + role
}

// IDs disambiguate equal names. Old string-only credits remain useful, but a
// name with ambiguous tag IDs must open a search rather than the wrong person.
func embyRexDetailPeople(detail plugin.WorkDetail, card plugin.CatalogCard) []embyRexDetailPerson {
	out := []embyRexDetailPerson{}
	seen := map[string]int{}
	names := map[string]bool{}
	add := func(person plugin.WorkPerson) {
		person.Name = strings.TrimSpace(person.Name)
		if person.Name == "" {
			return
		}
		person.ID = strings.TrimSpace(person.ID)
		key := "id:" + person.ID
		if person.ID == "" {
			key = "name:" + person.Name + ":" + person.Type
		}
		caption := embyRexPersonCaption(person)
		if i, exists := seen[key]; exists {
			if out[i].ImageURL == "" {
				out[i].ImageURL = strings.TrimSpace(person.ImageURL)
			}
			if caption != "" && !strings.Contains(out[i].Caption, caption) {
				out[i].Caption += " / " + caption
			}
			return
		}
		seen[key] = len(out)
		names[person.Name] = true
		out = append(out, embyRexDetailPerson{ID: person.ID, Name: person.Name, ImageURL: strings.TrimSpace(person.ImageURL), Caption: caption})
	}
	for _, person := range detail.People {
		add(person)
	}
	tagIDs := map[string]string{}
	ambiguous := map[string]bool{}
	for _, tag := range detail.Tags {
		if strings.HasPrefix(tag.Param, "person:") {
			id := strings.TrimPrefix(tag.Param, "person:")
			if previous := tagIDs[tag.Label]; previous != "" && previous != id {
				ambiguous[tag.Label] = true
			}
			tagIDs[tag.Label] = id
		}
	}
	for _, group := range []struct {
		kind  string
		names []string
	}{{"Director", card.Directors}, {"Actor", card.Actors}} {
		for _, name := range group.names {
			name = strings.TrimSpace(name)
			if names[name] {
				continue
			}
			id := tagIDs[name]
			if ambiguous[name] {
				id = ""
			}
			add(plugin.WorkPerson{ID: id, Name: name, Type: group.kind})
		}
	}
	return out
}

func (a *app) embyRexDetailPeople(c *ui.Context, p *pluginApp, pl *pluginPlayer, card plugin.CatalogCard, key string, width float32) {
	people := embyRexDetailPeople(pl.detail, card)
	ui.Column(c.Key(key + ":cast")).Width(width).Gap(12).Children(func() {
		embyRexDetailHeading(c, "演职人员")
		if len(people) == 0 {
			ui.Text(c, tl("媒体库未提供演职人员")).FontSize(13).TextColor(embyRexMuted)
			return
		}
		const personW = float32(96)
		rail, drag := embyRexRail(c, key+":people", &pl.footScroll)
		rail.Height(140).Gap(14).Children(func() {
			for i, person := range people {
				b := ui.ButtonBase(c.Key(fmt.Sprintf("%s:person:%d:%s", key, i, person.ID))).Width(personW).Height(136).Column().AlignItems(ui.Center).Gap(5).
					Label(rawStr(person.Name)).Tooltip(rawStr(fmt.Sprintf(tl("查找作品 · %s"), person.Name)))
				b.Children(func() {
					ui.Box(c).Size(78, 78).Radius(39).Clip().Center().Background(embyRexSurface2).Border(1, onOff(b.Hovered(), embyRexBorderHi, embyRexBorder)).Children(func() {
						var bmp *ui.Bitmap
						if p.img != nil && person.ImageURL != "" {
							bmp = p.img.getSized(person.ImageURL, 192)
						}
						if bmp != nil {
							ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
						} else {
							rawText(c, string([]rune(person.Name)[0])).FontSize(26).TextColor(embyRexMuted)
						}
					})
					rawText(c, person.Name).FontSize(12).TextColor(white).MaxWidth(personW).MaxLines(2)
					rawText(c, person.Caption).FontSize(10.5).TextColor(embyRexMuted).MaxWidth(personW).MaxLines(2)
				})
				if drag.Clicked(b) {
					if person.ID != "" {
						a.pluginOpenListFor(p, person.Name, "person:"+person.ID)
					} else {
						pg := &pluginPage{kind: pluginPageSearch, title: person.Name, query: person.Name, search: newPluginCardList()}
						p.push(pg)
						a.pluginLoadSearchPage(p, pg, false)
					}
				}
			}
		})
	})
}

type embyRexDetailFact struct{ Label, Value string }

func embyRexDetailFacts(card plugin.CatalogCard, detail plugin.WorkDetail) []embyRexDetailFact {
	facts := []embyRexDetailFact{{"作品类型", embyRexDetailKind(card)}}
	add := func(label, value string) {
		if value = strings.TrimSpace(value); value != "" {
			facts = append(facts, embyRexDetailFact{label, value})
		}
	}
	add("原名", card.OriginalTitle)
	add(onOff(card.ContentKind == "movie", "上映日期", "首播日期"), embyRexDetailDate(detail.PremiereDate))
	add("国家 / 地区", card.Area)
	add("语言", card.Language)
	if card.DurationSec >= 60 && card.ContentKind != "boxset" && card.ContentKind != "series" {
		add("片长", fmt.Sprintf(tl("%d 分钟"), int(card.DurationSec/60)))
	}
	add("内容分级", detail.OfficialRating)
	if detail.TotalEpisodeCount > 0 && (card.ContentKind == "series" || card.ContentKind == "episode" || card.ContentKind == "season") {
		add("总集数", fmt.Sprintf(tl("共 %d 集"), detail.TotalEpisodeCount))
	}
	add("画质与音效", embyRexSpecs(card))
	return facts
}

func embyRexDetailInformation(c *ui.Context, card plugin.CatalogCard, detail plugin.WorkDetail, key string, width float32) {
	facts := embyRexDetailFacts(card, detail)
	// Keep every real field available, without repeating the hero as a wall of
	// eight cards. This quiet definition list follows the artwork and related
	// titles, and naturally grows for long values on narrow windows.
	ui.Column(c.Key(key + ":information")).Width(min(width, 880)).Gap(12).Children(func() {
		embyRexDetailHeading(c, "影片信息")
		ui.Column(c).Width(min(width, 880)).Gap(8).Children(func() {
			for i, fact := range facts {
				ui.Row(c.Key(fmt.Sprintf("%s:fact:%d", key, i))).Width(min(width, 880)).Gap(16).AlignItems(ui.Start).Children(func() {
					ui.Text(c, tl(fact.Label)).Width(92).FontSize(12).TextColor(embyRexMuted)
					rawText(c, fact.Value).FontSize(13).TextColor(white).MaxWidth(max(float32(1), min(width, 880)-108)).Selectable()
				})
			}
		})
	})
}

func (a *app) embyRexDetailGenres(c *ui.Context, p *pluginApp, card plugin.CatalogCard, key string) {
	if len(card.Genres) == 0 {
		return
	}
	ui.Column(c.Key(key + ":genres")).Gap(10).Children(func() {
		embyRexDetailHeading(c, "类型")
		ui.Row(c).Gap(8).Wrap().Children(func() {
			seen := map[string]bool{}
			for i, genre := range card.Genres {
				genre = strings.TrimSpace(genre)
				if genre == "" || seen[genre] {
					continue
				}
				seen[genre] = true
				if embyRexDetailPill(c, fmt.Sprintf("%s:genre:%d", key, i), genre, false, false).Clicked() {
					pg := &pluginPage{kind: pluginPageSearch, title: genre, list: "genre:" + genre, browse: &plugin.BrowseQuery{Genre: genre}, search: newPluginCardList()}
					p.push(pg)
					a.pluginLoadSearchPage(p, pg, false)
				}
			}
		})
	})
}

func embyRexDetailBackdrops(card plugin.CatalogCard, detail plugin.WorkDetail) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, image := range detail.Backdrops {
		if url := strings.TrimSpace(image.URL); url != "" && !seen[url] {
			seen[url] = true
			out = append(out, url)
		}
	}
	if len(out) == 0 && strings.TrimSpace(card.BackdropURL) != "" {
		out = append(out, strings.TrimSpace(card.BackdropURL))
	}
	return out
}

func (a *app) embyRexDetailBackdrops(c *ui.Context, p *pluginApp, pl *pluginPlayer, card plugin.CatalogCard, key string, width float32) {
	urls := embyRexDetailBackdrops(card, pl.detail)
	if len(urls) == 0 {
		return // No poster copies masquerading as a gallery of stills.
	}
	ui.Column(c.Key(key + ":backdrops")).Width(width).Gap(10).Children(func() {
		embyRexDetailHeading(c, "背景图与剧照")
		w := min(float32(300), max(float32(160), width*.8))
		rail, drag := embyRexRail(c, key+":backdrops-rail", &pl.footScroll)
		rail.Height(w*9/16 + 8).Gap(12).Children(func() {
			for i, url := range urls {
				b := ui.ButtonBase(c.Key(fmt.Sprintf("%s:backdrop:%d", key, i))).Width(w).Height(w*9/16).Radius(12).Clip().Center().Background(embyRexSurface).
					Border(1, embyRexBorder).Label(rawStr(fmt.Sprintf(tl("查看背景图 %d"), i+1)))
				b.Children(func() {
					var bmp *ui.Bitmap
					if p.img != nil {
						bmp = p.img.getSized(url, wideCoverEdge)
					}
					if bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
					} else {
						ui.Icon(c, iconFilm).Size(24, 24).TextColor(embyRexMuted)
					}
				})
				if drag.Clicked(b) {
					a.openPluginPicViewer(p, urls, i)
				}
			}
		})
	})
}

func embyRexDetailRelated(card plugin.CatalogCard, detail plugin.WorkDetail) []plugin.CatalogCard {
	candidates := detail.Related
	if len(candidates) == 0 {
		for _, variant := range detail.Variants {
			year, _ := strconv.Atoi(variant.Season)
			candidates = append(candidates, plugin.CatalogCard{ID: variant.ID, Title: variant.Title, PosterURL: variant.PosterURL, Year: year, Remarks: variant.Remarks})
		}
	}
	out := []plugin.CatalogCard{}
	seen := map[string]bool{card.ID: true}
	for _, candidate := range candidates {
		if candidate.ID == "" || seen[candidate.ID] {
			continue
		}
		seen[candidate.ID] = true
		out = append(out, candidate)
	}
	return out
}

func (a *app) embyRexDetailRelated(c *ui.Context, p *pluginApp, pl *pluginPlayer, card plugin.CatalogCard, key string, width float32) {
	cards := embyRexDetailRelated(card, pl.detail)
	if len(cards) == 0 {
		return
	}
	ui.Column(c.Key(key + ":related")).Width(width).Gap(12).Children(func() {
		embyRexDetailHeading(c, "相似作品")
		w := min(float32(380), max(float32(220), width*.9))
		artW := min(float32(148), w*.43)
		rail, drag := embyRexRail(c, key+":related-rail", &pl.footScroll)
		rail.Height(124).Gap(16).Children(func() {
			for _, raw := range cards {
				related := p.bindPoster(raw)
				title := pluginFirstNonEmpty(related.TMDBTitle, related.Title, related.ID)
				b := ui.ButtonBase(c.Key(key + ":related:" + related.ID)).Width(w).Height(112).Row().Gap(12).AlignItems(ui.Start).Label(rawStr(title)).Tooltip(rawStr(title))
				b.Children(func() {
					ui.Box(c).Width(artW).Height(96).Radius(10).Clip().Background(embyRexSurface).Border(1, onOff(b.Hovered(), embyRexBorderHi, embyRexBorder)).Children(func() {
						if p.img != nil {
							if bmp := p.img.getSized(pluginFirstNonEmpty(related.BackdropURL, related.PosterURL), wideCoverEdge); bmp != nil {
								ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
							}
						}
					})
					ui.Column(c).Width(w - artW - 12).Gap(5).Children(func() {
						rawText(c, title).FontSize(13).FontWeight(boldWeight(600)).TextColor(white).MaxLines(2)
						if meta := embyRexMeta(related); meta != "" {
							rawText(c, meta).FontSize(11).TextColor(embyRexMuted).MaxLines(2)
						}
						if desc := strings.TrimSpace(related.Description); desc != "" {
							rawText(c, desc).FontSize(11).TextColor(embyRexMuted).MaxLines(3)
						}
					})
				})
				if drag.Clicked(b) {
					a.pluginOpenCardFor(p, related)
				}
			}
		})
	})
}
