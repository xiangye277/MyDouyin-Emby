package app

import (
	"testing"
	"time"

	"douyin/internal/emby"
	"github.com/egoist/mygo/ui"
)

// aClockPlayer is a player that fails the test if anything on the drawing path
// asks it the time: Media Foundation answers neither question without calling
// into the engine, which is what froze the window for five seconds.
type aClockPlayer struct{ t *testing.T }

func (p aClockPlayer) Position() time.Duration {
	p.t.Helper()
	p.t.Error("the drawing path asked the player for its position")
	return 0
}
func (p aClockPlayer) Duration() time.Duration {
	p.t.Helper()
	p.t.Error("the drawing path asked the player how long it runs")
	return 0
}
func (p aClockPlayer) Seeking() bool      { return false }
func (p aClockPlayer) Seek(time.Duration) {}
func (p aClockPlayer) SetVolume(float64)  {}
func (p aClockPlayer) SetMuted(bool)      {}
func (p aClockPlayer) SetSpeed(float64)   {}
func (p aClockPlayer) Play()              {}
func (p aClockPlayer) Pause()             {}
func (p aClockPlayer) Playing() bool      { return true }
func (p aClockPlayer) Close()             {}
func (p aClockPlayer) Err() error         { return nil }
func (p aClockPlayer) Size() (int, int)   { return 1920, 1080 }

func TestTheLengthComesFromTheServerNotTheEngine(t *testing.T) {
	p := &embyPlayer{
		item:  emby.Item{ID: "i1", RunTimeTicks: 7200 * 10_000_000},
		known: 7200 * time.Second,
		pl:    players{vp: aClockPlayer{t: t}},
	}
	if got := p.duration(); got != 7200*time.Second {
		t.Fatalf("the film runs %v, want the server's 7200s", got)
	}
	// Without the server's figure the item's own ticks answer, still without
	// asking the engine.
	p.known = 0
	if got := p.duration(); got != 7200*time.Second {
		t.Fatalf("without known the film runs %v, want the item's ticks", got)
	}
	// And with nothing known at all it says nothing rather than blocking.
	p.item = emby.Item{}
	if got := p.duration(); got != 0 {
		t.Fatalf("an unknown film runs %v", got)
	}
}

func TestTheBarReadsTheSnapshotAndNeverThePlayer(t *testing.T) {
	p := &embyPlayer{
		item:   emby.Item{ID: "i1"},
		resume: 90 * time.Second,
		pl:     players{vp: aClockPlayer{t: t}},
	}
	// Before a stream is open the bar shows where it was left.
	p.pl = players{}
	if got := p.at(); got != 90*time.Second {
		t.Fatalf("a player with no stream is at %v", got)
	}
	// A player whose stream is open but has no clock shows the last place a
	// tick saw, without asking the engine.
	p.pl = players{vp: aClockPlayer{t: t}}
	p.lastAt = 42 * time.Second
	if got := p.at(); got != 42*time.Second {
		t.Fatalf("a player with no clock is at %v, want the last tick's 42s", got)
	}
	// While a seek is in flight it shows where the seek went.
	p.seeking, p.seekTo = true, 300*time.Second
	if got := p.at(); got != 300*time.Second {
		t.Fatalf("a seek to 300s shows %v", got)
	}
	p.seeking = false
	// The clock answers while one runs, and the player is not asked.
	p.clock = &embyClock{}
	p.clock.pos, p.clock.read = 120*time.Second, time.Now()
	if got := p.at(); got < 120*time.Second || got > 121*time.Second {
		t.Fatalf("the bar reads %v from a clock at 120s", got)
	}
}

func TestTheClockMovesTheBarOnBetweenReadings(t *testing.T) {
	c := &embyClock{}
	c.pos, c.read = 60*time.Second, time.Now()
	// Paused: exactly where it was read.
	if got := c.at(false, 1); got != 60*time.Second {
		t.Fatalf("a paused clock reads %v", got)
	}
	// Playing: moved on by however long ago the reading was taken.
	later := c.at(true, 1)
	if later < 60*time.Second {
		t.Fatalf("a playing clock went backwards: %v", later)
	}
	// At double speed it moves twice as fast, and no reading older than one
	// interval may carry it further than that.
	c.read = time.Now().Add(-time.Hour)
	if got := c.at(true, 1); got > 60*time.Second+embyClockEvery {
		t.Fatalf("a stale reading carried the bar to %v", got)
	}
	if got := c.at(true, 2); got > 60*time.Second+2*embyClockEvery {
		t.Fatalf("a stale reading at double speed carried the bar to %v", got)
	}
}

func TestTheDockReachesEveryPage(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 16)
	cases := []struct {
		label string
		root  embyRootKind
	}{
		{"发现", embyRootDiscover},
		{"首页", embyRootHome},
		{"在看", embyRootWatching},
		{"下载", embyRootDownloads},
		{"媒体库", embyRootLibraries},
		{"搜索", embyRootSearch},
		{"收藏", embyRootFavorites},
		{"服务器", embyRootSetup},
	}
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			e.root = embyRootHome
			e.stack = nil
			tt := ui.NewTesterWith(func(c *ui.Context) {
				ui.Box(c).Size(1280, 900).Children(func() { a.embyDock(c, 900) })
			}, 1280, 900, ui.TesterOptions{})
			tt.Frame()
			if err := tt.Click(tc.label); err != nil {
				t.Fatalf("the dock has no %q: %v", tc.label, err)
			}
			tt.Frame()
			if e.root != tc.root {
				t.Fatalf("clicking %q went to %v, want %v", tc.label, e.root, tc.root)
			}
		})
	}
}

func TestHomeCarriesTheWayIntoTheEditor(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 16)
	e.home.loaded = true
	e.board = embyDefaultBoard()
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1280, 900).Children(func() { a.embyBoardView(c) })
	}, 1280, 900, ui.TesterOptions{})
	tt.Frame()
	if !tt.HasText("编辑") {
		t.Fatalf("首页 has no way into the board's controls: %q", tt.Texts())
	}
	if err := tt.Click("编辑"); err != nil {
		t.Fatalf("编辑 is not clickable: %v", err)
	}
	tt.Frame()
	if !e.boardOpen {
		t.Fatal("编辑 did not open the editor")
	}
	if !tt.HasText("换版式") {
		t.Fatalf("the editor showed no controls: %q", tt.Texts())
	}
}
