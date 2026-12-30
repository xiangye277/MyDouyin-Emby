package app

import (
	"context"
	"errors"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/media"
	"douyin/internal/plugin"
)

func embyNativeTestStream() plugin.ResolvedStream {
	start, end, credits := int64(100000000), int64(300000000), int64(1000000000)
	return plugin.ResolvedStream{StreamURL: "https://fixture.invalid/media", EpisodeID: "ep", EpisodeToken: "ep", MediaSourceID: "version", ConnectionID: "opaque", DurationSec: 120,
		SkipMarkers: &plugin.PlaybackMarkers{EpisodeID: "ep", MediaSourceID: "version", ConnectionID: "opaque", DurationTicks: 1200000000,
			IntroStartTicks: &start, IntroEndTicks: &end, CreditsStartTicks: &credits}}
}

func TestEmbyNativeSkipBridgeScopeAndDuration(t *testing.T) {
	stream := embyNativeTestStream()
	mark, ok := embyNativeSkipMark(stream, 120*time.Second)
	if !ok || mark.Source != "emby" || !mark.HasIntroStart || mark.IntroStart != 10*time.Second || mark.IntroEnd != 30*time.Second || mark.CreditsStart != 100*time.Second {
		t.Fatal("native tick projection lost its known boundaries")
	}
	for _, mutate := range []func(*plugin.ResolvedStream){
		func(s *plugin.ResolvedStream) { s.EpisodeID = "other" },
		func(s *plugin.ResolvedStream) { s.EpisodeToken = "other" },
		func(s *plugin.ResolvedStream) { s.MediaSourceID = "other" },
		func(s *plugin.ResolvedStream) { s.ConnectionID = "other" },
		func(s *plugin.ResolvedStream) { s.ConnectionID = "" },
		func(s *plugin.ResolvedStream) { s.DurationSec = 121 },
		func(s *plugin.ResolvedStream) { s.DurationSec = math.NaN() },
		func(s *plugin.ResolvedStream) { s.SkipMarkers.DurationTicks = math.MaxInt64 },
	} {
		bad := embyNativeTestStream()
		mutate(&bad)
		if _, valid := embyNativeSkipMark(bad, 0); valid {
			t.Fatal("mismatched identity or unsafe runtime authorized native markers")
		}
	}
	mark, ok = embyNativeSkipMark(stream, 20*time.Second)
	if ok || mark.HasIntro || mark.HasCredits {
		t.Fatal("markers beyond actual runtime survived validation")
	}
	bad := embyNativeTestStream()
	*bad.SkipMarkers.IntroStartTicks = -1
	mark, ok = embyNativeSkipMark(bad, 0)
	if !ok || mark.HasIntro || !mark.HasCredits {
		t.Fatal("invalid intro damaged independent valid credits")
	}
}

func TestEmbyNativeSkipPromotesAndPreservesOneShot(t *testing.T) {
	var s remoteSkipState
	stream := embyNativeTestStream()
	scope := embyPlaybackSkipScope(stream)
	s.bindPlaybackScope(scope)
	ctx, oldRun, _ := s.startRun("public", "native")
	mark, _ := embyNativeSkipMark(stream, 0)
	s.installNative(scope, mark)
	if ctx.Err() != context.Canceled || s.finishRun("public", oldRun, embySkipMark{HasIntro: true, IntroEnd: time.Minute}, nil) {
		t.Fatal("late public result overwrote the server's markers")
	}
	if _, ok := s.takeIntro(10 * time.Second); !ok {
		t.Fatal("native intro could not be consumed")
	}
	s.installNative(scope, mark)
	if _, ok := s.takeIntro(10 * time.Second); ok || s.status().Source != "emby" {
		t.Fatal("same-version refresh reset the one-shot or its provenance")
	}
	stream.MediaSourceID = "another-version"
	stream.SkipMarkers.MediaSourceID = stream.MediaSourceID
	s.installNative(embyPlaybackSkipScope(stream), mark)
	if _, ok := s.takeIntro(10 * time.Second); !ok {
		t.Fatal("new version did not get its own one-shot")
	}
}

func TestEmbyNativeSkipProviderChangeKeepsPlaybackOneShot(t *testing.T) {
	var s remoteSkipState
	stream := embyNativeTestStream()
	scope := embyPlaybackSkipScope(stream)
	mark, _ := embyNativeSkipMark(stream, 0)
	s.bindPlaybackScope(scope)
	_, run, _ := s.startRun("public", "native")
	s.finishRun("public", run, mark, nil)
	if _, ok := s.takeIntro(10 * time.Second); !ok {
		t.Fatal("public mark was not available for the fixture")
	}
	s.installNative(scope, mark)
	if _, ok := s.takeIntro(10 * time.Second); ok {
		t.Fatal("native promotion reset an already consumed playback one-shot")
	}
	s.discardNative()
	_, run, _ = s.startRun("public-after-withdrawal", "native")
	s.finishRun("public-after-withdrawal", run, mark, nil)
	if _, ok := s.takeIntro(10 * time.Second); ok {
		t.Fatal("provider fallback reset the same playback one-shot")
	}
}

func TestEmbyNativeSkipWorksWithoutPublicIdentityOrNetwork(t *testing.T) {
	a := &app{embyPublicSkipOff: true}
	p := &pluginApp{id: "emby"}
	pl := &pluginPlayer{stream: embyNativeTestStream(), pl: players{vp: &fakeHGVideoPlayer{dur: 120 * time.Second}}}
	defer pl.remoteSkip.cancel()
	var calls atomic.Int32
	pl.remoteSkip.fetcher = func(context.Context, remoteSkipRequest) (embySkipMark, error) {
		calls.Add(1)
		return embySkipMark{}, nil
	}
	a.pluginStartRemoteSkipFetch(p, pl)
	if status := pl.remoteSkip.status(); status.Source != "emby" || status.State != "ready" || !status.Mark.HasIntroStart || calls.Load() != 0 {
		t.Fatal("native markers depended on TMDB, season identity or enabled public HTTP")
	}
	pl.stream.SkipMarkers = nil
	a.pluginStartRemoteSkipFetch(p, pl)
	if status := pl.remoteSkip.status(); status.State != "disabled" || status.HasIntro || status.HasCredits || calls.Load() != 0 {
		t.Fatal("withdrawn native markers were retained or public-off was ignored")
	}
}

func TestEmbyNativeSkipDoesNotFetchBeforeActualPlayback(t *testing.T) {
	for _, phase := range []string{"details", "loading", "not-opened"} {
		t.Run(phase, func(t *testing.T) {
			a, p := &app{}, &pluginApp{id: "emby"}
			pl := &pluginPlayer{card: plugin.CatalogCard{ContentKind: "movie", TMDBID: "42"}, stream: embyNativeTestStream(), pl: players{vp: &fakeHGVideoPlayer{dur: 120 * time.Second}}}
			defer pl.remoteSkip.cancel()
			switch phase {
			case "details":
				pl.detailOnly = true
			case "loading":
				pl.loading = true
			case "not-opened":
				pl.pl.vp = nil
			}
			var calls atomic.Int32
			pl.remoteSkip.fetcher = func(context.Context, remoteSkipRequest) (embySkipMark, error) {
				calls.Add(1)
				return embySkipMark{}, nil
			}
			a.pluginStartRemoteSkipFetch(p, pl)
			if calls.Load() != 0 || pl.remoteSkip.status().State != "idle" {
				t.Fatal("unopened detail/stream started or installed playback markers")
			}
		})
	}
}

func TestEmbyPublicSkipVersionChangeRejectsOldResponse(t *testing.T) {
	a, p := &app{}, &pluginApp{id: "emby"}
	pl := &pluginPlayer{card: plugin.CatalogCard{ContentKind: "movie", TMDBID: "42"}, stream: embyNativeTestStream(), pl: players{vp: &fakeHGVideoPlayer{dur: 120 * time.Second}}}
	pl.stream.SkipMarkers = nil
	defer pl.remoteSkip.cancel()
	firstCtx := make(chan context.Context, 1)
	finish := make(chan struct{})
	returned := make(chan struct{})
	var calls atomic.Int32
	pl.remoteSkip.fetcher = func(ctx context.Context, _ remoteSkipRequest) (embySkipMark, error) {
		if calls.Add(1) == 1 {
			firstCtx <- ctx
			<-finish
			close(returned)
			return embySkipMark{HasIntro: true, HasIntroStart: true, IntroEnd: 80 * time.Second}, nil
		}
		return embySkipMark{HasIntro: true, HasIntroStart: true, IntroEnd: 40 * time.Second}, nil
	}
	a.pluginStartRemoteSkipFetch(p, pl)
	var ctx context.Context
	select {
	case ctx = <-firstCtx:
	case <-time.After(5 * time.Second):
		t.Fatal("mock did not start")
	}
	pl.stream.MediaSourceID = "another-version"
	a.pluginStartRemoteSkipFetch(p, pl)
	if ctx.Err() != context.Canceled {
		t.Fatal("switching version did not cancel public lookup")
	}
	if status := waitRemoteSkip(t, &pl.remoteSkip); status.Mark.IntroEnd != 40*time.Second || calls.Load() != 2 {
		t.Fatal("new version reused the old public lookup")
	}
	close(finish)
	<-returned
	// The old run cannot publish even after its provider ignored cancellation.
	pl.remoteSkip.mu.RLock()
	run, key := pl.remoteSkip.run, pl.remoteSkip.key
	pl.remoteSkip.mu.RUnlock()
	if pl.remoteSkip.finishRun(key, run-1, embySkipMark{HasIntro: true, IntroEnd: 80 * time.Second}, nil) {
		t.Fatal("old version published after cancellation")
	}
}

func TestEmbyNativePlayerFlowInitialFallbackAndUnmarkedSwitch(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		name := "initial"
		if fallback {
			name = "automatic-fallback"
		}
		t.Run(name, func(t *testing.T) {
			env, p, fake := rexPlaybackFixture(t)
			env.a.embyPublicSkipOff = true
			first := embyNativeTestStream()
			first.StreamURL, first.ProviderID, first.PlaySessionID = "version-a.mp4", "a", "session-a"
			first.EpisodeID, first.EpisodeToken = "a", "a"
			first.SkipMarkers.EpisodeID = "a"
			start, end, credits := int64(50*10000000), int64(80*10000000), int64(160*10000000)
			secondMarks := &plugin.PlaybackMarkers{EpisodeID: "a", MediaSourceID: "version-b", ConnectionID: first.ConnectionID, DurationTicks: 180 * 10000000,
				IntroStartTicks: &start, IntroEndTicks: &end, CreditsStartTicks: &credits}
			first.Lines = []plugin.LineOption{
				{ID: "a", ProviderID: "a", Label: "Version A", URL: first.StreamURL, URLKind: "mp4", MediaSourceID: first.MediaSourceID, PlaySessionID: first.PlaySessionID, DurationSec: first.DurationSec, SkipMarkers: first.SkipMarkers},
				{ID: "b", ProviderID: "b", Label: "Version B", URL: "version-b.mp4", URLKind: "mp4", MediaSourceID: "version-b", PlaySessionID: "session-b", DurationSec: 180, SkipMarkers: secondMarks},
			}
			fake.mu.Lock()
			fake.stream = first
			fake.mu.Unlock()
			env.a.openPluginStream = func(_ context.Context, raw string, _ media.StreamOptions, _ bool) (players, error) {
				if fallback && raw == "version-a.mp4" {
					return players{}, errors.New("fixture version A unavailable")
				}
				duration := 120 * time.Second
				if raw == "version-b.mp4" {
					duration = 180 * time.Second
				} else if raw == "unmarked.mp4" {
					duration = 240 * time.Second
				}
				video := newFakePluginClockVideo(duration)
				env.mu.Lock()
				env.streams = append(env.streams, raw)
				env.videos = append(env.videos, video)
				env.mu.Unlock()
				return players{vp: video}, nil
			}
			env.a.pluginOpenCardWithPlayback(p, plugin.CatalogCard{ID: "series", ContentKind: "series"}, true)
			env.wait(t, "native selected source markers", func() bool {
				return p.player != nil && !p.player.loading && p.player.pl.vp != nil && p.player.remoteSkip.status().Source == "emby"
			})
			pl := p.player
			wantSource, wantSession, wantDuration, wantIntro := first.MediaSourceID, "session-a", float64(120), 30*time.Second
			if fallback {
				wantSource, wantSession, wantDuration, wantIntro = "version-b", "session-b", 180, 80*time.Second
			}
			if pl.stream.MediaSourceID != wantSource || pl.stream.PlaySessionID != wantSession || pl.stream.DurationSec != wantDuration || pl.remoteSkip.get().IntroEnd != wantIntro {
				t.Fatal("successful player open did not migrate its exact source/session/runtime/markers")
			}
			env.a.pluginSelectLine(p, pl, plugin.LineOption{ID: "unmarked", ProviderID: "unmarked", Label: "Unmarked version", URL: "unmarked.mp4", URLKind: "mp4", MediaSourceID: "version-c", PlaySessionID: "session-c", DurationSec: 240})
			env.wait(t, "unmarked version clears old markers", func() bool {
				return !pl.loading && pl.stream.MediaSourceID == "version-c" && pl.remoteSkip.status().State == "disabled"
			})
			if pl.stream.SkipMarkers != nil || pl.stream.DurationSec != 240 || pl.stream.PlaySessionID != "session-c" || pl.remoteSkip.get().HasIntro || pl.remoteSkip.get().HasCredits {
				t.Fatal("manual unmarked version retained the previous source's native markers")
			}
		})
	}
}
