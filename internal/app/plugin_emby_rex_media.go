package app

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

// This selection belongs to exactly one account, instance and episode. It is
// metadata only; neither opening the picker nor choosing a row resolves media.
type embyRexDetailMediaState struct {
	account                  uint64
	instance                 plugin.Instance
	episodeID                string
	sources                  []plugin.MediaSourceInfo
	dateCreated              string
	sourceID                 string
	audioIndex               int
	explicit                 bool
	quality                  string
	open, audioTab, expanded bool
	loading, attempted       bool
	err                      string
	generation               uint64
	cancel                   context.CancelFunc
}

func init() {
	for zh, en := range map[string]string{
		"播放资源": "Playback sources", "资源版本": "Source versions", "选择资源版本": "Choose source version", "视频版本": "Video versions", "音频": "Audio",
		"未知画质": "Unknown quality", "其他": "Other", "媒体库未提供资源技术信息": "The library did not provide source metadata", "加载媒体资料": "Load media metadata",
		"正在加载媒体资料…": "Loading media metadata…", "媒体资料暂时不可用，请重试": "Media metadata is unavailable. Try again.", "此来源不支持按需媒体资料": "This source does not support on-demand metadata",
		"展开媒体信息": "Expand media information", "收起媒体信息": "Collapse media information", "已选择": "Selected", "%d 个版本": "%d versions", "版本 %d": "Version %d",
		"未提供": "Not provided", "分辨率": "Resolution", "色彩范围": "Video range", "文件大小": "File size", "码率": "Bitrate", "帧率": "Frame rate", "编码": "Codec",
		"配置": "Profile", "基色": "Color primaries", "色彩空间": "Color space", "色彩传递": "Color transfer", "位深": "Bit depth", "声道数": "Channels", "声道布局": "Channel layout", "采样率": "Sample rate", "入库时间": "Added to library",
		"默认音轨": "Default audio", "音轨 %d": "Audio %d", "此版本未提供音轨信息": "No audio metadata for this version", "选择仅用于下一次播放": "Selection applies to the next explicit play action",
		"关闭资源选择": "Close source picker", "媒体源信息未知，不代表不可播放": "Unknown source metadata does not mean the title is unplayable", "视频": "Video", "来源：Emby 媒体库": "Source: Emby library",
		"服务器已禁用此版本的音轨切换": "The server disabled audio switching for this version", "文件码率": "File bitrate",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}

func embyRexDetailMediaEpisode(pl *pluginPlayer) string {
	if pl == nil {
		return ""
	}
	if pl.epIdx >= 0 && pl.epIdx < len(pl.episodes) {
		return pluginFirstNonEmpty(pl.episodes[pl.epIdx].ID, pl.episodes[pl.epIdx].Token)
	}
	if pl.card.ContentKind == "movie" || pl.card.ContentKind == "video" || pl.card.ContentKind == "episode" {
		return pl.card.ID
	}
	return ""
}

func embyRexDetailMediaFor(p *pluginApp, pl *pluginPlayer) *embyRexDetailMediaState {
	id := embyRexDetailMediaEpisode(pl)
	s := pl.rexDetailMedia
	if s == nil || s.account != p.rexAccountGen || s.instance != p.inst || s.episodeID != id {
		if s != nil && s.cancel != nil {
			s.cancel()
		}
		s = &embyRexDetailMediaState{account: p.rexAccountGen, instance: p.inst, episodeID: id, audioIndex: -1}
		pl.rexDetailMedia = s
	}
	if !s.attempted && len(s.sources) == 0 {
		if pl.detail.Card.ID == id {
			s.sources, s.dateCreated = pl.detail.MediaSources, pl.detail.DateCreated
		}
		if len(s.sources) == 0 && pl.epIdx >= 0 && pl.epIdx < len(pl.episodes) {
			s.sources = pl.episodes[pl.epIdx].MediaSources
		}
	}
	return s
}

// The root's explicit play entry calls this before resolving. A false result
// means no source preference from this detail may be carried to the target.
func embyRexDetailPlaybackPreference(p *pluginApp, pl *pluginPlayer, episodeID string) (string, bool) {
	if p == nil || pl == nil {
		return "", false
	}
	s := pl.rexDetailMedia
	if s == nil || !s.explicit || s.account != p.rexAccountGen || s.instance != p.inst || s.episodeID != episodeID || s.sourceID == "" {
		return "", false
	}
	for _, source := range s.sources {
		if source.ID != s.sourceID {
			continue
		}
		pref := "source/" + url.PathEscape(source.ID)
		if s.audioIndex >= 0 {
			if source.SupportsTranscoding != nil && !*source.SupportsTranscoding {
				return "", false
			}
			for _, stream := range source.Streams {
				if stream.Type == "Audio" && stream.Index == s.audioIndex {
					return fmt.Sprintf("%s/audio/%d", pref, stream.Index), true
				}
			}
			return "", false
		}
		return pref, true
	}
	return "", false
}

func embyRexMediaText(value string) string {
	value = strings.TrimSpace(value)
	lower := strings.ToLower(value)
	if len(value) > 160 || strings.ContainsAny(value, "\r\n\x00\\/") || strings.Contains(lower, "token=") || strings.Contains(lower, "api_key") || strings.Contains(lower, "password=") || strings.Contains(lower, "mediasourceid=") {
		return ""
	}
	return value
}

func embyRexMediaNumber(n float64) bool { return n > 0 && !math.IsNaN(n) && !math.IsInf(n, 0) }
func embyRexMediaQuality(source plugin.MediaSourceInfo) string {
	for _, stream := range source.Streams {
		if stream.Type != "Video" {
			continue
		}
		switch {
		case stream.Width >= 3800 || stream.Height >= 2000:
			return "4K"
		case stream.Width >= 1900 || stream.Height >= 1000:
			return "1080p"
		case stream.Width >= 1200 || stream.Height >= 700:
			return "720p"
		case stream.Width > 0 || stream.Height > 0:
			return "其他"
		}
	}
	return "未知画质"
}
func embyRexMediaQualities(sources []plugin.MediaSourceInfo) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, source := range sources {
		q := embyRexMediaQuality(source)
		if !seen[q] {
			seen[q] = true
			out = append(out, q)
		}
	}
	rank := map[string]int{"4K": 0, "1080p": 1, "720p": 2, "其他": 3, "未知画质": 4}
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i]] < rank[out[j]] })
	return out
}
func embyRexMediaSelected(s *embyRexDetailMediaState) *plugin.MediaSourceInfo {
	for i := range s.sources {
		if s.sources[i].ID == s.sourceID {
			return &s.sources[i]
		}
	}
	for i := range s.sources {
		if s.quality == "" || embyRexMediaQuality(s.sources[i]) == s.quality {
			return &s.sources[i]
		}
	}
	return nil
}
func embyRexMediaSourceName(source plugin.MediaSourceInfo, index int) string {
	for _, stream := range source.Streams {
		if stream.Type == "Video" {
			parts := []string{}
			for _, v := range []string{stream.VideoRange, strings.ToUpper(stream.Codec)} {
				if v = embyRexMediaText(v); v != "" {
					parts = append(parts, v)
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, " · ")
			}
		}
	}
	return fmt.Sprintf(tl("版本 %d"), index+1)
}
func embyRexMediaSummary(source plugin.MediaSourceInfo) string {
	parts := []string{}
	if source.SizeBytes > 0 {
		parts = append(parts, fmt.Sprintf("%.2f GiB", float64(source.SizeBytes)/(1<<30)))
	}
	if source.Bitrate > 0 {
		parts = append(parts, fmt.Sprintf("%.2f Mbps", float64(source.Bitrate)/1e6))
	}
	for _, stream := range source.Streams {
		if stream.Type == "Video" && embyRexMediaNumber(stream.FrameRate) {
			parts = append(parts, fmt.Sprintf("%.3g fps", stream.FrameRate))
			break
		}
	}
	return pluginFirstNonEmpty(strings.Join(parts, " · "), tl("媒体源信息未知，不代表不可播放"))
}
func embyRexMediaNeedsDetails(s *embyRexDetailMediaState) bool {
	if len(s.sources) == 0 {
		return true
	}
	selected := embyRexMediaSelected(s)
	return selected == nil || len(selected.Streams) == 0 || selected.SizeBytes <= 0 || selected.Bitrate <= 0
}

func (a *app) embyRexLoadMedia(p *pluginApp, pl *pluginPlayer, s *embyRexDetailMediaState) {
	if s.loading || s.attempted && s.err == "" || s.episodeID == "" || !embyRexMediaNeedsDetails(s) {
		return
	}
	staged, ok := p.inst.(plugin.StagedEnrichment)
	if !ok {
		s.err = tl("此来源不支持按需媒体资料")
		s.attempted = true
		return
	}
	s.loading, s.attempted, s.err = true, true, ""
	s.generation++
	generation := s.generation
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	s.cancel = cancel
	go func() {
		defer cancel()
		result, err := staged.BaseDetail(ctx, s.episodeID)
		a.postTab(p, func() {
			if generation != s.generation {
				return
			}
			s.loading, s.cancel = false, nil
			if !a.pluginAlive(p) || p.player != pl || !pl.detailOnly || p.rexAccountGen != s.account || p.inst != s.instance || pl.rexDetailMedia != s || embyRexDetailMediaEpisode(pl) != s.episodeID {
				return
			}
			if err != nil || result.Detail.Card.ID != s.episodeID {
				s.err = tl("媒体资料暂时不可用，请重试")
				return
			}
			s.sources, s.dateCreated = result.Detail.MediaSources, result.Detail.DateCreated
			if s.sourceID != "" {
				found := false
				for _, src := range s.sources {
					if src.ID == s.sourceID {
						found = true
					}
				}
				if !found {
					s.sourceID, s.explicit, s.audioIndex = "", false, -1
				}
			}
		})
	}()
}

func (a *app) embyRexDetailMediaView(c *ui.Context, p *pluginApp, pl *pluginPlayer, key string, width float32) {
	s := embyRexDetailMediaFor(p, pl)
	ui.Column(c.Key(key + ":media")).Width(width).Gap(12).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
			embyRexDetailHeading(c, "播放资源")
			qualities := embyRexMediaQualities(s.sources)
			if len(qualities) > 0 && s.quality == "" {
				s.quality = qualities[0]
			}
			for _, q := range qualities {
				if embyRexDetailPill(c, key+":quality:"+q, q, q == s.quality, false).Clicked() {
					s.quality = q
				}
			}
		})
		if len(s.sources) == 0 {
			ui.Text(c, tl("媒体库未提供资源技术信息")).FontSize(13).TextColor(embyRexMuted)
			if s.episodeID != "" && embyRexDetailQuietButton(c, key+":media-load", "加载媒体资料", !s.loading) {
				a.embyRexLoadMedia(p, pl, s)
			}
		} else {
			var group []int
			for i, src := range s.sources {
				if embyRexMediaQuality(src) == s.quality {
					group = append(group, i)
				}
			}
			if len(group) == 0 {
				s.quality = embyRexMediaQuality(s.sources[0])
				group = append(group, 0)
			}
			idx := group[0]
			for _, i := range group {
				if s.sources[i].ID == s.sourceID {
					idx = i
				}
			}
			src := s.sources[idx]
			b := ui.ButtonBase(c.Key(key+":source-stack")).Width(min(width, 410)).MinHeight(118).Padding(14, 16).Column().Gap(9).Radius(18).Background(embyRexSurface).
				Border(1, embyRexBorderHi).Label(tl("选择资源版本"))
			b.Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					rawText(c, embyRexMediaSourceName(src, idx)).FontSize(19).FontWeight(boldWeight(600)).TextColor(white).Grow(1).Shrink(1).MinWidth(0)
					if len(group) > 1 {
						rawText(c, fmt.Sprintf(tl("%d 个版本"), len(group))).FontSize(11).TextColor(embyRexMuted)
					}
					if src.ID == s.sourceID {
						ui.Icon(c, iconCheck).Size(18, 18).TextColor(embyRexGreen)
					}
				})
				rawText(c, embyRexMediaSummary(src)).FontSize(12).TextColor(embyRexMuted).MaxLines(2)
				ui.Text(c, tl("来源：Emby 媒体库")).FontSize(12).TextColor(embyRexMuted)
			})
			if b.Clicked() {
				s.open = true
				s.audioTab = false
				a.embyRexLoadMedia(p, pl, s)
			}
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				if embyRexDetailQuietButton(c, key+":media-expand", onOff(s.expanded, "收起媒体信息", "展开媒体信息"), true) {
					s.expanded = !s.expanded
					if s.expanded {
						a.embyRexLoadMedia(p, pl, s)
					}
				}
			})
			if s.expanded {
				if selected := embyRexMediaSelected(s); selected != nil {
					embyRexMediaFactsView(c, *selected, s.audioIndex, s.dateCreated, key, width)
				}
			}
		}
		if s.loading {
			ui.Text(c, tl("正在加载媒体资料…")).FontSize(12).TextColor(embyRexMuted)
		}
		if s.err != "" {
			rawText(c, s.err).FontSize(12).TextColor(embyRexMuted)
			if embyRexDetailQuietButton(c, key+":media-retry", "重试", !s.loading) {
				a.embyRexLoadMedia(p, pl, s)
			}
		}
	})
	a.embyRexMediaPicker(c, p, pl, s, key)
}

func (a *app) embyRexMediaPicker(c *ui.Context, p *pluginApp, pl *pluginPlayer, s *embyRexDetailMediaState, key string) {
	if !s.open {
		return
	}
	w, h := a.roomSize(c)
	panelW := max(float32(1), min(float32(680), w-32))
	ui.DialogBase(c.Key(key+":media-picker"), &s.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, .6))
		panel.Width(panelW).MaxHeight(max(float32(120), h-32)).Padding(18).Gap(12).Radius(20).Background(embyRexSurface).Border(1, embyRexBorderHi).Label(tl("资源版本"))
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("资源版本")).FontSize(20).TextColor(white).Grow(1)
			if iconButton(c.Key(key+":media-close"), iconClose, 18, white, "关闭资源选择").Clicked() {
				s.open = false
			}
		})
		ui.Row(c).Gap(8).Children(func() {
			if embyRexDetailPill(c, key+":media-video", "视频版本", !s.audioTab, false).Clicked() {
				s.audioTab = false
			}
			if embyRexDetailPill(c, key+":media-audio", "音频", s.audioTab, false).Clicked() {
				s.audioTab = true
			}
		})
		ui.Text(c, tl("选择仅用于下一次播放")).FontSize(11).TextColor(embyRexMuted)
		ui.Scroll(c.Key(key + ":media-picker-list")).MaxHeight(max(float32(60), h-220)).Shrink(1).Gap(10).Children(func() {
			if !s.audioTab {
				for i, source := range s.sources {
					if s.quality != "" && embyRexMediaQuality(source) != s.quality {
						continue
					}
					label := fmt.Sprintf(tl("版本 %d"), i+1)
					b := ui.ButtonBase(c.Key(fmt.Sprintf("%s:source:%d", key, i))).FillWidth().MinHeight(88).Padding(12).Column().Gap(8).Radius(12).Background(embyRexSurface2).Border(1, onOff(s.sourceID == source.ID, white, embyRexBorder)).Label(rawStr(label))
					b.Children(func() {
						ui.Row(c).Gap(8).Children(func() {
							rawText(c, label+" · "+embyRexMediaSourceName(source, i)).FontSize(14).TextColor(white).Grow(1).Shrink(1).MinWidth(0)
							if s.sourceID == source.ID {
								ui.Icon(c, iconCheck).Size(18, 18).TextColor(embyRexGreen)
							}
						})
						rawText(c, embyRexMediaSummary(source)).FontSize(12).TextColor(embyRexMuted).MaxLines(2)
					})
					if b.Clicked() {
						s.sourceID, s.audioIndex, s.explicit = source.ID, -1, true
						a.embyRexLoadMedia(p, pl, s)
					}
				}
			} else if source := embyRexMediaSelected(s); source != nil {
				audioDisabled := source.SupportsTranscoding != nil && !*source.SupportsTranscoding
				if audioDisabled {
					ui.Text(c, tl("服务器已禁用此版本的音轨切换")).FontSize(12).TextColor(embyRexMuted)
				}
				if embyRexDetailPill(c, key+":audio-default", "默认音轨", s.audioIndex < 0, false).Clicked() {
					s.sourceID, s.audioIndex, s.explicit = source.ID, -1, true
				}
				count := 0
				for _, stream := range source.Streams {
					if stream.Type != "Audio" {
						continue
					}
					count++
					label := fmt.Sprintf(tl("音轨 %d"), stream.Index)
					b := ui.ButtonBase(c.Key(fmt.Sprintf("%s:audio:%d", key, stream.Index))).FillWidth().MinHeight(54).Padding(10).Column().Gap(4).Radius(10).Disabled(audioDisabled).Background(embyRexSurface2).Border(1, onOff(s.audioIndex == stream.Index, white, embyRexBorder)).Label(rawStr(label))
					b.Children(func() {
						rawText(c, label+" · "+pluginFirstNonEmpty(embyRexMediaText(stream.Title), embyRexMediaText(stream.Language), tl("未提供"))).FontSize(13).TextColor(white)
						rawText(c, strings.TrimSpace(strings.ToUpper(embyRexMediaText(stream.Codec))+" "+embyRexMediaText(stream.ChannelLayout))).FontSize(11).TextColor(embyRexMuted)
					})
					if b.Clicked() {
						s.sourceID, s.audioIndex, s.explicit = source.ID, stream.Index, true
					}
				}
				if count == 0 {
					ui.Text(c, tl("此版本未提供音轨信息")).FontSize(13).TextColor(embyRexMuted)
				}
			}
		})
	})
}

func embyRexMediaFacts(source plugin.MediaSourceInfo, stream plugin.MediaStreamInfo) []embyRexDetailFact {
	facts := []embyRexDetailFact{}
	add := func(label, value string) {
		facts = append(facts, embyRexDetailFact{label, pluginFirstNonEmpty(value, tl("未提供"))})
	}
	integer := func(n int) string {
		if n > 0 {
			return fmt.Sprint(n)
		}
		return ""
	}
	add("编码", strings.ToUpper(embyRexMediaText(stream.Codec)))
	add("配置", embyRexMediaText(stream.Profile))
	if stream.Type == "Video" {
		resolution := ""
		if stream.Width > 0 && stream.Height > 0 {
			resolution = fmt.Sprintf("%d × %d", stream.Width, stream.Height)
		}
		add("分辨率", resolution)
		add("色彩范围", embyRexMediaText(stream.VideoRange))
		size := ""
		if source.SizeBytes > 0 {
			size = fmt.Sprintf("%.2f GiB", float64(source.SizeBytes)/(1<<30))
		}
		add("文件大小", size)
		fps := ""
		if embyRexMediaNumber(stream.FrameRate) {
			fps = fmt.Sprintf("%.3g fps", stream.FrameRate)
		}
		add("帧率", fps)
		add("基色", embyRexMediaText(stream.ColorPrimaries))
		add("色彩空间", embyRexMediaText(stream.ColorSpace))
		add("色彩传递", embyRexMediaText(stream.ColorTransfer))
		add("位深", integer(stream.BitDepth))
	} else {
		add("语言", embyRexMediaText(stream.Language))
		add("声道数", integer(stream.Channels))
		add("声道布局", embyRexMediaText(stream.ChannelLayout))
		rate := ""
		if stream.SampleRate > 0 {
			rate = fmt.Sprintf("%d Hz", stream.SampleRate)
		}
		add("采样率", rate)
	}
	bitrate := stream.Bitrate
	bitrateLabel := "码率"
	if bitrate <= 0 && stream.Type == "Video" {
		bitrate = source.Bitrate
		bitrateLabel = "文件码率"
	}
	value := ""
	if bitrate > 0 {
		value = fmt.Sprintf("%.2f Mbps", float64(bitrate)/1e6)
	}
	add(bitrateLabel, value)
	return facts
}
func embyRexMediaFactsView(c *ui.Context, source plugin.MediaSourceInfo, audioIndex int, date, key string, width float32) {
	ui.Row(c.Key(key + ":media-facts")).Width(width).Gap(12).Wrap().AlignItems(ui.Start).Children(func() {
		for _, kind := range []string{"Video", "Audio"} {
			var selected *plugin.MediaStreamInfo
			for i := range source.Streams {
				stream := &source.Streams[i]
				if stream.Type == kind && (selected == nil || stream.Default) {
					selected = stream
				}
			}
			if kind == "Audio" && audioIndex >= 0 {
				for i := range source.Streams {
					if source.Streams[i].Type == "Audio" && source.Streams[i].Index == audioIndex {
						selected = &source.Streams[i]
						break
					}
				}
			}
			if selected == nil {
				continue
			}
			cellW := min(width, float32(360))
			ui.Column(c.Key(key+":facts:"+kind)).Width(cellW).Padding(14).Gap(8).Radius(14).Background(embyRexSurface).Border(1, embyRexBorder).Children(func() {
				embyRexDetailHeading(c, onOff(kind == "Video", "视频", "音频"))
				for _, fact := range embyRexMediaFacts(source, *selected) {
					ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
						ui.Text(c, tl(fact.Label)).Width(78).FontSize(12).TextColor(embyRexMuted)
						rawText(c, fact.Value).MaxWidth(max(float32(1), cellW-116)).FontSize(12).TextColor(white)
					})
				}
			})
		}
	})
	if parsed, err := time.Parse(time.RFC3339Nano, date); err == nil {
		date = parsed.Format("2006-01-02 15:04 MST")
	} else {
		date = embyRexDetailDate(date)
	}
	if date != "" {
		rawText(c, tl("入库时间")+" · "+date).FontSize(12).TextColor(embyRexMuted)
	}
}
