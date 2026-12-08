package app

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/emby"
	"douyin/internal/media"
	"douyin/internal/tvbox"
)

const (
	embyReportEvery = 10 * time.Second
	embyHeadsUp     = 5 * time.Second
)

// embyQualityFirst is whether the item plays as it is, which is the default
// until the viewer turns it off.
func (a *app) embyQualityFirst() bool {
	if a.embyQualityFirstSaved == nil {
		return true
	}
	return *a.embyQualityFirstSaved
}

// embyQualityFor is the quality the player asks for: the file itself while
// quality comes first, else the bitrate the viewer chose.
func (a *app) embyQualityFor(first bool) emby.Quality {
	if first {
		return emby.Qualities[0]
	}
	return emby.QualityByID(a.embyQuality)
}

// embyStreamOptions is how to open source as the server offers it. A bare
// MPEG-TS is served as a virtual HLS of its byte ranges, which is the one
// form Media Engine demuxes it in; everything else goes through the loopback
// proxy as it is, or repacked when the container needs it.
func embyStreamOptions(src emby.MediaSource, headers map[string]string, client *http.Client, audioIdx, subIdx int, useFFmpeg bool, maxWidth int) media.StreamOptions {
	opts := media.StreamOptions{Headers: headers, Client: client, TSAudio: -1, MKVSubtitle: embySubtitleOrdinal(src, subIdx),
		FFmpeg: useFFmpeg, MaxWidth: maxWidth}
	switch strings.ToLower(src.Container) {
	case "ts", "mpegts", "m2ts", "mts":
		// Served as HLS of its own byte ranges: Media Engine then takes it,
		// decodes it on the graphics card, and plays its own sound, where the
		// file reader decodes a picture at a time in software.
		opts.TSAsHLS = true
		opts.Duration = time.Duration(src.RunTimeTicks) * 100
		opts.TSAudio = embyAudioOrdinal(src, audioIdx)
	}
	return opts
}

// embyDecodeWidth is how wide the picture is decoded: the stage's own width,
// within what is worth decoding. A 4K film decoded at 4K and then scaled down
// to a 1400-point window costs four times the memory and, on a machine without
// a hardware decoder, more time per frame than the frame has.
func (a *app) embyDecodeWidth() int {
	w := 1920
	if a.win != nil {
		if px, _ := a.win.ContentSize(); px > 0 {
			w = min(w, max(960, px))
		}
	}
	w &^= 1
	return w
}

// embySubtitleOrdinal is a subtitle stream's place among the source's subtitle
// tracks, which is how a container numbers them: the server's own index means
// nothing to the file.
func embySubtitleOrdinal(src emby.MediaSource, index int) int {
	if index < 0 {
		return -1
	}
	ordinal := 0
	for _, s := range src.MediaStreams {
		if s.Type != "Subtitle" {
			continue
		}
		if s.Index == index {
			return ordinal
		}
		ordinal++
	}
	return -1
}

// embyHasExternalSub reports whether one of tracks comes as a file of its own,
// which this player draws itself.
func embyHasExternalSub(tracks []emby.MediaStream) bool {
	for _, t := range tracks {
		if t.IsExternal {
			return true
		}
	}
	return false
}

// embyAudioOrdinal is which of source's sounds the viewer picked, by its
// place among them, -1 where they picked none: a bare MPEG-TS carries its
// tracks by position, and the server's own index means nothing to it.
func embyAudioOrdinal(src emby.MediaSource, index int) int {
	if index < 0 {
		return -1
	}
	ordinal := 0
	for _, s := range src.MediaStreams {
		if s.Type != "Audio" {
			continue
		}
		if s.Index == index {
			return ordinal
		}
		ordinal++
	}
	return -1
}

// embyNeedsHEVCExtension tells a stream that failed for want of a HEVC
// decoder — 10-bit, which Windows leaves to the Store's extension — from one
// that failed for any other reason.
func embyNeedsHEVCExtension(src emby.MediaSource, err error) bool {
	if err == nil || !strings.Contains(err.Error(), "0xc00d36c4") {
		return false
	}
	for _, s := range src.MediaStreams {
		if s.Type == "Video" && strings.EqualFold(s.Codec, "hevc") {
			return true
		}
	}
	return false
}

// embyPlayer is MyEmby's player: one item playing, with the episodes around
// it for 下一集 and 连播, and its sound and subtitle tracks.
type embyPlayer struct {
	item     emby.Item
	series   emby.Item // the series an episode belongs to, zero for a movie
	episodes []emby.Item
	epIdx    int
	svc      *emby.Client

	playback emby.PlaybackInfo
	source   emby.MediaSource
	// sourceID is the version the viewer picked on the item's page, "" for
	// whichever the server would have offered.
	sourceID   string
	playMethod string
	// cands is every source the server offered, ranked; candIdx is the line
	// playing now, and candTried how many of them failed for this open.
	cands     []embyCandidate
	candIdx   int
	candTried int
	quality   emby.Quality
	// dm is the film's bullet comments, from the sources in the settings.
	dm embyDanmaku
	// qualityFirst keeps the file as it is: the quality menu then offers the
	// original alone, and nothing caps the bitrate behind the viewer's back.
	qualityFirst bool
	// audioIdx and subIdx are the tracks chosen: -1 for none, -2 for the
	// server's pick.
	audioIdx, subIdx int
	// cues are an external subtitle track, drawn here rather than by the
	// server, and subGen counts the fetches so a late one is dropped.
	cues     []tvbox.SubtitleCue
	subGen   int
	subState string // "" ready, "loading", "failed"
	// subSrc is where the lines come from: "server" for the track the server
	// hands out, "file" for one read out of the container as it plays.
	subSrc string
	// cueCount is how many of the container's cues have been taken, and
	// cueTrack which track they came from, so a tick does nothing while
	// neither changes.
	cueCount int
	cueTrack int

	pl players

	loading  bool
	errMsg   string
	paused   bool
	started  bool
	stopped  bool
	finished bool
	seeking  bool
	seekTo   time.Duration
	resume   time.Duration
	// pendingSeek is where to go once the first picture is up: the stream is
	// opened at its start and jumped from there, because seeking a stream the
	// server has not indexed (a raw TS over HTTP) before it plays leaves the
	// player with no picture at all.
	pendingSeek time.Duration
	lastAt      time.Duration
	// known is how long it runs, when the player has not said yet.
	known time.Duration
	// clock reads the stream's time away from the drawing thread, and speed
	// is the rate it plays at, which the clock needs to move the bar on
	// between its readings.
	clock *embyClock
	speed float64
	// soundNote says why it plays without sound, "" when it plays with it.
	soundNote string

	// openedAt is when the stream was asked for, so the stage can say how
	// long it has been opening.
	openedAt time.Time

	// wAccum is how much of it has played, for 在看, and wBase where the
	// stretch being counted began.
	wAccum, wBase time.Duration

	// notice is a line the stage says for a few seconds — which line it
	// switched to, and why.
	notice                                    string
	noticeAt                                  time.Time
	qualityOpen, subOpen, audioOpen, lineOpen bool
	speedOpen                                 bool
	// hud is the bar's auto-hide: it comes up on the pointer's movement and
	// goes while the film plays on untouched.
	hud      hgStageHUD
	dragging bool
	dragAt   float32

	// statRing samples the proxy's byte count, for the bitrate the picture is
	// really arriving at: a burst while the player fills its buffer is not
	// what the film costs, so the window has to outlast it.
	statRing    []embyStat
	measuredBps int

	gen    int
	cancel context.CancelFunc
	// reportAt is when playback was last reported to the server.
	reportAt time.Time
}

// waiting is whether the stream is open but has shown no picture yet: a
// large file over a slow line takes a while, and the stage says so rather
// than showing black.
func (p *embyPlayer) waiting() bool {
	return p != nil && p.pl.vp != nil && !videoPictureReady(p.pl.vp) && p.errMsg == ""
}

// stalled is whether the stream has shown no picture for long enough that
// something is wrong: the server sent no media, or the line is too slow.
func (p *embyPlayer) stalled() bool {
	return p.waiting() && !p.openedAt.IsZero() && time.Since(p.openedAt) > 20*time.Second
}

// opening is what the stage says while it waits for the first picture.
func (p *embyPlayer) opening() string {
	switch waited := time.Since(p.openedAt); {
	case p.loading || waited < 4*time.Second:
		return "正在打开片源…"
	case waited < 15*time.Second:
		return "正在解码…"
	}
	return "片源较大或网络较慢，仍在载入…"
}

// playing is whether a picture is on screen, paused or not.
func (p *embyPlayer) playing() bool { return p != nil && p.pl.vp != nil }

// at is how far it played, from the clock's snapshot: the drawing thread
// never asks the engine, which would hold the frame while it loads or refills.
func (p *embyPlayer) at() time.Duration {
	if p == nil {
		return 0
	}
	if p.seeking {
		return p.seekTo
	}
	if p.pl.vp == nil {
		return p.resume
	}
	if p.clock != nil {
		return p.clock.at(!p.paused && !p.finished, p.rate())
	}
	// No clock yet: the last place a tick saw, which is where the stage's own
	// tick left it. The player itself is not asked, for the reason above.
	return p.lastAt
}

// rate is the speed it plays at, 1 until one is set.
func (p *embyPlayer) rate() float64 {
	if p == nil || p.speed <= 0 {
		return 1
	}
	return p.speed
}

// currentPos is where the bar shows the player, a seek it waits on included.
func (p *embyPlayer) currentPos() time.Duration {
	if p.seeking {
		return p.seekTo
	}
	return p.at()
}

// duration is how long the item runs: what the server said it runs, the
// clock's reading, then the item's own ticks. The engine is not asked, for the
// same reason at does not ask it.
func (p *embyPlayer) duration() time.Duration {
	if p == nil {
		return 0
	}
	if p.known > 0 {
		return p.known
	}
	if d := p.clock.length(); d > 0 {
		return d
	}
	return p.item.Duration()
}

func (p *embyPlayer) isSeeking() bool {
	if p.pl.live != nil {
		return p.pl.live.Seeking()
	}
	if cp, ok := p.pl.vp.(hgClockPlayer); ok {
		return cp.Seeking()
	}
	return false
}

// audioTracks are the item's sound tracks.
func (p *embyPlayer) audioTracks() []emby.MediaStream {
	var out []emby.MediaStream
	for _, s := range p.source.MediaStreams {
		if s.Type == "Audio" {
			out = append(out, s)
		}
	}
	return out
}

// subTracks are the item's subtitle tracks.
func (p *embyPlayer) subTracks() []emby.MediaStream {
	var out []emby.MediaStream
	for _, s := range p.source.MediaStreams {
		if s.Type == "Subtitle" {
			out = append(out, s)
		}
	}
	return out
}

// trackLabel is a track's name: its title, else its language and codec.
func trackLabel(s emby.MediaStream) string {
	switch {
	case s.DisplayTitle != "":
		return s.DisplayTitle
	case s.Title != "":
		return s.Title
	}
	parts := make([]string, 0, 2)
	if s.Language != "" {
		parts = append(parts, s.Language)
	}
	if s.Codec != "" {
		parts = append(parts, s.Codec)
	}
	return tvJoin(parts...)
}

// playMedia plays it, at the sound given.
func (p *embyPlayer) playMedia(gain float64, muted bool) {
	if p.pl.vp == nil {
		return
	}
	p.pl.vp.Play()
	p.applyVolume(gain, muted)
	if p.pl.live != nil {
		p.pl.live.Play()
	}
	p.paused = false
}

func (p *embyPlayer) pauseMedia() {
	if p.pl.vp == nil {
		return
	}
	p.pl.vp.Pause()
	if p.pl.live != nil {
		p.pl.live.Pause()
	}
	p.paused = true
}

func (p *embyPlayer) applyVolume(gain float64, muted bool) {
	if p.pl.live != nil {
		p.pl.live.SetLoudnessNorm(loudnessNormNow.Load())
		p.pl.live.SetMuted(muted)
		p.pl.live.SetVolume(gain)
	}
	if cp, ok := p.pl.vp.(hgClockPlayer); ok {
		cp.SetMuted(muted)
		cp.SetVolume(gain)
	}
}

func (p *embyPlayer) applySpeed(speed float64) {
	if speed <= 0 {
		speed = 1
	}
	p.speed = speed
	if p.pl.live != nil {
		p.pl.live.SetSpeed(speed)
	}
	if cp, ok := p.pl.vp.(hgClockPlayer); ok {
		cp.SetSpeed(speed)
	}
}

// release closes what plays and lets the stream go.
func (p *embyPlayer) release() {
	if p == nil {
		return
	}
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.gen++
	if p.pl.vp != nil {
		// Where it got to, from the snapshot: release runs on the drawing
		// thread too.
		p.resume = p.currentPos()
	}
	if c := p.clock; c != nil {
		p.clock = nil
		c.stop()
	}
	p.pl.close()
	p.pl = players{}
	p.loading, p.seeking, p.started = false, false, false
}

// ended is whether it played to its end.
func (p *embyPlayer) ended(at, dur time.Duration) bool {
	if p.pl.vp == nil || p.paused || p.finished || p.seeking {
		return false
	}
	return dur > 2*time.Second && at >= dur-400*time.Millisecond
}

// embyApplyVolume sets the player's sound.
func (a *app) embyApplyVolume(gain float64, muted bool) {
	if p := a.embyPlayer(); p != nil {
		p.applyVolume(gain, muted)
	}
}

// embyApplySpeed sets the player's speed.
func (a *app) embyApplySpeed(speed float64) {
	if p := a.embyPlayer(); p != nil {
		p.applySpeed(speed)
	}
}

// embyPlaying is whether the player page is on top with a picture.
func (a *app) embyPlaying() bool {
	if a.mode != modeEmby || a.emby == nil {
		return false
	}
	top := a.emby.top()
	return top != nil && top.kind == embyPagePlayer && a.emby.player != nil
}

// embyPlay opens it, with the episodes around it to go on to.
func (a *app) embyPlay(it emby.Item, series emby.Item, episodes []emby.Item, epIdx int, resume time.Duration) {
	a.embyPlaySource(it, series, episodes, epIdx, resume, "")
}

// embyPlaySource plays one version of an item: sourceID names it, "" for
// whichever the server would have offered.
func (a *app) embyPlaySource(it emby.Item, series emby.Item, episodes []emby.Item, epIdx int, resume time.Duration, sourceID string) {
	e := a.ensureEmby()
	if e == nil || it.ID == "" || e.svc == nil {
		return
	}
	a.embyStopPlayer()
	p := &embyPlayer{
		item:         it,
		series:       series,
		episodes:     episodes,
		epIdx:        epIdx,
		svc:          e.svc,
		resume:       max(0, resume),
		known:        it.Duration(),
		audioIdx:     -1,
		subIdx:       -2,
		sourceID:     sourceID,
		qualityFirst: a.embyQualityFirst(),
		quality:      a.embyQualityFor(a.embyQualityFirst()),
	}
	pg := &embyPage{kind: embyPagePlayer, item: it}
	e.push(pg)
	e.player = p
	a.embyOpenAt(p, p.resume)
}

// embyPlayEpisode plays episodes[i].
func (a *app) embyPlayEpisode(p *embyPlayer, i int) {
	if p == nil || i < 0 || i >= len(p.episodes) {
		return
	}
	ep := p.episodes[i]
	resume := ep.Position()
	if left := ep.Duration() - resume; left > 0 && left < embyHeadsUp*2 {
		resume = 0 // all but a moment watched: start it again
	}
	p.item, p.epIdx, p.resume = ep, i, resume
	p.known = ep.Duration()
	p.cues, p.subIdx, p.subState = nil, -2, ""
	if top := a.emby.top(); top != nil && top.kind == embyPagePlayer {
		top.item = ep
	}
	a.embyOpenAt(p, resume)
}

// embyOpenAt opens p's item at from, with the tracks and quality chosen.
func (a *app) embyOpenAt(p *embyPlayer, from time.Duration) {
	if p == nil {
		return
	}
	p.release()
	p.loading, p.errMsg, p.finished = true, "", false
	p.soundNote = ""
	p.subSrc, p.cueCount, p.cueTrack = "", 0, -1
	p.dm.field = dmField{}
	p.openedAt = time.Now()
	p.resume, p.lastAt = from, from
	p.pendingSeek = from
	p.candTried = 0
	p.gen++
	gen := p.gen
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	svc, item := p.svc, p.item
	opts := emby.PlayOptions{
		Start:         0,
		Quality:       p.quality,
		AudioIndex:    p.audioIdx,
		SubtitleIndex: p.burnIndex(),
		MediaSourceID: p.sourceID,
	}
	go func() {
		info, err := svc.PlaybackWith(ctx, item.ID, opts)
		if err != nil {
			a.post(func() {
				if p.gen == gen {
					p.loading, p.errMsg = false, embyError(err)
				}
			})
			return
		}
		if len(info.Sources) == 0 {
			a.post(func() {
				if p.gen == gen {
					p.loading, p.errMsg = false, "服务器没有给出可播放的片源"
				}
			})
			return
		}
		cands := embyCandidates(info)
		// With more than one line, ask each how far away it is — in the
		// background: the first picture waits for none of that.
		if len(cands) > 1 {
			go func(cands []embyCandidate) {
				probeCtx, stop := context.WithTimeout(ctx, 6*time.Second)
				defer stop()
				embyProbeLines(probeCtx, svc, item.ID, cands)
				a.post(func() {
					if p.gen != gen {
						return
					}
					// Keep the line that is playing where it is in the list,
					// so the panel's order matches what the viewer hears.
					if at := embyIndexOf(cands, p.source.ID); at >= 0 {
						p.cands = cands
						p.candIdx = at
					}
				})
			}(cands)
		}
		a.embyPlayCandidate(p, gen, ctx, info, cands, 0, from)
	}()
}

// embyPlayCandidate opens candidates[idx], and on failure moves to the next
// one: a server that lists eight lines for a film expects a client to try
// another rather than give up on the first.
func (a *app) embyPlayCandidate(p *embyPlayer, gen int, ctx context.Context, info emby.PlaybackInfo, cands []embyCandidate, idx int, from time.Duration) {
	if len(cands) == 0 || idx >= len(cands) {
		a.post(func() {
			if p.gen == gen {
				p.loading, p.errMsg = false, "服务器上没有能播的片源"
			}
		})
		return
	}
	cand := cands[idx]
	svc, item := p.svc, p.item
	// -2 is the server's pick, which means its default track: resolve it here,
	// from the source's own list, so the panel shows the track that is really
	// on and a text track is fetched rather than burnt.
	subIdx := p.subIdx
	if subIdx == -2 {
		subIdx = emby.DefaultSubtitle(cand.src, embySubLangs(a.embySubLangs))
	}
	opts := emby.PlayOptions{
		Start:         0,
		File:          cand.demux,
		Quality:       p.quality,
		AudioIndex:    p.audioIdx,
		SubtitleIndex: burnIndexIn(cand.src, subIdx),
		MediaSourceID: cand.src.ID,
	}
	url, method := svc.PlayURL(item.ID, cand.src, opts)
	headers := map[string]string{"User-Agent": "MyEmby/1.0"}
	if token := svc.Config().Token; token != "" {
		headers["X-Emby-Token"] = token
	}
	fail := func(msg string) {
		a.post(func() {
			if p.gen != gen {
				return
			}
			p.cands, p.candIdx = cands, idx
			p.candTried++
			if idx+1 < len(cands) && p.candTried < len(cands) {
				p.errMsg = ""
				p.loading = true
				a.embyPlayCandidate(p, gen, ctx, info, cands, idx+1, from)
				return
			}
			p.loading, p.errMsg = false, msg
		})
	}
	if url == "" {
		fail("服务器没有给出可播放的片源")
		return
	}
	if err := svc.CheckStream(ctx, url); err != nil {
		fail(embyError(err))
		return
	}
	native := a.win != nil && media.NativeAvailable
	stream, err := openVOD(ctx, url, embyStreamOptions(cand.src, headers, svc.HTTPClient(), p.audioIdx, subIdx, a.embyFFmpeg, a.embyDecodeWidth()), native)
	if err != nil {
		if embyNeedsHEVCExtension(cand.src, err) {
			fail("这个片源是 10 位 HEVC，这台电脑还没有解码器：在 Microsoft Store 装「HEVC 视频扩展」后就能播")
			return
		}
		fail("打不开这个片源：" + err.Error())
		return
	}
	pl, err := vodPlayers(ctx, stream, native, 0)
	if err != nil {
		stream.Close()
		fail("打不开这个片源：" + err.Error())
		return
	}
	a.post(func() {
		if p.gen != gen || ctx.Err() != nil {
			pl.close()
			return
		}
		p.playback, p.source, p.playMethod = info, cand.src, method
		p.cands, p.candIdx = cands, idx
		p.subIdx = subIdx
		p.pl = pl
		// The clock reads the stream, so no frame of the bar waits on the
		// engine.
		p.clock = startEmbyClock(stream, from)
		p.statRing, p.measuredBps = nil, 0
		p.loading = false
		if err := stream.SoundError(); err != nil {
			p.soundNote = "静音播放：这台电脑解不了这个片源的声音"
		}
		p.stopped = false
		if d := cand.src.RunTimeTicks; d > 0 {
			p.known = time.Duration(d) * 100
		}
		gain, muted := a.sound(modeEmby)
		p.applySpeed(a.speedOf(modeEmby))
		p.playMedia(gain, muted)
		p.started = true
		media.VideoDiagf("emby: playing %s (%s), subtitle %d as ordinal %d of %d tracks, %d cues so far",
			cand.src.ID, method, subIdx, embySubtitleOrdinal(cand.src, subIdx), len(p.subTracks()), len(p.cues))
		a.embyReportStart(p)
		a.embyLoadSubtitle(p)
		a.embyLoadDanmaku(p)
	})
}

// embyStat is one look at how much of the stream had reached the player, and
// where the picture was.
type embyStat struct {
	at    time.Time
	pos   time.Duration
	bytes int64
}

const (
	// embyStatSkip is how long after opening nothing is measured: the player
	// is reading ahead to fill its buffer, not playing.
	embyStatSkip = 6 * time.Second
	// embyStatSpan is how much played time a measurement covers. Bytes read
	// over played time is the film's own rate; bytes over wall time is that
	// plus however far ahead the player has buffered, which is not.
	embyStatSpan = 15 * time.Second
)

// sampleBitrate measures the stream's average bitrate over the last stretch
// played: the proxy's byte count against the picture's own clock. A buffer
// filling shows as a burst of bytes over no time at all, and divides away.
func (p *embyPlayer) sampleBitrate() {
	if p == nil || p.pl.live == nil || p.openedAt.IsZero() || time.Since(p.openedAt) < embyStatSkip {
		return
	}
	now := time.Now()
	if n := len(p.statRing); n > 0 && now.Sub(p.statRing[n-1].at) < time.Second {
		return
	}
	if br := p.pl.live.StreamBitrate(); br > 0 {
		p.measuredBps = br
		return
	}
	pos := p.at()
	if pos <= 0 {
		return
	}
	p.statRing = append(p.statRing, embyStat{at: now, pos: pos, bytes: p.pl.live.ServedBytes()})
	for len(p.statRing) > 2 && p.statRing[len(p.statRing)-1].pos-p.statRing[1].pos > embyStatSpan {
		p.statRing = p.statRing[1:]
	}
	if len(p.statRing) < 2 {
		return
	}
	first, last := p.statRing[0], p.statRing[len(p.statRing)-1]
	played := (last.pos - first.pos).Seconds()
	if played < 2 || last.bytes <= first.bytes {
		return
	}
	bps := int(float64(last.bytes-first.bytes) * 8 / played)
	if p.source.Bitrate > 0 && bps > p.source.Bitrate*3 {
		bps = 0 // cannot be playback: the count grew without the picture moving
	}
	p.measuredBps = bps
}

// embySwitchLine plays another of the item's sources, at where it is now.
func (a *app) embySwitchLine(p *embyPlayer, idx int) {
	if p == nil || idx < 0 || idx >= len(p.cands) || idx == p.candIdx {
		p.lineOpen = false
		return
	}
	p.lineOpen = false
	from := p.currentPos()
	cands := p.cands
	p.candTried = 0
	p.candIdx = idx
	p.gen++
	gen := p.gen
	ctx, cancel := context.WithCancel(context.Background())
	if p.cancel != nil {
		p.cancel()
	}
	p.cancel = cancel
	p.release()
	p.loading, p.errMsg = true, ""
	p.openedAt = time.Now()
	p.resume, p.lastAt, p.pendingSeek = from, from, from
	a.embyPlayCandidate(p, gen, ctx, p.playback, cands, idx, from)
}

// embyIndexOf is the place source id occupies in cands, -1 when it is not one
// of them.
func embyIndexOf(cands []embyCandidate, id string) int {
	for i, c := range cands {
		if c.src.ID == id {
			return i
		}
	}
	return -1
}

// say shows a line over the picture for a few seconds.
func (p *embyPlayer) say(msg string) {
	if p == nil {
		return
	}
	p.notice, p.noticeAt = msg, time.Now()
}

// noticeNow is what the stage should say right now, "" for nothing.
func (p *embyPlayer) noticeNow() string {
	if p.notice == "" || time.Since(p.noticeAt) > 4*time.Second {
		return ""
	}
	return p.notice
}

// embyFailover moves to the next line while the picture has not come up: a
// line that answers the preflight can still send nothing.
func (a *app) embyFailover(p *embyPlayer) bool {
	if p == nil || len(p.cands) < 2 || p.candIdx+1 >= len(p.cands) || p.candTried >= len(p.cands) {
		return false
	}
	p.say("这条线路没有画面，换下一条")
	a.embySwitchLine(p, p.candIdx+1)
	return true
}

// burnIndex is the bitmap subtitle the server has to put into the picture, -1
// for none: a text track is drawn here and costs no transcode.
func (p *embyPlayer) burnIndex() int { return burnIndexIn(p.source, p.subIdx) }

// burnIndexIn is burnIndex for a source that is not the one playing yet.
func burnIndexIn(src emby.MediaSource, index int) int {
	if index < 0 {
		return -1
	}
	if st, ok := emby.SubtitleTrack(src, index); ok && emby.SubtitleKindOfStream(st) == emby.SubtitleImage {
		return st.Index
	}
	return -1
}

// embySubLangs is the language order the default subtitle track is looked up
// in, most wanted first.
func embySubLangs(setting string) []string {
	if strings.TrimSpace(setting) == "" {
		return []string{"zh-Hans", "zh-Hant", "zh", "en"}
	}
	var out []string
	for _, part := range strings.Split(setting, ",") {
		if p := strings.ToLower(strings.TrimSpace(part)); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// embyLoadSubtitle gets the subtitle track chosen onto the picture. A track of
// words is read here, never burned in: the server converts it to SRT if it can,
// and when it will not — many refuse, answering an empty file — the words are
// read out of the film's own container as it plays, which costs no more than
// the frames already coming.
func (a *app) embyLoadSubtitle(p *embyPlayer) {
	if p == nil || p.subIdx < 0 || p.source.ID == "" {
		return
	}
	st, ok := emby.SubtitleTrack(p.source, p.subIdx)
	if !ok || emby.SubtitleKindOfStream(st) == emby.SubtitleImage {
		return
	}
	p.subGen++
	gen := p.subGen
	p.subState = "loading"
	p.subSrc = ""
	url := p.svc.SubtitleURL(p.item.ID, p.source.ID, p.subIdx)
	svc := p.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), embyRequestTimeout)
		defer cancel()
		data, err := svc.Fetch(ctx, url)
		var cues []tvbox.SubtitleCue
		if err == nil {
			cues = tvbox.ParseSubtitle(data, url)
		}
		a.post(func() {
			if p.subGen != gen {
				return
			}
			if len(cues) > 0 {
				p.cues, p.subState, p.subSrc = cues, "", "server"
				return
			}
			// The server has nothing: the container has, and the proxy is
			// already reading it.
			if p.embeddedPossible() {
				p.subState, p.subSrc = "", "file"
				a.embyCollectCues(p)
				return
			}
			p.subState = "failed"
			p.say("这个服务器不提供字幕文件，这个片源里也没有能读的文本字幕")
		})
	}()
}

// embeddedPossible is whether the chosen track is one the container can yield:
// a text track inside an MKV, which the proxy reads as it hands over clusters.
func (p *embyPlayer) embeddedPossible() bool {
	if p == nil || p.pl.live == nil {
		return false
	}
	st, ok := emby.SubtitleTrack(p.source, p.subIdx)
	return ok && emby.SubtitleKindOfStream(st) == emby.SubtitleText
}

// embyCollectCues takes the subtitle lines the stream has read out of the
// film's container, replacing what is drawn when more have arrived or the
// viewer chose another track — a picture a few segments ahead of the words.
func (a *app) embyCollectCues(p *embyPlayer) {
	if p == nil || p.pl.live == nil || p.subIdx < 0 || p.subSrc == "server" {
		return
	}
	ordinal := embySubtitleOrdinal(p.source, p.subIdx)
	cues := p.pl.live.EmbeddedCues(ordinal)
	if len(cues) == 0 || len(cues) == p.cueCount && ordinal == p.cueTrack {
		return
	}
	p.cues = p.cues[:0]
	for _, c := range cues {
		p.cues = append(p.cues, tvbox.SubtitleCue{Start: c.Start, End: c.End, Text: c.Text})
	}
	p.cueCount, p.cueTrack = len(cues), ordinal
	p.subState = ""
	if p.subSrc == "" {
		p.subSrc = "file"
	}
}

// embyPickSubtitle chooses a subtitle track, -1 for none. A track of words is
// fetched and drawn here, at once; only a track of pictures reopens the
// stream, because only the encoder can put it into the picture.
func (a *app) embyPickSubtitle(p *embyPlayer, index int) {
	if p == nil {
		return
	}
	p.subOpen = false
	p.subIdx = index
	p.cues, p.subState, p.subSrc, p.cueCount, p.cueTrack = nil, "", "", 0, -1
	if index < 0 {
		return
	}
	a.subtitlesOff = false // picking words shows them again, whatever 显示字幕 said

	st, ok := emby.SubtitleTrack(p.source, index)
	if ok && emby.SubtitleKindOfStream(st) == emby.SubtitleImage {
		if !p.source.SupportsTranscoding && p.source.TranscodingURL == "" {
			p.say("服务器不能把这个字幕烧进画面")
			p.subIdx = -1
			return
		}
		a.embyOpenAt(p, p.currentPos())
		return
	}
	// A track of words needs no new stream: the container has been giving up
	// all of its tracks since it started, and the next tick draws this one.
	if p.embeddedPossible() && p.subSrc != "server" {
		p.subState, p.subSrc, p.cueCount, p.cueTrack = "", "file", 0, -1
		a.embyCollectCues(p)
	}
	a.embyLoadSubtitle(p)
}

// embyPickAudio chooses a sound track.
func (a *app) embyPickAudio(p *embyPlayer, index int) {
	if p == nil || p.audioIdx == index {
		p.audioOpen = false
		return
	}
	p.audioOpen = false
	p.audioIdx = index
	a.embyOpenAt(p, p.currentPos())
}

// embyPickQuality restarts the stream at a quality, where it got to.
func (a *app) embyPickQuality(p *embyPlayer, q emby.Quality) {
	if p == nil {
		return
	}
	p.qualityOpen = false
	if p.quality.ID == q.ID {
		return
	}
	if q.Bitrate > 0 && !p.source.SupportsTranscoding && p.source.TranscodingURL == "" {
		a.toast = "服务器只提供原片直连，无法转码"
		return
	}
	p.quality = q
	a.embyQuality = q.ID
	if q.Bitrate > 0 && p.qualityFirst {
		// A tier below the original is a choice to transcode, which is what
		// quality-first exists to avoid: turning it off is the honest record
		// of what the viewer asked for.
		off := false
		a.embyQualityFirstSaved = &off
		p.qualityFirst = false
	}
	a.saveSettings()
	a.embyOpenAt(p, p.currentPos())
}

// embyReportStart tells the server playback began.
func (a *app) embyReportStart(p *embyPlayer) {
	if p == nil || p.playback.PlaySessionID == "" {
		return
	}
	p.reportAt = time.Now()
	svc, info, item, source := p.svc, p.playback, p.item, p.source
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		svc.ReportStart(ctx, emby.Progress{
			ItemID:        item.ID,
			MediaSourceID: source.ID,
			PlaySessionID: info.PlaySessionID,
			Position:      p.resume,
			CanSeek:       true,
		})
	}()
}

// embyTick reports progress, and goes on to the next episode at the end.
func (a *app) embyTick(p *embyPlayer) {
	if p == nil || p.pl.vp == nil {
		return
	}
	if p.reportAt.IsZero() {
		p.reportAt = time.Now()
	}
	if p.seeking {
		if p.isSeeking() {
			return
		}
		p.seeking = false
		p.lastAt = p.at()
		return
	}
	at, dur := p.at(), p.duration()
	p.sampleWatch(at)
	p.lastAt = at
	if p.paused || p.finished {
		return
	}
	if p.pendingSeek > 0 && videoPictureReady(p.pl.vp) {
		to := p.pendingSeek
		p.pendingSeek = 0
		a.embySeek(p, to)
		return
	}
	a.embyCollectCues(p)
	p.sampleBitrate()
	if p.waiting() && time.Since(p.openedAt) > 12*time.Second && a.embyFailover(p) {
		return
	}
	if p.ended(at, dur) {
		p.finished = true
		p.pauseMedia()
		a.embyCheckpoint(p, true)
		next := p.epIdx + 1
		if p.epIdx >= 0 && next < len(p.episodes) && a.autoNext {
			gen := p.gen
			a.post(func() {
				if p.gen != gen || !p.finished {
					return
				}
				a.embyPlayEpisode(p, next)
			})
		}
		return
	}
	if now := time.Now(); now.Sub(p.reportAt) >= embyReportEvery {
		p.reportAt = now
		a.embyCheckpoint(p, false)
	}
}

// embyTogglePlay plays or pauses.
func (a *app) embyTogglePlay() {
	p := a.embyPlayer()
	if p == nil || p.pl.vp == nil {
		return
	}
	if p.paused {
		gain, muted := a.sound(modeEmby)
		p.playMedia(gain, muted)
		a.embyCheckpoint(p, false)
		return
	}
	p.pauseMedia()
	a.embyCheckpoint(p, false)
}

func (a *app) embyPlayer() *embyPlayer {
	if a.emby == nil {
		return nil
	}
	return a.emby.player
}

// embySeek goes to t.
func (a *app) embySeek(p *embyPlayer, t time.Duration) {
	if p == nil || p.pl.vp == nil {
		return
	}
	if dur := p.duration(); dur > time.Second {
		t = min(t, dur-time.Second)
	}
	t = max(0, t)
	if p.pl.live != nil {
		p.pl.live.Seek(t)
	}
	if cp, ok := p.pl.vp.(hgClockPlayer); ok {
		cp.Seek(t)
	}
	p.seekTo, p.seeking = t, true
	p.lastAt, p.resume = t, t
	p.finished = false
}

// embySeekRelative goes by d from where it plays.
func (a *app) embySeekRelative(d time.Duration) {
	if p := a.embyPlayer(); p != nil {
		a.embySeek(p, p.currentPos()+d)
	}
}

// embyStepEpisode moves to the next or previous episode.
func (a *app) embyStepEpisode(delta int) {
	p := a.embyPlayer()
	if p == nil || len(p.episodes) == 0 {
		return
	}
	if i := p.epIdx + delta; i >= 0 && i < len(p.episodes) {
		a.embyPlayEpisode(p, i)
	}
}

// embyStopPlayer stops what plays and drops the player page.
func (a *app) embyStopPlayer() {
	e := a.emby
	if e == nil {
		return
	}
	if p := e.player; p != nil {
		if p.started && !p.stopped {
			a.embyCheckpoint(p, true)
			a.recordWatch(p)
		}
		p.release()
		e.player = nil
	}
	for i, pg := range e.stack {
		if pg.kind == embyPagePlayer {
			e.stack = append(e.stack[:i], e.stack[i+1:]...)
			break
		}
	}
	if a.theater || a.fullScreen() {
		a.setFullScreen(false)
	}
}

// embyEnsurePlayerResumed opens again where the player was left, when
// coming back to MyEmby after embySuspend released it.
func (a *app) embyEnsurePlayerResumed() {
	e := a.emby
	if e == nil || e.player == nil {
		return
	}
	p := e.player
	if p.pl.vp != nil || p.loading || p.errMsg != "" || p.finished {
		return
	}
	if p.item.ID != "" {
		a.embyOpenAt(p, p.resume)
	}
}

// The bar over the picture's bottom edge: the room its gradient takes above
// the line, the progress line, the row of buttons, and the room under them.
const (
	embyBarPadTop    float32 = 24
	embyBarGap       float32 = 6
	embyProgressH    float32 = 18
	embyBarRowH      float32 = 44
	embyBarPadBottom float32 = 10
)

// embyControlsH is how tall the bar is, which the captions, the comments and
// the notices keep above: computed, so that a change of the bar never leaves
// them under it.
const embyControlsH = embyBarPadTop + embyProgressH + embyBarGap + embyBarRowH + embyBarPadBottom

// embyBarBase is what the bar's row keeps whatever the window does: the
// padding, the play button, the time, and 全屏 — the way out of a full screen
// is never one it gives up.
const embyBarBase float32 = 12 + 12 + 34 + 118 + 33 + 8

// The menus of the bar, in the order they give way as the window narrows:
// the first kept longest, the last dropped first. 全屏 is not among them.
const (
	embyBarSubtitle = iota
	embyBarDanmaku
	embyBarQuality
	embyBarAudio
	embyBarLines
	embyBarSpeed
	embyBarVolume
	embyBarTheater
	embyBarEps
)

// embyBarWidths is what each of the bar's menus takes, for fitBar.
var embyBarWidths = []float32{82, 58, 62, 66, 62, 49, 33, 33, 68}

// embyPlayerInset is what the player page keeps from the window's sides. The
// picture is no page: it takes the width the window gives it, and grows with
// it, where a page reads at most as wide as a page should (embyPageInset).
const embyPlayerInset float32 = 16

// embyPlayerView is the player page: the stage, and under it the title and
// what can be done with it.
func (a *app) embyPlayerView(c *ui.Context) {
	p := a.embyPlayer()
	if p == nil {
		return
	}
	if a.theater {
		ui.Row(c.Key("emby-theater-row")).Fill().AlignItems(ui.Stretch).Children(func() {
			a.embyStage(c, p)
		})
		return
	}
	ui.Column(c.Key("emby-player-col")).Grow(1).MinHeight(0).Padding(6, embyPlayerInset, 18, embyPlayerInset).Gap(12).Children(func() {
		a.embyStage(c, p)
		a.embyPlayerHeader(c, p)
	})
}

func (a *app) embyPlayerHeader(c *ui.Context, p *embyPlayer) {
	ui.Row(c.Key("emby-player-head")).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, tl(embyItemTitle(p.item))).FontSize(17).FontWeight(700).TextColor(pal.strong).SingleLine()
			// The name above is the show's, so the line under it carries only
			// what is not a name: the number, the count, the server.
			meta := embyItemLabel(p.item)
			if p.epIdx >= 0 && len(p.episodes) > 0 {
				meta = tvJoin(meta, "第 "+strconv.Itoa(p.epIdx+1)+" / "+strconv.Itoa(len(p.episodes))+" 集")
			}
			if name := p.svc.Config().ServerName; name != "" {
				meta = tvJoin(meta, name)
			}
			if meta != "" {
				ui.Text(c, tl(meta)).FontSize(12.5).TextColor(pal.muted).SingleLine()
			}
		})
		fav := p.item.UserData != nil && p.item.UserData.IsFavorite
		btn := ui.ButtonBase(c.Key("emby-fav")).Height(32).PaddingX(12).Gap(6).Radius(16).AlignItems(ui.Center).FocusRing(false).Label(tl("收藏"))
		btn.Background(onOff(btn.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, onOff(fav, pal.accent.Alpha(0.5), pal.pillBorder)).Children(func() {
			ui.Icon(c, onOff(fav, iconHeartFill, iconHeart)).Size(14, 14).TextColor(onOff(fav, pal.accent, pal.text))
			ui.Text(c, tl(onOff(fav, "已收藏", "收藏"))).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine()
		})
		if btn.Clicked() {
			a.embyToggleFavorite(p.item)
		}
		if a.embyGhostButton(c, "emby-mark-played", onOff(p.item.UserData != nil && p.item.UserData.Played, "已看", "标记已看"), iconCheck) {
			a.embyMarkPlayed(p.item)
		}
		if p.epIdx >= 0 && p.epIdx+1 < len(p.episodes) {
			nx := ui.ButtonBase(c.Key("emby-next-ep")).Height(32).PaddingX(12).Gap(6).Radius(16).AlignItems(ui.Center).FocusRing(false).Label(tl("下一集"))
			nx.Background(onOff(nx.Hovered(), pal.pillHoverBg, pal.pillBg)).Border(1, pal.pillBorder).Children(func() {
				ui.Icon(c, iconNext).Size(14, 14).TextColor(pal.text)
				ui.Text(c, tl("下一集")).FontSize(12.5).FontWeight(500).TextColor(pal.text).SingleLine()
			})
			if nx.Clicked() {
				a.embyPlayEpisode(p, p.epIdx+1)
			}
		}
		if iconButton(c.Key("emby-theater-page"), iconFillWindow, 16, pal.muted, "网页全屏").Clicked() {
			a.toggleTheater()
		}
		if iconButton(c.Key("emby-full-page"), iconExpand, 16, pal.muted, "全屏").Clicked() {
			a.toggleFullScreen()
		}
	})
}

// stageKey is what the bar's auto-hide counts as one stage: another film —
// or another source of the same one — starts again with the bar up.
func (p *embyPlayer) stageKey() string {
	return "emby:" + p.item.ID + ":" + p.source.ID
}

// menuOpen reports whether one of the bar's menus is down, which keeps the
// bar up while it is.
func (p *embyPlayer) menuOpen() bool {
	return p.qualityOpen || p.subOpen || p.audioOpen || p.lineOpen || p.speedOpen || p.dm.menuOpen
}

// closeMenus puts every menu of the bar away: the bar has one open at a time,
// so that a film is never covered by two panels.
func (p *embyPlayer) closeMenus() {
	p.qualityOpen, p.subOpen, p.audioOpen, p.lineOpen, p.speedOpen, p.dm.menuOpen = false, false, false, false, false, false
}

// openMenu puts one menu of the bar down and the others away.
func (p *embyPlayer) openMenu(which *bool) {
	open := !*which
	p.closeMenus()
	*which = open
}

// embyStage is the picture and its controls. The bar and the title come up
// with the pointer and leave as it rests while the film plays on, so that the
// picture is the picture; a press anywhere still plays or pauses.
func (a *app) embyStage(c *ui.Context, p *embyPlayer) {
	radius := onOff(a.theater, float32(0), 10)
	box := ui.Box(c.Key("emby-stage")).Grow(1).MinHeight(200).Clip().Radius(radius).Background(ui.RGB(0, 0, 0))
	if nativePlayer(p.pl.vp) {
		box.Background(ui.Color{})
	}
	box.Children(func() {
		bounds := box.Bounds()
		px, py, over := box.PointerPosition()
		overBar := over && bounds.H > 0 && py >= bounds.H-embyControlsH
		pinned := p.paused || p.dragging || p.loading || p.waiting() || p.errMsg != "" ||
			p.menuOpen() || overBar || p.hud.overlayHovered
		want, hideIn := p.hud.want(p.stageKey(), c.Now(), px, py, over, pinned)
		if hideIn > 0 {
			c.After(hideIn)
		}
		alpha := box.AnimateTo("emby-controls-alpha", onOff(want, float32(1), float32(0)), ui.Animation{Duration: 200 * time.Millisecond})
		picture := ui.Box(c.Key("emby-picture")).Absolute().Top(0).Left(0).Right(0).Bottom(0).HandleInput(a.videoInput(a.embyTogglePlay))
		if !want {
			box.Cursor(ui.CursorNone)
			picture.Cursor(ui.CursorNone)
		}
		at, dur := p.currentPos(), p.duration()
		picture.Children(func() {
			if p.pl.vp != nil {
				a.mainVideo.video(c, p.pl.vp, false, ui.Element{}, radius).Fill().Fit(ui.Contain)
			} else if e := a.emby; e != nil && e.img != nil {
				if url := e.svc.ImageURL(p.item, "backdrop", 1280); url != "" {
					if bmp := e.img.get(url); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).Fit(ui.Cover).Opacity(0.45).PassThrough()
					}
				}
			}
			a.embyDanmakuBand(c, p, bounds, overBar)
			a.embySubtitleOverlay(c, p, at, bounds)
			switch {
			case p.loading || p.waiting():
				ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(8).PassThrough().Children(func() {
					ui.Icon(c, iconRefresh).Size(22, 22).TextColor(white).Opacity(0.55)
					ui.Text(c, tl(p.opening())).FontSize(14).TextColor(white).Opacity(0.9)
				})
			case p.errMsg != "":
				ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(10).PassThrough().Children(func() {
					ui.Text(c, tl(p.errMsg)).FontSize(13).TextColor(white).MaxLines(3).TextAlign(ui.Center).MaxWidth(520)
					if tvPrimaryButton(c, "emby-retry", "重试", 32) {
						a.embyOpenAt(p, p.resume)
					}
				})
			case p.stalled():
				ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Gap(10).PassThrough().Children(func() {
					ui.Text(c, tl("片源一直没有画面，可能这个文件服务器上没有，或网络太慢")).FontSize(13).TextColor(white).
						MaxLines(3).TextAlign(ui.Center).MaxWidth(520)
					ui.Row(c).Gap(8).Children(func() {
						if tvPrimaryButton(c, "emby-retry-stall", "重试", 32) {
							a.embyOpenAt(p, 0)
						}
						if iconButton(c.Key("emby-leave-stall"), iconBack, 15, white, "返回").Clicked() {
							a.embyBack()
						}
					})
				})
			case p.paused && p.pl.vp != nil:
				ui.Column(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().PassThrough().Children(func() {
					ui.Icon(c, iconPlay).Size(58, 58).TextColor(white).Opacity(0.86)
				})
			}
		})

		a.embyTick(p)
		if p.pl.vp != nil && (!p.paused || p.waiting()) {
			c.After(250 * time.Millisecond)
		}
		// 网页全屏 and 全屏 put the title over the picture's top edge; the
		// state line then goes under it, as it went beside nothing before.
		stageTop := a.theater || a.fullScreen()
		stateTop := float32(12)
		if stageTop {
			stateTop = 46
		}
		a.embyStateRow(c, p, alpha, want, stateTop)
		a.embyNotice(c, p, alpha, want)
		topHovered := false
		if stageTop {
			topHovered = a.embyStageTop(c, p, alpha, want)
		}
		if p.hud.overlayHovered != topHovered {
			p.hud.overlayHovered = topHovered
			if topHovered {
				c.After(controlsHideAfter)
			}
		}
		a.embyControls(c, p, at, dur, bounds.W, alpha, want)
	})
}

// embySubtitleOverlay draws the external subtitle track over the picture.
func (a *app) embySubtitleOverlay(c *ui.Context, p *embyPlayer, at time.Duration, stage ui.Rect) {
	if len(p.cues) == 0 || a.subtitlesOff {
		return
	}
	at = a.captionTime(at)
	text := ""
	for _, cue := range p.cues {
		if at >= cue.Start && at < cue.End {
			text = cue.Text
			break
		}
	}
	if text == "" {
		return
	}
	look := a.captionLook(stage.H)
	ui.Row(c.Key("emby-subtitle")).Absolute().Left(48).Right(48).Bottom(a.captionBottom(embyControlsH, stage.H)).
		Justify(ui.Center).AlignItems(ui.End).ZIndex(6).PassThrough().Children(func() {
		ui.Box(c).MaxWidth(look.size*44).Padding(look.padY, look.padX).Radius(look.radius).
			Background(look.plate).PassThrough().Children(func() {
			a.captionText(c, text, look).FontWeight(600).MaxLines(3).
				TextAlign(ui.Center).PassThrough()
		})
	})
}

// embyControls is the bar over the picture's bottom edge: the progress line,
// and under it one row of controls in groups — what plays the film, what
// shows it, and what it looks like — the least of them going first as the
// window narrows, so that the row never wraps or crowds.
func (a *app) embyControls(c *ui.Context, p *embyPlayer, at, dur time.Duration, w, alpha float32, active bool) {
	if alpha <= 0.01 && !active {
		return
	}
	hasEps := p.epIdx >= 0 && len(p.episodes) > 1
	hasAudio := len(p.audioTracks()) > 1 && p.soundNote == ""
	hasLines := len(p.cands) > 1
	show := fitBar(w, embyBarBase, embyBarWidths)
	col := ui.Column(c.Key("emby-controls")).Absolute().Left(0).Right(0).Bottom(0).
		Padding(embyBarPadTop, 12, embyBarPadBottom, 12).Gap(embyBarGap).Opacity(alpha).
		Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.8), 180)
	if !active {
		col.PassThrough()
	}
	col.Children(func() {
		a.embyProgressBar(c, p, at, dur)
		ui.Row(c.Key("emby-controls-row")).Height(embyBarRowH).Gap(2).AlignItems(ui.Center).Children(func() {
			playIcon := onOff(p.paused || p.pl.vp == nil, iconPlay, iconPause)
			if iconButton(c.Key("emby-play"), playIcon, 18, white, "播放/暂停").Clicked() {
				a.embyTogglePlay()
			}
			if hasEps && show[embyBarEps] {
				prev := iconButton(c.Key("emby-prev-ep"), iconBack, 15, white, "上一集")
				if p.epIdx <= 0 {
					prev.Disabled(true)
				} else if prev.Clicked() {
					a.embyPlayEpisode(p, p.epIdx-1)
				}
				next := iconButton(c.Key("emby-next-ep2"), iconNext, 15, white, "下一集")
				if p.epIdx+1 >= len(p.episodes) {
					next.Disabled(true)
				} else if next.Clicked() {
					a.embyPlayEpisode(p, p.epIdx+1)
				}
			}
			shown := at
			if p.dragging && dur > 0 {
				shown = time.Duration(float64(dur) * float64(p.dragAt))
			}
			ui.Text(c, tl(clock(shown)+" / "+clock(dur))).FontSize(12).FontWeight(500).
				TextColor(ui.RGBA(255, 255, 255, 0.85)).Margin(0, 6, 0, 4).SingleLine()
			if p.soundNote != "" {
				ui.Box(c.Key("emby-sound-note")).Height(22).PaddingX(8).Radius(11).Center().
					Background(ui.RGBA(255, 255, 255, 0.16)).Children(func() {
					ui.Text(c, tl(p.soundNote)).FontSize(11.5).TextColor(white).SingleLine()
				})
			}
			// What shows the film — the comments and the words — sits beside
			// the time, where a viewer looks for them; the right end is what
			// the stream is and how it plays.
			if show[embyBarDanmaku] || show[embyBarSubtitle] {
				a.embyBarDivider(c)
			}
			if show[embyBarDanmaku] {
				a.embyDanmakuChip(c, p)
			}
			if show[embyBarSubtitle] {
				a.embySubMenu(c, p)
			}
			ui.Spacer(c)
			if (hasAudio && show[embyBarAudio]) || show[embyBarQuality] || (hasLines && show[embyBarLines]) {
				a.embyBarDivider(c)
			}
			if hasAudio && show[embyBarAudio] {
				a.embyAudioMenu(c, p)
			}
			if show[embyBarQuality] {
				a.embyQualityMenu(c, p)
			}
			if hasLines && show[embyBarLines] {
				a.embyLineMenu(c, p)
			}
			if show[embyBarSpeed] || show[embyBarVolume] || show[embyBarTheater] {
				a.embyBarDivider(c)
			}
			if show[embyBarSpeed] {
				a.embySpeedMenu(c, p)
			}
			if show[embyBarVolume] {
				a.volumeButton(c)
			}
			if show[embyBarTheater] && !a.fullScreen() {
				if iconButton(c.Key("emby-theater"), onOff(a.theater, iconUnfill, iconFillWindow), 16, white,
					onOff(a.theater, "退出网页全屏", "网页全屏")).Clicked() {
					a.toggleTheater()
				}
			}
			full := a.fullScreen()
			if iconButton(c.Key("emby-full"), onOff(full, iconShrink, iconExpand), 16, white, onOff(full, "退出全屏", "全屏")).Clicked() {
				a.toggleFullScreen()
			}
		})
	})
}

// embyBarDivider parts the bar's groups: what plays the film, what shows it,
// and what it looks like.
func (a *app) embyBarDivider(c *ui.Context) {
	ui.Box(c).Width(1).Height(14).Margin(0, 3).Background(ui.RGBA(255, 255, 255, 0.16))
}

// embySpeedMenu chooses the playback speed, as the other players do, its own
// chip so that a split view's other half keeps its own.
func (a *app) embySpeedMenu(c *ui.Context, p *embyPlayer) {
	speed := a.speedOf(modeEmby)
	label := "倍速"
	if speed != 1 {
		label = strconv.FormatFloat(speed, 'f', -1, 64) + "x"
	}
	btn := chip(c.Key("emby-speed"), label, speed != 1)
	btn.Label(tl("倍速：" + label))
	if btn.Clicked() {
		open := !p.speedOpen
		p.speedOpen, p.qualityOpen, p.subOpen, p.audioOpen, p.lineOpen = open, false, false, false, false
	}
	barMenu(c, "emby-speed-menu", btn, &p.speedOpen, 96, func() {
		for _, sp := range speeds {
			name := strconv.FormatFloat(sp, 'f', -1, 64) + "x"
			if choice(c, name, sp == speed).Clicked() {
				p.speedOpen = false
				a.setSpeed(modeEmby, sp)
			}
		}
	})
}

// embyStageTop is the film's title over the picture in 网页全屏 and 全屏, where
// the page's own header is not drawn: the way back, what plays, and the two
// marks of it. It comes and goes with the bar, and anything resting on it
// keeps the bar up.
func (a *app) embyStageTop(c *ui.Context, p *embyPlayer, alpha float32, active bool) bool {
	if alpha <= 0.01 && !active {
		return false
	}
	padL, padR := a.windowButtonsInset(c, 14)
	row := ui.Row(c.Key("emby-stage-top")).Absolute().Top(0).Left(0).Right(0).Padding(12, padR, 30, padL).
		Gap(10).AlignItems(ui.Center).Opacity(alpha).
		Gradient(ui.RGBA(0, 0, 0, 0.55), ui.RGBA(0, 0, 0, 0), 180)
	if !active {
		row.PassThrough()
	} else if a.theater && !a.fullScreen() {
		row.DragWindow()
	}
	hovered := false
	held := func(e ui.Element) ui.Element {
		if e.Hovered() {
			hovered = true
		}
		return e
	}
	row.Children(func() {
		back := held(iconButton(c.Key("emby-top-back"), iconBack, 18, white, "返回"))
		if back.Clicked() {
			a.embyBack()
		}
		ui.Text(c, tl(embyItemTitle(p.item))).FontSize(15).FontWeight(700).TextColor(white).SingleLine().Shrink(1).MinWidth(0)
		if p.epIdx >= 0 && len(p.episodes) > 0 {
			ui.Row(c).Height(24).PaddingX(9).Radius(12).AlignItems(ui.Center).Background(ui.RGBA(255, 255, 255, 0.16)).Children(func() {
				ui.Text(c, tl("第 "+strconv.Itoa(p.epIdx+1)+" / "+strconv.Itoa(len(p.episodes))+" 集")).FontSize(12).FontWeight(600).TextColor(white).SingleLine()
			})
		}
		ui.Spacer(c)
		fav := p.item.UserData != nil && p.item.UserData.IsFavorite
		favBtn := held(iconButton(c.Key("emby-top-fav"), onOff(fav, iconHeartFill, iconHeart), 17, onOff(fav, pal.accent, white), onOff(fav, "取消收藏", "收藏")))
		if favBtn.Clicked() {
			a.embyToggleFavorite(p.item)
		}
		played := p.item.UserData != nil && p.item.UserData.Played
		markBtn := held(iconButton(c.Key("emby-top-played"), iconCheck, 17, onOff(played, pal.accent, white), onOff(played, "取消已看", "标记已看")))
		if markBtn.Clicked() {
			a.embyMarkPlayed(p.item)
		}
	})
	return hovered
}

// embyQualityMenu picks the bitrate the server sends. While quality comes
// first there is one choice — the file as it is — because every other one
// trades the picture for a smaller stream; the menu says so instead of
// offering a list that quietly does that.
func (a *app) embyQualityMenu(c *ui.Context, p *embyPlayer) {
	transcodes := p.source.SupportsTranscoding || p.source.TranscodingURL != ""
	label := p.quality.Label
	if p.qualityFirst {
		label = "原画"
	}
	btn := chip(c.Key("emby-quality"), label, p.quality.Bitrate > 0)
	btn.Label(tl("清晰度：" + label))
	if btn.Clicked() {
		p.openMenu(&p.qualityOpen)
	}
	choices := emby.Qualities
	if !transcodes {
		choices = emby.Qualities[:1]
	}
	barMenu(c, "emby-quality-menu", btn, &p.qualityOpen, 232, func() {
		if p.qualityFirst {
			ui.Text(c, tl("画质优先已开启：播放原片，不转码")).FontSize(11.5).TextColor(vid.muted).Padding(4, 10).MaxWidth(210).MaxLines(2)
			if choice(c, "关闭画质优先（可转码）", false).Clicked() {
				a.embySetQualityFirst(p, false)
			}
			return
		}
		for _, q := range choices {
			q := q
			text := q.Label
			if q.Bitrate > 0 {
				text += " · 转码"
			}
			if choice(c, text, q.ID == p.quality.ID).Clicked() {
				a.embyPickQuality(p, q)
			}
		}
		if len(choices) > 1 {
			if choice(c, "恢复画质优先", false).Clicked() {
				a.embySetQualityFirst(p, true)
			}
		}
		if !transcodes {
			ui.Text(c, tl("服务器只提供原片直连")).FontSize(12).TextColor(vid.muted).Padding(6, 10).MaxWidth(150)
		}
	})
}

// embySetQualityFirst turns the quality-first rule on or off, and reopens the
// stream at the same place so the change takes effect now.
func (a *app) embySetQualityFirst(p *embyPlayer, on bool) {
	if p == nil {
		return
	}
	p.qualityOpen = false
	if p.qualityFirst == on {
		return
	}
	v := on
	a.embyQualityFirstSaved = &v
	p.qualityFirst = on
	p.quality = a.embyQualityFor(on)
	a.saveSettings()
	a.embyOpenAt(p, p.currentPos())
}

// embyAudioMenu picks a sound track.
func (a *app) embyAudioMenu(c *ui.Context, p *embyPlayer) {
	tracks := p.audioTracks()
	if len(tracks) <= 1 {
		return
	}
	if p.soundNote != "" {
		// No track would play: the mixer is Media Foundation's, and this
		// computer has no decoder it can hand these.
		btn := chip(c.Key("emby-audio"), "静音", false)
		btn.Label(tl("音轨：这台电脑解不了"))
		return
	}
	label := "音轨"
	for _, t := range tracks {
		if t.Index == p.audioIdx {
			label = embyBarLabel(trackLabel(t))
		}
	}
	btn := chip(c.Key("emby-audio"), label, p.audioIdx >= 0)
	btn.Label(tl("音轨：" + label))
	if btn.Clicked() {
		p.openMenu(&p.audioOpen)
	}
	barMenu(c, "emby-audio-menu", btn, &p.audioOpen, 220, func() {
		for _, t := range tracks {
			t := t
			if choice(c, trackLabel(t), t.Index == p.audioIdx).Clicked() {
				a.embyPickAudio(p, t.Index)
			}
		}
	})
}

// embyBarLabel is a track's name as the bar's chip shows it: short, so that a
// long display title cannot push the row wider than the picture. The menu
// says it whole.
func embyBarLabel(s string) string {
	if r := []rune(s); len(r) > 9 {
		return string(r[:8]) + "…"
	}
	return s
}

// embyMenuChoice is one row of a bar's menu: what it sets, and its choices,
// lit while chosen. The label and the choices share a row so that a panel
// holds everything of what it belongs to without covering the picture.
func embyMenuChoice[T comparable](c *ui.Context, key, title string, choices []dmChoice[T], cur T, onPick func(T)) {
	ui.Row(c.Key(key)).Height(28).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(title)).FontSize(11.5).FontWeight(600).TextColor(vid.muted).Width(58).SingleLine()
		for i, ch := range choices {
			on := ch.val == cur
			b := ui.ButtonBase(c.Key(key + ":" + strconv.Itoa(i))).Grow(1).Height(24).Radius(6).Center().FocusRing(false).
				Label(tl(title + "：" + ch.label))
			switch {
			case on:
				b.Background(vid.accent)
			case b.Hovered():
				b.Background(vid.press)
			default:
				b.Background(ui.RGBA(255, 255, 255, 0.08))
			}
			b.Children(func() {
				ui.Text(c, tl(ch.label)).FontSize(11).FontWeight(onOff(on, 700, 500)).TextColor(onOff(on, white, vid.text)).SingleLine()
			})
			if b.Clicked() && !on {
				onPick(ch.val)
			}
		}
	})
}

// embyMenuHead is the first row of a bar's menu: what the panel belongs to,
// and, where anything is off its default, the way back.
func embyMenuHead(c *ui.Context, key, title, reset string, resetting bool, onReset func()) {
	ui.Row(c.Key(key + "-head")).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tl(title)).FontSize(13).FontWeight(700).TextColor(white).Grow(1)
		if !resetting {
			return
		}
		r := ui.ButtonBase(c.Key(key + "-reset")).Height(22).PaddingX(7).Radius(6).Center().FocusRing(false).Label(tl(reset))
		if r.Hovered() {
			r.Background(vid.hover)
		}
		r.Children(func() {
			ui.Text(c, tl("重置")).FontSize(11.5).TextColor(vid.muted)
		})
		if r.Clicked() {
			onReset()
		}
	})
}

// embyMenuPart parts a bar menu into what it offers and how it looks.
func embyMenuPart(c *ui.Context) {
	ui.Box(c).FillWidth().Height(1).Margin(4, 0, 4, 0).Background(ui.RGBA(255, 255, 255, 0.12))
}

// embySubMenu picks a subtitle track and says how the words look. A track of
// words is read on this computer — from the server where it hands one out,
// from the film's own container where it does not — so choosing one never
// starts a transcode; only a track of pictures has to be put into the frame
// by the server. The list scrolls: a film may carry forty tracks.
func (a *app) embySubMenu(c *ui.Context, p *embyPlayer) {
	tracks := p.subTracks()
	label := "字幕"
	switch {
	case a.subtitlesOff && p.subIdx >= 0:
		label = "字幕关"
	case p.subState == "loading":
		label = "载入中…"
	case p.subState == "failed":
		label = "无字幕"
	case p.subIdx >= 0:
		for _, t := range tracks {
			if t.Index == p.subIdx {
				label = embyBarLabel(trackLabel(t))
			}
		}
	}
	btn := chip(c.Key("emby-sub"), label, p.subIdx >= 0 && !a.subtitlesOff)
	btn.Label(tl("字幕：" + label))
	if btn.Clicked() {
		p.openMenu(&p.subOpen)
	}
	burnable := p.source.SupportsTranscoding || p.source.TranscodingURL != ""
	barMenu(c, "emby-sub-menu", btn, &p.subOpen, 296, func() {
		key := "emby-sub"
		embyMenuHead(c, key, "字幕", "重置字幕设置",
			a.subStyle != "" || a.subPos != 0 || a.subDelay != 0 || a.subSize != 0,
			a.resetCaptionLook)
		ui.Row(c.Key(key + "-on")).Height(26).Gap(6).AlignItems(ui.Center).Children(func() {
			if dmToggle(c, key+"-show", "显示字幕", "显示字幕开关", !a.subtitlesOff).Clicked() {
				a.subtitlesOff = !a.subtitlesOff
				if !a.subtitlesOff {
					a.embyCollectCues(p)
				}
			}
			ui.Spacer(c)
			if len(tracks) > 0 {
				ui.Text(c, tl("共 "+strconv.Itoa(len(tracks))+" 条")).FontSize(11).TextColor(vid.faint)
			}
		})
		if len(tracks) == 0 {
			ui.Text(c, tl("这个视频没有字幕")).FontSize(12).TextColor(vid.muted).Padding(4, 6).MaxWidth(260)
		} else {
			h := min(float32(len(tracks))*30+2, 200)
			ui.Scroll(c.Key("emby-sub-tracks")).Height(h).Label(tl("字幕轨道列表")).Children(func() {
				ui.Column(c).Gap(1).Children(func() {
					for _, t := range tracks {
						t := t
						kind := emby.SubtitleKindOfStream(t)
						text := trackLabel(t)
						switch {
						case t.IsExternal:
							text += " · 外挂"
						case kind == emby.SubtitleText:
							text += " · 内嵌文本"
						case kind == emby.SubtitleImage:
							text += " · 内嵌图形"
						}
						if kind == emby.SubtitleImage && !burnable {
							// No encoder to put it into the frame, and no
							// decoder here to draw it: listed, so that the
							// viewer knows it exists.
							ui.Text(c, tl(text)).FontSize(12).TextColor(vid.muted.Alpha(0.6)).Padding(6, 10).MaxWidth(270).SingleLine()
							continue
						}
						if choice(c, text, t.Index == p.subIdx && !a.subtitlesOff).Clicked() {
							a.embyPickSubtitle(p, t.Index)
						}
					}
				})
			})
		}
		embyMenuPart(c)
		embyMenuChoice(c, key+"-size", "字号", subSizeScales, a.subtitleScale(), func(v float32) { a.subSize = v })
		embyMenuChoice(c, key+"-style", "样式", subStyles, a.captionStyle(), func(v string) { a.subStyle = v })
		embyMenuChoice(c, key+"-pos", "位置", subPositions, a.captionPosition(), func(v float32) { a.subPos = v })
		ui.Row(c.Key(key + "-shift")).Height(28).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl("时间")).FontSize(11.5).FontWeight(600).TextColor(vid.muted).Width(58).SingleLine()
			for _, step := range []time.Duration{-500 * time.Millisecond, 500 * time.Millisecond} {
				step := step
				label := "+0.5 秒"
				if step < 0 {
					label = "−0.5 秒"
				}
				if chip(c.Key(key+"-shift"+step.String()), label, false).Clicked() {
					a.subDelay = max(-5*time.Second, min(5*time.Second, a.subDelay+step))
				}
			}
			ui.Spacer(c)
			ui.Text(c, tl(captionDelayText(a.subDelay))).FontSize(12).TextColor(vid.text)
		})
		switch {
		case p.subSrc == "file":
			ui.Text(c, tl("文本字幕从片源里读取，不转码")).FontSize(11).TextColor(vid.faint).Padding(2, 6).MaxWidth(270).MaxLines(2)
		case len(tracks) > 0 && !burnable && !embyHasExternalSub(tracks):
			ui.Text(c, tl("这个服务器不提供字幕文件；文本字幕从片源里读取")).FontSize(11).TextColor(vid.faint).Padding(2, 6).MaxWidth(270).MaxLines(2)
		}
	})
}

// embyBadge is one word of the state line: how the stream arrives, and what
// it carries.
type embyBadge struct {
	text string
	good bool // the picture is what the file holds
	warn bool // something was given up to play it
}

// embyBadges is the state line of the player: 直连 or 转码 with the reason,
// then the resolution, the transfer, the bit depth, the bitrate and the codecs.
// A badge only says what is true: HDR is never claimed while the picture goes
// out as 8-bit SDR.
func (p *embyPlayer) embyBadges() []embyBadge {
	v := embyVideoOf(p.source)
	var out []embyBadge
	switch p.playMethod {
	case emby.PlayDirectPlay:
		out = append(out, embyBadge{"直连", true, false})
	case emby.PlayDirectStream:
		out = append(out, embyBadge{"服务端重封装", false, true})
	case emby.PlayTranscode:
		why := "转码"
		if p.source.Bitrate > 0 && p.quality.Bitrate > 0 && p.source.Bitrate > p.quality.Bitrate {
			why = "转码 · 码率上限"
		} else if p.burnIndex() >= 0 {
			why = "转码 · 字幕"
		}
		out = append(out, embyBadge{why, false, true})
	}
	if r := embyResolution(v.Width, v.Height); r != "" {
		out = append(out, embyBadge{r, true, false})
	}
	switch h := embyHDR(v); {
	case h == "HDR10" || h == "HLG" || h == "DV":
		out = append(out, embyBadge{h + "→SDR", false, true})
	case h == "SDR":
		out = append(out, embyBadge{"SDR", true, false})
	}
	if v.BitDepth > 8 {
		out = append(out, embyBadge{"10-bit→8-bit", false, true})
	}
	switch {
	case p.measuredBps > 0 && p.source.Bitrate > 0:
		out = append(out, embyBadge{embyMbps(p.source.Bitrate) + "（实测 " + embyMbps(p.measuredBps) + "）", true, false})
	case p.source.Bitrate > 0:
		out = append(out, embyBadge{embyMbps(p.source.Bitrate), true, false})
	}
	if v.Codec != "" {
		out = append(out, embyBadge{strings.ToUpper(v.Codec), true, false})
	}
	if a := embyAudioOf(p.source); a.Codec != "" {
		text := strings.ToUpper(a.Codec)
		if a.Channels > 2 {
			text += " " + strconv.Itoa(a.Channels) + "ch"
		}
		out = append(out, embyBadge{text, true, false})
	}
	return out
}

// embyAudioOf is src's first sound track, the zero one when it names none.
func embyAudioOf(src emby.MediaSource) emby.MediaStream {
	for _, s := range src.MediaStreams {
		if s.Type == "Audio" {
			return s
		}
	}
	return emby.MediaStream{}
}

// embyStateRow is the badges along the top of the picture.
func (a *app) embyStateRow(c *ui.Context, p *embyPlayer, alpha float32, active bool, top float32) {
	if p.source.ID == "" || alpha <= 0.01 && !active {
		return
	}
	badges := p.embyBadges()
	if len(badges) == 0 {
		return
	}
	padL, _ := a.windowButtonsInset(c, 14)
	row := ui.Row(c.Key("emby-state")).Absolute().Left(padL).Right(14).Top(top).Gap(5).AlignItems(ui.Center).
		Opacity(alpha * 0.92).PassThrough()
	row.Children(func() {
		for i, b := range badges {
			if i > 0 {
				ui.Text(c, tl("·")).FontSize(11).TextColor(ui.RGBA(255, 255, 255, 0.4)).TextShadow(0, 1, 2, ui.RGBA(0, 0, 0, 0.6))
			}
			ink := ui.RGBA(255, 255, 255, 0.66)
			switch {
			case b.warn:
				ink = ui.RGBA(228, 166, 82, 0.95)
			case b.good:
				ink = ui.RGBA(150, 214, 142, 0.95)
			}
			ui.Text(c, tl(b.text)).FontSize(11.5).FontWeight(600).TextColor(ink).SingleLine().
				TextShadow(0, 1, 2, ui.RGBA(0, 0, 0, 0.66))
		}
	})
}

// embyNotice is the line the stage says for a few seconds, over the picture.
func (a *app) embyNotice(c *ui.Context, p *embyPlayer, alpha float32, active bool) {
	msg := p.noticeNow()
	if msg == "" || alpha <= 0.01 && !active {
		return
	}
	ui.Row(c.Key("emby-notice")).Absolute().Left(0).Right(0).Bottom(embyControlsH).Center().Opacity(alpha).PassThrough().Children(func() {
		ui.Box(c).Height(28).PaddingX(14).Radius(14).Center().Background(ui.RGBA(0, 0, 0, 0.66)).Children(func() {
			ui.Text(c, tl(msg)).FontSize(12.5).TextColor(white).SingleLine()
		})
	})
}

// embyLineMenu picks which of the item's sources plays: a server that holds a
// film on several lines lists each, and the panel groups them by what they
// hold so eight lines of one file read as one choice.
func (a *app) embyLineMenu(c *ui.Context, p *embyPlayer) {
	if len(p.cands) < 2 {
		return
	}
	label := "线路"
	if p.candIdx+1 <= len(p.cands) {
		label = "线路 " + strconv.Itoa(p.candIdx+1) + "/" + strconv.Itoa(len(p.cands))
	}
	btn := chip(c.Key("emby-line"), label, p.lineOpen)
	btn.Label(tl("线路：" + label))
	if btn.Clicked() {
		p.openMenu(&p.lineOpen)
	}
	barMenu(c, "emby-line-menu", btn, &p.lineOpen, 260, func() {
		groups := embyGroups(p.cands)
		for gi, group := range groups {
			first := p.cands[group[0]]
			head := first.label()
			if len(group) > 1 {
				head = strconv.Itoa(len(group)) + " 条线路 · " + head
			}
			ui.Text(c, tl(head)).FontSize(11.5).TextColor(vid.muted).Padding(4, 10).MaxWidth(240).SingleLine()
			for _, idx := range group {
				idx := idx
				cand := p.cands[idx]
				text := cand.label()
				if cand.rtt >= 0 {
					text += " · " + strconv.Itoa(int(cand.rtt.Milliseconds())) + " ms"
				}
				if cand.down {
					text += " · 不通"
				}
				if choice(c, text, idx == p.candIdx).Clicked() {
					a.embySwitchLine(p, idx)
				}
			}
			_ = gi
		}
	})
}

// embyProgressBar is the line of how far it played, dragged to seek.
func (a *app) embyProgressBar(c *ui.Context, p *embyPlayer, at, dur time.Duration) {
	bar := ui.Box(c.Key("emby-progress")).Height(embyProgressH).Cursor(ui.CursorPointer).Label(tl("进度"))
	w := bar.Bounds().W
	frac := func(x float32) float32 {
		if w <= 0 {
			return 0
		}
		return max(0, min(1, x/w))
	}
	bar.HandleInput(func(ev ui.InputEvent) bool {
		switch {
		case ev.Kind == ui.InputPointerDown && ev.Button == 0 && dur > 0 && p.pl.vp != nil:
			p.dragging, p.dragAt = true, frac(ev.X)
			return true
		case ev.Kind == ui.InputPointerMove && p.dragging:
			p.dragAt = frac(ev.X)
			return true
		case ev.Kind == ui.InputPointerUp && p.dragging:
			p.dragging = false
			if !ev.Canceled {
				a.embySeek(p, time.Duration(float64(dur)*float64(frac(ev.X))))
			}
			return true
		}
		return false
	})
	f := float32(0)
	if dur > 0 {
		f = min(1, float32(at)/float32(dur))
	}
	if p.dragging {
		f = p.dragAt
	}
	px, _, over := bar.PointerPosition()
	hot := over || p.dragging
	pointer := frac(px)
	if p.dragging {
		pointer = p.dragAt
	}
	bar.Draw(func(painter *ui.Painter, r ui.Rect) {
		if p.pl.vp != nil && !p.dragging && !p.paused && dur > 0 {
			painter.AnimationFrameRate(progressFPS)
		}
		h := float32(3)
		if hot {
			h = 5
		}
		y := r.Y + r.H/2 - h/2
		painter.Fill(ui.Rect{X: r.X - 1, Y: y - 1, W: r.W + 2, H: h + 2}, ui.RGBA(0, 0, 0, 0.25), h/2+1)
		painter.Fill(ui.Rect{X: r.X, Y: y, W: r.W, H: h}, ui.RGBA(255, 255, 255, 0.3), h/2)
		if hot && !p.dragging && pointer > f {
			painter.Fill(ui.Rect{X: r.X, Y: y, W: r.W * pointer, H: h}, ui.RGBA(255, 255, 255, 0.5), h/2)
		}
		painter.Fill(ui.Rect{X: r.X, Y: y, W: r.W * f, H: h}, pal.accent, h/2)
		if hot {
			const k = 13
			painter.Fill(ui.Rect{X: r.X + r.W*f - k/2, Y: y + h/2 - k/2, W: k, H: k}, white, k/2)
		}
	})
	if hot && dur > 0 && w > 0 {
		bar.Children(func() {
			tip := clock(time.Duration(float64(dur) * float64(pointer)))
			const tipW = float32(62)
			x := max(0, min(w-tipW, w*pointer-tipW/2))
			ui.Box(c.Key("emby-progress-tip")).Absolute().Bottom(embyProgressH).Left(x).Width(tipW).Height(24).
				PaddingX(8).Radius(6).Center().Background(ui.RGBA(0, 0, 0, 0.78)).PassThrough().Children(func() {
				ui.Text(c, tl(tip)).FontSize(11.5).FontWeight(600).TextColor(white).SingleLine()
			})
		})
	}
}
