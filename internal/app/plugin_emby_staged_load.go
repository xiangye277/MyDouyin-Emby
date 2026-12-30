package app

import (
	"context"
	"errors"
	"slices"
	"strings"

	"douyin/internal/plugin"
)

// The staged contract is opt-in for Emby only. Other plugins retain their
// complete HomeFeed/Detail behavior, including gallery and reader routing.
func pluginEmbyBaseHome(ctx context.Context, inst plugin.Instance, cursor string) (plugin.HomeFeed, plugin.EnrichmentRequest, error) {
	if staged, ok := inst.(plugin.StagedEnrichment); ok {
		base, err := staged.BaseHomeFeed(ctx, cursor)
		if !errors.Is(err, plugin.ErrUnsupported) {
			return base.Feed, base.Enrichment, err
		}
	}
	feed, err := inst.HomeFeed(ctx, cursor)
	return feed, plugin.EnrichmentRequest{}, err
}

func pluginEmbyBaseDetail(ctx context.Context, inst plugin.Instance, id string) (plugin.WorkDetail, plugin.EnrichmentRequest, error) {
	if staged, ok := inst.(plugin.StagedEnrichment); ok {
		base, err := staged.BaseDetail(ctx, id)
		if !errors.Is(err, plugin.ErrUnsupported) {
			return base.Detail, base.Enrichment, err
		}
	}
	detail, err := inst.Detail(ctx, id)
	return detail, plugin.EnrichmentRequest{}, err
}

func (a *app) pluginEmbyHomeRequestCurrent(p *pluginApp, inst plugin.Instance, gen int, accountGen uint64, ctx context.Context) bool {
	return ctx.Err() == nil && a.pluginAlive(p) && p.inst == inst && p.homeGen == gen && p.rexAccountGen == accountGen
}

func pluginEmbyEnrichmentIDs(req plugin.EnrichmentRequest) map[string]bool {
	if strings.TrimSpace(req.Scope) == "" || (len(req.IDs) == 0 && len(req.SeriesEpisodeIDs) == 0) {
		return nil
	}
	ids := make(map[string]bool, len(req.IDs)+len(req.SeriesEpisodeIDs))
	for _, group := range [][]string{req.IDs, req.SeriesEpisodeIDs} {
		for _, id := range group {
			if id != "" {
				ids[id] = true
			}
		}
	}
	return ids
}

func (a *app) pluginEmbyEnrichHome(p *pluginApp, inst plugin.Instance, gen int, accountGen uint64, requestCtx context.Context, req plugin.EnrichmentRequest) {
	staged, ok := inst.(plugin.StagedEnrichment)
	ids := pluginEmbyEnrichmentIDs(req)
	if !ok || len(ids) == 0 {
		return
	}
	req.IDs = slices.Clone(req.IDs)
	req.SeriesEpisodeIDs = slices.Clone(req.SeriesEpisodeIDs)
	// Called only after the base feed is published and its main spinner cleared.
	go func() {
		ctx, cancel := context.WithTimeout(requestCtx, pluginRequestTimeout)
		patches, err := staged.EnrichHome(ctx, req)
		cancel()
		if err != nil {
			return // optional metadata never turns a usable home into an error
		}
		a.post(func() {
			if !a.pluginEmbyHomeRequestCurrent(p, inst, gen, accountGen, requestCtx) {
				return
			}
			if p.rexEnhance != nil {
				p.rexEnhance.viewRevision.Add(1)
			}
			byID := make(map[string]plugin.CatalogCard, len(patches))
			for _, patch := range patches {
				if ids[patch.ID] {
					byID[patch.ID] = patch
				}
			}
			for i := range p.homeSections {
				for j := range p.homeSections[i].Cards {
					card := &p.homeSections[i].Cards[j]
					if patch, found := byID[card.ID]; found {
						pluginEmbyMergeCardMetadata(card, patch)
						*card = p.bindPoster(*card)
					}
				}
			}
		})
	}()
}

// Explicit metadata allowlist: never copy identifiers, routing, social state,
// progress, badges/actions, playability or any live player/episode state. Empty
// patch fields cannot erase richer native or previously enriched metadata.
func pluginEmbyMergeCardMetadata(dst *plugin.CatalogCard, patch plugin.CatalogCard) {
	for _, field := range []struct {
		dst *string
		src string
	}{
		{&dst.Title, patch.Title}, {&dst.KindLabel, patch.KindLabel},
		{&dst.Area, patch.Area}, {&dst.Language, patch.Language},
		{&dst.PosterURL, patch.PosterURL}, {&dst.BackdropURL, patch.BackdropURL},
		{&dst.Description, patch.Description}, {&dst.TMDBTitle, patch.TMDBTitle},
		{&dst.TMDBID, patch.TMDBID}, {&dst.OriginalTitle, patch.OriginalTitle},
		{&dst.SeriesTMDBID, patch.SeriesTMDBID},
		{&dst.IMDBID, patch.IMDBID}, {&dst.SeriesIMDBID, patch.SeriesIMDBID},
		{&dst.DoubanID, patch.DoubanID},
		{&dst.EnglishTitle, patch.EnglishTitle}, {&dst.TitleLogoURL, patch.TitleLogoURL},
		{&dst.TMDBRating, patch.TMDBRating}, {&dst.Score, patch.Score},
	} {
		if strings.TrimSpace(field.src) != "" {
			*field.dst = field.src
		}
	}
	if patch.Year > 0 {
		dst.Year = patch.Year
	}
	if len(patch.Genres) > 0 {
		dst.Genres = slices.Clone(patch.Genres)
	}
	if len(patch.Actors) > 0 {
		dst.Actors = slices.Clone(patch.Actors)
	}
	if len(patch.Directors) > 0 {
		dst.Directors = slices.Clone(patch.Directors)
	}
	if len(patch.Platforms) > 0 {
		dst.Platforms = slices.Clone(patch.Platforms)
	}
}

func pluginEmbyMergeDetailMetadata(dst *plugin.WorkDetail, patch plugin.WorkDetail) {
	pluginEmbyMergeCardMetadata(&dst.Card, patch.Card)
	if strings.TrimSpace(patch.Description) != "" {
		dst.Description = patch.Description
	}
	if strings.TrimSpace(patch.PremiereDate) != "" {
		dst.PremiereDate = patch.PremiereDate
	}
	if strings.TrimSpace(patch.OfficialRating) != "" {
		dst.OfficialRating = patch.OfficialRating
	}
	if len(patch.Backdrops) > 0 {
		dst.Backdrops = slices.Clone(patch.Backdrops)
	}
	if len(patch.People) > 0 {
		dst.People = slices.Clone(patch.People)
	}
	if len(patch.Tags) > 0 {
		dst.Tags = slices.Clone(patch.Tags)
	}
	// Similar titles and collection members are deferred by Emby's base hook.
	// They are read-only links, never the player's active episode/source list.
	if len(patch.Related) > 0 {
		related := slices.Clone(patch.Related)
		for i := range related {
			for _, current := range dst.Related {
				if current.ID == related[i].ID {
					pluginEmbyMergeCardMetadata(&current, related[i])
					related[i] = current // keep a visible related card's local user state
					break
				}
			}
		}
		dst.Related = related
	}
	if len(patch.Variants) > 0 {
		dst.Variants = slices.Clone(patch.Variants)
	}
	if dst.CurrentEpisodeCount <= 0 && patch.CurrentEpisodeCount > 0 {
		dst.CurrentEpisodeCount = patch.CurrentEpisodeCount
	}
	if dst.TotalEpisodeCount <= 0 && patch.TotalEpisodeCount > 0 {
		dst.TotalEpisodeCount = patch.TotalEpisodeCount
	}
	if dst.EpisodeProgressText == "" {
		dst.EpisodeProgressText = patch.EpisodeProgressText
	}
}

func pluginCancelEmbyDetail(pl *pluginPlayer) {
	if pl != nil && pl.rexDetailCancel != nil {
		pl.rexDetailCancel()
		pl.rexDetailCancel = nil
	}
}

// Only UI callbacks mutate this state; the three workers carry immutable
// request snapshots. In particular neither the detail nor episode worker waits
// for the other, and optional enrichment owns no loading indicator.
type pluginEmbyDetailLoad struct {
	inst                     plugin.Instance
	ctx                      context.Context
	gen                      int
	accountGen               uint64
	id                       string
	startPlayback            bool
	launchedPlay             bool
	detailDone, episodesDone bool
	detailErr, episodesErr   error
}

func (r *pluginEmbyDetailLoad) current(a *app, p *pluginApp, pl *pluginPlayer) bool {
	return r.ctx.Err() == nil && a.pluginAlive(p) && p.inst == r.inst && p.rexAccountGen == r.accountGen &&
		p.player == pl && pl.detailGen == r.gen && pl.card.ID == r.id
}

func (a *app) pluginEmbyLoadDetailAndEpisodes(p *pluginApp, pl *pluginPlayer, startPlayback bool) {
	pluginCancelEmbyDetail(pl)
	pl.detailGen++
	pl.detailLoading, pl.detailLoaded, pl.episodesPartial = true, false, true
	pl.detailErr = ""
	ctx, cancel := context.WithCancel(context.Background())
	pl.rexDetailCancel = cancel
	r := &pluginEmbyDetailLoad{
		inst: p.inst, ctx: ctx, gen: pl.detailGen, accountGen: p.rexAccountGen,
		id: pl.card.ID, startPlayback: startPlayback,
	}
	wantEpNum := pl.wantEpNum
	go func() {
		baseCtx, baseCancel := context.WithTimeout(ctx, pluginRequestTimeout)
		detail, req, err := pluginEmbyBaseDetail(baseCtx, r.inst, r.id)
		baseCancel()
		a.postTab(p, func() {
			if !r.current(a, p, pl) {
				return
			}
			r.detailDone, r.detailErr = true, err
			if err == nil {
				a.pluginEmbyApplyBaseDetail(p, pl, detail)
			}
			r.finishBase(a, p, pl)
			if err == nil && r.current(a, p, pl) {
				r.enrich(a, p, pl, req)
			}
		})
	}()
	go func() {
		epsCtx, epsCancel := context.WithTimeout(ctx, pluginRequestTimeout)
		defer epsCancel()
		var eps []plugin.EpisodeItem
		var epsErr error
		needFull, partial := true, false
		if startPlayback {
			offset := 0
			if wantEpNum > pluginPlayerFirstEpisodeBatch {
				offset = ((wantEpNum - 1) / pluginPlayerFirstEpisodeBatch) * pluginPlayerFirstEpisodeBatch
			}
			page, err := r.inst.Episodes(epsCtx, r.id, offset, pluginPlayerFirstEpisodeBatch)
			if err == nil && len(page.Episodes) > 0 {
				eps = page.Episodes
				needFull = page.HasMore || offset > 0 || page.TotalCount > len(eps)
				snapshot := slices.Clone(eps)
				a.postTab(p, func() {
					if r.current(a, p, pl) {
						r.applyEpisodes(a, p, pl, snapshot)
					}
				})
			}
		}
		if needFull {
			full, err := r.inst.AllEpisodes(epsCtx, r.id)
			partial = err != nil || len(full) == 0
			if partial && len(eps) == 0 && epsCtx.Err() == nil {
				if page, pageErr := r.inst.Episodes(epsCtx, r.id, 0, 100); pageErr == nil {
					full = page.Episodes
					partial = page.HasMore || page.TotalCount > len(page.Episodes)
					err = nil
				} else if err == nil {
					err = pageErr
				}
			}
			if err == nil && len(full) > 0 {
				eps = full
			} else if len(eps) == 0 {
				epsErr = err
			}
		}
		a.postTab(p, func() {
			if !r.current(a, p, pl) {
				return
			}
			r.episodesDone, r.episodesErr = true, epsErr
			pl.episodesPartial = partial
			r.applyEpisodes(a, p, pl, eps)
			r.finishBase(a, p, pl)
		})
	}()
}

func (a *app) pluginEmbyApplyBaseDetail(p *pluginApp, pl *pluginPlayer, detail plugin.WorkDetail) {
	// Keep richer metadata from the selected home card when the native detail is
	// sparse, while accepting the native detail's authoritative social state.
	card := pl.card
	pluginEmbyMergeCardMetadata(&card, detail.Card)
	pluginEmbyMergeCardMetadata(&detail.Card, card)
	detail.Card.ID = pluginFirstNonEmpty(detail.Card.ID, pl.card.ID)
	detail.Card.ContentKind = pluginFirstNonEmpty(detail.Card.ContentKind, pl.card.ContentKind)
	detail.Card.Remarks = pluginFirstNonEmpty(detail.Card.Remarks, pl.card.Remarks)
	detail.Card.Description = pluginFirstNonEmpty(detail.Card.Description, detail.Description)
	detail.Card = p.bindPoster(detail.Card)
	if collected, known := p.rexHeroCollected[detail.Card.ID]; known {
		if detail.Social == nil {
			detail.Social = &plugin.NoteSocial{}
		} else {
			social := *detail.Social
			detail.Social = &social
		}
		detail.Social.Collected = collected
		if detail.Card.Social != nil {
			social := *detail.Card.Social
			social.Collected = collected
			detail.Card.Social = &social
		}
	}
	pl.detail, pl.card = detail, detail.Card
	if strings.TrimSpace(pl.card.TMDBID) != "" || strings.TrimSpace(pl.card.SeriesTMDBID) != "" {
		a.pluginStartRemoteSkipFetch(p, pl)
	}
}

func (r *pluginEmbyDetailLoad) applyEpisodes(a *app, p *pluginApp, pl *pluginPlayer, eps []plugin.EpisodeItem) {
	if len(eps) > 0 {
		activeTok, activeNum := pl.currentEpisodeToken(), pl.currentEpisodeNum()
		pl.episodes = eps
		pl.setEpisodeIndex(pluginMatchEpisodeIndex(eps, pluginFirstNonEmpty(activeTok, pl.wantEpToken), max(activeNum, pl.wantEpNum)))
	}
	if r.startPlayback && !r.launchedPlay {
		tok := pl.currentEpisodeToken()
		if tok == "" && len(pl.episodes) > 0 {
			pl.setEpisodeIndex(0)
			tok = strings.TrimSpace(pl.episodes[0].Token)
		}
		if tok != "" {
			r.launchedPlay = true
			a.pluginEnsureDanmakuFor(p, pl)
			a.pluginResolveAndPlay(p, pl, tok, pl.wantProviderID, pl.resume)
		}
	} else if pl.pl.vp != nil || pl.currentEpisodeID() != "" {
		a.pluginEnsureDanmakuFor(p, pl)
	}
	// The real SxxEyy key may arrive after base detail or enrichment. Lookup is
	// identity-idempotent, so either arrival order can safely enable its marks.
	a.pluginStartRemoteSkipFetch(p, pl)
}

func (r *pluginEmbyDetailLoad) finishBase(a *app, p *pluginApp, pl *pluginPlayer) {
	if !r.detailDone || !r.episodesDone {
		return
	}
	pl.detailLoading = false
	pl.detailLoaded = r.detailErr == nil || len(pl.episodes) > 0
	pl.detailErr = ""
	if r.detailErr != nil && len(pl.episodes) == 0 {
		pl.detailErr = r.detailErr.Error()
	} else if r.episodesErr != nil && len(pl.episodes) == 0 {
		pl.detailErr = "选集加载失败：" + r.episodesErr.Error()
	}
	if r.detailErr == nil && len(pl.episodes) == 0 &&
		(pl.detail.Card.ContentKind == plugin.ContentKindGallery || len(pl.detail.Images) > 0) {
		if a.pluginHandoffPlayerToGallery(p, pl, pl.detail) {
			return
		}
	}
	if r.startPlayback && !r.launchedPlay && pl.currentEpisodeToken() == "" {
		pl.errMsg = "暂无可播放的剧集源"
	}
}

func (r *pluginEmbyDetailLoad) enrich(a *app, p *pluginApp, pl *pluginPlayer, req plugin.EnrichmentRequest) {
	staged, ok := r.inst.(plugin.StagedEnrichment)
	if !ok || len(req.IDs) != 1 || len(req.SeriesEpisodeIDs) != 0 || !pluginEmbyEnrichmentIDs(req)[r.id] {
		return
	}
	req.IDs = slices.Clone(req.IDs)
	go func() {
		ctx, cancel := context.WithTimeout(r.ctx, pluginRequestTimeout)
		patch, err := staged.EnrichDetail(ctx, req)
		cancel()
		if err != nil || (patch.Card.ID != "" && patch.Card.ID != r.id) {
			return
		}
		a.postTab(p, func() {
			if !r.current(a, p, pl) {
				return
			}
			pluginEmbyMergeDetailMetadata(&pl.detail, patch)
			pluginEmbyMergeCardMetadata(&pl.card, patch.Card)
			pl.card, pl.detail.Card = p.bindPoster(pl.card), p.bindPoster(pl.detail.Card)
			if strings.TrimSpace(pl.card.TMDBID) != "" || strings.TrimSpace(pl.card.SeriesTMDBID) != "" {
				a.pluginStartRemoteSkipFetch(p, pl)
			}
		})
	}()
}
