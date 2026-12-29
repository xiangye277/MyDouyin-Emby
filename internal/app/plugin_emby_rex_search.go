package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// pluginEmbyRexSearchView is the Rex-styled search / list page for Emby.
func (a *app) pluginEmbyRexSearchView(c *ui.Context, p *pluginApp, pg *pluginPage) {
	if p == nil || pg == nil || pg.search == nil {
		return
	}
	l := pg.search
	prefix := "pl-" + p.id + "-rex-search"
	winW, _ := a.roomSize(c)
	contentW := max(float32(1), winW-a.pageLeft()-48)
	posterCols := max(1, min(7, int((contentW+14)/(160+14))))
	posterW := (contentW - 14*float32(posterCols-1)) / float32(posterCols)
	title := pg.query
	english, subtitle := "Search", "搜索结果"
	isList := strings.TrimSpace(pg.list) != ""
	if isList {
		title = pluginFirstNonEmpty(pg.title, pg.list)
		english, subtitle = "List", "片单"
	}
	if strings.TrimSpace(title) == "" {
		title = "搜索"
	}
	a.registerBackToTopScroll(&l.scroll)
	ui.Scroll(c.Key(prefix+"-scroll:"+pg.list+":"+pg.query)).Grow(1).Background(embyRexBg).
		Padding(20, 24, 36, 24).Gap(16).TrackScroll(&l.scroll).Children(func() {
		// The host top bar already owns back navigation for stacked pages.
		a.embyRexPageHeader(c, prefix, title, english, subtitle, nil)
		a.pluginErrorBanner(c, prefix+":err", l.err, func() { a.pluginLoadSearchPage(p, pg, len(l.items) > 0 && l.hasMore) })
		if l.loading && len(l.items) == 0 {
			rawText(c, onOff(isList, "正在加载片单…", "正在搜索片库…")).FontSize(14).TextColor(embyRexMuted).Padding(18, 0)
			return
		}
		if l.loaded && len(l.items) == 0 && l.err == "" {
			a.embyRexEmpty(c, prefix+":empty", onOff(isList, "片单暂无内容", "没有找到匹配的影视"), onOff(isList, "", "换一个关键词，或到影视库按分类浏览"))
			if a.embyRexActionButton(c, prefix+":browse-library", "浏览影视库") {
				a.pluginSelectRootFor(p, pluginRootCatalog)
			}
			return
		}
		if len(l.items) > 0 {
			wide := strings.Contains(l.cardAspect, "16:9")
			ui.Row(c.Key(prefix + ":result-tools")).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
				rawText(c, fmt.Sprintf("已加载 %d 部影视", len(l.items))).FontSize(12.5).TextColor(embyRexMuted).SingleLine()
				ui.Box(c).Grow(1)
				for _, option := range []struct {
					key, text string
					list      bool
				}{{"grid", onOff(wide, "横卡", "海报"), false}, {"list", "列表", true}} {
					if a.embyRexPill(c, prefix+":view:"+option.key, option.text, pg.rexSearchListView == option.list) && pg.rexSearchListView != option.list {
						pg.rexSearchListView = option.list
						pluginResetScrollAndSticky(&l.scroll, &l.sticky)
					}
				}
			})
			if pg.rexSearchListView {
				a.pluginEmbyRexListView(c, p, l.items)
			} else if wide {
				cols := max(1, min(5, int((contentW+pluginPosterGap)/(200+pluginPosterGap))))
				width := (contentW - pluginPosterGap*float32(cols-1)) / float32(cols)
				a.pluginCardGridWithAspect(c, p, prefix+":wide-grid", l.items, cols, width, l.cardAspect)
			} else {
				a.embyRexPosterGrid(c, p, prefix+":grid", l.items, posterCols, posterW)
			}
		}
		a.pluginLoadMoreBtn(c, prefix+":pagination", &l.auto, len(l.items), l.loading, l.hasMore, l.err, func() { a.pluginLoadSearchPage(p, pg, true) })
	})
}
