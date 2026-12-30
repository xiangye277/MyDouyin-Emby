package app

import (
	"context"
	"sync"
	"testing"

	"douyin/internal/plugin"
)

type embyAccountReloadGate struct {
	*fakeEmbyDesktopPlugin
	detailStarted, collectStarted chan struct{}
	release                       chan struct{}
	detailReturned                chan struct{}
	collectReturned               chan struct{}
	detailOnce, collectOnce       sync.Once
}

func (f *embyAccountReloadGate) Detail(ctx context.Context, id string) (plugin.WorkDetail, error) {
	detail, err := f.fakeEmbyDesktopPlugin.Detail(ctx, id)
	gate := false
	f.detailOnce.Do(func() { gate = true })
	if !gate {
		return detail, err
	}
	close(f.detailStarted)
	select {
	case <-f.release:
	case <-ctx.Done():
		err = ctx.Err()
	}
	close(f.detailReturned)
	return detail, err
}

func (f *embyAccountReloadGate) Interact(ctx context.Context, id, action string, on bool) error {
	gate := false
	f.collectOnce.Do(func() { gate = true })
	if !gate {
		return f.fakeEmbyDesktopPlugin.Interact(ctx, id, action, on)
	}
	close(f.collectStarted)
	select {
	case <-f.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	err := f.fakeEmbyDesktopPlugin.Interact(ctx, id, action, on)
	close(f.collectReturned)
	return err
}

func embyReloadSignal(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func TestPluginEmbyAccountReloadDropsPendingDetailsAndCollect(t *testing.T) {
	env := newPluginTestEnv(t)
	fake := newFakeEmbyDesktopPlugin()
	fake.configured = true
	fake.homeOverride = []plugin.FeedSection{}
	fake.episodes = []plugin.EpisodeItem{{ID: "a", Token: "a", Number: 1}}
	fake.detail = plugin.WorkDetail{Card: plugin.CatalogCard{ID: "shared-id", Title: "账号甲的影片", ContentKind: "series"}}
	gate := &embyAccountReloadGate{
		fakeEmbyDesktopPlugin: fake,
		detailStarted:         make(chan struct{}), collectStarted: make(chan struct{}),
		release: make(chan struct{}), detailReturned: make(chan struct{}), collectReturned: make(chan struct{}),
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(gate.release) }) }
	t.Cleanup(release)
	m := registerFakeEmbyDesktopAs(env.a, fake, "emby")
	env.a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
		fake.M, fake.Hist = man, hist
		return gate, nil
	})
	env.a.switchMode(pluginMode("emby"))
	p := env.a.activePlugin()
	oldSearch := &pluginPage{kind: pluginPageSearch, query: "账号甲", search: newPluginCardList()}
	oldSearch.search.loaded = true
	p.push(oldSearch)
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "shared-id", Title: "账号甲的影片"})
	old := p.player
	detailGen, searchGen, accountGen := old.detailGen, oldSearch.search.gen, p.rexAccountGen
	env.wait(t, "old detail request", func() bool { return embyReloadSignal(gate.detailStarted) })
	env.a.pluginPlayerInteract(p, old, plugin.InteractCollect)
	env.wait(t, "old collect request", func() bool { return embyReloadSignal(gate.collectStarted) })
	env.a.pluginCallSettingAction(p, "test_and_save", map[string]string{"username": "account-b"})
	env.wait(t, "new account reload", func() bool { return !p.settings.busy && p.rexAccountGen != accountGen })
	if p.player != nil || len(p.stack) != 0 || old.detailGen == detailGen || oldSearch.search.gen == searchGen {
		t.Fatal("account reload kept old navigation or accepted old detail/search callbacks")
	}
	// The same item ID must be usable again in the new account, even when the
	// old detail and collect requests return successfully after reconnecting.
	fake.mu.Lock()
	fake.detail = plugin.WorkDetail{Card: plugin.CatalogCard{ID: "shared-id", Title: "账号乙的影片", ContentKind: "series"}}
	fake.mu.Unlock()
	release()
	env.wait(t, "old requests released", func() bool {
		return embyReloadSignal(gate.detailReturned) && embyReloadSignal(gate.collectReturned)
	})
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "shared-id", Title: "账号乙的影片"})
	env.wait(t, "new account details", func() bool { return p.player != nil && p.player.detailLoaded })
	current := p.player
	if current == old || current.card.Title != "账号乙的影片" || current.interactBusy[plugin.InteractCollect] || p.rexHeroCollected["shared-id"] {
		t.Fatal("old account result changed the new detail or blocked its collection action")
	}
	env.a.pluginPlayerInteract(p, current, plugin.InteractCollect)
	env.wait(t, "new account collect", func() bool { return p.rexHeroCollected["shared-id"] && !current.interactBusy[plugin.InteractCollect] })
	if !env.a.pluginPopFor(p) || p.top() != nil || env.a.pluginPopFor(p) {
		t.Fatal("back navigation exposed the previous account")
	}
}

func TestPluginEmbyAccountReloadStopsPlayback(t *testing.T) {
	env, p, _ := rexPlaybackFixture(t)
	env.a.pluginOpenCardWithPlayback(p, plugin.CatalogCard{ID: "series", ContentKind: "series"}, true)
	old := p.player
	env.wait(t, "old account playback", func() bool { return old.detailLoaded && old.pl.vp != nil })
	video := env.lastVideo()
	if old.paused {
		env.a.pluginTogglePlayFor(p)
	}
	env.a.pluginCallSettingAction(p, "test_and_save", map[string]string{"username": "account-b"})
	env.wait(t, "connection saved", func() bool { return !p.settings.busy })
	if p.player != nil || len(p.stack) != 0 || old.pl.vp != nil || old.cancel != nil || video.Playing() {
		t.Fatal("account reload did not release the old account player")
	}
}

func TestPluginEmbyPlaybackPreferenceKeepsPlayer(t *testing.T) {
	env, p, _ := rexPlaybackFixture(t)
	env.a.pluginOpenCardWithPlayback(p, plugin.CatalogCard{ID: "series", ContentKind: "series"}, true)
	pl, page, accountGen := p.player, p.top(), p.rexAccountGen
	env.wait(t, "playback before preferences", func() bool { return pl.detailLoaded && pl.pl.vp != nil })
	video := pl.pl.vp
	// These production Emby actions explicitly return Reload:false.
	for _, action := range []string{"set_play_strategy", "set_max_bitrate", "set_audio_lang", "set_sub_lang"} {
		env.a.pluginCallSettingAction(p, action, map[string]string{"value": "test"})
		env.wait(t, action, func() bool { return !p.settings.busy })
		if p.player != pl || p.top() != page || pl.pl.vp != video || p.rexAccountGen != accountGen {
			t.Fatalf("%s interrupted playback without requesting a reload", action)
		}
	}
}
