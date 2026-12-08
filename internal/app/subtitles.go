package app

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/aisub"
	"douyin/internal/dy"
	"douyin/internal/media"
	"douyin/internal/tiktok"
)

// subSizes are 字幕大小's choices, each scaling the size the stage gives
// subtitles; every player's take it. The bar's panels list them from
// subSizeScales, so that the two cannot drift apart.
var subSizes = func() []struct {
	label string
	scale float32
} {
	out := make([]struct {
		label string
		scale float32
	}, len(subSizeScales))
	for i, ch := range subSizeScales {
		out[i].label, out[i].scale = ch.label, ch.val
	}
	return out
}()

func (a *app) subtitleScale() float32 {
	for _, s := range subSizes {
		if s.scale == a.subSize {
			return s.scale
		}
	}
	return 1
}

// subtitleFont is the size of subtitles on a stage h high: 3.2% of it, as
// players grow captions with the picture, 15 at least, times 字幕大小.
func (a *app) subtitleFont(h float32) float32 {
	return max(15, h*0.032) * a.subtitleScale()
}

// 字幕样式: what stands behind the words, so that they read over any picture.
const (
	subStroke = "stroke" // 描边: a dark outline round each glyph
	subBox    = "box"    // 半透明底: a translucent plate behind the line
	subNone   = "none"   // 无: the words alone, a shadow under them
)

// The caption panel's choices, as the danmaku panel's (dmChoice): a pill row
// of them sets one.
var (
	subStyles     = []dmChoice[string]{{subStroke, "描边"}, {subBox, "半透明底"}, {subNone, "无"}}
	subPositions  = []dmChoice[float32]{{0.02, "靠下"}, {0.10, "居中"}, {0.22, "较高"}}
	subSizeScales = []dmChoice[float32]{{0.8, "小"}, {1, "标准"}, {1.25, "大"}, {1.5, "特大"}}
)

// captionLook is how captions look on a stage: the size 字幕大小 gives them,
// the ink and the plate 字幕样式, and where 字幕位置 puts them above the bar.
type captionLook struct {
	size       float32
	ink        ui.Color
	plate      ui.Color // behind the words; transparent for 描边 and 无
	padY, padX float32
	radius     float32
}

// captionStyle is 字幕样式 as it stands, 描边 when nothing was chosen.
func (a *app) captionStyle() string {
	switch a.subStyle {
	case subBox, subNone, subStroke:
		return a.subStyle
	}
	return subStroke
}

// captionPosition is 字幕位置 as it stands: the share of the picture's height
// the words sit above the bar, 靠下 when nothing was chosen.
func (a *app) captionPosition() float32 {
	if a.subPos > 0 {
		return a.subPos
	}
	return subPositions[0].val
}

// captionLook is how a caption looks on a stage stageH high.
func (a *app) captionLook(stageH float32) captionLook {
	size := a.subtitleFont(stageH)
	look := captionLook{size: size, ink: white, radius: 10}
	if a.captionStyle() == subBox {
		look.plate = ui.RGBA(0, 0, 0, 0.62)
		look.padY, look.padX = size*0.36, size*0.8
	}
	return look
}

// captionBottom is where a caption of a stage stageH high sits: above the bar
// that takes inset at the picture's bottom, as 字幕位置 puts it.
func (a *app) captionBottom(inset, stageH float32) float32 {
	return inset + stageH*a.captionPosition()
}

// captionText is the words of a caption, drawn as 字幕样式 says: an outline
// for 描边, a shadow for 无, plain for 半透明底, whose plate stands behind them.
func (a *app) captionText(c *ui.Context, text string, look captionLook) ui.Element {
	t := ui.Text(c, tl(text)).FontSize(look.size).TextColor(look.ink)
	switch a.captionStyle() {
	case subBox:
		return t
	case subNone:
		return t.TextShadow(0, 1, 3, ui.RGBA(0, 0, 0, 0.55))
	}
	return t.TextStroke(max(1, look.size*0.055), ui.RGBA(0, 0, 0, 0.88)).
		TextShadow(0, 1, 2, ui.RGBA(0, 0, 0, 0.35))
}

// captionDelayText is 字幕时间偏移 as the panel and the settings show it, in
// the halves of a second its steps move by — embyOffsetText rounds to whole
// seconds, which would show a 0.5 s shift as none.
func captionDelayText(d time.Duration) string {
	if d == 0 {
		return "0 秒"
	}
	sign := "+"
	if d < 0 {
		sign = "−"
		d = -d
	}
	return sign + strconv.FormatFloat(d.Seconds(), 'f', -1, 64) + " 秒"
}

// captionTime is the time of the cues to show when the playhead is at at: a
// positive 字幕时间偏移 puts the words later, so those of an earlier time show.
func (a *app) captionTime(at time.Duration) time.Duration { return at - a.subDelay }

// resetCaptionLook puts 字幕样式, 字幕位置, 字幕时间偏移 and 字幕大小 back.
func (a *app) resetCaptionLook() {
	a.subStyle, a.subPos, a.subDelay, a.subSize = "", 0, 0, 0
}

// subtitleSizeRow picks 字幕大小 at the foot of a subtitle menu.
func (a *app) subtitleSizeRow(c *ui.Context, key string) {
	ui.Box(c).FillWidth().Height(1).Margin(3, 0, 3, 0).Background(ui.RGBA(255, 255, 255, 0.12))
	ui.Row(c.Key(key)).Gap(3).Justify(ui.Center).Role(ui.RoleRadioGroup).Label(tl("字幕大小")).Children(func() {
		cur := a.subtitleScale()
		for _, s := range subSizes {
			on := s.scale == cur
			b := ui.ButtonBase(c.Key(key + ":" + s.label)).Role(ui.RoleRadio).Checked(on).Label(tl("字幕大小：" + s.label)).
				Height(26).PaddingX(8).Radius(6).Center().FocusRing(false)
			if on || b.Hovered() || b.FocusVisible() {
				b.Background(vid.press)
			}
			b.Children(func() {
				ui.Text(c, tl(s.label)).FontSize(12).FontWeight(onOff(on, 700, 500)).TextColor(onOff(on, vid.accent, vid.text)).SingleLine()
			})
			if b.Clicked() {
				a.subSize = s.scale
			}
		}
	})
}

func (a *app) preferredSubtitleLang() string {
	if a.subtitleLang != "" {
		return a.subtitleLang
	}
	if strings.EqualFold(a.ttRegion, "TW") || strings.EqualFold(a.ttRegion, "HK") {
		return "zh-Hant"
	}
	return "zh-Hans"
}

func (a *app) subtitleTranslateTarget() string {
	if strings.EqualFold(a.ttRegion, "TW") || strings.EqualFold(a.ttRegion, "HK") {
		return "zh-TW"
	}
	return "zh-CN"
}

func isChineseSubtitleLang(lang string) bool {
	low := strings.ToLower(strings.TrimSpace(lang))
	return low == "zh-hans" || low == "zh-hant" || strings.HasPrefix(low, "zh")
}

// ensureSubtitle loads the selected WebVTT subtitle track for s over pure Go HTTP,
// and translates non-Chinese cues into Chinese when auto-translation is enabled.
func (a *app) ensureSubtitle(s *slot) {
	if !a.isTikTok() || a.subtitlesOff || s == nil || s.v.Live != nil || len(s.v.Subtitles) == 0 {
		return
	}
	if s.subTrack < 0 || s.subTrack >= len(s.v.Subtitles) || (s.subLoadedURL == "" && !s.subPicked) {
		s.subTrack = tiktok.PickSubtitleTrack(s.v.Subtitles, a.preferredSubtitleLang())
		s.subPicked = true
	}
	if s.subTrack < 0 || s.subTrack >= len(s.v.Subtitles) {
		return
	}
	track := s.v.Subtitles[s.subTrack]
	if track.URL == "" {
		return
	}

	// If raw cues are already loaded, check whether we still need Chinese translation.
	if s.subLoadedURL == track.URL {
		if !a.subTranslateOff && !isChineseSubtitleLang(track.Lang) && len(s.subRawCues) > 0 && len(s.subTransCues) == 0 && !s.subTranslating && !s.subTransFailed {
			a.translateSubtitleCues(s, track.URL, s.subRawCues)
		}
		return
	}
	if s.subLoading {
		return
	}
	fetch := a.fetchSubtitle
	if fetch == nil && a.tt != nil {
		fetch = a.tt.FetchSubtitle
	}
	if fetch == nil {
		return
	}
	s.subLoading = true
	targetURL := track.URL
	trackLang := track.Lang
	wantTrans := !a.subTranslateOff && !isChineseSubtitleLang(trackLang)
	go func() {
		cues, err := fetch(targetURL)
		a.post(func() {
			s.subLoading = false
			s.subLoadedURL = targetURL
			if err != nil {
				return
			}
			s.subRawCues = cues
			s.subTransCues = nil
			s.subTransFailed = false
			if wantTrans && len(cues) > 0 && !a.subTranslateOff {
				a.translateSubtitleCues(s, targetURL, cues)
			}
		})
	}()
}

func originalSubtitleID(tracks []dy.SubtitleTrack, selected int) string {
	for _, tr := range tracks {
		if tr.Original && tr.ID != "" {
			return tr.ID
		}
	}
	if selected >= 0 && selected < len(tracks) && tracks[selected].ID != "" {
		return tracks[selected].ID
	}
	for _, tr := range tracks {
		if tr.ID != "" {
			return tr.ID
		}
	}
	return ""
}

func (a *app) translateSubtitleCues(s *slot, trackURL string, cues []tiktok.SubtitleCue) {
	if s == nil || len(cues) == 0 || s.subTranslating {
		return
	}
	itemID := s.v.ID
	subID := originalSubtitleID(s.v.Subtitles, s.subTrack)
	fn := a.translateCues
	if fn == nil && a.tt != nil {
		fn = func(in []tiktok.SubtitleCue, target string) ([]tiktok.SubtitleCue, error) {
			return a.tt.TranslateSubtitle(itemID, subID, in, target)
		}
	}
	if fn == nil {
		return
	}
	s.subTranslating = true
	target := a.subtitleTranslateTarget()
	copied := append([]tiktok.SubtitleCue(nil), cues...)
	go func() {
		translated, err := fn(copied, target)
		a.post(func() {
			s.subTranslating = false
			if s.subLoadedURL != trackURL {
				return
			}
			if err != nil || len(translated) == 0 {
				s.subTransFailed = true
				return
			}
			s.subTransCues = translated
		})
	}()
}

func (a *app) activeSubtitleCues(s *slot) []tiktok.SubtitleCue {
	if s == nil {
		return nil
	}
	if !a.subTranslateOff && len(s.subTransCues) > 0 {
		return s.subTransCues
	}
	return s.subRawCues
}

// toggleDescTranslation translates s.v.Desc to Chinese or toggles back to the original caption.
func (a *app) toggleDescTranslation(s *slot) {
	if s == nil || s.descTranslating {
		return
	}
	if s.descTrans != "" {
		s.descShowTrans = !s.descShowTrans
		return
	}
	desc := strings.TrimSpace(s.v.Desc)
	if desc == "" {
		return
	}
	itemID := s.v.ID
	fn := a.translateText
	if fn == nil && a.tt != nil {
		fn = func(text, target string) (string, error) {
			return a.tt.TranslateDescription(itemID, text, target)
		}
	}
	if fn == nil {
		a.toast = "翻译服务暂不可用"
		return
	}
	s.descTranslating = true
	target := a.subtitleTranslateTarget()
	go func() {
		translated, err := fn(desc, target)
		a.post(func() {
			s.descTranslating = false
			if err != nil {
				a.toast = "翻译失败：" + err.Error()
				return
			}
			s.descTrans = translated
			s.descShowTrans = true
		})
	}()
}

// commentTrans is a TikTok comment's translation: on its way (busy), or
// come and shown in place of the text until 原文 is clicked.
type commentTrans struct {
	text       string
	show, busy bool
}

// toggleCommentTranslation translates cm's text, or switches between the
// translation and the original once it has come (#51).
func (a *app) toggleCommentTranslation(sh *sheet, cm dy.Comment) {
	t := sh.trans[cm.ID]
	switch {
	case t != nil && t.busy:
		return
	case t != nil && t.text != "":
		t.show = !t.show
		return
	}
	fn := a.translateText
	if fn == nil && a.tt != nil {
		fn = a.tt.TranslateText
	}
	if fn == nil {
		a.toast = "翻译服务暂不可用"
		return
	}
	if sh.trans == nil {
		sh.trans = map[string]*commentTrans{}
	}
	t = &commentTrans{busy: true}
	sh.trans[cm.ID] = t
	text, target := cm.Text, a.subtitleTranslateTarget()
	go func() {
		translated, err := fn(text, target)
		a.post(func() {
			t.busy = false
			if err != nil {
				a.toast = "翻译失败：" + err.Error()
				return
			}
			t.text, t.show = translated, true
		})
	}()
}

// subtitleOverlay renders the active WebVTT cue above the bottom caption/controls safe zone.
func (a *app) subtitleOverlay(c *ui.Context, s *slot, at time.Duration, bottomInset, stageH float32) {
	cues := a.activeSubtitleCues(s)
	if !a.isTikTok() || a.subtitlesOff || a.clear || a.listen || s == nil || s.v.Live != nil || len(cues) == 0 {
		return
	}
	text := tiktok.ActiveSubtitle(cues, a.captionTime(at))
	if text == "" {
		return
	}
	look := a.captionLook(stageH)
	ui.Row(c.Key("subtitle-layer")).Absolute().Left(84).Right(84).Bottom(a.captionBottom(bottomInset, stageH)).
		Justify(ui.Center).AlignItems(ui.End).PassThrough().ZIndex(6).Children(func() {
		ui.Box(c.Key("subtitle-pill")).MaxWidth(look.size*42).Padding(look.padY, look.padX).Radius(look.radius).
			Background(look.plate).PassThrough().Children(func() {
			a.captionText(c, text, look).FontWeight(600).MaxLines(3).PassThrough()
		})
	})
}

func (a *app) slotAISubKey(s *slot) string {
	if s == nil || s.v.ID == "" {
		return ""
	}
	if a.isTikTok() {
		return "tt:" + s.v.ID
	}
	return "dy:" + s.v.ID
}

func (a *app) slotAISubSource(s *slot) aisub.StreamSource {
	if s == nil || s.v.ID == "" {
		return aisub.StreamSource{}
	}
	rawURL := s.v.PlayURL
	var opts media.StreamOptions
	if a.aiSub.on || a.aiSub.autoEnable && a.aiSub.cfg.Ready() {
		if s.v.Live != nil {
			opts = a.liveOptions()
		} else {
			opts = a.videoOptions(s.v)
		}
	}
	if s.v.Live != nil {
		if cands := liveCandidates(s.v, a.liveQuality, media.PreferH264); len(cands) > 0 {
			idx := min(max(s.stream, 0), len(cands)-1)
			rawURL = cands[idx]
		}
	}
	return aisub.StreamSource{
		Key:      a.slotAISubKey(s),
		URL:      rawURL,
		Headers:  opts.Headers,
		Client:   opts.Client,
		Live:     s.v.Live != nil,
		Duration: s.v.Duration,
		Media:    s.live,
	}
}

// subtitleMenu renders the player-bar caption toggle, auto-translate toggle,
// language picker, and AI real-time subtitle controls.
func (a *app) subtitleMenu(c *ui.Context, s *slot) {
	if s == nil || s.v.IsAlbum() {
		return
	}
	hasTikTokSubs := a.isTikTok() && s.v.Live == nil && len(s.v.Subtitles) > 0
	label := "字幕"
	active := false
	switch {
	case a.aiSub.on:
		label, active = "AI 字幕", true
	case hasTikTokSubs && a.subtitlesOff:
		label = "字幕关"
	case hasTikTokSubs && !a.subTranslateOff:
		label, active = "中文字幕", true
	case hasTikTokSubs:
		active = true
	}
	b := chip(c.Key("subtitle"), label, active)
	b.Label(tl("字幕：" + label))
	if b.Clicked() {
		a.subtitleOpen = !a.subtitleOpen
	}
	key := a.slotAISubKey(s)
	barMenu(c, "subtitle-menu", b, &a.subtitleOpen, 184, func() {
		offActive := !a.aiSub.on && (!hasTikTokSubs || a.subtitlesOff)
		if choice(c, "关闭字幕", offActive).Clicked() {
			a.subtitleOpen = false
			a.setAISubEnabled(false, key)
			if hasTikTokSubs {
				a.subtitlesOff = true
			}
		}
		if hasTikTokSubs {
			if choice(c, "自动译为中文", !a.aiSub.on && !a.subtitlesOff && !a.subTranslateOff).Clicked() {
				a.subtitleOpen = false
				a.setAISubEnabled(false, key)
				a.subtitlesOff = false
				a.subTranslateOff = !a.subTranslateOff
				if !a.subTranslateOff {
					s.subTransFailed = false
					a.ensureSubtitle(s)
				}
			}
			for i, tr := range s.v.Subtitles {
				selected := !a.aiSub.on && !a.subtitlesOff && i == s.subTrack
				if choice(c, tr.Label, selected).Clicked() {
					a.subtitleOpen = false
					a.setAISubEnabled(false, key)
					a.subtitlesOff = false
					a.subtitleLang = tr.Lang
					s.subTrack = i
					s.subPicked = true
					if s.subLoadedURL != tr.URL {
						s.subLoadedURL = ""
						s.subRawCues = nil
						s.subTransCues = nil
						s.subTransFailed = false
						a.ensureSubtitle(s)
					}
				}
			}
		}
		a.aiSubMenuItems(c, "dy-sub", key, func() { a.subtitleOpen = false }, nil)
		a.subtitleSizeRow(c, "subtitle-size")
	})
}
