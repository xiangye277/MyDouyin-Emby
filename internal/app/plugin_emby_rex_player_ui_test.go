package app

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func rexPlayerClick(t *testing.T, env *pluginTestEnv, label string) {
	t.Helper()
	if err := env.tt.Click(label); err != nil {
		t.Fatal(err)
	}
	env.tt.Frame()
	env.tt.Frame()
}

func rexPlayerDismissMenus(env *pluginTestEnv) {
	// Native popovers unwind one nesting level per Escape. Never send an
	// extra key after the last menu, which would leave full screen/player.
	for i := 0; i < 4 && len(env.a.bar().showing) > 0; i++ {
		env.tt.Key(0, ui.KeyEscape)
		env.tt.Move(0, 0)
		env.tt.Frame()
		env.tt.Frame()
	}
}

// Open the production Rex menu through the same two hit-tested controls a
// user follows. This helper must not silently make a hidden picker visible.
func rexPlayerOpenSubtitleMenu(t *testing.T, env *pluginTestEnv) {
	t.Helper()
	stage := barTarget(t, env.tt, "播放器舞台")
	env.tt.Move(stage.X+stage.W*.4, stage.Y+stage.H*.35)
	env.tt.Frame()
	env.tt.Advance(300 * time.Millisecond)
	env.tt.Frame()
	if !env.tt.HasText("关闭播放设置") {
		rexPlayerClick(t, env, "播放设置")
	}
	for _, label := range []string{"字幕：字幕", "字幕：字幕关", "字幕：AI 字幕"} {
		if env.tt.HasText(label) {
			rexPlayerClick(t, env, label)
			return
		}
	}
	t.Fatalf("Rex settings has no subtitle control: %q", env.tt.Texts())
}

// Scroll the real settings viewport rather than clicking a clipped element.
func rexPlayerSettingsTarget(t *testing.T, env *pluginTestEnv, label string, w, h int) ui.Rect {
	t.Helper()
	for attempt := 0; attempt < 12; attempt++ {
		r := barTarget(t, env.tt, label)
		viewport := barTarget(t, env.tt, "播放设置选项")
		top, bottom := viewport.Y, viewport.Y+viewport.H
		if r.Y >= top-1 && r.Y+r.H <= bottom+1 {
			if r.X < 0 || r.X+r.W > float32(w) || r.Y < 0 || r.Y+r.H > float32(h) {
				t.Fatalf("%dx%d settings %s outside window: %v", w, h, label, r)
			}
			return r
		}
		dy := float32(44)
		if r.Y < top {
			dy = -44
		}
		env.tt.Scroll(viewport.X+viewport.W/2, top+viewport.H/2, 0, dy)
		env.tt.Frame()
		env.tt.Frame()
	}
	t.Fatalf("settings %s could not be scrolled into view", label)
	return ui.Rect{}
}

func TestEmbyRexPlayerUISeekTracksSpeedVolumeAndLine(t *testing.T) {
	subs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("1\n00:03:00,000 --> 00:04:00,000\nRex 实际字幕选择\n"))
	}))
	defer subs.Close()
	env, p, fake := rexPlaybackFixture(t)
	fake.mu.Lock()
	fake.stream.Subtitles = []plugin.SubtitleTrack{{ID: "zh", Label: "测试中文", Lang: "zh-Hans", Format: "srt", URL: subs.URL, Default: true}}
	fake.mu.Unlock()
	env.a.pluginOpenCardWithPlayback(p, plugin.CatalogCard{ID: "series", ContentKind: "series"}, true)
	pl := p.player
	env.wait(t, "Rex playback", func() bool { return pl.pl.vp != nil && !pl.loading && pl.detailLoaded })
	if !pl.paused {
		rexPlayerClick(t, env, "暂停")
	}
	progress := barTarget(t, env.tt, "进度")
	y := progress.Y + progress.H/2
	env.tt.Press(progress.X+progress.W*.25, y)
	env.tt.Frame()
	env.tt.Move(progress.X+progress.W*.5, y)
	env.tt.Frame()
	if !pl.dragging || !env.tt.HasText("12:00 / 24:00") {
		t.Fatalf("seek preview did not update: dragging=%v texts=%q", pl.dragging, env.tt.Texts())
	}
	env.tt.Release(progress.X+progress.W*.5, y)
	env.tt.Frame()
	if pl.dragging || math.Abs(env.lastVideo().Position().Seconds()-720) > .1 {
		t.Fatalf("seek drag did not reach media: %v", env.lastVideo().Position())
	}
	env.tt.ClickAt(progress.X+progress.W*185/1440, y)
	env.tt.Frame()
	if math.Abs(env.lastVideo().Position().Seconds()-185) > .1 {
		t.Fatalf("seek click did not reach media: %v", env.lastVideo().Position())
	}

	rexPlayerClick(t, env, "播放设置")
	rexPlayerClick(t, env, "字幕：字幕")
	rexPlayerClick(t, env, "关闭字幕")
	if !pl.subOff || pl.subIdx != -1 {
		t.Fatal("the settings subtitle control did not disable native subtitles")
	}
	rexPlayerClick(t, env, "字幕：字幕关")
	rexPlayerClick(t, env, "测试中文")
	env.wait(t, "selected subtitle rendered", func() bool { return env.tt.HasText("Rex 实际字幕选择") })
	subtitle := barTarget(t, env.tt, "Rex 实际字幕选择")
	if subtitle.Y+subtitle.H >= barTarget(t, env.tt, "进度").Y {
		t.Fatal("visible subtitles overlap the transport seek bar")
	}
	rexPlayerClick(t, env, "音轨")
	rexPlayerClick(t, env, "配音音轨")
	env.wait(t, "audio stream changed", func() bool { return pl.activeAudioID == "second" && env.lastStreamURL() == "dub.mp4" && !pl.loading })
	if !pl.paused || math.Abs(env.lastVideo().Position().Seconds()-185) > .1 {
		t.Fatal("audio selection lost the pause state or position")
	}
	rexPlayerClick(t, env, "倍速：倍速")
	rexPlayerClick(t, env, "1.5x")
	vp := env.lastVideo()
	vp.mu.Lock()
	speed := vp.speed
	vp.mu.Unlock()
	if speed != 1.5 || env.a.speedOf(p.mode()) != 1.5 {
		t.Fatalf("speed selection did not reach player: %v", speed)
	}
	rexPlayerClick(t, env, "切换线路")
	rexPlayerClick(t, env, "备用线路")
	env.wait(t, "alternate line selected", func() bool { return env.lastStreamURL() == "alternate.mp4" && !pl.loading && pl.switchingLineKey == "" })
	if !pl.paused || math.Abs(env.lastVideo().Position().Seconds()-185) > .1 {
		t.Fatal("source selection lost the pause state or position")
	}

	// Closing the nested settings via the picture must not also toggle play.
	stage := barTarget(t, env.tt, "播放器舞台")
	env.tt.ClickAt(stage.X+stage.W*.25, stage.Y+stage.H*.35)
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if !pl.paused || env.tt.HasText("关闭播放设置") {
		t.Fatal("picture click did not only dismiss the settings")
	}
	env.a.setVolume(.35, false)
	volume := barTarget(t, env.tt, "音量")
	hoverOver(env.tt, volume)
	env.tt.Wheel(volume.X+volume.W/2, volume.Y+volume.H/2, 0, -40)
	env.tt.Frame()
	vp = env.lastVideo()
	vp.mu.Lock()
	gotVolume := vp.vol
	vp.mu.Unlock()
	if math.Abs(gotVolume-.40) > .001 || pl.epIdx != 0 {
		t.Fatalf("volume wheel leaked to episode navigation or media: volume=%v episode=%d", gotVolume, pl.epIdx)
	}
	slider := barTarget(t, env.tt, "音量大小")
	env.tt.ClickAt(slider.X+slider.W/2, slider.Y+slider.H*.85)
	env.tt.Frame()
	vp.mu.Lock()
	gotVolume = vp.vol
	vp.mu.Unlock()
	if gotVolume >= .4 {
		t.Fatal("volume slider click did not reach media")
	}
	rexPlayerDismissMenus(env)
	rexPlayerClick(t, env, "下一集")
	env.wait(t, "next episode", func() bool { return pl.epIdx == 1 && !pl.loading })
	rexPlayerClick(t, env, "上一集")
	env.wait(t, "previous episode", func() bool { return pl.epIdx == 0 && !pl.loading })
}

func TestEmbyRexPlayerUIHUDSettingsAndEscape(t *testing.T) {
	env, p, _ := rexPlaybackFixture(t)
	env.a.pluginOpenCardWithPlayback(p, plugin.CatalogCard{ID: "series", ContentKind: "series"}, true)
	pl := p.player
	env.wait(t, "Rex playing", func() bool { return pl.pl.vp != nil && !pl.loading })
	if pl.paused {
		rexPlayerClick(t, env, "播放")
	}
	stage := barTarget(t, env.tt, "播放器舞台")
	env.tt.Move(stage.X+stage.W/2, stage.Y+stage.H/2)
	env.tt.Frame()
	env.tt.Advance(controlsHideAfter + time.Second)
	env.tt.Frame()
	env.tt.Advance(time.Second)
	env.tt.Frame()
	if env.tt.HasText("播放设置") || env.tt.HasText("返回") {
		t.Fatal("idle playing HUD did not hide the header and transport together")
	}
	env.tt.Move(stage.X+stage.W/2+20, stage.Y+stage.H/2)
	env.tt.Frame()
	env.tt.Advance(300 * time.Millisecond)
	env.tt.Frame()
	rexPlayerClick(t, env, "播放设置")
	env.tt.Move(0, 0)
	env.tt.Advance(controlsHideAfter + time.Second)
	env.tt.Frame()
	if !env.tt.HasText("关闭播放设置") || !env.tt.HasText("进度") {
		t.Fatal("open settings did not pin the HUD")
	}
	rexPlayerDismissMenus(env)
	if p.player != pl || env.tt.HasText("关闭播放设置") {
		t.Fatal("Escape should dismiss settings without leaving playback")
	}
	env.tt.Move(stage.X+20, stage.Y+20)
	env.tt.Frame()
	rexPlayerClick(t, env, "全屏")
	rexPlayerClick(t, env, "播放设置")
	rexPlayerClick(t, env, "倍速：倍速")
	env.tt.Key(0, ui.KeyEscape)
	env.tt.Frame()
	env.tt.Frame()
	if !env.a.videoFull() || pl.speedOpen {
		t.Fatal("first Escape should close the nested speed menu, not full screen")
	}
	rexPlayerDismissMenus(env)
	if !env.a.videoFull() || env.tt.HasText("关闭播放设置") || pl.speedOpen {
		t.Fatalf("Escape must close settings before leaving full screen: full=%v settings=%v speed=%v", env.a.videoFull(), env.tt.HasText("关闭播放设置"), pl.speedOpen)
	}
	env.tt.Key(0, ui.KeyEscape)
	env.tt.Frame()
	env.tt.Frame()
	if env.a.enlarged() || p.player != pl {
		t.Fatal("Escape after menus must leave full screen, not the player")
	}
}

func TestEmbyRexPlayerUITransportSafeArea(t *testing.T) {
	for _, w := range []float32{280, 400, 519, 520, 900} {
		want := float32(70)
		if w < 520 {
			want = 94
		}
		if got := embyRexTransportHeight(w, false); got != want {
			t.Fatalf("width %.0f: control height %v, want %v", w, got, want)
		}
		if embyRexTransportHeight(w, true) != 52 {
			t.Fatal("live transport reserved a seek bar that does not exist")
		}
	}
}

func TestEmbyRexPlayerUINarrowSettingsActions(t *testing.T) {
	for _, size := range [][2]int{{680, 520}, {400, 480}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			env, p, _ := rexPlaybackFixture(t)
			env.a.pluginOpenCardWithPlayback(p, plugin.CatalogCard{ID: "series", ContentKind: "series"}, true)
			pl := p.player
			env.wait(t, "narrow player", func() bool { return pl.pl.vp != nil && !pl.loading && pl.detailLoaded })
			if !pl.paused {
				rexPlayerClick(t, env, "暂停")
			}
			env.tt.SetSize(size[0], size[1])
			pl.drawerOpen = true
			env.tt.Frame()
			env.tt.Frame()
			for _, control := range []struct{ button, item string }{
				{"字幕：字幕", "关闭字幕"}, {"音轨", "配音音轨"}, {"切换线路", "备用线路"}, {"倍速：倍速", "1.5x"},
			} {
				rexPlayerClick(t, env, "播放设置")
				r := rexPlayerSettingsTarget(t, env, control.button, size[0], size[1])
				env.tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
				env.tt.Frame()
				env.tt.Frame()
				item := barTarget(t, env.tt, control.item)
				if item.X < 0 || item.Y < 0 || item.X+item.W > float32(size[0]) || item.Y+item.H > float32(size[1]) {
					t.Fatalf("%s submenu outside window: %v", control.item, item)
				}
				rexPlayerClick(t, env, control.item)
				switch control.item {
				case "关闭字幕":
					if !pl.subOff {
						t.Fatal("narrow subtitle choice did not reach the player")
					}
				case "配音音轨":
					env.wait(t, "narrow audio choice", func() bool { return pl.activeAudioID == "second" && env.lastStreamURL() == "dub.mp4" && !pl.loading })
				case "备用线路":
					env.wait(t, "narrow source choice", func() bool { return env.lastStreamURL() == "alternate.mp4" && !pl.loading })
				case "1.5x":
					if env.a.speedOf(p.mode()) != 1.5 {
						t.Fatal("narrow speed choice did not reach the player")
					}
				}
				rexPlayerDismissMenus(env)
			}
		})
	}
}

func TestEmbyRexPlayerUIErrorBackAndStateLifetime(t *testing.T) {
	env, p, _ := rexPlaybackFixture(t)
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "series", ContentKind: "series"})
	env.wait(t, "detail", func() bool { return p.player.detailLoaded })
	pl, page := p.player, p.top()
	env.a.pluginPlayEpisodeFor(p, 0)
	env.wait(t, "player", func() bool { return pl.pl.vp != nil && !pl.loading })
	rexPlayerClick(t, env, "播放设置")
	rexPlayerClick(t, env, "音轨")
	env.a.pluginPopFor(p)
	env.tt.Frame()
	if !pl.detailOnly || p.top() != page {
		t.Fatal("return did not keep the originating detail")
	}
	env.a.pluginPlayEpisodeFor(p, 0)
	env.wait(t, "same detail reopened", func() bool { return pl.pl.vp != nil && !pl.loading })
	if env.tt.HasText("关闭播放设置") || pl.audioMenuOpen {
		t.Fatal("stage-local settings leaked across returning to details")
	}
	pl.errMsg = "测试播放错误"
	env.tt.Frame()
	if !env.tt.HasText("测试播放错误") {
		t.Fatal("missing error overlay")
	}
	// This is an actual hit-tested click: the error's full-stage overlay must
	// not cover the header that replaced the old outside-stage Back button.
	rexPlayerClick(t, env, "返回")
	if !pl.detailOnly || p.player != pl || p.top() != page || pl.pl.vp != nil {
		t.Fatal("error overlay swallowed Back or lost the originating detail")
	}
}
