package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

// M1: fade the lower edge into the page while leaving the upper art visible.
func embyRexBackdropShade(c *ui.Context) {
	ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).LinearGradient(ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
		{Color: ui.RGBA(0, 0, 0, .52), At: 0}, {Color: ui.RGBA(0, 0, 0, .12), At: .42}, {Color: ui.Transparent, At: .66},
	}})
	ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).LinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{Color: ui.RGBA(0, 0, 0, .34), At: 0}, {Color: ui.RGBA(0, 0, 0, .02), At: .18}, {Color: ui.RGBA(0, 0, 0, .22), At: .45},
		{Color: ui.RGBA(0, 0, 0, .86), At: .76}, {Color: embyRexBg, At: 1},
	}})
}

func embyRexSpecs(card plugin.CatalogCard) string {
	var specs []string
	for _, badge := range card.Badges {
		if text := strings.TrimSpace(badge.Text); badge.Position == "top_left" && text != "" {
			specs = append(specs, text)
			if len(specs) == 2 {
				break
			}
		}
	}
	return strings.Join(specs, " · ")
}

func embyRexWorkMeta(c *ui.Context, prefix string, card plugin.CatalogCard) {
	meta, specs := embyRexMetaBase(card), embyRexSpecs(card)
	if mins := int(card.DurationSec / 60); mins > 0 && card.ContentKind != "boxset" {
		if meta != "" {
			meta += " · "
		}
		if mins >= 60 {
			meta += fmt.Sprintf("%dH %02dM", mins/60, mins%60)
		} else {
			meta += fmt.Sprintf("%dM", mins)
		}
	}
	if meta == "" && specs == "" {
		return
	}
	ui.Row(c.Key(prefix + ":work-meta")).AlignItems(ui.Center).Gap(9).Children(func() {
		if meta != "" {
			rawText(c, meta).FontSize(14).TextColor(ui.RGBA(255, 255, 255, .76)).SingleLine().Shrink(1).MinWidth(0)
		}
		if specs != "" {
			rawText(c, specs).FontSize(11).FontWeight(boldWeight(600)).Padding(3, 6).Radius(6).Background(ui.RGBA(255, 255, 255, .18)).TextColor(white).SingleLine().MaxWidth(128)
		}
	})
}

func embyRexHeroCards(p *pluginApp) []plugin.CatalogCard {
	if p == nil {
		return nil
	}
	var out []plugin.CatalogCard
	seen := map[string]bool{}
	for _, backdropOnly := range []bool{true, false} {
		for _, sec := range p.homeSections {
			switch sec.Type {
			case "chips", "resume", "nextup":
				continue
			}
			for _, card := range sec.Cards {
				if strings.EqualFold(card.ContentKind, "episode") || card.ContentKind == plugin.ContentKindList {
					continue
				}
				if strings.TrimSpace(card.BackdropURL) == "" && (backdropOnly || strings.TrimSpace(card.PosterURL) == "") {
					continue
				}
				id := pluginFirstNonEmpty(card.ID, card.Title)
				if id == "" || seen[id] {
					continue
				}
				seen[id] = true
				out = append(out, card)
				if len(out) == 7 {
					return out
				}
			}
		}
	}
	return out
}

func embyRexMetaBase(card plugin.CatalogCard) string {
	var parts []string
	if card.Year > 0 {
		parts = append(parts, strconv.Itoa(card.Year))
	}
	if len(card.Genres) > 0 {
		var gs []string
		for _, g := range card.Genres {
			if g = strings.TrimSpace(g); g != "" {
				gs = append(gs, g)
			}
			if len(gs) == 3 {
				break
			}
		}
		if len(gs) > 0 {
			parts = append(parts, strings.Join(gs, " / "))
		}
	}
	return strings.Join(parts, " · ")
}

func embyRexMeta(card plugin.CatalogCard) string {
	meta := embyRexMetaBase(card)
	rating := ""
	if card.TMDBRating != "" {
		rating = "TMDB " + card.TMDBRating
	} else if card.Score != "" && card.Score != "0" && card.Score != "0.0" {
		rating = "★ " + card.Score
	}
	if meta == "" {
		return rating
	}
	if rating == "" {
		return meta
	}
	return meta + " · " + rating
}

func (a *app) pluginEmbyRexHomeHero(c *ui.Context, p *pluginApp, innerW float32) {
	if p == nil || p.id != "emby" || innerW <= 0 {
		return
	}
	cards := embyRexHeroCards(p)
	if len(cards) == 0 {
		return
	}
	idx := p.rexHeroIndex % len(cards)
	if idx < 0 {
		idx = 0
	}
	card := cards[idx]
	card = p.bindPoster(card)
	ratingType := "movie"
	kind := strings.ToLower(card.ContentKind)
	if strings.Contains(kind, "series") || strings.Contains(kind, "tv") || strings.Contains(kind, "episode") {
		ratingType = "tv"
	}
	ratings := a.embyCardRatings(p, card.TMDBID, ratingType)
	if strings.TrimSpace(card.TMDBRating) != "" && (ratings == nil || ratings["tmdb"] == "") {
		if ratings == nil {
			ratings = map[string]string{}
		}
		ratings["tmdb"] = strings.TrimSpace(card.TMDBRating)
	}
	prefix := "pl-" + p.id + "-rex-hero"
	title := pluginFirstNonEmpty(card.TMDBTitle, card.Title, card.ID)
	btn := ui.ButtonBase(c.Key(prefix)).Width(innerW).Height(340).Radius(24).Clip().
		Background(pal.well).FocusRing(false).Label(rawStr(title))
	btn.Children(func() {
		if p.img != nil {
			bmp := p.img.getSized(card.BackdropURL, wideCoverEdge)
			if bmp == nil {
				bmp = p.img.getSized(card.PosterURL, wideCoverEdge)
			}
			if bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Transition(coverFadeFor(bmp))
			}
		}
		ui.Box(c.Key(prefix+":shade")).Absolute().Left(0).Right(0).Bottom(0).Height(200).
			Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.9), 180)
		ui.Column(c.Key(prefix + ":copy")).Absolute().Left(28).Right(28).Bottom(22).Gap(5).Children(func() {
			logoShown := false
			if logoURL := strings.TrimSpace(card.TitleLogoURL); logoURL != "" && p.img != nil {
				if bmp := p.img.getSized(logoURL, 480); bmp != nil {
					ui.Image(c.Key(prefix+":logo"), bmp).Width(320).Height(80).Fit(ui.Contain)
					logoShown = true
				}
			}
			if !logoShown {
				rawText(c, title).FontSize(36).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
			}
			if en := strings.TrimSpace(card.EnglishTitle); en != "" {
				rawText(c, en).FontSize(15).TextColor(ui.RGBA(255, 255, 255, 0.72)).SingleLine()
			}
			if meta := embyRexMeta(card); meta != "" {
				rawText(c, meta).FontSize(11.5).TextColor(ui.RGBA(255, 255, 255, 0.76)).SingleLine()
			}
			ui.Row(c.Key(prefix + ":actions")).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Row(c.Key(prefix + ":play")).Height(36).PaddingX(18).Radius(999).
					AlignItems(ui.Center).Background(ui.Hex("#FFFFFF")).Children(func() {
					ui.Text(c, "播放").FontSize(13).FontWeight(boldWeight(700)).
						TextColor(ui.Hex("#0A0A0A")).SingleLine()
				})
			})
			if len(ratings) > 0 {
				ui.Row(c.Key(prefix + ":ratings")).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
					if v := ratings["tmdb"]; v != "" {
						embyRatingBadge(c, "TMDB", v, ui.Hex("#01B4E4"))
					}
					if v := ratings["trakt"]; v != "" {
						embyRatingBadge(c, "Trakt", v, ui.Hex("#ED1C24"))
					}
					if v := ratings["rt-critics"]; v != "" {
						embyRatingBadge(c, "RT", v, ui.Hex("#FA320A"))
					}
					if v := ratings["rt-audience"]; v != "" {
						embyRatingBadge(c, "观众", v, ui.Hex("#F5A623"))
					}
				})
			}
			if desc := strings.TrimSpace(card.Description); desc != "" {
				rawText(c, desc).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.68)).MaxLines(2)
			}
		})
	})
	if btn.Clicked() {
		a.pluginOpenCardFor(p, card)
	}
	if len(cards) > 1 {
		ui.Row(c.Key(prefix + ":dots")).Gap(6).AlignItems(ui.Center).Children(func() {
			for i := range cards {
				i := i
				active := i == idx
				d := ui.ButtonBase(c.Key(fmt.Sprintf("%s:dot:%d", prefix, i))).Height(8).
					Width(onOff(active, float32(22), float32(8))).Radius(999).
					FocusRing(false).Background(onOff(active, white, ui.RGBA(255, 255, 255, 0.35))).
					Label("切换到第 " + strconv.Itoa(i+1) + " 个推荐")
				if d.Clicked() {
					p.rexHeroIndex = i
				}
			}
		})
	}
}

// pluginEmbyRexFilterPill is the M2 filter / sort option pill. It keeps the
// pluginPill click contract while using the full-radius Rex capsule.
func (a *app) pluginEmbyRexFilterPill(c *ui.Context, key, label string, active bool) bool {
	btn := ui.ButtonBase(c.Key(key)).Height(28).PaddingX(12).Radius(999).Center().Label(tl(label))
	bg, tc := pal.pillBg, pal.muted
	switch {
	case active:
		bg, tc = pal.strong, pal.bg
		btn.Border(1, pal.strong)
	case btn.Hovered():
		bg, tc = pal.pillHoverBg, pal.text
		btn.Border(1, pal.pillBorder)
	default:
		btn.Border(1, pal.pillBorder)
	}
	weight := 500
	if active {
		weight = 700
	}
	btn.Background(bg).Children(func() {
		ui.Text(c, tl(label)).FontSize(12.5).FontWeight(boldWeight(weight)).TextColor(tc).SingleLine()
	})
	return btn.Clicked()
}

// pluginEmbyRexLibraryHead adds the Rex library masthead before the generic
// filter bar and poster grid. The generic catalog grid/filter logic stays in
// place, so this is an incremental native slice rather than a replacement.
func (a *app) pluginEmbyRexLibraryHead(c *ui.Context, p *pluginApp) {
	if p == nil || p.id != "emby" {
		return
	}
	prefix := "pl-" + p.id + "-rex-lib"
	count := len(p.catalog.items)
	ui.Column(c.Key(prefix + ":head")).Gap(2).Children(func() {
		ui.Row(c.Key(prefix + ":title-row")).Gap(10).AlignItems(ui.Baseline).Children(func() {
			rawText(c, "影视库").FontSize(30).FontWeight(boldWeight(700)).TextColor(pal.strong).SingleLine()
			rawText(c, "Library").FontSize(15).TextColor(pal.muted).SingleLine()
		})
		sub := "来自 HomeNAS · Emby 媒体库"
		if count > 0 {
			sub = "共 " + strconv.Itoa(count) + " 部 · " + sub
		}
		rawText(c, sub).FontSize(12).TextColor(pal.muted).SingleLine()
	})
}

// pluginEmbyRexSectionHead is the shelf heading on the M1 home. It keeps the
// same click contract as pluginSectionHead: true means "查看全部" was chosen.
func (a *app) pluginEmbyRexSectionHead(c *ui.Context, key, title, action string) bool {
	clicked := false
	ui.Row(c.Key(key)).AlignItems(ui.Center).Padding(0, 2).Children(func() {
		rawText(c, title).FontSize(22).FontWeight(boldWeight(700)).TextColor(pal.strong).Grow(1).SingleLine()
		if action == "" {
			return
		}
		b := ui.ButtonBase(c.Key(key+":act")).Height(32).PaddingX(10).Radius(999).AlignItems(ui.Center).
			Border(1, pal.pillBorder).
			FocusRing(false).Label(tl(action))
		b.Background(onOff(b.Hovered(), pal.pillHoverBg, pal.pillBg))
		b.Children(func() {
			ui.Text(c, tl(action)).FontSize(12.5).FontWeight(boldWeight(600)).
				TextColor(onOff(b.Hovered(), pal.accent, pal.strong)).SingleLine()
		})
		clicked = b.Clicked()
	})
	return clicked
}

// pluginEmbyRexCatalogTabs renders the real dynamic Emby libraries as a Rex
// segmented pill row instead of the generic filter label. Selection still uses
// the existing channel switch + catalog reload path.
func (a *app) pluginEmbyRexCatalogTabs(
	c *ui.Context,
	p *pluginApp,
	barPrefix string,
	dynChs []plugin.ChannelSpec,
	activeCh plugin.ChannelSpec,
	hasDynCh bool,
) {
	ui.Row(c.Key(barPrefix + "-cat-channels")).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
		for _, ch := range dynChs {
			chItem := ch
			lbl := pluginFirstNonEmpty(chItem.Title, chItem.ID)
			selected := hasDynCh && activeCh.ID == chItem.ID
			btn := ui.ButtonBase(c.Key(fmt.Sprintf("%s-ch:%s", barPrefix, chItem.ID))).
				Height(36).PaddingX(16).Radius(999).AlignItems(ui.Center).FocusRing(false).Label(lbl)
			hovered := btn.Hovered()
			weight := 600
			if selected {
				weight = 700
			}
			btn.Background(onOff(selected, pal.strong, onOff(hovered, pal.pillHoverBg, pal.pillBg))).
				Border(1, onOff(selected, pal.strong, pal.pillBorder)).Children(func() {
				ui.Text(c, lbl).FontSize(13).FontWeight(boldWeight(weight)).
					TextColor(onOff(selected, pal.bg, pal.strong)).SingleLine().MaxWidth(pluginChipTextMax)
			})
			if btn.Clicked() && !selected {
				p.activeCatalogCh = chItem.ID
				p.resetCatalogFiltersForChannel(chItem)
				pluginResetScrollAndSticky(&p.catalog.scroll, &p.catalog.sticky)
				a.pluginLoadCatalogFor(p, false)
			}
		}
	})
}

func (a *app) pluginEmbyRexViewToggle(c *ui.Context, key, label string, active bool) bool {
	btn := ui.ButtonBase(c.Key(key)).Height(36).PaddingX(14).Radius(999).AlignItems(ui.Center).Label(label)
	hovered := btn.Hovered()
	weight := 500
	if active {
		weight = 700
	}
	btn.Background(onOff(active, pal.strong, onOff(hovered, pal.pillHoverBg, pal.pillBg))).
		Border(1, onOff(active, pal.strong, pal.pillBorder)).Children(func() {
		ui.Text(c, label).FontSize(12.5).FontWeight(boldWeight(weight)).
			TextColor(onOff(active, pal.bg, onOff(hovered, pal.text, pal.muted))).SingleLine()
	})
	return btn.Clicked()
}

// pluginEmbyRexLibraryToolbar is the M2 toolbar: a real search entry that
// focuses the existing plugin search box, plus a working poster/list toggle.
func (a *app) pluginEmbyRexLibraryToolbar(c *ui.Context, p *pluginApp) {
	if p == nil || p.id != "emby" {
		return
	}
	prefix := "pl-" + p.id + "-rex-toolbar"
	ui.Column(c.Key(prefix)).Gap(8).Children(func() {
		ui.Row(c.Key(prefix + ":main")).Gap(8).AlignItems(ui.Center).Children(func() {
			search := ui.ButtonBase(c.Key(prefix+":search")).Height(40).Grow(1).MaxWidth(460).Radius(12).
				PaddingX(14).AlignItems(ui.Center).FocusRing(false).Label(tl("搜索影视库")).
				Background(pal.searchTint).Border(1, pal.searchBorder)
			search.Children(func() {
				rawText(c, tl("搜索影视库")).FontSize(13).TextColor(pal.muted).SingleLine()
			})
			if search.Clicked() {
				p.searchBox.RequestFocus(c)
			}
			if a.pluginEmbyRexViewToggle(c, prefix+":poster", "海报", !p.rexListView) {
				p.rexListView = false
			}
			if a.pluginEmbyRexViewToggle(c, prefix+":list", "列表", p.rexListView) {
				p.rexListView = true
			}
		})

		var sortGroup plugin.FilterGroup
		for _, fg := range p.catalogFilterGroups() {
			if fg.Key == "sort" {
				sortGroup = fg
				break
			}
		}
		if sortGroup.Key != "" {
			curVal := p.catFilters[sortGroup.Key]
			ui.Row(c.Key(prefix + ":sort")).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Text(c, tl("排序")).FontSize(12.5).FontWeight(boldWeight(600)).TextColor(pal.faint).Margin(0, 4, 0, 0)
				for _, opt := range sortGroup.Options {
					o := opt
					if a.pluginEmbyRexFilterPill(c, prefix+":sort:"+o.Value, o.Label, curVal == o.Value) && curVal != o.Value {
						p.catFilters[sortGroup.Key] = o.Value
						pluginResetScrollAndSticky(&p.catalog.scroll, &p.catalog.sticky)
						a.pluginLoadCatalogFor(p, false)
					}
				}
			})
		}

		if len(p.catalog.items) > 0 || p.catalog.loaded {
			page := p.catalog.page
			if page < 1 {
				page = 1
			}
			status := fmt.Sprintf("已加载 %d 部 · 当前页 %d", len(p.catalog.items), page)
			if p.catalog.hasMore && p.catalog.loading {
				status += " · 加载中"
			}
			rawText(c, status).FontSize(12).TextColor(pal.muted).SingleLine()
		}
	})
}

// pluginEmbyRexListView is the native list layout for M2. It reuses the same
// catalog cards, history-bound covers and pluginOpenCardFor click path as the
// poster wall.
func (a *app) pluginEmbyRexListView(c *ui.Context, p *pluginApp, items []plugin.CatalogCard) {
	prefix := "pl-" + p.id + "-rex-list"
	ui.Column(c.Key(prefix)).Gap(8).Children(func() {
		for i, raw := range items {
			card := p.bindPoster(raw)
			key := fmt.Sprintf("%s:%d:%s", prefix, i, card.ID)
			title := pluginFirstNonEmpty(card.Title, card.ID)
			btn := ui.ButtonBase(c.Key(key)).FillWidth().Height(56).Padding(7, 12).Gap(12).
				Radius(8).AlignItems(ui.Center).Label(title)
			hovered := btn.Hovered()
			btn.Background(onOff(hovered, pal.hover, pal.raised)).Border(1, pal.cardBorder).Children(func() {
				a.pluginSmallCover(c, p, pluginFirstNonEmpty(card.BackdropURL, card.PosterURL), 70, 42)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
					rawText(c, title).FontSize(14).FontWeight(boldWeight(600)).
						TextColor(onOff(hovered, pal.accent, pal.strong)).SingleLine()
					sub := pluginCardSubline(card)
					if sub == "" {
						sub = embyRexMetaBase(card)
					}
					if sub != "" {
						rawText(c, sub).FontSize(12).TextColor(pal.muted).SingleLine()
					}
				})
				rating := strings.TrimSpace(card.TMDBRating)
				if rating == "" && card.Score != "" && card.Score != "0" && card.Score != "0.0" {
					rating = card.Score
				}
				if rating != "" {
					ui.Text(c, "★ "+rating).FontSize(12).FontWeight(boldWeight(600)).
						TextColor(ui.Hex("#FFC700")).SingleLine()
				}
			})
			if btn.Clicked() {
				a.pluginOpenCardFor(p, card)
			}
		}
	})
}
