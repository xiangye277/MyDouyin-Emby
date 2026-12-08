package app

// A film's page, in the order a viewer reads it: the picture and the name, then
// what the film is, who made it, who is in it, what it looks like, and every
// fact the providers keep of it. TMDB answers nearly all of that in one call,
// which the match holds, so the page draws a whole film rather than a poster
// with a synopsis under it.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"douyin/internal/emby"
	"douyin/internal/meta"
	"github.com/egoist/mygo/ui"
)

// --- what a match knows, in the words a page draws ---

// embyDetailOf is the whole TMDB entry the match kept. A match written by an
// older build has none yet; the page then draws what the flat fields hold.
func embyDetailOf(m *embyMatch) *meta.Work {
	if m == nil {
		return nil
	}
	return m.Detail
}

func embyTaglineOf(m *embyMatch) string {
	if w := embyDetailOf(m); w != nil {
		return strings.TrimSpace(w.Tagline)
	}
	return ""
}

// embyStatusOf is where a series stands, in the words the page uses.
func embyStatusOf(m *embyMatch) string {
	w := embyDetailOf(m)
	if w == nil {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(w.Status)) {
	case "released":
		return "已上映"
	case "ended":
		return "已完结"
	case "returning series":
		return "连载中"
	case "in production":
		return "制作中"
	case "post production":
		return "后期制作"
	case "planned":
		return "计划中"
	case "canceled", "cancelled":
		return "已取消"
	case "pilot":
		return "试播集"
	}
	if w.Status == "" {
		return ""
	}
	return w.Status
}

// embyRuntimeOf is how long it runs: the server's own file first, which is what
// the viewer will sit through, and TMDB's when the server has no file.
func embyRuntimeOf(it emby.Item, m *embyMatch) time.Duration {
	if d := it.Duration(); d > 0 {
		return d
	}
	if w := embyDetailOf(m); w != nil {
		return w.Runtime
	}
	return 0
}

func embyCertOf(it emby.Item, m *embyMatch) string {
	if it.OfficialRating != "" {
		return it.OfficialRating
	}
	if w := embyDetailOf(m); w != nil {
		return w.Certification
	}
	return ""
}

func embyCountriesOf(m *embyMatch) []string {
	if w := embyDetailOf(m); w != nil {
		return w.CountryNames
	}
	return nil
}

func embyLanguagesOf(m *embyMatch) []string {
	if w := embyDetailOf(m); w != nil {
		return w.Languages
	}
	return nil
}

// embyCompaniesOf is who made it: the server's studios where it has them, and
// TMDB's production companies otherwise, which is nearly always.
func embyCompaniesOf(it emby.Item, m *embyMatch) []string {
	var out []string
	for _, s := range it.Studios {
		if name := strings.TrimSpace(s.Name); name != "" {
			out = append(out, name)
		}
	}
	if len(out) > 0 {
		return out
	}
	if w := embyDetailOf(m); w != nil {
		return w.Companies
	}
	return nil
}

func embyNetworksOf(m *embyMatch) []string {
	if w := embyDetailOf(m); w != nil {
		return w.Networks
	}
	return nil
}

func embyKeywordsOf(m *embyMatch) []string {
	if w := embyDetailOf(m); w != nil {
		return w.Keywords
	}
	return nil
}

func embyDirectorsOf(m *embyMatch) []string {
	if w := embyDetailOf(m); w != nil {
		return w.Directors
	}
	return nil
}

func embyCreatorsOf(m *embyMatch) []string {
	if w := embyDetailOf(m); w != nil {
		return w.Creators
	}
	return nil
}

func embyWritersOf(m *embyMatch) []string {
	if w := embyDetailOf(m); w != nil {
		return w.Writers
	}
	return nil
}

// embyOriginalOf is the name it was released under at home.
func embyOriginalOf(m *embyMatch) string {
	if m != nil && strings.TrimSpace(m.Original) != "" {
		return m.Original
	}
	if w := embyDetailOf(m); w != nil {
		return strings.TrimSpace(w.OriginalTitle)
	}
	return ""
}

func embyCastOf(m *embyMatch) []meta.Credit {
	if w := embyDetailOf(m); w != nil {
		return w.Cast
	}
	return nil
}

func embyTrailerOf(m *embyMatch) string {
	if w := embyDetailOf(m); w != nil {
		return w.Trailer
	}
	return ""
}

func embyRecommendsOf(m *embyMatch) []meta.Work {
	if w := embyDetailOf(m); w != nil {
		return w.Recommend
	}
	return nil
}

// embyReleaseOf is when it came out, or first aired.
func embyReleaseOf(m *embyMatch) time.Time {
	if w := embyDetailOf(m); w != nil && !w.FirstAir.IsZero() {
		return w.FirstAir
	}
	return time.Time{}
}

// embyDetailMetaLine is the line under the name: the year, how long it runs,
// what it is rated, what it is, and where a series stands.
// embyEpisodeLine is which screening this is, as the line under a show's name
// says it: the number always, the episode's own name when it has one that says
// something the number does not.
func embyEpisodeLine(it emby.Item) string {
	if it.Type != "Episode" {
		return ""
	}
	switch {
	case it.IndexNumber > 0:
		return embyEpisodeLabel(it, it.IndexNumber)
	case strings.TrimSpace(it.Name) != "":
		return strings.TrimSpace(it.Name)
	}
	return ""
}

func embyDetailMetaLine(it emby.Item, m *embyMatch) string {
	parts := make([]string, 0, 6)
	// An episode's page is named after its show, so which episode it is
	// belongs here, with the year and the length.
	if line := embyEpisodeLine(it); line != "" {
		parts = append(parts, line)
	}
	if y := embyYearOf(it, m); y > 0 {
		parts = append(parts, strconv.Itoa(y))
	}
	if d := embyRuntimeOf(it, m); d > 0 {
		parts = append(parts, embySpan(d))
	}
	if c := embyCertOf(it, m); c != "" {
		parts = append(parts, c)
	}
	if m != nil && m.Kind == "series" && m.Seasons > 0 {
		parts = append(parts, fmt.Sprintf("%d 季 %d 集", m.Seasons, m.Episodes))
	}
	if g := embyMatchGenres(it, m); len(g) > 0 {
		names := make([]string, 0, 3)
		for i, x := range g {
			if i == 3 {
				break
			}
			names = append(names, embyGenre(x))
		}
		parts = append(parts, strings.Join(names, " / "))
	}
	if st := embyStatusOf(m); st != "" {
		parts = append(parts, st)
	}
	return strings.Join(parts, " · ")
}

// --- the page's sections ---

// embyDetailOverview is the film beside its poster: the tagline it was sold
// with, what it is about, the words it is filed under, and who made it.
func (a *app) embyDetailOverview(c *ui.Context, e *embyApp, it emby.Item, m *embyMatch) {
	ui.Row(c.Key("emby-detail-overview")).Gap(26).AlignItems(ui.Start).Children(func() {
		if e != nil && e.img != nil {
			if url := a.embyPosterURL(e, it, m); url != "" {
				if bmp := e.img.getSized(url, 420); bmp != nil {
					art := ui.Box(c.Key("emby-detail-poster")).Width(196).Shrink(0).AspectRatio(2.0/3.0).
						Radius(appleRCard).Clip().Border(1, pal.cardBorder).
						Shadow(0, 18, 44, -20, pal.cardShadow)
					art.Children(func() {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
					})
				}
			}
		}
		ui.Column(c.Key("emby-detail-text")).Grow(1).MinWidth(0).Gap(14).Children(func() {
			if tag := embyTaglineOf(m); tag != "" {
				ui.Text(c, tl(tag)).FontSize(appleHeadline).Italic().LineHeight(1.45).
					TextColor(pal.text).MaxLines(2)
			}
			if overview := embyOverviewOf(it, m); overview != "" {
				open := e != nil && e.detail.overviewOpen
				ui.Text(c, tl(overview)).FontSize(13.5).LineHeight(1.62).TextColor(pal.muted).
					MaxLines(onOff(open, 400, 7))
				if e != nil && len([]rune(overview)) > 190 {
					label := onOff(open, "收起", "展开全部")
					if a.embyTextAction(c, "emby-overview-more", label) {
						e.detail.overviewOpen = !open
					}
				}
			}
			if genres := embyMatchGenres(it, m); len(genres) > 0 {
				a.embyPillRow(c, "emby-genres", embyGenresZh(genres))
			}
			a.embyCreditLine(c, "emby-made:dir", "导演", embyDirectorsOf(m))
			a.embyCreditLine(c, "emby-made:writer", "编剧", embyWritersOf(m))
			a.embyCreditLine(c, "emby-made:creator", "主创", embyCreatorsOf(m))
			a.embyCreditLine(c, "emby-made:studio", "制作", embyCompaniesZh(embyCompaniesOf(it, m)))
			if words := embyKeywordsZh(embyKeywordsOf(m)); len(words) > 0 {
				a.embyKeywordRow(c, "emby-keywords", words)
			}
			a.embyMatchRow(c, it, m)
		})
	})
}

// embyPillRow is a row of quiet pills: the film's genres.
func (a *app) embyPillRow(c *ui.Context, key string, labels []string) {
	ui.Row(c.Key(key)).Wrap().Gap(6).Children(func() {
		for i, g := range labels {
			ui.Box(c.Key(key+":"+strconv.Itoa(i))).Padding(4, 11).Radius(999).
				Border(1, pal.pillBorder).Background(pal.pillBg).Children(func() {
				ui.Text(c, tl(g)).FontSize(11.5).FontWeight(500).TextColor(pal.muted).SingleLine()
			})
		}
	})
}

// embyKeywordRow is what the film is about, as TMDB files it: quieter than the
// genres, because it is a note rather than a category.
func (a *app) embyKeywordRow(c *ui.Context, key string, words []string) {
	if len(words) > 10 {
		words = words[:10]
	}
	ui.Row(c.Key(key)).Wrap().Gap(4).Children(func() {
		for i, w := range words {
			ui.Box(c.Key(key+":"+strconv.Itoa(i))).Padding(2, 0).Children(func() {
				ui.Text(c, tl("# "+w)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
			})
		}
	})
}

// embyCreditLine is one line of who made the film: a quiet label and the names.
func (a *app) embyCreditLine(c *ui.Context, key, label string, names []string) {
	// Nobody known, nothing said: a label with a blank beside it reads as a
	// page that failed to load rather than as a fact nobody has.
	if len(names) == 0 {
		return
	}
	if len(names) > 4 {
		names = names[:4]
	}
	ui.Row(c.Key(key)).Gap(10).AlignItems(ui.Start).Children(func() {
		ui.Text(c, tl(label)).FontSize(appleCaption).TextColor(pal.faint).Width(48).Shrink(0).SingleLine()
		ui.Text(c, tl(strings.Join(names, " / "))).FontSize(appleCaption + 1).TextColor(pal.muted).
			Grow(1).MinWidth(0).MaxLines(2)
	})
}

// embyDetailCast is the cast, each with their face and the part they played.
// Where TMDB knows them the names are in Chinese; the server's own list, which
// is English for most films, is the fallback.
func (a *app) embyDetailCast(c *ui.Context, e *embyApp, it emby.Item, m *embyMatch) {
	if e == nil {
		return
	}
	cast := embyCastOf(m)
	if len(cast) == 0 {
		if len(e.detail.people) > 0 {
			a.embyPeopleRow(c, e.detail.people)
		}
		return
	}
	if len(cast) > 18 {
		cast = cast[:18]
	}
	ui.Column(c.Key("emby-cast")).Gap(10).Children(func() {
		a.appleSectionHead(c, "cast", "主演", fmt.Sprintf("%d 位", len(cast)), nil)
		a.embyDragRow(c, "emby-cast-row", 14, 96, 96*1.0+92, len(cast), func(i int, row *embyRow) ui.Element {
			credit := cast[i]
			card := ui.Column(c.Key(fmt.Sprintf("emby-actor:%d", i))).Width(96).Shrink(0).Gap(7).
				AlignItems(ui.Center)
			row.attach(card, 110)
			card.Children(func() {
				face := ui.Box(c).Size(80, 80).Radius(40).Clip().Background(pal.well).
					Border(1, pal.cardBorder)
				face.Children(func() {
					drawn := false
					if credit.Photo != "" {
						if bmp := e.img.getSized(credit.Photo, 200); bmp != nil {
							ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
							drawn = true
						}
					}
					if !drawn {
						// No portrait: the name's first character stands in,
						// which reads as a person rather than as a hole.
						r := []rune(credit.Name)
						if len(r) > 0 {
							ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).
								AlignItems(ui.Center).Justify(ui.Center).Children(func() {
								ui.Text(c, tl(string(r[0]))).FontSize(26).FontWeight(700).TextColor(pal.faint)
							})
						}
					}
				})
				ui.Text(c, tl(credit.Name)).FontSize(appleCaption + 0.5).FontWeight(600).TextColor(pal.text).
					SingleLine().MaxWidth(94).TextAlign(ui.Center)
				if credit.Role != "" {
					ui.Text(c, tl(credit.Role)).FontSize(appleCaption - 1).TextColor(pal.faint).
						MaxLines(2).TextAlign(ui.Center).MaxWidth(94)
				}
			})
			return card
		})
	})
}

// embyDetailTrailer is the one video the page can offer: a still from the film
// with a play mark on it, opening the trailer where it is served.
func (a *app) embyDetailTrailer(c *ui.Context, e *embyApp, it emby.Item, m *embyMatch) {
	url := embyTrailerOf(m)
	if e == nil || e.img == nil || url == "" {
		return
	}
	ui.Column(c.Key("emby-trailer")).Gap(10).Children(func() {
		a.appleSectionHead(c, "trailer", "预告片", "", nil)
		b := ui.ButtonBase(c.Key("emby-trailer-open")).Width(300).Shrink(0).Height(169).
			Radius(appleRCard).Clip().Background(pal.well).Label(tl("预告片"))
		hint := b.Hovered()
		b.Children(func() {
			if bmp := e.img.getSized(a.embyBackdropURL(e, it, m), 780); bmp != nil {
				ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).
					Opacity(onOff(hint, float32(1), float32(0.86)))
			}
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).
				Gradient(ui.RGBA(0, 0, 0, 0.1), ui.RGBA(0, 0, 0, 0.62), 180)
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).
				AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				play := ui.Box(c).Size(52, 52).Radius(26).Background(ui.RGBA(0, 0, 0, 0.55)).
					Border(1, ui.RGBA(255, 255, 255, 0.7)).
					AlignItems(ui.Center).Justify(ui.Center)
				play.Children(func() {
					ui.Icon(c, iconPlay).Size(18, 18).TextColor(white)
				})
			})
			ui.Text(c, tl("预告片")).Absolute().Left(14).Bottom(12).FontSize(12).
				FontWeight(600).TextColor(ui.RGBA(255, 255, 255, 0.92)).SingleLine()
		})
		if b.Clicked() {
			c.OpenURL(url)
		}
	})
}

// embyDetailFacts is every fact the providers keep of the film, laid out in a
// grid: what it is, when it came out, who made it, what it cost, and the ids it
// is known by. A fact nobody knows is left out rather than shown empty.
func (a *app) embyDetailFacts(c *ui.Context, it emby.Item, m *embyMatch) {
	w := embyDetailOf(m)
	rows := make([][2]string, 0, 20)
	add := func(label, value string) {
		value = strings.TrimSpace(value)
		if value != "" {
			rows = append(rows, [2]string{label, value})
		}
	}
	date := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return fmt.Sprintf("%d 年 %d 月 %d 日", t.Year(), int(t.Month()), t.Day())
	}
	if original := embyOriginalOf(m); original != "" && !strings.EqualFold(original, m.Title) {
		// A Chinese page shows the original name when it can read it; an
		// English filler like "Unnamed" adds nothing beside the title.
		if hasHanText(original) || !hasHanText(m.Title) {
			add("原始片名", original)
		}
	}
	if done := embyReleaseOf(m); !done.IsZero() {
		if m != nil && m.Kind == "series" {
			add("首播", date(done))
		} else {
			add("上映日期", date(done))
		}
	}
	if d := embyRuntimeOf(it, m); d > 0 {
		add("片长", embySpan(d))
	}
	add("状态", embyStatusOf(m))
	add("分级", embyCertOf(it, m))
	add("语言", strings.Join(embyLanguagesZh(embyLanguagesOf(m)), " / "))
	add("国家/地区", strings.Join(embyPlacesZh(embyCountriesOf(m)), " / "))
	add("制作公司", strings.Join(embyCompaniesZh(embyCompaniesOf(it, m)), " / "))
	add("播出平台", strings.Join(embyNetworksZh(embyNetworksOf(m)), " / "))
	if w != nil {
		if w.Kind == meta.KindSeries {
			if w.Seasons > 0 {
				add("季数", fmt.Sprintf("%d 季", w.Seasons))
			}
			if w.Episodes > 0 {
				add("集数", fmt.Sprintf("%d 集", w.Episodes))
			}
			if !w.LastAir.IsZero() {
				add("最近播出", date(w.LastAir))
			}
		} else {
			add("预算", embyMoney(w.Budget))
			add("票房", embyMoney(w.Revenue))
		}
		if w.Collection != "" {
			add("合集", w.Collection)
		}
		if len(w.AlsoKnown) > 0 {
			add("又名", strings.Join(w.AlsoKnown, " / "))
		}
		if w.Popularity > 0 {
			add("热度", fmt.Sprintf("%.0f", w.Popularity))
		}
		if w.Votes > 0 {
			add("评分人数", fmt.Sprintf("%d 人", w.Votes))
		}
	}
	if m != nil && m.TMDB > 0 {
		add("TMDB", strconv.FormatInt(m.TMDB, 10))
	}
	if m != nil && m.IMDb != "" {
		add("IMDb", m.IMDb)
	}
	if len(rows) == 0 {
		return
	}
	ui.Column(c.Key("emby-facts")).Gap(10).Children(func() {
		a.appleSectionHead(c, "facts", "详细信息", "", nil)
		ui.Row(c.Key("emby-facts-grid")).Wrap().GapX(22).GapY(14).Children(func() {
			for i, r := range rows {
				ui.Column(c.Key(fmt.Sprintf("emby-fact:%d", i))).Width(250).Shrink(0).Gap(2).Children(func() {
					ui.Text(c, tl(r[0])).FontSize(appleCaption - 0.5).TextColor(pal.faint).SingleLine()
					ui.Text(c, tl(r[1])).FontSize(appleCaption + 1).TextColor(pal.text).MaxLines(2)
				})
			}
		})
		if w != nil && w.Homepage != "" {
			if a.embyTextAction(c, "emby-homepage", "官方网站") {
				c.OpenURL(w.Homepage)
			}
		}
	})
}

// embyMoney is a sum of dollars as a Chinese page writes it: 1.2 亿美元 rather
// than 120,000,000.
func embyMoney(v int64) string {
	switch {
	case v <= 0:
		return ""
	case v >= 100_000_000:
		return trimZeros(strconv.FormatFloat(float64(v)/100_000_000, 'f', 2, 64)) + " 亿美元"
	case v >= 10_000:
		return trimZeros(strconv.FormatFloat(float64(v)/10_000, 'f', 1, 64)) + " 万美元"
	}
	return fmt.Sprintf("%d 美元", v)
}

// trimZeros drops the zeros a rounded sum carries: 1.20 is 1.2, 1.00 is 1.
func trimZeros(s string) string {
	if !strings.Contains(s, ".") {
		return s
	}
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// embyDetailRecommends is what TMDB suggests after the film. A suggestion is a
// way into the library rather than a promise: pressing one looks its name up
// there and opens it when this server has it.
func (a *app) embyDetailRecommends(c *ui.Context, e *embyApp, m *embyMatch) {
	recs := embyRecommendsOf(m)
	if e == nil || len(recs) == 0 {
		return
	}
	ui.Column(c.Key("emby-recommends")).Gap(10).Children(func() {
		a.appleSectionHead(c, "recs", "你可能也喜欢", "TMDB", nil)
		a.embyDragRow(c, "emby-recommends-row", embyPosterGap, 132, 132*1.5+74, len(recs), func(i int, row *embyRow) ui.Element {
			return a.embyRecCard(c, fmt.Sprintf("emby-rec:%d", i), recs[i], 132, row)
		})
	})
}

// embyRecCard is one suggestion: its poster, its name, its year and its score.
func (a *app) embyRecCard(c *ui.Context, key string, w meta.Work, width float32, row *embyRow) ui.Element {
	wrap := ui.Column(c.Key(key)).Width(width).Shrink(0).AlignItems(ui.Stretch).Gap(6)
	wrap.Children(func() {
		b := ui.ButtonBase(c.Key("open")).Column().AlignItems(ui.Stretch).Gap(6).FocusRing(false).
			Label(tl(w.Title))
		hint := b.Hovered()
		b.Children(func() {
			cover := ui.Box(c).AspectRatio(2.0/3.0).Radius(appleRCard).Clip().Background(pal.well).
				Border(1, onOff(hint, pal.cardHoverBd, pal.cardBorder)).
				AnimatePose(ui.Pose{Y: onOff(hint, float32(-4), 0)}, ui.Snappy)
			if hint {
				cover.Shadow(0, 16, 34, -12, pal.cardShadow)
			}
			cover.Children(func() {
				if bmp := a.embyImg(w.Poster, 342); bmp != nil {
					ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover)
				}
				if w.Rating > 0 {
					ui.Box(c).Absolute().Top(6).Right(6).Height(19).PaddingX(6).Radius(5).
						Background(ui.RGBA(0, 0, 0, 0.66)).AlignItems(ui.Center).Justify(ui.Center).
						Children(func() {
							ui.Text(c, fmt.Sprintf("%.1f", w.Rating)).FontSize(10).FontWeight(700).
								TextColor(white).SingleLine()
						})
				}
			})
			ui.Text(c, tl(w.Title)).FontSize(12.5).FontWeight(600).LineHeight(1.3).
				TextColor(onOff(hint, pal.accent, pal.text)).MaxLines(2)
			if w.Year > 0 {
				ui.Text(c, strconv.Itoa(w.Year)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
			}
		})
		row.attach(b, width+16)
		if b.Clicked() {
			a.embyOpenTitle(w.Title)
		}
	})
	return wrap
}

// embyOpenTitle takes a name into the library's own copy of it, which is the
// only copy this app can play, and to the search for it when the library has
// none — a page that says "you may like this" owes the viewer a way to find it.
func (a *app) embyOpenTitle(title string) {
	e := a.emby
	title = strings.TrimSpace(title)
	if e == nil || e.svc == nil || title == "" {
		return
	}
	a.toast = "正在库里找《" + title + "》"
	svc, gen := e.svc, e.setup.infoGen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), embyRequestTimeout)
		defer cancel()
		res, err := svc.Items(ctx, emby.ItemsQuery{
			Recursive: true, SearchTerm: title, IncludeTypes: []string{"Movie", "Series"},
			Limit: 10, SortBy: "SortName", SortOrder: "Ascending",
		})
		a.post(func() {
			if e.setup.infoGen != gen {
				return
			}
			if err == nil {
				for i := range res.Items {
					if embySameTitle(res.Items[i].Name, title) {
						a.toast = ""
						a.embyOpenDetail(res.Items[i])
						return
					}
				}
				if len(res.Items) == 1 {
					a.toast = ""
					a.embyOpenDetail(res.Items[0])
					return
				}
			}
			a.toast = "库里没有《" + title + "》，已按名字搜索"
			a.embySelectRoot(e, embyRootSearch)
			a.embySearch(title)
		})
	}()
}

// embyGenresZh turns the server's or TMDB's genre words into the window's.
func embyGenresZh(genres []string) []string {
	out := make([]string, 0, len(genres))
	for _, g := range genres {
		out = append(out, embyGenre(g))
	}
	return out
}
