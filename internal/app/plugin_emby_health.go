package app

import (
	"fmt"
	"time"

	"douyin/internal/rexcache"
	"github.com/egoist/mygo/ui"
)

type embyHealthState struct {
	busy       bool
	at         time.Time
	images     int
	imageBytes int64
	metadata   rexcache.Stats
	notice     string
}

func (a *app) embyOpenDataSettings(p *pluginApp) {
	if p == nil {
		return
	}
	a.pluginOpenSettings(p)
	p.settings.embyDataOnly = true
}

// Disk enumeration/deletion must never run inside a UI frame. This action is
// shared by MyEmby settings and Local, so both surfaces report the same result.
func (a *app) embyCacheAction(p *pluginApp, kind string) {
	if p == nil || p.rexHealth.busy {
		return
	}
	p.rexHealth.busy = true
	cache, root := a.embyPublicCacheHandle(), a.cacheDir
	if kind == "metadata" {
		embyCancelMetadata(p)
		p.rexEnhance.cancel()
		p.rexEnhance = nil
	}
	go func() {
		var err error
		notice := ""
		switch kind {
		case "images":
			err = clearEmbyImageCache(root)
			notice = "已清理图片磁盘缓存；当前画面保留"
		case "metadata":
			err = cache.clear()
			notice = "已清理公共资料缓存"
		}
		if err != nil {
			notice = "缓存操作未完成，请稍后重试"
		}
		count, size := embyImageCacheUsage(root)
		stats := cache.stats()
		a.postTab(p, func() {
			if a.pluginAlive(p) {
				p.rexHealth = embyHealthState{at: time.Now(), images: count, imageBytes: size, metadata: stats, notice: notice}
			}
		})
	}()
}

func (a *app) embyRexCachePanel(c *ui.Context, p *pluginApp, key string) {
	if !p.rexHealth.busy && time.Since(p.rexHealth.at) > 30*time.Second {
		a.embyCacheAction(p, "stats")
	}
	state := p.rexHealth
	ui.Column(c.Key(key+":cache-panel")).FillWidth().Padding(18).Radius(16).Gap(10).
		Background(embyRexSurface).Border(1, embyRexBorder).Children(func() {
		rawText(c, "缓存管理").FontSize(17).FontWeight(700).TextColor(white)
		rawText(c, "只管理图片与公共资料，不删除下载、观看记录或用户媒体。").FontSize(12).TextColor(embyRexMuted)
		a.embyRexSimpleRow(c, key+":image-usage", "图片缓存", fmt.Sprintf("%d 项 · %.1f / 256 MiB · 7 天", state.images, float64(state.imageBytes)/(1<<20)), "")
		a.embyRexSimpleRow(c, key+":meta-usage", "公共资料", fmt.Sprintf("%d 项 · %.1f / 32 MiB", state.metadata.Entries, float64(state.metadata.Bytes)/(1<<20)), "")
		rawText(c, "评分 30 分钟 · 发现 1 小时 · 精确排期 10 分钟；过期按需更新。").FontSize(11.5).TextColor(embyRexMuted)
		if state.busy {
			rawText(c, "正在处理缓存…").FontSize(12).TextColor(embyRexMuted)
		} else {
			ui.Row(c).Wrap().Gap(8).Children(func() {
				if a.embyRexActionButton(c, key+":clear-covers", "清理图片缓存") {
					a.embyCacheAction(p, "images")
				}
				if a.embyRexActionButton(c, key+":clear-meta", "清理公共资料") {
					a.embyCacheAction(p, "metadata")
				}
				if a.embyRexActionButton(c, key+":cache-refresh", "刷新统计") {
					a.embyCacheAction(p, "stats")
				}
			})
		}
		if state.notice != "" {
			rawText(c, state.notice).FontSize(12).TextColor(embyRexGreen)
		}
	})
}

func (a *app) embyRexOnlineSkipSetting(c *ui.Context, key string) {
	ui.Column(c.Key(key + ":online-skip")).Gap(7).Children(func() {
		rawText(c, "在线片头片尾").FontSize(14).FontWeight(650).TextColor(white)
		rawText(c, tl("优先使用当前 Emby 版本提供的原生标记；缺失时可查询公共时间点。手动规则优先，不猜片头起点。")).FontSize(12).TextColor(embyRexMuted)
		ui.Row(c).Gap(8).Wrap().Children(func() {
			rawText(c, tl("公共时间点查询")).FontSize(12).TextColor(embyRexMuted)
			for _, opt := range []struct {
				label string
				off   bool
			}{{"开启", false}, {"关闭", true}} {
				if a.embyRexPill(c, key+":public-skip:"+opt.label, tl(opt.label), a.embyPublicSkipOff == opt.off) && a.embyPublicSkipOff != opt.off {
					a.embyPublicSkipOff = opt.off
					a.saveSettings()
					for _, p := range a.plugins {
						if p.id == "emby" && p.player != nil {
							p.player.remoteSkip.cancel()
							a.pluginStartRemoteSkipFetch(p, p.player)
						}
					}
				}
			}
		})
		ui.Row(c).Gap(8).Wrap().Children(func() {
			for _, opt := range []struct {
				label string
				auto  bool
			}{{"显示跳过按钮", false}, {"自动跳过", true}} {
				if a.embyRexPill(c, key+":auto-skip:"+opt.label, opt.label, a.embyOnlineAutoSkip == opt.auto) && a.embyOnlineAutoSkip != opt.auto {
					a.embyOnlineAutoSkip = opt.auto
					a.saveSettings()
				}
			}
		})
	})
}

func (a *app) embyRexDataView(c *ui.Context, p *pluginApp, key string) {
	ui.Column(c.Key(key + ":data")).Gap(16).Children(func() {
		rawText(c, "数据源与功能状态").FontSize(18).FontWeight(700).TextColor(white)
		ui.Text(c, tl("候选片单只按作品标识匹配已启用的媒体库。未匹配的作品不会出现在推荐中。")).FontSize(12).TextColor(embyRexMuted)
		s := a.embyRexEnhancements(p)
		if a.embyRexActionButton(c, key+":source-refresh", "刷新发现来源") {
			for _, spec := range embyRexDefaultModules {
				s.moduleShelf(spec, true)
			}
		}
		for _, spec := range embyRexDefaultModules {
			title, state, stamp := spec.Title, "尚未请求", ""
			s.mu.Lock()
			if e := s.shelves[spec.ID]; e != nil {
				switch {
				case e.Loading:
					state = "正在加载"
				case e.Error != "":
					state = "暂不可用 · " + e.Error
				case !e.At.IsZero():
					state = fmt.Sprintf("%s · %d 项", e.Source, len(e.Items))
					if e.Cached {
						state += " · 本地命中"
					}
				}
				if !e.At.IsZero() {
					stamp = e.At.Local().Format("15:04")
				}
			}
			matcher := s.libraryMatch
			s.mu.Unlock()
			if matcher != nil {
				matcher.mu.Lock()
				if entry := matcher.entries[spec.ID]; entry != nil {
					switch {
					case entry.Loading:
						state += " · " + tl("正在匹配媒体库…")
					case entry.Error != "":
						state += " · " + tl("本库查询失败")
					default:
						state += fmt.Sprintf(tl(" · 匹配 %d 部"), len(entry.Cards))
						if entry.Partial {
							state += " · " + tl("部分结果")
						}
					}
				}
				matcher.mu.Unlock()
			}
			a.embyRexSimpleRow(c, key+":source:"+spec.ID, title, state, stamp)
		}
		for _, source := range []struct{ id, label string }{{"tmdb", "TMDB"}, {"trakt", "Trakt"}, {"rottenTomatoes", "Rotten Tomatoes"}, {"platforms", "播出平台"}} {
			ready, failed := 0, 0
			for _, entry := range p.rexMetadataState {
				if !entry.at[source.id].IsZero() {
					if entry.result.Errors[source.id] != "" {
						failed++
					} else {
						ready++
					}
				}
			}
			note := "打开作品详情后按需查询"
			if ready+failed > 0 {
				note = fmt.Sprintf("%d 项已返回 · %d 项待补充；详情可查看各源原因", ready, failed)
			}
			a.embyRexSimpleRow(c, key+":ratings:"+source.id, source.label, note, "")
		}
		rawText(c, tl("评分优先使用已知身份和本地缓存。TMDB API 不可用时尝试官方公开页面；平台和精确排期仍需可用 API。拒绝访问、限流和未匹配不会伪装成有效评分。")).FontSize(11.5).TextColor(embyRexMuted)
		a.embyRexOnlineSkipSetting(c, key)
		a.embyRexCachePanel(c, p, key)
	})
}
