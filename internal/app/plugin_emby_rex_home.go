package app

import (
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo/ui"
)

// The public home has a fixed editorial vocabulary. Native library names,
// provider marketing copy and the names of genres cannot create extra rows.
var embyHomeRows = []struct {
	id, title string
	style     embyRexCardStyle
}{
	{"resume", "继续观看", rexWatch}, {"now-playing", "正在热映", rexPoster}, {"on-air", "正在播出", rexLandscape},
	{"immersive", "沉浸探索", rexFeature}, {"weekly", "本周趋势", rexList}, {"anime-today", "今日动漫", rexWall},
	{"person", "热门人物", ""}, {"network", "播出平台", ""}, {"genre", "分类浏览", ""}, {"studio", "电影公司", ""},
}

type embyHomeProjection struct {
	sections    map[string]plugin.FeedSection
	facets      map[string][]plugin.EmbyHomeFacet
	pending     map[string]bool
	unavailable map[string]bool
	localCinema bool
}

type embyHomeViewCache struct {
	revision         uint64
	batches, baseLen int
	day              string
	until            time.Time
	view             embyHomeProjection
}

func embyHomeOrder(day string, card plugin.CatalogCard) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(day + "|" + pluginFirstNonEmpty(card.WorkID, card.ID)))
	return h.Sum32()
}

func embyHomeProject(base []plugin.FeedSection, matched map[string]plugin.FeedSection, facets embyHomeFacetCache, day string) embyHomeProjection {
	out := embyHomeProjection{sections: map[string]plugin.FeedSection{}, pending: map[string]bool{}, unavailable: map[string]bool{}}
	var works, resume, next, explore []plugin.CatalogCard
	for _, sec := range base {
		if sec.Type == "chips" || sec.Type == "librarylist" {
			continue
		}
		for _, card := range sec.Cards {
			if card.ID == "" || strings.HasPrefix(card.ID, "rex-external:") || card.ContentKind == plugin.ContentKindList {
				continue
			}
			works = append(works, card)
			switch sec.Type {
			case "resume":
				resume = append(resume, card)
			case "nextup":
				next = append(next, card)
			default:
				if card.ContentKind != "episode" && card.ContentKind != "season" {
					explore = append(explore, card)
				}
			}
		}
	}
	works = append(works, facets.works...)
	explore = append(explore, facets.works...)
	// A deterministic daily mix, not a chronological Latest list with a new
	// caption. A real landscape and synopsis make better immersive features.
	sort.SliceStable(explore, func(i, j int) bool {
		x, y := explore[i], explore[j]
		if (x.BackdropURL != "") != (y.BackdropURL != "") {
			return x.BackdropURL != ""
		}
		if (x.Description != "") != (y.Description != "") {
			return x.Description != ""
		}
		return embyHomeOrder(day, x) < embyHomeOrder(day, y)
	})
	// Allocate the most specific timed shelf first (today's animation is also
	// on air). Display order is independent of this de-duplication priority.
	priority := []string{"resume", "anime-today", "now-playing", "on-air", "weekly", "immersive"}
	sections := make([]plugin.FeedSection, 0, len(priority))
	for _, id := range priority {
		section := matched[id]
		section.ID = "home:" + id
		switch id {
		case "resume":
			section.Type = "resume"
			section.Cards = append(resume, next...)
		case "immersive":
			section.Type = "immersive"
			section.Cards = explore
		default:
			works = append(works, section.Cards...)
		}
		sections = append(sections, section)
	}
	for i, sec := range embyRexDedupeSections(sections, nil) {
		if priority[i] == "immersive" && len(sec.Cards) > 24 {
			sec.Cards = sec.Cards[:24]
		}
		out.sections[priority[i]] = sec
	}
	out.facets = embyHomeFacetIndex(facets.rows, works)
	return out
}

func (s *embyRexEnhancementState) homeProjection(p *pluginApp) embyHomeProjection {
	// Rebuilding a large genre/people index and hashing all match requests on
	// every drag frame is wasteful. Authoritative events invalidate immediately.
	now := s.now()
	day := embyHomeDay(now)
	rev := s.viewRevision.Load()
	prev := s.viewCache
	if now.Before(prev.until) && prev.day == day && prev.revision == rev && prev.baseLen == len(p.homeSections) && prev.batches == p.rexHomeBatches {
		return prev.view
	}
	matched := map[string]plugin.FeedSection{}
	pending, failed := map[string]bool{}, map[string]bool{}
	localCinema := false
	if !s.disabled {
		for _, spec := range embyRexDefaultModules {
			shelf := s.moduleShelf(spec, false)
			section := s.librarySection(spec, shelf.Items, false)
			matched[spec.ID] = section
			pending[spec.ID] = shelf.Loading
			failed[spec.ID] = shelf.Error != ""
			if shelf.Source == "douban" && spec.ID == "now-playing" {
				localCinema = true
			}
			s.mu.Lock()
			library := s.libraryMatch
			s.mu.Unlock()
			if library != nil {
				library.mu.Lock()
				if e := library.entries[spec.ID]; e != nil {
					pending[spec.ID] = pending[spec.ID] || e.Loading
					failed[spec.ID] = failed[spec.ID] || e.Error != ""
				}
				library.mu.Unlock()
			}
		}
	}
	cache := s.facetSnapshot(min(32, max(4, p.rexHomeBatches*4)))
	out := embyHomeProject(p.homeSections, matched, cache, embyHomeDay(s.now()))
	out.pending, out.unavailable, out.localCinema = pending, failed, localCinema
	for _, kind := range []string{"person", "genre", "network", "studio"} {
		out.pending[kind] = cache.loading
	}
	s.viewCache = embyHomeViewCache{revision: rev, batches: p.rexHomeBatches, baseLen: len(p.homeSections), day: day, until: now.Add(2 * time.Second), view: out}
	return out
}

type embyHomeSelection struct {
	open    bool
	facet   plugin.EmbyHomeFacet
	network *embyRexModuleSpec
}

func (a *app) embyRexModuleHome(c *ui.Context, p *pluginApp, width float32) {
	if p == nil || !p.homeLoaded {
		return
	}
	s := a.embyRexEnhancements(p)
	if s == nil {
		return
	}
	model := s.homeProjection(p)
	if len(p.homeSections) == 0 || len(p.homeSections) == 1 && len(p.homeSections[0].Cards) == 0 {
		hasData := false
		for _, sec := range model.sections {
			hasData = hasData || len(sec.Cards) > 0
		}
		if !hasData {
			return
		}
	}
	a.embyHomeRender(c, p, s, model, width)
}

func (a *app) embyHomeRender(c *ui.Context, p *pluginApp, s *embyRexEnhancementState, model embyHomeProjection, width float32) {
	key := fmt.Sprintf("pl-emby:editorial:%d:%d", p.rexAccountGen, p.homeGen)
	root := ui.Column(c.Key(key)).Width(width).Gap(29)
	choice := ui.Local(root, "selection", func() embyHomeSelection { return embyHomeSelection{} })
	root.Children(func() {
		for _, row := range embyHomeRows {
			rowKey := key + ":" + row.id
			if row.style != "" {
				sec := model.sections[row.id]
				sec.Title = tl(row.title)
				if len(sec.Cards) == 0 {
					// No empty sections in disconnected/test-only feeds. Keep a
					// concise state for scheduled sections of a connected library.
					if s.disabled || len(p.homeSections) == 0 || len(p.homeSections) == 1 && len(p.homeSections[0].Cards) == 0 {
						continue
					}
					note := "本库暂无匹配作品"
					if row.id == "resume" {
						note = "暂无观看进度"
					} else if model.pending[row.id] {
						note = "正在匹配媒体库…"
					} else if model.unavailable[row.id] {
						note = "暂未取得片单"
					}
					embyHomeQuietRow(c, rowKey, row.title, note)
					continue
				}
				style := row.style
				if row.id == "anime-today" && len(sec.Cards) < 5 {
					style = rexPoster
				}
				if row.id == "immersive" && sec.Cards[0].BackdropURL == "" {
					style = rexPoster
				}
				if row.id == "now-playing" && model.localCinema {
					sec.Title += "  ·  " + tl("北京院线")
				}
				a.pluginEmbyRexHomeSectionWithScroll(c, p, rowKey, sec, width, false, &p.homeScroll, style)
				continue
			}
			facets := model.facets[row.id]
			if row.id == "network" && !s.disabled {
				facets = embyHomePlatformChoices(facets)
			}
			if row.id == "studio" && len(facets) == 0 && !s.disabled && !model.pending["studio"] {
				for _, company := range embyHomeCompanies {
					facets = append(facets, plugin.EmbyHomeFacet{Kind: "studio", ID: "company:" + company.key, Name: company.name})
				}
			}
			if len(facets) == 0 {
				if !s.disabled && len(p.homeSections) > 0 {
					embyHomeQuietRow(c, rowKey, row.title, onOff(model.pending[row.id], "正在整理…", "媒体库未提供关联资料"))
				}
				continue
			}
			a.embyHomeFacetRail(c, p, rowKey, row.title, row.id, facets, width, choice)
		}
	})
	if choice.open {
		a.embyHomeFacetDialog(c, p, s, key, choice)
	}
}

func embyHomeQuietRow(c *ui.Context, key, title, note string) {
	ui.Row(c.Key(key)).FillWidth().MinHeight(38).Gap(14).AlignItems(ui.Center).Wrap().Children(func() {
		ui.Text(c, tl(title)).FontSize(19).FontWeight(650).TextColor(white)
		ui.Text(c, tl(note)).FontSize(12).TextColor(embyRexMuted)
	})
}

// No rank numbers: this is the subset of the weekly chart available in
// the user's library. Removing unmatched entries changes the ordinal rank.
func embyHomeWeeklyGroup(c *ui.Context, p *pluginApp, key string, cards []plugin.CatalogCard, g embyRexCardGeometry, drag *embyRexRailState, open func(plugin.CatalogCard)) {
	panel := ui.Column(c.Key(key)).Width(g.width).Padding(10).Gap(4).Radius(17).Background(embyRexSurface).Border(1, embyRexBorder)
	drag.Bind(panel)
	panel.Children(func() {
		for i, raw := range cards {
			card := p.bindPoster(raw)
			b := embyRexCardButton(c, fmt.Sprintf("%s:row:%d", key, i), card.Title, g.width-20, 72, 10)
			b.Row().AlignItems(ui.Center).Gap(12).PaddingX(6).Background(onOff(b.Hovered(), embyRexSurface2, ui.Transparent)).Children(func() {
				if card.BackdropURL != "" {
					embyRexArtwork(c, p, "wide", card, true, 94, 54, 8)
				} else {
					embyRexArtwork(c, p, "poster", card, false, 42, 63, 6)
				}
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).Children(func() {
					rawText(c, card.Title).FontSize(14).FontWeight(650).TextColor(white).SingleLine()
					rawText(c, embyRexMetaBase(card)).FontSize(11).TextColor(embyRexMuted).SingleLine()
				})
				embyRexCardRating(c, card, 12)
			})
			if drag.Clicked(b) {
				open(card)
			}
		}
	})
}

func embyHomePlatformChoices(real []plugin.EmbyHomeFacet) []plugin.EmbyHomeFacet {
	out := append([]plugin.EmbyHomeFacet(nil), real...)
	seen := map[string]bool{}
	for _, f := range real {
		seen[platformLogoKey(f.Name)] = true
	}
	for _, n := range embyHomeNetworks {
		if !seen[platformLogoKey(n.name)] {
			out = append(out, plugin.EmbyHomeFacet{Kind: "network", Name: n.name, ID: "browse:" + n.key})
		}
	}
	return out
}

func (a *app) embyHomeFacetRail(c *ui.Context, p *pluginApp, key, title, kind string, items []plugin.EmbyHomeFacet, width float32, choice *embyHomeSelection) {
	ui.Column(c.Key(key)).Width(width).Gap(13).Children(func() {
		ui.Text(c, tl(title)).FontSize(onOff(width < 560, float32(19), 23)).FontWeight(700).TextColor(white)
		scale := embyRexCardScale(a.embyRexDisplay.Size)
		w, h := float32(180), float32(104)
		switch kind {
		case "person":
			w, h = 116, 148
		case "genre":
			w, h = 180, 96
		case "studio":
			w, h = 224, 128
		}
		w, h = max(1, min(width-6, w*scale)), h*scale
		rail, drag := embyRexRail(c, key+":rail", &p.homeScroll)
		rail.Height(h + 6).Gap(14).Padding(3).Children(func() {
			for i, f := range items {
				b := embyRexCardButton(c, key+":"+f.ID, f.Name, w, h, 16)
				if kind != "person" {
					b.Clip().Background(embyRexSurface).Border(1, onOff(b.Hovered(), embyRexBorderHi, embyRexBorder))
				}
				b.Column().Center().Gap(7).Children(func() {
					switch kind {
					case "person":
						size := max(1, min(w-6, h-34))
						ui.Box(c).Size(size, size).Radius(size / 2).Clip().Center().Background(embyRexSurface2).Children(func() {
							if p.img != nil && f.ImageURL != "" {
								if bmp := p.img.getSized(f.ImageURL, 192); bmp != nil {
									ui.Image(c, bmp).Size(size, size).Fit(ui.Cover)
									return
								}
							}
							if name := []rune(f.Name); len(name) > 0 {
								rawText(c, string(name[0])).FontSize(28).TextColor(embyRexMuted)
							}
						})
						rawText(c, f.Name).FontSize(13).TextColor(white).MaxWidth(w - 4).SingleLine()
					case "network":
						bmp := embyPlatformLogoBitmap(f.Name)
						if bmp == nil && p.img != nil && f.ImageURL != "" {
							bmp = p.img.getSized(f.ImageURL, 200)
						}
						if bmp != nil {
							ui.Image(c, bmp).Width(w * .69).Height(h * .46).Fit(ui.Contain).Label(rawStr(f.Name))
						} else {
							rawText(c, f.Name).FontSize(17).FontWeight(650).TextColor(white).MaxWidth(w - 18).MaxLines(2)
						}
					case "genre":
						palette := []string{"#275451", "#44406A", "#69384B", "#523E26", "#204368", "#373F54"}
						ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Gradient(ui.Hex(palette[i%len(palette)]), ui.Hex("#151722"), 135)
						if len(f.Cards) > 0 && p.img != nil {
							if bmp := p.img.getSized(f.Cards[0].BackdropURL, wideCoverEdge); bmp != nil {
								ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Opacity(.4)
							}
						}
						ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).ZIndex(2).Center().Background(ui.RGBA(0, 0, 0, .22)).PassThrough().Children(func() {
							rawText(c, f.Name).FontSize(18).FontWeight(700).TextColor(white).MaxWidth(max(1, w-20)).SingleLine()
						})
					case "studio":
						if len(f.Cards) == 0 {
							ui.Icon(c, iconFilm).Size(26, 26).TextColor(embyRexMuted)
						} else {
							ui.Row(c).Height(h * .48).Gap(4).Children(func() {
								for _, card := range f.Cards[:min(3, len(f.Cards))] {
									embyRexArtwork(c, p, "studio:"+card.ID, card, false, h*.32, h*.48, 5)
								}
							})
						}
						rawText(c, f.Name).FontSize(14).FontWeight(600).TextColor(white).MaxWidth(w - 20).SingleLine()
					}
				})
				if drag.Clicked(b) {
					*choice = embyHomeSelection{open: true, facet: f}
					if kind == "studio" && len(f.Cards) == 0 {
						for _, company := range embyHomeCompanies {
							if f.ID == "company:"+company.key {
								spec := company.companySpec()
								choice.network = &spec
								break
							}
						}
					}
					if kind == "network" && len(f.Cards) == 0 {
						for _, n := range embyHomeNetworks {
							if f.ID == "browse:"+n.key {
								spec := n.spec()
								choice.network = &spec
								break
							}
						}
					}
				}
			}
		})
	})
}

func (a *app) embyHomeFacetDialog(c *ui.Context, p *pluginApp, s *embyRexEnhancementState, key string, choice *embyHomeSelection) {
	f := choice.facet
	loading, failed := false, false
	if spec := choice.network; spec != nil {
		e := s.moduleShelf(*spec, false)
		loading, failed = e.Loading, e.Error != ""
		if len(e.Items) > 0 {
			f.Cards = s.librarySection(*spec, e.Items, false).Cards
			if m := s.libraryMatch; m != nil {
				m.mu.Lock()
				if row := m.entries[spec.ID]; row != nil {
					loading, failed = row.Loading, row.Error != ""
				}
				m.mu.Unlock()
			}
		}
	}
	w, h := a.roomSize(c)
	panelW := max(float32(160), min(float32(848), w-30))
	ui.DialogBase(c.Key(key+":facet-dialog"), &choice.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .62))
		panel.Width(panelW).MaxHeight(h-30).Padding(20).Gap(14).Radius(22).Background(embyRexSurface).Border(1, embyRexBorderHi)
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			rawText(c, f.Name).FontSize(21).FontWeight(700).TextColor(white).Grow(1).Shrink(1).MinWidth(0).SingleLine()
			if iconButton(c.Key(key+":close-facet"), iconClose, 16, white, "关闭片单").Clicked() {
				choice.open = false
			}
		})
		if len(f.Cards) == 0 {
			note := "本库暂无匹配作品"
			if loading {
				note = "正在匹配媒体库…"
			} else if failed {
				note = "片单暂不可用，请检查数据接口"
			}
			ui.Text(c, tl(note)).FontSize(13).TextColor(embyRexMuted)
			if failed && choice.network != nil && a.embyRexActionButton(c, key+":retry-network", tl("重试")) {
				s.moduleShelf(*choice.network, true)
			}
			return
		}
		ui.Scroll(c.Key(key + ":facet:" + f.ID)).MaxHeight(max(float32(90), h-162)).Scrollbars(false).Gap(5).Children(func() {
			for _, card := range f.Cards {
				a.embyRexRow(c, p, key+":work:"+card.ID, card, "", func() { choice.open = false; a.pluginOpenCardFor(p, card) })
			}
		})
	})
}
