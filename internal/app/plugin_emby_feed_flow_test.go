package app

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/plugin"
)

type embyAutomaticFeedPlugin struct {
	*fakeEmbyDesktopPlugin
	pages atomic.Int32
}

func (f *embyAutomaticFeedPlugin) HomeFeed(_ context.Context, cursor string) (plugin.HomeFeed, error) {
	f.pages.Add(1)
	if cursor == "" {
		return plugin.HomeFeed{HasMore: true, NextCursor: "next-empty-library"}, nil
	}
	return plugin.HomeFeed{Sections: []plugin.FeedSection{{ID: "latest:after-empty", Type: "latest", Title: "自动续载媒体库", Cards: []plugin.CatalogCard{{ID: "native-next", Title: "自动出现的作品", ContentKind: "movie"}}}}}, nil
}

func TestEmbyRexHomeAutomaticallyLoadsAfterEmptyLibraryPage(t *testing.T) {
	env := newPluginTestEnv(t)
	fake := newFakeEmbyDesktopPlugin()
	fake.configured = true
	manifest := registerFakeEmbyDesktopAs(env.a, fake, "emby")
	wrapped := &embyAutomaticFeedPlugin{fakeEmbyDesktopPlugin: fake}
	env.a.ensurePluginRegistry().RegisterCustom(manifest, func(m plugin.Manifest, _ plugin.RuntimeConfig, h *plugin.HistoryStore) (plugin.Instance, error) {
		fake.M, fake.Hist = m, h
		return wrapped, nil
	})
	env.a.switchMode(pluginMode("emby"))
	p := env.a.activePlugin()
	env.wait(t, "empty first page", func() bool { return p.homeLoaded && !p.homeLoading })
	if env.tt.HasText("加载更多推荐") {
		t.Fatal("manual more button still present")
	}
	env.tt.Advance(autoLoadDwell + time.Millisecond)
	env.wait(t, "automatic next library", func() bool { return !p.homeLoading && env.tt.HasText("自动出现的作品") })
	if wrapped.pages.Load() != 2 || p.homeHasMore {
		t.Fatal("automatic pagination did not stop at the real end")
	}
	for range 5 {
		env.tt.Advance(time.Second)
		env.tt.Frame()
	}
	if wrapped.pages.Load() != 2 {
		t.Fatal("end sentinel kept requesting")
	}
}

func TestEmbyRexFeedDedupesWithoutMutatingSource(t *testing.T) {
	sections := []plugin.FeedSection{
		{ID: "latest", Type: "latest", Cards: []plugin.CatalogCard{{ID: "show", ContentKind: "series", TMDBID: "42"}, {ID: "film", Title: "Same title", ContentKind: "movie", TMDBID: "43"}}},
		{ID: "resume", Type: "resume", Cards: []plugin.CatalogCard{{ID: "ep", WorkID: "show", ContentKind: "episode", PositionSec: 60}}},
		{ID: "favorites", Type: "favorites", Cards: []plugin.CatalogCard{{ID: "film-copy", Title: "Same title", ContentKind: "movie", TMDBID: "43"}, {ID: "other", Title: "Same title", ContentKind: "movie", TMDBID: "44"}}},
	}
	out := embyRexDedupeSections(sections, nil)
	if len(out[0].Cards) != 0 || len(out[1].Cards) != 1 || out[1].Cards[0].ID != "ep" || out[1].Cards[0].PositionSec != 60 || len(out[2].Cards) != 2 {
		t.Fatalf("bad semantic priority: %+v", out)
	}
	if len(sections[0].Cards) != 2 {
		t.Fatal("view projection modified original feed")
	}
	reserved := embyRexDedupeSections([]plugin.FeedSection{{Cards: sections[2].Cards}}, sections[2].Cards[:1])
	if len(reserved[0].Cards) != 1 || reserved[0].Cards[0].ID != "other" {
		t.Fatal("matched modules repeated a reserved library identity")
	}
}

func TestEmbyRexHomePagerBoundsRequests(t *testing.T) {
	var p embyRexHomePager
	now := time.Now()
	if p.ready(now, true, true, "A", 0) {
		t.Fatal("no dwell")
	}
	if !p.ready(now.Add(autoLoadDwell), true, true, "A", 0) {
		t.Fatal("empty library page cannot advance")
	}
	for range 10 {
		if p.ready(now.Add(time.Second), true, false, "A", 0) {
			t.Fatal("inflight/error retried")
		}
	}
	if p.ready(now.Add(time.Second), true, true, "A", 0) || !p.stalled {
		t.Fatal("repeated cursor not stopped")
	}
	if p.ready(now.Add(2*time.Second), true, true, "B", 0) {
		t.Fatal("new cursor bypassed dwell")
	}
	if !p.ready(now.Add(3*time.Second), true, true, "B", 0) {
		t.Fatal("advancing empty cursor did not continue")
	}
	if p.ready(now.Add(4*time.Second), true, true, "A", 0) || !p.stalled {
		t.Fatal("cursor cycle not stopped")
	}
	var short embyRexHomePager
	for i := range autoLoadFills {
		cursor := string(rune('A' + i))
		short.ready(now.Add(time.Duration(i*2)*time.Second), true, true, cursor, 0)
		if !short.ready(now.Add(time.Duration(i*2+1)*time.Second), true, true, cursor, 0) {
			t.Fatal("bounded fill stopped prematurely")
		}
	}
	if short.ready(now.Add(20*time.Second), true, true, "Z", 0) || !short.stalled {
		t.Fatal("short pages cause unbounded filling")
	}
	short.ready(now.Add(21*time.Second), false, true, "Z", 100)
	short.ready(now.Add(22*time.Second), true, true, "Z", 100)
	if !short.ready(now.Add(23*time.Second), true, true, "Z", 100) {
		t.Fatal("scrolling to unseen content did not resume")
	}
}
