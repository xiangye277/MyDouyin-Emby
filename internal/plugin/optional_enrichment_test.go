package plugin

import (
	"context"
	"errors"
	"testing"
)

func TestStagedEnrichmentUnsupportedLeavesLegacyHooks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeDevPluginFiles(t, dir, `{"id":"plain","name":"Plain","label":"Plain","entry":"plugin.ts"}`, `export function homeFeed() { return { sections: [] }; }`)
	inst, err := LoadDir(dir, RuntimeConfig{ProfileDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inst.Close() })
	p, ok := inst.(StagedEnrichment)
	if !ok {
		t.Fatal("scriptInstance omitted optional staged interface")
	}
	ctx := context.Background()
	if _, err := p.BaseHomeFeed(ctx, ""); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("missing base home export: %v", err)
	}
	if _, err := p.BaseDetail(ctx, "one"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("missing base detail export: %v", err)
	}
	if _, err := p.EnrichHome(ctx, EnrichmentRequest{}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("missing home enrichment export: %v", err)
	}
	if _, err := p.EnrichDetail(ctx, EnrichmentRequest{}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("missing detail enrichment export: %v", err)
	}
	if _, err := inst.HomeFeed(ctx, ""); err != nil {
		t.Fatal("optional interface changed legacy hook:", err)
	}
}

func TestStagedEnrichmentRequestBounds(t *testing.T) {
	for _, tc := range []EnrichmentRequest{
		{}, {Scope: "scope"}, {Scope: " scope", IDs: []string{"one"}},
		{Scope: "scope", IDs: []string{" "}},
		{Scope: "scope", IDs: []string{"1", "2", "3", "4", "5", "6", "7", "8"}},
	} {
		if validEnrichmentRequest(tc, false) {
			t.Fatal("invalid optional request accepted")
		}
	}
	if !validEnrichmentRequest(EnrichmentRequest{Scope: "scope", IDs: []string{"one"}}, true) ||
		validEnrichmentRequest(EnrichmentRequest{Scope: "scope", IDs: []string{"one", "two"}}, true) {
		t.Fatal("detail continuation must name exactly one work")
	}
	episodes := EnrichmentRequest{Scope: "scope", SeriesEpisodeIDs: []string{"episode"}}
	if !validEnrichmentRequest(episodes, false) || validEnrichmentRequest(episodes, true) {
		t.Fatal("episode-only home continuation must remain distinct from detail")
	}
	for len(episodes.SeriesEpisodeIDs) < 73 {
		episodes.SeriesEpisodeIDs = append(episodes.SeriesEpisodeIDs, "episode")
	}
	if validEnrichmentRequest(episodes, false) {
		t.Fatal("episode continuation exceeded the bounded home page")
	}
}
