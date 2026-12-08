package app

// 首页 is a document, as Rex's is: a list of sections, each a list of blocks,
// each block a layout over a source. The page draws the document, and the
// editor changes it — the same six blocks answer for every source, so adding a
// row is editing the document rather than writing code.

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/emby"
	"douyin/internal/rex"
)

// embyWidgetKind is how a block draws what it has.
type embyWidgetKind string

const (
	// embyWidgetBanner is the focus banner: one film at a time, its art
	// behind its name, turning on its own.
	embyWidgetBanner embyWidgetKind = "banner"
	// embyWidgetShelf is a row of posters, dragged sideways.
	embyWidgetShelf embyWidgetKind = "shelf"
	// embyWidgetList is a row of wide cards with a name and a line under it.
	embyWidgetList embyWidgetKind = "list"
	// embyWidgetWall is two rows of posters, a still frame of a library.
	embyWidgetWall embyWidgetKind = "wall"
	// embyWidgetRank is a numbered list, the way a chart is read.
	embyWidgetRank embyWidgetKind = "rank"
	// embyWidgetProgress is a full-width row of what was left unfinished,
	// each with how far it got.
	embyWidgetProgress embyWidgetKind = "progress"
)

// embyWidgetKinds are the layouts the editor offers, in order.
var embyWidgetKinds = []embyWidgetKind{
	embyWidgetShelf, embyWidgetBanner, embyWidgetList, embyWidgetWall, embyWidgetRank, embyWidgetProgress,
}

func (k embyWidgetKind) label() string {
	switch k {
	case embyWidgetBanner:
		return "焦点横幅"
	case embyWidgetList:
		return "列表预览"
	case embyWidgetWall:
		return "海报墙"
	case embyWidgetRank:
		return "排行榜"
	case embyWidgetProgress:
		return "观看进度"
	}
	return "海报行"
}

// embyWidget is one block: a layout, a source, and what it says above itself.
type embyWidget struct {
	Kind   embyWidgetKind `json:"kind"`
	Source string         `json:"source"`
	Title  string         `json:"title,omitempty"`
	// Limit bounds the items drawn; 0 for the block's own number.
	Limit int `json:"limit,omitempty"`
}

// embyBoardSection is a titled group of blocks.
type embyBoardSection struct {
	Title   string       `json:"title,omitempty"`
	Widgets []embyWidget `json:"widgets"`
}

// embyBoard is the document 首页 draws.
type embyBoard struct {
	Sections []embyBoardSection `json:"sections"`
}

// embyDefaultBoard is what a viewer sees before they change anything: the
// films in hand first, then what the server added, then the collection.
func embyDefaultBoard() embyBoard {
	return embyBoard{Sections: []embyBoardSection{
		{Widgets: []embyWidget{
			{Kind: embyWidgetBanner, Source: "banner"},
			{Kind: embyWidgetProgress, Source: "resume", Title: "继续观看"},
			{Kind: embyWidgetShelf, Source: "nextup", Title: "接下来"},
		}},
		{Title: "最新", Widgets: []embyWidget{
			{Kind: embyWidgetShelf, Source: "latest", Title: "最新添加"},
			{Kind: embyWidgetShelf, Source: "favorites", Title: "我的收藏"},
		}},
	}}
}

// embyBoardParse reads the document the settings keep, falling back to the
// default one when it is empty or broken.
func embyBoardParse(saved string) embyBoard {
	if strings.TrimSpace(saved) == "" {
		return embyDefaultBoard()
	}
	var b embyBoard
	if err := json.Unmarshal([]byte(saved), &b); err != nil {
		return embyDefaultBoard()
	}
	// A document whose groups the viewer deleted stays deleted: only one that
	// never parsed, or was never written, gets the default one.
	if b.Sections == nil {
		return embyDefaultBoard()
	}
	// A block whose layout this build does not know is dropped rather than
	// drawn as nothing.
	for i := range b.Sections {
		kept := b.Sections[i].Widgets[:0]
		for _, w := range b.Sections[i].Widgets {
			if w.Kind.known() && w.Source != "" {
				kept = append(kept, w)
			}
		}
		b.Sections[i].Widgets = kept
	}
	return b
}

func (k embyWidgetKind) known() bool {
	for _, have := range embyWidgetKinds {
		if have == k {
			return true
		}
	}
	return false
}

// embyBoardJSON is the document as the settings store it.
func embyBoardJSON(b embyBoard) string {
	data, err := json.Marshal(b)
	if err != nil {
		return ""
	}
	return string(data)
}

// embySourceLabel names a source as the editor shows it.
func embySourceLabel(e *embyApp, src string) string {
	switch src {
	case "banner":
		return "焦点影片"
	case "resume":
		return "继续观看"
	case "nextup":
		return "接下来"
	case "latest":
		return "最新添加"
	case "favorites":
		return "我的收藏"
	}
	if id, ok := strings.CutPrefix(src, "library:"); ok {
		for _, v := range e.libs {
			if v.ID == id {
				return v.Name
			}
		}
		return "媒体库"
	}
	if key, ok := strings.CutPrefix(src, "rex:"); ok {
		if m, ok := embyRexModule(key); ok {
			return m.Title
		}
		return "发现"
	}
	return src
}

// embySources are the sources the editor offers: what the home already loads,
// the libraries, and the modules 发现 knows.
func embySources(e *embyApp) []string {
	out := []string{"banner", "resume", "nextup", "latest", "favorites"}
	for _, v := range e.libs {
		if v.ID != "" {
			out = append(out, "library:"+v.ID)
		}
	}
	for _, m := range rex.Modules() {
		out = append(out, "rex:"+m.ID)
	}
	return out
}

// embyBoardView draws the document.
// embyHomeHeroH is the front page's picture: the window's own, so a wide screen
// shows the backdrop's wide part rather than a card of it.
func embyHomeHeroH(winW float32) float32 {
	return min(480, max(240, winW*0.38))
}

// embyFirstBanner is the first banner block of the board, with the place it
// holds: the front page draws it as the page's head, above everything, and the
// rest of the board follows under it.
func embyFirstBanner(b embyBoard) (si, wi int, w embyWidget, ok bool) {
	for i, sec := range b.Sections {
		for j, x := range sec.Widgets {
			if x.Kind == embyWidgetBanner {
				return i, j, x, true
			}
		}
	}
	return 0, 0, embyWidget{}, false
}

func (a *app) embyBoardView(c *ui.Context) {
	e := a.emby
	winW, _ := a.roomSize(c)
	inset := embyPageInset(winW)
	b := e.board
	heroSi, heroWi, heroW, hasHero := embyFirstBanner(b)
	ui.Column(c.Key("emby-home-page")).Grow(1).MinHeight(0).Children(func() {
		// The picture is the page's head: flush to the window's top and
		// sides, so the backdrop shows the width it was drawn at.
		if hasHero {
			a.embyHeroView(c, e, "home", a.embyBannerSlides(c, heroW), embyHeroOpts{
				Height: embyHomeHeroH(winW), Bleed: true,
			})
		}
		ui.Scroll(c.Key("emby-home")).Grow(1).MinHeight(0).Padding(12, inset+barGutter, 40, inset).Gap(appleSpaceLn).Children(func() {
			// The head carries 编辑, which is the only way into the board's
			// controls: without it a viewer cannot add, change or remove a row.
			a.embyHomeHead(c, e)
			if e.boardOpen {
				a.embyBoardEditor(c)
			}
			if e.home.loading && !e.home.loaded {
				ui.Text(c, tl("载入中…")).FontSize(appleBody).TextColor(pal.faint)
			}
			if e.home.err != "" {
				a.embyErrorCard(c, "home", e.home.err, func() { a.embyLoadHome() })
			}
			for si, sec := range b.Sections {
				if len(sec.Widgets) == 0 {
					continue
				}
				ui.Column(c.Key(fmt.Sprintf("emby-board-sec:%d", si))).Gap(appleSpaceLn).Children(func() {
					if sec.Title != "" {
						ui.Text(c, tl(sec.Title)).FontSize(appleTitle - 2).FontWeight(700).
							TextColor(pal.strong).SingleLine()
					}
					for wi, w := range sec.Widgets {
						if hasHero && si == heroSi && wi == heroWi {
							continue
						}
						a.embyWidgetView(c, si, wi, w)
					}
				})
			}
			if len(b.Sections) == 0 {
				ui.Text(c, tl("首页是空的，点右上角的「编辑」加一块")).FontSize(appleBody).TextColor(pal.faint)
			}
			a.embyLibraryChips(c)
		})
	})
}

// embyBannerSlides is what a banner block shows: the newest of the library, or
// the titles of the shelf it names.
func (a *app) embyBannerSlides(c *ui.Context, w embyWidget) []embySlide {
	e := a.emby
	if w.Source == "banner" {
		return a.embySlidesFromHome(e)
	}
	items := a.embyWidgetItems(c, w)
	if len(items) == 0 {
		return nil
	}
	return a.embySlidesFromItems(items)
}

// embyWidgetView draws one block.
func (a *app) embyWidgetView(c *ui.Context, si, wi int, w embyWidget) {
	e := a.emby
	key := fmt.Sprintf("emby-w:%d:%d", si, wi)
	if w.Kind == embyWidgetBanner {
		// A banner below the head is still a picture with a name on it: the
		// front page says nothing else over one.
		a.embyHeroView(c, e, key, a.embyBannerSlides(c, w), embyHeroOpts{})
		return
	}
	if key, ok := strings.CutPrefix(w.Source, "rex:"); ok {
		if m, found := embyRexModule(key); found {
			s := e.embyDiscoverShelfOf(m.ID)
			if !s.loaded && !s.loading {
				param := ""
				if m.Param != nil && len(m.Param.Options) > 0 {
					param = m.Param.Options[0].Value
				}
				if m.ID == "daily" {
					param = e.embyDay()
				}
				a.embyLoadDiscoverModule(m, param)
			}
			if !s.loaded {
				c.After(300 * time.Millisecond)
			}
			a.embyDiscoverRow(c, e, m, s)
			return
		}
	}
	items := a.embyWidgetItems(c, w)
	if len(items) == 0 {
		return
	}
	title := w.Title
	if title == "" {
		title = embySourceLabel(e, w.Source)
	}
	limit := w.Limit
	if limit <= 0 {
		limit = embyWidgetDefaultLimit(w.Kind)
	}
	if len(items) > limit {
		items = items[:limit]
	}
	switch w.Kind {
	case embyWidgetList:
		a.embyWidgetListRow(c, key, title, items)
	case embyWidgetWall:
		a.embyWidgetWallRow(c, key, title, items)
	case embyWidgetRank:
		a.embyWidgetRankRow(c, key, title, items)
	case embyWidgetProgress:
		a.embyProgressShelf(c, key, title, items)
	default:
		a.embyShelf(c, key+":"+w.Source, title, items, nil)
	}
}

// embyWidgetDefaultLimit is how many a block draws on its own.
func embyWidgetDefaultLimit(k embyWidgetKind) int {
	switch k {
	case embyWidgetWall:
		return 18
	case embyWidgetRank:
		return 10
	case embyWidgetProgress:
		return 6
	case embyWidgetBanner:
		return 8
	}
	return 20
}

// embyWidgetItems is what a block has to draw: the home's own four shelves, a
// library's first page, or a module's feed.
func (a *app) embyWidgetItems(c *ui.Context, w embyWidget) []emby.Item {
	e := a.emby
	switch w.Source {
	case "resume":
		return e.home.resume
	case "nextup":
		return e.home.nextUp
	case "latest":
		return e.home.latest
	case "favorites":
		return e.home.favorites
	}
	if id, ok := strings.CutPrefix(w.Source, "library:"); ok {
		items := e.boardLib[id]
		if items == nil && !e.boardLoading[id] {
			e.boardLoading[id] = true
			a.embyLoadBoardLibrary(id)
			if c != nil {
				c.After(300 * time.Millisecond)
			}
		}
		return items
	}
	return nil
}

// embyRexModule finds a module by the id a source names.
func embyRexModule(id string) (rex.Module, bool) {
	for _, m := range rex.Modules() {
		if m.ID == id {
			return m, true
		}
	}
	return rex.Module{}, false
}

// embyLoadBoardLibrary reads a library's first page for a block that draws it.
func (a *app) embyLoadBoardLibrary(id string) {
	e := a.emby
	if e == nil || e.boardLib == nil || e.svc == nil {
		return
	}
	svc := e.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		q := emby.ItemsQuery{ParentID: id, Limit: 24, SortBy: "DateCreated", SortOrder: "Descending",
			Recursive: true, IncludeTypes: []string{"Movie", "Series"}}
		page, err := svc.Items(ctx, q)
		a.post(func() {
			if e.boardLib == nil {
				return
			}
			e.boardLoading[id] = false
			if err != nil {
				return
			}
			e.boardLib[id] = page.Items
		})
	}()
}

// embySlidesFromItems turns a shelf into the banner's slides, one per film.
func (a *app) embySlidesFromItems(items []emby.Item) []embySlide {
	e := a.emby
	var out []embySlide
	seen := map[string]bool{}
	for _, it := range items {
		if seen[it.ID] || len(out) >= embyHeroSlides {
			continue
		}
		seen[it.ID] = true
		bd := e.svc.ImageURL(it, "backdrop", embyHeroWidth)
		if bd == "" {
			bd = e.svc.ImageURL(it, "primary", embyHeroWidth)
		}
		if bd == "" {
			continue
		}
		out = append(out, embySlide{
			key: it.ID, backdrop: bd, logo: e.svc.ImageURL(it, "logo", embyArtLogoEdge),
			title: embyItemTitle(it), meta: embyItemMeta(it), overview: it.Overview,
			open: func(it emby.Item) func() { return func() { a.embyOpenDetail(it) } }(it),
		})
	}
	return out
}

// --- the other layouts ---

// embyWidgetListRow is a row of wide cards: the art beside a name and a line,
// as App Store rows read.
func (a *app) embyWidgetListRow(c *ui.Context, key, title string, items []emby.Item) {
	ui.Column(c.Key("emby-list:" + key)).Gap(12).Children(func() {
		a.appleSectionHead(c, key, title, fmt.Sprint(len(items)), nil)
		a.embyDragRow(c, key+":row", 14, 260, 260*0.56+70, len(items), func(i int, row *embyRow) ui.Element {
			it := items[i]
			return a.embyWideCard(c, fmt.Sprintf("%s:%d:%s", key, i, it.ID), it, 260, row)
		})
	})
}

// embyWideCard is one wide card of a list block.
func (a *app) embyWideCard(c *ui.Context, key string, it emby.Item, width float32, row *embyRow) ui.Element {
	e := a.emby
	box := ui.ButtonBase(c.Key(key)).Width(width).Shrink(0).Column().Gap(8)
	if row != nil {
		row.attach(box, width+14)
	}
	box.Children(func() {
		art := ui.Box(c).Width(width).Height(width * 0.56).Radius(appleRCard).Clip().Background(pal.well)
		art.Children(func() {
			if url := e.svc.ImageURL(it, "backdrop", 480); url != "" {
				if bmp := e.img.getSized(url, 480); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				}
			}
			if embyPlayedShare(it) > 0.5 {
				ui.Box(c).Absolute().Right(8).Top(8).PaddingX(6).PaddingY(2).Radius(6).
					Background(ui.RGBA(0, 0, 0, 0.55)).Children(func() {
					ui.Text(c, tl("已看")).FontSize(10).TextColor(ui.RGBA(255, 255, 255, 0.9))
				})
			}
		})
		ui.Column(c).Gap(2).Children(func() {
			ui.Text(c, tl(embyItemTitle(it))).FontSize(appleBody).FontWeight(600).TextColor(pal.text).
				SingleLine().MaxWidth(width)
			if sub := embyItemMeta(it); sub != "" {
				ui.Text(c, tl(sub)).FontSize(appleCaption).TextColor(pal.faint).SingleLine().MaxWidth(width)
			}
		})
	})
	if box.Clicked() {
		a.embyOpenDetail(it)
	}
	return box
}

// embyWidgetWallRow is two rows of posters: a library's face.
func (a *app) embyWidgetWallRow(c *ui.Context, key, title string, items []emby.Item) {
	half := (len(items) + 1) / 2
	ui.Column(c.Key("emby-wall:" + key)).Gap(14).Children(func() {
		a.appleSectionHead(c, key, title, fmt.Sprint(len(items)), nil)
		for part := 0; part < 2; part++ {
			from, to := part*half, min(len(items), (part+1)*half)
			if from >= to {
				continue
			}
			row := items[from:to]
			a.embyDragRow(c, fmt.Sprintf("%s:row%d", key, part), 10, 128, 128*1.5+70, len(row), func(i int, r *embyRow) ui.Element {
				it := row[i]
				return a.embyPosterCardIn(c, fmt.Sprintf("%s:%d:%d:%s", key, part, i, it.ID), it, 128, r)
			})
		}
	})
}

// embyWidgetRankRow is a numbered row, the way a chart is read: the number
// beside the poster.
func (a *app) embyWidgetRankRow(c *ui.Context, key, title string, items []emby.Item) {
	ui.Column(c.Key("emby-rank:" + key)).Gap(8).Children(func() {
		a.appleSectionHead(c, key, title, fmt.Sprint(len(items)), nil)
		for i, it := range items {
			a.embyRankRow(c, fmt.Sprintf("%s:%d:%s", key, i, it.ID), i+1, it)
		}
	})
}

// embyRankRow is one line of a chart: the place, the poster, the name.
func (a *app) embyRankRow(c *ui.Context, key string, nth int, it emby.Item) {
	e := a.emby
	row := ui.ButtonBase(c.Key(key)).Row().Gap(12).AlignItems(ui.Center).Padding(6, 8, 6, 8).Radius(appleR)
	row.Children(func() {
		ui.Text(c, strconv.Itoa(nth)).FontSize(20).FontWeight(700).
			TextColor(onOff(nth <= 3, pal.accent, pal.faint)).Width(28).SingleLine()
		art := ui.Box(c).Width(52).Height(78).Radius(8).Clip().Background(pal.well)
		art.Children(func() {
			if url := e.svc.ImageURL(it, "primary", 120); url != "" {
				if bmp := e.img.getSized(url, 120); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				}
			}
		})
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, tl(embyItemTitle(it))).FontSize(appleBody).FontWeight(600).TextColor(pal.text).SingleLine()
			if sub := embyItemMeta(it); sub != "" {
				ui.Text(c, tl(sub)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
			}
		})
		if share := embyPlayedShare(it); share > 0 {
			ui.Text(c, fmt.Sprintf("%d%%", int(share*100))).FontSize(appleCaption).
				TextColor(pal.muted).SingleLine()
		} else if it.CommunityRating > 0 {
			ui.Text(c, fmt.Sprintf("%.1f", it.CommunityRating)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
		}
	})
	if row.Clicked() {
		a.embyOpenDetail(it)
	}
}

// embyProgressShelf is a full-width row of unfinished films, each with a bar
// and what is left.
func (a *app) embyProgressShelf(c *ui.Context, key, title string, items []emby.Item) {
	ui.Column(c.Key("emby-prog:" + key)).Gap(12).Children(func() {
		a.appleSectionHead(c, key, title, fmt.Sprint(len(items)), nil)
		col := ui.Column(c.Key(key + ":rows")).Gap(8)
		col.Children(func() {
			for i, it := range items {
				a.embyProgressRow(c, fmt.Sprintf("%s:%d:%s", key, i, it.ID), it)
			}
		})
	})
}

// embyProgressRow is one unfinished film: its still, its name, and how much is
// left.
func (a *app) embyProgressRow(c *ui.Context, key string, it emby.Item) {
	e := a.emby
	row := ui.ButtonBase(c.Key(key)).Row().Gap(14).AlignItems(ui.Center).Padding(10, 10, 10, 10).
		Radius(appleRCard).Background(pal.raised).Border(1, pal.hairline)
	row.Children(func() {
		art := ui.Box(c).Width(148).Height(83).Radius(8).Clip().Background(pal.well)
		art.Children(func() {
			if url := e.svc.ImageURL(it, "backdrop", 480); url != "" {
				if bmp := e.img.getSized(url, 480); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				}
			}
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Children(func() {
				ui.Icon(c, iconPlay).Size(22, 22).TextColor(ui.RGBA(255, 255, 255, 0.92))
			})
		})
		ui.Column(c).Gap(6).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, tl(embyItemTitle(it))).FontSize(appleBody).FontWeight(600).TextColor(pal.text).SingleLine()
			if sub := embyEpisodeOrMeta(it); sub != "" {
				ui.Text(c, tl(sub)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
			}
			share := float32(embyPlayedShare(it))
			left := ""
			if d := time.Duration(it.RunTimeTicks)*100 - it.Position(); d > 0 {
				left = "还剩 " + embyDurationText(d)
			}
			track := ui.Box(c).Height(4).Radius(2).MinWidth(0).
				Background(onOff(pal.dark, ui.RGBA(255, 255, 255, 0.1), ui.RGBA(17, 20, 30, 0.1)))
			track.Children(func() {
				ui.Row(c).Height(4).Children(func() {
					ui.Box(c).Grow(maxFloat(share*100, 0.5)).Height(4).Radius(2).Background(pal.accent)
					if share < 1 {
						ui.Box(c).Grow((1 - share) * 100).Height(4)
					}
				})
			})
			if left != "" {
				ui.Text(c, tl(left)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
			}
		})
	})
	if row.Clicked() {
		a.embyOpenDetail(it)
	}
}

// embyPlayedShare is how much of a film has played, from 0 to 1.
func embyPlayedShare(it emby.Item) float64 {
	if it.RunTimeTicks <= 0 {
		if it.UserData != nil && it.UserData.Played {
			return 1
		}
		return 0
	}
	return min(1, max(0, it.Position().Seconds()/(time.Duration(it.RunTimeTicks)*100).Seconds()))
}

// embyEpisodeOrMeta is the line under a progress row's name: the episode's
// mark when it is one, else the film's year and length.
func embyEpisodeOrMeta(it emby.Item) string {
	if it.Type == "Episode" && it.ParentIndexNumber > 0 && it.IndexNumber > 0 {
		name := fmt.Sprintf("第 %d 季 第 %d 集", it.ParentIndexNumber, it.IndexNumber)
		if it.SeriesName != "" {
			name = it.SeriesName + " · " + name
		}
		return name
	}
	return embyItemMeta(it)
}

// --- the editor ---

// embyBoardSave keeps the document in the settings, which is where it lives
// between launches.
func (a *app) embyBoardSave() {
	e := a.emby
	if e == nil {
		return
	}
	a.embyBoardSaved = embyBoardJSON(e.board)
	a.saveSettings()
}

// embyBoardEditor is the editing panel above 首页: each block with its place,
// its layout and its source, and the way to change any of them.
func (a *app) embyBoardEditor(c *ui.Context) {
	e := a.emby
	ui.Column(c.Key("emby-board-edit")).Gap(10).Padding(14, 14, 14, 14).Radius(appleRPanel).
		Background(pal.raised).Border(1, pal.hairline).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, tl("编辑首页")).FontSize(appleHeadline).FontWeight(700).TextColor(pal.strong)
				ui.Text(c, tl("每一块 = 版式 + 数据源。改完立即生效，也立即保存。")).FontSize(appleCaption).TextColor(pal.faint)
			})
			if a.embyTextAction(c, "emby-board-reset", "恢复默认") {
				e.board = embyDefaultBoard()
				a.embyBoardSave()
			}
			if a.embyTextAction(c, "emby-board-add-sec", "加分组") {
				e.board.Sections = append(e.board.Sections, embyBoardSection{Title: "新分组",
					Widgets: []embyWidget{{Kind: embyWidgetShelf, Source: "latest"}}})
				a.embyBoardSave()
			}
		})
		for si := range e.board.Sections {
			a.embyBoardEditorSection(c, si)
		}
	})
}

// embyBoardEditorSection is one section's blocks and their controls.
func (a *app) embyBoardEditorSection(c *ui.Context, si int) {
	e := a.emby
	sec := &e.board.Sections[si]
	ui.Column(c.Key(fmt.Sprintf("emby-board-sec-edit:%d", si))).Gap(6).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(onOff(sec.Title == "", "（无标题分组）", sec.Title))).FontSize(appleCaption).
				FontWeight(600).TextColor(pal.muted).Grow(1).MinWidth(0).SingleLine()
			if a.embyTextAction(c, fmt.Sprintf("emby-board-sec-up:%d", si), "上移") && si > 0 {
				e.board.Sections[si-1], e.board.Sections[si] = e.board.Sections[si], e.board.Sections[si-1]
				a.embyBoardSave()
			}
			if a.embyTextAction(c, fmt.Sprintf("emby-board-sec-add:%d", si), "加一块") {
				sec.Widgets = append(sec.Widgets, embyWidget{Kind: embyWidgetShelf, Source: "latest"})
				a.embyBoardSave()
			}
			if a.embyTextAction(c, fmt.Sprintf("emby-board-sec-del:%d", si), "删分组") {
				e.board.Sections = append(e.board.Sections[:si], e.board.Sections[si+1:]...)
				a.embyBoardSave()
			}
		})
		for wi := range sec.Widgets {
			a.embyBoardEditorWidget(c, si, wi)
		}
	})
}

// embyBoardEditorWidget is one block's row: what it is, and the four things
// that may be done with it.
func (a *app) embyBoardEditorWidget(c *ui.Context, si, wi int) {
	e := a.emby
	w := &e.board.Sections[si].Widgets[wi]
	key := fmt.Sprintf("emby-board-w:%d:%d", si, wi)
	ui.Row(c.Key(key)).Gap(6).AlignItems(ui.Center).Padding(8, 10, 8, 10).Radius(appleR).
		Background(onOff(pal.dark, ui.RGBA(255, 255, 255, 0.04), ui.RGBA(17, 20, 30, 0.04))).Children(func() {
		ui.Text(c, tl(w.Kind.label())).FontSize(appleCaption).FontWeight(600).TextColor(pal.text).Width(76).SingleLine()
		ui.Text(c, tl(embySourceLabel(e, w.Source))).FontSize(appleCaption).TextColor(pal.muted).
			Grow(1).MinWidth(0).SingleLine()
		// The layout cycles through what this build draws.
		if a.embyTextAction(c, key+":kind", "换版式") {
			w.Kind = embyWidgetKinds[(embyWidgetIndex(w.Kind)+1)%len(embyWidgetKinds)]
			a.embyBoardSave()
		}
		// The source cycles through what the library and the home offer.
		if a.embyTextAction(c, key+":src", "换来源") {
			srcs := embySources(e)
			w.Source = srcs[(embySourceIndex(srcs, w.Source)+1)%len(srcs)]
			a.embyBoardSave()
		}
		if a.embyTextAction(c, key+":up", "上移") && wi > 0 {
			sec := &e.board.Sections[si]
			sec.Widgets[wi-1], sec.Widgets[wi] = sec.Widgets[wi], sec.Widgets[wi-1]
			a.embyBoardSave()
		}
		if a.embyTextAction(c, key+":del", "删除") {
			sec := &e.board.Sections[si]
			sec.Widgets = append(sec.Widgets[:wi], sec.Widgets[wi+1:]...)
			a.embyBoardSave()
		}
	})
}

// embyWidgetIndex is a layout's place in the cycle.
func embyWidgetIndex(k embyWidgetKind) int {
	for i, have := range embyWidgetKinds {
		if have == k {
			return i
		}
	}
	return 0
}

// embySourceIndex is a source's place in the list the editor cycles.
func embySourceIndex(list []string, src string) int {
	for i, have := range list {
		if have == src {
			return i
		}
	}
	return -1
}
