package media

// ffLive plays an on-demand video through ffmpeg: the picture arrives as
// frames the window draws, the sound through mygo/audio. It is what Live
// hands the player when ffmpeg is installed, and it is why a Matroska file
// with HEVC Main 10 and PGS subtitles opens without the Store's extension.

import (
	"context"
	"errors"
	"image"
	"io"
	"log"
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

// ffLead is how far ahead of the sound the picture is drawn: a frame is shown
// this much before its time, so the window has it when the sound arrives.
const ffLead = 40 * time.Millisecond

// Constants of the picture's timing.
const (
	// ffDrop is how far behind the sound a frame may be before the frames
	// waiting behind it are thrown away: the newest one then shows at once,
	// which is what keeps a slow film moving instead of standing still.
	ffDrop = 400 * time.Millisecond
	// ffResync is how far behind the sound the picture may fall before the
	// decoder is told to jump to the sound: without it, a film this machine
	// cannot decode fast enough would show nothing at all for the rest of
	// its length.
	ffResync = 1200 * time.Millisecond
	// ffQueue is how many frames the decoder may run ahead of the picture:
	// enough to overlap decoding with the wait for the next one, and no more
	// than the ring the decoder writes into can hold.
	ffQueue = 3
)

// ffFrame is one picture and when it is due.
type ffFrame struct {
	img *image.RGBA
	at  time.Duration
	gen int
}

type ffLive struct {
	src  string
	hdr  map[string]string
	info *ffInfo

	vdec *ffVideo
	adec *ffAudio
	ap   *audio.Player

	mu      sync.Mutex
	cur     *image.RGBA
	curAt   time.Duration
	fresh   bool
	err     error
	ended   bool
	closed  bool
	playing bool
	paused  bool
	seeking bool
	speed   float64
	muted   bool
	vol     float64
	loop    bool
	gen     int

	// wallPos is where the picture got to, for a file without sound, whose
	// clock nothing else keeps.
	wallPos  time.Duration
	wallAt   time.Time
	pausedAt time.Duration

	subMu sync.Mutex
	subs  map[int]*ffSubSet

	ctx    context.Context
	cancel context.CancelFunc
	// done is the reader's; presented the presenter's. wantSync is where the
	// presenter asked the decoder to jump to.
	done      sync.WaitGroup
	presented sync.WaitGroup
	frames    chan ffFrame
	wantSync  time.Duration
}

// ffSubSet is one subtitle track, fetched whole and read as cues.
type ffSubSet struct {
	once  sync.Once
	cues  []EmbeddedCue
	err   error
	asked chan struct{}
}

// openFFLive opens src for playing, as wide as width allows.
func openFFLive(ctx context.Context, src string, opts StreamOptions, width int) (*ffLive, error) {
	hdr := opts.Headers
	info, err := ffProbe(ctx, src, hdr)
	if err != nil {
		return nil, err
	}
	if info.Video.Codec == "" {
		return nil, errors.New("media: the file has no picture")
	}
	f := &ffLive{src: src, hdr: hdr, info: info, speed: 1, vol: 1, muted: true, subs: map[int]*ffSubSet{}}
	f.ctx, f.cancel = context.WithCancel(context.Background())

	hw := opts.Hardware
	f.vdec, err = openFFVideo(src, hdr, info, opts.Start, width, hw)
	if err != nil {
		return nil, err
	}
	if tr, ok := ffPickAudio(info, opts.TSAudio); ok {
		if dec, err := openFFAudio(src, hdr, info, tr.Index, opts.Start); err == nil {
			f.adec = dec
			f.ap = audio.NewPlayer(dec)
			f.ap.SetVolume(f.vol)
		} else {
			log.Printf("ffmpeg: sound off: %v", err)
		}
	}
	// The first picture is decoded here, before the player is built around
	// this stream: every caller of Next expects one, and a paused stream
	// would otherwise make none until it played.
	if img, at, err := f.vdec.Read(); err == nil {
		f.cur, f.curAt, f.fresh = img, at, true
		f.wallPos, f.wallAt = at, time.Now()
	} else {
		f.vdec.Close()
		if f.adec != nil {
			f.adec.Close()
		}
		return nil, err
	}
	f.frames = make(chan ffFrame, ffQueue)
	f.paused = true
	f.done.Add(1)
	f.presented.Add(1)
	go f.reader()
	go f.presenter()
	return f, nil
}

// ffPickAudio chooses the sound: the one the caller names by its place among
// them, else the default track, else the first.
func ffPickAudio(info *ffInfo, ordinal int) (ffTrack, bool) {
	if len(info.Audio) == 0 {
		return ffTrack{}, false
	}
	if ordinal >= 0 && ordinal < len(info.Audio) {
		return info.Audio[ordinal], true
	}
	for _, tr := range info.Audio {
		if tr.Default {
			return tr, true
		}
	}
	return info.Audio[0], true
}

// run decodes the picture and shows each frame as the sound reaches it. It is
// the only reader of vdec, so a frame it hands the window is not written over
// until the ring has come round.
// reader decodes pictures as fast as the machine allows, and hands them to the
// presenter in order. It blocks when the queue is full, which is the only
// backpressure: a film decoded faster than it is shown must not fill memory.
func (f *ffLive) reader() {
	defer f.done.Done()
	for {
		select {
		case <-f.ctx.Done():
			return
		default:
		}
		f.mu.Lock()
		if f.closed {
			f.mu.Unlock()
			return
		}
		// A resync the presenter asked for: the picture is behind the sound
		// by more than a decode can make up, so it jumps to where it is.
		if sync := f.wantSync; sync > 0 {
			f.wantSync = 0
			f.mu.Unlock()
			f.vdec.Seek(sync)
			continue
		}
		idle := f.paused || !f.playing
		gen := f.gen
		f.mu.Unlock()
		if idle {
			select {
			case <-f.ctx.Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
			continue
		}
		img, at, err := f.vdec.Read()
		if err != nil {
			f.stopped(gen, err)
			select {
			case <-f.ctx.Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
			continue
		}
		select {
		case <-f.ctx.Done():
			return
		case f.frames <- ffFrame{img: img, at: at, gen: gen}:
		}
	}
}

// presenter shows each picture as the sound reaches it.
func (f *ffLive) presenter() {
	defer f.presented.Done()
	for {
		select {
		case <-f.ctx.Done():
			return
		case fr := <-f.frames:
			f.present(fr)
		}
	}
}

// present waits for fr's moment, then hands it to the window. A picture that
// is late is shown at once, and the frames queued behind it are thrown away so
// that the newest shows: dropping them all while the queue refills is what a
// film the machine cannot decode fast enough would otherwise freeze on.
func (f *ffLive) present(fr ffFrame) {
	for {
		f.mu.Lock()
		if f.closed || f.gen != fr.gen {
			f.mu.Unlock()
			return
		}
		if f.paused || !f.playing {
			f.mu.Unlock()
			return
		}
		now := f.clockLocked()
		f.mu.Unlock()
		// Behind by more than a decode can make up: the decoder is told to
		// jump to where the sound is, so the picture stops falling further
		// behind instead of freezing on its last frame.
		if now-fr.at > ffResync {
			f.mu.Lock()
			f.wantSync = now
			f.mu.Unlock()
			return
		}
		// Behind by more than a blink: show it now, without waiting. The
		// queue behind it is one or two frames, which the next pass catches.
		if now-fr.at > ffDrop {
			break
		}
		if fr.at <= now+ffLead {
			break
		}
		wait := fr.at - now - ffLead
		if wait > 30*time.Millisecond {
			wait = 30 * time.Millisecond
		}
		select {
		case <-f.ctx.Done():
			return
		case <-time.After(wait):
		}
	}
	f.mu.Lock()
	if f.closed || f.gen != fr.gen {
		f.mu.Unlock()
		return
	}
	f.cur, f.curAt, f.fresh = fr.img, fr.at, true
	if f.ap == nil {
		f.wallPos, f.wallAt = fr.at, time.Now()
	}
	f.mu.Unlock()
}

// stopped settles a decoder that ended or failed.
func (f *ffLive) stopped(gen int, err error) {
	f.mu.Lock()
	if f.closed || f.gen != gen {
		f.mu.Unlock()
		return
	}
	loop := f.loop
	if errors.Is(err, io.EOF) {
		if loop {
			f.mu.Unlock()
			f.Seek(0)
			return
		}
		f.ended = true
		f.mu.Unlock()
		return
	}
	f.err = err
	f.ended = true
	f.mu.Unlock()
}

// clockLocked is where playback has got to, of the sound when there is one.
func (f *ffLive) clockLocked() time.Duration {
	if f.ap != nil {
		return f.ap.Position()
	}
	if f.paused || !f.playing {
		return f.wallPos
	}
	return f.wallPos + time.Duration(float64(time.Since(f.wallAt))*f.speed)
}

func (f *ffLive) Position() time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return 0
	}
	if f.paused || !f.playing {
		if f.ap != nil {
			return f.ap.Position()
		}
		return f.wallPos
	}
	return f.clockLocked()
}

func (f *ffLive) Duration() time.Duration {
	if f.info == nil {
		return 0
	}
	return f.info.Duration
}

func (f *ffLive) Size() (int, int) { return f.vdec.size() }

// Info is what the file is, for the page that says so beside the picture.
func (f *ffLive) Info() *ffInfo { return f.info }

func (f *ffLive) Play() {
	f.mu.Lock()
	f.playing, f.paused = true, false
	f.wallAt = time.Now()
	ap := f.ap
	f.mu.Unlock()
	if ap != nil {
		ap.Play()
	}
}

func (f *ffLive) Pause() {
	f.mu.Lock()
	if !f.paused {
		f.wallPos = f.clockLocked()
	}
	f.paused = true
	ap := f.ap
	f.mu.Unlock()
	if ap != nil {
		ap.Pause()
	}
}

func (f *ffLive) SetSpeed(speed float64) {
	if math.IsNaN(speed) || math.IsInf(speed, 0) || speed <= 0 {
		return
	}
	f.mu.Lock()
	if !f.paused && f.ap == nil {
		f.wallPos = f.clockLocked()
		f.wallAt = time.Now()
	}
	f.speed = speed
	ap := f.ap
	f.mu.Unlock()
	if ap != nil {
		ap.SetSpeed(speed)
	}
}

func (f *ffLive) SetMuted(muted bool) {
	f.mu.Lock()
	f.muted = muted
	vol := f.vol
	f.mu.Unlock()
	if muted {
		vol = 0
	}
	if f.ap != nil {
		f.ap.SetVolume(vol)
	}
}

func (f *ffLive) SetVolume(v float64) {
	f.mu.Lock()
	f.vol = max(0, min(1, v))
	muted, vol := f.muted, f.vol
	f.mu.Unlock()
	if muted {
		vol = 0
	}
	if f.ap != nil {
		f.ap.SetVolume(vol)
	}
}

func (f *ffLive) Seeking() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.closed && f.seeking
}

// Seek moves to at by starting both decoders again there.
func (f *ffLive) Seek(at time.Duration) {
	if at < 0 {
		at = 0
	}
	f.mu.Lock()
	f.gen++
	gen := f.gen
	f.seeking, f.err, f.ended = true, nil, false
	f.cur, f.fresh = nil, false
	f.wallPos, f.wallAt = at, time.Now()
	paused := f.paused
	f.mu.Unlock()
	go func() {
		f.vdec.Seek(at)
		// The sound is moved through its player, which keeps the position
		// the clock reads; restarting the decoder behind its back would
		// leave the two saying different places.
		if ap := f.ap; ap != nil {
			ap.Seek(at)
			if paused {
				ap.Pause()
			}
		}
		f.mu.Lock()
		if f.gen == gen {
			f.seeking = false
		}
		f.mu.Unlock()
	}()
}

func (f *ffLive) Rewind() error {
	f.Seek(0)
	return nil
}

func (f *ffLive) SetLoop(loop bool) {
	f.mu.Lock()
	f.loop = loop
	f.mu.Unlock()
}

// Frame hands the window the newest picture once, and nothing while the
// picture stands still.
func (f *ffLive) Frame() (ui.VideoFrame, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	// A closed player answers nothing at all: the stage that still asks on
	// the frame after the close must not see a picture from it.
	if f.closed {
		return ui.VideoFrame{}, io.EOF
	}
	if f.err != nil {
		return ui.VideoFrame{}, f.err
	}
	if f.ended {
		return ui.VideoFrame{}, io.EOF
	}
	dur := time.Second / 30
	if f.info.FPS > 0 {
		dur = time.Duration(float64(time.Second) / f.info.FPS)
	}
	if !f.fresh || f.cur == nil {
		return ui.VideoFrame{Duration: dur}, nil
	}
	f.fresh = false
	return ui.VideoFrame{Image: f.cur, Duration: dur}, nil
}

func (f *ffLive) UntilEnd() time.Duration {
	if f.info == nil || f.info.Duration <= 0 {
		return time.Hour
	}
	return max(0, f.info.Duration-f.Position())
}

func (f *ffLive) StreamBitrate() int {
	if f.info == nil {
		return 0
	}
	return f.info.Bitrate
}

func (f *ffLive) SoundError() error {
	// A film with no sound plays as it is; only one that has sound and no
	// decoder says so.
	if f.adec == nil && f.info != nil && len(f.info.Audio) > 0 {
		return errors.New("media: the file's sound could not be decoded")
	}
	return nil
}

// EmbeddedCues is every line of a subtitle track, read out of the file once
// and kept: the server need not hand it out, and no copy of the film is kept
// to have it.
func (f *ffLive) EmbeddedCues(track int) []EmbeddedCue {
	if track < 0 || len(f.info.Subs) == 0 {
		return nil
	}
	if track >= len(f.info.Subs) {
		return nil
	}
	f.subMu.Lock()
	set, ok := f.subs[track]
	if !ok {
		set = &ffSubSet{asked: make(chan struct{}, 1)}
		f.subs[track] = set
	}
	f.subMu.Unlock()
	// The decode reads the whole track, which for a film is seconds of work:
	// it runs away from the frame that asked, and the cues appear when it
	// lands. Until then the player draws nothing rather than a frozen window.
	set.once.Do(func() {
		go func() {
			ctx, cancel := context.WithTimeout(f.ctx, 90*time.Second)
			defer cancel()
			cues, err := ffSubtitleCues(ctx, f.src, f.hdr, f.info, track)
			f.subMu.Lock()
			set.cues, set.err = cues, err
			f.subMu.Unlock()
		}()
	})
	return set.cues
}

func (f *ffLive) Close() error {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return nil
	}
	f.closed = true
	f.gen++
	f.mu.Unlock()
	f.cancel()
	if f.ap != nil {
		f.ap.Close()
	}
	if f.adec != nil {
		f.adec.Close()
	}
	f.vdec.Close()
	waited := make(chan struct{})
	go func() {
		f.done.Wait()
		f.presented.Wait()
		close(waited)
	}()
	select {
	case <-waited:
	case <-time.After(2 * time.Second):
	}
	return nil
}

// Snapshot is the picture on screen, for 截图.
func (f *ffLive) Snapshot() (*image.RGBA, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cur == nil {
		return nil, errors.New("media: no picture yet")
	}
	out := image.NewRGBA(image.Rect(0, 0, f.cur.Rect.Dx(), f.cur.Rect.Dy()))
	copy(out.Pix, f.cur.Pix)
	return out, nil
}
