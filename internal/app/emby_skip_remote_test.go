package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/plugin"
)

func TestEmbySegmentsBoundariesAndDuration(t *testing.T) {
	for _, segment := range []string{
		`{"start_ms":-1,"end_ms":30000}`,
		`{"start_ms":40000,"end_ms":30000}`,
		`{"start_ms":30000,"end_ms":30000}`,
		`{"start_ms":0,"end_ms":9223372036854775807}`,
		`{"start_ms":0,"end_ms":86400001}`,
	} {
		mark, err := parseEmbySkipMark([]byte(`{"intro":[` + segment + `]}`))
		if err != nil || mark.HasIntro || mark.HasIntroStart {
			t.Fatalf("invalid interval was not safely discarded: %+v, %v", mark, err)
		}
	}
	mark, err := parseEmbySkipMark([]byte(`{"intro":[{"start_ms":10000,"end_ms":30000},{"start_ms":50000,"end_ms":80000}],"credits":[{"start_ms":110000,"end_ms":null}]}`))
	if err != nil || !mark.HasIntroStart || mark.IntroStart != 50*time.Second || mark.IntroEnd != 80*time.Second {
		t.Fatalf("intro mixed boundaries from different candidates: %+v, %v", mark, err)
	}
	if mark.validatedAt(60*time.Second).HasIntro || mark.validatedAt(100*time.Second).HasCredits {
		t.Fatal("out-of-runtime metadata was clamped or accepted")
	}
	if !mark.validatedAt(0).HasIntro || msDuration(9223372036854775807) != 0 {
		t.Fatal("unknown duration or millisecond overflow handling regressed")
	}
	credits, err := parseEmbySkipMark([]byte(`{"credits":[{"start_ms":50000,"end_ms":80000}]}`))
	if err != nil || credits.validatedAt(time.Minute).HasCredits || !credits.validatedAt(80*time.Second).HasCredits {
		t.Fatal("known credits end did not respect the actual runtime")
	}
	if _, err := parseEmbySkipMark([]byte(`{"intro":[{"end_ms":1.5}]}`)); err == nil {
		t.Fatal("fractional millisecond schema was accepted")
	}
}

func TestRemoteSkipKnownIntervalAndCompletedIdentity(t *testing.T) {
	var s remoteSkipState
	s.start("one")
	s.finish("one", embySkipMark{HasIntro: true, HasIntroStart: true, IntroStart: 30 * time.Second, IntroEnd: 60 * time.Second}, nil)
	if _, ok := s.takeIntro(10 * time.Second); ok {
		t.Fatal("skipped story before the actual intro begins")
	}
	if at, ok := s.takeIntro(30 * time.Second); !ok || at != 60*time.Second {
		t.Fatal("known intro interval did not skip")
	}
	if s.start("one") {
		t.Fatal("a completed key restarted and reset its one-shot")
	}
	if _, ok := s.takeIntro(30 * time.Second); ok {
		t.Fatal("completed-key refresh reset introDone")
	}
	s.start("end-only")
	s.finish("end-only", embySkipMark{HasIntro: true, IntroEnd: 53 * time.Second}, nil)
	if _, ok := s.takeIntro(10 * time.Second); ok || !s.get().HasIntro {
		t.Fatal("a null start was invented, or useful end-only metadata was lost")
	}
}

func TestRemoteSkipCancelRunRejectsSameKeyABAAndRedactsStatus(t *testing.T) {
	var s remoteSkipState
	ctx, oldRun, _ := s.startRun("same", "native")
	s.cancel()
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal("cancel did not interrupt the old request")
	}
	_, run, _ := s.startRun("same", "gateway")
	if s.finishRun("same", oldRun, embySkipMark{HasIntro: true, IntroEnd: time.Minute}, nil) {
		t.Fatal("an old same-key response was published")
	}
	if !s.finishRun("same", run, embySkipMark{Source: "untrusted-response-label"}, errors.New("https://private.invalid/?api_key=secret")) {
		t.Fatal("current response was rejected")
	}
	status := s.status()
	if status.State != "error" || status.Source != "gateway" || status.Error != "request_failed" || !status.Tried || status.Loading {
		t.Fatalf("unsafe or unstable status: %+v", status)
	}
	if strings.Contains(fmt.Sprint(status), "secret") || strings.Contains(fmt.Sprint(status), "untrusted") {
		t.Fatal("raw request/response details escaped into status")
	}
	if s.finishRun("same", run, embySkipMark{HasCredits: true, CreditsStart: time.Minute}, nil) {
		t.Fatal("duplicate completion changed an already completed run")
	}
}

func TestFetchEmbySkipMarksNativeQueryAndIdentity(t *testing.T) {
	const correct = `{"tmdb_id":42,"type":"tv","season":2,"episode":3,"source":"untrusted","intro":[{"start_ms":10000,"end_ms":50000}]}`
	for _, tc := range []struct {
		name, body string
		wantError  bool
	}{
		{"native", correct, false},
		{"wrong-id", strings.Replace(correct, `"tmdb_id":42`, `"tmdb_id":43`, 1), true},
		{"wrong-type", strings.Replace(correct, `"type":"tv"`, `"type":"movie"`, 1), true},
		{"wrong-season", strings.Replace(correct, `"season":2`, `"season":1`, 1), true},
		{"wrong-episode", strings.Replace(correct, `"episode":3`, `"episode":1`, 1), true},
		{"missing-identity", `{"intro":[{"start_ms":10000,"end_ms":50000}]}`, true},
		{"trailing-json", correct + `{}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v2/media" || r.URL.RawQuery != "episode=3&season=2&tmdb_id=42&type=tv" || r.Header.Get("Authorization") != "" {
					t.Error("native metadata request used the wrong route, identity or credentials")
				}
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			mark, err := fetchEmbySkipMarks(context.Background(), srv.Client(), srv.URL+"/v2/media", "42", "tv", 2, 3)
			if (err != nil) != tc.wantError {
				t.Fatalf("error = %v, expected error = %v", err, tc.wantError)
			}
			if err == nil && (mark.Source != "native" || !mark.HasIntroStart || mark.IntroStart != 10*time.Second) {
				t.Fatalf("native provenance or interval lost: %+v", mark)
			}
		})
	}
	endpoint, source, err := embySegmentsEndpoint("")
	if err != nil || endpoint.String() != embyNativeSegmentsURL || source != "native" {
		t.Fatal("default metadata endpoint still depends on localhost")
	}
}

func TestFetchEmbySkipMarksLimitsStatusAndCancellation(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Query().Get("tmdb") {
		case "1":
			w.WriteHeader(http.StatusTooManyRequests)
		case "2":
			_, _ = w.Write([]byte(strings.Repeat("x", embySegmentsMaxBody+1)))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	for _, tc := range []struct{ id, code string }{{"1", "http_429"}, {"2", "response_too_large"}} {
		_, err := fetchEmbySkipMarks(context.Background(), srv.Client(), srv.URL, tc.id, "movie", 0, 0)
		if remoteSkipErrorCode(err) != tc.code {
			t.Fatalf("diagnostic code = %q, want %q", remoteSkipErrorCode(err), tc.code)
		}
	}
	before := requests.Load()
	for _, id := range []string{"", "-1", "42&token=secret", "9223372036854775807"} {
		if _, err := fetchEmbySkipMarks(context.Background(), srv.Client(), srv.URL, id, "movie", 0, 0); err == nil {
			t.Fatal("invalid identity was accepted")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := fetchEmbySkipMarks(ctx, srv.Client(), srv.URL, "42", "movie", 0, 0); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled request was not cancelled")
	}
	if requests.Load() != before {
		t.Fatal("invalid/cancelled requests reached the mock server")
	}
	if _, err := fetchEmbySkipMarks(context.Background(), nil, "", "42", "movie", 0, 0); remoteSkipErrorCode(err) != "test_network_disabled" {
		t.Fatal("tests may not use implicit live HTTP")
	}
}

func TestEmbyRemoteSkipUsesStructuredEpisodeAndSeriesIdentity(t *testing.T) {
	t.Setenv("MYEMBY_GATEWAY_URL", "")
	p := &pluginApp{id: "emby"}
	pl := &pluginPlayer{card: plugin.CatalogCard{ContentKind: "series", TMDBID: "42"}, epIdx: 0,
		wantEpNum: 99, epSeason: "第二季", episodes: []plugin.EpisodeItem{{ID: "ep", Token: "ep", Key: "S02E03", Number: 3, Track: "第二季"}}}
	r, ok := embyRemoteSkipRequest(p, pl)
	if !ok || r.Season != 2 || r.Episode != 3 || r.Source != "native" || r.BaseURL != "" {
		t.Fatalf("structured identity was replaced with UI guesses: %+v/%v", r, ok)
	}
	pl.episodes[0].Key = "S00E03"
	if r, ok := embyRemoteSkipRequest(p, pl); !ok || r.Season != 0 || r.Episode != 3 {
		t.Fatal("explicit season zero was confused with an unknown season")
	}
	pl.episodes[0].Key = ""
	if _, ok := embyRemoteSkipRequest(p, pl); ok {
		t.Fatal("unknown season became season 1 from a Chinese display label")
	}
	pl.episodes[0].Key = "S02E03"
	pl.episodes[0].Number = 4
	if _, ok := embyRemoteSkipRequest(p, pl); ok {
		t.Fatal("conflicting structured episode numbers were accepted")
	}
	pl.episodes[0].Number = 3
	pl.wantEpToken = "not-loaded-episode"
	if _, ok := embyRemoteSkipRequest(p, pl); ok {
		t.Fatal("pending episode borrowed the previous episode's identity")
	}
	pl.wantEpToken = "ep"
	pl.card = plugin.CatalogCard{ContentKind: "episode", ID: "ep", WorkID: "series", TMDBID: "999", SeriesTMDBID: "42"}
	if r, ok := embyRemoteSkipRequest(p, pl); !ok || r.TMDBID != "42" {
		t.Fatal("episode TMDB id replaced its explicit series identity")
	}
	pl.card.SeriesTMDBID = ""
	if _, ok := embyRemoteSkipRequest(p, pl); ok {
		t.Fatal("episode TMDB id was treated as a series id")
	}
	p.homeSections = []plugin.FeedSection{{Cards: []plugin.CatalogCard{{ID: "series", ContentKind: "series", TMDBID: "43"}}}}
	if r, ok := embyRemoteSkipRequest(p, pl); !ok || r.TMDBID != "43" {
		t.Fatal("identified parent series fallback was lost")
	}
	dst := plugin.CatalogCard{ID: "ep", TMDBID: "999"}
	pluginEmbyMergeCardMetadata(&dst, plugin.CatalogCard{SeriesTMDBID: "42"})
	if dst.SeriesTMDBID != "42" || dst.TMDBID != "999" {
		t.Fatal("staged metadata dropped the additive series identity")
	}
}

func waitRemoteSkip(t *testing.T, state *remoteSkipState) remoteSkipStatus {
	t.Helper()
	deadline, tick := time.NewTimer(5*time.Second), time.NewTicker(time.Millisecond)
	defer deadline.Stop()
	defer tick.Stop()
	for {
		if status := state.status(); status.Tried {
			return status
		}
		select {
		case <-tick.C:
		case <-deadline.C:
			t.Fatal("mock remote skip request did not finish")
		}
	}
}

func TestEmbyRemoteSkipUIUsesOnlyInjectedMockAndDoesNotRestart(t *testing.T) {
	t.Setenv("MYEMBY_GATEWAY_URL", "http://127.0.0.1:1")
	a, p := &app{}, &pluginApp{id: "emby"}
	pl := &pluginPlayer{card: plugin.CatalogCard{ContentKind: "movie", TMDBID: "42"}}
	pl.stream = embyNativeTestStream()
	pl.stream.SkipMarkers = nil
	pl.pl.vp = &fakeHGVideoPlayer{dur: 120 * time.Second}
	a.pluginStartRemoteSkipFetch(p, pl)
	if pl.remoteSkip.status().State != "idle" {
		t.Fatal("ordinary UI test started an implicit network lookup")
	}
	var calls atomic.Int32
	pl.remoteSkip.fetcher = func(ctx context.Context, r remoteSkipRequest) (embySkipMark, error) {
		calls.Add(1)
		if r.Source != "gateway" || r.TMDBID != "42" || r.MediaType != "movie" {
			t.Error("explicit gateway mock lost its request identity")
		}
		return embySkipMark{HasIntro: true, HasIntroStart: true, IntroEnd: time.Minute, Source: "ignored-label"}, nil
	}
	a.pluginStartRemoteSkipFetch(p, pl)
	if status := waitRemoteSkip(t, &pl.remoteSkip); status.State != "ready" || status.Source != "gateway" {
		t.Fatalf("mock completion status = %+v", status)
	}
	if _, ok := pl.remoteSkip.takeIntro(time.Second); !ok {
		t.Fatal("mock intro not available")
	}
	a.pluginStartRemoteSkipFetch(p, pl)
	if calls.Load() != 1 {
		t.Fatal("completed metadata was requested again")
	}
	if _, ok := pl.remoteSkip.takeIntro(time.Second); ok {
		t.Fatal("repeat detail event reset the one-shot")
	}
}

func TestEmbyRemoteSkipStagedEpisodeAndSeriesIdentityEitherOrder(t *testing.T) {
	t.Setenv("MYEMBY_GATEWAY_URL", "")
	for _, enrichmentFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("enrichment-first-%v", enrichmentFirst), func(t *testing.T) {
			a, p, pl, provider := embyStagedFixture(t)
			pl.card = plugin.CatalogCard{ID: "work", WorkID: "series", ContentKind: "episode"}
			pl.detail.Card = pl.card
			baseCard := pl.card
			defer pl.remoteSkip.cancel()
			episodeGate, enrichmentGate := newEmbyStageGate(t), newEmbyStageGate(t)
			provider.detailBase = func(context.Context, string) (plugin.BaseDetailResult, error) {
				return plugin.BaseDetailResult{Detail: plugin.WorkDetail{Card: baseCard}, Enrichment: plugin.EnrichmentRequest{Scope: "fixture", IDs: []string{"work"}}}, nil
			}
			provider.allEpisodes = func(ctx context.Context, _ string) ([]plugin.EpisodeItem, error) {
				episodeGate.wait(ctx)
				return []plugin.EpisodeItem{{ID: "ep", Token: "ep", Number: 3, Key: "S02E03", Track: "第二季"}}, nil
			}
			provider.detailPatch = func(ctx context.Context, _ plugin.EnrichmentRequest) (plugin.WorkDetail, error) {
				enrichmentGate.wait(ctx)
				return plugin.WorkDetail{Card: plugin.CatalogCard{ID: "work", SeriesTMDBID: "42"}}, nil
			}
			var calls atomic.Int32
			pl.remoteSkip.fetcher = func(_ context.Context, r remoteSkipRequest) (embySkipMark, error) {
				calls.Add(1)
				if r.TMDBID != "42" || r.Season != 2 || r.Episode != 3 || r.MediaType != "tv" {
					t.Error("staged lookup used an incomplete or episode-level identity")
				}
				return embySkipMark{HasIntro: true, HasIntroStart: true, IntroEnd: 50 * time.Second}, nil
			}
			a.pluginLoadDetailAndEpisodes(p, pl, false)
			embyStagePost(t, a)() // base detail can publish before either optional identity input
			embyStageStarted(t, episodeGate)
			embyStageStarted(t, enrichmentGate)
			first, second := episodeGate, enrichmentGate
			if enrichmentFirst {
				first, second = second, first
			}
			first.open()
			embyStagePost(t, a)()
			if calls.Load() != 0 {
				t.Fatal("lookup started before both structured identity inputs arrived")
			}
			second.open()
			embyStagePost(t, a)()
			if calls.Load() != 0 {
				t.Fatal("detail-only metadata triggered a public timing request")
			}
			pl.detailOnly = false
			pl.stream = embyNativeTestStream()
			pl.stream.SkipMarkers = nil
			pl.pl.vp = &fakeHGVideoPlayer{dur: 120 * time.Second}
			a.pluginStartRemoteSkipFetch(p, pl)
			if status := waitRemoteSkip(t, &pl.remoteSkip); status.State != "ready" || calls.Load() != 1 {
				t.Fatal("arrival order prevented or duplicated the native lookup")
			}
			if pl.card.TMDBID != "" || pl.card.SeriesTMDBID != "42" {
				t.Fatal("series bridge changed the episode's own TMDB identity")
			}
		})
	}
}
