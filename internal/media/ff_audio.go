package media

// ffAudio is a running ffmpeg that writes a track's sound as 32-bit floats,
// one read per block. It is what mygo/audio plays from: seeking restarts it,
// which is the only seek a pipe has.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

// ffRateHz is the rate sound is decoded at: one the mixer takes everywhere.
const ffRateHz = 48000

type ffAudio struct {
	src   string
	hdr   map[string]string
	info  *ffInfo
	track int
	total int64

	mu     sync.Mutex
	cmd    *exec.Cmd
	out    io.ReadCloser
	gen    int
	start  time.Duration
	closed bool

	got atomic.Int64
	buf []byte
}

// openFFAudio starts decoding a track of src from at.
func openFFAudio(src string, hdr map[string]string, info *ffInfo, track int, at time.Duration) (*ffAudio, error) {
	a := &ffAudio{src: src, hdr: hdr, info: info, track: track, start: at}
	if info.Duration > 0 {
		a.total = int64(info.Duration.Seconds() * ffRateHz)
	}
	if err := a.spawn(); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *ffAudio) spawn() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := ffLocate()
	if t == nil {
		return errors.New("media: no ffmpeg on this machine")
	}
	args := []string{"-v", "error", "-nostdin"}
	if a.start > 0 {
		args = append(args, "-ss", ffSeconds(a.start))
	}
	args = append(args, ffInputArgs(a.src, a.hdr)...)
	args = append(args, "-map", fmt.Sprintf("0:%d", a.track), "-vn", "-sn", "-dn",
		"-ac", "2", "-ar", fmt.Sprintf("%d", ffRateHz), "-f", "f32le", "pipe:1")
	cmd := exec.Command(t.exe("ffmpeg"), args...)
	hideWindow(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	errb, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("media: ffmpeg sound: %w", err)
	}
	a.gen++
	a.cmd, a.out = cmd, out
	a.got.Store(0)
	go ffDrain(errb, "ffmpeg sound")
	return nil
}

func (a *ffAudio) pipe() (io.ReadCloser, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.out, a.gen
}

func (a *ffAudio) stale(gen int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.closed || a.gen != gen
}

// SampleRate returns the frames per second, as mygo/audio names it.
func (a *ffAudio) SampleRate() int { return ffRateHz }

// Channels returns the samples per frame: always two, mixed down by ffmpeg.
func (a *ffAudio) Channels() int { return 2 }

// Len returns the frames from the start to the end, -1 when the file does not
// say how long it runs.
func (a *ffAudio) Len() int64 {
	if a.total <= 0 {
		return -1
	}
	return a.total
}

// Read decodes the next samples into buf.
func (a *ffAudio) Read(buf []float32) (int, error) {
	if len(buf) == 0 {
		return 0, nil
	}
	need := len(buf) * 4
	if cap(a.buf) < need {
		a.buf = make([]byte, need)
	}
	raw := a.buf[:need]
	for {
		out, gen := a.pipe()
		if out == nil {
			if a.stale(gen) {
				continue
			}
			return 0, io.EOF
		}
		n, err := io.ReadFull(out, raw)
		for i := 0; i+4 <= n; i += 4 {
			buf[i/4] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i:]))
		}
		if err == nil {
			a.got.Add(int64(n / 8))
			return n / 4, nil
		}
		if a.stale(gen) {
			continue
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			if n > 0 {
				return n / 4, io.EOF
			}
			return 0, io.EOF
		}
		return 0, err
	}
}

// SetPosition moves to frame, counted from the start, by starting the decoder
// again there: a pipe has nowhere to go back to.
func (a *ffAudio) SetPosition(frame int64) error {
	if frame < 0 {
		frame = 0
	}
	at := time.Duration(float64(frame) / float64(ffRateHz) * float64(time.Second))
	return a.Restart(at)
}

// Restart starts the decoder again at at.
func (a *ffAudio) Restart(at time.Duration) error {
	a.mu.Lock()
	cmd, out := a.cmd, a.out
	a.cmd, a.out = nil, nil
	a.gen++
	a.start = at
	a.closed = false
	a.mu.Unlock()
	if out != nil {
		out.Close()
	}
	if cmd != nil && cmd.Process != nil {
		cmd.Process.Kill()
		cmd.Wait()
	}
	return a.spawn()
}

func (a *ffAudio) Close() error {
	a.mu.Lock()
	cmd, out := a.cmd, a.out
	a.cmd, a.out = nil, nil
	a.closed = true
	a.gen++
	a.mu.Unlock()
	if out != nil {
		out.Close()
	}
	if cmd != nil && cmd.Process != nil {
		cmd.Process.Kill()
		cmd.Wait()
	}
	return nil
}

// ffAudioTracks is every sound a file has, as ffprobe names it.
func ffAudioTracks(info *ffInfo) []ffTrack { return info.Audio }
