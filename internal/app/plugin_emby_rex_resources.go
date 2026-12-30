package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/core"
)

// pluginEmbyRexResourcesView is the Rex-styled M4 resource library. The
// decrypted registry remains in memory only; all fetch/call semantics are the
// same as the original M4 implementation.
func (a *app) pluginEmbyRexResourcesView(c *ui.Context, p *pluginApp) {
	if p == nil || p.id != "emby" {
		return
	}
	if !p.rexResSourceChosen {
		p.rexResSourceChosen = true
		p.rexResRemote = strings.EqualFold(strings.TrimSpace(os.Getenv("MYEMBY_RESOURCE_SOURCE")), "gateway")
	}
	if !p.rexResLoaded && !p.rexResLoading {
		key := rexMasterKey()
		if p.rexResRemote && len(key) != 32 {
			p.rexResLoaded = true
			p.rexResErr = "未配置 REX_RESOURCES_MASTER_KEY（需要 32 字节主密钥）"
		} else {
			p.rexResLoading = true
			p.rexResLoadGen++
			gen, remote := p.rexResLoadGen, p.rexResRemote
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				var plain []byte
				var err error
				if remote {
					plain, err = core.RexFetchResources(ctx, gatewayBaseURL(), key)
				} else {
					plain, err = embyEmbeddedResources()
				}
				a.postTab(p, func() {
					if !a.pluginAlive(p) || p.rexResLoadGen != gen {
						return
					}
					p.rexResLoading, p.rexResLoaded = false, true
					if err != nil {
						p.rexResErr = err.Error()
					} else {
						p.rexResJSON = plain
					}
				})
			}()
		}
	}
	prefix := "pl-" + p.id + "-rex-resources"
	var doc embyRexResDoc
	subtitle := "MyEmby · 模块目录"
	if p.rexResLoaded && p.rexResErr == "" {
		if err := json.Unmarshal(p.rexResJSON, &doc); err != nil {
			p.rexResErr = "资源表解析失败：" + err.Error()
		} else if doc.Modules == nil {
			p.rexResErr = "资源表解析失败：缺少模块列表"
		} else {
			subtitle = fmt.Sprintf("MyEmby · %d 个模块资源 · %d 个提供方", len(doc.Modules), len(doc.Providers))
		}
	}
	// The detail starts at the top even when its card was deep in the grid.
	scrollKey := prefix + "-scroll"
	if p.rexResModule != 0 {
		scrollKey = fmt.Sprintf("%s:detail-scroll:%d", prefix, p.rexResModule)
	}
	ui.Scroll(c.Key(scrollKey)).Grow(1).Scrollbars(false).Background(embyRexBg).
		Padding(20, 24, 36, 24).Gap(16).Children(func() {
		a.embyRexPageHeader(c, prefix, "资源库", "", subtitle, func() {
			if !p.rexResLoading && a.embyRexActionButton(c, prefix+":refresh", "刷新资源") {
				p.rexResLoaded = false
				p.rexResJSON, p.rexResErr = nil, ""
				p.embyRexLeaveResourceDetail()
			}
		})
		ui.Row(c.Key(prefix + ":source")).Gap(8).Wrap().Children(func() {
			for _, source := range []struct {
				label  string
				remote bool
			}{{"内嵌 31 模块", false}, {"授权外部网关", true}} {
				if a.embyRexPill(c, prefix+":source:"+source.label, source.label, p.rexResRemote == source.remote) && p.rexResRemote != source.remote {
					p.rexResRemote = source.remote
					p.rexResLoadGen++
					p.rexResLoading, p.rexResLoaded = false, false
					p.rexResJSON, p.rexResErr = nil, ""
					p.embyRexLeaveResourceDetail()
				}
			}
			if !p.rexResRemote && a.embyRexActionButton(c, prefix+":metadata-settings", "配置 TMDB 数据接口") {
				a.pluginOpenSettings(p)
			}
		})
		if !p.rexResRemote {
			ui.Column(c.Key(prefix+":connected-features")).FillWidth().Padding(16).Gap(8).Radius(16).Background(embyRexSurface).Border(1, embyRexBorder).Children(func() {
				rawText(c, "已接入 MyEmby 的功能").FontSize(15).FontWeight(650).TextColor(white)
				ui.Text(c, tl("首页只展示已匹配到当前 Emby 库的作品。按模块查看数据能力或复制 Rex 订阅地址。")).FontSize(12).TextColor(embyRexMuted)
				ui.Row(c).Gap(8).Wrap().Children(func() {
					if a.embyRexActionButton(c, prefix+":open-discovery", "查看发现推荐") {
						a.pluginSelectRootFor(p, pluginRootHome)
					}
					if a.embyRexActionButton(c, prefix+":open-health", "来源状态与缓存") {
						a.embyOpenDataSettings(p)
					}
				})
			})
		}
		if p.rexResLoading || !p.rexResLoaded {
			a.embyRexEmpty(c, prefix+":loading", "正在加载资源目录…", "")
			return
		}
		if p.rexResErr != "" {
			ui.Column(c.Key(prefix+":error")).FillWidth().Padding(22, 22).Radius(18).Gap(6).
				Background(embyRexSurface).Border(1, embyRexBorder).Children(func() {
				rawText(c, "资源库不可用").FontSize(17).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
				rawText(c, p.rexResErr).FontSize(12.5).TextColor(embyRexMuted).MaxLines(4)
				rawText(c, "请检查网关和配置后，点击「刷新资源」重试。").FontSize(12).TextColor(embyRexMuted).MaxLines(2)
			})
			return
		}
		if p.rexResModule > 0 {
			a.pluginEmbyRexResourceDetail(c, p, prefix, doc)
			return
		}
		if len(doc.Modules) == 0 {
			a.embyRexEmpty(c, prefix+":empty", "暂无模块资源", "稍后请刷新资源")
			return
		}
		ui.ScrollHorizontal(c.Key(prefix + ":providers")).Scrollbars(false).Height(40).Gap(6).Children(func() {
			chips := append([]embyRexProvider{{ID: "", Name: "全部"}}, doc.Providers...)
			for _, prov := range chips {
				prov := prov
				label := pluginFirstNonEmpty(prov.Name, prov.ID, "全部")
				if a.embyRexPill(c, prefix+":prov:"+prov.ID, label, p.rexResProvider == prov.ID) {
					p.rexResProvider = prov.ID
				}
			}
		})
		query := strings.TrimSpace(p.rexResQuery)
		visible := embyRexFilterModules(doc.Modules, p.rexResProvider, query)
		if len(visible) == 0 {
			a.embyRexEmpty(c, prefix+":empty", "没有匹配的模块", "调整搜索词或资源提供方筛选")
			if (query != "" || p.rexResProvider != "") && a.embyRexActionButton(c, prefix+":reset-filter", "清除筛选") {
				p.rexResQuery, p.rexResProvider = "", ""
			}
			return
		}
		if len(visible) != len(doc.Modules) {
			rawText(c, fmt.Sprintf("显示 %d / %d 个模块", len(visible), len(doc.Modules))).FontSize(12).TextColor(embyRexMuted).SingleLine()
		}
		winW, _ := a.roomSize(c)
		width := max(float32(1), winW-a.pageLeft()-48)
		const gap = 12
		cols := max(1, min(3, int((width+gap)/(248+gap))))
		cardW := (width - gap*float32(cols-1)) / float32(cols)
		ui.Column(c.Key(prefix + ":modules")).Gap(12).Children(func() {
			for i := 0; i < len(visible); i += cols {
				end := min(i+cols, len(visible))
				ui.Row(c.Key(fmt.Sprintf("%s:mod-row:%d", prefix, i))).Gap(12).AlignItems(ui.Start).Children(func() {
					for j := i; j < end; j++ {
						mod := visible[j]
						a.pluginEmbyRexResourceCard(c, p, fmt.Sprintf("%s:mod:%d", prefix, mod.Index), mod, cardW)
					}
				})
			}
		})
	})
}

func embyRexFilterModules(modules []embyRexModule, provider, query string) []embyRexModule {
	query = strings.ToLower(strings.TrimSpace(query))
	var visible []embyRexModule
	for _, mod := range modules {
		if provider != "" && !slices.Contains(mod.Providers, provider) {
			continue
		}
		if query != "" {
			hay := strings.ToLower(strings.Join([]string{mod.Title, mod.File, strings.Join(mod.Providers, " "), strings.Join(mod.Functions, " ")}, " "))
			if !strings.Contains(hay, query) {
				continue
			}
		}
		visible = append(visible, mod)
	}
	return visible
}

func (a *app) pluginEmbyRexResourceCard(c *ui.Context, p *pluginApp, key string, mod embyRexModule, width float32) {
	title := pluginFirstNonEmpty(mod.Title, mod.File, "未命名模块")
	card := ui.ButtonBase(c.Key(key)).Width(width).MinWidth(0).Height(184).Padding(16, 16).Radius(16).
		AlignItems(ui.Start).Label(title).Background(embyRexSurface).Border(1, embyRexBorder)
	if card.Hovered() {
		card.Background(embyRexSurface2).Border(1, embyRexBorderHi)
	}
	card.Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Row(c).Width(30).Height(30).Radius(9).Center().Background(embyRexGreen.Alpha(0.16)).Children(func() {
					ui.Text(c, "◆").FontSize(12).TextColor(embyRexGreen).SingleLine()
				})
				rawText(c, title).FontSize(14).FontWeight(boldWeight(700)).TextColor(white).Grow(1).Shrink(1).MinWidth(0).SingleLine()
				ui.Text(c, "›").FontSize(17).TextColor(embyRexFaint).SingleLine()
			})
			meta := mod.File
			if len(mod.Providers) > 0 {
				meta += " · " + strings.Join(mod.Providers, " / ")
			}
			rawText(c, meta).FontSize(11.5).TextColor(embyRexMuted).SingleLine()
			if len(mod.Functions) > 0 {
				rawText(c, fmt.Sprintf("%d 个函数 · %s", len(mod.Functions), strings.Join(mod.Functions, ", "))).
					FontSize(11.5).TextColor(embyRexMuted).MaxLines(2)
			}
			if !p.rexResRemote {
				rawText(c, embyRexModuleStatus(mod)).FontSize(11).TextColor(onOff(mod.Executable, embyRexGreen, embyRexMuted)).MaxLines(2)
			}
		})
	})
	if card.Clicked() {
		p.rexResModule = mod.Index + 1
		p.rexResFn, p.rexResOut, p.rexResRunErr, p.rexResParams = "", "", "", "{}"
	}
}

// Invalidate any late callback without dropping the user's local filters.
func (p *pluginApp) embyRexLeaveResourceDetail() {
	p.rexResModule, p.rexResParams = 0, ""
	p.rexResFn, p.rexResOut, p.rexResRunErr = "", "", ""
	p.rexResRunGen++
	p.rexResRunning = false
}

var embyHomeModuleUUID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

func embyRexSubscriptionLink(m embyRexModule) string {
	if !m.Embedded || !embyHomeModuleUUID.MatchString(m.ID) {
		return ""
	}
	return "https://rex.778477.xyz/api/modules/" + m.ID + "/raw"
}

func (a *app) pluginEmbyRexResourceDetail(c *ui.Context, p *pluginApp, prefix string, doc embyRexResDoc) {
	var mod *embyRexModule
	for i := range doc.Modules {
		if doc.Modules[i].Index+1 == p.rexResModule {
			mod = &doc.Modules[i]
			break
		}
	}
	if mod == nil || a.embyRexActionButton(c, prefix+":back", "‹ 返回资源库") {
		p.embyRexLeaveResourceDetail()
		return
	}
	title := pluginFirstNonEmpty(mod.Title, mod.File, "未命名模块")
	ui.Column(c.Key(prefix+":module-detail")).FillWidth().Padding(22, 22).Radius(18).Gap(12).
		Background(embyRexSurface).Border(1, embyRexBorder).Children(func() {
		ui.Row(c.Key(prefix + ":detail-head")).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				rawText(c, title).FontSize(22).FontWeight(boldWeight(700)).TextColor(white).SingleLine()
				rawText(c, mod.File+" · "+fmt.Sprintf("%d 个函数", len(mod.Functions))).FontSize(12).TextColor(embyRexMuted).SingleLine()
			})
		})
		if link := embyRexSubscriptionLink(*mod); !p.rexResRemote && link != "" {
			if a.embyRexActionButton(c, prefix+":copy-import", tl("复制 Rex 订阅地址")) {
				c.WriteClipboardThen(link, func(err error) {
					a.toast = tl(onOff(err == nil, "已复制，可在 Rex 的模块页导入", "无法写入剪贴板"))
				})
			}
		}
		if len(mod.Functions) == 0 {
			rawText(c, pluginFirstNonEmpty(embyRexModuleStatus(*mod), "此模块没有可调用的函数")).FontSize(13).TextColor(embyRexMuted).MaxLines(3)
			return
		}
		if !p.rexResRemote {
			rawText(c, embyRexModuleStatus(*mod)).FontSize(12).TextColor(embyRexMuted).MaxLines(3)
		}
		rawText(c, "参数 JSON").FontSize(11.5).FontWeight(boldWeight(600)).TextColor(embyRexMuted).SingleLine()
		// The initial {} belongs to the card-open event, not the render loop.
		input := ui.TextInputBase(c.Key(prefix+":params"), &p.rexResParams).Label("参数 JSON").Placeholder("留空使用默认参数").
			FillWidth().PaddingX(12).FontSize(12.5).Height(42).Radius(12).Disabled(p.rexResRunning).
			Background(embyRexSurface2).Border(1, embyRexBorder)
		if input.Changed() && !p.rexResRunning {
			p.rexResFn, p.rexResOut, p.rexResRunErr = "", "", ""
		}
		var requested string
		for i, fn := range mod.Functions {
			callable := p.rexResRemote || mod.FunctionStates[fn].Executable
			rowKey := fmt.Sprintf("%s:fn:%d", prefix, i)
			row := ui.ButtonBase(c.Key(rowKey)).FillWidth().Height(48).
				Padding(10, 14).Gap(10).Radius(12).AlignItems(ui.Center).Disabled(p.rexResRunning || !callable).Label(fn).
				Background(embyRexSurface2).Border(1, embyRexBorder)
			if row.Hovered() && !p.rexResRunning {
				row.Border(1, embyRexBorderHi)
			}
			row.Children(func() {
				ui.Text(c, "ƒ").FontSize(13).TextColor(embyRexGreen).SingleLine()
				rawText(c, fn).FontSize(13).TextColor(ui.RGBA(255, 255, 255, 0.82)).Grow(1).Shrink(1).MinWidth(0).SingleLine()
				ui.Text(c, onOff(!callable, "未启用", onOff(p.rexResRunning && p.rexResFn == fn, "调用中…", "调用 ›"))).FontSize(12).FontWeight(boldWeight(600)).TextColor(onOff(callable, embyRexGreen, embyRexMuted)).SingleLine()
			})
			if row.Clicked() && !p.rexResRunning && callable {
				requested = fn
			}
			if p.rexResFn == fn && fn != "" {
				// Keep feedback next to the action, even for long function lists.
				a.embyRexResourceResult(c, p, rowKey)
			}
		}
		// Switch the active result only after rendering all rows in this frame.
		if requested != "" {
			if strings.TrimSpace(p.rexResParams) == "" || strings.TrimSpace(p.rexResParams) == "{}" {
				p.rexResParams = embyRexModuleDefaults(*mod, requested)
			}
			a.embyRexRunResource(p, mod.File, requested)
		}
	})
}

func (a *app) embyRexRunResource(p *pluginApp, file, fn string) {
	p.rexResFn, p.rexResOut, p.rexResRunErr = fn, "", ""
	params, err := embyRexCallParams(p.rexResParams, fn)
	if err != nil {
		p.rexResRunErr = "参数 JSON 无效：" + err.Error()
		return
	}
	key := rexMasterKey()
	if p.rexResRemote && len(key) != 32 {
		p.rexResRunErr = "未配置 REX_RESOURCES_MASTER_KEY"
		return
	}
	p.rexResRunGen++
	p.rexResRunning = true
	gen, base, remote := p.rexResRunGen, gatewayBaseURL(), p.rexResRemote
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var out []byte
		var err error
		if remote {
			out, err = core.RexRun(ctx, base, key, file, fn, params)
		} else {
			out, err = embyEmbeddedRun(ctx, p, file, fn, params)
		}
		a.postTab(p, func() {
			if !a.pluginAlive(p) || p.rexResRunGen != gen {
				return
			}
			p.rexResRunning = false
			if err != nil {
				p.rexResRunErr = err.Error()
			} else {
				p.rexResOut = strings.TrimSpace(string(out))
			}
		})
	}()
}

func (a *app) embyRexResourceResult(c *ui.Context, p *pluginApp, prefix string) {
	ui.Column(c.Key(prefix+":result")).FillWidth().Padding(12, 14).Radius(12).Gap(6).
		Background(embyRexBg).Border(1, embyRexBorder).Children(func() {
		if p.rexResRunning {
			rawText(c, "正在等待模块返回…").FontSize(12).TextColor(embyRexMuted).SingleLine()
		} else if p.rexResRunErr != "" {
			rawText(c, p.rexResRunErr).FontSize(12).TextColor(ui.RGBA(255, 160, 120, 0.9)).MaxLines(4)
		} else {
			rawText(c, "调用结果 · "+p.rexResFn).FontSize(13).FontWeight(boldWeight(700)).TextColor(embyRexGreen).SingleLine()
			items := embyRexResultItems(p.rexResOut)
			if len(items) == 0 {
				rawText(c, pluginFirstNonEmpty(p.rexResOut, "未返回匹配内容，请检查模块参数和数据接口配置")).FontSize(11.5).TextColor(embyRexMuted).MaxLines(12)
			}
			for i, item := range items {
				button := ui.ButtonBase(c.Key(fmt.Sprintf("%s:item:%d", prefix, i))).FillWidth().MinHeight(62).Padding(10).Gap(10).Radius(10).Label(rawStr("在媒体库查找 · " + item.Title)).Background(embyRexSurface)
				button.Children(func() {
					if p.img != nil && item.Poster != "" {
						if bmp := p.img.getSized(item.Poster, coverEdge); bmp != nil {
							ui.Image(c, bmp).Size(36, 54).Fit(ui.Cover).Radius(5)
						}
					}
					ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
						rawText(c, item.Title).FontSize(14).TextColor(white).SingleLine()
						rawText(c, strings.TrimSpace(item.Year+" · "+item.Description)).FontSize(11).TextColor(embyRexMuted).MaxLines(2)
					})
					rawText(c, "在媒体库查找 ›").FontSize(11).TextColor(embyRexGreen).SingleLine()
				})
				if button.Clicked() {
					a.pluginSearchFor(p, item.Title)
				}
			}
		}
	})
}

func embyRexModuleStatus(mod embyRexModule) string {
	if mod.Encrypted || mod.Status == "protected_source" {
		return tl("Rex 专用格式 · 可复制订阅地址，在 Rex 中导入")
	}
	if mod.Executable {
		return "已内嵌 · 已验证的元数据函数可直接调用"
	}
	if mod.Embedded {
		return "已内嵌 · 此模块的播放、弹幕或未验证函数暂不执行"
	}
	return ""
}

func embyRexModuleDefaults(mod embyRexModule, function string) string {
	var metadata struct {
		Modules []struct {
			FunctionName string `json:"functionName"`
			Params       []struct {
				Name         string `json:"name"`
				Value        any    `json:"value"`
				Default      any    `json:"default"`
				DefaultValue any    `json:"defaultValue"`
			} `json:"params"`
		} `json:"modules"`
	}
	params := map[string]any{}
	if json.Unmarshal(mod.Metadata, &metadata) == nil {
		for _, m := range metadata.Modules {
			if m.FunctionName != function {
				continue
			}
			for _, p := range m.Params {
				if p.Name == "" {
					continue
				}
				v := p.Value
				if v == nil {
					v = p.DefaultValue
				}
				if v == nil {
					v = p.Default
				}
				if v != nil {
					params[p.Name] = v
				}
			}
		}
	}
	if len(params) == 0 && function == "routeTrendsHub" {
		params = map[string]any{"hub_source": "trakt", "trakt_sort": "trending", "traktType": "all", "page": 1}
	}
	b, _ := json.Marshal(params)
	return string(b)
}

func embyRexCallParams(raw, function string) (map[string]any, error) {
	params := map[string]any{}
	if raw = strings.TrimSpace(raw); raw != "" {
		if err := json.Unmarshal([]byte(raw), &params); err != nil {
			return nil, err
		}
		if params == nil {
			return nil, fmt.Errorf("请输入 JSON 对象，不能使用 null")
		}
	}
	if len(params) == 0 && function == "routeTrendsHub" {
		return map[string]any{"hub_source": "trakt", "trakt_sort": "trending", "traktType": "all", "page": 1}, nil
	}
	return params, nil
}
