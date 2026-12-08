package app

// The detail page's TMDB pieces: the line that says what the film was matched
// to and lets the viewer change it, the stills the match brought, and the
// sheet a wrong match is corrected in.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/emby"
	"douyin/internal/meta"
)

// embyMatchRow is the line under the film's name: what TMDB made of it, and
// the two ways to act on that.
func (a *app) embyMatchRow(c *ui.Context, it emby.Item, m *embyMatch) {
	e := a.emby
	if e == nil || e.mt == nil {
		return
	}
	if !e.mt.TMDBReady() {
		// Without a key the page still works; it just cannot borrow a
		// Chinese title art or stills, and says so once.
		ui.Text(c, tl("填上 TMDB 的 API 密钥，可补中文片名、剧照与季集信息（服务器→影片信息与字幕来源）")).
			FontSize(appleCaption).TextColor(pal.faint).MaxLines(2)
		return
	}
	if m != nil {
		ui.Row(c.Key("emby-match")).Gap(8).AlignItems(ui.Center).Children(func() {
			a.embyMatchDot(c, true)
			ui.Text(c, tl(embyMatchLine(m))).FontSize(appleCaption).TextColor(pal.muted).
				Grow(1).MinWidth(0).SingleLine()
			if a.embyTextAction(c, "emby-match-change", "更改") {
				e.matchOpen = true
				e.matchQuery = it.Name
				e.matchResults = nil
				e.matchSearchErr = ""
				a.embyMatchSearch()
			}
			if a.embyTextAction(c, "emby-match-clear", "取消匹配") {
				a.embyUnbindMatch(it)
			}
		})
		return
	}
	ui.Row(c.Key("emby-match")).Gap(8).AlignItems(ui.Center).Children(func() {
		if e.matchBusy[embyMatchID(it)] {
			a.embyMatchDot(c, false)
			ui.Text(c, tl("正在识别…")).FontSize(appleCaption).TextColor(pal.faint).Grow(1).MinWidth(0)
			c.After(400 * time.Millisecond)
			return
		}
		a.embyMatchDot(c, false)
		label := "没有识别到 TMDB 条目，可以手动指定"
		if e.matchFailed[embyMatchID(it)] {
			label = "没有识别到 TMDB 条目，可以手动指定"
		}
		ui.Text(c, tl(label)).FontSize(appleCaption).TextColor(pal.faint).Grow(1).MinWidth(0).SingleLine()
		if a.embyTextAction(c, "emby-match-find", "搜索匹配") {
			e.matchOpen = true
			e.matchQuery = it.Name
			e.matchResults = nil
			e.matchSearchErr = ""
			a.embyMatchSearch()
		}
	})
}

// embyMatchDot marks whether the film is matched: a filled dot for yes, a
// hollow one for not.
func (a *app) embyMatchDot(c *ui.Context, on bool) {
	box := ui.Box(c).Size(7, 7).Radius(4)
	if on {
		box.Background(ui.RGBA(62, 170, 190, 1))
	} else {
		box.Background(ui.Transparent).Border(1, pal.faint)
	}
}

// embyMatchLine says what the match is: TMDB's id, the year, the score.
func embyMatchLine(m *embyMatch) string {
	parts := []string{"TMDB " + fmt.Sprint(m.TMDB)}
	if m.Title != "" {
		parts = append(parts, m.Title)
	}
	if m.Year > 0 {
		parts = append(parts, fmt.Sprint(m.Year))
	}
	if m.Rating > 0 {
		parts = append(parts, fmt.Sprintf("%.1f", m.Rating))
	}
	if m.Kind == "series" && m.Seasons > 0 {
		parts = append(parts, fmt.Sprintf("%d 季 %d 集", m.Seasons, m.Episodes))
	}
	if m.Manual {
		parts = append(parts, "手动")
	}
	return strings.Join(parts, " · ")
}

// embyStillRow is the film's stills, which the server rarely has and TMDB
// always does.
func (a *app) embyStillRow(c *ui.Context, e *embyApp, it emby.Item, m *embyMatch) {
	if e == nil || e.mt == nil || !e.mt.TMDBReady() || m == nil {
		return
	}
	key := fmt.Sprint(m.TMDB)
	stills, ok := e.gallery[key]
	if !ok {
		a.embyEnsureStills(m)
		c.After(400 * time.Millisecond)
		return
	}
	if len(stills) == 0 {
		return
	}
	if len(stills) > 24 {
		stills = stills[:24]
	}
	e.stillList = stills
	ui.Column(c.Key("emby-stills")).Gap(10).Children(func() {
		a.appleSectionHead(c, "stills", "剧照", fmt.Sprint(len(stills)), nil)
		a.embyDragRow(c, "emby-stills-row", 12, 220, 220*0.5625+10, len(stills), func(i int, row *embyRow) ui.Element {
			st := stills[i]
			b := ui.ButtonBase(c.Key(fmt.Sprintf("emby-still:%d", i))).Width(220).Shrink(0).
				Height(220 * 0.5625).Radius(appleRCard).Clip().Background(pal.well).
				Label(tl("剧照"))
			row.attach(b, 232)
			b.Children(func() {
				if bmp := e.img.getSized(st.URL, 480); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				}
			})
			if b.Clicked() {
				e.stillOpen = i
			}
			return b
		})
	})
}

// embyStillOverlay is the still a viewer opened, over the whole page: it is
// drawn by the view rather than by the row it came from, or the scroll would
// cut it to the row's height.
func (a *app) embyStillOverlay(c *ui.Context) {
	e := a.emby
	if e == nil || e.stillOpen < 0 || e.stillOpen >= len(e.stillList) {
		return
	}
	a.embyStillLightbox(c, e.stillList)
}

// embyStillLightbox shows one still whole, as a page of its own over the film.
func (a *app) embyStillLightbox(c *ui.Context, stills []meta.TMDBImage) {
	e := a.emby
	i := e.stillOpen
	winW, winH := a.roomSize(c)
	over := ui.Box(c.Key("emby-still-box")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		Background(ui.RGBA(0, 0, 0, 0.86)).ZIndex(60)
	over.Children(func() {
		hit := ui.ButtonBase(c.Key("emby-still-hit")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
			FocusRing(false).Label(tl("关闭"))
		hit.Children(func() {
			if bmp := e.img.getSized(stills[i].URL, 1600); bmp != nil {
				w, h := bmp.Size()
				ratio := float32(w) / float32(max(1, h))
				width := min(winW*0.86, winH*0.86*ratio)
				ui.Image(c, bmp).Width(width).AspectRatio(ratio).Fit(ui.Contain).PassThrough()
			}
		})
		if hit.Clicked() {
			e.stillOpen = -1
		}
		ui.Row(c.Key("emby-still-nav")).Absolute().Left(0).Right(0).Bottom(18).Gap(10).
			Justify(ui.Center).Children(func() {
			if a.embyTextAction(c, "emby-still-prev", "上一张") {
				e.stillOpen = (i - 1 + len(stills)) % len(stills)
			}
			ui.Text(c, fmt.Sprintf("%d / %d", i+1, len(stills))).FontSize(appleCaption).
				TextColor(ui.RGBA(255, 255, 255, 0.7))
			if a.embyTextAction(c, "emby-still-next", "下一张") {
				e.stillOpen = (i + 1) % len(stills)
			}
		})
	})
}

// embyEnsureStills fetches a film's stills once.
func (a *app) embyEnsureStills(m *embyMatch) {
	e := a.emby
	if e == nil || e.mt == nil || m == nil {
		return
	}
	key := fmt.Sprint(m.TMDB)
	if e.galleryBusy[key] {
		return
	}
	if _, ok := e.gallery[key]; ok {
		return
	}
	e.galleryBusy[key] = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		imgs, err := e.mt.TMDBGallery(ctx, m.kind(), m.TMDB)
		a.post(func() {
			delete(e.galleryBusy, key)
			if err != nil {
				e.gallery[key] = nil
				return
			}
			e.gallery[key] = imgs
		})
	}()
}

// embyMatchSheet is where a wrong match is set right: a field for the name,
// and what TMDB answered, each a press.
func (a *app) embyMatchSheet(c *ui.Context, it emby.Item) {
	e := a.emby
	ui.Column(c.Key("emby-match-sheet")).Gap(10).Padding(14, 14, 14, 14).Radius(appleRPanel).
		Background(pal.raised).Border(1, pal.hairline).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, tl("匹配到 TMDB")).FontSize(appleHeadline).FontWeight(700).TextColor(pal.strong)
				ui.Text(c, tl("选错了就搜片名重新指定，绑定后不会被自动识别覆盖。")).
					FontSize(appleCaption).TextColor(pal.faint).MaxLines(2)
			})
			if a.embyTextAction(c, "emby-match-close", "关闭") {
				e.matchOpen = false
			}
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			in := a.embyFieldEl(c, "emby-match-q", &e.matchQuery, &e.matchBox, "片名，可带年份")
			goBtn := a.embyTextAction(c, "emby-match-go", "搜索")
			if goBtn || (in.Submitted() && !in.Composing()) {
				a.embyMatchSearch()
			}
			if e.matchSearching {
				ui.Text(c, tl("搜索中…")).FontSize(appleCaption).TextColor(pal.faint)
				c.After(300 * time.Millisecond)
			}
		})
		if e.matchSearchErr != "" {
			ui.Text(c, tl(e.matchSearchErr)).FontSize(appleCaption).TextColor(pal.accent)
		}
		if len(e.matchResults) == 0 && !e.matchSearching {
			ui.Text(c, tl("没有结果")).FontSize(appleCaption).TextColor(pal.faint)
			return
		}
		for i, w := range e.matchResults {
			a.embyMatchChoice(c, it, i, w)
		}
	})
}

// embyMatchChoice is one film TMDB offered.
func (a *app) embyMatchChoice(c *ui.Context, it emby.Item, i int, w meta.Work) {
	e := a.emby
	row := ui.ButtonBase(c.Key(fmt.Sprintf("emby-match-pick:%d:%d", i, w.TMDB))).
		Row().Gap(12).AlignItems(ui.Center).Padding(8, 8, 8, 8).Radius(appleR).
		Label(tl(w.Title))
	row.Children(func() {
		art := ui.Box(c).Width(40).Height(60).Radius(6).Clip().Background(pal.well)
		art.Children(func() {
			if w.Poster != "" {
				if bmp := e.img.getSized(w.Poster, 120); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				}
			}
		})
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, tl(w.Title)).FontSize(appleBody).FontWeight(600).TextColor(pal.text).SingleLine()
			sub := []string{}
			if w.Year > 0 {
				sub = append(sub, fmt.Sprint(w.Year))
			}
			if w.Kind == meta.KindSeries {
				sub = append(sub, "剧集")
			} else {
				sub = append(sub, "电影")
			}
			if w.Rating > 0 {
				sub = append(sub, fmt.Sprintf("%.1f", w.Rating))
			}
			if w.OriginalTitle != "" && w.OriginalTitle != w.Title {
				sub = append(sub, w.OriginalTitle)
			}
			ui.Text(c, tl(strings.Join(sub, " · "))).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
		})
	})
	if row.Clicked() {
		a.embyPickMatch(it, w)
	}
}

// embyPickMatch binds the film the viewer picked, fetching its full entry
// first so the page has its title art, not just its name.
func (a *app) embyPickMatch(it emby.Item, w meta.Work) {
	e := a.emby
	if e == nil || e.mt == nil {
		return
	}
	e.matchOpen = false
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		full, err := e.mt.TMDBWork(ctx, w.Kind, w.TMDB)
		if err != nil || full == nil {
			full = &w
		}
		a.post(func() {
			a.embyBindMatch(it, full)
			// The page draws from the match now, so its stills are new too.
			delete(e.gallery, fmt.Sprint(full.TMDB))
		})
	}()
}

// embyMatchSearch asks TMDB for what the field says.
func (a *app) embyMatchSearch() {
	e := a.emby
	if e == nil || e.mt == nil || !e.mt.TMDBReady() {
		return
	}
	q := strings.TrimSpace(e.matchQuery)
	if q == "" {
		q = "a"
	}
	e.matchSearching, e.matchSearchErr = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		list, err := e.mt.TMDBSearch(ctx, q)
		a.post(func() {
			e.matchSearching = false
			if err != nil {
				e.matchSearchErr = err.Error()
				e.matchResults = nil
				return
			}
			if len(list) > 12 {
				list = list[:12]
			}
			e.matchResults = list
		})
	}()
}
