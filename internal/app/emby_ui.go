package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/emby"
	"douyin/internal/media"
	"douyin/internal/meta"
)

const (
	embyPosterMinW = 150
	embyPosterGap  = 16
	embyHeroH      = 300
)

// embySorts are the library's orders.
var embySorts = []struct{ label, value string }{
	{"名称", "SortName"},
	{"最近添加", "DateCreated"},
	{"评分", "CommunityRating"},
	{"年份", "ProductionYear"},
}

// embyFilters are the library's watched filters.
var embyFilters = []struct{ label, value string }{
	{"全部", ""},
	{"未看", "IsUnplayed"},
	{"已看", "IsPlayed"},
	{"收藏", "IsFavorite"},
}

// embyView renders MyEmby: the floating glass dock, the top bar, and the
// page on top.
// embyPageInset is what a page keeps from the window's sides: a margin, and
// no reading width. MyRenren's pages read at most 1500 wide, which on a wide
// screen left the app's content its old size while the window grew around it;
// an Emby page takes the window, its shelves showing more and its grids more
// columns as it widens.
func embyPageInset(float32) float32 { return 16 }

func (a *app) embyView(c *ui.Context) {
	e := a.ensureEmby()
	a.embyEnsureActiveLoaded()
	defer e.img.sweep()
	_, winH := a.roomSize(c)
	ui.Box(c.Key("emby-root")).Fill().Children(func() {
		a.mainVideo.background(c, pal.bg)
		if a.theater && a.embyPlaying() {
			a.embyPlayerView(c) // which fills the window with the stage alone
			return
		}
		a.embyDock(c, winH)
		a.topRight(c)
		ui.Column(c.Key("emby-shell")).Fill().Children(func() {
			a.embyTopBar(c, e)
			ui.Column(c.Key("emby-main-body")).Grow(1).MinHeight(0).PaddingStart(contentLeft).Children(func() {
				if top := e.top(); top != nil {
					switch top.kind {
					case embyPagePlayer:
						a.embyPlayerView(c)
					case embyPageRex:
						a.embyRexDetailView(c)
					default:
						a.embyDetailView(c)
					}
					return
				}
				if !e.signedIn() || e.root == embyRootSetup {
					a.embySetupView(c)
					return
				}
				switch e.root {
				case embyRootDiscover:
					a.embyDiscoverView(c)
				case embyRootLibraries:
					a.embyLibrariesView(c)
				case embyRootSearch:
					a.embySearchView(c)
				case embyRootFavorites:
					a.embyFavoritesView(c)
				case embyRootWatching:
					a.embyWatchingPage(c)
				case embyRootDownloads:
					a.embyDownloadsView(c)
				default:
					a.embyHomeView(c)
				}
			})
		})
		if e.stillOpen >= 0 {
			a.embyStillOverlay(c)
		}
	})
}

func (a *app) embyDock(c *ui.Context, winH float32) {
	type item struct {
		key   string
		icon  *ui.SVG
		label string
		root  embyRootKind
	}
	items := []item{
		{key: "disc", icon: iconLayers, label: "发现", root: embyRootDiscover},
		{key: "home", icon: iconCompass, label: "首页", root: embyRootHome},
		{key: "watch", icon: iconTrend, label: "在看", root: embyRootWatching},
		{key: "dls", icon: iconDownload, label: "下载", root: embyRootDownloads},
		{key: "libs", icon: iconGrid, label: "媒体库", root: embyRootLibraries},
		{key: "search", icon: iconSearch, label: "搜索", root: embyRootSearch},
		{key: "favs", icon: iconHeart, label: "收藏", root: embyRootFavorites},
		{key: "setup", icon: iconSettings, label: "服务器", root: embyRootSetup},
	}
	dock, look := a.dockFrame(c, "emby-dock", winH, len(items), 0)
	dock.Children(func() {
		for _, it := range items {
			on := len(a.emby.stack) == 0 && a.emby.root == it.root
			if dockRow(c, "emby-dock:"+it.key, it.icon, it.label, on, pal.accent, look, "") {
				a.embySelectRoot(a.emby, it.root)
			}
		}
	})
}

func (a *app) embyTopBar(c *ui.Context, e *embyApp) {
	ui.Row(c.Key("emby-topbar")).Height(topBarHeight).Padding(0, 8, 0, brandBarLeft()).Gap(4).AlignItems(ui.Center).DragWindow().Children(func() {
		a.topLeft(c, "emby-top-left", func() {
			if top := e.top(); top != nil {
				if iconButton(c.Key("emby-back"), iconBack, 18, pal.muted, "返回").Clicked() {
					a.embyBack()
				}
				name := embyItemTitle(top.item)
				if top.kind == embyPageRex && top.rex != nil {
					name = top.rex.Title
				}
				ui.Text(c, tl(name)).FontSize(15).FontWeight(600).TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0).MaxWidth(260)
				return
			}
			a.brandSwitcher(c)
			if e.signedIn() {
				title := e.root.title()
				switch e.root {
				case embyRootLibraries:
					if e.lib.Name != "" {
						title = e.lib.Name
					}
				case embyRootSearch:
					if e.searchTerm != "" {
						title = "搜索：" + e.searchTerm
					}
				}
				ui.Text(c, tl(title)).FontSize(14).FontWeight(500).TextColor(pal.muted).SingleLine().Shrink(1).MinWidth(0)
			}
		})
		if !e.signedIn() {
			return
		}
		left, fieldW := a.searchField(c)
		focused := c.Focused(e.searchBox)
		field := ui.Row(c.Key("emby-search-field")).Absolute().Top(10).Left(left).Width(fieldW).Height(36).
			Radius(10).Padding(0, 4, 0, 14).Gap(6).AlignItems(ui.Center).
			Background(onOff(focused, pal.searchFocus, pal.searchTint)).
			Border(1, onOff(focused, pal.focusBorder, pal.searchBorder)).
			Shadow(0, 6, 18, -8, pal.searchShadow)
		field.Children(func() {
			in := ui.TextInputBase(c.Key("emby-search"), &e.query).Bind(&e.searchBox).Grow(1).MinWidth(0).
				Placeholder(tl("搜索电影、剧集、演员…")).FontSize(13.5).Label(tl("搜索 Emby"))
			if in.Submitted() {
				a.embySearch(e.query)
			}
			if a.query != "" {
				if iconButton(c.Key("emby-search-clear"), iconClose, 12, pal.muted, "清空搜索").Clicked() {
					e.query = ""
				}
			}
			ui.Box(c).Width(1).Height(16).Background(pal.hairline)
			goBtn := ui.ButtonBase(c.Key("emby-go")).Height(30).PaddingX(12).Gap(5).Radius(7).AlignItems(ui.Center).FocusRing(false).Label(tl("搜索按钮"))
			if goBtn.Hovered() {
				goBtn.Background(pal.hover)
			}
			goBtn.Children(func() {
				ui.Icon(c, iconSearch).Size(14, 14).TextColor(onOff(goBtn.Hovered(), pal.accent, pal.text))
				if fieldW >= searchIconW {
					ui.Text(c, tl("搜索")).FontSize(13).FontWeight(600).TextColor(onOff(goBtn.Hovered(), pal.accent, pal.text)).SingleLine()
				}
			})
			if goBtn.Clicked() {
				a.embySearch(e.query)
			}
		})
	})
}

// embyHomeView is 继续观看, 接下来, 最新添加, 收藏 and the libraries.
func (a *app) embyHomeView(c *ui.Context) {
	a.embyBoardView(c)
}

func (a *app) embyHomeHead(c *ui.Context, e *embyApp) {
	ui.Row(c.Key("emby-home-head")).AlignItems(ui.End).Gap(10).Children(func() {
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			sub := embyFirstNonEmpty(e.cfg.ServerName, emby.NormalizeURL(e.cfg.ServerURL))
			if e.cfg.UserName != "" {
				sub = tvJoin(sub, e.cfg.UserName)
			}
			// The slideshow holds the top, so the page says whose Emby this is
			// in the size of a section head rather than a title.
			ui.Text(c, tl("我的 Emby")).FontSize(appleHeadline).FontWeight(700).TextColor(pal.strong).SingleLine()
			ui.Text(c, tl(sub)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
		})
		a.rrRefreshBtn(c, "emby-home-refresh", e.home.loading, func() {
			a.embyLoadHome()
			a.embyLoadLibraries()
		})
		if a.embyTextAction(c, "emby-board-edit", onOff(e.boardOpen, "完成", "编辑")) {
			e.boardOpen = !e.boardOpen
		}
	})
}

// embyShelf is one home row of posters.
func (a *app) embyShelf(c *ui.Context, key, title string, items []emby.Item, more func()) {
	ui.Column(c.Key("emby-shelf:" + key)).Gap(12).Children(func() {
		a.appleSectionHead(c, key, title, fmt.Sprint(len(items)), more)
		rowKey := "emby-shelf-row:" + key
		a.embyDragRow(c, rowKey, 16, 164, 164*1.5+74, len(items), func(i int, row *embyRow) ui.Element {
			it := items[i]
			return a.embyPosterCardIn(c, fmt.Sprintf("emby:%s:%d:%s", key, i, it.ID), it, 164, row)
		})
	})
}

// embyPosterCard is one 2:3 poster, opening its detail page.
func (a *app) embyPosterCard(c *ui.Context, key string, it emby.Item, width float32) ui.Element {
	return a.embyPosterCardIn(c, key, it, width, nil)
}

// embyPosterCardIn is a poster card that a row may drag: row attaches the
// drag to the card's own press, so pulling from it moves the shelf.
func (a *app) embyPosterCardIn(c *ui.Context, key string, it emby.Item, width float32, row *embyRow) ui.Element {
	e := a.emby
	wrap := ui.Column(c.Key(key)).Width(width).Shrink(0).AlignItems(ui.Stretch).Gap(6)
	wrap.Children(func() {
		btn := ui.ButtonBase(c.Key("open")).Column().AlignItems(ui.Stretch).Justify(ui.Start).Gap(7).FocusRing(false).Label(tl(embyItemTitle(it)))
		hovered := btn.Hovered()
		btn.Children(func() {
			cover := ui.Box(c).AspectRatio(2.0/3.0).Radius(appleRCard).Clip().Background(pal.well).
				Border(1, onOff(hovered, pal.cardHoverBd, pal.cardBorder)).
				AnimatePose(ui.Pose{Y: onOff(hovered, float32(-4), 0)}, ui.Snappy)
			if hovered {
				cover.Shadow(0, 16, 34, -12, pal.cardShadow)
			}
			cover.Children(func() {
				if e.img != nil {
					if url := e.svc.ImageURL(it, "primary", coverEdge); url != "" {
						if bmp := e.img.getSized(url, coverEdge); bmp != nil {
							ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
						}
					}
				}
				if pos := it.Position(); pos > 0 {
					frac := float32(0.02)
					if dur := it.Duration(); dur > 0 {
						frac = min(1, float32(pos)/float32(dur))
					}
					ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(4).Background(ui.RGBA(0, 0, 0, 0.55)).
						Draw(func(painter *ui.Painter, r ui.Rect) {
							painter.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * frac, H: r.H}, pal.accent, 0)
						})
				}
				if badge := embyItemBadge(it); badge != "" {
					ui.Box(c).Absolute().Top(6).Right(6).Padding(2, 6).Radius(5).Background(ui.RGBA(0, 0, 0, 0.68)).Children(func() {
						ui.Text(c, tl(badge)).FontSize(10).FontWeight(700).TextColor(white).SingleLine()
					})
				}
			})
			ui.Box(c).MinHeight(embyCardNameH).Children(func() {
				ui.Text(c, tl(embyItemTitle(it))).FontSize(13).FontWeight(600).LineHeight(1.35).
					TextColor(onOff(hovered, pal.accent, pal.text)).MaxLines(2)
			})
			if label := embyItemLabel(it); label != "" {
				ui.Text(c, tl(label)).FontSize(11.5).TextColor(pal.faint).SingleLine()
			}
		})
		if row != nil {
			row.attach(btn, width+16)
		}
		if btn.Clicked() {
			a.embyOpenDetail(it)
		}
	})
	return wrap
}

func embyItemBadge(it emby.Item) string {
	switch it.Type {
	case "Series":
		if n := it.RecursiveItemCount; n > 0 {
			return fmt.Sprintf("%d 集", n)
		}
		return "剧集"
	case "Episode":
		if code := embyEpisodeCode(it); code != "" {
			return code
		}
	case "BoxSet":
		if n := it.RecursiveItemCount; n > 0 {
			return fmt.Sprintf("%d 部", n)
		}
		return "合集"
	}
	if it.UserData != nil && it.UserData.Played {
		return "已看"
	}
	return ""
}

// embyLibraryChips are the libraries, to open one from the home page.
func (a *app) embyLibraryChips(c *ui.Context) {
	e := a.emby
	ui.Column(c.Key("emby-libs-row")).Gap(8).Children(func() {
		ui.Row(c.Key("emby-libs-head")).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("媒体库")).FontSize(16).FontWeight(700).TextColor(pal.strong)
			ui.Spacer(c)
			if e.libsLoading {
				ui.Text(c, tl("载入中…")).FontSize(12).TextColor(pal.faint)
			}
		})
		if e.libsErr != "" {
			a.embyErrorCard(c, "libs", e.libsErr, func() { a.embyLoadLibraries() })
			return
		}
		ui.Row(c.Key("emby-libs-chips")).Gap(8).Wrap().Children(func() {
			for i, v := range e.libs {
				if !embyLibrarySupported(v) {
					ui.Box(c).Padding(3, 10).Radius(999).Border(1, pal.pillBorder).Background(pal.pillBg).Children(func() {
						ui.Text(c, tl(v.Name+"（暂不支持）")).FontSize(12).TextColor(pal.faint).SingleLine()
					})
					continue
				}
				if a.rrPill(c, fmt.Sprintf("emby-lib-chip:%d:%s", i, v.ID), v.Name, e.lib.ID == v.ID) {
					a.embyOpenLibrary(v)
				}
			}
			if len(e.libs) == 0 && e.libsLoaded {
				ui.Text(c, tl("服务器上没有媒体库")).FontSize(12.5).TextColor(pal.faint)
			}
		})
	})
}

// embyLibrariesView is the libraries' grid, or the one open.
func (a *app) embyLibrariesView(c *ui.Context) {
	e := a.emby
	winW, _ := a.roomSize(c)
	inset := embyPageInset(winW)
	if e.lib.ID == "" {
		ui.Scroll(c.Key("emby-libs")).Grow(1).Padding(12, inset+barGutter, 40, inset).Gap(appleSpaceLn).Children(func() {
			ui.Row(c.Key("emby-libs-title")).AlignItems(ui.End).Gap(10).Children(func() {
				ui.Column(c).Gap(3).Grow(1).MinWidth(0).Children(func() {
					appleLargeTitle(c, "媒体库", fmt.Sprintf("%d 个", len(e.libs)))
				})
				a.rrRefreshBtn(c, "emby-libs-refresh", e.libsLoading, func() { a.embyLoadLibraries() })
			})
			if e.libsErr != "" {
				a.embyErrorCard(c, "libs-page", e.libsErr, func() { a.embyLoadLibraries() })
				return
			}
			ui.Row(c.Key("emby-libs-grid")).Wrap().Gap(16).Children(func() {
				for i, v := range e.libs {
					a.embyLibraryCard(c, fmt.Sprintf("emby-lib-card:%d:%s", i, v.ID), v)
				}
			})
			if e.libsLoaded && len(e.libs) == 0 {
				ui.Text(c, tl("服务器上没有媒体库")).FontSize(13).TextColor(pal.faint)
			}
		})
		return
	}
	ui.Column(c.Key("emby-lib-page")).Grow(1).MinHeight(0).Padding(6, 0, 0, 0).Children(func() {
		ui.Row(c.Key("emby-lib-crumbs")).Padding(4, inset+barGutter, 8, inset).Gap(8).AlignItems(ui.Center).Children(func() {
			if a.embyTextAction(c, "emby-libs-all", "‹ 全部媒体库") {
				e.lib = emby.View{}
				e.libList = nil
				e.libGenes, e.genre = nil, ""
			}
			ui.Text(c, tl(e.lib.Name)).FontSize(18).FontWeight(700).TextColor(pal.strong).SingleLine().Shrink(1).MinWidth(0)
			if e.libList != nil && e.libList.total >= 0 {
				ui.Text(c, tl(fmt.Sprintf("%d 项", e.libList.total))).FontSize(12).TextColor(pal.faint)
			}
			ui.Spacer(c)
			a.rrRefreshBtn(c, "emby-lib-refresh", e.libList != nil && e.libList.loading, func() {
				a.embyReloadLibrary()
				a.embyLoadGenres()
			})
		})
		a.embyFilterRow(c, e)
		a.embyGridView(c, "lib", e.libList, "这个媒体库里还没有内容")
	})
}

// embyFilterRow is the library's sort, kind and watched choices.
func (a *app) embyFilterRow(c *ui.Context, e *embyApp) {
	if e.lib.ID == "" {
		return
	}
	winW, _ := a.roomSize(c)
	inset := embyPageInset(winW)
	sortOpen, filterOpen, genreOpen := &e.sortOpen, &e.filterOpen, &e.genreOpen
	ui.Row(c.Key("emby-lib-filters")).Padding(2, inset+barGutter, 10, inset).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
		if e.lib.CollectionType == "boxsets" {
			if a.rrPill(c, "emby-lib-view", "合集", e.libView == "collections") {
				if e.libView == "collections" {
					e.libView = ""
				} else {
					e.libView = "collections"
				}
				a.embyReloadLibrary()
			}
		}
		curSort := "名称"
		for _, s := range embySorts {
			if s.value == e.sortBy {
				curSort = s.label
			}
		}
		sb := embyChip(c, "emby-sort", tl("排序："+curSort))
		if sb.Clicked() {
			*sortOpen = !*sortOpen
		}
		barMenu(c, "emby-sort-menu", sb, sortOpen, 160, func() {
			for _, s := range embySorts {
				s := s
				if choice(c, s.label, s.value == e.sortBy).Clicked() {
					e.sortBy = s.value
					*sortOpen = false
					a.embyReloadLibrary()
				}
			}
		})
		curFilter := "全部"
		for _, f := range embyFilters {
			if f.value == e.filter {
				curFilter = f.label
			}
		}
		fb := embyChip(c, "emby-filter", tl("筛选："+curFilter))
		if fb.Clicked() {
			*filterOpen = !*filterOpen
		}
		barMenu(c, "emby-filter-menu", fb, filterOpen, 140, func() {
			for _, f := range embyFilters {
				f := f
				if choice(c, f.label, f.value == e.filter).Clicked() {
					e.filter = f.value
					*filterOpen = false
					a.embyReloadLibrary()
				}
			}
		})
		if len(e.libGenes) > 0 {
			cur := "全部类型"
			if e.genre != "" {
				cur = e.genre
			}
			gb := embyChip(c, "emby-genre", tl("类型："+cur))
			if gb.Clicked() {
				*genreOpen = !*genreOpen
			}
			barMenu(c, "emby-genre-menu", gb, genreOpen, 180, func() {
				ui.Scroll(c.Key("emby-genre-scroll")).MaxHeight(320).Shrink(0).Gap(1).Children(func() {
					if choice(c, "全部类型", e.genre == "").Clicked() {
						e.genre = ""
						*genreOpen = false
						a.embyReloadLibrary()
					}
					for _, g := range e.libGenes {
						g := g
						if choice(c, g.Name, e.genre == g.Name).Clicked() {
							e.genre = g.Name
							*genreOpen = false
							a.embyReloadLibrary()
						}
					}
				})
			})
		}
	})
}

// embyChip is a light-surface chip that opens a menu: the bar's chip is
// white-on-picture, this one sits on a page.
func embyChip(c *ui.Context, key, label string) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(30).PaddingX(12).Radius(15).Center().FocusRing(false).Label(tl(label))
	b.Background(onOff(b.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder)
	return b.Children(func() {
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(500).TextColor(onOff(b.Hovered(), pal.accent, pal.text)).SingleLine()
	})
}

// embyLibraryCard is one library.
func (a *app) embyLibraryCard(c *ui.Context, key string, v emby.View) ui.Element {
	supported := embyLibrarySupported(v)
	wrap := ui.Column(c.Key(key)).Width(300).Shrink(0).Gap(6)
	if !supported {
		wrap.Opacity(0.55)
	}
	wrap.Children(func() {
		btn := ui.ButtonBase(c.Key("open")).Column().AlignItems(ui.Stretch).Gap(7).FocusRing(false).Label(tl(v.Name))
		hovered := btn.Hovered()
		btn.Children(func() {
			cover := ui.Box(c).AspectRatio(16.0/9.0).Radius(12).Clip().Background(pal.well).
				Border(1, onOff(hovered, pal.cardHoverBd, pal.cardBorder))
			if hovered {
				cover.Shadow(0, 12, 26, -8, pal.cardShadow)
			}
			cover.Children(func() {
				icon := embyViewIcon(v.CollectionType)
				ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(8).Children(func() {
					ui.Icon(c, icon).Size(34, 34).TextColor(onOff(hovered, pal.accent, pal.muted))
					ui.Text(c, tl(v.Name)).FontSize(15).FontWeight(700).TextColor(pal.text).SingleLine().MaxWidth(250)
					if n := v.RecursiveItemCount; n > 0 {
						ui.Text(c, tl(fmt.Sprintf("%d 部", n))).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
					}
				})
			})
		})
		if supported && btn.Clicked() {
			a.embyOpenLibrary(v)
		}
	})
	return wrap
}

func embyViewIcon(collectionType string) *ui.SVG {
	switch collectionType {
	case "movies":
		return iconDrama
	case "tvshows":
		return iconLive
	case "music":
		return iconHeadphones
	case "books", "photos":
		return iconImages
	case "boxsets":
		return iconLayers
	}
	return iconGrid
}

// embyGridView is a paged poster grid, loading more as it nears the end.
func (a *app) embyGridView(c *ui.Context, key string, l *embyList, empty string) {
	if l == nil {
		return
	}
	winW, _ := a.roomSize(c)
	inset := embyPageInset(winW)
	inner := max(360, winW-contentLeft-inset*2-barGutter)
	cols := max(3, min(9, int((inner+embyPosterGap)/(embyPosterMinW+embyPosterGap))))
	rows := 0
	if len(l.items) > 0 {
		rows = (len(l.items) + cols - 1) / cols
	}
	l.list.KeepOffset = true
	l.list.Key = func(row int) any {
		if row == rows {
			return "emby-grid-foot"
		}
		return fmt.Sprintf("%d:%d", cols, row)
	}
	ui.List(c.Key("emby-grid:"+key), &l.list, rows+1, func(row int) {
		if row >= rows-2 && l.hasMore && !l.loading && l.err == "" {
			a.embyLoadPage(l)
		}
		if row == rows {
			ui.Column(c.Key("emby-grid-foot")).Padding(18, inset, 30, inset).AlignItems(ui.Center).Children(func() {
				switch {
				case l.err != "":
					a.embyErrorCard(c, "grid", l.err, func() { a.embyLoadPage(l) })
				case l.loading:
					ui.Text(c, tl("载入中…")).FontSize(12.5).TextColor(pal.faint)
				case l.loaded && len(l.items) == 0:
					ui.Text(c, tl(empty)).FontSize(13).TextColor(pal.faint)
				case l.loaded && !l.hasMore:
					ui.Text(c, tl("没有更多了")).FontSize(12.5).TextColor(pal.faint)
				}
			})
			return
		}
		start := row * cols
		ui.Row(c).Padding(0, inset+barGutter, 22, inset).Gap(embyPosterGap).AlignItems(ui.Start).Children(func() {
			for j := 0; j < cols; j++ {
				idx := start + j
				if idx < len(l.items) {
					it := l.items[idx]
					a.embyPosterCard(c, fmt.Sprintf("%d:%s:%s", idx, l.query.ParentID+l.query.SearchTerm, it.ID), it, 0).Grow(1).Basis(0).MinWidth(0)
				} else {
					ui.Box(c).Grow(1).Basis(0).MinWidth(0)
				}
			}
		})
	}).Grow(1).Padding(10, 0, 0, 0)
}

// embyDetailView is the item page: backdrop, actions, overview, cast, what
// to watch next, and a series' seasons and episodes.
// embyDetailHeroH is how tall a film's own picture is: most of the window, so
// the backdrop is seen rather than sampled.
func embyDetailHeroH(winH float32) float32 {
	if winH <= 0 {
		return 360
	}
	return min(560, max(300, winH*0.56))
}

func (a *app) embyDetailView(c *ui.Context) {
	e := a.emby
	d := &e.detail
	it := d.item
	a.embyEnsureMatch(it)
	m := a.embyMatchFor(it)
	winW, winH := a.roomSize(c)
	inset := embyPageInset(winW)
	// The picture is the page's head: it runs to the window's top and sides,
	// and everything the page says follows under it. A banner inset by a
	// margin is a card of a picture; a backdrop is the picture.
	ui.Column(c.Key("emby-detail-page")).Grow(1).MinHeight(0).Children(func() {
		a.embyDetailHero(c, e, it, embyDetailHeroH(winH))
		ui.Scroll(c.Key("emby-detail")).Grow(1).MinHeight(0).TrackScroll(&d.scroll).
			Padding(0, inset, 48, inset).Gap(appleSpaceLn).Children(func() {
			a.embyDetailOverview(c, e, it, m)
			switch {
			case d.loading && !d.loaded:
				ui.Text(c, tl("载入中…")).FontSize(13).TextColor(pal.faint)
			case d.err != "":
				a.embyErrorCard(c, "detail", d.err, func() { a.embyLoadDetail(it) })
			}
			if len(d.seasons) > 1 || (len(d.seasons) == 1 && d.seasons[0].Name != "") {
				ui.Row(c.Key("emby-seasons")).Gap(8).Wrap().Children(func() {
					for i, sn := range d.seasons {
						name := sn.Name
						if name == "" {
							name = fmt.Sprintf("第 %d 季", i+1)
						}
						if a.rrPill(c, fmt.Sprintf("emby-season:%d:%s", i, sn.ID), name, d.seasonID == sn.ID) {
							a.embyPickSeason(sn.ID)
						}
					}
				})
			}
			if len(d.episodes) > 0 {
				ui.Column(c.Key("emby-episodes")).Gap(8).Children(func() {
					ui.Row(c.Key("emby-episodes-head")).AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, tl("选集")).FontSize(16).FontWeight(700).TextColor(pal.strong)
						ui.Text(c, tl(fmt.Sprint(len(d.episodes)))).FontSize(12).TextColor(pal.faint)
						if d.loading {
							ui.Text(c, tl("载入中…")).FontSize(12).TextColor(pal.faint)
						}
					})
					eps := d.episodes
					limit := d.epLimit
					if limit <= 0 {
						limit = 60
					}
					if len(eps) > limit {
						eps = eps[:limit]
					}
					ui.Row(c.Key("emby-episode-chips")).Wrap().Gap(8).Children(func() {
						for i, ep := range eps {
							label := embyEpisodeLabel(ep, i+1)
							on := ep.Position() > 0 && ep.Duration() > 0 && ep.Position() < ep.Duration()-embyHeadsUp
							if a.rrPill(c, fmt.Sprintf("emby-ep:%d:%s", i, ep.ID), label, on) {
								a.embyPlayFromDetail(i)
							}
						}
						if len(d.episodes) > len(eps) {
							if a.embyTextAction(c, "emby-more-eps", fmt.Sprintf("显示全部 %d 集", len(d.episodes))) {
								d.epLimit = len(d.episodes)
							}
						}
					})
				})
			}
			if len(d.boxItems) > 0 {
				ui.Column(c.Key("emby-boxset")).Gap(12).Children(func() {
					a.appleSectionHead(c, "boxset", "合集内容", fmt.Sprintf("%d 部", len(d.boxItems)), nil)
					a.embyDragRow(c, "emby-boxset-row", embyPosterGap, 148, 148*1.5+74, len(d.boxItems), func(i int, row *embyRow) ui.Element {
						child := d.boxItems[i]
						return a.embyPosterCardIn(c, fmt.Sprintf("emby-box:%d:%s", i, child.ID), child, 148, row)
					})
				})
			}
			a.embyDetailCast(c, e, it, m)
			a.embyStillRow(c, e, it, m)
			a.embyDetailTrailer(c, e, it, m)
			a.embyResources(c, e, it)
			a.embyDetailFacts(c, it, m)
			if len(d.similar) > 0 {
				ui.Column(c.Key("emby-similar")).Gap(10).Children(func() {
					a.appleSectionHead(c, "similar", "相似推荐", fmt.Sprint(len(d.similar)), nil)
					a.embyDragRow(c, "emby-similar-row", embyPosterGap, 148, 148*1.5+74, len(d.similar), func(i int, row *embyRow) ui.Element {
						s := d.similar[i]
						return a.embyPosterCardIn(c, fmt.Sprintf("emby-sim:%d:%s", i, s.ID), s, 148, row)
					})
				})
			}
			a.embyDetailRecommends(c, e, m)
			if e.matchOpen {
				a.embyMatchSheet(c, it)
			}
		})
	})
}

// embyDetailHero is the film's own picture, its name in its own art, the line
// that says what it is, and the ways in — play, keep, mark, download, theater —
// with its score standing where a poster's would be quoted.
func (a *app) embyDetailHero(c *ui.Context, e *embyApp, it emby.Item, heroH float32) {
	winW, _ := a.roomSize(c)
	// TMDB knows the film's Chinese name and its title art even where the
	// server's scraper had none, so the page asks it before it draws.
	a.embyEnsureMatch(it)
	m := a.embyMatchFor(it)
	hero := ui.Box(c.Key("emby-detail-hero")).FillWidth().Height(heroH).Clip().Background(pal.well)
	hero.Children(func() {
		if e.img != nil {
			if url := a.embyBackdropURL(e, it, m); url != "" {
				if bmp := a.embyHeroImg(url); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				}
			} else if url := a.embyPosterURL(e, it, m); url != "" {
				if bmp := a.embyImg(url, 480); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Opacity(0.5)
				}
			}
		}
		// The shade the words stand on, then the ramp that takes the picture
		// down into the page: the name and the light around it are one
		// picture, so what is left here is the ground.
		ui.Box(c).Absolute().Top(0).Left(0).Bottom(0).Width(winW * 0.66).
			LinearGradient(ui.LinearGradient{From: ui.RGBA(0, 0, 0, 0.46), To: ui.RGBA(0, 0, 0, 0), Angle: 90})
		ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(heroH*0.22).
			Gradient(ui.RGBA(0, 0, 0, 0.34), ui.RGBA(0, 0, 0, 0), 180)
		ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(heroH*0.86).
			Gradient(ui.RGBA(0, 0, 0, 0), pal.bg, 180)

		padX, padY := heroPadX(winW), heroPadY(heroH)
		ui.Column(c).Absolute().Left(0).Right(0).Bottom(0).
			Padding(heroH*0.10, padX, padY, padX).Gap(embyTitleGap).Justify(ui.End).Children(func() {
			logo := a.embyLogoURL(e, it, m)
			a.embyTitleArt(c, logo, embyTitleOf(it, m), embyHeroLogoH(heroH), heroArtMaxW(winW))
			if tag := embyTaglineOf(m); tag != "" && winW >= 900 {
				ui.Text(c, tl(tag)).FontSize(12.5).Italic().SingleLine().
					TextColor(heroSoft()).MaxWidth(heroArtMaxW(winW))
			}
			if line := embyDetailMetaLine(it, m); line != "" {
				ui.Text(c, tl(line)).FontSize(12.5).FontWeight(500).SingleLine().TextColor(heroLine())
			}
			a.embyPlatformRow(c, "emby-hero-platforms", it, m, 20)
			if src, ok := embyBestSource(it); ok {
				a.embyBadgeRow(c, "emby-hero-badges", embyBadgeText(it, src), 24)
			}
			ui.Row(c.Key("emby-detail-acts")).Gap(10).Padding(6, 0, 0, 0).Children(func() {
				label := "播放"
				if it.Position() > 0 {
					label = "继续播放 " + embyDurationText(it.Position())
				}
				if tvPrimaryButton(c, "emby-play", label, 38) {
					a.embyPlayDetail()
				}
				fav := it.UserData != nil && it.UserData.IsFavorite
				if a.embyGhostButton(c, "emby-fav", onOff(fav, "已收藏", "收藏"), onOff(fav, iconHeartFill, iconHeart)) {
					a.embyToggleFavorite(it)
				}
				played := it.UserData != nil && it.UserData.Played
				if a.embyGhostButton(c, "emby-played", onOff(played, "已看", "标记已看"), iconCheck) {
					a.embyMarkPlayed(it)
				}
				if e.dl != nil {
					if _, kept := e.dl.Has(it.ID); !kept {
						if a.embyGhostButton(c, "emby-detail-download", "下载", iconDownload) {
							a.embyDownloadItem(it)
						}
					}
				}
				if a.embyGhostButton(c, "emby-detail-theater", "剧场", iconExpand) {
					a.embyPlayDetail()
					a.setFullScreen(true)
				}
			})
		})
		a.embyRatingCard(c, it, m, heroH)
	})
}

// embyRatingCard is the film's score as a piece of glass in the corner of its
// picture: the number large, the source and how many voted small.
func (a *app) embyRatingCard(c *ui.Context, it emby.Item, m *embyMatch, heroH float32) {
	r := embyRatingOf(it, m)
	if r <= 0 {
		return
	}
	winW, _ := a.roomSize(c)
	if winW < 860 {
		return
	}
	source := "TMDB"
	if it.CommunityRating > 0 {
		source = "服务器"
	}
	votes := 0
	if m != nil {
		votes = m.Votes
	}
	card := ui.Box(c.Key("emby-detail-rating")).Absolute().Right(24).Bottom(heroH*0.14+12).Padding(9, 13).
		Radius(appleRCard).Background(ui.RGBA(0, 0, 0, 0.44)).
		Border(1, ui.RGBA(255, 255, 255, 0.16)).
		Shadow(0, 10, 26, -8, ui.RGBA(0, 0, 0, 0.5))
	card.Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf("%.1f", r)).FontSize(26).FontWeight(800).TextColor(white).SingleLine()
			ui.Column(c).Gap(1).Children(func() {
				ui.Text(c, tl(source)).FontSize(10.5).FontWeight(600).
					TextColor(ui.RGBA(255, 255, 255, 0.74)).SingleLine()
				if votes > 0 {
					ui.Text(c, tl(fmt.Sprintf("%s 人评分", embyCount(votes)))).FontSize(10).
						TextColor(ui.RGBA(255, 255, 255, 0.55)).SingleLine()
				}
			})
		})
	})
}

// embyCount is a number as a page quotes it: 12,345 above ten thousand, and
// 1.2万 above that.
func embyCount(n int) string {
	switch {
	case n >= 10_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/10_000), ".0") + "万"
	case n > 0:
		return fmt.Sprint(n)
	}
	return ""
}

// embyPeopleRow is the cast, each with their picture.
func (a *app) embyPeopleRow(c *ui.Context, people []emby.Person) {
	e := a.emby
	shown := people
	if len(shown) > 16 {
		shown = shown[:16]
	}
	ui.Column(c.Key("emby-people")).Gap(12).Children(func() {
		ui.Text(c, tl("主演")).FontSize(appleTitle - 3).FontWeight(700).TextColor(pal.strong)
		ui.Row(c.Key("emby-people-row")).Gap(14).AlignItems(ui.Start).Children(func() {
			for i, p := range shown {
				ui.Column(c.Key(fmt.Sprintf("emby-person:%d:%s", i, p.ID))).Width(88).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
					avatar := ui.Box(c).Size(72, 72).Radius(36).Clip().Background(pal.well)
					avatar.Children(func() {
						if e.img != nil {
							if url := e.svc.PersonImageURL(p, avatarEdge); url != "" {
								if bmp := e.img.getSized(url, avatarEdge); bmp != nil {
									ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
								}
							}
						}
					})
					ui.Text(c, tl(p.Name)).FontSize(12).FontWeight(600).TextColor(pal.text).SingleLine().MaxWidth(86)
					if p.Role != "" {
						ui.Text(c, tl(p.Role)).FontSize(10.5).TextColor(pal.faint).MaxLines(2).TextAlign(ui.Center)
					}
				})
			}
		})
	})
}

// embySearchView is the search's results, filtered by type.
func (a *app) embySearchView(c *ui.Context) {
	e := a.emby
	winW, _ := a.roomSize(c)
	inset := embyPageInset(winW)
	if e.searchTerm == "" {
		ui.Column(c.Key("emby-search-empty")).Grow(1).Padding(40, inset+barGutter, 40, inset).AlignItems(ui.Center).Justify(ui.Center).Gap(10).Children(func() {
			ui.Icon(c, iconSearch).Size(40, 40).TextColor(pal.faint)
			ui.Text(c, tl("在上面的搜索框里找电影、剧集或演员")).FontSize(13.5).TextColor(pal.muted)
		})
		return
	}
	ui.Column(c.Key("emby-search-page")).Grow(1).MinHeight(0).Padding(6, 0, 0, 0).Children(func() {
		ui.Row(c.Key("emby-search-head")).Padding(4, inset+barGutter, 6, inset).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			ui.Column(c).Gap(2).MinWidth(0).Children(func() {
				ui.Text(c, tl("搜索结果")).FontSize(appleTitle - 3).FontWeight(700).TextColor(pal.strong)
				ui.Text(c, tl(e.searchTerm)).FontSize(appleCaption).TextColor(pal.faint).SingleLine().MaxWidth(240)
			})
			ui.Spacer(c)
			types := []struct{ label, value string }{
				{"全部", ""}, {"电影", "Movie"}, {"剧集", "Series"}, {"单集", "Episode"},
			}
			cur := 0
			for i, t := range types {
				if t.value == e.searchType {
					cur = i
				}
			}
			labels := make([]string, len(types))
			for i, t := range types {
				labels[i] = t.label
			}
			a.appleSegmented(c, "emby-search-type", labels, cur, func(i int) {
				e.searchType = types[i].value
				a.embyReloadSearch()
			})
			a.rrRefreshBtn(c, "emby-search-refresh", e.search != nil && e.search.loading, func() { a.embyReloadSearch() })
		})
		a.embyFeedSearch(c, e)
		a.embyGridView(c, "search", e.search, "没有找到；换个名字试试")
	})
}

// embyFavoritesView is the favorites root.
func (a *app) embyFavoritesView(c *ui.Context) {
	e := a.emby
	winW, _ := a.roomSize(c)
	inset := embyPageInset(winW)
	ui.Column(c.Key("emby-favs-page")).Grow(1).MinHeight(0).Padding(6, 0, 0, 0).Children(func() {
		ui.Row(c.Key("emby-favs-head")).Padding(4, inset+barGutter, 8, inset).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("我的收藏")).FontSize(appleLarge - 4).FontWeight(700).TextColor(pal.strong)
			ui.Spacer(c)
			a.rrRefreshBtn(c, "emby-favs-refresh", e.favorites != nil && e.favorites.loading, func() {
				a.embyOpenFavorites()
			})
		})
		a.embyGridView(c, "fav", e.favorites, "还没有收藏")
	})
}

// embySetupView is the server page: address, discovery, quick connect, and
// who to sign in as.
func (a *app) embySetupView(c *ui.Context) {
	e := a.emby
	winW, _ := a.roomSize(c)
	inset := embyPageInset(winW)
	ui.Scroll(c.Key("emby-setup")).Grow(1).Padding(24, inset+barGutter, 24, inset).Children(func() {
		ui.Column(c.Key("emby-setup-wrap")).Width(460).AlignItems(ui.Stretch).Gap(18).Children(func() {
			a.embyWordmark(c, 56)
			card := ui.Column(c.Key("emby-setup-card")).Padding(22, 24).Gap(12).AlignItems(ui.Stretch).
				Radius(16).Background(pal.raised).Border(1, pal.hairline).Shadow(0, 18, 44, -12, pal.cardShadow)
			card.Children(func() {
				ui.Text(c, tl("连接 Emby 服务器")).FontSize(19).FontWeight(700).TextColor(pal.strong)
				sub := "填写服务器地址与账号，登录后就能浏览媒体库"
				if e.signedIn() {
					sub = "已连接 " + embyFirstNonEmpty(e.cfg.ServerName, emby.NormalizeURL(e.cfg.ServerURL))
				}
				ui.Text(c, tl(sub)).FontSize(12.5).TextColor(pal.muted).MaxLines(2)

				a.embyField(c, "emby-setup-server", &e.setup.server, &e.setup.serverBox, "服务器地址", "http://192.168.1.9:8096")
				if !e.signedIn() {
					a.embyDiscovery(c, e)
					a.embyField(c, "emby-setup-user", &e.setup.user, &e.setup.userBox, "用户名", "admin")
					a.embyField(c, "emby-setup-pass", &e.setup.pass, &e.setup.passBox, "密码", "")
					if a.embyToggle(c, "emby-setup-insecure", "忽略证书校验（自签名 HTTPS）", e.setup.insecure) {
						e.setup.insecure = !e.setup.insecure
					}
				}
				if e.setup.err != "" {
					ui.Text(c, tl(e.setup.err)).FontSize(12.5).TextColor(pal.accent).MaxLines(3)
				}
				if !e.signedIn() {
					ui.Row(c.Key("emby-setup-acts")).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
						label := "连接"
						if e.setup.busy {
							label = "连接中…"
						}
						if !e.setup.busy && tvPrimaryButton(c, "emby-connect", label, 38) {
							e.setup.infoGen++
							a.embyLogin()
						}
						qc := "快速连接"
						if e.quickOn {
							qc = "取消快速连接"
						}
						if a.embyGhostButton(c, "emby-quick", qc, iconSpark) {
							a.embyStartQuickConnect()
						}
					})
					if e.quickOn && e.quick.Code != "" {
						ui.Column(c.Key("emby-quick-box")).Gap(4).Padding(10, 12).Radius(10).
							Background(pal.pillBg).Border(1, pal.pillBorder).Children(func() {
							ui.Text(c, tl("在已登录的 Emby 里输入这个代码，或打开 quickconnect 页面")).FontSize(12).TextColor(pal.muted).MaxLines(2)
							ui.Text(c, tl(e.quick.Code)).FontSize(26).FontWeight(700).TextColor(pal.accent)
						})
					}
				} else {
					ui.Row(c.Key("emby-signed-acts")).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
						if a.embyGhostButton(c, "emby-rescan", "重新搜索服务器", iconRefresh) {
							a.embyScan()
						}
						if a.embyTextAction(c, "emby-signout", "退出登录") {
							a.embySignOut()
						}
					})
				}
				if e.setup.info.ServerName != "" {
					ui.Text(c, tl("服务器："+e.setup.info.ServerName+" · "+e.setup.info.Version)).FontSize(12).TextColor(pal.faint).SingleLine()
				}
			})
		})
		a.embySourcesSettings(c)
	})
}

// embySourcesSettings is where the sites that know a film better than the
// server does are turned on: TMDB for artwork and episode lists, Douban for the
// Chinese name, 伪射手 for subtitle files, and the folder ffmpeg lives in.
func (a *app) embySourcesSettings(c *ui.Context) {
	e := a.emby
	ui.Column(c.Key("emby-sources")).Gap(10).Padding(14, 14, 14, 14).Radius(appleRPanel).
		Background(pal.raised).Border(1, pal.hairline).Children(func() {
		ui.Text(c, tl("影片信息与字幕来源")).FontSize(appleHeadline).FontWeight(700).TextColor(pal.strong)
		ui.Text(c, tl("服务器没有的封面、中文名、剧照和字幕，从这里补。填了才用，不填不影响播放。")).
			FontSize(appleCaption).TextColor(pal.faint).MaxLines(2)
		// TMDB
		ui.Text(c, tl("TMDB API Key")).FontSize(appleCaption).TextColor(pal.faint)
		keyBox := ui.Handle{}
		a.embyFieldEl(c, "emby-tmdb-key", &a.embyTMDBKey, &keyBox, "v3 key 或 v4 token")
		ui.Text(c, tl("TMDB 地址（官方不通时填镜像）")).FontSize(appleCaption).TextColor(pal.faint)
		baseBox := ui.Handle{}
		a.embyFieldEl(c, "emby-tmdb-base", &a.embyTMDBBase, &baseBox, "https://api.themoviedb.org")
		ui.Text(c, tl("TMDB 语言")).FontSize(appleCaption).TextColor(pal.faint)
		langBox := ui.Handle{}
		if a.embyTMDBLang == "" {
			a.embyTMDBLang = "zh-CN"
		}
		a.embyFieldEl(c, "emby-tmdb-lang", &a.embyTMDBLang, &langBox, "zh-CN")
		if a.embyToggle(c, "emby-douban", "豆瓣（中文名与豆瓣评分）", a.embyDouban) {
			a.embyDouban = !a.embyDouban
			a.saveSettings()
		}
		if a.embyToggle(c, "emby-shooter", "伪射手（中文字幕）", a.embyShooter) {
			a.embyShooter = !a.embyShooter
			a.saveSettings()
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if tvPrimaryButton(c, "emby-sources-save", "保存并识别", 32) {
				a.embyApplySources()
			}
			ui.Text(c, tl(embySourcesNote(e))).FontSize(appleCaption).TextColor(pal.faint).
				Grow(1).MinWidth(0).SingleLine()
		})
		// The decoder: the system's engine by default, which decodes on the
		// graphics card and plays the film's own sound; ffmpeg for the films
		// it will not read, at the cost of a slower picture.
		if !e.ffLineOn {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			e.ffLine = media.FFmpegVersion(ctx)
			cancel()
			e.ffLineOn = true
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("解码器")).FontSize(appleCaption).TextColor(pal.faint).Width(70)
			ui.Text(c, tl(onOff(a.embyFFmpeg, "ffmpeg", "系统解码"))).FontSize(appleCaption).
				FontWeight(600).TextColor(pal.muted).SingleLine()
		})
		if a.embyToggle(c, "emby-ffmpeg", "用 ffmpeg 解码（能读更多容器，画面慢一些）", a.embyFFmpeg) {
			a.embyFFmpeg = !a.embyFFmpeg
			a.saveSettings()
		}
		if a.embyFFmpeg {
			line := "未找到 ffmpeg：把 ffmpeg.exe 与 ffprobe.exe 放进程序的 ffmpeg 文件夹"
			if e.ffLine != "" {
				line = e.ffLine
			}
			ui.Text(c, tl(line)).FontSize(appleCaption).
				TextColor(onOff(e.ffLine != "", pal.faint, pal.accent)).SingleLine()
		}
	})
}

// embyApplySources takes the key and the switches as saved, and makes the
// pages look every film up again when the key changed: a match found with one
// key is not the answer another key would give.
func (a *app) embyApplySources() {
	e := a.emby
	a.saveSettings()
	if e == nil {
		return
	}
	key := strings.TrimSpace(a.embyTMDBKey)
	if key != e.tmdbUsed {
		if e.matches != nil {
			e.matches.clear()
		}
		e.matchFailed = map[string]bool{}
		e.gallery = map[string][]meta.TMDBImage{}
		e.matchErr = ""
		e.tmdbUsed = key
	}
	e.mt = a.metaClient()
	e.ffLine, e.ffLineOn = "", false
}

// embySourcesNote says what the key is doing right now.
func embySourcesNote(e *embyApp) string {
	if e == nil || e.mt == nil || !e.mt.TMDBReady() {
		return "还没填密钥：填上后详情页会补中文片名、剧照与评分"
	}
	if e.matchErr != "" {
		return "TMDB 出错：" + e.matchErr
	}
	done, total := 0, 0
	if e.matches != nil {
		e.matches.mu.Lock()
		done = len(e.matches.m)
		e.matches.mu.Unlock()
	}
	total = done
	return fmt.Sprintf("已识别 %d 部", total)
}

// embyDiscovery lists the servers the LAN answered.
func (a *app) embyDiscovery(c *ui.Context, e *embyApp) {
	ui.Column(c.Key("emby-discovery")).Gap(6).Children(func() {
		ui.Row(c.Key("emby-discovery-head")).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("局域网内的服务器")).FontSize(12).FontWeight(600).TextColor(pal.muted)
			ui.Spacer(c)
			label := "搜索"
			if e.scanning {
				label = "搜索中…"
			}
			if a.embyTextAction(c, "emby-scan", label) && !e.scanning {
				a.embyScan()
			}
		})
		if len(e.found) == 0 {
			if !e.scanning {
				ui.Text(c, tl("没有找到，可以直接填写地址")).FontSize(11.5).TextColor(pal.faint)
			}
			return
		}
		ui.Column(c.Key("emby-discovery-list")).Gap(4).Children(func() {
			for i, s := range e.found {
				s := s
				if a.embyServerRow(c, fmt.Sprintf("emby-found:%d:%s", i, s.Address), s) {
					e.setup.server = s.Address
				}
			}
		})
	})
}

func (a *app) embyServerRow(c *ui.Context, key string, s emby.Server) bool {
	b := ui.ButtonBase(c.Key(key)).Row().Height(40).Padding(0, 12).Gap(8).Radius(9).AlignItems(ui.Center).FocusRing(false).
		Label(tl(s.Name))
	b.Background(onOff(b.Hovered(), pal.hover, pal.pillBg)).Border(1, pal.pillBorder)
	b.Children(func() {
		ui.Icon(c, iconGlobe).Size(15, 15).TextColor(pal.muted)
		ui.Text(c, tl(embyFirstNonEmpty(s.Name, s.Address))).FontSize(12.5).FontWeight(600).TextColor(pal.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		ui.Text(c, tl(s.Address)).FontSize(11).TextColor(pal.faint).SingleLine()
	})
	return b.Clicked()
}

func (a *app) embyField(c *ui.Context, key string, value *string, box *ui.Handle, label, placeholder string) {
	ui.Column(c.Key(key + "-wrap")).Gap(4).Children(func() {
		ui.Text(c, tl(label)).FontSize(12).FontWeight(600).TextColor(pal.muted)
		a.embyFieldEl(c, key, value, box, placeholder)
	})
}

func (a *app) embyFieldEl(c *ui.Context, key string, value *string, box *ui.Handle, placeholder string) ui.Element {
	focused := c.Focused(*box)
	row := ui.Row(c.Key(key+"-field")).Height(36).Radius(9).Padding(0, 10).AlignItems(ui.Center).
		Background(onOff(focused, pal.searchFocus, pal.searchTint)).
		Border(1, onOff(focused, pal.focusBorder, pal.searchBorder))
	row.Children(func() {
		in := ui.TextInputBase(c.Key(key), value).Bind(box).Grow(1).MinWidth(0).Placeholder(tl(placeholder)).FontSize(13.5)
		if key == "emby-setup-pass" {
			in.Password()
		}
	})
	return row
}

func (a *app) embyToggle(c *ui.Context, key, label string, on bool) bool {
	b := ui.ButtonBase(c.Key(key)).Row().AlignItems(ui.Center).Gap(7).Height(28).FocusRing(false).Label(tl(label))
	b.Children(func() {
		box := ui.Box(c).Width(16).Height(16).Radius(4).Border(1, onOff(on, pal.accent, pal.pillBorder)).
			Background(onOff(on, pal.accent, ui.Transparent))
		box.Children(func() {
			if on {
				ui.Icon(c, iconCheck).Size(11, 11).TextColor(white)
			}
		})
		ui.Text(c, tl(label)).FontSize(12.5).TextColor(pal.muted).SingleLine()
	})
	return b.Clicked()
}

func (a *app) embyGhostButton(c *ui.Context, key, label string, icon *ui.SVG) bool {
	b := ui.ButtonBase(c.Key(key)).Height(38).PaddingX(14).Gap(6).Radius(19).AlignItems(ui.Center).FocusRing(false).Label(tl(label))
	b.Background(onOff(b.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
		ui.Icon(c, icon).Size(14, 14).TextColor(pal.text)
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine()
	})
	return b.Clicked()
}

func (a *app) embyTextAction(c *ui.Context, key, label string) bool {
	b := ui.ButtonBase(c.Key(key)).Height(28).PaddingX(8).Radius(7).Center().FocusRing(false).Label(tl(label))
	if b.Hovered() {
		b.Background(pal.hover)
	}
	b.Children(func() {
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(500).TextColor(onOff(b.Hovered(), pal.accent, pal.muted)).SingleLine()
	})
	return b.Clicked()
}

func (a *app) embyErrorCard(c *ui.Context, key, msg string, retry func()) {
	a.rrErrorBanner(c, "emby-"+key, msg, retry)
}

// embyPlayDetail plays the detail page's item, from its episodes when it is
// one of them.
func (a *app) embyPlayDetail() {
	e := a.emby
	if e == nil {
		return
	}
	it := e.detail.item
	if len(e.detail.episodes) > 0 {
		idx := 0
		for i, ep := range e.detail.episodes {
			if ep.ID == it.ID {
				idx = i
				break
			}
			if p := ep.Position(); p > 0 && (ep.Duration() == 0 || p < ep.Duration()-embyHeadsUp) {
				idx = i // the first one not finished
				break
			}
		}
		a.embyPlayFromDetail(idx)
		return
	}
	a.embyPlay(it, emby.Item{}, nil, -1, it.Position())
}

// embyPlayFromDetail plays episode idx of the detail page's list.
func (a *app) embyPlayFromDetail(idx int) {
	e := a.emby
	if e == nil || len(e.detail.episodes) == 0 {
		return
	}
	if idx < 0 || idx >= len(e.detail.episodes) {
		idx = 0
	}
	ep := e.detail.episodes[idx]
	resume := ep.Position()
	if left := ep.Duration() - resume; left > 0 && left < embyHeadsUp*2 {
		resume = 0
	}
	a.embyPlay(ep, e.detail.item, e.detail.episodes, idx, resume)
}

func embyItemMeta(it emby.Item) string {
	parts := make([]string, 0, 5)
	if it.ProductionYear > 0 {
		parts = append(parts, fmt.Sprint(it.ProductionYear))
	}
	if d := it.Duration(); d > 0 {
		parts = append(parts, embyDurationText(d))
	}
	if it.CommunityRating > 0 {
		parts = append(parts, fmt.Sprintf("%.1f 分", it.CommunityRating))
	}
	if it.OfficialRating != "" {
		parts = append(parts, it.OfficialRating)
	}
	if n := it.RecursiveItemCount; n > 0 {
		parts = append(parts, fmt.Sprintf("%d 集", n))
	}
	return strings.Join(parts, " · ")
}
