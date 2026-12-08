package app

// 在看 is what the viewer has watched, kept here: one line per film or
// episode, with when it was watched and for how long. The page drawn from it
// is a heat map of the hours, the genres watched, the weeks' bars, a month's
// calendar and a report — the shapes a viewer reads their own habit in.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// embyWatchEntry is one film or episode watched, once a day.
type embyWatchEntry struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Series string `json:"series,omitempty"`
	// Kind is "movie" or "episode".
	Kind   string   `json:"kind,omitempty"`
	Genres []string `json:"genres,omitempty"`
	// Seconds is how long of it played.
	Seconds int `json:"seconds"`
	// At is when it began, to the hour.
	At time.Time `json:"at"`
}

// day is the calendar day it belongs to.
func (e embyWatchEntry) day() time.Time {
	y, m, d := e.At.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, e.At.Location())
}

// embyWatchLog is every entry, saved beside the settings.
type embyWatchLog struct {
	mu      sync.Mutex
	entries []embyWatchEntry
	file    string
}

func newEmbyWatchLog(file string) *embyWatchLog {
	w := &embyWatchLog{file: file}
	w.load()
	return w
}

func (w *embyWatchLog) load() {
	if w == nil || w.file == "" {
		return
	}
	data, err := os.ReadFile(w.file)
	if err != nil {
		return
	}
	var list struct {
		Entries []embyWatchEntry `json:"entries"`
	}
	if json.Unmarshal(data, &list) != nil {
		return
	}
	w.entries = list.Entries
}

// save writes the log, keeping the last year: a page of statistics does not
// need more, and the file stays small.
func (w *embyWatchLog) save() {
	if w == nil || w.file == "" {
		return
	}
	w.mu.Lock()
	cut := time.Now().AddDate(-1, 0, 0)
	keep := w.entries[:0]
	for _, e := range w.entries {
		if e.At.After(cut) {
			keep = append(keep, e)
		}
	}
	w.entries = keep
	data := struct {
		Entries []embyWatchEntry `json:"entries"`
	}{w.entries}
	blob, err := json.Marshal(data)
	w.mu.Unlock()
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(w.file), 0o755); err != nil {
		return
	}
	tmp := w.file + ".tmp"
	if os.WriteFile(tmp, blob, 0o644) == nil {
		os.Rename(tmp, w.file)
	}
}

// Note adds time to the entry of the day, which is how a long film is counted
// without a line per minute.
func (w *embyWatchLog) Note(e embyWatchEntry) {
	if w == nil || e.ID == "" || e.Seconds <= 0 {
		return
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	day := e.day()
	w.mu.Lock()
	for i := range w.entries {
		have := &w.entries[i]
		if have.ID != e.ID || !have.day().Equal(day) {
			continue
		}
		have.Seconds += e.Seconds
		if len(have.Genres) == 0 {
			have.Genres = e.Genres
		}
		if have.Name == "" {
			have.Name = e.Name
		}
		w.mu.Unlock()
		return
	}
	w.entries = append(w.entries, e)
	w.mu.Unlock()
}

// all is a copy of the entries.
func (w *embyWatchLog) all() []embyWatchEntry {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]embyWatchEntry(nil), w.entries...)
}

// embyWatchStats is what the page draws: every figure derived once, so the
// drawing is only drawing.
type embyWatchStats struct {
	Total    time.Duration
	Movies   int
	Episodes int
	Days     int
	// ThisWeek is the current week's time, from Monday.
	ThisWeek time.Duration
	// Heat is seconds watched by weekday (Monday first) and hour.
	Heat [7][24]int
	// Genres is seconds by genre, the most watched first.
	Genres []embyGenreTime
	// Weeks is the last twelve weeks' seconds, oldest first.
	Weeks []embyWeekBar
	// Month is the current month's days, by day of month, and the first
	// weekday it starts on.
	Month     map[int]int
	MonthFrom time.Weekday
	MonthDays int
	// Trend is the last thirty days' seconds, oldest first.
	Trend []int
	// Recent is the newest entries.
	Recent []embyWatchEntry
}

// embyGenreTime is one genre and how long it was watched.
type embyGenreTime struct {
	Genre   string
	Seconds int
}

// embyWeekBar is one week and how long it was watched.
type embyWeekBar struct {
	Start   time.Time
	Seconds int
}

// maxFloat keeps a bar visible where its share is small.
func maxFloat(v, least float32) float32 {
	if v < least {
		return least
	}
	return v
}

// embyWatchStatsOf reads entries into the figures the page draws. It takes now
// so that a test can name the day.
func embyWatchStatsOf(entries []embyWatchEntry, now time.Time) embyWatchStats {
	var s embyWatchStats
	s.Month = map[int]int{}
	genres := map[string]int{}
	days := map[time.Time]bool{}
	weeks := map[time.Time]int{}
	weekStart := func(t time.Time) time.Time {
		y, m, d := t.Date()
		day := time.Date(y, m, d, 0, 0, 0, 0, t.Location())
		// Monday is the first day of the week here.
		off := (int(day.Weekday()) + 6) % 7
		return day.AddDate(0, 0, -off)
	}
	thisWeek := weekStart(now)
	first := now.AddDate(0, 0, -29)
	first = time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, now.Location())
	s.Trend = make([]int, 30)
	monthFirst := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	s.MonthFrom = monthFirst.Weekday()
	s.MonthDays = time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, now.Location()).Day()

	for _, e := range entries {
		s.Total += time.Duration(e.Seconds) * time.Second
		if e.Kind == "episode" {
			s.Episodes++
		} else if e.Kind == "movie" {
			s.Movies++
		}
		day := e.day()
		days[day] = true
		w := weekStart(e.At)
		if w.Equal(thisWeek) {
			s.ThisWeek += time.Duration(e.Seconds) * time.Second
		}
		weeks[w] += e.Seconds
		wd := (int(e.At.Weekday()) + 6) % 7
		s.Heat[wd][e.At.Hour()] += e.Seconds
		for _, g := range e.Genres {
			if g != "" {
				genres[g] += e.Seconds
			}
		}
		if !day.Before(first) && !day.After(now) {
			idx := int(day.Sub(first).Hours() / 24)
			if idx >= 0 && idx < 30 {
				s.Trend[idx] += e.Seconds
			}
		}
		if day.Year() == now.Year() && day.Month() == now.Month() {
			s.Month[day.Day()] += e.Seconds
		}
	}
	s.Days = len(days)
	for g, v := range genres {
		s.Genres = append(s.Genres, embyGenreTime{Genre: g, Seconds: v})
	}
	sort.Slice(s.Genres, func(i, j int) bool {
		if s.Genres[i].Seconds != s.Genres[j].Seconds {
			return s.Genres[i].Seconds > s.Genres[j].Seconds
		}
		return s.Genres[i].Genre < s.Genres[j].Genre
	})
	if len(s.Genres) > 8 {
		s.Genres = s.Genres[:8]
	}
	for i := 11; i >= 0; i-- {
		start := thisWeek.AddDate(0, 0, -7*i)
		s.Weeks = append(s.Weeks, embyWeekBar{Start: start, Seconds: weeks[start]})
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].At.After(entries[j].At) })
	if len(entries) > 14 {
		entries = entries[:14]
	}
	s.Recent = entries
	return s
}

// --- drawing ---

// embyHeatRamp is the tint of a heat cell, from one that saw nothing to one
// that saw the most: a single hue at rising strength, as a calendar's is.
func embyHeatRamp(t float64) ui.Color {
	if t <= 0 {
		if pal.dark {
			return ui.RGBA(255, 255, 255, 0.05)
		}
		return ui.RGBA(17, 20, 30, 0.05)
	}
	// A teal that reads on both themes, brightest at the top.
	a := float32(0.16 + 0.72*min(1, max(0, t)))
	return ui.RGBA(62, 170, 190, a)
}

// embyHeat tint is the same ramp from a share of the busiest cell.
func embyHeatTint(v, most int) ui.Color {
	if most <= 0 {
		return embyHeatRamp(0)
	}
	return embyHeatRamp(float64(v) / float64(most))
}

// embyStatCard is one figure with its name, as the top of the page shows four.
func (a *app) embyStatCard(c *ui.Context, key, label, value string, wide float32) {
	ui.Column(c.Key("emby-stat:"+key)).Grow(1).MinWidth(0).Padding(14, 14, 14, 14).Radius(appleRPanel).
		Gap(6).Background(pal.raised).Border(1, pal.hairline).Children(func() {
		ui.Text(c, tl(label)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
		ui.Text(c, tl(value)).FontSize(20).FontWeight(700).TextColor(pal.strong).SingleLine()
	})
}

// embyWatchingView is 在看: the figures, the heat map, the genres, the weeks,
// the month and the report.
func (a *app) embyWatchingView(c *ui.Context) {
	e := a.emby
	winW, _ := a.roomSize(c)
	inset := embyPageInset(winW)
	stats := embyWatchStatsOf(e.watch.all(), time.Now())
	ui.Scroll(c.Key("emby-watching")).Grow(1).Padding(12, inset+barGutter, 40, inset).Gap(appleSpaceLn).Children(func() {
		ui.Row(c.Key("emby-watch-head")).AlignItems(ui.End).Gap(10).Children(func() {
			ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, tl("在看")).FontSize(appleLarge).FontWeight(700).TextColor(pal.strong).SingleLine()
				ui.Text(c, tl(embyWatchSentence(stats))).FontSize(appleBody).TextColor(pal.muted).SingleLine()
			})
		})
		ui.Row(c.Key("emby-watch-cards")).Gap(appleSpace).Children(func() {
			a.embyStatCard(c, "time", "总时长", embySpan(stats.Total), 1)
			a.embyStatCard(c, "movies", "电影", fmt.Sprintf("%d", stats.Movies), 1)
			a.embyStatCard(c, "episodes", "集剧", fmt.Sprintf("%d", stats.Episodes), 1)
			a.embyStatCard(c, "days", "天数", fmt.Sprintf("%d", stats.Days), 1)
		})
		if stats.Total == 0 {
			ui.Column(c.Key("emby-watch-empty")).Padding(24).Radius(appleRPanel).Gap(6).
				Background(pal.raised).Border(1, pal.hairline).Children(func() {
				ui.Text(c, tl("还没有观看记录")).FontSize(appleHeadline).FontWeight(600).TextColor(pal.strong)
				ui.Text(c, tl("看过的影片会记在这里：时段、类型、每周与每月的走势。")).FontSize(appleBody).TextColor(pal.muted)
			})
			return
		}
		// The heat map: seven rows of the day's hours.
		ui.Column(c.Key("emby-watch-heat")).Gap(10).Children(func() {
			a.appleSectionHead(c, "heat", "观看热力图", tl("按星期与小时"), nil)
			embyHeatMap(c, stats)
		})
		if len(stats.Genres) > 0 {
			ui.Column(c.Key("emby-watch-genres")).Gap(10).Children(func() {
				a.appleSectionHead(c, "genres", "类型分布", tl("按看过的时长"), nil)
				embyGenreBars(c, stats)
			})
		}
		ui.Column(c.Key("emby-watch-weeks")).Gap(10).Children(func() {
			a.appleSectionHead(c, "weeks", "每周观看", tl("最近十二周"), nil)
			embyWeekBars(c, stats)
		})
		ui.Column(c.Key("emby-watch-month")).Gap(10).Children(func() {
			a.appleSectionHead(c, "month", "本月日历", tl("每天看了多久"), nil)
			embyMonthGrid(c, stats)
		})
		ui.Column(c.Key("emby-watch-trend")).Gap(10).Children(func() {
			a.appleSectionHead(c, "trend", "近三十天", tl("每天的总时长"), nil)
			embyTrend(c, stats)
		})
		if len(stats.Recent) > 0 {
			ui.Column(c.Key("emby-watch-report")).Gap(8).Children(func() {
				a.appleSectionHead(c, "report", "观看报告", fmt.Sprint(len(stats.Recent)), nil)
				for i, e := range stats.Recent {
					embyReportRow(c, i, e)
				}
			})
		}
	})
}

// embyWatchSentence is the line under the title: this week's time, and what it
// was.
func embyWatchSentence(s embyWatchStats) string {
	if s.Total == 0 {
		return "还没有记录"
	}
	return fmt.Sprintf("本周观看 %s，%d 部电影，%d 集剧", embySpan(s.ThisWeek), s.Movies, s.Episodes)
}

// embyMoment writes the day and minute an entry was watched, as a viewer
// reads a date: 12月9日 21:04.
func embyMoment(t time.Time) string {
	return fmt.Sprintf("%d月%d日 %02d:%02d", int(t.Month()), t.Day(), t.Hour(), t.Minute())
}

// embyShortDate writes a week's start as a chart labels it: 12/7.
func embyShortDate(t time.Time) string {
	return fmt.Sprintf("%d/%d", int(t.Month()), t.Day())
}

// embySpan writes a stretch of time as a viewer reads it: hours and minutes,
// or minutes alone.
func embySpan(d time.Duration) string {
	if d <= 0 {
		return "0 分钟"
	}
	mins := int(d.Minutes())
	if mins < 60 {
		return fmt.Sprintf("%d 分钟", max(1, mins))
	}
	hours := mins / 60
	rest := mins % 60
	if rest == 0 {
		return fmt.Sprintf("%d 小时", hours)
	}
	return fmt.Sprintf("%d 小时 %d 分", hours, rest)
}

// embyHeatMap is seven rows of twenty-four hours, tinted by how much was
// watched in each.
func embyHeatMap(c *ui.Context, s embyWatchStats) {
	most := 0
	for d := 0; d < 7; d++ {
		for h := 0; h < 24; h++ {
			most = max(most, s.Heat[d][h])
		}
	}
	names := []string{"一", "二", "三", "四", "五", "六", "日"}
	ui.Row(c.Key("emby-heat-rows")).Gap(10).Children(func() {
		// The hours run down the left, every third one named.
		ui.Column(c).Gap(4).Width(22).Children(func() {
			ui.Box(c).Height(12)
			for h := 0; h < 24; h++ {
				label := ""
				if h%3 == 0 {
					label = fmt.Sprintf("%d", h)
				}
				ui.Text(c, tl(label)).FontSize(9.5).TextColor(pal.faint).Height(12).SingleLine()
			}
		})
		ui.Column(c.Key("emby-heat-grid")).Gap(4).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(4).Children(func() {
				for h := 0; h < 24; h++ {
					ui.Box(c).Grow(1).Height(12)
				}
			})
			for d := 0; d < 7; d++ {
				row := d
				ui.Row(c.Key(fmt.Sprintf("emby-heat-row:%d", d))).Gap(4).Height(12).Children(func() {
					for h := 0; h < 24; h++ {
						v := s.Heat[row][h]
						cell := ui.Box(c.Key(fmt.Sprintf("emby-heat:%d:%d", d, h))).Grow(1).Height(12).
							Radius(3).Background(embyHeatTint(v, most))
						cell.Tooltip(tl(fmt.Sprintf("周%s %d 点：%s", names[d], h, embySpan(time.Duration(v)*time.Second))))
					}
				})
			}
			ui.Row(c).Gap(4).Children(func() {
				for h := 0; h < 24; h += 3 {
					ui.Text(c, tl(fmt.Sprintf("%02d", h))).FontSize(9.5).TextColor(pal.faint).Grow(3).SingleLine()
				}
			})
		})
	})
}

// embyGenreBars is the genres watched, longest first, each a bar.
func embyGenreBars(c *ui.Context, s embyWatchStats) {
	most := 0
	for _, g := range s.Genres {
		most = max(most, g.Seconds)
	}
	ui.Column(c.Key("emby-genre-bars")).Gap(8).Children(func() {
		for i, g := range s.Genres {
			ui.Row(c.Key(fmt.Sprintf("emby-genre:%d", i))).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl(embyGenre(g.Genre))).FontSize(appleBody).TextColor(pal.text).Width(96).SingleLine()
				share := float32(0)
				if most > 0 {
					share = float32(g.Seconds) / float32(most)
				}
				track := ui.Box(c).Grow(1).MinWidth(0).Height(10).Radius(5).
					Background(onOff(pal.dark, ui.RGBA(255, 255, 255, 0.06), ui.RGBA(17, 20, 30, 0.06)))
				track.Children(func() {
					ui.Row(c).Height(10).Children(func() {
						ui.Box(c).Grow(maxFloat(share*100, 0.5)).Height(10).Radius(5).
							Background(ui.RGBA(62, 170, 190, 0.85))
						if share < 1 {
							ui.Box(c).Grow((1 - share) * 100).Height(10)
						}
					})
				})
				ui.Text(c, tl(embySpan(time.Duration(g.Seconds)*time.Second))).FontSize(appleCaption).
					TextColor(pal.faint).Width(96).SingleLine()
			})
		}
	})
}

// embyWeekBars is the last twelve weeks, each a column.
func embyWeekBars(c *ui.Context, s embyWatchStats) {
	most := 0
	for _, w := range s.Weeks {
		most = max(most, w.Seconds)
	}
	const barMax float32 = 96
	ui.Row(c.Key("emby-week-bars")).Gap(8).Height(barMax + 26).AlignItems(ui.End).Children(func() {
		for i, w := range s.Weeks {
			h := float32(0)
			if most > 0 {
				h = float32(w.Seconds) / float32(most) * barMax
			}
			if h < 2 && w.Seconds > 0 {
				h = 2
			}
			ui.Column(c.Key(fmt.Sprintf("emby-week:%d", i))).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Width(14).Height(max(2, h)).Radius(4).
					Background(embyHeatRamp(float64(w.Seconds) / float64(max(1, most))))
				ui.Text(c, tl(embyShortDate(w.Start))).FontSize(9.5).TextColor(pal.faint).SingleLine()
			})
		}
	})
}

// embyMonthGrid is the current month, each day a cell tinted by its hours.
func embyMonthGrid(c *ui.Context, s embyWatchStats) {
	most := 0
	for _, v := range s.Month {
		most = max(most, v)
	}
	heads := []string{"一", "二", "三", "四", "五", "六", "日"}
	ui.Column(c.Key("emby-month")).Gap(4).Children(func() {
		ui.Row(c).Gap(4).Children(func() {
			for _, h := range heads {
				ui.Text(c, tl(h)).FontSize(10).TextColor(pal.faint).Grow(1).SingleLine()
			}
		})
		// The first row starts at the month's first weekday, Monday first.
		lead := (int(s.MonthFrom) + 6) % 7
		cell := func(day int) {
			if day <= 0 {
				ui.Box(c).Grow(1).Height(30)
				return
			}
			v := s.Month[day]
			box := ui.Box(c.Key(fmt.Sprintf("emby-month:%d", day))).Grow(1).Height(30).Radius(6).
				Background(embyHeatTint(v, most)).Center()
			box.Tooltip(tl(fmt.Sprintf("%d 日：%s", day, embySpan(time.Duration(v)*time.Second))))
			box.Children(func() {
				ui.Text(c, strconv.Itoa(day)).FontSize(10.5).TextColor(pal.muted).SingleLine()
			})
		}
		day := 1
		for day <= s.MonthDays {
			row := ui.Row(c.Key(fmt.Sprintf("emby-month-row:%d", day))).Gap(4)
			row.Children(func() {
				for i := 0; i < 7; i++ {
					if day == 1 && i < lead {
						cell(0)
						continue
					}
					if day > s.MonthDays {
						cell(0)
						continue
					}
					cell(day)
					day++
				}
			})
			if day > s.MonthDays {
				return
			}
		}
	})
}

// embyTrend is the last thirty days as bars, tall where the day was long.
func embyTrend(c *ui.Context, s embyWatchStats) {
	most := 0
	for _, v := range s.Trend {
		most = max(most, v)
	}
	const hi float32 = 72
	ui.Row(c.Key("emby-trend")).Gap(3).Height(hi + 8).AlignItems(ui.End).Children(func() {
		for i, v := range s.Trend {
			h := float32(0)
			if most > 0 {
				h = float32(v) / float32(most) * hi
			}
			bar := ui.Box(c.Key(fmt.Sprintf("emby-trend:%d", i))).Grow(1).MinWidth(0).
				Height(max(2, h)).Radius(2).Background(embyHeatRamp(float64(v) / float64(max(1, most))))
			bar.Tooltip(tl(fmt.Sprintf("%d 天前：%s", 29-i, embySpan(time.Duration(v)*time.Second))))
		}
	})
}

// embyReportRow is one line of the report: what, when, and how long.
func embyReportRow(c *ui.Context, i int, e embyWatchEntry) {
	name := e.Name
	sub := embyMoment(e.At)
	if e.Kind == "episode" && e.Series != "" {
		name = e.Series
	}
	ui.Row(c.Key(fmt.Sprintf("emby-report:%d", i))).Gap(12).AlignItems(ui.Center).Padding(10, 12, 10, 12).
		Radius(appleR).Background(pal.raised).Border(1, pal.hairline).Children(func() {
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, tl(name)).FontSize(appleBody).FontWeight(600).TextColor(pal.text).SingleLine()
			if e.Kind == "episode" && e.Name != "" && e.Name != name {
				ui.Text(c, tl(e.Name)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
			}
		})
		ui.Text(c, tl(sub)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
		ui.Text(c, tl(embySpan(time.Duration(e.Seconds)*time.Second))).FontSize(appleCaption).
			TextColor(pal.muted).Width(80).SingleLine()
	})
}
