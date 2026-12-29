package app

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/core"
)

type embyRexModule struct {
	Index     int      `json:"index"`
	Title     string   `json:"title"`
	File      string   `json:"file"`
	Providers []string `json:"providers"`
	Functions []string `json:"functions"`
}

type embyRexResDoc struct {
	Count     int               `json:"count"`
	Providers []embyRexProvider `json:"providers"`
	Modules   []embyRexModule   `json:"modules"`
}

type embyRexProvider struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Modules []string `json:"modules"`
}

func rexMasterKey() []byte {
	raw := strings.TrimSpace(os.Getenv("REX_RESOURCES_MASTER_KEY"))
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("REX_RESOURCE_KEY"))
	}
	if raw == "" {
		return nil
	}
	if len(raw) == 64 {
		if b, err := hex.DecodeString(raw); err == nil {
			return b
		}
	}
	if b, err := base64.StdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
		return b
	}
	return nil
}

// pluginEmbyResourcesView is M4: the decrypted resource registry is kept only
// in this pluginApp's memory; nothing is written to disk.
func (a *app) pluginEmbyResourcesView(c *ui.Context, p *pluginApp) {
	if p == nil || p.id != "emby" {
		return
	}
	if !p.rexResLoaded {
		p.rexResLoaded = true
		key := rexMasterKey()
		if len(key) != 32 {
			p.rexResErr = "未配置 REX_RESOURCES_MASTER_KEY（需要 32 字节主密钥）"
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			plain, err := core.RexFetchResources(ctx, gatewayBaseURL(), key)
			cancel()
			if err != nil {
				p.rexResErr = "资源库不可用：" + err.Error()
			} else {
				p.rexResJSON = plain
			}
		}
	}
	prefix := "pl-" + p.id + "-resources"
	ui.Scroll(c.Key(prefix+"-scroll")).Grow(1).Padding(20, 24, 28, 24).Gap(14).Children(func() {
		rawText(c, "资源库").FontSize(30).FontWeight(boldWeight(700)).TextColor(pal.strong).SingleLine()
		rawText(c, "MyEmby · 31 个模块资源").FontSize(12).TextColor(pal.muted).SingleLine()
		refresh := ui.ButtonBase(c.Key(prefix+":refresh")).Height(32).PaddingX(12).Radius(999).
			AlignItems(ui.Center).Background(pal.pillBg).Border(1, pal.pillBorder).Label("刷新资源")
		refresh.Children(func() { rawText(c, "刷新资源").FontSize(12).TextColor(pal.text).SingleLine() })
		if refresh.Clicked() {
			p.rexResLoaded = false
			p.rexResJSON, p.rexResErr = nil, ""
			p.rexResModule, p.rexResFn, p.rexResOut, p.rexResRunErr = 0, "", "", ""
		}
		if p.rexResErr != "" {
			rawText(c, p.rexResErr).FontSize(13).TextColor(pal.muted).MaxLines(3)
			return
		}
		var doc embyRexResDoc
		if err := json.Unmarshal(p.rexResJSON, &doc); err != nil {
			rawText(c, "资源表解析失败："+err.Error()).FontSize(13).TextColor(pal.muted).MaxLines(3)
			return
		}
		rawText(c, fmt.Sprintf("资源提供方 %d 类 · 模块 %d 个", len(doc.Providers), len(doc.Modules))).
			FontSize(12).TextColor(pal.muted).SingleLine()
		if p.rexResModule > 0 {
			for _, mod := range doc.Modules {
				if mod.Index+1 != p.rexResModule {
					continue
				}
				back := ui.ButtonBase(c.Key(prefix+":back")).Height(32).PaddingX(12).Radius(999).
					AlignItems(ui.Center).Background(pal.pillBg).Border(1, pal.pillBorder).Label("返回资源库")
				back.Children(func() { rawText(c, "返回资源库").FontSize(12.5).TextColor(pal.text).SingleLine() })
				if back.Clicked() {
					p.rexResModule = 0
					p.rexResFn, p.rexResOut, p.rexResRunErr = "", "", ""
				}
				title := pluginFirstNonEmpty(mod.Title, mod.File, "未命名模块")
				rawText(c, title).FontSize(22).FontWeight(boldWeight(700)).TextColor(pal.strong).SingleLine()
				rawText(c, mod.File).FontSize(12).TextColor(pal.muted).SingleLine()
				rawText(c, fmt.Sprintf("%d 个函数", len(mod.Functions))).FontSize(13).FontWeight(boldWeight(700)).TextColor(pal.faint)
				if p.rexResParams == "" {
					p.rexResParams = "{}"
				}
				rawText(c, "参数 JSON").FontSize(11.5).TextColor(pal.muted).SingleLine()
				ui.TextInputBase(c.Key(prefix+":params"), &p.rexResParams).Placeholder(`{"key":"value"}`).
					FontSize(12).Height(38).Radius(10).Background(pal.raised).Border(1, pal.cardBorder)
				for i, fn := range mod.Functions {
					fn := fn
					row := ui.ButtonBase(c.Key(fmt.Sprintf("%s:fn:%d", prefix, i))).FillWidth().Height(48).
						Padding(10, 14).Radius(12).AlignItems(ui.Center).FocusRing(false).Label(fn).
						Background(pal.raised).Border(1, pal.cardBorder)
					row.Children(func() {
						rawText(c, fn).FontSize(13).TextColor(pal.text).Grow(1).Shrink(1).SingleLine()
						rawText(c, "调用").FontSize(12).TextColor(pal.accent).SingleLine()
					})
					if row.Clicked() {
						p.rexResFn, p.rexResOut, p.rexResRunErr = fn, "", ""
						if raw := strings.TrimSpace(p.rexResParams); (raw == "" || raw == "{}") && fn == "routeTrendsHub" {
							p.rexResParams = `{"hub_source":"trakt","trakt_sort":"trending","traktType":"all","page":1}`
						}
						if key := rexMasterKey(); len(key) == 32 {
							params := map[string]any{}
							badParams := false
							if raw := strings.TrimSpace(p.rexResParams); raw != "" && raw != "{}" {
								if err := json.Unmarshal([]byte(raw), &params); err != nil {
									p.rexResRunErr = "参数 JSON 无效：" + err.Error()
									badParams = true
								}
							}
							if !badParams {
								ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
								out, err := core.RexRun(ctx, gatewayBaseURL(), key, mod.File, fn, params)
								cancel()
								if err != nil {
									p.rexResRunErr = err.Error()
								} else {
									p.rexResOut = string(out)
								}
							}
						} else {
							p.rexResRunErr = "未配置 REX_RESOURCES_MASTER_KEY"
						}
					}
				}
				if p.rexResFn != "" {
					rawText(c, "调用结果 · "+p.rexResFn).FontSize(13).FontWeight(boldWeight(700)).TextColor(pal.faint)
					if p.rexResRunErr != "" {
						rawText(c, p.rexResRunErr).FontSize(12).TextColor(pal.muted).MaxLines(4)
					} else {
						rawText(c, p.rexResOut).FontSize(11.5).TextColor(pal.text).MaxLines(12)
					}
				}
				return
			}
		}
		ui.Row(c.Key(prefix + ":providers")).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
			chips := append([]embyRexProvider{{ID: "", Name: "全部"}}, doc.Providers...)
			for _, prov := range chips {
				prov := prov
				selected := p.rexResProvider == prov.ID
				label := pluginFirstNonEmpty(prov.Name, prov.ID, "全部")
				chip := ui.ButtonBase(c.Key(prefix+":prov:"+prov.ID)).Height(32).PaddingX(12).Radius(999).
					AlignItems(ui.Center).FocusRing(false).Label(label).
					Background(onOff(selected, pal.strong, pal.pillBg)).Border(1, onOff(selected, pal.strong, pal.pillBorder))
				chip.Children(func() {
					ui.Text(c, label).FontSize(11.5).FontWeight(boldWeight(onOff(selected, 700, 500))).
						TextColor(onOff(selected, pal.bg, pal.muted)).SingleLine()
				})
				if chip.Clicked() {
					p.rexResProvider = prov.ID
				}
			}
		})
		query := strings.ToLower(strings.TrimSpace(p.rexResQuery))
		for _, mod := range doc.Modules {
			mod := mod
			if p.rexResProvider != "" && !slices.Contains(mod.Providers, p.rexResProvider) {
				continue
			}
			if query != "" {
				hay := strings.ToLower(strings.Join(append(append(append([]string{mod.Title, mod.File}, mod.Providers...), mod.Functions...), ""), " "))
				if !strings.Contains(hay, query) {
					continue
				}
			}
			title := pluginFirstNonEmpty(mod.Title, mod.File, "未命名模块")
			card := ui.ButtonBase(c.Key(fmt.Sprintf("%s:mod:%d", prefix, mod.Index))).FillWidth().
				Padding(14, 16).Radius(16).AlignItems(ui.Start).FocusRing(false).Label(title)
			card.Background(onOff(card.Hovered(), pal.hover, pal.raised)).Border(1, pal.cardBorder).Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					rawText(c, title).FontSize(15).FontWeight(boldWeight(700)).TextColor(pal.strong).SingleLine()
					meta := mod.File
					if len(mod.Providers) > 0 {
						meta += " · " + strings.Join(mod.Providers, " / ")
					}
					rawText(c, meta).FontSize(11.5).TextColor(pal.muted).SingleLine()
					if len(mod.Functions) > 0 {
						rawText(c, fmt.Sprintf("%d 个函数 · %s", len(mod.Functions), strings.Join(mod.Functions, ", "))).
							FontSize(11.5).TextColor(pal.muted).MaxLines(2)
					}
				})
			})
			if card.Clicked() {
				p.rexResModule = mod.Index + 1
				p.rexResFn, p.rexResOut, p.rexResRunErr, p.rexResParams = "", "", "", "{}"
			}
		}
	})
}
