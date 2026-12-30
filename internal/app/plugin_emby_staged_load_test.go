package app

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/plugin"
)

// Gates control completion order, not elapsed time. Ignoring cancellation is
// intentional: providers can finish successfully after cancellation, and the
// UI must still discard their already-queued callbacks.
type embyStageGate struct {
	started chan context.Context
	release chan struct{}
	once    sync.Once
}

func newEmbyStageGate(t *testing.T) *embyStageGate {
	t.Helper()
	g := &embyStageGate{started: make(chan context.Context, 8), release: make(chan struct{})}
	t.Cleanup(g.open)
	return g
}

func (g *embyStageGate) open() { g.once.Do(func() { close(g.release) }) }
func (g *embyStageGate) wait(ctx context.Context) {
	g.started <- ctx
	<-g.release
}

func embyStageStarted(t *testing.T, g *embyStageGate) context.Context {
	t.Helper()
	select {
	case ctx := <-g.started:
		return ctx
	case <-time.After(giveUp):
		t.Fatal("staged request did not start")
		return nil
	}
}

func embyStagePost(t *testing.T, a *app) func() {
	t.Helper()
	select {
	case fn := <-a.posted:
		return fn
	case <-time.After(giveUp):
		t.Fatal("staged request did not publish its own result")
		return nil
	}
}

func embyStageUntil(t *testing.T, a *app, done func() bool) {
	t.Helper()
	for !done() {
		embyStagePost(t, a)()
	}
}

type embyStagedTestPlugin struct {
	*fakeEmbyDesktopPlugin
	homeBase                                                 func(context.Context, string) (plugin.BaseHomeResult, error)
	detailBase                                               func(context.Context, string) (plugin.BaseDetailResult, error)
	homePatch                                                func(context.Context, plugin.EnrichmentRequest) ([]plugin.CatalogCard, error)
	detailPatch                                              func(context.Context, plugin.EnrichmentRequest) (plugin.WorkDetail, error)
	allEpisodes                                              func(context.Context, string) ([]plugin.EpisodeItem, error)
	homeCalls, detailCalls, homePatchCalls, detailPatchCalls atomic.Int32
}

func (f *embyStagedTestPlugin) BaseHomeFeed(ctx context.Context, cursor string) (plugin.BaseHomeResult, error) {
	f.homeCalls.Add(1)
	if f.homeBase != nil {
		return f.homeBase(ctx, cursor)
	}
	return plugin.BaseHomeResult{}, plugin.ErrUnsupported
}

func (f *embyStagedTestPlugin) BaseDetail(ctx context.Context, id string) (plugin.BaseDetailResult, error) {
	f.detailCalls.Add(1)
	if f.detailBase != nil {
		return f.detailBase(ctx, id)
	}
	return plugin.BaseDetailResult{}, plugin.ErrUnsupported
}

func (f *embyStagedTestPlugin) EnrichHome(ctx context.Context, req plugin.EnrichmentRequest) ([]plugin.CatalogCard, error) {
	f.homePatchCalls.Add(1)
	if f.homePatch != nil {
		return f.homePatch(ctx, req)
	}
	return nil, plugin.ErrUnsupported
}

func (f *embyStagedTestPlugin) EnrichDetail(ctx context.Context, req plugin.EnrichmentRequest) (plugin.WorkDetail, error) {
	f.detailPatchCalls.Add(1)
	if f.detailPatch != nil {
		return f.detailPatch(ctx, req)
	}
	return plugin.WorkDetail{}, plugin.ErrUnsupported
}

func (f *embyStagedTestPlugin) AllEpisodes(ctx context.Context, id string) ([]plugin.EpisodeItem, error) {
	if f.allEpisodes != nil {
		return f.allEpisodes(ctx, id)
	}
	return f.fakeEmbyDesktopPlugin.AllEpisodes(ctx, id)
}

func embyStagedFixture(t *testing.T) (*app, *pluginApp, *pluginPlayer, *embyStagedTestPlugin) {
	t.Helper()
	f := &embyStagedTestPlugin{fakeEmbyDesktopPlugin: newFakeEmbyDesktopPlugin()}
	f.configured = true
	f.homeOverride = []plugin.FeedSection{}
	card := plugin.CatalogCard{ID: "work", Title: "seed", ContentKind: "series"}
	pl := &pluginPlayer{pluginID: "emby", card: card, detail: plugin.WorkDetail{Card: card}, epIdx: -1, detailOnly: true}
	p := &pluginApp{id: "emby", inst: f, player: pl, root: pluginRootHome}
	p.stack = []*pluginPage{{kind: pluginPagePlayer, player: pl}}
	a := &app{plugins: map[string]*pluginApp{"emby": p}, posted: make(chan func(), 64)}
	t.Cleanup(func() {
		pluginCancelEmbyDetail(pl)
		if p.rexHomeCancel != nil {
			p.rexHomeCancel()
		}
	})
	return a, p, pl, f
}

func TestPluginEmbyStagedDetailAndEpisodesPublishIndependently(t *testing.T) {
	for _, detailFirst := range []bool{true, false} {
		name := "episodes-first"
		if detailFirst {
			name = "detail-first"
		}
		t.Run(name, func(t *testing.T) {
			a, p, pl, f := embyStagedFixture(t)
			detailGate, epsGate, enrichGate := newEmbyStageGate(t), newEmbyStageGate(t), newEmbyStageGate(t)
			f.detailBase = func(ctx context.Context, id string) (plugin.BaseDetailResult, error) {
				detailGate.wait(ctx)
				return plugin.BaseDetailResult{Detail: plugin.WorkDetail{Card: plugin.CatalogCard{ID: id, Title: "native detail"}, People: []plugin.WorkPerson{{Name: "native actor"}}, Description: "native synopsis"}, Enrichment: plugin.EnrichmentRequest{Scope: "account-a", IDs: []string{id}}}, nil
			}
			f.allEpisodes = func(ctx context.Context, _ string) ([]plugin.EpisodeItem, error) {
				epsGate.wait(ctx)
				return []plugin.EpisodeItem{{ID: "ep", Token: "ep", Number: 1}}, nil
			}
			f.detailPatch = func(ctx context.Context, _ plugin.EnrichmentRequest) (plugin.WorkDetail, error) {
				enrichGate.wait(ctx)
				return plugin.WorkDetail{Card: plugin.CatalogCard{ID: "work", EnglishTitle: "Enriched title"}}, nil
			}
			a.pluginLoadDetailAndEpisodes(p, pl, false)
			embyStageStarted(t, detailGate)
			embyStageStarted(t, epsGate)
			if detailFirst {
				detailGate.open()
				embyStagePost(t, a)()
				if pl.card.Title != "native detail" || len(pl.detail.People) != 1 || len(pl.episodes) != 0 {
					t.Fatal("native details waited for episodes or lost rich fields")
				}
				epsGate.open()
			} else {
				epsGate.open()
				embyStagePost(t, a)()
				if len(pl.episodes) != 1 || pl.currentEpisodeToken() != "ep" || pl.card.Title != "seed" {
					t.Fatal("playable episodes waited for native details")
				}
				detailGate.open()
			}
			embyStagePost(t, a)()
			embyStageStarted(t, enrichGate)
			if pl.detailLoading || !pl.detailLoaded || pl.card.EnglishTitle != "" {
				t.Fatal("external enrichment held the base spinner")
			}
			pl.episodes[0].PositionSec = 42
			enrichGate.open()
			embyStagePost(t, a)()
			if pl.card.EnglishTitle != "Enriched title" || pl.detail.Description != "native synopsis" || pl.detail.People[0].Name != "native actor" || pl.episodes[0].PositionSec != 42 {
				t.Fatal("enrichment erased native detail or live episode progress")
			}
		})
	}
}

func TestPluginEmbyStagedHomePublishesBeforeEnrichment(t *testing.T) {
	a, p, _, f := embyStagedFixture(t)
	gate := newEmbyStageGate(t)
	f.homeBase = func(_ context.Context, _ string) (plugin.BaseHomeResult, error) {
		return plugin.BaseHomeResult{Feed: plugin.HomeFeed{Sections: []plugin.FeedSection{{ID: "latest", Cards: []plugin.CatalogCard{{ID: "work", Title: "native", Social: &plugin.NoteSocial{Collected: true}, PositionSec: 31, ProgressPercent: 42, BackdropURL: "native-art"}}}}, HasMore: true, NextCursor: "next"}, Enrichment: plugin.EnrichmentRequest{Scope: "account-a", IDs: []string{"work"}}}, nil
	}
	f.homePatch = func(ctx context.Context, _ plugin.EnrichmentRequest) ([]plugin.CatalogCard, error) {
		gate.wait(ctx)
		return []plugin.CatalogCard{{ID: "work", Title: "enriched", Social: &plugin.NoteSocial{}, PositionSec: 0}, {ID: "unrequested", Title: "must not be added"}}, nil
	}
	a.pluginLoadHomeFor(p, false)
	embyStageUntil(t, a, func() bool { return p.homeLoaded })
	embyStageStarted(t, gate)
	if p.homeLoading || !p.homeLoaded || len(p.homeSections) != 1 || p.homeCursor != "next" || !p.homeHasMore {
		t.Fatal("home base remained hidden behind enrichment")
	}
	card := &p.homeSections[0].Cards[0]
	if card.Title != "native" {
		t.Fatal("enrichment ran before its gate")
	}
	card.PositionSec = 55
	gate.open()
	embyStageUntil(t, a, func() bool { return card.Title == "enriched" })
	if card.Title != "enriched" || !card.Social.Collected || card.PositionSec != 55 || card.ProgressPercent != 42 || card.BackdropURL != "native-art" || len(p.homeSections[0].Cards) != 1 {
		t.Fatal("metadata patch overwrote home identity/social/progress or erased artwork")
	}
}

func TestPluginEmbyStagedPlaybackDoesNotWaitForDetail(t *testing.T) {
	for _, mode := range []string{"direct", "choose-visible-episode"} {
		t.Run(mode, func(t *testing.T) {
			env := newPluginTestEnv(t)
			f := &embyStagedTestPlugin{fakeEmbyDesktopPlugin: newFakeEmbyDesktopPlugin()}
			f.configured = true
			f.homeOverride = []plugin.FeedSection{}
			f.episodes = []plugin.EpisodeItem{{ID: "ep", Token: "ep", Number: 1}}
			f.stream = plugin.ResolvedStream{StreamURL: "staged-fake.mp4", URLKind: "mp4"}
			gate := newEmbyStageGate(t)
			f.detailBase = func(ctx context.Context, id string) (plugin.BaseDetailResult, error) {
				gate.wait(ctx)
				return plugin.BaseDetailResult{Detail: plugin.WorkDetail{Card: plugin.CatalogCard{ID: id, Title: "native"}}}, nil
			}
			m := registerFakeEmbyDesktopAs(env.a, f.fakeEmbyDesktopPlugin, "emby")
			env.a.ensurePluginRegistry().RegisterCustom(m, func(man plugin.Manifest, _ plugin.RuntimeConfig, hist *plugin.HistoryStore) (plugin.Instance, error) {
				f.M, f.Hist = man, hist
				return f, nil
			})
			env.a.switchMode(pluginMode("emby"))
			p := env.a.activePlugin()
			env.a.pluginOpenCardWithPlayback(p, plugin.CatalogCard{ID: "work", Title: "seed", ContentKind: "series"}, mode == "direct")
			pl := p.player
			ctx := embyStageStarted(t, gate)
			if mode != "direct" {
				env.wait(t, "selectable episodes before details", func() bool { return len(pl.episodes) == 1 })
				env.a.pluginPlayEpisodeFor(p, 0)
			}
			env.wait(t, "fake playback before details", func() bool { return pl.pl.vp != nil && !pl.loading })
			if pl.card.Title != "seed" || pl.detailLoaded || pl.currentEpisodeToken() != "ep" || ctx.Err() != nil {
				t.Fatal("playback waited for or incorrectly cancelled the native details")
			}
			gate.open()
			env.wait(t, "native detail after playback", func() bool { return pl.detailLoaded })
			if pl.card.Title != "native" || pl.pl.vp == nil || env.lastStreamURL() != "staged-fake.mp4" || f.detailPatchCalls.Load() != 0 {
				t.Fatal("later details disrupted playback or an empty continuation was called")
			}
		})
	}
}

func TestPluginEmbyStagedHomeEnrichesEpisodeGenresWithoutHeroIDs(t *testing.T) {
	a, p, _, f := embyStagedFixture(t)
	p.homeGen, p.homeHasMore, p.homeCursor = 3, true, "page"
	gate := newEmbyStageGate(t)
	f.homeBase = func(context.Context, string) (plugin.BaseHomeResult, error) {
		return plugin.BaseHomeResult{Feed: plugin.HomeFeed{Sections: []plugin.FeedSection{{ID: "resume", Cards: []plugin.CatalogCard{{ID: "ep", WorkID: "series", ContentKind: "episode", PositionSec: 64}}}}}, Enrichment: plugin.EnrichmentRequest{Scope: "account-a", SeriesEpisodeIDs: []string{"ep"}}}, nil
	}
	f.homePatch = func(ctx context.Context, req plugin.EnrichmentRequest) ([]plugin.CatalogCard, error) {
		gate.wait(ctx)
		return []plugin.CatalogCard{{ID: req.SeriesEpisodeIDs[0], WorkID: "bad", ContentKind: "series", Genres: []string{"Sci-Fi"}, KindLabel: "Series"}}, nil
	}
	a.pluginLoadHomeFor(p, true)
	embyStagePost(t, a)()
	embyStageStarted(t, gate)
	gate.open()
	embyStagePost(t, a)()
	card := p.homeSections[0].Cards[0]
	if len(card.Genres) != 1 || card.KindLabel != "Series" || card.ID != "ep" || card.WorkID != "series" || card.ContentKind != "episode" || card.PositionSec != 64 || f.homePatchCalls.Load() != 1 {
		t.Fatal("episode genre continuation was dropped or rewrote identity/progress")
	}
}

func TestPluginEmbyStagedHomeRejectsStaleBaseAndPatch(t *testing.T) {
	for _, stage := range []string{"base", "patch"} {
		for _, invalidate := range []string{"generation", "instance", "account", "cancel"} {
			t.Run(stage+"/"+invalidate, func(t *testing.T) {
				a, p, _, f := embyStagedFixture(t)
				p.homeGen, p.homeHasMore, p.homeCursor = 7, true, "page"
				p.homeSections = []plugin.FeedSection{{ID: "latest", Cards: []plugin.CatalogCard{{ID: "work", Title: "kept"}}}}
				p.homeSecIndex = map[string]int{"latest": 0}
				f.homeBase = func(context.Context, string) (plugin.BaseHomeResult, error) {
					return plugin.BaseHomeResult{Feed: plugin.HomeFeed{Sections: []plugin.FeedSection{{ID: "other", Cards: []plugin.CatalogCard{{ID: "new", Title: "stale base"}}}}}, Enrichment: plugin.EnrichmentRequest{Scope: "old", IDs: []string{"work"}}}, nil
				}
				f.homePatch = func(context.Context, plugin.EnrichmentRequest) ([]plugin.CatalogCard, error) {
					return []plugin.CatalogCard{{ID: "work", Title: "stale patch"}}, nil
				}
				a.pluginLoadHomeFor(p, true) // no skeleton timer in this pagination test
				callback := embyStagePost(t, a)
				if stage == "patch" {
					callback()
					callback = embyStagePost(t, a)
				}
				before := len(p.homeSections)
				switch invalidate {
				case "generation":
					p.homeGen++
				case "instance":
					p.inst = newFakeEmbyDesktopPlugin()
				case "account":
					p.rexAccountGen++
				case "cancel":
					p.rexHomeCancel()
				}
				callback()
				if len(p.homeSections) != before || p.homeSections[0].Cards[0].Title != "kept" {
					t.Fatal("stale home result mutated the current account/generation")
				}
			})
		}
	}
}

func TestPluginEmbyStagedDetailRejectsStaleResults(t *testing.T) {
	for _, stage := range []string{"detail", "episodes", "patch"} {
		for _, invalidate := range []string{"generation", "instance", "account", "back", "cancel"} {
			t.Run(stage+"/"+invalidate, func(t *testing.T) {
				a, p, pl, f := embyStagedFixture(t)
				detailGate, epsGate := newEmbyStageGate(t), newEmbyStageGate(t)
				f.detailBase = func(ctx context.Context, id string) (plugin.BaseDetailResult, error) {
					detailGate.wait(ctx)
					return plugin.BaseDetailResult{Detail: plugin.WorkDetail{Card: plugin.CatalogCard{ID: id, Title: "native"}}, Enrichment: plugin.EnrichmentRequest{Scope: "old", IDs: []string{id}}}, nil
				}
				f.allEpisodes = func(ctx context.Context, _ string) ([]plugin.EpisodeItem, error) {
					epsGate.wait(ctx)
					return []plugin.EpisodeItem{{ID: "stale", Token: "stale"}}, nil
				}
				f.detailPatch = func(context.Context, plugin.EnrichmentRequest) (plugin.WorkDetail, error) {
					return plugin.WorkDetail{Card: plugin.CatalogCard{ID: "work", Title: "stale enriched"}}, nil
				}
				a.pluginLoadDetailAndEpisodes(p, pl, false)
				embyStageStarted(t, detailGate)
				embyStageStarted(t, epsGate)
				if stage == "episodes" {
					epsGate.open()
				} else {
					detailGate.open()
				}
				callback := embyStagePost(t, a)
				if stage == "patch" {
					callback()
					callback = embyStagePost(t, a)
				}
				before := pl.card.Title
				switch invalidate {
				case "generation":
					pl.detailGen++
				case "instance":
					p.inst = newFakeEmbyDesktopPlugin()
				case "account":
					p.rexAccountGen++
				case "back":
					p.player = nil
				case "cancel":
					pluginCancelEmbyDetail(pl)
				}
				callback()
				if pl.card.Title != before || len(pl.episodes) != 0 {
					t.Fatal("stale detail/episode/enrichment result mutated the player")
				}
			})
		}
	}
}

func TestPluginEmbyStagedRefreshCancelsPreviousHome(t *testing.T) {
	a, p, _, f := embyStagedFixture(t)
	gate := newEmbyStageGate(t)
	f.homeBase = func(ctx context.Context, _ string) (plugin.BaseHomeResult, error) {
		gate.wait(ctx)
		return plugin.BaseHomeResult{}, nil
	}
	a.pluginLoadHomeFor(p, false)
	first := embyStageStarted(t, gate)
	gen := p.homeGen
	a.pluginLoadHomeFor(p, false)
	second := embyStageStarted(t, gate)
	if first.Err() == nil || second.Err() != nil || p.homeGen <= gen {
		t.Fatal("refresh did not cancel/supersede the in-flight base request")
	}
}

func TestPluginEmbyStagedRefreshCancelsBothNativeDetailRequests(t *testing.T) {
	a, p, pl, f := embyStagedFixture(t)
	detailGate, epsGate := newEmbyStageGate(t), newEmbyStageGate(t)
	f.detailBase = func(ctx context.Context, _ string) (plugin.BaseDetailResult, error) {
		detailGate.wait(ctx)
		return plugin.BaseDetailResult{}, nil
	}
	f.allEpisodes = func(ctx context.Context, _ string) ([]plugin.EpisodeItem, error) {
		epsGate.wait(ctx)
		return []plugin.EpisodeItem{{ID: "ep", Token: "ep"}}, nil
	}
	a.pluginLoadDetailAndEpisodes(p, pl, false)
	firstDetail, firstEpisodes := embyStageStarted(t, detailGate), embyStageStarted(t, epsGate)
	gen := pl.detailGen
	a.pluginLoadDetailAndEpisodes(p, pl, false)
	secondDetail, secondEpisodes := embyStageStarted(t, detailGate), embyStageStarted(t, epsGate)
	if firstDetail.Err() == nil || firstEpisodes.Err() == nil || secondDetail.Err() != nil || secondEpisodes.Err() != nil || pl.detailGen <= gen {
		t.Fatal("detail refresh failed to cancel both old requests independently")
	}
}

func TestPluginEmbyStagedFallbackAndNonEmbyUnchanged(t *testing.T) {
	a, p, pl, f := embyStagedFixture(t)
	f.homeOverride = []plugin.FeedSection{{ID: "native", Cards: []plugin.CatalogCard{{ID: "work"}}}}
	f.detail = plugin.WorkDetail{Card: plugin.CatalogCard{ID: "work", Title: "legacy detail"}}
	f.episodes = []plugin.EpisodeItem{{ID: "ep", Token: "ep"}}
	feed, req, err := pluginEmbyBaseHome(context.Background(), f, "")
	if err != nil || len(feed.Sections) != 1 || req.Scope != "" {
		t.Fatal("missing home hook did not fall back")
	}
	detail, req, err := pluginEmbyBaseDetail(context.Background(), f, "work")
	if err != nil || detail.Card.Title != "legacy detail" || req.Scope != "" {
		t.Fatal("missing detail hook did not fall back")
	}
	// Even a plugin that implements the optional interface is not opted in by
	// an ordinary non-Emby player/home route.
	p.id, pl.pluginID = "ordinary", "ordinary"
	a.plugins = map[string]*pluginApp{p.id: p}
	a.pluginLoadHomeFor(p, false)
	embyStagePost(t, a)()
	a.pluginLoadDetailAndEpisodes(p, pl, false)
	embyStagePost(t, a)()
	if f.homeCalls.Load() != 1 || f.detailCalls.Load() != 1 || f.homePatchCalls.Load() != 0 || f.detailPatchCalls.Load() != 0 || !pl.detailLoaded {
		t.Fatal("ordinary plugin unexpectedly used the Emby staged hooks")
	}
	f.homeBase = func(context.Context, string) (plugin.BaseHomeResult, error) {
		return plugin.BaseHomeResult{}, errors.New("native failure")
	}
	if _, _, err = pluginEmbyBaseHome(context.Background(), f, ""); err == nil || err.Error() != "native failure" {
		t.Fatal("a real base failure was mistaken for unsupported")
	}
}

func TestPluginEmbyStagedMetadataAllowlist(t *testing.T) {
	social := &plugin.NoteSocial{Collected: true, Liked: true}
	dst := plugin.WorkDetail{
		Card:   plugin.CatalogCard{ID: "work", WorkID: "series", ContentKind: "episode", Title: "native", BackdropURL: "native art", Social: social, Playable: true, PositionSec: 77, DurationSec: 100, ProgressPercent: 77, Watched: true, Remarks: "4K HDR", Genres: []string{"native genre"}},
		Social: social, Images: []plugin.GalleryImage{{URL: "native image"}}, People: []plugin.WorkPerson{{Name: "native actor"}},
		Backdrops: []plugin.GalleryImage{{URL: "native backdrop"}}, Description: "native synopsis", CurrentEpisodeCount: 8, TotalEpisodeCount: 10, EpisodeProgressText: "8/10",
	}
	protectedCard := dst.Card
	patch := plugin.WorkDetail{
		Card:   plugin.CatalogCard{ID: "evil", WorkID: "evil", ContentKind: "gallery", Title: "localized", EnglishTitle: "English", TMDBRating: "8.5", Social: &plugin.NoteSocial{}, PositionSec: 1, DurationSec: 2, ProgressPercent: 50, Remarks: "bad", Playable: false},
		Social: &plugin.NoteSocial{}, Images: []plugin.GalleryImage{{URL: "bad"}}, CurrentEpisodeCount: 100, TotalEpisodeCount: 200, EpisodeProgressText: "bad",
		Related: []plugin.CatalogCard{{ID: "related", Title: "related"}}, Variants: []plugin.SeasonVariant{{ID: "collection", Title: "collection"}}, PremiereDate: "2026-12-30",
	}
	pluginEmbyMergeDetailMetadata(&dst, patch)
	if dst.Card.ID != protectedCard.ID || dst.Card.WorkID != protectedCard.WorkID || dst.Card.ContentKind != protectedCard.ContentKind || dst.Card.Social != social || dst.Social != social || !dst.Card.Playable || !dst.Card.Watched || dst.Card.PositionSec != 77 || dst.Card.ProgressPercent != 77 || dst.Card.DurationSec != 100 || dst.Card.Remarks != "4K HDR" || dst.Images[0].URL != "native image" || dst.CurrentEpisodeCount != 8 || dst.TotalEpisodeCount != 10 || dst.EpisodeProgressText != "8/10" {
		t.Fatal("metadata allowlist allowed identity/routing/social/progress/state replacement")
	}
	if dst.Card.Title != "localized" || dst.Card.EnglishTitle != "English" || dst.Card.BackdropURL != "native art" || !reflect.DeepEqual(dst.Card.Genres, []string{"native genre"}) || dst.People[0].Name != "native actor" || dst.Backdrops[0].URL != "native backdrop" || dst.Description != "native synopsis" || len(dst.Related) != 1 || len(dst.Variants) != 1 || dst.PremiereDate == "" {
		t.Fatal("sparse enrichment lost rich native metadata or deferred related links")
	}
}
