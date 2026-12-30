package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

type embyRexProgressChange struct {
	id      string
	watched bool
}
type embyRexProgressState struct {
	open, busy        bool
	account           uint64
	instance          plugin.Instance
	workID, season    string
	draft             map[string]bool
	indices           []int
	pending           []embyRexProgressChange
	generation        uint64
	succeeded, failed int
	message           string
	cancel            context.CancelFunc
}

func init() {
	for zh, en := range map[string]string{
		"更多详情操作": "More title actions", "追剧进度": "Watch progress", "关闭追剧进度": "Close watch progress", "全选": "Select all", "取消全选": "Clear selection", "保存进度": "Save progress", "停止后续保存": "Stop remaining updates", "保存中…": "Saving…",
		"标记第 %d 集": "Mark episode %d", "本季已看 %d / %d 集": "Watched %d / %d in this season", "勾选只修改草稿，点击保存后同步到 Emby": "Changes stay in the draft until saved to Emby",
		"已保存 %d 项，失败 %d 项": "Saved %d changes; %d failed", "已停止后续保存，已完成的更新不会撤销": "Remaining updates stopped; completed updates were not undone", "有失败项目，可再次保存重试": "Some updates failed; save again to retry", "没有待保存的更改": "No changes to save", "全部进度已保存": "All progress changes saved",
		"下载本季选集": "Download selected season episodes", "下载正片": "Download movie", "当前没有可管理的剧集": "No episodes available to manage", "区间 %d–%d": "Episodes %d–%d", "详情操作": "Title actions",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}

func embyRexDetailSeasonIndices(pl *pluginPlayer) []int {
	season := pl.rexDetailSeason
	if season == "" && pl.epIdx >= 0 && pl.epIdx < len(pl.episodes) {
		season = pluginFirstNonEmpty(pl.episodes[pl.epIdx].Track, "未分季")
	}
	out := []int{}
	for i, ep := range pl.episodes {
		if pl.card.ContentKind == "boxset" || pluginFirstNonEmpty(ep.Track, "未分季") == season {
			out = append(out, i)
		}
	}
	return out
}
func embyRexProgressID(ep plugin.EpisodeItem) string { return strings.TrimSpace(ep.ID) }
func (a *app) embyRexOpenProgress(p *pluginApp, pl *pluginPlayer) {
	if pl.rexProgress != nil && pl.rexProgress.cancel != nil {
		pl.rexProgress.cancel()
	}
	s := &embyRexProgressState{open: true, account: p.rexAccountGen, instance: p.inst, workID: pl.card.ID, season: pl.rexDetailSeason, draft: map[string]bool{}, indices: embyRexDetailSeasonIndices(pl)}
	for _, i := range s.indices {
		if id := embyRexProgressID(pl.episodes[i]); id != "" {
			s.draft[id] = pl.episodes[i].Watched
		}
	}
	pl.rexProgress = s
}
func embyRexProgressChanges(pl *pluginPlayer, s *embyRexProgressState) []embyRexProgressChange {
	out := []embyRexProgressChange{}
	seen := map[string]bool{}
	for _, i := range s.indices {
		if i < 0 || i >= len(pl.episodes) {
			continue
		}
		ep := pl.episodes[i]
		id := embyRexProgressID(ep)
		wanted, ok := s.draft[id]
		if id != "" && ok && !seen[id] && wanted != ep.Watched {
			seen[id] = true
			out = append(out, embyRexProgressChange{id, wanted})
		}
	}
	return out
}
func (a *app) embyRexSaveProgress(p *pluginApp, pl *pluginPlayer, s *embyRexProgressState) {
	if s == nil || s.busy || p.rexAccountGen != s.account || p.inst != s.instance || pl.card.ID != s.workID || !p.hasCap(plugin.CapInteract) {
		return
	}
	if _, ok := s.instance.(plugin.Interactor); !ok {
		return
	}
	s.pending = embyRexProgressChanges(pl, s)
	s.succeeded, s.failed = 0, 0
	s.message = ""
	if len(s.pending) == 0 {
		s.message = tl("没有待保存的更改")
		return
	}
	s.busy = true
	s.generation++
	a.embyRexSaveNextProgress(p, pl, s, s.generation)
}
func (a *app) embyRexSaveNextProgress(p *pluginApp, pl *pluginPlayer, s *embyRexProgressState, generation uint64) {
	if !s.busy || s.generation != generation {
		return
	}
	if len(s.pending) == 0 {
		s.busy = false
		s.cancel = nil
		s.message = fmt.Sprintf(tl("已保存 %d 项，失败 %d 项"), s.succeeded, s.failed)
		return
	}
	change := s.pending[0]
	s.pending = s.pending[1:]
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	s.cancel = cancel
	inter := s.instance.(plugin.Interactor)
	go func() {
		err := inter.Interact(ctx, change.id, plugin.InteractWatched, change.watched)
		cancel()
		a.postTab(p, func() {
			if s.generation != generation || !s.busy {
				return
			}
			if !a.pluginAlive(p) || p.player != pl || !pl.detailOnly || p.rexAccountGen != s.account || p.inst != s.instance || pl.rexProgress != s || pl.card.ID != s.workID {
				s.busy, s.cancel, s.pending = false, nil, nil
				return
			}
			s.cancel = nil
			if err != nil {
				s.failed++
			} else {
				s.succeeded++
				for i := range pl.episodes {
					if embyRexProgressID(pl.episodes[i]) == change.id {
						// PlayedItems confirms the watched flag, not a seek position.
						// Keep real resume metadata instead of fabricating/clearing it.
						pl.episodes[i].Watched = change.watched
					}
				}
			}
			a.embyRexSaveNextProgress(p, pl, s, generation)
		})
	}()
}
func embyRexStopProgress(s *embyRexProgressState) {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.generation++
	s.busy = false
	s.pending = nil
	s.message = tl("已停止后续保存，已完成的更新不会撤销")
}
func (a *app) embyRexProgressDialog(c *ui.Context, p *pluginApp, pl *pluginPlayer, key string) {
	s := pl.rexProgress
	if s == nil || !s.open {
		return
	}
	if s.account != p.rexAccountGen || s.instance != p.inst || s.workID != pl.card.ID {
		embyRexStopProgress(s)
		s.open = false
		return
	}
	w, h := a.roomSize(c)
	panelW := max(float32(1), min(float32(720), w-32))
	wasOpen := s.open
	ui.DialogBase(c.Key(key+":progress-dialog"), &s.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .6))
		panel.Width(panelW).MaxHeight(max(float32(100), h-24)).Padding(18).Gap(12).Radius(20).Background(embyRexSurface).Border(1, embyRexBorderHi).Label(tl("追剧进度"))
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			embyRexDetailHeading(c, "追剧进度")
			ui.Box(c).Grow(1)
			if iconButton(c.Key(key+":progress-close"), iconClose, 18, white, "关闭追剧进度").Clicked() {
				s.open = false
			}
		})
		watched := 0
		for _, i := range s.indices {
			if i >= 0 && i < len(pl.episodes) && pl.episodes[i].Watched {
				watched++
			}
		}
		rawText(c, fmt.Sprintf(tl("本季已看 %d / %d 集"), watched, len(s.indices))).FontSize(12).TextColor(embyRexMuted)
		ui.Text(c, tl("勾选只修改草稿，点击保存后同步到 Emby")).FontSize(11).TextColor(embyRexMuted)
		ui.Scroll(c.Key(key + ":progress-list")).MaxHeight(max(float32(60), h-300)).Shrink(1).Gap(10).Children(func() {
			for _, i := range s.indices {
				if i < 0 || i >= len(pl.episodes) {
					continue
				}
				ep := pl.episodes[i]
				id := embyRexProgressID(ep)
				label := fmt.Sprintf(tl("标记第 %d 集"), max(1, ep.Number))
				b := ui.ButtonBase(c.Key(fmt.Sprintf("%s:progress:%d", key, i))).FillWidth().Padding(8).Radius(10).Row().Gap(10).AlignItems(ui.Start).Disabled(s.busy || id == "").Label(rawStr(label)).Background(onOff(s.draft[id], embyRexSurface2, ui.Transparent))
				b.Children(func() {
					ui.Box(c).Size(22, 22).Radius(11).Center().Border(1, onOff(s.draft[id], embyRexGreen, embyRexBorderHi)).Children(func() {
						if s.draft[id] {
							ui.Icon(c, iconCheck).Size(14, 14).TextColor(embyRexGreen)
						}
					})
					if panelW >= 500 {
						ui.Box(c).Width(120).Height(68).Radius(8).Clip().Background(embyRexSurface2).Children(func() {
							if p.img != nil {
								if bmp := p.img.getSized(ep.ThumbnailURL, 320); bmp != nil {
									ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
								}
							}
						})
					}
					ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
						rawText(c, pluginFirstNonEmpty(ep.Title, ep.Key)).FontSize(14).TextColor(white).MaxLines(2)
						if ep.DurationSec > 0 {
							rawText(c, fmt.Sprintf(tl("%d 分钟"), int(ep.DurationSec/60))).FontSize(11).TextColor(embyRexMuted)
						}
						if ep.Description != "" {
							rawText(c, ep.Description).FontSize(12).TextColor(embyRexMuted).MaxLines(2)
						}
					})
				})
				if b.Clicked() {
					s.draft[id] = !s.draft[id]
				}
			}
		})
		if s.message != "" {
			rawText(c, s.message).FontSize(12).TextColor(embyRexMuted)
		}
		ui.Row(c).Gap(8).Wrap().Children(func() {
			if embyRexDetailQuietButton(c, key+":progress-all", "全选", !s.busy) {
				for id := range s.draft {
					s.draft[id] = true
				}
			}
			if embyRexDetailQuietButton(c, key+":progress-none", "取消全选", !s.busy) {
				for id := range s.draft {
					s.draft[id] = false
				}
			}
			if s.busy {
				if embyRexDetailQuietButton(c, key+":progress-stop", "停止后续保存", true) {
					embyRexStopProgress(s)
				}
			} else {
				button := embyRexDetailPill(c, key+":progress-save", "保存进度", false, false).Disabled(len(embyRexProgressChanges(pl, s)) == 0)
				if button.Clicked() {
					a.embyRexSaveProgress(p, pl, s)
				}
			}
		})
	})
	if wasOpen && !s.open && s.busy {
		embyRexStopProgress(s)
	}
}

func (a *app) embyRexDetailMore(c *ui.Context, p *pluginApp, pl *pluginPlayer, card plugin.CatalogCard, key string) {
	button := ui.ButtonBase(c.Key(key+":more")).Size(38, 38).Radius(19).Center().Label(tl("更多详情操作")).Tooltip(tl("更多详情操作"))
	open := ui.Local(button, "open", func() bool { return false })
	button.Children(func() { rawText(c, "•••").FontSize(18).TextColor(white) })
	if button.Clicked() {
		*open = !*open
	}
	ui.PopoverBase(c.Key(key+":more-menu"), button, open, func(panel ui.Element) {
		panel.Width(220).Padding(8).Gap(4).Radius(14).Background(embyRexSurface).Border(1, embyRexBorderHi)
		if !*open {
			return
		}
		id := pluginFirstNonEmpty(card.ID, pl.card.ID)
		if card.ContentKind != "movie" && card.ContentKind != "video" {
			if _, ok := p.inst.(plugin.Interactor); ok && p.hasCap(plugin.CapInteract) && id != "" {
				watched := pl.detail.Card.Watched || pl.card.Watched || (pl.detail.Social != nil && pl.detail.Social.Liked)
				if embyRexDetailQuietButton(c, key+":more-watched", onOff(watched, "取消已看", "标记已看"), !pl.interactBusy[plugin.InteractWatched]) {
					*open = false
					a.pluginPlayerInteract(p, pl, plugin.InteractWatched)
				}
			}
		}
		if id != "" && card.ContentKind == "series" {
			subscribed := embyCoreSubscribed(a, id)
			if embyRexDetailQuietButton(c, key+":more-subscribe", onOff(subscribed, "已订阅", "订阅剧集"), true) {
				*open = false
				entry := plugin.WatchlistEntry{Source: p.id, ID: id, Title: pluginFirstNonEmpty(card.Title, card.TMDBTitle, id), PosterURL: card.PosterURL, BackdropURL: card.BackdropURL, TMDBID: card.TMDBID, AddedAt: time.Now().UnixMilli()}
				if setEmbyCoreSubscription(a, entry, !subscribed) {
					a.toast = tl(onOff(subscribed, "已取消订阅", "已订阅"))
				} else {
					a.toast = tl("未能更新订阅")
				}
			}
		}
		indices := embyRexDetailSeasonIndices(pl)
		if len(indices) > 0 {
			if embyRexDetailQuietButton(c, key+":more-download", onOff(card.ContentKind == "movie", "下载正片", "下载本季选集"), true) {
				*open = false
				a.pluginPickEpisodes(p, pl, indices)
			}
			if _, ok := p.inst.(plugin.Interactor); ok && p.hasCap(plugin.CapInteract) && card.ContentKind != "movie" && card.ContentKind != "video" {
				if embyRexDetailQuietButton(c, key+":more-progress", "追剧进度", true) {
					*open = false
					a.embyRexOpenProgress(p, pl)
				}
			}
		}
	})
}

func embyRexDetailRange(indices []int, group, size int) []int {
	if len(indices) == 0 || size <= 0 {
		return nil
	}
	start := max(0, min(group, (len(indices)-1)/size)) * size
	return indices[start:min(len(indices), start+size)]
}
