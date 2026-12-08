package media

// ffVideo is a running ffmpeg that writes the picture of a file as RGBA
// frames to a pipe, one read per frame. Seeking restarts it at the new place,
// which is what makes a seek cost a keyframe rather than the whole file.

import (
	"errors"
	"fmt"
	"image"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

type ffVideo struct {
	src  string
	hdr  map[string]string
	info *ffInfo
	w, h int
	fps  float64
	hw   bool

	mu     sync.Mutex
	cmd    *exec.Cmd
	out    io.ReadCloser
	gen    int
	start  time.Duration
	closed bool
	// dead is set when a decoder that failed to start again may not be
	// asked once more, and err is why.
	dead bool
	err  error

	// n counts the frames read since the process started, for their times.
	n atomic.Int64

	// bufs holds the last few frames. The window draws the one it is handed
	// while the decoder moves on, so a frame must not be written over until
	// some later ones have gone by: at the pace the player runs they are read
	// far apart, and the ring is what keeps that assumption true.
	bufs [8][]byte
	slot int
}

// ffScale is the picture's size: the file's own, or as wide as the caller
// asks for, both sides even so a decoder takes them.
func ffScale(info *ffInfo, width int) (int, int) {
	w, h := info.Width, info.Height
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	if width > 0 && w > width {
		h = h * width / w
		w = width
	}
	w &^= 1
	h &^= 1
	return w, h
}

// openFFVideo starts decoding src from at, as wide as width.
func openFFVideo(src string, hdr map[string]string, info *ffInfo, at time.Duration, width int, hw bool) (*ffVideo, error) {
	v := &ffVideo{src: src, hdr: hdr, info: info, fps: info.FPS, hw: hw, start: at}
	v.w, v.h = ffScale(info, width)
	if v.w == 0 {
		return nil, errors.New("media: the file has no picture")
	}
	if v.fps <= 0 {
		v.fps = 25
	}
	for i := range v.bufs {
		v.bufs[i] = make([]byte, v.w*v.h*4)
	}
	if err := v.spawn(); err != nil {
		return nil, err
	}
	return v, nil
}

func (v *ffVideo) size() (int, int) { return v.w, v.h }

// spawn starts the decoder at v.start, replacing whatever ran before.
func (v *ffVideo) spawn() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.spawnLocked()
}

func (v *ffVideo) spawnLocked() error {
	t := ffLocate()
	if t == nil {
		return errors.New("media: no ffmpeg on this machine")
	}
	args := []string{"-v", "error", "-nostdin"}
	if v.hw {
		args = append(args, "-hwaccel", "d3d11va")
	}
	if v.start > 0 {
		args = append(args, "-ss", ffSeconds(v.start))
	}
	args = append(args, ffInputArgs(v.src, v.hdr)...)
	args = append(args, "-map", fmt.Sprintf("0:%d", v.info.Video.Index), "-an", "-sn", "-dn")
	args = append(args, "-vf", ffFrameFilter(v.info, v.w, v.h), "-pix_fmt", "rgba")
	args = append(args, "-f", "rawvideo", "pipe:1")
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
		return fmt.Errorf("media: ffmpeg: %w", err)
	}
	v.gen++
	v.cmd, v.out = cmd, out
	v.n.Store(0)
	go ffDrain(errb, "ffmpeg")
	return nil
}

// pipe hands out what the decoder reads and the generation it belongs to.
func (v *ffVideo) pipe() (io.ReadCloser, int, time.Duration) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.out, v.gen, v.start
}

// stale reports whether a read that failed belongs to a decoder a seek has
// already replaced.
func (v *ffVideo) stale(gen int) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.closed || v.gen != gen
}

// Read takes the next frame, its place in the file, and what went wrong. It
// blocks until ffmpeg writes it, which is how a paused player stops the
// decoder instead of filling memory.
func (v *ffVideo) Read() (*image.RGBA, time.Duration, error) {
	for {
		out, gen, start := v.pipe()
		if out == nil {
			if v.stale(gen) {
				continue
			}
			return nil, 0, io.EOF
		}
		buf := v.bufs[v.slot]
		v.slot = (v.slot + 1) % len(v.bufs)
		if _, err := io.ReadFull(out, buf); err != nil {
			if v.stale(gen) {
				continue
			}
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil, 0, io.EOF
			}
			return nil, 0, err
		}
		n := v.n.Add(1) - 1
		at := start + time.Duration(float64(n)/v.fps*float64(time.Second))
		return &image.RGBA{Pix: buf, Stride: v.w * 4, Rect: image.Rect(0, 0, v.w, v.h)}, at, nil
	}
}

// Seek restarts the decoder at at, which costs one keyframe's decode.
func (v *ffVideo) Seek(at time.Duration) error {
	if at < 0 {
		at = 0
	}
	v.mu.Lock()
	if v.dead {
		v.mu.Unlock()
		return errors.New("media: the decoder was closed")
	}
	cmd, out := v.cmd, v.out
	v.cmd, v.out = nil, nil
	v.gen++
	v.start = at
	v.mu.Unlock()
	if out != nil {
		out.Close()
	}
	if cmd != nil && cmd.Process != nil {
		cmd.Process.Kill()
		cmd.Wait()
	}
	v.n.Store(0)
	if err := v.spawn(); err != nil {
		// A decoder that cannot start again is spent: the player says so
		// rather than asking forever.
		v.mu.Lock()
		v.dead = true
		v.err = err
		v.mu.Unlock()
		return err
	}
	return nil
}

func (v *ffVideo) Close() error {
	v.mu.Lock()
	cmd, out := v.cmd, v.out
	v.cmd, v.out = nil, nil
	v.closed = true
	v.gen++
	v.mu.Unlock()
	if out != nil {
		out.Close()
	}
	if cmd != nil && cmd.Process != nil {
		cmd.Process.Kill()
		cmd.Wait()
	}
	return nil
}
