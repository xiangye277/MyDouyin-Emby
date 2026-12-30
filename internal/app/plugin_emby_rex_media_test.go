package app

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func rexMediaFixtureSources() []plugin.MediaSourceInfo {
	return []plugin.MediaSourceInfo{
		{ID: "ms/one:opaque", SizeBytes: 2 << 30, Bitrate: 12000000, Streams: []plugin.MediaStreamInfo{{Index: 0, Type: "Video", Width: 3840, Height: 2160, Codec: "hevc", VideoRange: "HDR10", FrameRate: 24}, {Index: 1, Type: "Audio", Codec: "aac", Language: "en", Channels: 2, SampleRate: 48000}}},
		{ID: "ms-two", SizeBytes: 3 << 30, Bitrate: 18000000, Streams: []plugin.MediaStreamInfo{{Index: 0, Type: "Video", Width: 3840, Height: 2160, Codec: "h264", VideoRange: "SDR", FrameRate: 25}, {Index: 2, Type: "Audio", Codec: "eac3", Language: "zh", Channels: 6, SampleRate: 48000}}},
		{ID: "ms-unknown"},
	}
}
func TestEmbyRexMediaGroupingFactsAndPreferenceScope(t *testing.T) {
	fake := newFakeEmbyDesktopPlugin()
	sources := rexMediaFixtureSources()
	p := &pluginApp{inst: fake, rexAccountGen: 7}
	pl := &pluginPlayer{card: plugin.CatalogCard{ID: "film", ContentKind: "movie"}, detail: plugin.WorkDetail{Card: plugin.CatalogCard{ID: "film"}, MediaSources: sources}}
	s := embyRexDetailMediaFor(p, pl)
	if len(s.sources) != 3 || strings.Join(embyRexMediaQualities(s.sources), ",") != "4K,未知画质" {
		t.Fatal("quality grouping dropped same-quality versions or invented quality")
	}
	if _, ok := embyRexDetailPlaybackPreference(p, pl, "film"); ok {
		t.Fatal("default display source became an explicit play preference")
	}
	s.sourceID, s.audioIndex, s.explicit = sources[0].ID, 1, true
	want := "source/" + url.PathEscape(sources[0].ID) + "/audio/1"
	if got, ok := embyRexDetailPlaybackPreference(p, pl, "film"); !ok || got != want {
		t.Fatalf("invalid canonical preference: %q", got)
	}
	if _, ok := embyRexDetailPlaybackPreference(p, pl, "next-episode"); ok {
		t.Fatal("source selection leaked across episodes")
	}
	s.audioIndex = 2
	if _, ok := embyRexDetailPlaybackPreference(p, pl, "film"); ok {
		t.Fatal("selected audio belongs to a different version")
	}
	s.audioIndex = -1
	p.rexAccountGen++
	if _, ok := embyRexDetailPlaybackPreference(p, pl, "film"); ok {
		t.Fatal("old account source preference accepted")
	}
	facts := fmt.Sprint(embyRexMediaFacts(plugin.MediaSourceInfo{}, plugin.MediaStreamInfo{Type: "Video", Title: "https://secret.invalid?token=x"}))
	if strings.Contains(facts, "SDR") || strings.Contains(facts, "0 fps") || strings.Contains(facts, "secret.invalid") || !strings.Contains(facts, "未提供") {
		t.Fatal("unknown technical facts invented data")
	}
	if embyRexMediaText("C:\\private\\movie.mkv") != "" || embyRexMediaText("https://secret.invalid") != "" {
		t.Fatal("unsafe display text accepted")
	}
}

func TestEmbyRexMediaPickerDoesNotResolveOrPlay(t *testing.T) {
	sources := rexMediaFixtureSources()[:2]
	detail := plugin.WorkDetail{Card: plugin.CatalogCard{ID: "film", Title: "资源选择测试", ContentKind: "movie"}, MediaSources: sources}
	env, p, fake := rexCompleteDetailFixture(t, detail, []plugin.EpisodeItem{{ID: "film", Token: "film", Title: "正片"}})
	pl := p.player
	rexCompleteDetailClick(t, env, pl, "选择资源版本", 820)
	if !pl.rexDetailMedia.open {
		t.Fatal("source picker did not open")
	}
	clickEmbySecondary(t, env, "版本 2")
	clickEmbySecondary(t, env, "音频")
	clickEmbySecondary(t, env, "音轨 2")
	if pref, ok := embyRexDetailPlaybackPreference(p, pl, "film"); !ok || pref != "source/ms-two/audio/2" {
		t.Fatalf("picker did not bind source/audio exactly: %q", pref)
	}
	clickEmbySecondary(t, env, "关闭资源选择")
	rexCompleteDetailClick(t, env, pl, "展开媒体信息", 820)
	if !pl.rexDetailMedia.expanded || !env.tt.HasText("3840 × 2160") || !env.tt.HasText("48000 Hz") {
		t.Fatal("selected source technical information not shown")
	}
	if p.top().kind != pluginPagePlayer || !pl.detailOnly || env.lastVideo() != nil {
		t.Fatal("metadata selection navigated or played")
	}
	fake.mu.Lock()
	calls := len(fake.resolveCalls)
	fake.mu.Unlock()
	if calls != 0 {
		t.Fatal("picker negotiated playback without an explicit play action")
	}
	for _, size := range [][2]int{{1280, 820}, {640, 720}, {400, 480}} {
		env.tt.SetSize(size[0], size[1])
		env.tt.Frame()
		rexCompleteDetailClick(t, env, pl, "选择资源版本", size[1])
		for _, label := range []string{"版本 1", "版本 2", "关闭资源选择", "视频版本", "音频"} {
			node, ok := env.tt.AccessByRole(ui.RoleButton, label)
			if !ok || node.Bounds.W <= 0 || node.Bounds.H <= 0 || node.Bounds.X < 0 || node.Bounds.X+node.Bounds.W > float32(size[0]) || node.Bounds.Y < 0 || node.Bounds.Y+node.Bounds.H > float32(size[1]) {
				t.Fatalf("%v: inaccessible source picker %s: %+v", size, label, node.Bounds)
			}
		}
		clickEmbySecondary(t, env, "关闭资源选择")
	}
}

func TestEmbyRexMediaDisabledAudioIsHonest(t *testing.T) {
	sources := rexMediaFixtureSources()[:1]
	transcoding := false
	sources[0].SupportsTranscoding = &transcoding
	env, p, _ := rexCompleteDetailFixture(t, plugin.WorkDetail{Card: plugin.CatalogCard{ID: "film", Title: "禁用音轨切换", ContentKind: "movie"}, MediaSources: sources}, []plugin.EpisodeItem{{ID: "film", Token: "film", Title: "正片"}})
	pl := p.player
	rexCompleteDetailClick(t, env, pl, "选择资源版本", 820)
	clickEmbySecondary(t, env, "版本 1")
	clickEmbySecondary(t, env, "音频")
	node, ok := env.tt.AccessByRole(ui.RoleButton, "音轨 1")
	if !ok || !node.Disabled || !env.tt.HasText("服务器已禁用此版本的音轨切换") {
		t.Fatal("unsupported server audio switch must remain visible but disabled")
	}
	if pref, ok := embyRexDetailPlaybackPreference(p, pl, "film"); !ok || strings.Contains(pref, "/audio/") {
		t.Fatal("source itself must remain selectable without server transcoding")
	}
}

func TestEmbyRexMediaExplicitPlayUsesSelectionOnlyForItsEpisode(t *testing.T) {
	detail := plugin.WorkDetail{Card: plugin.CatalogCard{ID: "series", Title: "显式选源播放", ContentKind: "series"}}
	env, p, fake := rexCompleteDetailFixture(t, detail, []plugin.EpisodeItem{
		{ID: "one", Token: "one", Title: "第一集", Number: 1, MediaSources: rexMediaFixtureSources()},
		{ID: "two", Token: "two", Title: "第二集", Number: 2, MediaSources: rexMediaFixtureSources()},
	})
	fake.mu.Lock()
	fake.stream = plugin.ResolvedStream{StreamURL: "fixture.mp4", URLKind: "mp4"}
	fake.mu.Unlock()
	pl := p.player
	s := embyRexDetailMediaFor(p, pl)
	s.sourceID, s.audioIndex, s.explicit = "ms-two", 2, true
	env.tt.Frame()
	fake.mu.Lock()
	before := len(fake.resolveCalls)
	fake.mu.Unlock()
	if before != 0 {
		t.Fatal("selecting metadata eagerly resolved playback")
	}
	env.a.pluginPlayEpisodeAtFor(p, 0, 0)
	env.wait(t, "explicit selected-source play", func() bool { return !pl.loading && pl.pl.vp != nil })
	fake.mu.Lock()
	first := fake.resolveCalls[0]
	fake.mu.Unlock()
	if first.Token != "one" || first.ProviderID != "source/ms-two/audio/2" {
		t.Fatalf("explicit play ignored the detail selection: %+v", first)
	}
	env.a.pluginPlayEpisodeAtFor(p, 1, 0)
	env.wait(t, "next episode play", func() bool { return !pl.loading && pl.epIdx == 1 && pl.pl.vp != nil })
	fake.mu.Lock()
	defer fake.mu.Unlock()
	last := fake.resolveCalls[len(fake.resolveCalls)-1]
	if last.Token != "two" || last.ProviderID != "" {
		t.Fatalf("source selection leaked into the next episode: %+v", last)
	}
}

type rexMediaBaseFake struct {
	*fakeEmbyDesktopPlugin
	baseCalls atomic.Int32
	started   chan string
	release   chan struct{}
	result    plugin.WorkDetail
}

func (f *rexMediaBaseFake) BaseDetail(ctx context.Context, id string) (plugin.BaseDetailResult, error) {
	f.baseCalls.Add(1)
	if f.started != nil {
		f.started <- id
	}
	if f.release != nil {
		select {
		case <-f.release:
		case <-ctx.Done():
			return plugin.BaseDetailResult{}, ctx.Err()
		}
	}
	return plugin.BaseDetailResult{Detail: f.result}, nil
}
func (f *rexMediaBaseFake) BaseHomeFeed(context.Context, string) (plugin.BaseHomeResult, error) {
	return plugin.BaseHomeResult{}, plugin.ErrUnsupported
}
func (f *rexMediaBaseFake) EnrichHome(context.Context, plugin.EnrichmentRequest) ([]plugin.CatalogCard, error) {
	return nil, plugin.ErrUnsupported
}
func (f *rexMediaBaseFake) EnrichDetail(context.Context, plugin.EnrichmentRequest) (plugin.WorkDetail, error) {
	return plugin.WorkDetail{}, plugin.ErrUnsupported
}
func rexMediaInstallFake(env *pluginTestEnv, p *pluginApp, fake plugin.Instance) {
	env.a.ensurePluginRegistry().RegisterCustom(p.manifest, func(plugin.Manifest, plugin.RuntimeConfig, *plugin.HistoryStore) (plugin.Instance, error) {
		return fake, nil
	})
	p.inst = fake
	env.tt.Frame()
}
func TestEmbyRexMediaOnDemandIsBoundedAndDiscardsStaleEpisode(t *testing.T) {
	detail := plugin.WorkDetail{Card: plugin.CatalogCard{ID: "series", Title: "按需元信息", ContentKind: "series"}}
	env, p, base := rexCompleteDetailFixture(t, detail, []plugin.EpisodeItem{{ID: "one", Token: "one", Title: "第一集"}, {ID: "two", Token: "two", Title: "第二集"}})
	f := &rexMediaBaseFake{fakeEmbyDesktopPlugin: base, started: make(chan string, 2), release: make(chan struct{}), result: plugin.WorkDetail{Card: plugin.CatalogCard{ID: "one"}, MediaSources: rexMediaFixtureSources()}}
	rexMediaInstallFake(env, p, f)
	pl := p.player
	if f.baseCalls.Load() != 0 {
		t.Fatal("metadata fetched before user requested it")
	}
	s := embyRexDetailMediaFor(p, pl)
	env.a.embyRexLoadMedia(p, pl, s)
	env.a.embyRexLoadMedia(p, pl, s)
	env.wait(t, "base metadata request", func() bool { return f.baseCalls.Load() == 1 })
	pl.epIdx = 1
	env.tt.Frame()
	newState := pl.rexDetailMedia
	close(f.release)
	env.wait(t, "request cancellation result", func() bool { return !s.loading && newState != s })
	if newState.episodeID != "two" || len(newState.sources) != 0 || newState.explicit {
		t.Fatal("old episode metadata replaced the new resource state")
	}
	if f.baseCalls.Load() != 1 {
		t.Fatal("frames repeated an on-demand request")
	}
}

func TestEmbyRexMediaOnDemandExactIdentityAndRetry(t *testing.T) {
	detail := plugin.WorkDetail{Card: plugin.CatalogCard{ID: "film", Title: "稀疏资源", ContentKind: "movie"}}
	env, p, base := rexCompleteDetailFixture(t, detail, []plugin.EpisodeItem{{ID: "film", Token: "film", Title: "正片"}})
	f := &rexMediaBaseFake{fakeEmbyDesktopPlugin: base, result: plugin.WorkDetail{Card: plugin.CatalogCard{ID: "wrong"}, MediaSources: rexMediaFixtureSources()}}
	rexMediaInstallFake(env, p, f)
	pl := p.player
	s := embyRexDetailMediaFor(p, pl)
	env.a.embyRexLoadMedia(p, pl, s)
	env.wait(t, "wrong identity rejected", func() bool { return !s.loading && s.err != "" })
	if len(s.sources) != 0 {
		t.Fatal("wrong-item metadata accepted")
	}
	f.result.Card.ID = "film"
	env.a.embyRexLoadMedia(p, pl, s)
	env.wait(t, "metadata retry", func() bool { return !s.loading && s.err == "" })
	if len(s.sources) != 3 || f.baseCalls.Load() != 2 {
		t.Fatal("metadata retry failed")
	}
	for range 3 {
		env.tt.Frame()
	}
	if f.baseCalls.Load() != 2 {
		t.Fatal("settled UI automatically refetched metadata")
	}
}
