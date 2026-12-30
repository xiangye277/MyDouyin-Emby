package app

import (
	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

// One preference belongs to the application, not to a feed row or account.
// The empty values are automatic style and standard size, so older settings
// retain the content-aware defaults. Persist IDs, never translated labels.
type embyRexDisplayPrefs struct {
	Style string `json:"style,omitempty"`
	Size  string `json:"size,omitempty"`
}

var embyRexDisplayStyles = []struct {
	id    string
	style embyRexCardStyle
}{
	{"poster", rexPoster}, {"landscape", rexLandscape}, {"watch", rexWatch},
	{"wall", rexWall}, {"collage", rexCollage}, {"feature", rexFeature},
	{"list", rexList}, {"compact", rexCompact}, {"cover", rexCover}, {"stack", rexStack},
}

func (p embyRexDisplayPrefs) normalized() embyRexDisplayPrefs {
	validStyle := false
	for _, option := range embyRexDisplayStyles {
		validStyle = validStyle || p.Style == option.id
	}
	if !validStyle {
		p.Style = ""
	}
	if p.Size != "small" && p.Size != "large" {
		p.Size = ""
	}
	return p
}

func (p embyRexDisplayPrefs) cardStyle(sec plugin.FeedSection, featured bool, homeSections ...[]plugin.FeedSection) embyRexCardStyle {
	for _, option := range embyRexDisplayStyles {
		if p.Style == option.id {
			// A stack opens a real list; without that route keep every work
			// reachable instead of inventing a collection or a dead control.
			if option.style == rexStack && sec.More == "" {
				return rexPoster
			}
			return option.style
		}
	}
	if len(homeSections) > 0 {
		return embyRexHomeCompositionStyle(sec, featured, homeSections[0])
	}
	return embyRexDefaultCardStyle(sec, featured)
}

func embyRexCardScale(size string) float32 {
	switch size {
	case "small":
		return .85
	case "large":
		return 1.16
	default:
		return 1
	}
}

func embyRexPosterColumns(width float32, size string) int {
	scale := embyRexCardScale(size)
	return max(1, min(int(7/scale), int((width+16)/(150*scale+16))))
}

func embyRexSizedCardLayout(style embyRexCardStyle, width float32, size string) embyRexCardGeometry {
	g := embyRexCardLayout(style, width)
	w := min(max(float32(1), width-8), g.width*embyRexCardScale(size))
	ratio := w / g.width
	g.width, g.imageHeight = w, g.imageHeight*ratio
	switch style {
	case rexPoster, rexLandscape, rexWatch:
		g.height = g.imageHeight + 52 // readable title/metadata space is not scaled down
	case rexWall:
		g.height = g.imageHeight*2 + 12
	case rexFeature, rexCover:
		g.height = g.imageHeight
	case rexStack:
		g.height = max(float32(260), g.height*ratio)
	case rexCollage:
		g.height = embyRexCollageHeight(g.width, g.group)
	case rexList, rexCompact:
		// List row heights stay readable at every size; only their width changes.
	}
	return g
}

func (a *app) setEmbyRexDisplay(prefs embyRexDisplayPrefs) {
	prefs = prefs.normalized()
	if prefs == a.embyRexDisplay {
		return
	}
	a.embyRexDisplay = prefs
	a.saveSettings()
}

// This is the sole feed display control. Each shelf reads the same persisted
// preferences; only whether this small panel is expanded is element-local.
func (a *app) pluginEmbyRexDisplaySettings(c *ui.Context, key string) {
	panel := ui.Column(c.Key(key)).Gap(10)
	open := ui.Local(panel, "open", func() bool { return false })
	panel.Children(func() {
		ui.Row(c.Key(key + ":entry")).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1)
			if a.embyRexActionButton(c, key+":toggle", "显示设置") {
				*open = !*open
			}
		})
		if !*open {
			return
		}
		ui.Column(c.Key(key+":options")).Padding(16).Gap(12).Radius(16).
			Background(embyRexSurface).Border(1, embyRexBorder).Children(func() {
			rawText(c, "卡片样式").FontSize(13).FontWeight(boldWeight(600)).TextColor(white).SingleLine()
			ui.Row(c.Key(key + ":styles")).Gap(6).Wrap().Children(func() {
				if a.embyRexPill(c, key+":auto", "自动", a.embyRexDisplay.Style == "") {
					a.setEmbyRexDisplay(embyRexDisplayPrefs{Size: a.embyRexDisplay.Size})
				}
				for _, option := range embyRexDisplayStyles {
					if a.embyRexPill(c, key+":style:"+option.id, string(option.style), a.embyRexDisplay.Style == option.id) {
						a.setEmbyRexDisplay(embyRexDisplayPrefs{Style: option.id, Size: a.embyRexDisplay.Size})
					}
				}
			})
			ui.Row(c.Key(key + ":sizes")).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				rawText(c, "卡片尺寸").FontSize(13).FontWeight(boldWeight(600)).TextColor(white).SingleLine().MarginRight(6)
				for _, option := range []struct{ id, label string }{{"small", "小"}, {"", "标准"}, {"large", "大"}} {
					if a.embyRexPill(c, key+":size:"+option.id, option.label, a.embyRexDisplay.Size == option.id) {
						a.setEmbyRexDisplay(embyRexDisplayPrefs{Style: a.embyRexDisplay.Style, Size: option.id})
					}
				}
			})
			rawText(c, "统一应用到所有卡片区；自动按内容类型选择样式，不改变媒体内容与顺序。").FontSize(11).TextColor(embyRexMuted).MaxLines(2)
		})
	})
}
