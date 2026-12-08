package app

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	"douyin/internal/badges"
	"douyin/internal/emby"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp"
)

// A resource names itself: its picture, its transfer, its sound, the platform
// that put it out. Rex draws those words as pictures — a table of patterns and
// a badge for each — and MyEmby reads the same table, so a film's page says
// 4K, Dolby Vision, Atmos and Netflix the way the scene writes them, in the
// marks the same table draws.

// embyBadgeArt is the badge's drawing, decoded once.
func (a *app) embyBadgeArt(b badges.Badge) *ui.Bitmap {
	e := a.emby
	if e == nil {
		return nil
	}
	if e.badgeArt == nil {
		e.badgeArt = map[string]*ui.Bitmap{}
	}
	if bmp, ok := e.badgeArt[b.ID]; ok {
		return bmp
	}
	raw, ok := b.Picture()
	if !ok {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	bmp := ui.NewBitmap(img)
	e.badgeArt[b.ID] = bmp
	return bmp
}

// embyBadgeText is the name a source is read by: the file's own name, which
// says where it came from, and the words a release would have written for
// what the server reports of its streams — 2160p, DV, Atmos, 7.1. Rex reads
// names because its own library is named that way; a server names the file,
// so the words the table looks for are written from the streams instead.
func embyBadgeText(it emby.Item, src emby.MediaSource) string {
	var w []string
	if s := embySourceName(src, it); s != "" {
		w = append(w, s)
	}
	if v, ok := embyStreamOf(src, "Video"); ok {
		switch {
		case v.Height >= 2000:
			w = append(w, "2160p")
		case v.Height >= 1000:
			w = append(w, "1080p")
		case v.Height >= 700:
			w = append(w, "720p")
		}
		transfer := strings.ToUpper(v.VideoRangeType + " " + v.VideoRange)
		switch {
		case strings.Contains(transfer, "DOVI"), strings.Contains(transfer, "DOLBY"):
			w = append(w, "DV")
		case strings.Contains(transfer, "HDR10PLUS"), strings.Contains(transfer, "HDR10+"):
			w = append(w, "HDR10+")
		case strings.Contains(transfer, "HDR10"):
			w = append(w, "HDR10")
		case strings.Contains(transfer, "HLG"), strings.Contains(transfer, "HDR"):
			w = append(w, "HDR")
		case v.Height > 0:
			w = append(w, "SDR")
		}
		switch strings.ToLower(v.Codec) {
		case "hevc", "h265":
			w = append(w, "HEVC")
		case "h264", "avc":
			w = append(w, "x264")
		case "av1":
			w = append(w, "AV1")
		}
	}
	if au, ok := embyStreamOf(src, "Audio"); ok {
		title := strings.ToLower(au.Title + " " + au.DisplayTitle + " " + au.Profile)
		switch strings.ToLower(au.Codec) {
		case "truehd":
			w = append(w, "TrueHD")
		case "dts":
			if strings.Contains(title, "x") && !strings.Contains(title, "ma") {
				w = append(w, "DTS:X")
			} else if strings.Contains(title, "ma") {
				w = append(w, "DTS-HD MA")
			} else if strings.Contains(title, "hd") {
				w = append(w, "DTS-HD")
			} else {
				w = append(w, "DTS")
			}
		case "eac3":
			w = append(w, "DD+")
		case "ac3":
			w = append(w, "DD 5.1")
		}
		if strings.Contains(title, "atmos") {
			w = append(w, "Atmos")
		}
		switch au.Channels {
		case 8:
			w = append(w, "7.1")
		case 6:
			w = append(w, "5.1")
		}
	}
	return strings.Join(w, " ")
}

// embyBadgeRow draws the marks name holds, h tall, in the table's order: the
// picture, then what it carries, then how it sounds, then where it came from.
func (a *app) embyBadgeRow(c *ui.Context, key, name string, h float32) {
	set, err := badges.Default()
	if err != nil || set == nil {
		return
	}
	grouped := set.Grouped(name)
	if len(grouped) == 0 {
		return
	}
	ui.Row(c.Key(key)).Gap(8).AlignItems(ui.Center).Children(func() {
		for _, g := range grouped {
			bmp := a.embyBadgeArt(g.Badge)
			if bmp == nil {
				continue
			}
			w, hh := bmp.Size()
			if w <= 0 || hh <= 0 {
				continue
			}
			ratio := float32(w) / float32(hh)
			ui.Image(c, bmp).AspectRatio(ratio).Height(h).Fit(ui.Contain)
		}
	})
}

// embySourceName is the name a source is read by: its own, and the file's,
// because a server names one and the release names the other.
func embySourceName(src emby.MediaSource, it emby.Item) string {
	parts := []string{src.Name, src.Path, it.Path, it.Name}
	var kept []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, " ")
}

// embyResources is the page's 播放资源 block: every version the server holds,
// each with what it is and the way to play it.
func (a *app) embyResources(c *ui.Context, e *embyApp, it emby.Item) {
	if len(it.MediaSources) == 0 {
		return
	}
	ui.Column(c.Key("emby-resources")).Gap(10).Children(func() {
		ui.Row(c.Key("emby-resources-head")).AlignItems(ui.End).Gap(8).Children(func() {
			ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, tl("播放资源")).FontSize(16).FontWeight(700).TextColor(pal.strong)
				ui.Text(c, tl(fmt.Sprintf("%d 个资源 · 选一个播放", len(it.MediaSources)))).
					FontSize(appleCaption).TextColor(pal.faint).SingleLine()
			})
		})
		ui.Column(c.Key("emby-resources-list")).Gap(8).Children(func() {
			for i, src := range it.MediaSources {
				src := src
				idx := i
				row := ui.Row(c.Key(fmt.Sprintf("emby-resource:%d", i))).Padding(12, 14).Radius(appleRCard).
					AlignItems(ui.Center).Gap(14).Background(pal.raised).Border(1, pal.cardBorder)
				row.Children(func() {
					ui.Column(c).Gap(6).Grow(1).MinWidth(0).Children(func() {
						name := src.Name
						if name == "" {
							name = it.Name
						}
						ui.Text(c, tl(name)).FontSize(13).FontWeight(600).TextColor(pal.text).
							SingleLine().MaxWidth(520)
						a.embyBadgeRow(c, fmt.Sprintf("emby-resource-badges:%d", idx), embyBadgeText(it, src), 20)
						if meta := embySourceMeta(src); meta != "" {
							ui.Text(c, tl(meta)).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
						}
						if a.embyTextAction(c, fmt.Sprintf("emby-resource-info:%d", idx),
							onOff(e.detail.infoOpen[src.ID], "收起媒体信息", "展开媒体信息")) {
							if e.detail.infoOpen == nil {
								e.detail.infoOpen = map[string]bool{}
							}
							e.detail.infoOpen[src.ID] = !e.detail.infoOpen[src.ID]
						}
						if e.detail.infoOpen[src.ID] {
							ui.Column(c.Key(fmt.Sprintf("emby-resource-facts:%d", idx))).Gap(6).Children(func() {
								for j, r := range embyMediaRows(it, src) {
									ui.Row(c.Key(fmt.Sprintf("emby-resource-fact:%d:%d", idx, j))).Gap(12).AlignItems(ui.Start).Children(func() {
										ui.Text(c, tl(r[0])).FontSize(appleCaption).TextColor(pal.faint).Width(72)
										ui.Text(c, tl(r[1])).FontSize(appleCaption).TextColor(pal.muted).Grow(1).MinWidth(0).MaxLines(3)
									})
								}
							})
						}
					})
					if tvPrimaryButton(c, fmt.Sprintf("emby-resource-play:%d", idx), "播放", 32) {
						a.embyPlaySource(it, emby.Item{}, nil, -1, it.Position(), src.ID)
					}
				})
			}
		})
	})
}

// embySourceMeta is what a source says of itself in one line: its picture,
// its size, its rate.
func embySourceMeta(src emby.MediaSource) string {
	var parts []string
	if v, ok := embyStreamOf(src, "Video"); ok {
		if r := embyResolution(v.Width, v.Height); r != "" {
			parts = append(parts, r)
		}
	}
	if src.Size > 0 {
		parts = append(parts, embySize(src.Size))
	}
	if b := embyMbps(src.Bitrate); b != "" {
		parts = append(parts, b)
	}
	if c := embyContainer(src.Container); c != "" {
		parts = append(parts, c)
	}
	return strings.Join(parts, " · ")
}

// embyMediaRows is the file as label and value, one row each: what it is,
// where it is, and what a player reads out of it.
func embyMediaRows(it emby.Item, src emby.MediaSource) [][2]string {
	rows := [][2]string{}
	add := func(label, value string) {
		if strings.TrimSpace(value) != "" {
			rows = append(rows, [2]string{label, value})
		}
	}
	add("文件", embyFirstNonEmpty(src.Name, it.Name))
	add("文件大小", embySize(src.Size))
	add("文件路径", embyFirstNonEmpty(src.Path, it.Path))
	add("容器", embyContainer(src.Container))
	add("码率", embyMbps(src.Bitrate))
	if v, ok := embyStreamOf(src, "Video"); ok {
		var parts []string
		if c := embyCodecName(v.Codec); c != "" {
			parts = append(parts, c)
		}
		if v.Width > 0 && v.Height > 0 {
			parts = append(parts, fmt.Sprintf("%d×%d", v.Width, v.Height))
		}
		if t := embyTransfer(v); t != "" {
			parts = append(parts, t)
		}
		if v.BitDepth > 0 {
			parts = append(parts, fmt.Sprintf("%d bit", v.BitDepth))
		}
		if v.ColorPrimaries != "" {
			parts = append(parts, strings.ToUpper(v.ColorPrimaries))
		}
		add("视频", strings.Join(parts, " · "))
	}
	if a, ok := embyStreamOf(src, "Audio"); ok {
		var parts []string
		if n := embyAudioName(a); n != "" {
			parts = append(parts, n)
		}
		if a.Language != "" {
			parts = append(parts, embyLanguage(a.Language))
		}
		add("音频", strings.Join(parts, " · "))
	}
	if subs := embySubtitleCount(src); subs != "" {
		add("字幕", subs)
	}
	return rows
}

// embySubtitleCount says how many subtitle tracks the file carries, in what
// languages.
func embySubtitleCount(src emby.MediaSource) string {
	var langs []string
	for _, s := range src.MediaStreams {
		if !strings.EqualFold(s.Type, "Subtitle") {
			continue
		}
		if s.Language != "" {
			langs = append(langs, embyLanguage(s.Language))
		} else {
			langs = append(langs, "未标语言")
		}
	}
	if len(langs) == 0 {
		return ""
	}
	return fmt.Sprintf("%d 条（%s）", len(langs), strings.Join(langs, "、"))
}

// embyLanguage is a language code as a person reads it.
func embyLanguage(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "zh", "chi", "zho", "zh-cn", "zh-hans":
		return "中文"
	case "zh-tw", "zh-hk", "zh-hant":
		return "繁体中文"
	case "en", "eng":
		return "英语"
	case "ja", "jpn":
		return "日语"
	case "ko", "kor":
		return "韩语"
	case "fr", "fre", "fra":
		return "法语"
	case "de", "ger", "deu":
		return "德语"
	case "es", "spa":
		return "西班牙语"
	case "und", "":
		return ""
	}
	return strings.ToUpper(code)
}
