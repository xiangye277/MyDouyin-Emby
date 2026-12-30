package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"douyin/internal/plugin"
)

type embyIdentityReporter struct {
	plugin.BaseInstance
	events chan plugin.PlayProgressEvent
}

func (f *embyIdentityReporter) ReportPlayProgress(_ context.Context, ev plugin.PlayProgressEvent) error {
	f.events <- ev
	return nil
}

func TestPluginEmbyProgressConnectionIdentity(t *testing.T) {
	env := newPluginTestEnv(t)
	m := plugin.Manifest{ID: "emby", Capabilities: []string{plugin.CapPlayProgress}}
	fake := &embyIdentityReporter{BaseInstance: plugin.BaseInstance{M: m}, events: make(chan plugin.PlayProgressEvent, 8)}
	p := &pluginApp{id: "emby", manifest: m, inst: fake}
	pl := &pluginPlayer{card: plugin.CatalogCard{ID: "shared-work"}}
	for _, kind := range []string{plugin.PlayEventStart, plugin.PlayEventProgress, plugin.PlayEventPause, plugin.PlayEventStop} {
		if err := json.Unmarshal([]byte(`{"connection_id":"account-A","play_session_id":"session-A"}`), &pl.stream); err != nil {
			t.Fatal(err)
		}
		env.a.pluginEmitPlayProgress(p, pl, kind, 95*time.Second, 100*time.Second, kind == plugin.PlayEventPause)
		// The async event keeps the original stream's identity, not the player's
		// subsequently selected account or stream.
		if err := json.Unmarshal([]byte(`{"connection_id":"account-B","play_session_id":"session-B"}`), &pl.stream); err != nil {
			t.Fatal(err)
		}
		select {
		case ev := <-fake.events:
			b, err := json.Marshal(ev)
			if err != nil {
				t.Fatal(err)
			}
			var wire struct {
				ConnectionID string `json:"connection_id"`
			}
			if err := json.Unmarshal(b, &wire); err != nil {
				t.Fatal(err)
			}
			if wire.ConnectionID != "account-A" || ev.PlaySessionID != "session-A" || ev.Event != kind {
				t.Fatalf("%s lost the original playback identity: %s", kind, b)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for %s", kind)
		}
	}

	// Hosts do not impose the new Emby policy on older or unrelated plugins.
	p.id, p.manifest.ID = "legacy-progress", "legacy-progress"
	pl.stream = plugin.ResolvedStream{}
	env.a.pluginEmitPlayProgress(p, pl, plugin.PlayEventProgress, time.Second, time.Minute, false)
	select {
	case <-fake.events:
	case <-time.After(3 * time.Second):
		t.Fatal("host suppressed a legacy plugin event without connection identity")
	}
}

func TestPluginEmbyAudioReresolveKeepsConnectionIdentity(t *testing.T) {
	env := newPluginTestEnv(t)
	fake := newFakeEmbyDesktopPlugin()
	fake.configured = true
	fake.episodes = []plugin.EpisodeItem{{ID: "ep-1", Token: "ep-1", Number: 1, Title: "正片"}}
	fake.stream = plugin.ResolvedStream{
		StreamURL: "http://emby.local/v.mp4", URLKind: "mp4", ConnectionID: "original-connection",
		AudioTracks: []plugin.AudioTrack{{ID: "audio:1", Default: true}, {ID: "audio:2"}},
	}
	registerFakeEmbyDesktop(env.a, fake)
	env.a.switchMode(pluginMode("emby_test"))
	p := env.a.activePlugin()
	env.a.pluginOpenCardFor(p, plugin.CatalogCard{ID: "movie-1", Title: "音轨身份", ContentKind: "movie"})
	env.wait(t, "initial stream", func() bool { return p.player != nil && p.player.pl.vp != nil })
	fake.mu.Lock()
	fake.stream.ConnectionID = "reresolved-connection"
	fake.stream.PlaySessionID = "reresolved-session"
	fake.mu.Unlock()
	env.a.pluginSelectPluginAudioTrack(p, p.player, plugin.AudioTrack{ID: "audio:2"})
	env.wait(t, "reresolved audio stream", func() bool { return p.player.activeAudioID == "audio:2" && !p.player.loading })
	if p.player.stream.ConnectionID != "reresolved-connection" || p.player.stream.PlaySessionID != "reresolved-session" {
		t.Fatal("audio re-resolution lost its new stream's connection/session identity")
	}
}
