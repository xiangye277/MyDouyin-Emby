package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"douyin/internal/plugin"
	"github.com/egoist/mygo/ui"
)

func rexProgressFixture(t *testing.T) (*pluginTestEnv, *pluginApp, *fakeEmbyDesktopPlugin) {
	d := plugin.WorkDetail{Card: plugin.CatalogCard{ID: "series", Title: "进度管理测试", ContentKind: "series"}}
	return rexCompleteDetailFixture(t, d, []plugin.EpisodeItem{{ID: "a", Token: "a", Number: 1, Title: "第一集", Track: "第一季", DurationSec: 300, Description: "第一集真实简介"}, {ID: "b", Token: "b", Number: 2, Title: "第二集", Track: "第一季", Watched: true, DurationSec: 600}, {ID: "c", Token: "c", Number: 1, Title: "第二季第一集", Track: "第二季"}})
}
func TestEmbyRexProgressDraftSaveAndClose(t *testing.T) {
	env, p, fake := rexProgressFixture(t)
	pl := p.player
	rexCompleteDetailClick(t, env, pl, "更多详情操作", 820)
	clickEmbySecondary(t, env, "追剧进度")
	if pl.rexProgress == nil || !pl.rexProgress.open {
		t.Fatal("progress editor did not open")
	}
	if env.tt.HasText("保存中…") {
		t.Fatal("unchanged draft was falsely shown as saving")
	}
	if save, ok := env.tt.AccessByRole(ui.RoleButton, "保存进度"); !ok || !save.Disabled {
		t.Fatal("unchanged draft should have a disabled, clearly named save button")
	}
	clickEmbySecondary(t, env, "全选")
	fake.mu.Lock()
	n := len(fake.interactCalls)
	fake.mu.Unlock()
	if n != 0 || pl.episodes[0].Watched {
		t.Fatal("draft edits wrote to server before save")
	}
	clickEmbySecondary(t, env, "关闭追剧进度")
	if pl.episodes[0].Watched || !pl.detailOnly {
		t.Fatal("closing draft changed watched or playback state")
	}
	rexCompleteDetailClick(t, env, pl, "更多详情操作", 820)
	clickEmbySecondary(t, env, "追剧进度")
	clickEmbySecondary(t, env, "全选")
	clickEmbySecondary(t, env, "保存进度")
	env.wait(t, "progress saved", func() bool { return !pl.rexProgress.busy && pl.rexProgress.succeeded == 1 })
	if !pl.episodes[0].Watched || !pl.episodes[1].Watched || pl.episodes[2].Watched {
		t.Fatal("save did not affect only changed episodes of selected season")
	}
	fake.mu.Lock()
	calls := append([]fakeEmbyInteractCall(nil), fake.interactCalls...)
	resolves := len(fake.resolveCalls)
	fake.mu.Unlock()
	if len(calls) != 1 || calls[0].WorkID != "a" || calls[0].Action != plugin.InteractWatched || !calls[0].On || resolves != 0 || env.lastVideo() != nil {
		t.Fatalf("incorrect episode update: %+v", calls)
	}
	if _, ok := p.hist.Get("series"); ok {
		t.Fatal("marking watched invented a playback history record")
	}
	clickEmbySecondary(t, env, "关闭追剧进度")
	if p.player != pl || !pl.detailOnly {
		t.Fatal("progress dialog close lost detail")
	}
}

type rexProgressFailFake struct {
	*fakeEmbyDesktopPlugin
	failID  string
	gate    chan struct{}
	started chan struct{}
}

func (f *rexProgressFailFake) Interact(ctx context.Context, id, action string, on bool) error {
	if f.started != nil {
		select {
		case f.started <- struct{}{}:
		default:
		}
	}
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := f.fakeEmbyDesktopPlugin.Interact(ctx, id, action, on); err != nil {
		return err
	}
	if id == f.failID {
		return errors.New("unsafe fixture url must never reach UI https://secret.invalid?token=x")
	}
	return nil
}
func TestEmbyRexProgressPartialFailureCanRetry(t *testing.T) {
	env, p, base := rexProgressFixture(t)
	pl := p.player
	pl.episodes[1].Watched = false
	pl.episodes[0].PositionSec = 123
	pl.episodes[0].ProgressPercent = 41
	f := &rexProgressFailFake{fakeEmbyDesktopPlugin: base, failID: "b"}
	rexMediaInstallFake(env, p, f)
	env.a.embyRexOpenProgress(p, pl)
	s := pl.rexProgress
	for id := range s.draft {
		s.draft[id] = true
	}
	env.a.embyRexSaveProgress(p, pl, s)
	env.wait(t, "partial progress result", func() bool { return !s.busy })
	if s.succeeded != 1 || s.failed != 1 || !pl.episodes[0].Watched || pl.episodes[1].Watched || len(embyRexProgressChanges(pl, s)) != 1 {
		t.Fatal("partial update pretended all episodes succeeded")
	}
	if pl.episodes[0].PositionSec != 123 || pl.episodes[0].ProgressPercent != 41 {
		t.Fatal("watched update invented or erased playback position")
	}
	if env.tt.HasText("secret.invalid") {
		t.Fatal("raw interaction error exposed a URL")
	}
	f.failID = ""
	env.a.embyRexSaveProgress(p, pl, s)
	env.wait(t, "failed item retry", func() bool { return !s.busy && s.succeeded == 1 })
	base.mu.Lock()
	defer base.mu.Unlock()
	if len(base.interactCalls) != 3 || base.interactCalls[2].WorkID != "b" {
		t.Fatal("retry resubmitted already successful episodes")
	}
}
func TestEmbyRexProgressCancelAndAccountGuard(t *testing.T) {
	for _, accountChange := range []bool{false, true} {
		t.Run(fmt.Sprint(accountChange), func(t *testing.T) {
			env, p, base := rexProgressFixture(t)
			pl := p.player
			pl.episodes[1].Watched = false
			f := &rexProgressFailFake{fakeEmbyDesktopPlugin: base, gate: make(chan struct{}), started: make(chan struct{}, 1)}
			rexMediaInstallFake(env, p, f)
			env.a.embyRexOpenProgress(p, pl)
			s := pl.rexProgress
			for id := range s.draft {
				s.draft[id] = true
			}
			env.a.embyRexSaveProgress(p, pl, s)
			env.wait(t, "first update dispatched", func() bool { return len(f.started) > 0 })
			if accountChange {
				p.rexAccountGen++
				env.tt.Frame()
			} else {
				embyRexStopProgress(s)
			}
			close(f.gate)
			env.tt.Frame()
			if s.busy || pl.episodes[0].Watched || pl.episodes[1].Watched {
				t.Fatal("cancelled or old-account result mutated current progress")
			}
			base.mu.Lock()
			n := len(base.interactCalls)
			base.mu.Unlock()
			if n > 1 {
				t.Fatal("cancellation dispatched remaining updates")
			}
		})
	}
}

func TestEmbyRexProgressAndSourceControlsAtNarrowWidths(t *testing.T) {
	env, p, _ := rexProgressFixture(t)
	pl := p.player
	for _, size := range [][2]int{{1280, 820}, {640, 720}, {400, 480}} {
		env.tt.SetSize(size[0], size[1])
		env.a.embyRexOpenProgress(p, pl)
		env.tt.Frame()
		for _, label := range []string{"关闭追剧进度", "全选", "取消全选", "保存进度"} {
			node, ok := env.tt.AccessByRole(ui.RoleButton, label)
			if !ok || node.Bounds.W <= 0 || node.Bounds.H <= 0 || node.Bounds.X < 0 || node.Bounds.X+node.Bounds.W > float32(size[0]) || node.Bounds.Y < 0 || node.Bounds.Y+node.Bounds.H > float32(size[1]) {
				t.Fatalf("%v: clipped progress control %s: %+v", size, label, node)
			}
		}
		clickEmbySecondary(t, env, "关闭追剧进度")
	}
}
func TestEmbyRexDetailEpisodeRangesAndDescriptions(t *testing.T) {
	episodes := []plugin.EpisodeItem{}
	for i := 1; i <= 65; i++ {
		episodes = append(episodes, plugin.EpisodeItem{ID: fmt.Sprint(i), Token: fmt.Sprint(i), Number: i, Track: "第一季", Title: fmt.Sprintf("单集%02d", i), Description: fmt.Sprintf("简介%02d", i)})
	}
	env, p, fake := rexCompleteDetailFixture(t, plugin.WorkDetail{Card: plugin.CatalogCard{ID: "long", Title: "长剧", ContentKind: "series"}}, episodes)
	pl := p.player
	env.tt.SetSize(1280, 1000)
	env.tt.Frame()
	rexCompleteDetailClick(t, env, pl, "区间 31–60", 1000)
	if !env.tt.HasText("单集31") || !env.tt.HasText("简介31") {
		t.Fatal("episode range lost overview or start episode")
	}
	if _, ok := env.tt.AccessByRole(ui.RoleButton, "单集01"); ok {
		t.Fatal("old range episode button remained")
	}
	if pl.epIdx != 0 {
		t.Fatal("browsing a range changed the play target")
	}
	rexCompleteDetailClick(t, env, pl, "区间 61–65", 1000)
	if !env.tt.HasText("单集65") {
		t.Fatal("last partial range lost final episode")
	}
	rexCompleteDetailClick(t, env, pl, "定位当前集", 1000)
	if _, ok := env.tt.AccessByRole(ui.RoleButton, "单集01"); !ok {
		t.Fatal("locate did not return to current episode's range")
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.resolveCalls) != 0 {
		t.Fatal("range browsing resolved playback")
	}
	if got := fmt.Sprint(embyRexDetailRange([]int{7, 9, 11}, 100, 2)); !strings.Contains(got, "11") {
		t.Fatal("range clamp lost global indices")
	}
}
