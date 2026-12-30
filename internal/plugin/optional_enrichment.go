package plugin

import (
	"context"
	"errors"
	"strings"

	"github.com/MoeForge/moejs"
)

// EnrichmentRequest is an opaque, connection-bound continuation. IDs name only
// works in the base response, never URLs or credentials. A stale scope must be
// rejected by the provider before fetching or publishing optional metadata.
// IDs contains at most seven hero works; SeriesEpisodeIDs contains at most 72
// episodes from one home page, enriched with batched parent-series genres only.
type EnrichmentRequest struct {
	Scope            string   `json:"scope"`
	IDs              []string `json:"ids"`
	SeriesEpisodeIDs []string `json:"series_episode_ids,omitempty"`
}

type BaseHomeResult struct {
	Feed       HomeFeed          `json:"feed"`
	Enrichment EnrichmentRequest `json:"enrichment"`
}

type BaseDetailResult struct {
	Detail     WorkDetail        `json:"detail"`
	Enrichment EnrichmentRequest `json:"enrichment"`
}

// StagedEnrichment is optional. Hosts may display base results immediately and
// request optional metadata independently. The ordinary HomeFeed and Detail
// contracts remain complete for clients that do not opt in. Missing hooks return
// ErrUnsupported; hosts then fall back to the ordinary Instance methods.
// Enrichment is metadata only: it must not replace current progress, social
// state, episodes, navigation, or playback state in the host.
type StagedEnrichment interface {
	BaseHomeFeed(context.Context, string) (BaseHomeResult, error)
	BaseDetail(context.Context, string) (BaseDetailResult, error)
	EnrichHome(context.Context, EnrichmentRequest) ([]CatalogCard, error)
	EnrichDetail(context.Context, EnrichmentRequest) (WorkDetail, error)
}

var _ StagedEnrichment = (*scriptInstance)(nil)

var errInvalidEnrichment = errors.New("plugin: invalid enrichment request")

func (s *scriptInstance) stagedHook(name string) resolvedHook {
	if s == nil || s.compiled == nil || s.compiled.entry == nil {
		return resolvedHook{}
	}
	return resolveOneHook(s.compiled.entry, name)
}

func cloneEnrichmentRequest(req EnrichmentRequest) EnrichmentRequest {
	req.IDs = append([]string(nil), req.IDs...)
	req.SeriesEpisodeIDs = append([]string(nil), req.SeriesEpisodeIDs...)
	return req
}

func (s *scriptInstance) BaseHomeFeed(ctx context.Context, cursor string) (BaseHomeResult, error) {
	var out BaseHomeResult
	err := s.callHook(ctx, s.stagedHook("baseHomeFeed"), func(*moejs.Runtime) ([]moejs.Value, error) {
		return []moejs.Value{moejs.String(cursor)}, nil
	}, &out)
	if err != nil {
		return BaseHomeResult{}, err
	}
	out.Feed = cloneHomeFeed(out.Feed)
	out.Enrichment = cloneEnrichmentRequest(out.Enrichment)
	return out, nil
}

func (s *scriptInstance) BaseDetail(ctx context.Context, id string) (BaseDetailResult, error) {
	var out BaseDetailResult
	err := s.callHook(ctx, s.stagedHook("baseDetail"), func(*moejs.Runtime) ([]moejs.Value, error) {
		return []moejs.Value{moejs.String(id)}, nil
	}, &out)
	if err != nil {
		return BaseDetailResult{}, err
	}
	out.Detail = cloneWorkDetail(out.Detail)
	out.Enrichment = cloneEnrichmentRequest(out.Enrichment)
	return out, nil
}

func validEnrichmentRequest(req EnrichmentRequest, detail bool) bool {
	if req.Scope == "" || len(req.Scope) > 256 || req.Scope != strings.TrimSpace(req.Scope) || len(req.IDs)+len(req.SeriesEpisodeIDs) == 0 || len(req.IDs) > 7 || len(req.SeriesEpisodeIDs) > 72 {
		return false
	}
	if detail && (len(req.IDs) != 1 || len(req.SeriesEpisodeIDs) != 0) {
		return false
	}
	for _, id := range append(append([]string(nil), req.IDs...), req.SeriesEpisodeIDs...) {
		if id == "" || len(id) > 1024 || id != strings.TrimSpace(id) {
			return false
		}
	}
	return true
}

func (s *scriptInstance) callEnrichment(ctx context.Context, name string, req EnrichmentRequest, out any) error {
	hook := s.stagedHook(name)
	if !hook.ok {
		return ErrUnsupported
	}
	if !validEnrichmentRequest(req, name == "enrichDetail") {
		return errInvalidEnrichment
	}
	return s.callHook(ctx, hook, func(rt *moejs.Runtime) ([]moejs.Value, error) {
		arg, err := rt.FromGo(req)
		if err != nil {
			return nil, err
		}
		return []moejs.Value{arg}, nil
	}, out)
}

func (s *scriptInstance) EnrichHome(ctx context.Context, req EnrichmentRequest) ([]CatalogCard, error) {
	var out []CatalogCard
	if err := s.callEnrichment(ctx, "enrichHome", req, &out); err != nil {
		return nil, err
	}
	for i := range out {
		out[i] = cloneCatalogCard(out[i])
	}
	return out, nil
}

func (s *scriptInstance) EnrichDetail(ctx context.Context, req EnrichmentRequest) (WorkDetail, error) {
	var out WorkDetail
	if err := s.callEnrichment(ctx, "enrichDetail", req, &out); err != nil {
		return WorkDetail{}, err
	}
	return cloneWorkDetail(out), nil
}
