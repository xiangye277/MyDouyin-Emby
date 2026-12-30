package plugin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type embyProgressWrite struct {
	path  string
	token string
}

type embyProgressWrites struct {
	mu    sync.Mutex
	calls []embyProgressWrite
}

func (w *embyProgressWrites) snapshot() []embyProgressWrite {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]embyProgressWrite(nil), w.calls...)
}

func newEmbyProgressServer(t *testing.T, onStopped func()) (*httptest.Server, *embyProgressWrites) {
	t.Helper()
	base, _ := newMockEmbyServer(t, "/emby")
	t.Cleanup(base.Close)
	writes := &embyProgressWrites{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && (strings.Contains(r.URL.Path, "/Sessions/Playing") || strings.Contains(r.URL.Path, "/PlayedItems/")) {
			writes.mu.Lock()
			writes.calls = append(writes.calls, embyProgressWrite{path: r.URL.Path, token: r.Header.Get("X-Emby-Token")})
			writes.mu.Unlock()
			if strings.HasSuffix(r.URL.Path, "/Sessions/Playing/Stopped") && onStopped != nil {
				onStopped()
			}
		}
		base.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, writes
}

// Use the wire contract so this regression compiles before connection_id exists.
func embyProgressIdentity(t *testing.T, stream ResolvedStream) string {
	t.Helper()
	b, err := json.Marshal(stream)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		ConnectionID string `json:"connection_id"`
	}
	if err := json.Unmarshal(b, &wire); err != nil {
		t.Fatal(err)
	}
	return wire.ConnectionID
}

func embyBoundProgress(t *testing.T, stream ResolvedStream, event, identity string) PlayProgressEvent {
	t.Helper()
	wire := map[string]any{
		"event": event, "episode_id": stream.EpisodeID, "episode_token": stream.EpisodeToken,
		"play_session_id": stream.PlaySessionID, "media_source_id": stream.MediaSourceID,
		"connection_id": identity, "position_sec": 950, "duration_sec": 1000,
	}
	b, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	var ev PlayProgressEvent
	if err := json.Unmarshal(b, &ev); err != nil {
		t.Fatal(err)
	}
	return ev
}

func resolveEmbyProgressStream(t *testing.T, inst Instance) ResolvedStream {
	t.Helper()
	stream, err := inst.ResolvePlayable(context.Background(), "ep_s1e3", "")
	if err != nil {
		t.Fatalf("resolve progress stream: %v", err)
	}
	return stream
}

func switchEmbyProgressAccount(t *testing.T, inst Instance, serverURL string) {
	t.Helper()
	_, err := inst.(Configurable).CallAction(context.Background(), "test_and_save", map[string]string{
		"server_url": serverURL, "auth_mode": "apikey", "api_key": "apikey_emby_55554444", "api_user_id": "u_guest_02",
	})
	if err != nil {
		t.Fatalf("switch Emby account: %v", err)
	}
}

func TestEmbyPlayProgressRejectsStaleConnection(t *testing.T) {
	for _, differentServer := range []bool{false, true} {
		name := "same-server-new-user"
		if differentServer {
			name = "new-server"
		}
		t.Run(name, func(t *testing.T) {
			srvA, writesA := newEmbyProgressServer(t, nil)
			srvB, writesB := srvA, writesA
			if differentServer {
				srvB, writesB = newEmbyProgressServer(t, nil)
			}
			inst := openTestEmby(t, srvA.URL, RegistryOptions{})
			oldStream := resolveEmbyProgressStream(t, inst)
			oldIdentity := embyProgressIdentity(t, oldStream)
			switchEmbyProgressAccount(t, inst, srvB.URL)
			reporter := inst.(PlayProgressReporter)
			for _, event := range []string{PlayEventStart, PlayEventProgress, PlayEventPause, PlayEventStop} {
				if err := reporter.ReportPlayProgress(context.Background(), embyBoundProgress(t, oldStream, event, oldIdentity)); err != nil {
					t.Fatalf("discard stale %s: %v", event, err)
				}
			}
			if len(writesA.snapshot()) != 0 || len(writesB.snapshot()) != 0 {
				t.Fatal("old playback session wrote progress after the account changed")
			}
			current := resolveEmbyProgressStream(t, inst)
			identity := embyProgressIdentity(t, current)
			if identity == "" || identity == oldIdentity {
				t.Fatal("new connection did not receive a distinct nonempty identity")
			}
			if err := reporter.ReportPlayProgress(context.Background(), embyBoundProgress(t, current, PlayEventProgress, identity)); err != nil {
				t.Fatalf("current account progress: %v", err)
			}
			if len(writesB.snapshot()) != 1 {
				t.Fatal("current playback session did not report progress")
			}
		})
	}
}

func TestEmbyPlayProgressRequiresConnectionIdentity(t *testing.T) {
	srv, writes := newEmbyProgressServer(t, nil)
	inst := openTestEmby(t, srv.URL, RegistryOptions{})
	stream := resolveEmbyProgressStream(t, inst)
	reporter := inst.(PlayProgressReporter)
	for _, identity := range []string{"", "not-this-connection"} {
		if err := reporter.ReportPlayProgress(context.Background(), embyBoundProgress(t, stream, PlayEventStop, identity)); err != nil {
			t.Fatalf("discard unidentified progress: %v", err)
		}
	}
	if len(writes.snapshot()) != 0 {
		t.Fatal("missing or incorrect connection identity changed remote progress")
	}
	identity := embyProgressIdentity(t, stream)
	if len(identity) != 64 || strings.Contains(identity, "tok_emby") {
		t.Fatal("resolved stream must expose an opaque non-credential identity")
	}
	if got := embyProgressIdentity(t, resolveEmbyProgressStream(t, inst)); got != identity {
		t.Fatal("unchanged connection received a different identity")
	}
	for _, event := range []string{PlayEventStart, PlayEventProgress, PlayEventPause, PlayEventStop} {
		if err := reporter.ReportPlayProgress(context.Background(), embyBoundProgress(t, stream, event, identity)); err != nil {
			t.Fatalf("current %s: %v", event, err)
		}
	}
	if len(writes.snapshot()) != 5 {
		t.Fatal("bound lifecycle must preserve start/progress/pause/stop and watched writeback")
	}
}

func TestEmbyPlayProgressAccountSwitchDuringStop(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var enterOnce, releaseOnce sync.Once
	srv, writes := newEmbyProgressServer(t, func() {
		enterOnce.Do(func() { close(entered) })
		<-release
	})
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	inst := openTestEmby(t, srv.URL, RegistryOptions{})
	t.Cleanup(unblock)
	stream := resolveEmbyProgressStream(t, inst)
	ev := embyBoundProgress(t, stream, PlayEventStop, embyProgressIdentity(t, stream))
	done := make(chan error, 1)
	go func() { done <- inst.(PlayProgressReporter).ReportPlayProgress(context.Background(), ev) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("stop request did not reach the original connection")
	}
	switchEmbyProgressAccount(t, inst, srv.URL)
	unblock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("stop after switching accounts: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stop did not settle after releasing its response")
	}
	calls := writes.snapshot()
	if len(calls) != 1 || !strings.HasSuffix(calls[0].path, "/Stopped") || calls[0].token != "tok_emby_pw_88887777" {
		t.Fatal("stop continued writing or changed authorization after the account switched")
	}
}

func TestEmbyPlayProgressRejectsMixedConnectionCredentials(t *testing.T) {
	srv, writes := newEmbyProgressServer(t, nil)
	inst := openTestEmby(t, srv.URL, RegistryOptions{})
	stream := resolveEmbyProgressStream(t, inst)
	ev := embyBoundProgress(t, stream, PlayEventStop, embyProgressIdentity(t, stream))
	// Connection commits save the new token before the new active_conn. This
	// deterministic intermediate state must not authorize the old event.
	s := inst.(*scriptInstance)
	if err := s.secrets.set("active_token", "apikey_emby_55554444"); err != nil {
		t.Fatal(err)
	}
	if err := inst.(PlayProgressReporter).ReportPlayProgress(context.Background(), ev); err != nil {
		t.Fatalf("discard mixed credentials: %v", err)
	}
	if len(writes.snapshot()) != 0 {
		t.Fatal("old connection and new token authorized a stale progress event")
	}
	if err := inst.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := inst.(PlayProgressReporter).ReportPlayProgress(context.Background(), ev); err != nil || len(writes.snapshot()) != 0 {
		t.Fatalf("logged-out progress was not safely discarded: %v", err)
	}
}

func TestEmbyResolveRejectsConnectionChangeDuringAwait(t *testing.T) {
	for _, stage := range []string{"item", "series-episodes", "playback-info"} {
		t.Run(stage, func(t *testing.T) {
			base, _ := newMockEmbyServer(t, "/emby")
			t.Cleanup(base.Close)
			entered, release := make(chan struct{}), make(chan struct{})
			var enterOnce, releaseOnce sync.Once
			var mu sync.Mutex
			var playbackRequests []embyProgressWrite
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				isPlayback := strings.HasSuffix(r.URL.Path, "/PlaybackInfo")
				if isPlayback {
					mu.Lock()
					playbackRequests = append(playbackRequests, embyProgressWrite{path: r.URL.Path, token: r.Header.Get("X-Emby-Token")})
					mu.Unlock()
				}
				block := stage == "item" && r.URL.Path == "/emby/Users/u_admin_01/Items/ser_frieren" ||
					stage == "series-episodes" && r.URL.Path == "/emby/Shows/ser_frieren/Episodes" ||
					stage == "playback-info" && isPlayback
				if block {
					enterOnce.Do(func() { close(entered) })
					<-release
				}
				// The new account's same-named series has a different episode. An
				// old resolve must not combine this item with the old credentials.
				if r.URL.Path == "/emby/Shows/ser_frieren/Episodes" && r.URL.Query().Get("UserId") == "u_guest_02" {
					_, _ = io.WriteString(w, `{"Items":[{"Id":"guest-only-episode","Name":"Guest episode","Type":"Episode","SeriesId":"ser_frieren","IndexNumber":1}]}`)
					return
				}
				base.Config.Handler.ServeHTTP(w, r)
			}))
			t.Cleanup(srv.Close)
			inst := openTestEmby(t, srv.URL, RegistryOptions{})
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			t.Cleanup(unblock)
			done := make(chan error, 1)
			go func() {
				_, err := inst.ResolvePlayable(context.Background(), "ser_frieren", "")
				done <- err
			}()
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("resolve did not reach the requested await boundary")
			}
			switchEmbyProgressAccount(t, inst, srv.URL)
			unblock()
			select {
			case err := <-done:
				if err == nil || !strings.Contains(err.Error(), "连接已更改") {
					t.Fatalf("stale resolve must reject a changed connection, got %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("resolve did not settle after releasing the response")
			}
			mu.Lock()
			calls := append([]embyProgressWrite(nil), playbackRequests...)
			mu.Unlock()
			wantCalls := 0
			if stage == "playback-info" {
				wantCalls = 1 // already issued before the account changed
			}
			if len(calls) != wantCalls {
				t.Fatalf("stale resolve issued %d PlaybackInfo requests, want %d", len(calls), wantCalls)
			}
			for _, call := range calls {
				if strings.Contains(call.path, "guest-only-episode") || call.token != "tok_emby_pw_88887777" {
					t.Fatal("resolve mixed a new account's item or token with the original connection")
				}
			}
			if stage == "item" && inst.(*scriptInstance).cached("item:ser_frieren", nil) != "" {
				t.Fatal("stale item response repopulated the cleared account cache")
			}
		})
	}
}
