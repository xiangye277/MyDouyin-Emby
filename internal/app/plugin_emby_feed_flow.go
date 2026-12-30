package app

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo/ui"
)

func embyRexCardIdentityKeys(card plugin.CatalogCard) []string {
	keys := []string{}
	if id := pluginFirstNonEmpty(card.WorkID, card.ID); id != "" {
		keys = append(keys, "emby:"+id)
	}
	kind := card.ContentKind
	if kind == "series" || kind == "movie" {
		if id := embyRexCalendarID(card.DoubanID); id != "" && kind == "movie" {
			keys = append(keys, "movie:douban:"+id)
		}
		if id := embyRexCalendarID(card.TMDBID); id != "" {
			keys = append(keys, kind+":tmdb:"+id)
		}
		if card.IMDBID != "" {
			keys = append(keys, kind+":imdb:"+card.IMDBID)
		}
	}
	return keys
}

// A pure view projection: priorities choose which genuine card survives,
// while the source feed and its provider order remain intact for refreshes.
func embyRexDedupeSections(sections []plugin.FeedSection, reserved []plugin.CatalogCard) []plugin.FeedSection {
	seen := map[string]bool{}
	for _, card := range reserved {
		for _, key := range embyRexCardIdentityKeys(card) {
			seen[key] = true
		}
	}
	order := make([]int, len(sections))
	for i := range order {
		order[i] = i
	}
	priority := func(sec plugin.FeedSection) int {
		switch sec.Type {
		case "resume":
			return 0
		case "nextup":
			return 1
		case "favorites", "watchlist":
			return 2
		case "latest":
			return 3
		}
		return 4
	}
	sort.SliceStable(order, func(i, j int) bool { return priority(sections[order[i]]) < priority(sections[order[j]]) })
	out := make([]plugin.FeedSection, len(sections))
	for _, i := range order {
		sec := sections[i]
		sec.Cards = nil
		for _, card := range sections[i].Cards {
			keys := embyRexCardIdentityKeys(card)
			duplicate := false
			for _, key := range keys {
				duplicate = duplicate || seen[key]
			}
			if duplicate {
				continue
			}
			for _, key := range keys {
				seen[key] = true
			}
			sec.Cards = append(sec.Cards, card)
		}
		out[i] = sec
	}
	return out
}

type embyRexHomePager struct {
	asked   map[string]bool
	since   time.Time
	fills   int
	lastY   float32
	stalled bool
}

func (s *embyRexHomePager) ready(now time.Time, inView, can bool, cursor string, y float32) bool {
	if !inView || y > s.lastY+32 {
		s.fills = 0
	}
	s.lastY = y
	if !inView || !can || cursor == "" {
		s.since = time.Time{}
		return false
	}
	if s.asked[cursor] {
		s.stalled = true
		return false
	}
	if s.fills >= autoLoadFills {
		s.stalled = true
		return false
	}
	s.stalled = false
	if s.since.IsZero() {
		s.since = now
		return false
	}
	if now.Sub(s.since) < autoLoadDwell {
		return false
	}
	if s.asked == nil {
		s.asked = map[string]bool{}
	}
	s.asked[cursor] = true
	s.fills++
	s.since = time.Time{}
	s.stalled = false
	return true
}

func (a *app) embyRexHomeFooter(c *ui.Context, p *pluginApp, key string) {
	key = fmt.Sprintf("%s:footer:%d:%d", key, p.rexAccountGen, p.homeGen)
	footer := ui.Column(c.Key(key)).FillWidth().MinHeight(32).Gap(8)
	pager := ui.Local(footer, "pager", func() embyRexHomePager { return embyRexHomePager{} })
	footer.Children(func() {
		switch {
		case p.homeLoading:
			ui.Text(c, tl("正在加载…")).FontSize(12).TextColor(embyRexMuted)
		case p.homeErr != "":
			if a.embyRexActionButton(c, key+":retry", tl("重试加载")) {
				delete(pager.asked, p.homeCursor)
				pager.fills = 0
				pager.stalled = false
				a.pluginLoadHomeWithSnapshot(p, true, true)
			}
		case pager.stalled && p.homeHasMore:
			ui.Text(c, tl("推荐加载已暂停，请刷新后重试")).FontSize(12).TextColor(embyRexMuted)
			if a.embyRexActionButton(c, key+":refresh", tl("刷新推荐")) {
				a.pluginLoadHomeWithSnapshot(p, false, true)
			}
		}
	})
	can := p.homeLoaded && p.homeHasMore && !p.homeLoading && p.homeErr == "" && p.top() == nil && p.root == pluginRootHome
	inView := footer.InViewMargin(autoLoadMargin)
	if pager.ready(c.Now(), inView, can, strings.TrimSpace(p.homeCursor), p.homeScroll.Y) {
		a.pluginLoadHomeFor(p, true)
	} else if can && inView && !pager.stalled {
		c.After(autoLoadDwell)
	}
}
