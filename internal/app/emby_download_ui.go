package app

// Watching, keeping and finding a film: the page 在看 draws from the log, the
// page 下载 keeps films on this computer, and the button that asks for one.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/emby"
	"douyin/internal/media"
)

// embyWatchingPage reads the log and draws it: the figures are taken once per
// visit rather than every frame.
func (a *app) embyWatchingPage(c *ui.Context) {
	e := a.emby
	if !e.watchingRead {
		e.watching = embyWatchStatsOf(e.watch.all(), time.Now())
		e.watchingRead = true
	}
	a.embyWatchingView(c)
}

// sampleWatch adds the stretch just played to the film's total, so that 在看
// counts a film once however long it took. A jump no tick could make is a
// seek, which counts as nothing.
func (p *embyPlayer) sampleWatch(at time.Duration) {
	if p == nil {
		return
	}
	if at < p.wBase || at-p.wBase > 5*time.Second {
		p.wBase = at
		return
	}
	if p.paused || p.finished || p.seeking {
		p.wBase = at
		return
	}
	p.wAccum += at - p.wBase
	p.wBase = at
}

// recordWatch writes what played to 在看's log.
func (a *app) recordWatch(p *embyPlayer) {
	e := a.emby
	if e == nil || e.watch == nil || p == nil || p.wAccum < 30*time.Second {
		return
	}
	it := p.item
	if it.ID == "" {
		return
	}
	kind := "movie"
	name := it.Name
	series := ""
	if it.Type == "Episode" {
		kind = "episode"
		series = it.SeriesName
	}
	e.watch.Note(embyWatchEntry{
		ID: it.ID, Name: name, Series: series, Kind: kind,
		Genres: it.Genres, Seconds: int(p.wAccum.Seconds()), At: time.Now(),
	})
	e.watch.save()
	e.watchingRead = false
	p.wAccum = 0
}

// embyDownloadItem queues a film, taking the source the viewer would play.
func (a *app) embyDownloadItem(it emby.Item) {
	e := a.emby
	if e == nil || e.dl == nil {
		return
	}
	if _, ok := e.dl.Has(it.ID); ok {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		src, ok := embyBestSource(it)
		if !ok {
			return
		}
		info, err := e.svc.PlaybackWith(ctx, it.ID, emby.PlayOptions{MediaSourceID: src.ID})
		if err != nil {
			return
		}
		url, _ := e.svc.PlayURL(it.ID, src, emby.PlayOptions{MediaSourceID: src.ID})
		if url == "" {
			return
		}
		ext := ".mkv"
		switch strings.ToLower(src.Container) {
		case "mp4", "mov":
			ext = ".mp4"
		case "ts", "mpegts":
			ext = ".ts"
		}
		e.dl.Add(embyDownload{
			ID: it.ID, Name: it.Name, Series: it.SeriesName,
			Season: it.ParentIndexNumber, Ep: it.IndexNumber,
			Kind: onOff(it.Type == "Episode", "series", ""),
			Ext:  ext, URL: url, Total: int64(src.Size),
			Added: time.Now(),
		})
		a.post(func() {})
		_ = info
	}()
}

// embyDownloadsView is 下载: what is kept, what is coming, and the room a
// download takes.
func (a *app) embyDownloadsView(c *ui.Context) {
	e := a.emby
	winW, _ := a.roomSize(c)
	inset := embyPageInset(winW)
	list := e.dl.list()
	done, running, queued := e.dl.Stats()
	// The page redraws while something is moving, without polling the disk.
	if running+queued > 0 {
		c.After(400 * time.Millisecond)
	}
	var kept int64
	for _, t := range list {
		if t.State == embyDownloadDone {
			kept += t.Done
		}
	}
	ui.Scroll(c.Key("emby-downloads")).Grow(1).Padding(12, inset+barGutter, 40, inset).Gap(appleSpaceLn).Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			ui.Text(c, tl("下载")).FontSize(appleLarge).FontWeight(700).TextColor(pal.strong).SingleLine()
			ui.Text(c, tl(embyDownloadsLine(done, running, queued, kept))).FontSize(appleBody).
				TextColor(pal.muted).SingleLine()
		})
		if len(list) == 0 {
			ui.Column(c.Key("emby-dl-empty")).Padding(24).Radius(appleRPanel).Gap(6).
				Background(pal.raised).Border(1, pal.hairline).Children(func() {
				ui.Text(c, tl("还没有下载")).FontSize(appleHeadline).FontWeight(600).TextColor(pal.strong)
				ui.Text(c, tl("在影片页点「下载」，它会存到这台电脑上，断网也能看。")).FontSize(appleBody).TextColor(pal.muted)
			})
			return
		}
		for i, t := range list {
			a.embyDownloadRow(c, i, t)
		}
	})
}

// embyDownloadsLine is the line under the title.
func embyDownloadsLine(done, running, queued int, kept int64) string {
	if done+running+queued == 0 {
		return "没有下载"
	}
	parts := []string{fmt.Sprintf("%d 个已下载", done)}
	if running > 0 {
		parts = append(parts, fmt.Sprintf("%d 个下载中", running))
	}
	if queued > 0 {
		parts = append(parts, fmt.Sprintf("%d 个等待中", queued))
	}
	if kept > 0 {
		parts = append(parts, embySize(kept))
	}
	return strings.Join(parts, " · ")
}

// embyDownloadRow is one download: its name, its bar, and what may be done
// with it.
func (a *app) embyDownloadRow(c *ui.Context, i int, t embyDownload) {
	e := a.emby
	key := fmt.Sprintf("emby-dl:%d:%s", i, t.ID)
	ui.Row(c.Key(key)).Gap(12).AlignItems(ui.Center).Padding(12, 14, 12, 14).
		Radius(appleR).Background(pal.raised).Border(1, pal.hairline).Children(func() {
		ui.Column(c).Gap(6).Grow(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tl(t.Name)).FontSize(appleBody).FontWeight(600).TextColor(pal.text).SingleLine().Shrink(1).MinWidth(0)
				if t.Kind == "series" && t.Season > 0 && t.Ep > 0 {
					ui.Text(c, tl(fmt.Sprintf("第 %d 季 第 %d 集", t.Season, t.Ep))).
						FontSize(appleCaption).TextColor(pal.faint).SingleLine().Shrink(0)
				}
			})
			// The bar: how much of it is here.
			track := ui.Box(c).Height(6).Radius(3).MinWidth(0).
				Background(onOff(pal.dark, ui.RGBA(255, 255, 255, 0.08), ui.RGBA(17, 20, 30, 0.08)))
			track.Children(func() {
				share := float32(t.progress())
				if share < 0 {
					share = 0.02
				}
				if t.State == embyDownloadDone {
					share = 1
				}
				ui.Row(c).Height(6).Children(func() {
					ui.Box(c).Grow(maxFloat(share*100, 0.5)).Height(6).Radius(3).
						Background(onOff(t.State == embyDownloadFailed, ui.RGBA(228, 69, 59, 0.9), ui.RGBA(62, 170, 190, 0.9)))
					if share < 1 {
						ui.Box(c).Grow((1 - share) * 100).Height(6)
					}
				})
			})
			ui.Text(c, tl(embyDownloadNote(t))).FontSize(appleCaption).TextColor(pal.faint).SingleLine()
		})
		if t.State == embyDownloadRunning || t.State == embyDownloadQueued {
			if a.embyTextAction(c, key+":pause", "暂停") {
				e.dl.Pause(t.ID)
				a.emby.watchingRead = false
			}
		} else if t.State == embyDownloadPaused || t.State == embyDownloadFailed {
			if a.embyTextAction(c, key+":resume", "继续") {
				e.dl.Resume(t.ID)
			}
		}
		if t.State == embyDownloadDone {
			if a.embyTextAction(c, key+":play", "播放") {
				if path, ok := e.dl.Local(t.ID); ok {
					it := emby.Item{ID: t.ID, Name: t.Name, SeriesName: t.Series,
						IndexNumber: t.Ep, ParentIndexNumber: t.Season, Type: onOff(t.Kind == "series", "Episode", "Movie")}
					a.embyPlayLocal(it, path)
					return
				}
			}
		}
		if a.embyTextAction(c, key+":del", "删除") {
			e.dl.Remove(t.ID)
		}
	})
}

// embyDownloadNote is the line under a download's bar: how far it is, or why
// it stopped.
func embyDownloadNote(t embyDownload) string {
	switch t.State {
	case embyDownloadDone:
		return "已下载 · " + embySize(t.Done)
	case embyDownloadFailed:
		if t.Err != "" {
			return "失败：" + t.Err
		}
		return "失败"
	case embyDownloadPaused:
		if t.Total > 0 {
			return fmt.Sprintf("已暂停 %s / %s", embySize(t.Done), embySize(t.Total))
		}
		return "已暂停"
	case embyDownloadRunning:
		if t.Total > 0 {
			return fmt.Sprintf("%s / %s · %d%%", embySize(t.Done), embySize(t.Total), int(t.progress()*100))
		}
		return "下载中 · " + embySize(t.Done)
	}
	return "等待中"
}

// embyPlayLocal plays a film kept on this computer: the same stage, the same
// controls, and no server to ask.
func (a *app) embyPlayLocal(it emby.Item, path string) {
	e := a.emby
	if e == nil || a.win == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	gen := e.gen()
	p := &embyPlayer{item: it, svc: e.svc, qualityFirst: true, audioIdx: -1, subIdx: -1, gen: gen}
	if d := time.Duration(it.RunTimeTicks) * 100; d > 0 {
		p.known = d
	}
	p.loading = true
	e.player = p
	e.stack = append(e.stack, &embyPage{kind: embyPagePlayer, item: it})
	go func() {
		defer cancel()
		stream, err := openVOD(ctx, path, media.StreamOptions{}, false)
		if err != nil {
			a.post(func() { p.loading, p.errMsg = false, "打不开这个文件："+err.Error() })
			return
		}
		pl, err := vodPlayers(ctx, stream, false, 0)
		if err != nil {
			stream.Close()
			a.post(func() { p.loading, p.errMsg = false, "打不开这个文件："+err.Error() })
			return
		}
		a.post(func() {
			if p.gen != gen || e.player != p {
				pl.close()
				return
			}
			p.pl = pl
			p.clock = startEmbyClock(stream, 0)
			p.loading, p.started = false, true
			gain, muted := a.sound(modeEmby)
			p.applySpeed(a.speedOf(modeEmby))
			p.playMedia(gain, muted)
			p.say("本地文件")
		})
	}()
}
