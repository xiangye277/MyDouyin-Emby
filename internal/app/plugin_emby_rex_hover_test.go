package app

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/plugin"
	"github.com/egoist/mygo/ui"
)

func rexEpisodeHoverFixture(t *testing.T, w, h int) (*pluginTestEnv, *pluginApp) {
	t.Helper()
	env, p, fake := rexPlaybackFixture(t)
	fake.episodes = []plugin.EpisodeItem{
		{ID: "a", Token: "a", Title: "S1E01", Track: "第一季", Number: 1},
		{ID: "b", Token: "b", Title: "S1E02", Track: "第一季", Number: 2, ProgressPercent: 35},
		{ID: "c", Token: "c", Title: "S2E01", Track: "第二季", Number: 1},
	}
	env.tt.SetSize(w, h)
	env.a.pluginOpenCardWithPlayback(p, plugin.CatalogCard{ID: "series", Title: "本地选集交互测试", ContentKind: "series"}, true)
	env.wait(t, "hover fixture playing", func() bool {
		return p.player != nil && p.player.detailLoaded && p.player.pl.vp != nil && !p.player.loading
	})
	if p.player.paused {
		rexPlayerClick(t, env, "播放")
	}
	stage := barTarget(t, env.tt, "播放器舞台")
	env.tt.Move(stage.X+stage.W*.3, stage.Y+stage.H*.4)
	env.tt.Frame()
	env.tt.Advance(300 * time.Millisecond)
	env.tt.Frame()
	return env, p
}

func rexEpisodeHoverOpen(t *testing.T, env *pluginTestEnv) ui.Rect {
	t.Helper()
	button := barTarget(t, env.tt, "选集")
	hoverOver(env.tt, button)
	env.tt.Advance(embyRexEpisodeHoverDelay + 10*time.Millisecond)
	env.tt.Frame()
	env.tt.Frame()
	if !env.tt.HasText("关闭选集预览") {
		t.Fatalf("hover did not reveal episode preview: %q", env.tt.Texts())
	}
	return barTarget(t, env.tt, "选集预览")
}

func rexEpisodeRightHoverPoint(t *testing.T, env *pluginTestEnv) (float32, float32) {
	t.Helper()
	stage := barTarget(t, env.tt, "播放器舞台")
	x, y := stage.X+stage.W-20, stage.Y+stage.H/2
	// This regression must never accidentally test the existing header button.
	if button, ok := env.tt.Find("选集"); ok && nearby(button, x, y, 4) {
		t.Fatal("right-edge fixture overlaps the header's episode button")
	}
	return x, y
}

func rexEpisodeRightHoverOpen(t *testing.T, env *pluginTestEnv) ui.Rect {
	t.Helper()
	x, y := rexEpisodeRightHoverPoint(t, env)
	env.tt.Move(x, y)
	env.tt.Frame()
	env.tt.Frame()
	env.tt.Advance(embyRexEpisodeHoverDelay + 10*time.Millisecond)
	env.tt.Frame()
	env.tt.Frame()
	if !env.tt.HasText("关闭选集预览") {
		t.Fatal("hovering the actual right-middle video area did not open episodes")
	}
	return barTarget(t, env.tt, "选集预览")
}

func rexEpisodeHoverExport(t *testing.T, env *pluginTestEnv, name string) {
	t.Helper()
	if dir := os.Getenv("MYEMBY_HOVER_FIXTURE_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, env.tt.Image())
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			t.Fatal("could not export local hover fixture")
		}
	}
}

func TestEmbyRexEpisodeRightHoverMoveSelectAndFit(t *testing.T) {
	for _, tc := range []struct {
		w, h int
		full bool
	}{{1280, 820, false}, {400, 480, false}, {1280, 820, true}} {
		t.Run(fmt.Sprintf("%dx%d-full=%t", tc.w, tc.h, tc.full), func(t *testing.T) {
			env, p := rexEpisodeHoverFixture(t, tc.w, tc.h)
			if tc.full {
				rexPlayerClick(t, env, "全屏")
			}
			stage := barTarget(t, env.tt, "播放器舞台")
			x, y := rexEpisodeRightHoverPoint(t, env)
			env.tt.Move(x, y)
			env.tt.Frame()
			env.tt.Advance(200 * time.Millisecond)
			env.tt.Frame()
			if env.tt.HasText("关闭选集预览") {
				t.Fatal("right-edge fly-by opened before the dwell delay")
			}
			env.tt.Advance(60 * time.Millisecond)
			env.tt.Frame()
			env.tt.Frame()
			if !env.tt.HasText("关闭选集预览") {
				t.Fatal("plain video right edge did not reveal episode preview")
			}
			panel := barTarget(t, env.tt, "选集预览")
			if p.player.drawerOpen || barTarget(t, env.tt, "播放器舞台") != stage {
				t.Fatal("right hover changed the video layout or pinned a drawer")
			}
			if panel.X < 0 || panel.Y < 0 || panel.X+panel.W > float32(tc.w)+1 || panel.Y+panel.H > float32(tc.h)+1 {
				t.Fatalf("right-hover preview escaped the viewport: %+v", panel)
			}
			rexEpisodeHoverExport(t, env, fmt.Sprintf("episode-right-hover-%dx%d-full-%t", tc.w, tc.h, tc.full))
			pl := p.player
			item := barTarget(t, env.tt, pluginEpisodeLabel(pl.episodes[1], 1))
			hoverOver(env.tt, item)
			env.tt.Advance(time.Second)
			env.tt.Frame()
			if !env.tt.HasText("关闭选集预览") {
				t.Fatal("preview closed while moving from the right edge into its list")
			}
			rexPlayerClick(t, env, pluginEpisodeLabel(pl.episodes[1], 1))
			env.wait(t, "right-hover selection reached player", func() bool {
				return pl.epIdx == 1 && pl.currentEpisodeToken() == "b" && !pl.loading && pl.pl.vp != nil
			})
			if pl.drawerOpen || env.tt.HasText("关闭选集预览") || env.a.videoFull() != tc.full {
				t.Fatal("right-hover selection changed pin/fullscreen or left its preview open")
			}
		})
	}
}

func TestEmbyRexEpisodeRightHoverLeaveDismissAndPin(t *testing.T) {
	env, p := rexEpisodeHoverFixture(t, 1280, 820)
	stage := barTarget(t, env.tt, "播放器舞台")
	rexEpisodeRightHoverOpen(t, env)
	env.tt.Move(stage.X+stage.W*.4, stage.Y+stage.H*.5)
	env.tt.Frame()
	env.tt.Advance(hoverGrace / 2)
	env.tt.Frame()
	if !env.tt.HasText("关闭选集预览") {
		t.Fatal("right-hover preview closed before its leave grace")
	}
	env.tt.Advance(hoverGrace)
	env.tt.Frame()
	env.tt.Frame()
	if env.tt.HasText("关闭选集预览") {
		t.Fatal("right-hover preview did not close after leaving edge and list")
	}
	rexEpisodeRightHoverOpen(t, env)
	paused := p.player.paused
	env.tt.Key(0, ui.KeyEscape)
	env.tt.Frame()
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if env.tt.HasText("关闭选集预览") || p.player.paused != paused || p.player.drawerOpen {
		t.Fatal("right-hover Escape reopened or changed playback")
	}
	env.tt.Move(stage.X+stage.W*.4, stage.Y+stage.H*.5)
	env.tt.Frame()
	rexEpisodeRightHoverOpen(t, env)
	rexPlayerClick(t, env, "选集")
	env.tt.Move(stage.X+20, stage.Y+stage.H*.6)
	env.tt.Frame()
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if !p.player.drawerOpen || env.tt.HasText("关闭选集预览") {
		t.Fatal("clicking the existing header did not pin after a right-edge preview")
	}
}

func TestEmbyRexEpisodeRightHoverRevealsFromHiddenHUD(t *testing.T) {
	env, p := rexEpisodeHoverFixture(t, 1280, 820)
	stage := barTarget(t, env.tt, "播放器舞台")
	env.tt.Move(stage.X+stage.W/2, stage.Y+stage.H/2)
	env.tt.Frame()
	env.tt.Advance(controlsHideAfter + time.Second)
	env.tt.Frame()
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if env.tt.HasText("选集") || env.tt.HasText("关闭选集预览") {
		t.Fatal("fixture HUD did not hide before right-edge entry")
	}
	rexEpisodeRightHoverOpen(t, env)
	if p.player.drawerOpen || barTarget(t, env.tt, "播放器舞台") != stage {
		t.Fatal("revealing from a hidden HUD resized the video")
	}
}

func TestEmbyRexEpisodeRightHoverAvoidsOtherControls(t *testing.T) {
	env, p := rexEpisodeHoverFixture(t, 1280, 820)
	stage := barTarget(t, env.tt, "播放器舞台")
	for _, point := range [][2]float32{
		{stage.X + stage.W/2, stage.Y + stage.H/2},
		{stage.X + 10, stage.Y + stage.H/2},
		{stage.X + stage.W - 10, stage.Y + 5},
		{stage.X + stage.W - 20, stage.Y + stage.H - 90},
		{stage.X + stage.W + 4, stage.Y + stage.H/2},
	} {
		env.tt.Move(point[0], point[1])
		env.tt.Frame()
		env.tt.Advance(time.Second)
		env.tt.Frame()
		if env.tt.HasText("关闭选集预览") || p.player.drawerOpen {
			t.Fatal("episode preview opened outside the right-middle picture area")
		}
	}
	// The rightmost transport/fullscreen control is not the right video edge.
	stage = barTarget(t, env.tt, "播放器舞台")
	env.tt.Move(stage.X+stage.W*.4, stage.Y+stage.H*.4)
	env.tt.Frame()
	env.tt.Frame()
	hoverOver(env.tt, barTarget(t, env.tt, "全屏"))
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if env.tt.HasText("关闭选集预览") || env.a.videoFull() {
		t.Fatal("fullscreen button hover triggered episode/fullscreen actions")
	}
	progress := barTarget(t, env.tt, "进度")
	env.tt.Press(progress.X+progress.W*.3, progress.Y+progress.H/2)
	env.tt.Frame()
	x, y := rexEpisodeRightHoverPoint(t, env)
	env.tt.Move(x, y)
	env.tt.Frame()
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if !p.player.dragging || env.tt.HasText("关闭选集预览") {
		t.Fatal("right-edge hover stole a timeline drag")
	}
	env.tt.Release(x, y)
	env.tt.Frame()
	env.tt.Frame()
	rexPlayerClick(t, env, "播放设置")
	x, y = rexEpisodeRightHoverPoint(t, env)
	env.tt.Move(x, y)
	env.tt.Frame()
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if env.tt.HasText("关闭选集预览") || !env.tt.HasText("关闭播放设置") {
		t.Fatal("right-edge hover stole playback settings")
	}
	rexPlayerDismissMenus(env)
	env.tt.Move(stage.X+stage.W*.4, stage.Y+stage.H*.4)
	env.tt.Frame()
	env.tt.Frame()
	hoverOver(env.tt, barTarget(t, env.tt, "音量"))
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if env.tt.HasText("关闭选集预览") || !env.tt.HasText("音量大小") {
		t.Fatal("volume hover was mistaken for episode hover")
	}
}

func TestEmbyRexEpisodeRightHoverRequiresPlayableSeries(t *testing.T) {
	for _, state := range []string{"single-movie", "not-open", "loading", "finished"} {
		t.Run(state, func(t *testing.T) {
			env, p := rexEpisodeHoverFixture(t, 1280, 820)
			pl := p.player
			switch state {
			case "single-movie":
				pl.card.ContentKind, pl.detail.Card.ContentKind = "movie", "movie"
				pl.episodes = pl.episodes[:1]
				// Related titles may keep the old header entry available; they
				// must not make a one-part movie eligible for edge activation.
				pl.detail.Related = []plugin.CatalogCard{{ID: "related", Title: "Another fixture"}}
			case "not-open":
				pl.pl.close()
				pl.pl = players{}
			case "loading":
				pl.loading = true
			case "finished":
				pl.finished, pl.paused = true, true
			}
			x, y := rexEpisodeRightHoverPoint(t, env)
			env.tt.Move(x, y)
			env.tt.Frame()
			env.tt.Advance(time.Second)
			env.tt.Frame()
			if env.tt.HasText("关闭选集预览") || pl.drawerOpen {
				t.Fatalf("right hover activated for %s", state)
			}
		})
	}
}

func TestEmbyRexEpisodeHoverDelayBridgeAndLeave(t *testing.T) {
	env, p := rexEpisodeHoverFixture(t, 1280, 820)
	stage := barTarget(t, env.tt, "播放器舞台")
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if p.player.drawerOpen || env.tt.HasText("关闭选集预览") {
		t.Fatal("ordinary stage hover opened the episode drawer")
	}
	button := barTarget(t, env.tt, "选集")
	hoverOver(env.tt, button)
	env.tt.Advance(100 * time.Millisecond)
	env.tt.Frame()
	env.tt.Move(stage.X+20, stage.Y+stage.H*.5)
	env.tt.Frame()
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if env.tt.HasText("关闭选集预览") {
		t.Fatal("a fly-by hover opened a delayed preview after leaving")
	}
	hoverOver(env.tt, button)
	env.tt.Advance(200 * time.Millisecond)
	env.tt.Frame()
	if env.tt.HasText("关闭选集预览") {
		t.Fatal("preview opened before the 250 ms dwell")
	}
	env.tt.Advance(60 * time.Millisecond)
	env.tt.Frame()
	env.tt.Frame()
	panel := barTarget(t, env.tt, "选集预览")
	if p.player.drawerOpen || barTarget(t, env.tt, "播放器舞台") != stage {
		t.Fatal("hover preview pinned a drawer or resized the video")
	}
	// Cross the real anchor/panel gap, then dwell in the panel longer than the
	// leave grace. All time below is the ui.Tester's deterministic clock.
	env.tt.Move(button.X+button.W/2, button.Y+button.H+4)
	env.tt.Frame()
	env.tt.Advance(hoverGrace + 100*time.Millisecond)
	env.tt.Frame()
	if !env.tt.HasText("关闭选集预览") {
		t.Fatal("preview flashed closed in the anchor-to-panel bridge")
	}
	env.tt.Move(panel.X+panel.W*.4, panel.Y+panel.H*.5)
	env.tt.Frame()
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if !env.tt.HasText("关闭选集预览") {
		t.Fatal("preview closed under the pointer")
	}
	env.tt.Move(stage.X+20, stage.Y+stage.H*.5)
	env.tt.Frame()
	env.tt.Advance(hoverGrace / 2)
	env.tt.Frame()
	if !env.tt.HasText("关闭选集预览") {
		t.Fatal("preview closed before its leave grace")
	}
	env.tt.Advance(hoverGrace)
	env.tt.Frame()
	env.tt.Frame()
	if env.tt.HasText("关闭选集预览") || p.player.drawerOpen {
		t.Fatal("temporary preview stayed after leaving")
	}
}

func TestEmbyRexEpisodeHoverSelectsRealEpisodeAndSeason(t *testing.T) {
	env, p := rexEpisodeHoverFixture(t, 1280, 820)
	pl := p.player
	rexEpisodeHoverOpen(t, env)
	rexPlayerClick(t, env, pluginEpisodeLabel(pl.episodes[1], 1))
	env.wait(t, "preview episode selected", func() bool { return pl.epIdx == 1 && !pl.loading && pl.pl.vp != nil })
	if env.tt.HasText("关闭选集预览") || pl.drawerOpen || pl.currentEpisodeToken() != "b" {
		t.Fatal("preview selection did not play the real episode and dismiss only the preview")
	}
	stage := barTarget(t, env.tt, "播放器舞台")
	hoverOver(env.tt, ui.Rect{X: stage.X + 20, Y: stage.Y + 100, W: 10, H: 10})
	rexEpisodeHoverOpen(t, env)
	rexPlayerClick(t, env, "选择播放季")
	season := barTarget(t, env.tt, "第二季")
	hoverOver(env.tt, season)
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if !env.tt.HasText("关闭选集预览") {
		t.Fatal("nested season selection lost its parent preview")
	}
	rexPlayerClick(t, env, "第二季")
	rexPlayerClick(t, env, pluginEpisodeLabel(pl.episodes[2], 2))
	env.wait(t, "second season episode selected", func() bool { return pl.epIdx == 2 && !pl.loading && pl.pl.vp != nil })
	if pl.currentEpisodeToken() != "c" || pl.drawerOpen {
		t.Fatal("season-filtered preview lost the global episode identity")
	}
}

func TestEmbyRexEpisodeHoverEscapeAndPictureClickOnlyDismiss(t *testing.T) {
	env, p := rexEpisodeHoverFixture(t, 1280, 820)
	rexPlayerClick(t, env, "全屏")
	panel := rexEpisodeHoverOpen(t, env)
	paused := p.player.paused
	env.tt.Key(0, ui.KeyEscape)
	env.tt.Frame()
	env.tt.Frame()
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if env.tt.HasText("关闭选集预览") || !env.a.videoFull() || p.player.paused != paused {
		t.Fatal("Escape reopened hover, paused playback, or left fullscreen")
	}
	stage := barTarget(t, env.tt, "播放器舞台")
	env.tt.Move(stage.X+20, stage.Y+stage.H*.6)
	env.tt.Frame()
	panel = rexEpisodeHoverOpen(t, env)
	if panel.W <= 0 {
		t.Fatal("re-armed preview has no bounds")
	}
	env.tt.ClickAt(stage.X+20, stage.Y+stage.H*.6)
	env.tt.Frame()
	env.tt.Advance(time.Second) // include the video's single-click delay
	env.tt.Frame()
	if env.tt.HasText("关闭选集预览") || !env.a.videoFull() || p.player.paused != paused {
		t.Fatal("picture click must only dismiss the preview")
	}
}

func TestEmbyRexEpisodeHoverFitsAndTouchPins(t *testing.T) {
	for _, size := range [][2]int{{1280, 820}, {400, 480}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			env, p := rexEpisodeHoverFixture(t, size[0], size[1])
			stage := barTarget(t, env.tt, "播放器舞台")
			panel := rexEpisodeHoverOpen(t, env)
			if panel.X < 0 || panel.Y < 0 || panel.X+panel.W > float32(size[0])+1 || panel.Y+panel.H > float32(size[1])+1 {
				t.Fatalf("preview escaped the viewport: %+v", panel)
			}
			if barTarget(t, env.tt, "播放器舞台") != stage || p.player.drawerOpen {
				t.Fatal("hover changed the responsive video layout")
			}
			if dir := os.Getenv("MYEMBY_HOVER_FIXTURE_DIR"); dir != "" {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("episode-hover-%dx%d.png", size[0], size[1])))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(f, env.tt.Image())
				closeErr := f.Close()
				if err != nil || closeErr != nil {
					t.Fatal("could not export local hover fixture")
				}
			}
			// A touch click pins the original side/bottom drawer, independently
			// of the desktop-only hover lifetime.
			button := barTarget(t, env.tt, "选集")
			env.tt.FingerDown(button.X+button.W/2, button.Y+button.H/2)
			env.tt.Frame()
			env.tt.FingerUp(button.X+button.W/2, button.Y+button.H/2)
			env.tt.Frame()
			env.tt.Frame()
			env.tt.Move(0, 0)
			env.tt.Advance(time.Second)
			env.tt.Frame()
			if !p.player.drawerOpen || env.tt.HasText("关闭选集预览") || !env.tt.HasText("收起侧栏") {
				t.Fatal("touch click failed to pin the existing drawer")
			}
			// Touch modality hides the transient HUD after a timeout. Move back
			// into the stage before addressing its mouse-only header control.
			env.tt.Move(stage.X+stage.W/2, stage.Y+80)
			env.tt.Frame()
			env.tt.Frame()
			rexPlayerClick(t, env, "收起选集")
			if p.player.drawerOpen || env.tt.HasText("关闭选集预览") {
				t.Fatal("unpinning immediately reopened a hover preview")
			}
		})
	}
}

func TestEmbyRexEpisodeHoverDoesNotStealDragOrSettings(t *testing.T) {
	env, p := rexEpisodeHoverFixture(t, 1280, 820)
	pl := p.player
	progress := barTarget(t, env.tt, "进度")
	button := barTarget(t, env.tt, "选集")
	env.tt.Press(progress.X+progress.W*.3, progress.Y+progress.H/2)
	env.tt.Frame()
	env.tt.Move(button.X+button.W/2, button.Y+button.H/2)
	env.tt.Frame()
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if !pl.dragging || env.tt.HasText("关闭选集预览") || pl.drawerOpen {
		t.Fatal("hover stole an active timeline drag")
	}
	env.tt.Release(button.X+button.W/2, button.Y+button.H/2)
	env.tt.Frame()
	env.tt.Frame()
	rexPlayerClick(t, env, "播放设置")
	hoverOver(env.tt, barTarget(t, env.tt, "选集"))
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if env.tt.HasText("关闭选集预览") || !env.tt.HasText("关闭播放设置") || pl.drawerOpen {
		t.Fatal("episode hover stole an already open playback menu")
	}
}
