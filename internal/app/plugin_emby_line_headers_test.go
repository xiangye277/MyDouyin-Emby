package app

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"douyin/internal/media"
	"douyin/internal/plugin"
)

type lineHeaderFallbackPlugin struct {
	plugin.Instance
	headers map[string]string
}

func (f *lineHeaderFallbackPlugin) ResolveLine(context.Context, string) (plugin.LineOption, error) {
	return plugin.LineOption{}, plugin.ErrUnsupported
}

func (f *lineHeaderFallbackPlugin) ResolvePlayable(_ context.Context, token, preference string) (plugin.ResolvedStream, error) {
	return plugin.ResolvedStream{
		StreamURL: "https://fixture.invalid/fresh.m3u8", URLKind: "hls", Transcoded: true,
		ProviderID: preference, EpisodeToken: token, Headers: maps.Clone(f.headers),
	}, nil
}

func TestPluginLineFallbackRetainsFreshHeaders(t *testing.T) {
	for _, fresh := range []map[string]string{{"Authorization": "Bearer fixture-new", "X-Fixture": "present"}, nil} {
		t.Run(map[bool]string{true: "replace", false: "clear"}[len(fresh) > 0], func(t *testing.T) {
			r := newPluginLineRig(t, true, func(string) string { return "ok" })
			r.settle("initial player", func() bool { return r.pl().pl.vp != nil && !r.pl().loading })
			pl := r.pl()
			pl.stream.Headers = map[string]string{"Authorization": "Bearer fixture-old"}
			resolver := &lineHeaderFallbackPlugin{Instance: r.p.inst, headers: fresh}
			r.p.inst = resolver
			opened := make(chan media.StreamOptions, 1)
			r.a.openPluginStream = func(_ context.Context, _ string, opts media.StreamOptions, _ bool) (players, error) {
				opened <- opts
				return players{vp: newFakePluginClockVideo(time.Minute)}, nil
			}
			line := plugin.LineOption{ID: "fresh", ProviderID: "fresh", URL: "resolve://fixture", ResolveRequired: true}
			r.a.pluginSelectLine(r.p, pl, line)
			r.settle("fallback opened", func() bool { return !pl.loading && pl.stream.ProviderID == "fresh" })
			select {
			case opts := <-opened:
				if !maps.Equal(opts.Headers, fresh) || !maps.Equal(pl.stream.Headers, fresh) {
					t.Fatal("ResolveLine fallback lost or retained stale headers")
				}
			default:
				t.Fatal("fallback did not open")
			}
			// Another line can replace the shared headers. A cached LineOption
			// has no headers, so reselecting must resolve the complete stream.
			pl.stream.ProviderID, pl.stream.StreamURL = "other", "https://fixture.invalid/other.mp4"
			pl.stream.Headers = map[string]string{"Authorization": "Bearer fixture-other"}
			r.p.inst = resolver // the UI frame resynchronizes the registered fake
			r.a.pluginSelectLine(r.p, pl, line)
			r.settle("fallback reselected", func() bool { return !pl.loading && pl.stream.ProviderID == "fresh" })
			select {
			case opts := <-opened:
				if !maps.Equal(opts.Headers, fresh) || !maps.Equal(pl.stream.Headers, fresh) {
					t.Fatal("cached fallback lost the stream-specific headers on reselection")
				}
			default:
				t.Fatal("reselected fallback did not open")
			}
		})
	}
}

// Emby serves an owned media library, not an ad-supported scraped stream.
// Its discontinuities must survive all entry paths, including audio changes.
func TestPluginEmbyPlaybackDoesNotFilterHLS(t *testing.T) {
	for _, failFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "initial-fallback"}[failFirst], func(t *testing.T) {
			env, p, fake := rexPlaybackFixture(t)
			fake.stream = plugin.ResolvedStream{
				StreamURL: "fixture-primary.m3u8", URLKind: "hls", Transcoded: true,
				Lines: []plugin.LineOption{
					{ID: "primary", ProviderID: "primary", URL: "fixture-primary.m3u8", URLKind: "hls", Transcoded: true},
					{ID: "alternate", ProviderID: "alternate", URL: "fixture-alternate.m3u8", URLKind: "hls", Transcoded: true},
				},
			}
			opened := make(chan media.StreamOptions, 8)
			env.a.openPluginStream = func(_ context.Context, rawURL string, opts media.StreamOptions, _ bool) (players, error) {
				opened <- opts
				if failFirst && rawURL == "fixture-primary.m3u8" {
					return players{}, errors.New("fixture primary unavailable")
				}
				return players{vp: newFakePluginClockVideo(time.Minute)}, nil
			}
			env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "series", ContentKind: "series"})
			env.wait(t, "details", func() bool { return p.player != nil && p.player.detailLoaded })
			env.a.pluginPlayEpisodeFor(p, 0)
			env.wait(t, "initial playback", func() bool { return p.player.pl.vp != nil && !p.player.loading })
			pl := p.player
			env.a.pluginSelectLine(p, pl, plugin.LineOption{ID: "manual", ProviderID: "manual", URL: "fixture-manual.m3u8", URLKind: "hls", Transcoded: true})
			env.wait(t, "manual line", func() bool { return !pl.loading && pl.stream.ProviderID == "manual" })
			env.a.pluginSelectPluginAudioTrack(p, pl, plugin.AudioTrack{ID: "audio:2", StreamURL: "fixture-audio.m3u8", Transcoded: true})
			env.wait(t, "audio change", func() bool { return !pl.loading && pl.activeAudioID == "audio:2" })
			if len(opened) < 3 {
				t.Fatal("missing playback entry paths")
			}
			for len(opened) > 0 {
				if opts := <-opened; opts.FilterAds || !opts.OneReader {
					t.Error("Emby HLS must preserve its timeline and keep one reader")
				}
			}
		})
	}
}
