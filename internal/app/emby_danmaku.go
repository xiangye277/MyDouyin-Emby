package app

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/danmu"
	"douyin/internal/dy"
	"douyin/internal/emby"
	"douyin/internal/media"
)

// embyDanmaku is the bullet comments of the item playing: the source's match
// for it, the comments themselves, and the field they fly over.
type embyDanmaku struct {
	loaded, loading bool
	err             string
	gen             int
	match           danmu.Match
	comments        []danmu.Comment
	field           dmField
	menuOpen        bool
	// asked is the name matching was asked about, so a retry of the same item
	// does not ask the source twice.
	asked string
}

// setDanmuSources stores the aggregators bullet comments come from, and drops
// the client built for the old ones.
func (a *app) setDanmuSources(sources []string) {
	var out []string
	seen := map[string]bool{}
	for _, s := range sources {
		b := danmu.NormalizeBase(s)
		if b == "" || seen[b] {
			continue
		}
		seen[b] = true
		out = append(out, b)
	}
	a.danmuSources = out
	a.danmuCli, a.danmuCliKey = nil, ""
}

// danmuClient is the client of the sources as they are now.
func (a *app) danmuClient() *danmu.Client {
	key := strings.Join(a.danmuSources, "\n")
	if a.danmuCli != nil && a.danmuCliKey == key {
		return a.danmuCli
	}
	a.danmuCli = danmu.New(danmu.Config{Sources: a.danmuSources})
	a.danmuCliKey = key
	return a.danmuCli
}

// embyDanmakuNames is what to ask a source about, best first. The server's own
// name for the file comes first — "蜘蛛侠：崭新之日.2026 - 25.4G", which is the
// release's name less its size — then the item's title and year. The media
// source's Path is not a file name here: this server sets it to the stream's
// own address, which no aggregator can read.
func (a *app) embyDanmakuNames(p *embyPlayer) []string {
	if p == nil {
		return nil
	}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		for _, have := range out {
			if have == s {
				return
			}
		}
		out = append(out, s)
	}
	if name := embySourceFileName(p.source.Name); name != "" {
		add(name)
	}
	if path := strings.TrimSpace(p.source.Path); path != "" && !strings.ContainsAny(path, "?&") {
		base := filepath.Base(strings.ReplaceAll(path, "\\", "/"))
		if base != "" && base != "." && base != "/" && strings.Contains(base, ".") {
			add(base)
		}
	}
	title := strings.TrimSpace(p.item.Name)
	if title != "" {
		if year := p.item.ProductionYear; year > 0 {
			add(title + "." + strconv.Itoa(year))
		}
		add(title)
	}
	if p.series.Name != "" && p.series.Name != title {
		add(p.series.Name)
	}
	return out
}

// embySourceFileName strips the size a media source's name ends in —
// "101忠狗.1961 - 20.6G" is the file "101忠狗.1961" — leaving the name a
// danmaku source can parse.
func embySourceFileName(name string) string {
	s := strings.TrimSpace(name)
	if i := strings.LastIndex(s, " - "); i > 0 {
		if embySizeTail(strings.TrimSpace(s[i+3:])) {
			s = strings.TrimSpace(s[:i])
		}
	}
	return s
}

// embySizeTail reports whether tail is a size — "25.4G", "20.6 GB", "700MB" —
// which is what a media source's name ends in and a file's does not.
func embySizeTail(tail string) bool {
	tail = strings.TrimSpace(tail)
	if tail == "" {
		return false
	}
	if c := tail[len(tail)-1]; c == 'B' || c == 'b' {
		tail = strings.TrimSpace(tail[:len(tail)-1])
		if tail == "" {
			return true
		}
	}
	switch tail[len(tail)-1] {
	case 'K', 'k', 'M', 'm', 'G', 'g', 'T', 't':
		tail = strings.TrimSpace(tail[:len(tail)-1])
	default:
		return false
	}
	if tail == "" {
		return false
	}
	digits := 0
	for _, r := range tail {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '.' || r == ',':
		default:
			return false
		}
	}
	return digits > 0
}

// danmuTitleKey is a title reduced to what two sources agree on: letters,
// digits and Chinese, no punctuation or spacing.
func danmuTitleKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 0x4e00 && r <= 0x9fff:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// embyDanmakuFits reports whether a source's match is the item at all: an
// aggregator asked about a name it half recognises answers with its best
// guess, and another film's comments over this one would be worse than none.
func embyDanmakuFits(m danmu.Match, it emby.Item) bool {
	have := danmuTitleKey(m.Anime)
	if have == "" {
		return false
	}
	for _, title := range []string{it.Name, it.SeriesName} {
		want := danmuTitleKey(title)
		if len(want) < 2 {
			continue
		}
		if strings.Contains(have, want) || strings.Contains(want, have) {
			return true
		}
	}
	return false
}

// embyLoadDanmaku asks the sources for the item's bullet comments: the file
// name first, then the title, until one source recognises it. A failure is
// said in the player's menu, not over the picture: no comments is how most
// films outside the aggregators' catalogues play.
func (a *app) embyLoadDanmaku(p *embyPlayer) {
	if p == nil || a.dmOff || p.svc == nil {
		return
	}
	names := a.embyDanmakuNames(p)
	if len(names) == 0 {
		return
	}
	cli := a.danmuClient()
	if len(cli.Sources()) == 0 {
		p.dm.loaded, p.dm.err = true, "没有配置弹幕源"
		return
	}
	p.dm.gen++
	gen := p.dm.gen
	p.dm.loading, p.dm.err = true, ""
	p.dm.asked = names[0]
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		var match danmu.Match
		var err error
		found := false
		for _, name := range names {
			var m danmu.Match
			var ok bool
			m, ok, err = cli.Match(ctx, name)
			if err != nil {
				break
			}
			if ok && embyDanmakuFits(m, p.item) {
				match, found = m, true
				break
			}
		}
		if !found {
			a.post(func() {
				if p.dm.gen != gen {
					return
				}
				p.dm.loading, p.dm.loaded = false, true
				p.dm.comments, p.dm.field = nil, dmField{}
				if err != nil {
					p.dm.err = "弹幕源没有响应：" + err.Error()
				} else {
					p.dm.err = ""
				}
				media.VideoDiagf("emby danmaku: no match for %q (err=%v)", p.dm.asked, err)
			})
			return
		}
		cues, cerr := cli.Comments(ctx, match)
		a.post(func() {
			if p.dm.gen != gen {
				return
			}
			p.dm.loading, p.dm.loaded = false, true
			if cerr != nil {
				p.dm.err = "弹幕没取到：" + cerr.Error()
				return
			}
			p.dm.err, p.dm.match = "", match
			p.dm.comments, p.dm.field = cues, dmField{}
			media.VideoDiagf("emby danmaku: %q matched %q (%s) in %s: %d comments",
				p.dm.asked, match.Anime, match.Episode, match.Source, len(cues))
		})
	}()
}

// embyEnsureDanmaku loads the comments once they are wanted and not loaded.
func (a *app) embyEnsureDanmaku(p *embyPlayer) {
	if p == nil || a.dmOff || p.dm.loaded || p.dm.loading || p.dm.comments != nil {
		return
	}
	a.embyLoadDanmaku(p)
}

// embyFly is the bullet comments flying over p's picture, w×h, from the
// item's own clock less the offset the viewer set.
func (a *app) embyFly(p *embyPlayer, w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
	if p == nil || p.paused && p.seeking {
		return nil, -1
	}
	at := p.at() + a.danmuOffset - time.Duration(float64(late)*a.speedOf(modeEmby))
	flying, next := flyDanmakuArea(a, &p.dm.field, p.dm.comments, func(c danmu.Comment) dy.Danmaku {
		return dy.Danmaku{At: c.At, Text: c.Text}
	}, at, w, h, pt)
	if next > 0 {
		next = time.Duration(float64(next) / a.speedOf(modeEmby))
	}
	return flying, next
}

// embyPictureBand is where the picture sits inside a stage that may show it
// letterboxed, which is where the comments belong: over the film, not the bars.
func embyPictureBand(vp videoPlayer, stage ui.Rect) (top, height float32) {
	if vp == nil {
		return 0, stage.H
	}
	vw, vh := vp.Size()
	if vw <= 0 || vh <= 0 || stage.W <= 0 || stage.H <= 0 {
		return 0, stage.H
	}
	h := stage.W * float32(vh) / float32(vw)
	if h >= stage.H {
		return 0, stage.H
	}
	return (stage.H - h) / 2, h
}

// embyDanmakuBand draws the comments over the picture. They fill the picture
// as 显示区域 says and the bar lies over them when it shows, as a player's
// does: taking the bar's room out of the area would stop 满屏 short of the
// bottom of the picture.
func (a *app) embyDanmakuBand(c *ui.Context, p *embyPlayer, stage ui.Rect, overBar bool) {
	if p == nil || a.dmOff || len(p.dm.comments) == 0 || p.pl.vp == nil {
		a.clearDanmakuCanvases()
		return
	}
	top, height := embyPictureBand(p.pl.vp, stage)
	ui.Box(c.Key("emby-danmaku-band")).Absolute().Top(top).Left(0).Right(0).Height(height).PassThrough().Children(func() {
		a.danmakuLayer(c, "emby-danmaku-layer", !p.paused, func(w, h float32, late time.Duration, pt dmPointer) ([]dmFlying, time.Duration) {
			if overBar { // the pointer on the bar holds no comment still
				pt = dmPointer{}
			}
			return a.embyFly(p, w, h, late, pt)
		})
	})
}

// embyDanmakuChip is 弹幕 on the bar: whether the comments show, and the
// panel that says where they came from and how they look. The switch and the
// settings share the panel, so the bar keeps one control for the comments and
// one for the captions, not four.
func (a *app) embyDanmakuChip(c *ui.Context, p *embyPlayer) {
	label := "弹幕"
	switch {
	case a.dmOff:
		label = "弹幕关"
	case p.dm.loading:
		label = "弹幕…"
	}
	btn := chip(c.Key("emby-dm"), label, !a.dmOff && len(p.dm.comments) > 0)
	btn.Label(tl("弹幕：" + label))
	if btn.Clicked() {
		p.openMenu(&p.dm.menuOpen)
		if p.dm.menuOpen {
			a.embyEnsureDanmaku(p)
		}
	}
	barMenu(c, "emby-dm-menu", btn, &p.dm.menuOpen, 272, func() {
		a.embyDanmakuMenuItems(c, p)
	})
}

// embyDanmakuMenuItems says where the comments came from, lets them be
// retried or shifted, and says how they look, all of it changed as it is
// picked.
func (a *app) embyDanmakuMenuItems(c *ui.Context, p *embyPlayer) {
	key := "emby-dm"
	st := a.danmakuStyle()
	embyMenuHead(c, key, "弹幕", "重置弹幕设置", st != defaultDanmakuStyle, func() {
		a.setDanmakuStyle(defaultDanmakuStyle)
	})
	ui.Row(c.Key(key + "-on")).Height(26).Gap(6).AlignItems(ui.Center).Children(func() {
		if dmToggle(c, key+"-show", "显示弹幕", "显示弹幕开关", !a.dmOff).Clicked() {
			a.dmOff = !a.dmOff
			p.dm.field = dmField{}
			if !a.dmOff {
				a.embyEnsureDanmaku(p)
			}
		}
		ui.Spacer(c)
		switch {
		case p.dm.loading:
			ui.Text(c, tl("正在匹配…")).FontSize(11).TextColor(vid.faint)
		case len(p.dm.comments) > 0:
			ui.Text(c, tl("共 "+strconv.Itoa(len(p.dm.comments))+" 条")).FontSize(11).TextColor(vid.faint)
		}
	})
	embyMenuChoice(c, key+"-size", "字号", dmSizeChoices, st.Size, func(v float32) {
		st.Size = v
		a.setDanmakuStyle(st)
	})
	embyMenuChoice(c, key+"-opacity", "透明", dmOpacityChoices, st.Opacity, func(v float32) {
		st.Opacity = v
		a.setDanmakuStyle(st)
	})
	embyMenuChoice(c, key+"-area", "区域", dmAreaChoices, st.Area, func(v float32) {
		st.Area = v
		a.setDanmakuStyle(st)
	})
	embyMenuChoice(c, key+"-speed", "速度", dmSpeedChoices, st.Speed, func(v float64) {
		st.Speed = v
		a.setDanmakuStyle(st)
	})
	embyMenuChoice(c, key+"-stroke", "样式", dmStrokeChoices, st.Stroke, func(v string) {
		st.Stroke = v
		a.setDanmakuStyle(st)
	})
	ui.Row(c.Key(key + "-filter")).Height(26).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("过滤")).FontSize(11.5).FontWeight(600).TextColor(vid.muted).Width(42)
		if dmToggle(c, key+"-merge", "合并重复", "合并重复弹幕", !a.dmMergeOff).Clicked() {
			a.dmMergeOff = !a.dmMergeOff
		}
		block := "屏蔽词"
		if n := len(a.dmBlock); n > 0 {
			block += " " + strconv.Itoa(n)
		}
		if dmToggle(c, key+"-block", block, "管理屏蔽词", len(a.dmBlock) > 0).Clicked() {
			p.dm.menuOpen = false
			a.openSettings(settingsWatch)
		}
	})
	embyMenuPart(c)
	ui.Row(c.Key(key + "-src")).Gap(6).AlignItems(ui.Center).Children(func() {
		line := ""
		switch {
		case p.dm.loading:
			line = "正在向弹幕源匹配这一部…"
		case p.dm.err != "":
			line = p.dm.err
		case len(p.dm.comments) == 0:
			line = "这部没有弹幕，或弹幕源不认识它"
		default:
			line = p.dm.match.Anime
			if p.dm.match.Episode != "" {
				line += " · " + p.dm.match.Episode
			}
		}
		ui.Text(c, tl(line)).FontSize(11).TextColor(vid.faint).MaxWidth(196).MaxLines(2).Grow(1).Shrink(1).MinWidth(0)
		if chip(c.Key(key+"-refetch"), "重新匹配", false).Clicked() {
			p.dm.loaded, p.dm.comments, p.dm.field = false, nil, dmField{}
			p.dm.menuOpen = false
			a.embyLoadDanmaku(p)
		}
	})
	ui.Row(c.Key(key + "-shift")).Height(28).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl("时间")).FontSize(11.5).FontWeight(600).TextColor(vid.muted).Width(42)
		for _, step := range []int{-1, 1} {
			step := step
			label := "+1 秒"
			if step < 0 {
				label = "−1 秒"
			}
			if chip(c.Key(key+"-shift"+strconv.Itoa(step)), label, false).Clicked() {
				a.danmuOffset += time.Duration(step) * time.Second
				p.dm.field = dmField{}
				a.saveSettings()
			}
		}
		ui.Spacer(c)
		ui.Text(c, tl(embyOffsetText(a.danmuOffset))).FontSize(12).TextColor(vid.text)
	})
	ui.Text(c, tl("倍速播放时自动保持弹幕阅读速度")).FontSize(10.5).TextColor(vid.faint)
}

// embyOffsetText is the offset as the menu shows it.
func embyOffsetText(d time.Duration) string {
	if d == 0 {
		return "0 秒"
	}
	sign := "+"
	if d < 0 {
		sign = "−"
		d = -d
	}
	return sign + strconv.FormatFloat(d.Seconds(), 'f', 0, 64) + " 秒"
}
