package app

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/plugin"
)

func TestEmbyRemoteSkipRestartsAfterSuccessfulStreamReplacement(t *testing.T) {
	for _, replacement := range []string{"reopen", "failed-line-switch"} {
		t.Run(replacement, func(t *testing.T) {
			t.Setenv("MYEMBY_GATEWAY_URL", "")
			env, p, fake := rexPlaybackFixture(t)
			fake.episodes[0].Key = "S01E01"
			env.a.pluginOpenCardWithPlayback(p, plugin.CatalogCard{ID: "series", ContentKind: "series", TMDBID: "42"}, true)
			env.wait(t, "initial playback and details", func() bool {
				return p.player != nil && p.player.detailLoaded && p.player.pl.vp != nil && !p.player.loading
			})
			pl := p.player
			var calls atomic.Int32
			requests := make(chan remoteSkipRequest, 8)
			pl.remoteSkip.mu.Lock()
			pl.remoteSkip.fetcher = func(_ context.Context, req remoteSkipRequest) (embySkipMark, error) {
				calls.Add(1)
				requests <- req
				return embySkipMark{HasIntro: true, HasIntroStart: true, IntroStart: 20 * time.Second, IntroEnd: 60 * time.Second}, nil
			}
			pl.remoteSkip.mu.Unlock()
			t.Cleanup(pl.remoteSkip.cancel)
			env.a.pluginStartRemoteSkipFetch(p, pl)
			env.wait(t, "initial remote marks", func() bool { return pl.remoteSkip.status().State == "ready" })
			if calls.Load() != 1 {
				t.Fatal("initial identity lookup was duplicated")
			}
			old := env.lastVideo()
			old.setPos(35 * time.Second)
			pl.resume = 35 * time.Second
			switch replacement {
			case "reopen":
				env.a.pluginReopen(p, pl)
			case "failed-line-switch":
				old.mu.Lock()
				old.err = errors.New("fixture player rejected source")
				old.mu.Unlock()
				env.a.pluginSelectLine(p, pl, plugin.LineOption{ID: "replacement", ProviderID: "replacement", URL: "https://fixture.invalid/replacement.mp4", URLKind: "mp4"})
			}
			env.wait(t, "replacement restores remote marks", func() bool {
				return !pl.loading && pl.pl.vp != nil && pl.pl.vp != old && pl.remoteSkip.status().State == "ready" && calls.Load() == 2
			})
			mark := pl.remoteSkip.get()
			if !mark.HasIntro || !mark.HasIntroStart || mark.IntroStart != 20*time.Second || mark.IntroEnd != 60*time.Second {
				t.Fatal("replacement did not restore the real intro interval")
			}
			for range 3 {
				env.a.pluginStartRemoteSkipFetch(p, pl)
			}
			if calls.Load() != 2 {
				t.Fatal("idempotent post-open hooks repeatedly fetched the same identity")
			}
			for range 2 {
				req := <-requests
				if req.Source != "native" || req.TMDBID != "42" || req.MediaType != "tv" || req.Season != 1 || req.Episode != 1 {
					t.Fatal("reopened skip request lost the verified series/episode identity")
				}
			}
		})
	}
}
