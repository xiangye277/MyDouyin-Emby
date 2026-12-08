//go:build windows

package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

const sourceReaderMaxFile = 512 << 20

func openSourceReaderStream(parent context.Context, source string, opts StreamOptions) (*Live, error) {
	// A container the file decoder reads over HTTP as it is — a bare MPEG-TS,
	// which Media Foundation's MPEG-2 demuxer reads with its range requests —
	// plays from the address itself: no copy of a 20 GiB film, and no limit.
	// What it cannot read that way (an MKV, an fMP4 fragment) goes through the
	// loopback proxy and a temporary file, as before.
	if opts.SourceReaderDirect {
		start := time.Now()
		live, err := openSourceReaderMedia(source, opts)
		if err == nil {
			log.Printf("Source Reader: reading %s as it is took %v", hostOf(source), time.Since(start).Round(time.Millisecond))
			return live, nil
		}
		log.Printf("Source Reader: reading %s as it is failed (%v); repackaging it instead", hostOf(source), err)
	}
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	proxyURL, release, err := localProxy.registerOptions(ctx, source, opts, true)
	if err != nil {
		return nil, err
	}
	defer release()
	file, err := os.CreateTemp("", "mydouyin-source-reader-*.mp4")
	if err != nil {
		return nil, err
	}
	path := file.Name()
	route := localProxy.routeOf(proxyURL)
	kind := "MP4"
	start := time.Now()
	switch {
	case route != nil && route.dash != nil:
		kind = "DASH"
		err = writeSourceReaderDASH(ctx, file, route.dash)
	case strings.HasSuffix(proxyURL, ".mp4"):
		err = copySourceReaderMP4(ctx, file, proxyURL)
	default:
		err = errors.New("media: Source Reader fallback requires MP4 or DASH")
	}
	var size int64
	if info, statErr := file.Stat(); statErr == nil {
		size = info.Size()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	log.Printf("Source Reader: wrote %s %d bytes in %v (error=%v)", kind, size, time.Since(start).Round(time.Millisecond), err)
	var live *Live
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		runInMTA(func() { live, err = openSourceReaderFile(path, opts) })
	}
	if err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		live.Close()
		return nil, err
	}
	return live, nil
}

func copySourceReaderMP4(ctx context.Context, dst io.Writer, proxyURL string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, proxyURL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("media: Source Reader download returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > sourceReaderMaxFile {
		return errors.New("media: Source Reader file exceeds 512 MiB")
	}
	n, err := io.Copy(dst, io.LimitReader(resp.Body, sourceReaderMaxFile+1))
	if n > sourceReaderMaxFile {
		return errors.New("media: Source Reader file exceeds 512 MiB")
	}
	return err
}

func writeSourceReaderDASH(ctx context.Context, dst io.Writer, p *dashPlan) error {
	v := p.video
	var aInit []byte
	var aMeta *InitTrackMeta
	if p.audio != nil {
		aInit, aMeta = p.audio.initBytes, p.audio.meta
	}
	dur := time.Duration(float64(v.cumDur[len(v.cumDur)-1]) / float64(v.sidx.Timescale) * float64(time.Second))
	init, err := buildDASHMuxedInit(v.initBytes, v.meta, aInit, aMeta, v.track.Width, v.track.Height, dur)
	if err != nil {
		return err
	}
	if _, err := dst.Write(init); err != nil {
		return err
	}
	total := len(init)
	for i := range v.sidx.Refs {
		if err := ctx.Err(); err != nil {
			return err
		}
		videoSamples, audioSamples, err := p.loadSegmentSamples(ctx, i, true)
		if err != nil {
			return err
		}
		fragment, err := muxDASHSegmentToFMP4(uint32(i+1), v.meta, videoSamples, aMeta, audioSamples)
		if err != nil {
			return err
		}
		total += len(fragment)
		if total > sourceReaderMaxFile {
			return errors.New("media: Source Reader file exceeds 512 MiB")
		}
		if _, err := dst.Write(fragment); err != nil {
			return err
		}
	}
	return nil
}

func openSourceReaderFile(path string, opts StreamOptions) (*Live, error) {
	return sourceReaderLive(path, opts, func() {
		if err := os.Remove(path); err != nil {
			VideoDiagf("remove Source Reader file: %v", err)
		}
	})
}

// openSourceReaderMedia plays source — a local file or an address the decoder
// reads over HTTP — in a player of this package's own, and takes cleanup with
// it when it closes.
func openSourceReaderMedia(source string, opts StreamOptions) (*Live, error) {
	var (
		live *Live
		err  error
	)
	runInMTA(func() { live, err = sourceReaderLive(source, opts, nil) })
	return live, err
}

// sourceReaderLive is openSourceReaderMedia's body, on the thread whose COM
// apartment the decoder belongs to; the caller runs it there.
func sourceReaderLive(source string, opts StreamOptions, cleanup func()) (*Live, error) {
	start := time.Now()
	f, err := Open(source)
	if err != nil {
		return nil, err
	}
	log.Printf("Source Reader: %s %dx%d %.0f fps, %v, audio=%v", hostOf(source), f.W, f.H, f.fps, f.Duration.Round(time.Millisecond), f.hasAudio)
	dec, err := f.Video()
	if err != nil {
		return nil, err
	}
	vp, err := ui.NewVideoPlayer(dec) // decodes the first picture
	if err != nil {
		dec.Close()
		return nil, err
	}
	sound, soundErr := sourceReaderSound(f, source)
	w, h := vp.Size()
	log.Printf("Source Reader: first picture %dx%d after %v", w, h, time.Since(start).Round(time.Millisecond))
	vp.Pause()
	vp.SetMuted(true)
	live := newLive(vp, func() {
		dec.Close()
		if sound != nil {
			sound.Close()
		}
		if cleanup != nil {
			cleanup()
		}
	}, true, opts)
	live.subtitleInput.url = source
	live.soundErr = soundErr
	if sound != nil {
		live.split = &splitAudio{mp4: sound, p: audio.NewPlayer(sound)}
		live.split.p.SetPreservesPitch(true)
		vp.SetVolume(live.volumeLocked()) // live is not shared yet
	}
	return live, nil
}

// sourceReaderSoundBudget is how long the first sound sample may take before
// the picture plays without it. A bare MPEG-TS of a few gigabytes answers in
// a second; a Blu-ray remux's, whose audio the demuxer walks a gigabyte of
// packets to reach, may take a minute or more — longer than a viewer waits
// for a picture that is ready at once.
const sourceReaderSoundBudget = 6 * time.Second

// sourceReaderSound is f's sound decoder, ready with its first samples, and
// what went wrong when it is not: nil, nil where the file has none.
func sourceReaderSound(f *File, source string) (*mp4Sound, error) {
	if !f.hasAudio {
		return nil, nil
	}
	type read struct {
		sound *mp4Sound
		err   error
	}
	done := make(chan read, 1)
	go func() {
		a, err := f.Audio()
		if err != nil {
			done <- read{err: err}
			return
		}
		first := make([]float32, a.Channels())
		n, err := a.Read(first)
		if err != nil || n == 0 {
			a.Close()
			done <- read{err: fmt.Errorf("media: the sound did not decode (samples=%d, error=%v)", n, err)}
			return
		}
		done <- read{sound: &mp4Sound{AudioDecoder: a, first: first[:n]}}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			log.Printf("Source Reader: %s plays without sound: %v", hostOf(source), r.err)
		}
		return r.sound, r.err
	case <-time.After(sourceReaderSoundBudget):
		go func() {
			if r := <-done; r.sound != nil {
				r.sound.Close()
			}
		}()
		err := fmt.Errorf("media: the sound took longer than %v to start", sourceReaderSoundBudget)
		log.Printf("Source Reader: %s plays without sound: %v", hostOf(source), err)
		return nil, err
	}
}

// hostOf is the host of an address, for a log line; the address itself for
// anything else.
func hostOf(source string) string {
	if u, err := url.Parse(source); err == nil && u.Host != "" {
		return u.Host
	}
	return source
}
