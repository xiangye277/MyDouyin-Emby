package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/atomicfile"
	"douyin/internal/plugin"
)

var embyWatchingTabs = []string{"在看", "待看", "收藏", "订阅", "下载", "日历"}

// pluginEmbyWatchingView is the independent "在看" page. It is not part of M3
// 我的. The history tab reads the existing plugin HistoryStore; the remaining
// tabs are local Rex states ready for MyEmby data sources.
func (a *app) pluginEmbyWatchingView(c *ui.Context, p *pluginApp) {
	if p == nil || p.id != "emby" {
		return
	}
	if p.rexWatchingTab < 0 || p.rexWatchingTab >= len(embyWatchingTabs) {
		p.rexWatchingTab = 0
	}
	prefix := "pl-" + p.id + "-watching"
	ui.Scroll(c.Key(prefix+"-scroll")).Grow(1).Padding(20, 24, 28, 24).Gap(16).Children(func() {
		ui.Column(c.Key(prefix + ":head")).Gap(2).Children(func() {
			rawText(c, "在看").FontSize(30).FontWeight(boldWeight(700)).TextColor(pal.strong).SingleLine()
			rawText(c, "MyEmby · 追剧、收藏与离线内容").FontSize(12).TextColor(pal.muted).SingleLine()
		})
		ui.Row(c.Key(prefix + ":tabs")).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
			for i, label := range embyWatchingTabs {
				i := i
				active := i == p.rexWatchingTab
				b := ui.ButtonBase(c.Key(fmt.Sprintf("%s:tab:%d", prefix, i))).Height(34).PaddingX(14).
					Radius(999).AlignItems(ui.Center).FocusRing(false).Label(label).
					Background(onOff(active, pal.strong, pal.pillBg)).Border(1, onOff(active, pal.strong, pal.pillBorder))
				b.Children(func() {
					ui.Text(c, label).FontSize(12.5).FontWeight(boldWeight(onOff(active, 700, 500))).
						TextColor(onOff(active, pal.bg, pal.muted)).SingleLine()
				})
				if b.Clicked() {
					p.rexWatchingTab = i
				}
			}
		})

		if p.rexWatchingTab == 2 {
			favs := embyRexCollected(p)
			if len(favs) > 0 {
				for i, card := range favs {
					card := card
					title := pluginFirstNonEmpty(card.Title, card.ID)
					btn := ui.ButtonBase(c.Key(fmt.Sprintf("%s:fav:%d", prefix, i))).FillWidth().Height(68).
						Padding(12, 16).Radius(14).AlignItems(ui.Center).FocusRing(false).Label(title)
					btn.Background(onOff(btn.Hovered(), pal.hover, pal.raised)).Border(1, pal.cardBorder).Children(func() {
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
							rawText(c, title).FontSize(14).FontWeight(boldWeight(600)).TextColor(pal.strong).SingleLine()
							rawText(c, "已收藏").FontSize(11.5).TextColor(pal.muted).SingleLine()
						})
						ui.Text(c, "查看").FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.accent).SingleLine()
					})
					if btn.Clicked() {
						a.pluginOpenCardFor(p, card)
					}
				}
				return
			}
		}
		if p.rexWatchingTab == 1 && p.watchlist != nil && len(p.watchlist.List()) > 0 {
			for i, item := range p.watchlist.List() {
				item := item
				card := plugin.CatalogCard{ID: item.ID, Title: item.Title, PosterURL: item.PosterURL,
					BackdropURL: item.BackdropURL, TMDBID: item.TMDBID}
				btn := ui.ButtonBase(c.Key(fmt.Sprintf("%s:later:%d", prefix, i))).FillWidth().Height(68).
					Padding(12, 16).Radius(14).AlignItems(ui.Center).FocusRing(false).Label(item.Title)
				btn.Background(onOff(btn.Hovered(), pal.hover, pal.raised)).Border(1, pal.cardBorder).Children(func() {
					ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
						rawText(c, pluginFirstNonEmpty(item.Title, item.ID)).FontSize(14).FontWeight(boldWeight(600)).TextColor(pal.strong).SingleLine()
						rawText(c, "待看").FontSize(11.5).TextColor(pal.muted).SingleLine()
					})
					ui.Text(c, "查看").FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.accent).SingleLine()
				})
				if btn.Clicked() {
					a.pluginOpenCardFor(p, card)
				}
			}
			return
		}
		if p.rexWatchingTab == 4 {
			var jobs []*dyDownloadJob
			for _, j := range a.dls().jobs {
				if j != nil && j.Platform == platformPlugin && j.Series == p.id {
					jobs = append(jobs, j)
				}
			}
			if len(jobs) > 0 {
				for i, j := range jobs {
					title := pluginFirstNonEmpty(j.Title, j.ID)
					status := "已完成"
					switch {
					case j.Error != "":
						status = "失败：" + j.Error
					case j.cancel != nil:
						status = "下载中"
					case j.queued:
						status = "排队中"
					}
					ui.Column(c.Key(fmt.Sprintf("%s:dl:%d", prefix, i))).FillWidth().Padding(12, 16).
						Radius(14).Gap(3).Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
						rawText(c, title).FontSize(14).FontWeight(boldWeight(600)).TextColor(pal.strong).SingleLine()
						rawText(c, status).FontSize(11.5).TextColor(pal.muted).SingleLine()
					})
				}
				return
			}
		}
		if p.rexWatchingTab == 3 {
			subs := embyCoreSubscriptions(a)
			if len(subs) > 0 {
				for i, item := range subs {
					item := item
					title := pluginFirstNonEmpty(item.Title, item.ID)
					btn := ui.ButtonBase(c.Key(fmt.Sprintf("%s:sub:%d", prefix, i))).FillWidth().Height(68).
						Padding(12, 16).Radius(14).AlignItems(ui.Center).FocusRing(false).Label(title)
					btn.Background(onOff(btn.Hovered(), pal.hover, pal.raised)).Border(1, pal.cardBorder).Children(func() {
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
							rawText(c, title).FontSize(14).FontWeight(boldWeight(600)).TextColor(pal.strong).SingleLine()
							rawText(c, "已订阅").FontSize(11.5).TextColor(pal.muted).SingleLine()
						})
						ui.Text(c, "查看").FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.accent).SingleLine()
					})
					if btn.Clicked() {
						a.pluginOpenCardFor(p, plugin.CatalogCard{ID: item.ID, Title: item.Title, PosterURL: item.PosterURL,
							BackdropURL: item.BackdropURL, TMDBID: item.TMDBID})
					}
				}
				return
			}
		}
		if p.rexWatchingTab == 5 {
			rows := embyCoreCalendar(a)
			if len(rows) > 0 {
				for i, row := range rows {
					ui.Column(c.Key(fmt.Sprintf("%s:cal:%d", prefix, i))).FillWidth().Padding(12, 16).
						Radius(14).Gap(3).Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
						rawText(c, pluginFirstNonEmpty(row.Title, row.ID)).FontSize(14).FontWeight(boldWeight(600)).TextColor(pal.strong).SingleLine()
						meta := row.Title
						if row.Date != "" {
							meta = row.Date
						}
						if row.Season > 0 || row.Episode > 0 {
							meta += fmt.Sprintf(" · S%dE%d", row.Season, row.Episode)
						}
						if row.Status != "" {
							meta += " · " + row.Status
						}
						if row.Err != "" {
							meta = row.Err
						}
						rawText(c, meta).FontSize(11.5).TextColor(pal.muted).SingleLine()
					})
				}
				return
			}
		}
		if p.rexWatchingTab != 0 {
			ui.Column(c.Key(prefix+":empty")).FillWidth().Padding(28, 24).Radius(20).
				Background(pal.raised).Border(1, pal.cardBorder).Gap(6).Children(func() {
				rawText(c, embyWatchingTabs[p.rexWatchingTab]).FontSize(18).FontWeight(boldWeight(700)).TextColor(pal.strong)
				msg := "暂无内容"
				switch p.rexWatchingTab {
				case 1:
					msg = "还没有待看内容"
				case 2:
					msg = "收藏会在你标记喜欢后出现在这里"
				case 3:
					msg = "暂无订阅内容"
				case 4:
					msg = "暂无下载内容"
				case 5:
					msg = "有在看或待看的剧集后可以看到追剧日历"
				}
				rawText(c, msg).FontSize(12.5).TextColor(pal.muted)
			})
			return
		}

		rawText(c, "继续观看").FontSize(16).FontWeight(boldWeight(700)).TextColor(pal.strong)
		if p.hist == nil || len(p.hist.List()) == 0 {
			ui.Column(c.Key(prefix+":hist-empty")).FillWidth().Padding(28, 24).Radius(20).
				Background(pal.raised).Border(1, pal.cardBorder).Children(func() {
				rawText(c, "还没有在看的内容").FontSize(13).TextColor(pal.muted)
			})
			return
		}
		for i, e := range p.hist.List() {
			if i >= 8 {
				break
			}
			btn := ui.ButtonBase(c.Key(fmt.Sprintf("%s:hist:%d", prefix, i))).FillWidth().Height(68).Padding(12, 16).
				Radius(14).Gap(12).AlignItems(ui.Center).FocusRing(false).
				Label(pluginFirstNonEmpty(e.Title, e.VariantID))
			hovered := btn.Hovered()
			btn.Background(onOff(hovered, pal.hover, pal.raised)).Border(1, pal.cardBorder).Children(func() {
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
					rawText(c, pluginFirstNonEmpty(e.Title, e.VariantID)).FontSize(14).FontWeight(boldWeight(600)).
						TextColor(pal.strong).SingleLine()
					meta := "继续观看"
					if e.PositionSec > 0 {
						meta = "看到 " + tvClock(pluginSecDuration(e.PositionSec))
					}
					if e.EpisodeNum > 0 {
						meta = fmt.Sprintf("第 %d 集 · %s", e.EpisodeNum, meta)
					}
					rawText(c, meta).FontSize(11.5).TextColor(pal.muted).SingleLine()
				})
				ui.Text(c, "继续").FontSize(12).FontWeight(boldWeight(600)).TextColor(pal.accent).SingleLine()
			})
			if btn.Clicked() {
				a.pluginOpenHistoryEntryFor(p, e)
			}
		}
	})
}

type embyCalendarRow struct {
	ID        string
	Title     string
	Date      string
	Season    int
	Episode   int
	Status    string
	Err       string
	PosterURL string
	TMDBID    string
}

func embyCoreCalendar(a *app) []embyCalendarRow {
	return embyCalendarForSubscriptions(embyCoreSubscriptions(a))
}

func embyCalendarForSubscriptions(subs []plugin.WatchlistEntry) []embyCalendarRow {
	if len(subs) == 0 {
		return nil
	}
	cli := &http.Client{Timeout: 3 * time.Second}
	out := make([]embyCalendarRow, 0, len(subs))
	for _, s := range subs {
		row := embyCalendarRow{ID: s.ID, Title: s.Title, PosterURL: s.PosterURL, TMDBID: s.TMDBID}
		if s.TMDBID == "" {
			row.Err = "缺少 TMDB ID，暂无排期"
			out = append(out, row)
			continue
		}
		resp, err := cli.Get(gatewayBaseURL() + "/v1/calendar?tmdb=" + url.QueryEscape(s.TMDBID))
		if err != nil {
			row.Err = "排期服务不可用"
			out = append(out, row)
			continue
		}
		var data struct {
			Status string `json:"status"`
			Next   *struct {
				AirDate string `json:"air_date"`
				Season  int    `json:"season"`
				Episode int    `json:"episode"`
			} `json:"next_episode_to_air"`
		}
		derr := json.NewDecoder(resp.Body).Decode(&data)
		resp.Body.Close()
		if derr != nil || resp.StatusCode != http.StatusOK {
			row.Err = "暂无排期"
			out = append(out, row)
			continue
		}
		row.Status = data.Status
		if data.Next != nil {
			row.Date, row.Season, row.Episode = data.Next.AirDate, data.Next.Season, data.Next.Episode
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date == "" {
			return false
		}
		return out[j].Date == "" || out[i].Date < out[j].Date
	})
	return out
}

func embyCoreSubscriptions(a *app) []plugin.WatchlistEntry {
	return embySubscriptionsInDir(a.pluginProfileDir())
}

func embySubscriptionsInDir(dir string) []plugin.WatchlistEntry {
	if dir == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "hub-subscriptions.json"))
	if err != nil || len(raw) == 0 {
		return nil
	}
	var out []plugin.WatchlistEntry
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func embyCoreSubscribed(a *app, id string) bool {
	for _, s := range embyCoreSubscriptions(a) {
		if s.ID == id {
			return true
		}
	}
	return false
}

func setEmbyCoreSubscription(a *app, item plugin.WatchlistEntry, saved bool) bool {
	dir := a.pluginProfileDir()
	if dir == "" || strings.TrimSpace(item.ID) == "" {
		return false
	}
	subs := embyCoreSubscriptions(a)
	out := make([]plugin.WatchlistEntry, 0, len(subs)+1)
	found := false
	for _, s := range subs {
		if s.ID == item.ID {
			if saved {
				out = append(out, item)
				found = true
			}
			continue
		}
		out = append(out, s)
	}
	if saved && !found {
		out = append(out, item)
	}
	raw, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return false
	}
	if err := atomicfile.Write(filepath.Join(dir, "hub-subscriptions.json"), raw, 0o600); err != nil {
		return false
	}
	if p := a.plugins["emby"]; p != nil {
		p.rexCalendarGen++
		p.rexCalendarAt = time.Time{}
		p.rexCalendarRows = nil
		p.rexCalendarLoading = false
	}
	return true
}

func embyRexCollected(p *pluginApp) []plugin.CatalogCard {
	if p == nil {
		return nil
	}
	var out []plugin.CatalogCard
	seen := map[string]bool{}
	for _, sec := range p.homeSections {
		for _, card := range sec.Cards {
			on, confirmed := p.rexHeroCollected[card.ID]
			if !confirmed {
				on = card.Social != nil && card.Social.Collected
			}
			if !on {
				continue
			}
			id := pluginFirstNonEmpty(card.ID, card.Title)
			if seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, card)
		}
	}
	return out
}
