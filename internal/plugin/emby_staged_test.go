package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Every server, credential and profile in these tests is a disposable fixture.
// Gates prove ordering without relying on wall-clock performance or real media.
type stagedGate struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	open    sync.Once
}

func newStagedGate() *stagedGate {
	return &stagedGate{entered: make(chan struct{}), release: make(chan struct{})}
}

func (g *stagedGate) unblock() { g.open.Do(func() { close(g.release) }) }

func (g *stagedGate) wait(r *http.Request) bool {
	g.once.Do(func() { close(g.entered) })
	select {
	case <-g.release:
		return true
	case <-r.Context().Done():
		return false
	}
}

func stagedWait(t *testing.T, ch <-chan struct{}, name string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("fixture did not reach %s", name)
	}
}

func TestEmbyStagedDetailDoesNotWaitForOptionalMetadata(t *testing.T) {
	t.Parallel()
	mock, _ := newMockEmbyServer(t, "/emby")
	t.Cleanup(mock.Close)
	var itemCalls, similarCalls, tmdbCalls atomic.Int32
	similarGate, tmdbGate := newStagedGate(), newStagedGate()
	emby := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/emby/Users/u_admin_01/Items/hero":
			itemCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id": "hero", "Name": "Native title", "Type": "Movie", "Overview": "Native overview",
				"PremiereDate": "2025-01-02T00:00:00Z", "OfficialRating": "PG",
				"ImageTags": map[string]string{"Logo": "native-logo"}, "BackdropImageTags": []string{"native-backdrop"},
				"ProviderIds": map[string]string{"Tmdb": "42"},
				"People":      []map[string]string{{"Id": "person", "Name": "Native actor", "Type": "Actor", "Role": "Lead"}},
			})
		case "/emby/Items/hero/Similar":
			similarCalls.Add(1)
			if similarGate.wait(r) {
				_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]any{{"Id": "related", "Name": "Related", "Type": "Movie"}}})
			}
		default:
			mock.Config.Handler.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(emby.Close)
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tmdbCalls.Add(1)
		if tmdbGate.wait(r) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"title": "Localized title", "overview": "Optional overview", "vote_average": 8.4,
				"images":   map[string]any{"logos": []map[string]string{{"file_path": "/optional-logo.png"}}},
				"networks": []map[string]string{{"name": "Fixture platform", "logo_path": "/platform.png"}},
			})
		}
	}))
	t.Cleanup(tmdb.Close)
	t.Cleanup(similarGate.unblock)
	t.Cleanup(tmdbGate.unblock)
	inst := openTestEmby(t, emby.URL, RegistryOptions{})
	if _, err := inst.(Configurable).CallAction(context.Background(), "set_tmdb_key", map[string]string{"value": "fixture-only-key", "tmdb_api_base": tmdb.URL}); err != nil {
		t.Fatal(err)
	}
	p := inst.(StagedEnrichment)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	base, err := p.BaseDetail(ctx, "hero")
	if err != nil {
		t.Fatal("base waited for optional sources:", err)
	}
	if itemCalls.Load() != 1 || similarCalls.Load() != 0 || tmdbCalls.Load() != 0 {
		t.Fatal("base detail must make exactly one native item request and no optional requests")
	}
	if base.Detail.Card.Title != "Native title" || base.Detail.Description != "Native overview" || len(base.Detail.People) != 1 || len(base.Detail.Backdrops) != 1 || base.Detail.PremiereDate == "" || base.Detail.OfficialRating != "PG" {
		t.Fatal("fast path discarded native detail metadata")
	}
	if len(base.Enrichment.Scope) != 64 || !slices.Equal(base.Enrichment.IDs, []string{"hero"}) {
		t.Fatal("base detail omitted opaque, work-bound continuation")
	}
	type result struct {
		detail WorkDetail
		err    error
	}
	done := make(chan result, 1)
	go func() { d, err := p.EnrichDetail(ctx, base.Enrichment); done <- result{d, err} }()
	stagedWait(t, tmdbGate.entered, "TMDB gate")
	stagedWait(t, similarGate.entered, "Similar gate")
	select {
	case <-done:
		t.Fatal("optional detail returned before gated sources settled")
	default:
	}
	tmdbGate.unblock()
	similarGate.unblock()
	got := <-done
	if got.err != nil {
		t.Fatal(got.err)
	}
	if itemCalls.Load() != 1 || tmdbCalls.Load() != 1 || similarCalls.Load() != 1 {
		t.Fatal("enrichment repeated the base item or optional requests")
	}
	if got.detail.Description != "Native overview" || !strings.Contains(got.detail.Card.TitleLogoURL, "/Images/Logo") || got.detail.Card.TMDBTitle != "Localized title" || len(got.detail.Card.Platforms) != 1 || len(got.detail.Related) != 1 || len(got.detail.Variants) != 1 {
		t.Fatal("enrichment lost native precedence or deferred metadata")
	}
}

func TestEmbyStagedHomeBoundsLibrariesAndStartsRowsTogether(t *testing.T) {
	t.Parallel()
	mock, _ := newMockEmbyServer(t, "/emby")
	t.Cleanup(mock.Close)
	resumeGate := newStagedGate()
	started := make(chan struct{}, 16)
	var latestCalls, resumeCalls, nextCalls, fullCalls atomic.Int32
	emby := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/Views"):
			var libs []map[string]string
			for i := 0; i < 9; i++ {
				libs = append(libs, map[string]string{"Id": fmt.Sprintf("lib%d", i), "Name": fmt.Sprintf("Library %d", i), "CollectionType": "movies"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": libs})
		case strings.HasSuffix(r.URL.Path, "/Items/Resume"):
			resumeCalls.Add(1)
			if resumeGate.wait(r) {
				_ = json.NewEncoder(w).Encode(map[string]any{"Items": []any{}})
			}
		case strings.HasSuffix(r.URL.Path, "/Shows/NextUp"):
			nextCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": []any{}})
		case strings.HasSuffix(r.URL.Path, "/Items/Latest"):
			latestCalls.Add(1)
			started <- struct{}{}
			if slices.Contains(strings.Split(r.URL.Query().Get("Fields"), ","), "MediaSources") {
				t.Error("base shelf fetched full playable sources")
			}
			id := r.URL.Query().Get("ParentId")
			_ = json.NewEncoder(w).Encode([]map[string]any{{"Id": id, "Name": id, "Type": "Movie", "BackdropImageTags": []string{"b"}}})
		case strings.HasPrefix(r.URL.Path, "/emby/Users/u_admin_01/Items/"):
			fullCalls.Add(1)
			id := strings.TrimPrefix(r.URL.Path, "/emby/Users/u_admin_01/Items/")
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": id, "Name": "Full " + id, "Type": "Movie", "Overview": "Full overview"})
		default:
			mock.Config.Handler.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(emby.Close)
	t.Cleanup(resumeGate.unblock)
	inst := openTestEmby(t, emby.URL, RegistryOptions{})
	p := inst.(StagedEnrichment)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	type result struct {
		base BaseHomeResult
		err  error
	}
	done := make(chan result, 1)
	go func() { b, err := p.BaseHomeFeed(ctx, ""); done <- result{b, err} }()
	stagedWait(t, resumeGate.entered, "Resume gate")
	for i := 0; i < 4; i++ {
		stagedWait(t, started, "Latest while Resume remains gated")
	}
	if latestCalls.Load() != 4 || fullCalls.Load() != 0 {
		t.Fatal("first page must issue only four library rows and no hero lookups")
	}
	resumeGate.unblock()
	first := <-done
	if first.err != nil {
		t.Fatal(first.err)
	}
	if len(first.base.Feed.Sections) != 4 || !first.base.Feed.HasMore || first.base.Feed.NextCursor == "" || len(first.base.Enrichment.IDs) != 4 {
		t.Fatal("first library page omitted rows or continuation")
	}
	second, err := p.BaseHomeFeed(ctx, first.base.Feed.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	third, err := p.BaseHomeFeed(ctx, second.Feed.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Feed.Sections) != 4 || len(third.Feed.Sections) != 1 || third.Feed.HasMore || third.Feed.NextCursor != "" || latestCalls.Load() != 9 || resumeCalls.Load() != 1 || nextCalls.Load() != 1 || fullCalls.Load() != 0 {
		t.Fatal("bounded home pagination repeated or lost library/request rows")
	}
	cards, err := p.EnrichHome(ctx, first.base.Enrichment)
	if err != nil || len(cards) != 4 || fullCalls.Load() != 4 {
		t.Fatalf("selected hero enrichment: cards=%d err=%v requests=%d", len(cards), err, fullCalls.Load())
	}
	for _, card := range cards {
		if card.Description != "Full overview" || card.BackdropURL == "" {
			t.Fatal("hero enrichment lost full native data or shelf artwork")
		}
	}
	if _, err := inst.(Configurable).CallAction(ctx, "toggle_library", map[string]string{"id": "lib8", "enabled": "false"}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.BaseHomeFeed(ctx, first.base.Feed.NextCursor); err == nil || latestCalls.Load() != 9 {
		t.Fatal("stale library cursor must be rejected before any fetch")
	}
}

func TestEmbyStagedChannelsBoundConcurrentGenres(t *testing.T) {
	t.Parallel()
	mock, _ := newMockEmbyServer(t, "/emby")
	t.Cleanup(mock.Close)
	gate := newStagedGate()
	started := make(chan struct{}, 16)
	var calls atomic.Int32
	emby := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/Views"):
			var libs []map[string]string
			for i := 0; i < 9; i++ {
				libs = append(libs, map[string]string{"Id": fmt.Sprintf("lib%d", i), "Name": "Library"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": libs})
		case strings.HasSuffix(r.URL.Path, "/Genres"):
			calls.Add(1)
			started <- struct{}{}
			if gate.wait(r) {
				_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]string{{"Name": "Drama"}}})
			}
		default:
			mock.Config.Handler.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(emby.Close)
	t.Cleanup(gate.unblock)
	inst := openTestEmby(t, emby.URL, RegistryOptions{})
	done := make(chan error, 1)
	go func() { _, err := inst.Channels(context.Background()); done <- err }()
	for i := 0; i < 4; i++ {
		stagedWait(t, started, "concurrent Genres")
	}
	if calls.Load() != 4 {
		t.Fatal("Genres must use four bounded workers")
	}
	gate.unblock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 9 {
		t.Fatal("bounded Genres omitted libraries")
	}
	if _, err := inst.Channels(context.Background()); err != nil || calls.Load() != 9 {
		t.Fatal("warm Genres should be cached")
	}
}

func TestEmbyStagedRejectsStaleScopeAndInflightBase(t *testing.T) {
	t.Parallel()
	mock, _ := newMockEmbyServer(t, "/emby")
	t.Cleanup(mock.Close)
	gate := newStagedGate()
	var detailCalls atomic.Int32
	emby := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/Items/shared") {
			detailCalls.Add(1)
			if strings.Contains(r.URL.Path, "/u_admin_01/") && !gate.wait(r) {
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": "shared", "Name": r.URL.Path, "Type": "Movie", "MediaSources": []any{}})
			return
		}
		mock.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(emby.Close)
	t.Cleanup(gate.unblock)
	inst := openTestEmby(t, emby.URL, RegistryOptions{})
	p := inst.(StagedEnrichment)
	done := make(chan error, 1)
	go func() { _, err := p.BaseDetail(context.Background(), "shared"); done <- err }()
	stagedWait(t, gate.entered, "old account item")
	switchEmbyProgressAccount(t, inst, emby.URL)
	gate.unblock()
	if err := <-done; err == nil || !strings.Contains(err.Error(), "连接已更改") {
		t.Fatalf("old account base was published: %v", err)
	}
	current, err := p.BaseDetail(context.Background(), "shared")
	if err != nil || !strings.Contains(current.Detail.Card.Title, "/u_guest_02/") {
		t.Fatal("new account reused old item metadata")
	}
	before := detailCalls.Load()
	stale := current.Enrichment
	stale.Scope = strings.Repeat("0", 64)
	if _, err := p.EnrichDetail(context.Background(), stale); err == nil || detailCalls.Load() != before {
		t.Fatal("stale continuation made requests")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.EnrichDetail(canceled, current.Enrichment); !errors.Is(err, context.Canceled) || detailCalls.Load() != before {
		t.Fatal("canceled continuation made requests")
	}
}

func TestEmbyStagedEnrichmentRejectsAccountChangeDuringAwait(t *testing.T) {
	t.Parallel()
	mock, _ := newMockEmbyServer(t, "/emby")
	t.Cleanup(mock.Close)
	gate := newStagedGate()
	var similarCalls atomic.Int32
	emby := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/Items/shared"):
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": "shared", "Name": r.URL.Path, "Type": "Movie"})
		case r.URL.Path == "/emby/Items/shared/Similar":
			similarCalls.Add(1)
			if r.Header.Get("X-Emby-Token") != "tok_emby_pw_88887777" {
				t.Error("old enrichment used new account credentials")
			}
			if gate.wait(r) {
				_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]string{{"Id": "related-old", "Name": "Old account result", "Type": "Movie"}}})
			}
		default:
			mock.Config.Handler.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(emby.Close)
	t.Cleanup(gate.unblock)
	inst := openTestEmby(t, emby.URL, RegistryOptions{})
	p := inst.(StagedEnrichment)
	base, err := p.BaseDetail(context.Background(), "shared")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := p.EnrichDetail(context.Background(), base.Enrichment); done <- err }()
	stagedWait(t, gate.entered, "old account enrichment")
	switchEmbyProgressAccount(t, inst, emby.URL)
	gate.unblock()
	if err := <-done; err == nil || !strings.Contains(err.Error(), "连接已更改") {
		t.Fatalf("old account enrichment was published: %v", err)
	}
	if similarCalls.Load() != 1 {
		t.Fatal("stale enrichment repeated an optional request")
	}
	current, err := p.BaseDetail(context.Background(), "shared")
	if err != nil || current.Enrichment.Scope == base.Enrichment.Scope || !strings.Contains(current.Detail.Card.Title, "/u_guest_02/") || len(current.Detail.Related) != 0 {
		t.Fatal("late enrichment contaminated new account metadata")
	}
}

func TestEmbyStagedHomePreservesEpisodeGenresWithoutNPlusOne(t *testing.T) {
	for _, tc := range []struct {
		name   string
		heroes bool
		evict  bool
	}{{"heroes-and-episodes", true, false}, {"episodes-only", false, false}, {"evicted-base-snapshot", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mock, _ := newMockEmbyServer(t, "/emby")
			t.Cleanup(mock.Close)
			var fullCalls, episodeRecoveryCalls, seriesBatchCalls atomic.Int32
			episode := func(id string) map[string]any {
				series := "series-a"
				if strings.HasPrefix(id, "next") {
					series = "series-b"
				}
				return map[string]any{"Id": id, "Name": "Episode", "Type": "Episode", "SeriesId": series, "SeriesName": "Series", "IndexNumber": 1, "ParentIndexNumber": 1}
			}
			emby := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/Items/Resume") || strings.HasSuffix(r.URL.Path, "/Shows/NextUp"):
					prefix := "resume"
					if strings.HasSuffix(r.URL.Path, "/Shows/NextUp") {
						prefix = "next"
					}
					var items []map[string]any
					for i := 0; i < 12; i++ {
						items = append(items, episode(fmt.Sprintf("%s%d", prefix, i)))
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"Items": items})
				case strings.HasSuffix(r.URL.Path, "/Items/Latest"):
					items := []map[string]any{}
					if tc.heroes {
						for i := 0; i < 8; i++ {
							items = append(items, map[string]any{"Id": fmt.Sprintf("hero%d", i), "Name": "Hero", "Type": "Movie", "BackdropImageTags": []string{"b"}})
						}
					}
					_ = json.NewEncoder(w).Encode(items)
				case r.URL.Path == "/emby/Users/u_admin_01/Items" && r.URL.Query().Get("Ids") != "":
					ids := strings.Split(r.URL.Query().Get("Ids"), ",")
					var items []map[string]any
					if strings.HasPrefix(ids[0], "series-") {
						seriesBatchCalls.Add(1)
						if len(ids) != 2 {
							t.Error("parent series must be deduplicated into one batch")
						}
						for _, id := range ids {
							items = append(items, map[string]any{"Id": id, "Name": "Parent series", "Type": "Series", "Genres": []string{"动画"}})
						}
					} else {
						episodeRecoveryCalls.Add(1)
						if len(ids) != 24 {
							t.Error("evicted episode identities must be recovered in one batch")
						}
						for _, id := range ids {
							items = append(items, episode(id))
						}
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"Items": items})
				case strings.HasPrefix(r.URL.Path, "/emby/Users/u_admin_01/Items/"):
					fullCalls.Add(1)
					id := strings.TrimPrefix(r.URL.Path, "/emby/Users/u_admin_01/Items/")
					if !strings.HasPrefix(id, "hero") {
						t.Error("episode genre enrichment issued an individual item request")
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"Id": id, "Name": "Full hero", "Type": "Movie", "BackdropImageTags": []string{"b"}})
				default:
					mock.Config.Handler.ServeHTTP(w, r)
				}
			}))
			t.Cleanup(emby.Close)
			inst := openTestEmby(t, emby.URL, RegistryOptions{})
			p := inst.(StagedEnrichment)
			base, err := p.BaseHomeFeed(context.Background(), "")
			if err != nil {
				t.Fatal(err)
			}
			wantHeroes := 0
			if tc.heroes {
				wantHeroes = 7
			}
			if len(base.Enrichment.IDs) != wantHeroes || len(base.Enrichment.SeriesEpisodeIDs) != 24 || fullCalls.Load() != 0 || seriesBatchCalls.Load() != 0 {
				t.Fatal("base made optional requests or lost bounded work identities")
			}
			if tc.evict {
				for i := 0; i < 40; i++ {
					value := "fixture"
					inst.(*scriptInstance).cached(fmt.Sprintf("eviction-fixture-%d", i), &value)
				}
			}
			cards, err := p.EnrichHome(context.Background(), base.Enrichment)
			if err != nil {
				t.Fatal(err)
			}
			wantRecovery := int32(0)
			if tc.evict {
				wantRecovery = 1
			}
			if len(cards) != wantHeroes+24 || fullCalls.Load() != int32(wantHeroes) || seriesBatchCalls.Load() != 1 || episodeRecoveryCalls.Load() != wantRecovery {
				t.Fatalf("unbounded or missing enrichment: cards=%d full=%d parents=%d recovery=%d", len(cards), fullCalls.Load(), seriesBatchCalls.Load(), episodeRecoveryCalls.Load())
			}
			for _, card := range cards {
				if strings.HasPrefix(card.ID, "hero") {
					continue
				}
				if card.KindLabel != "动漫" || !slices.Equal(card.Genres, []string{"动画"}) || card.Title != "" || card.Social != nil || card.PositionSec != 0 || card.PosterURL != "" {
					t.Fatal("episode genre patch lost source labels or included mutable presentation state")
				}
			}
		})
	}
}

func TestEmbyStagedDetailEnrichmentDoesNotRewriteProgressCache(t *testing.T) {
	t.Parallel()
	mock, _ := newMockEmbyServer(t, "/emby")
	t.Cleanup(mock.Close)
	gate := newStagedGate()
	var itemCalls atomic.Int32
	emby := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/emby/Users/u_admin_01/Items/hero":
			n := itemCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id": "hero", "Name": "Hero", "Type": "Movie", "MediaSources": []any{},
				"UserData": map[string]any{"PlaybackPositionTicks": int64(n) * 10 * 10_000_000},
			})
		case "/emby/Items/hero/Similar":
			if gate.wait(r) {
				_ = json.NewEncoder(w).Encode(map[string]any{"Items": []any{}})
			}
		default:
			mock.Config.Handler.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(emby.Close)
	t.Cleanup(gate.unblock)
	inst := openTestEmby(t, emby.URL, RegistryOptions{})
	p := inst.(StagedEnrichment)
	base, err := p.BaseDetail(context.Background(), "hero")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := p.EnrichDetail(context.Background(), base.Enrichment); done <- err }()
	stagedWait(t, gate.entered, "old metadata enrichment")
	if fresh, err := p.BaseDetail(context.Background(), "hero"); err != nil || fresh.Detail.Card.PositionSec != 20 {
		t.Fatal("newer native progress fixture was not loaded")
	}
	gate.unblock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	episodes, err := inst.AllEpisodes(context.Background(), "hero")
	if err != nil || len(episodes) != 1 || episodes[0].PositionSec != 20 || itemCalls.Load() != 2 {
		t.Fatal("late optional metadata replaced newer cached playback progress")
	}
}
