package app

// The player's clock, kept off the drawing thread. Media Foundation answers a
// position or a length by calling into the engine, and that call waits while
// the engine is loading, seeking or refilling: the frame that draws the bar
// must not wait on it, or the whole window stops answering for as long as the
// engine takes. So one goroutine reads the stream's time, and everything that
// draws reads its snapshot.

import (
	"sync"
	"time"

	"douyin/internal/media"
)

const (
	// embyClockEvery is how often the clock reads the stream: often enough
	// that the bar moves smoothly with the snapshot alone, and rare enough
	// that a call into the engine costs nothing worth counting.
	embyClockEvery = 100 * time.Millisecond
	// embyClockStop is how long closing waits for the clock's goroutine. A
	// reading stuck in the engine is left to finish on its own: the stream's
	// own pins keep the player alive until it does.
	embyClockStop = 150 * time.Millisecond
)

// embyClock is a stream's time, read away from the drawing thread.
type embyClock struct {
	live  *media.Live
	stopc chan struct{}
	done  chan struct{}
	once  sync.Once

	mu   sync.Mutex
	pos  time.Duration
	dur  time.Duration
	read time.Time
}

// startEmbyClock begins reading live's time, from the place the film opens.
// The place is seeded rather than read: the first reading happens on the
// clock's own goroutine, so the frame that opens the film never waits on the
// engine either.
func startEmbyClock(live *media.Live, from time.Duration) *embyClock {
	if live == nil {
		return nil
	}
	c := &embyClock{live: live, stopc: make(chan struct{}), done: make(chan struct{})}
	c.pos, c.read = max(0, from), time.Now()
	go c.run()
	return c
}

func (c *embyClock) poll() {
	pos, dur := c.live.Position(), c.live.Duration()
	c.mu.Lock()
	c.pos, c.dur, c.read = pos, dur, time.Now()
	c.mu.Unlock()
}

func (c *embyClock) run() {
	defer close(c.done)
	// The first reading replaces the seeded place as soon as the stream says
	// what it really is.
	c.poll()
	t := time.NewTicker(embyClockEvery)
	defer t.Stop()
	for {
		select {
		case <-c.stopc:
			return
		case <-t.C:
		}
		c.poll()
	}
}

// stop ends the readings, waiting a moment for the goroutine to notice: one
// stuck in the engine is left to return by itself.
func (c *embyClock) stop() {
	if c == nil {
		return
	}
	c.once.Do(func() { close(c.stopc) })
	select {
	case <-c.done:
	case <-time.After(embyClockStop):
	}
}

// at is where the film plays: the last reading, moved on by however long ago
// it was taken while the film runs. The move is bounded by one reading, so a
// stalling stream cannot make the bar run away from the picture.
func (c *embyClock) at(playing bool, speed float64) time.Duration {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	pos, read := c.pos, c.read
	c.mu.Unlock()
	if !playing || read.IsZero() {
		return pos
	}
	if speed <= 0 {
		speed = 1
	}
	extra := time.Since(read)
	if extra > embyClockEvery {
		extra = embyClockEvery
	}
	if extra < 0 {
		extra = 0
	}
	return pos + time.Duration(float64(extra)*speed)
}

// length is how long the stream runs, 0 while it has not said.
func (c *embyClock) length() time.Duration {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dur
}
