package app

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"sort"
	"strings"
	"sync"
	"time"

	"douyin/internal/plugin"
	"douyin/internal/rex"
	"douyin/internal/rexmeta"
)

const embyHomeZone = "Asia/Shanghai"

var embyHomeLocation = func() *time.Location {
	z, err := time.LoadLocation(embyHomeZone)
	if err != nil {
		return time.FixedZone(embyHomeZone, 8*3600)
	}
	return z
}()

func embyHomeDay(now time.Time) string { return now.In(embyHomeLocation).Format(time.DateOnly) }

// This adapter changes only the reviewed home recipes. In particular the
// supplied theatre module hardcodes US; this host honours its configured region.
func embyHomeModuleRunner(get func(context.Context, string, map[string]any) (any, error), region string, now func() time.Time) func(context.Context, embyRexModuleSpec) ([]byte, error) {
	return func(ctx context.Context, spec embyRexModuleSpec) ([]byte, error) {
		if !embyLibraryTrustedModule(spec) {
			return nil, errors.New("unsupported_home_recipe")
		}
		day := embyHomeDay(now())
		runtime := rex.New(rex.Config{Timeout: embyRexEnhancementTimeout, TMDBGet: func(ctx context.Context, path string, params map[string]any) (any, error) {
			q := maps.Clone(params)
			if q == nil {
				q = map[string]any{}
			}
			path = "/" + strings.TrimPrefix(path, "/")
			switch {
			case spec.ID == "now-playing" && path == "/movie/now_playing":
				q["region"] = region
			case spec.ID == "on-air" && path == "/tv/on_the_air":
				delete(q, "region")
				q["timezone"] = embyHomeZone
			case spec.ID == "weekly" && path == "/trending/all/week":
			case spec.ID == "anime-today" && path == "/discover/tv":
				q["air_date.gte"], q["air_date.lte"], q["with_genres"], q["timezone"] = day, day, "16", embyHomeZone
			case strings.HasPrefix(spec.ID, "network:") && path == "/discover/tv" && q["with_networks"] != nil:
			case strings.HasPrefix(spec.ID, "company:") && path == "/discover/movie" && q["with_companies"] == spec.Params["with_companies"]:
				q["primary_release_date.lte"] = day
			case strings.HasPrefix(spec.ID, "company:") && (path == "/genre/movie/list" || path == "/genre/tv/list"):
				// Only identities are consumed; do not hydrate two unused genre dictionaries.
				return map[string]any{"genres": []any{}}, nil
			default:
				return nil, errors.New("unexpected_home_endpoint")
			}
			return get(ctx, path, q)
		}})
		return runtime.Run(ctx, spec.File, spec.Function, spec.Params)
	}
}

// Module 05 deliberately returns typed identities, not poster/title records.
// No title hydration is necessary: the only rendered cards come from Emby.
func embyHomeParseItems(spec embyRexModuleSpec, raw []byte) ([]embyRexDiscoveryItem, error) {
	items, err := embyRexDiscoveryItems(raw)
	if err != nil {
		return nil, err
	}
	if spec.ID == "weekly" && len(items) == 0 {
		var doc struct {
			Result []struct {
				ID    json.RawMessage `json:"id"`
				Type  string          `json:"type"`
				Kind  string          `json:"mediaType"`
				Other json.RawMessage `json:"tmdbId"`
			} `json:"result"`
		}
		if json.Unmarshal(raw, &doc) != nil {
			return nil, errors.New("invalid_metadata")
		}
		seen := map[string]bool{}
		for _, row := range doc.Result {
			var id string
			if row.Type != "tmdb" || json.Unmarshal(row.ID, &id) != nil || len(row.Other) > 0 || seen[id] {
				continue
			}
			kind, value, ok := strings.Cut(id, ".")
			if !ok || kind != "movie" && kind != "tv" || row.Kind != "" && row.Kind != kind || value == "" || embyRexCalendarID(value) != value {
				continue
			}
			seen[id] = true
			items = append(items, embyRexDiscoveryItem{ID: value, TMDBID: value, Kind: kind, Source: "tmdb"})
			if len(items) >= 20 {
				break
			}
		}
	}
	return items, nil
}

type embyHomeFeedClient interface {
	HomeFeed(context.Context, rexmeta.HomeFeedRequest) (rexmeta.HomeFeed, error)
	HomeCalendar(context.Context, rexmeta.HomeFeedRequest) (rexmeta.HomeFeed, rexmeta.HomeFeed, error)
}

// Only one public calendar call is made per wave; both views use the same
// local-date cut-off. It is owned by the cancellable enhancement state.
func embyHomePublicProvider(client embyHomeFeedClient, region string, now func() time.Time) func(context.Context, string) (rexmeta.PublicDiscovery, error) {
	var mu sync.Mutex
	var air, anime rexmeta.HomeFeed
	var last time.Time
	var lastErr error
	return func(ctx context.Context, id string) (rexmeta.PublicDiscovery, error) {
		r := rexmeta.HomeFeedRequest{Section: id, Region: region, Timezone: embyHomeZone, Now: now()}
		var feed rexmeta.HomeFeed
		var err error
		switch id {
		case "anime-today", "on-air":
			mu.Lock()
			if last.IsZero() || embyHomeDay(last) != embyHomeDay(r.Now) || r.Now.Sub(last) >= 30*time.Second {
				air, anime, lastErr = client.HomeCalendar(ctx, r)
				last = r.Now
			}
			feed, err = air, lastErr
			if id == "anime-today" {
				feed = anime
			}
			mu.Unlock()
		case "weekly", "now-playing":
			feed, err = client.HomeFeed(ctx, r)
		default:
			return rexmeta.PublicDiscovery{}, errors.New("unsupported_home_recipe")
		}
		if err != nil {
			return rexmeta.PublicDiscovery{}, err
		}
		if ctx.Err() != nil {
			return rexmeta.PublicDiscovery{}, ctx.Err()
		}
		if feed.Section != id || feed.AsOfDate != embyHomeDay(r.Now) {
			return rexmeta.PublicDiscovery{}, errors.New("invalid_feed_date")
		}
		out := rexmeta.PublicDiscovery{Source: feed.Source, Title: feed.Title}
		for _, item := range feed.Items {
			if id == "anime-today" && (item.AirDate != feed.AsOfDate || item.Category != "anime" && item.Category != "animation") {
				continue
			}
			out.Items = append(out.Items, item.DiscoveryItem)
		}
		return out, nil
	}
}

type embyHomeNetwork struct{ key, name string }

// Selection keys in the supplied 13/loadPlatformList recipe. These are
// browse targets, not claims that the user has an account on any platform.
var embyHomeNetworks = []embyHomeNetwork{{"iqiyi", "爱奇艺"}, {"tencent", "腾讯视频"}, {"youku", "优酷"}, {"mango", "芒果TV"}, {"bilibili", "哔哩哔哩"}, {"netflix", "Netflix"}, {"disney", "Disney+"}, {"apple", "Apple TV+"}, {"amazon", "Prime Video"}, {"hbo", "HBO"}}

func (n embyHomeNetwork) spec() embyRexModuleSpec {
	return embyRexModuleSpec{ID: "network:" + n.key, Title: n.name, SectionType: "network", File: "13_ALLINONE.js", Function: "loadPlatformList", Params: map[string]any{"sort_by": n.key, "mediaType": "tv", "sortBy": "hot", "page": 1}}
}

// Known company IDs are from the reviewed module's own enumeration, never
// inferred from an Emby studio name. Only used if the library lacks Studios.
var embyHomeCompanies = []embyHomeNetwork{{"14714", "中国电影集团公司"}, {"2", "Disney"}, {"174", "Warner Bros"}, {"5", "Columbia"}, {"33", "Universal"}, {"420", "Marvel"}, {"882", "Toho"}, {"41077", "A24"}}

func (n embyHomeNetwork) companySpec() embyRexModuleSpec {
	return embyRexModuleSpec{ID: "company:" + n.key, Title: n.name, SectionType: "studio", File: "25_media_lists.js", Function: "tmdbCompanies", Params: map[string]any{"with_companies": n.key, "air_status": "released", "sort_by": "popularity.desc", "page": 1}}
}

type embyHomeFacetCache struct {
	loading, started, more, partial bool
	until                           time.Time
	scope, revision                 string
	offset                          int
	rows                            []plugin.EmbyHomeFacet
	works                           []plugin.CatalogCard
}

// Request four enabled libraries at a time, only when their base feed has
// been reached. No network access or filesystem traversal on the UI thread.
func (s *embyRexEnhancementState) facetSnapshot(budget int) embyHomeFacetCache {
	s.mu.Lock()
	defer s.mu.Unlock()
	provider, ok := s.inst.(plugin.EmbyHomeFacetProvider)
	f := &s.facets
	if !ok || s.disabled || s.ctx.Err() != nil || f.loading || s.now().Before(f.until) || f.started && (!f.more || f.offset >= budget) {
		return *f
	}
	f.loading = true
	req := plugin.EmbyHomeFacetRequest{Scope: f.scope, LibraryOffset: f.offset}
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
		defer cancel()
		out, err := provider.EmbyHomeFacets(ctx, req)
		s.mu.Lock()
		f.loading = false
		if s.ctx.Err() != nil {
			s.mu.Unlock()
			return
		}
		switch {
		case err != nil || ctx.Err() != nil || out.Scope == "" || out.LibraryRevision == "":
			f.until = s.now().Add(time.Minute)
			f.partial = true
		case f.started && (out.Scope != f.scope || out.LibraryRevision != f.revision):
			*f = embyHomeFacetCache{until: s.now().Add(time.Second)}
		default:
			f.scope, f.revision, f.started = out.Scope, out.LibraryRevision, true
			f.more, f.offset = out.HasMore && out.NextLibraryOffset > req.LibraryOffset, out.NextLibraryOffset
			f.partial = f.partial || out.Partial
			f.rows = append(append([]plugin.EmbyHomeFacet(nil), f.rows...), out.Facets...)
			f.works = append(append(append([]plugin.CatalogCard(nil), f.works...), out.Movies...), out.Series...)
		}
		s.mu.Unlock()
		s.changed()
	}()
	return *f
}

// The navigation index is built from native work associations, not from the
// display labels of old per-library shelves. Duplicate people names stay apart.
func embyHomeFacetIndex(raw []plugin.EmbyHomeFacet, works []plugin.CatalogCard) map[string][]plugin.EmbyHomeFacet {
	byKey := map[string]*plugin.EmbyHomeFacet{}
	seen := map[string]map[string]bool{}
	add := func(f plugin.EmbyHomeFacet) {
		f.Name = strings.TrimSpace(f.Name)
		if f.Name == "" || len([]rune(f.Name)) > 120 || f.ID == "" {
			return
		}
		identity := f.ID
		if f.Kind == "genre" || f.Kind == "network" {
			identity = strings.ToLower(f.Name)
			if f.Kind == "network" {
				identity = pluginFirstNonEmpty(platformLogoKey(f.Name), identity)
			}
		}
		key := f.Kind + ":" + identity
		v := byKey[key]
		if v == nil {
			copy := f
			copy.Cards = nil
			copy.SampleCount = 0
			v = &copy
			byKey[key] = v
			seen[key] = map[string]bool{}
		}
		for _, card := range f.Cards {
			if card.ID == "" || seen[key][card.ID] || strings.HasPrefix(card.ID, "rex-external:") {
				continue
			}
			seen[key][card.ID] = true
			v.SampleCount++
			if len(v.Cards) < 48 {
				v.Cards = append(v.Cards, card)
			}
		}
	}
	for _, f := range raw {
		add(f)
	}
	for _, card := range works {
		if card.ContentKind == plugin.ContentKindList {
			continue
		}
		for _, name := range card.Genres {
			add(plugin.EmbyHomeFacet{Kind: "genre", ID: name, Name: name, Cards: []plugin.CatalogCard{card}})
		}
		for _, brand := range card.Platforms {
			add(plugin.EmbyHomeFacet{Kind: "network", ID: brand.Name, Name: brand.Name, ImageURL: brand.LogoURL, Cards: []plugin.CatalogCard{card}})
		}
	}
	result := map[string][]plugin.EmbyHomeFacet{}
	for _, v := range byKey {
		if len(v.Cards) > 0 {
			result[v.Kind] = append(result[v.Kind], *v)
		}
	}
	for kind, list := range result {
		sort.Slice(list, func(i, j int) bool {
			if list[i].SampleCount != list[j].SampleCount {
				return list[i].SampleCount > list[j].SampleCount
			}
			if list[i].Name != list[j].Name {
				return list[i].Name < list[j].Name
			}
			return list[i].ID < list[j].ID
		})
		result[kind] = list[:min(24, len(list))]
	}
	return result
}
