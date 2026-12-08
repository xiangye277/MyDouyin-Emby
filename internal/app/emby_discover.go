package app

import (
	"context"
	"strconv"
	"strings"
	"time"

	"douyin/internal/emby"
	"douyin/internal/rex"
	"github.com/egoist/mygo/ui"
)

// embyDiscoverShelf is one module of 发现: what it last gave, whether it is
// loading, what it broke on, and the parameter it was asked with.
type embyDiscoverShelf struct {
	items   []rex.Item
	param   string
	loading bool
	loaded  bool
	err     string
	gen     int
}

// embyRexHit is what the library holds for a Rex title, looked up when its
// sheet opens: the same film where the server has it, nothing where it does
// not, and the search it fell back to otherwise.
type embyRexHit struct {
	busy bool
	item *emby.Item
	done bool
}

// embyDiscover is 发现: the Rex modules, the week they schedule, what the
// library holds of theirs, and the sheet a title opens.
type embyDiscover struct {
	shelves map[string]*embyDiscoverShelf
	loaded  bool
	open    string // the module whose whole list is open, "" for none

	week        []rex.DaySchedule
	weekLoading bool
	weekGen     int
	day         string // the weekday 每日播出 shows; "" for today

	hits   map[string]*embyRexHit
	hitGen int

	// lib are 发现's own shelves, read from this library rather than from the
	// anime feeds: a page that only ever showed anime was a page of one shelf.
	lib map[string]*embyLibShelf
}

// embyLibShelf is one shelf read from the library, with its own loading state.
type embyLibShelf struct {
	items   []emby.Item
	loading bool
	loaded  bool
	err     string
	gen     int
}

// embyLibShelves are the shelves 发现 draws before the feeds: the library's own
// films and series, which is what a viewer of this server is looking for.
type embyLibShelfSpec struct {
	ID, Title, Subtitle string
	Query               emby.ItemsQuery
}

func embyLibShelves() []embyLibShelfSpec {
	types := []string{"Movie", "Series"}
	return []embyLibShelfSpec{
		{ID: "lib-latest", Title: "最新添加", Subtitle: "库里刚到的新片与新剧",
			Query: emby.ItemsQuery{Recursive: true, IncludeTypes: types, SortBy: "DateCreated",
				SortOrder: "Descending", Limit: 20}},
		{ID: "lib-top", Title: "高分佳作", Subtitle: "库里评分最高的",
			Query: emby.ItemsQuery{Recursive: true, IncludeTypes: types, SortBy: "CommunityRating",
				SortOrder: "Descending", Limit: 20}},
		{ID: "lib-watched", Title: "看得最多", Subtitle: "这台服务器上放得最多的",
			Query: emby.ItemsQuery{Recursive: true, IncludeTypes: types, SortBy: "PlayCount",
				SortOrder: "Descending", Limit: 20}},
		{ID: "lib-series", Title: "剧集", Subtitle: "库里的连续剧",
			Query: emby.ItemsQuery{Recursive: true, IncludeTypes: []string{"Series"},
				SortBy: "DateCreated", SortOrder: "Descending", Limit: 20}},
	}
}

// embyLibShelfOf is the state of shelf id.
func (e *embyApp) embyLibShelfOf(id string) *embyLibShelf {
	if e.disc.lib == nil {
		e.disc.lib = map[string]*embyLibShelf{}
	}
	s := e.disc.lib[id]
	if s == nil {
		s = &embyLibShelf{}
		e.disc.lib[id] = s
	}
	return s
}

// embyLoadDiscoverLibs reads every shelf that has nothing yet, each on its own.
func (a *app) embyLoadDiscoverLibs() {
	e := a.emby
	if e == nil || e.svc == nil || !e.signedIn() {
		return
	}
	for _, spec := range embyLibShelves() {
		s := e.embyLibShelfOf(spec.ID)
		if s.loaded || s.loading {
			continue
		}
		s.gen++
		gen, q := s.gen, spec.Query
		s.loading = true
		svc := e.svc
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			page, err := svc.Items(ctx, q)
			a.post(func() {
				if s.gen != gen {
					return
				}
				s.loading, s.loaded = false, true
				if err != nil {
					s.err = a.embyErrorText(err)
					return
				}
				s.items = page.Items
			})
		}()
	}
}

// embyDiscoverHero are the pictures the page opens with: the library's newest,
// and — while that is still coming — the feeds'.
func (a *app) embyDiscoverHero(c *ui.Context, e *embyApp) []embySlide {
	if s := e.embyLibShelfOf("lib-latest"); s != nil && len(s.items) > 0 {
		return a.embySlidesFromItems(s.items)
	}
	return a.embySlidesFromFeed(e)
}

// embyDiscoverLibShelf draws one shelf of the library's own.
func (a *app) embyDiscoverLibShelf(c *ui.Context, spec embyLibShelfSpec) {
	e := a.emby
	s := e.embyLibShelfOf(spec.ID)
	ui.Column(c.Key("emby-disc-lib:" + spec.ID)).Gap(12).Children(func() {
		a.appleSectionHead(c, "lib:"+spec.ID, spec.Title, spec.Subtitle, nil)
		switch {
		case !s.loaded && len(s.items) == 0:
			ui.Row(c.Key("emby-disc-lib-wait:" + spec.ID)).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconRefresh).Size(15, 15).TextColor(pal.faint)
				ui.Text(c, tl("载入中…")).FontSize(appleBody).TextColor(pal.faint)
			})
			c.After(400 * time.Millisecond)
		case s.err != "":
			a.embyErrorCard(c, "disc-lib:"+spec.ID, s.err, func() {
				s.loaded, s.err = false, ""
				a.embyLoadDiscoverLibs()
			})
		case len(s.items) == 0:
			ui.Text(c, tl("库里还没有这一类的片子")).FontSize(appleBody).TextColor(pal.faint)
		default:
			items := s.items
			a.embyDragRow(c, "emby-disc-lib-row:"+spec.ID, embyPosterGap, 152, 152*1.5+74, len(items), func(i int, row *embyRow) ui.Element {
				it := items[i]
				return a.embyPosterCardIn(c, "emby-disc-lib:"+spec.ID+":"+it.ID, it, 152, row)
			})
		}
	})
}

// rexCli is the module reader, made once.
func (a *app) rexCli() *rex.Client {
	if a.rexC == nil {
		a.rexC = rex.New(rex.Config{})
	}
	return a.rexC
}

// embyDay is the weekday 每日播出 shows: the one picked, or this computer's.
func (e *embyApp) embyDay() string {
	if e.disc.day != "" {
		return e.disc.day
	}
	return rex.Today()
}

// embyDiscoverShelfOf is the state of module id.
func (e *embyApp) embyDiscoverShelfOf(id string) *embyDiscoverShelf {
	if e.disc.shelves == nil {
		e.disc.shelves = map[string]*embyDiscoverShelf{}
	}
	s := e.disc.shelves[id]
	if s == nil {
		s = &embyDiscoverShelf{}
		e.disc.shelves[id] = s
	}
	return s
}

// embyLoadDiscover loads the week and every module that has nothing yet, each
// on its own: a module whose feed is down leaves its shelf empty, not the page.
func (a *app) embyLoadDiscover() {
	e := a.ensureEmby()
	if e == nil || !e.signedIn() {
		return
	}
	a.embyLoadWeek()
	for _, m := range rex.Modules() {
		s := e.embyDiscoverShelfOf(m.ID)
		if s.loaded || s.loading {
			continue
		}
		param := ""
		if m.Param != nil && len(m.Param.Options) > 0 {
			param = m.Param.Options[0].Value
		}
		if m.ID == "daily" {
			param = e.embyDay()
		}
		a.embyLoadDiscoverModule(m, param)
	}
	e.disc.loaded = true
}

// embyLoadWeek reads the whole schedule once, for the strip and its counts.
func (a *app) embyLoadWeek() {
	e := a.ensureEmby()
	if e == nil || e.disc.weekLoading {
		return
	}
	if len(e.disc.week) > 0 {
		return
	}
	e.disc.weekGen++
	gen := e.disc.weekGen
	e.disc.weekLoading = true
	cli := a.rexCli()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		week, err := cli.Week(ctx)
		a.post(func() {
			if e.disc.weekGen != gen {
				return
			}
			e.disc.weekLoading = false
			if err == nil {
				e.disc.week = week
			}
		})
	}()
}

// embyLoadDiscoverModule loads one module with param, replacing what it had.
func (a *app) embyLoadDiscoverModule(m rex.Module, param string) {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	s := e.embyDiscoverShelfOf(m.ID)
	s.gen++
	gen := s.gen
	s.loading, s.err, s.param = true, "", param
	cli := a.rexCli()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		items, err := cli.Load(ctx, m, param)
		a.post(func() {
			if s.gen != gen {
				return
			}
			s.loading, s.loaded = false, true
			if err != nil {
				s.err = err.Error()
				return
			}
			s.items = items
		})
	}()
}

// embyPickDay shows another day of the schedule, counting it from the week it
// has rather than asking again.
func (a *app) embyPickDay(e *embyApp, day string) {
	e.disc.day = day
	for _, m := range rex.Modules() {
		if m.ID != "daily" {
			continue
		}
		s := e.embyDiscoverShelfOf("daily")
		if len(e.disc.week) > 0 {
			for _, d := range e.disc.week {
				if d.Day == day {
					s.items, s.loaded, s.loading, s.err, s.param = d.Items, true, false, "", day
					return
				}
			}
		}
		a.embyLoadDiscoverModule(m, day)
		return
	}
}

// embyFindRex searches the feeds' own catalog — every title the modules list.
func (a *app) embyRefreshDiscover() {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	a.rexCli().Forget()
	e.disc.shelves = nil
	e.disc.week = nil
	e.disc.loaded, e.disc.weekLoading = false, false
	e.disc.hits = nil
	a.embyLoadDiscover()
	if e.rexTerm != "" {
		a.embySearchFeeds(e.rexTerm)
	}
}

// embyLookupRex asks the server for the title, once, and keeps the answer: the
// title page's way in, and the card's 在库 mark, read it.
func (a *app) embyLookupRex(it rex.Item) {
	e := a.ensureEmby()
	if e == nil || it.Title == "" {
		return
	}
	if e.disc.hits == nil {
		e.disc.hits = map[string]*embyRexHit{}
	}
	if hit := e.disc.hits[it.Title]; hit != nil && (hit.busy || hit.done) {
		return
	}
	e.disc.hits[it.Title] = &embyRexHit{busy: true}
	svc, gen := e.svc, e.setup.infoGen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), embyRequestTimeout)
		defer cancel()
		res, err := svc.Items(ctx, emby.ItemsQuery{
			Recursive:    true,
			SearchTerm:   it.Title,
			IncludeTypes: []string{"Movie", "Series"},
			Limit:        10,
			SortBy:       "SortName",
			SortOrder:    "Ascending",
		})
		a.post(func() {
			if e.setup.infoGen != gen || e.disc.hits[it.Title] == nil {
				return
			}
			hit := &embyRexHit{done: true}
			if err == nil {
				var best *emby.Item
				for i := range res.Items {
					if embySameTitle(res.Items[i].Name, it.Title) {
						best = &res.Items[i]
						break
					}
				}
				if best == nil && len(res.Items) == 1 {
					best = &res.Items[0]
				}
				hit.item = best
			}
			e.disc.hits[it.Title] = hit
		})
	}()
}

// embyPlayRexItem takes a title to where it plays: the library's own copy, or
// the library's search for it, so that the page never pretends a title can be
// played when this server has no copy.
func (a *app) embyPlayRexItem(it rex.Item) {
	e := a.ensureEmby()
	if e == nil || it.Title == "" {
		return
	}
	if e.disc.hits != nil {
		if hit := e.disc.hits[it.Title]; hit != nil && hit.done {
			if hit.item != nil {
				a.embyOpenDetail(*hit.item)
				return
			}
			a.toast = "库里没有《" + it.Title + "》，已按名字搜索"
			a.embySearch(it.Title)
			return
		}
	}
	a.embyLookupRexThenPlay(it)
}

// embyLookupRexThenPlay looks the title up and takes the answer straight on.
func (a *app) embyLookupRexThenPlay(it rex.Item) {
	e := a.ensureEmby()
	if e == nil {
		return
	}
	svc, gen := e.svc, e.setup.infoGen
	title := it.Title
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), embyRequestTimeout)
		defer cancel()
		res, err := svc.Items(ctx, emby.ItemsQuery{
			Recursive:    true,
			SearchTerm:   title,
			IncludeTypes: []string{"Movie", "Series"},
			Limit:        10,
			SortBy:       "SortName",
			SortOrder:    "Ascending",
		})
		a.post(func() {
			if e.setup.infoGen != gen {
				return
			}
			if err == nil {
				for i := range res.Items {
					if embySameTitle(res.Items[i].Name, title) {
						a.embyOpenDetail(res.Items[i])
						return
					}
				}
				if len(res.Items) == 1 {
					a.embyOpenDetail(res.Items[0])
					return
				}
			}
			a.toast = "库里没有《" + title + "》，已按名字搜索"
			a.embySearch(title)
		})
	}()
}

// embyDiscoverView is 发现: a large title, the week's strip, the modules' own
// search, and a shelf a module — all of them dragged by the pointer.
func (a *app) embyDiscoverView(c *ui.Context) {
	e := a.emby
	a.embyLoadDiscover()
	a.embyLoadDiscoverLibs()
	winW, _ := a.roomSize(c)
	inset := embyPageInset(winW)
	ui.Column(c.Key("emby-disc-page")).Grow(1).MinHeight(0).Children(func() {
		// The page's head is a picture of this library, not of the feeds: 发现
		// is a page about what can be watched here.
		a.embyHeroView(c, e, "disc", a.embyDiscoverHero(c, e), embyHeroOpts{
			Height: embyHomeHeroH(winW), Bleed: true, Words: true,
		})
		ui.Scroll(c.Key("emby-discover")).Grow(1).MinHeight(0).Padding(12, inset+barGutter, 40, inset).Gap(appleSpaceLn).Children(func() {
			ui.Row(c.Key("emby-disc-head")).AlignItems(ui.End).Gap(12).Children(func() {
				ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, tl("发现")).FontSize(appleHeadline).FontWeight(700).TextColor(pal.strong).SingleLine()
					ui.Text(c, tl("你的库，与订阅里的新番")).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
				})
				a.rrRefreshBtn(c, "emby-disc-refresh", e.disc.weekLoading, func() { a.embyRefreshDiscover() })
			})
			// The library first: a viewer of this server came for what it has.
			for _, spec := range embyLibShelves() {
				a.embyDiscoverLibShelf(c, spec)
			}
			// Then the anime feeds, under a head of their own, because that is
			// what they are: Rex's 新番 subscription, not the whole catalogue.
			ui.Column(c.Key("emby-disc-anime")).Gap(appleSpaceLn).Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, tl("动漫订阅")).FontSize(appleTitle - 2).FontWeight(700).TextColor(pal.strong).SingleLine()
					ui.Text(c, tl("来自 Rex 的新番公开订阅，按周更新")).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
				})
				a.embyWeekStrip(c, e)
				for _, m := range rex.Modules() {
					a.embyDiscoverShelf(c, e, m)
				}
			})
			ui.Text(c, tl("模块数据来自 Rex 的公开订阅；海报为 TMDB 图片。播放由你的 Emby 服务器提供。")).
				FontSize(appleCaption).TextColor(pal.faint).MaxLines(2)
		})
	})
}

// embyFeedSearch is what the feeds hold by the term the library was asked for:
// the same name may be a film the server has not got, and the modules are the
// only place that knows of it. It sits over the library's own results, so one
// search answers both.
func (a *app) embyFeedSearch(c *ui.Context, e *embyApp) {
	if e.rexTerm == "" {
		return
	}
	winW, _ := a.roomSize(c)
	inset := embyPageInset(winW)
	items := e.rexFind
	ui.Column(c.Key("emby-feed-search")).Padding(4, inset+barGutter, 8, inset).Gap(10).Children(func() {
		ui.Row(c.Key("emby-feed-search-head")).AlignItems(ui.End).Gap(10).Children(func() {
			ui.Column(c).Gap(1).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, tl("订阅里")).FontSize(appleHeadline).FontWeight(700).TextColor(pal.strong).SingleLine()
				sub := "正在翻订阅…"
				switch {
				case e.rexFinding:
				case e.rexErr != "":
					sub = e.rexErr
				case len(items) == 0:
					sub = "订阅里没有这个名字"
				default:
					sub = "在订阅里找到 " + strconv.Itoa(len(items)) + " 部"
				}
				ui.Text(c, tl(sub)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
			})
		})
		switch {
		case len(items) > 0:
			a.embyDragRow(c, "emby-feed-find-row", 16, 148, 148*1.5+74, len(items), func(i int, row *embyRow) ui.Element {
				it := items[i]
				return a.rexPosterCardIn(c, "feed-find:"+strconv.Itoa(i)+":"+strconv.Itoa(it.ID), a.rexCli(), it, 148, row, func() {
					a.embyOpenRexDetail(it)
				})
			})
		case e.rexFinding:
			ui.Text(c, tl("正在翻订阅…")).FontSize(appleBody).TextColor(pal.faint)
		}
	})
}

func (a *app) embyWeekStrip(c *ui.Context, e *embyApp) {
	labels := make([]string, len(rex.Days))
	today := rex.Today()
	cur := 0
	shown := e.embyDay()
	for i, day := range rex.Days {
		short := strings.TrimPrefix(day, "星期")
		name := short
		if day == today {
			name = "今"
		}
		if n, ok := embyWeekCount(e, day); ok {
			labels[i] = name + " " + strconv.Itoa(n)
		} else {
			labels[i] = name
		}
		if day == shown {
			cur = i
		}
	}
	ui.Row(c.Key("emby-week")).Gap(12).AlignItems(ui.Center).Children(func() {
		a.appleSegmented(c, "emby-week-day", labels, cur, func(i int) {
			a.embyPickDay(e, rex.Days[i])
		})
		if e.disc.weekLoading {
			ui.Text(c, tl("正在读这一周…")).FontSize(appleCaption).TextColor(pal.faint)
		} else if len(e.disc.week) > 0 {
			ui.Text(c, tl("本周共 "+strconv.Itoa(embyWeekTotal(e))+" 部")).FontSize(appleCaption).TextColor(pal.faint)
		}
	})
}

// embyWeekCount is how many air on day, once the week is read.
func embyWeekCount(e *embyApp, day string) (int, bool) {
	for _, d := range e.disc.week {
		if d.Day == day {
			return len(d.Items), true
		}
	}
	return 0, false
}

func embyWeekTotal(e *embyApp) int {
	n := 0
	for _, d := range e.disc.week {
		n += len(d.Items)
	}
	return n
}

// embyDiscoverShelf is one module: its head, its control where it has one,
// and its posters in a row the pointer drags.
func (a *app) embyDiscoverShelf(c *ui.Context, e *embyApp, m rex.Module) {
	s := e.embyDiscoverShelfOf(m.ID)
	cur := 0
	if m.Param != nil {
		for i, o := range m.Param.Options {
			if o.Value == s.param {
				cur = i
			}
		}
	}
	ui.Column(c.Key("emby-disc-shelf:" + m.ID)).Gap(12).Children(func() {
		ui.Row(c.Key("emby-disc-head:" + m.ID)).AlignItems(ui.End).Gap(12).Children(func() {
			ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, tl(m.Title)).FontSize(appleTitle - 3).FontWeight(700).TextColor(pal.strong).SingleLine()
				if m.Subtitle != "" {
					ui.Text(c, tl(m.Subtitle)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
				}
			})
			if m.Param != nil && m.ID != "daily" { // 每日播出 follows the week strip
				labels := make([]string, len(m.Param.Options))
				for i, o := range m.Param.Options {
					labels[i] = o.Title
				}
				a.appleSegmented(c, "emby-disc-param:"+m.ID, labels, cur, func(i int) {
					a.embyLoadDiscoverModule(m, m.Param.Options[i].Value)
				})
			}
			if len(s.items) > 12 {
				if a.embyTextAction(c, "emby-disc-more:"+m.ID, "查看全部") {
					if e.disc.open == m.ID {
						e.disc.open = ""
					} else {
						e.disc.open = m.ID
					}
				}
			}
		})
		switch {
		case s.loading && len(s.items) == 0:
			ui.Row(c.Key("emby-disc-loading:" + m.ID)).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconRefresh).Size(15, 15).TextColor(pal.faint)
				ui.Text(c, tl("载入中…")).FontSize(appleBody).TextColor(pal.faint)
			})
		case s.err != "":
			a.embyErrorCard(c, "disc:"+m.ID, s.err, func() { a.embyLoadDiscoverModule(m, s.param) })
		case s.loaded && len(s.items) == 0:
			ui.Text(c, tl("这个模块今天没有内容")).FontSize(appleBody).TextColor(pal.faint)
		default:
			a.embyDiscoverRow(c, e, m, s)
		}
	})
}

// embyDiscoverRow is a module's posters, dragged sideways.
func (a *app) embyDiscoverRow(c *ui.Context, e *embyApp, m rex.Module, s *embyDiscoverShelf) {
	items := s.items
	limit := 12
	if e.disc.open == m.ID {
		limit = 60
	}
	if len(items) > limit {
		items = items[:limit]
	}
	a.embyDragRow(c, "emby-disc-row:"+m.ID, 16, 148, 148*1.5+74, len(items), func(i int, row *embyRow) ui.Element {
		it := items[i]
		return a.rexPosterCardIn(c, "emby-disc:"+m.ID+":"+strconv.Itoa(i)+":"+strconv.Itoa(it.ID), a.rexCli(), it, 148, row, func() {
			a.embyOpenRexDetail(it)
		})
	})
}

// embyRexSheet is a title's page: the wide picture, what the feed knows of it,
// and the two ways on — play it here, or find it in the library.
func (a *app) embyFact(c *ui.Context, text string, strong bool) {
	ui.Box(c).Height(22).PaddingX(9).Radius(11).Center().
		Background(onOff(strong, pal.accent.Alpha(0.16), pal.pillBg)).Children(func() {
		ui.Text(c, tl(text)).FontSize(appleCaption).FontWeight(onOff(strong, 700, 500)).
			TextColor(onOff(strong, pal.accent, pal.muted)).SingleLine()
	})
}

// embySameTitle is whether the library's name and the module's are the same
// film: the same words once punctuation, spacing and a year suffix are gone.
func embySameTitle(a, b string) bool {
	norm := func(s string) string {
		var out []rune
		for _, r := range strings.ToLower(s) {
			switch r {
			case ' ', '\t', '·', '・', ':', '：', '-', '—', '_', '《', '》', '(', ')', '（', '）', '[', ']', '【', '】', '.', ',', '!', '?', '！', '？', '\'', '"':
				continue
			}
			out = append(out, r)
		}
		return string(out)
	}
	na, nb := norm(a), norm(b)
	if na == nb {
		return true
	}
	for _, y := range []string{"19", "20"} {
		if strings.HasPrefix(nb, na) && strings.HasPrefix(strings.TrimPrefix(nb, na), y) {
			return true
		}
		if strings.HasPrefix(na, nb) && strings.HasPrefix(strings.TrimPrefix(na, nb), y) {
			return true
		}
	}
	return false
}
