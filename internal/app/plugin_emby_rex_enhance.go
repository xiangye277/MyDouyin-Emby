package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
	"douyin/internal/rexmeta"
)

const embyRexEnhancementTimeout = 8 * time.Second

var embyMetadataSafeCode = regexp.MustCompile(`^(tmdb|trakt|jikan|bangumi|discovery|douban_cinema|home)_(not_configured|http_[1-5][0-9]{2}|timeout|canceled|request_failed|redirect_blocked|response_too_large|invalid_json|invalid_response|now_playing_region_unavailable)$`)

// These slots cover discovery and calendar together, including a retiring
// account's canceled calls. They are separate from the critical library path.
var embyRexEnhancementSlots = make(chan struct{}, 2)

type embyRexModuleSpec struct {
	ID, Title, SectionType, File, Function string
	Params                                 map[string]any
}

var embyRexDefaultModules = []embyRexModuleSpec{
	{ID: "now-playing", Title: "正在热映", SectionType: "cinema", File: "15_即映_热映.js", Function: "loadUpcoming", Params: map[string]any{"category": "movie_now_playing", "page": 1}},
	{ID: "weekly", Title: "本周趋势", SectionType: "weekly", File: "05_MakkaPakka-ALL.js", Function: "routeTrendsHub", Params: map[string]any{"hub_source": "imdb", "imdb_sort": "trending_week", "mediaType": "all", "page": 1}},
	{ID: "on-air", Title: "正在播出", SectionType: "rex-calendar", File: "15_即映_热映.js", Function: "loadUpcoming", Params: map[string]any{"category": "tv_on_the_air", "page": 1}},
	{ID: "anime-today", Title: "今日动漫", SectionType: "daily-animation", File: "22_drama.js", Function: "loadTvCalendar", Params: map[string]any{"mode": "update_today", "sort_by": "Global", "page": 1}},
}

type embyRexDiscoveryItem struct {
	ID, Kind, Title, Poster, Backdrop, Date string
	Source, TMDBID, Score                   string
	IMDBID                                  string
	Network                                 string
}

type embyRexModuleShelf struct {
	Items                       []embyRexDiscoveryItem
	Loading                     bool
	At                          time.Time
	Error                       string
	Source, Title, PrimaryError string
	Cached                      bool
}

type embyPublicDiscoverySnapshot struct {
	Source, Title string
	Items         []embyRexDiscoveryItem
}

type embyRexCalendarEntry struct {
	Data    rexmeta.TVCalendar
	Loading bool
	At      time.Time
	Error   string
	done    chan struct{}
}

type embyRexEnhancementSources struct {
	module   func(context.Context, embyRexModuleSpec) ([]byte, error)
	public   func(context.Context, string) (rexmeta.PublicDiscovery, error)
	calendar func(context.Context, string) (rexmeta.TVCalendar, error)
}

// Ordinary UI tests must never inherit the machine's metadata credentials.
// Feature tests explicitly install deterministic sources before creating UI.
var embyRexEnhancementTestSources *embyRexEnhancementSources

type embyRexEnhancementState struct {
	mu           sync.Mutex
	jobs         sync.WaitGroup
	ctx          context.Context
	stop         context.CancelFunc
	notify       func()
	sources      embyRexEnhancementSources
	now          func() time.Time
	inst         plugin.Instance
	account      uint64
	fingerprint  string
	disabled     bool
	shelves      map[string]*embyRexModuleShelf
	calendars    map[string]*embyRexCalendarEntry
	missingUntil time.Time
	cache        *embyPublicCache
	cacheRegion  string
	libraryMatch *embyLibraryMatchState
	facets       embyHomeFacetCache
	day          string
	viewRevision atomic.Uint64
	viewCache    embyHomeViewCache // UI thread only
}

func newEmbyRexEnhancementState(sources embyRexEnhancementSources, notify func()) *embyRexEnhancementState {
	ctx, cancel := context.WithCancel(context.Background())
	return &embyRexEnhancementState{ctx: ctx, stop: cancel, notify: notify, sources: sources, now: time.Now,
		shelves: map[string]*embyRexModuleShelf{}, calendars: map[string]*embyRexCalendarEntry{}}
}

func (s *embyRexEnhancementState) cancel() {
	if s != nil && s.stop != nil {
		s.stop()
	}
}

func embyRexEnhancementFingerprint() string {
	// No secret is copied into cache keys. Configuration actions also change
	// account generation; region affects metadata interpretation independently.
	return strings.ToUpper(strings.TrimSpace(os.Getenv("MYEMBY_REGION")))
}

func (s *embyRexEnhancementState) current(p *pluginApp) bool {
	return s != nil && p != nil && s.ctx.Err() == nil && s.inst == p.inst && s.account == p.rexAccountGen && s.fingerprint == embyRexEnhancementFingerprint()
}

// This method is called only on the UI thread. Workers capture immutable
// dependencies, never p.inst or UI-owned account state.
func (a *app) embyRexEnhancements(p *pluginApp) *embyRexEnhancementState {
	if p == nil || p.id != "emby" {
		return nil
	}
	if p.rexEnhance.current(p) {
		return p.rexEnhance
	}
	p.rexEnhance.cancel()
	sources := embyRexEnhancementSources{}
	disabled := testing.Testing() && embyRexEnhancementTestSources == nil
	if testing.Testing() && embyRexEnhancementTestSources != nil {
		sources = *embyRexEnhancementTestSources
	} else if !disabled {
		client := embyRexMetadataClient(p)
		region := strings.Split(embyPublicNamespace("discovery"), ":")[1]
		sources.module = embyHomeModuleRunner(client.TMDBGet, region, time.Now)
		sources.calendar = client.TVCalendar
		sources.public = embyHomePublicProvider(client, region, time.Now)
	}
	s := newEmbyRexEnhancementState(sources, nil)
	s.cache, s.cacheRegion = a.embyPublicCacheHandle(), embyPublicNamespace("discovery")
	s.inst, s.account, s.fingerprint, s.disabled = p.inst, p.rexAccountGen, embyRexEnhancementFingerprint(), disabled
	s.notify = func() {
		a.postTab(p, func() {
			if a.pluginAlive(p) && p.rexEnhance == s && s.current(p) {
				a.redraw()
			}
		})
	}
	p.rexEnhance = s
	return s
}

func (s *embyRexEnhancementState) changed() {
	s.viewRevision.Add(1)
	if s.ctx.Err() == nil && s.notify != nil {
		s.notify()
	}
}

func (s *embyRexEnhancementState) missing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now().Before(s.missingUntil)
}

func embyRexEnhancementError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.Canceled) {
		return "metadata_canceled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "metadata_timeout"
	}
	if embyMetadataSafeCode.MatchString(err.Error()) {
		return err.Error()
	}
	switch err.Error() {
	case "tmdb_not_configured":
		return "tmdb_not_configured"
	case "module_timeout", "tmdb_timeout", "metadata_timeout":
		return "metadata_timeout"
	case "tmdb_canceled", "module_cancelled":
		return "metadata_canceled"
	case "tmdb_id_required":
		return "tmdb_id_required"
	default:
		return "metadata_request_failed"
	}
}

func (s *embyRexEnhancementState) acquire(ctx context.Context) error {
	select {
	case embyRexEnhancementSlots <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-embyRexEnhancementSlots
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *embyRexEnhancementState) moduleShelf(spec embyRexModuleSpec, refresh bool) embyRexModuleShelf {
	s.mu.Lock()
	defer s.mu.Unlock()
	day := embyHomeDay(s.now())
	if s.day != day {
		s.shelves = map[string]*embyRexModuleShelf{}
		s.day = day
	}
	e := s.shelves[spec.ID]
	if e == nil {
		e = &embyRexModuleShelf{}
		s.shelves[spec.ID] = e
	}
	ttl := time.Hour
	if e.Error != "" {
		ttl = time.Minute
	}
	if !s.disabled && s.ctx.Err() == nil && !e.Loading && (refresh || e.At.IsZero() || s.now().Sub(e.At) >= ttl) {
		if refresh {
			s.missingUntil = time.Time{}
		}
		e.Loading = true
		s.jobs.Add(1)
		go s.loadModule(spec, e, refresh, day)
	}
	out := *e
	out.Items = append([]embyRexDiscoveryItem(nil), e.Items...)
	return out
}

func (s *embyRexEnhancementState) loadModule(spec embyRexModuleSpec, e *embyRexModuleShelf, refresh bool, day string) {
	defer s.jobs.Done()
	// Four independent shelves share two bounded request slots.
	ctx, cancel := context.WithTimeout(s.ctx, 2*(3*time.Second+embyRexEnhancementTimeout))
	defer cancel()
	var items []embyRexDiscoveryItem
	source, title, primaryError := "tmdb", spec.Title, ""
	epoch := s.cache.generation()
	var cached embyPublicDiscoverySnapshot
	cacheKey := "home-v3:" + day + ":" + spec.ID
	saved, hit := s.cache.get(s.cacheRegion, cacheKey, &cached)
	if refresh {
		hit = false
	}
	var err error
	fetchedAt := s.now()
	if hit {
		items, source, title, fetchedAt = cached.Items, cached.Source, cached.Title, saved.StoredAt
	} else if err = s.acquire(ctx); err == nil {
		if s.missing() {
			err = rexmeta.ErrTMDBNotConfigured
		} else if s.sources.module == nil {
			err = errors.New("metadata_unavailable")
		} else {
			var raw []byte
			primaryCtx, primaryCancel := context.WithTimeout(ctx, 3*time.Second)
			raw, err = s.sources.module(primaryCtx, spec)
			primaryCancel()
			if err == nil {
				items, err = embyHomeParseItems(spec, raw)
				if err == nil && len(items) == 0 && s.sources.public != nil {
					err = errors.New("metadata_empty")
				}
			}
		}
		if err != nil && s.sources.public != nil && ctx.Err() == nil && !strings.Contains(spec.ID, ":") {
			primaryError = embyRexEnhancementError(err)
			if primaryError == "tmdb_not_configured" {
				s.mu.Lock()
				s.missingUntil = s.now().Add(time.Minute)
				s.mu.Unlock()
			}
			var fallback rexmeta.PublicDiscovery
			source = onOff(spec.ID == "now-playing", "douban", "trakt")
			fallback, err = s.sources.public(ctx, spec.ID)
			if err != nil && embyMetadataSafeCode.MatchString(err.Error()) {
				source = strings.SplitN(err.Error(), "_", 2)[0]
			}
			if err == nil {
				source, title = fallback.Source, fallback.Title
				items = nil
				for _, item := range fallback.Items {
					if item.Source != source || embyRexCalendarID(item.ID) == "" || strings.TrimSpace(item.Title) == "" {
						continue
					}
					kind := item.Kind
					if kind == "series" {
						kind = "tv"
					}
					if kind != "movie" && kind != "tv" {
						continue
					}
					year := ""
					if item.Year >= 1800 && item.Year <= 2199 {
						year = strconv.Itoa(item.Year)
					}
					items = append(items, embyRexDiscoveryItem{ID: item.ID, Kind: kind, Title: item.Title, Poster: rexmeta.PublicDiscoveryImage(item.Poster), Backdrop: rexmeta.PublicDiscoveryImage(item.Backdrop), Date: year, Source: source, TMDBID: item.TMDBID, IMDBID: item.IMDBID, Score: item.Score, Network: item.Network})
				}
			}
		}
		<-embyRexEnhancementSlots
		if err == nil && len(items) > 0 {
			s.cache.put(ctx, epoch, s.cacheRegion, cacheKey, embyPublicDiscoverySnapshot{Source: source, Title: title, Items: items}, time.Hour)
		}
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		log.Printf("myemby: discovery source=%s section=%s result=%s", source, spec.ID, embyRexEnhancementError(err))
	}
	s.mu.Lock()
	e.Loading = false
	if s.ctx.Err() == nil && s.shelves[spec.ID] == e {
		e.At, e.Error, e.Cached = fetchedAt, embyRexEnhancementError(err), hit
		if err == nil || len(e.Items) == 0 {
			e.Source, e.Title = source, title
		}
		e.PrimaryError = primaryError
		if err == nil {
			e.Items = items
		}
		if e.Error == "tmdb_not_configured" {
			s.missingUntil = s.now().Add(time.Minute)
		}
	}
	s.mu.Unlock()
	s.changed()
}

func embyRexCalendarID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 19 {
		return ""
	}
	for _, c := range raw {
		if c < '0' || c > '9' {
			return ""
		}
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

func (s *embyRexEnhancementState) calendarEntry(rawID string, refresh bool) *embyRexCalendarEntry {
	id := embyRexCalendarID(rawID)
	if id == "" {
		return &embyRexCalendarEntry{Error: "tmdb_id_required"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.calendars[id]
	if e == nil {
		// Bound the metadata cache without evicting or duplicating in-flight work.
		if len(s.calendars) >= 128 {
			oldestID := ""
			var oldest time.Time
			for k, v := range s.calendars {
				if !v.Loading && (oldestID == "" || v.At.Before(oldest)) {
					oldestID, oldest = k, v.At
				}
			}
			if oldestID == "" {
				return &embyRexCalendarEntry{Error: "metadata_request_failed"}
			}
			delete(s.calendars, oldestID)
		}
		e = &embyRexCalendarEntry{}
		s.calendars[id] = e
	}
	ttl := 10 * time.Minute
	if e.Error != "" {
		ttl = time.Minute
	}
	if !s.disabled && s.ctx.Err() == nil && !e.Loading && (refresh || e.At.IsZero() || s.now().Sub(e.At) >= ttl) {
		if refresh {
			s.missingUntil = time.Time{}
		}
		e.Loading, e.done = true, make(chan struct{})
		s.jobs.Add(1)
		go s.loadCalendar(id, e, refresh)
	}
	return e
}

func (s *embyRexEnhancementState) loadCalendar(id string, e *embyRexCalendarEntry, refresh bool) {
	defer s.jobs.Done()
	ctx, cancel := context.WithTimeout(s.ctx, embyRexEnhancementTimeout)
	defer cancel()
	var data rexmeta.TVCalendar
	epoch := s.cache.generation()
	namespace := strings.TrimSuffix(s.cacheRegion, "discovery") + "calendar"
	saved, hit := s.cache.get(namespace, "tv:"+id, &data)
	if refresh {
		hit = false
	}
	fetchedAt := s.now()
	var err error
	if hit {
		fetchedAt = saved.StoredAt
	} else if err = s.acquire(ctx); err == nil {
		if s.missing() {
			err = rexmeta.ErrTMDBNotConfigured
		} else if s.sources.calendar == nil {
			err = errors.New("metadata_unavailable")
		} else {
			data, err = s.sources.calendar(ctx, id)
			if err == nil && (data.TMDBID != id || data.Source != "tmdb") {
				err = errors.New("identity_mismatch")
			}
		}
		<-embyRexEnhancementSlots
		if err == nil {
			s.cache.put(ctx, epoch, namespace, "tv:"+id, data, 10*time.Minute)
		}
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	s.mu.Lock()
	e.Loading = false
	if s.ctx.Err() == nil {
		e.At, e.Error = fetchedAt, embyRexEnhancementError(err)
		if err == nil {
			e.Data = data
		}
		if e.Error == "tmdb_not_configured" {
			s.missingUntil = s.now().Add(time.Minute)
		}
	}
	close(e.done)
	s.mu.Unlock()
	s.changed()
}

func (s *embyRexEnhancementState) calendarSnapshot(id string, refresh bool) embyRexCalendarEntry {
	e := s.calendarEntry(id, refresh)
	s.mu.Lock()
	defer s.mu.Unlock()
	out := *e
	out.Data.Seasons = append([]rexmeta.TVSeason(nil), e.Data.Seasons...)
	if e.Data.Next != nil {
		copy := *e.Data.Next
		out.Data.Next = &copy
	}
	if e.Data.Last != nil {
		copy := *e.Data.Last
		out.Data.Last = &copy
	}
	return out
}

// Only vetted media identity records become discovery cards. Module text/error
// rows, arbitrary image origins, ambiguous IDs and duplicate titles are not
// interpreted as playable library items. The ID below remains external-only.
func embyRexDiscoveryItems(raw []byte) ([]embyRexDiscoveryItem, error) {
	var envelope struct {
		Result json.RawMessage `json:"result"`
	}
	if len(raw) > 2<<20 || json.Unmarshal(raw, &envelope) != nil {
		return nil, errors.New("invalid_metadata")
	}
	var rows []struct {
		ID       json.RawMessage `json:"id"`
		TMDBID   json.RawMessage `json:"tmdbId"`
		IMDBID   string          `json:"imdbId"`
		Type     string          `json:"type"`
		Kind     string          `json:"mediaType"`
		Title    string          `json:"title"`
		Poster   string          `json:"posterPath"`
		Backdrop string          `json:"backdropPath"`
		Date     string          `json:"releaseDate"`
	}
	if len(envelope.Result) == 0 || json.Unmarshal(envelope.Result, &rows) != nil {
		return nil, errors.New("invalid_metadata")
	}
	identity := func(value json.RawMessage, kind string) string {
		var text string
		if json.Unmarshal(value, &text) != nil {
			text = string(value)
		}
		if strings.HasPrefix(text, kind+".") {
			text = strings.TrimPrefix(text, kind+".")
		}
		return embyRexCalendarID(text)
	}
	seen := map[string]bool{}
	var items []embyRexDiscoveryItem
	errorCard := false
	for _, row := range rows {
		if row.Type == "text" {
			var id string
			_ = json.Unmarshal(row.ID, &id)
			errorCard = errorCard || id == "error" || id == "err"
			continue
		}
		if row.Type != "tmdb" || row.Kind != "movie" && row.Kind != "tv" {
			continue
		}
		id, tmdb := identity(row.ID, row.Kind), identity(row.TMDBID, row.Kind)
		if id == "" || len(row.TMDBID) != 0 && (tmdb == "" || tmdb != id) {
			continue
		}
		title := strings.TrimSpace(row.Title)
		if title == "" || len([]rune(title)) > 300 || seen[row.Kind+":"+id] {
			continue
		}
		seen[row.Kind+":"+id] = true
		date := ""
		if d, err := time.Parse("2006-01-02", row.Date); err == nil && d.Year() >= 1800 && d.Year() <= 2199 {
			date = d.Format("2006-01-02")
		}
		imdb := embyLibraryIMDbID(strings.TrimSpace(row.IMDBID))
		items = append(items, embyRexDiscoveryItem{ID: id, Kind: row.Kind, Title: title, Poster: embyRexDiscoveryPoster(row.Poster), Backdrop: embyRexDiscoveryBackdrop(row.Backdrop), Date: date, IMDBID: imdb})
		if len(items) >= 20 {
			break
		}
	}
	if len(items) == 0 && errorCard {
		return nil, errors.New("metadata_error_card")
	}
	return items, nil
}

func embyRexDiscoveryPoster(raw string) string {
	return embyRexDiscoveryImage(raw, "w500", "w500", "original")
}

func embyRexDiscoveryBackdrop(raw string) string {
	return embyRexDiscoveryImage(raw, "w780", "w300", "w780", "w1280", "original")
}

func embyRexDiscoveryImage(raw, defaultSize string, allowedSizes ...string) string {
	if strings.HasPrefix(raw, "/") {
		raw = "https://image.tmdb.org/t/p/" + defaultSize + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Host != "image.tmdb.org" || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" {
		return ""
	}
	parts := strings.Split(u.Path, "/")
	if len(parts) != 5 || parts[1] != "t" || parts[2] != "p" {
		return ""
	}
	allowed := false
	for _, size := range allowedSizes {
		allowed = allowed || parts[3] == size
	}
	if !allowed {
		return ""
	}
	name := parts[4]
	if name == "" || len(name) > 300 || strings.Contains(name, "..") {
		return ""
	}
	for _, ch := range name {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '.' || ch == '-' || ch == '_') {
			return ""
		}
	}
	return u.String()
}

func embyRexDiscoverySection(spec embyRexModuleSpec, items []embyRexDiscoveryItem) plugin.FeedSection {
	sec := plugin.FeedSection{ID: "rex:" + spec.ID, Type: spec.SectionType, Title: spec.Title}
	for _, item := range items {
		year := 0
		if len(item.Date) >= 4 {
			year, _ = strconv.Atoi(item.Date[:4])
		}
		source := pluginFirstNonEmpty(item.Source, "tmdb")
		sec.Cards = append(sec.Cards, plugin.CatalogCard{ID: "rex-external:" + source + ":" + item.Kind + ":" + item.ID, Title: item.Title, PosterURL: item.Poster, BackdropURL: item.Backdrop, Year: year, Score: item.Score, ContentKind: onOff(item.Kind == "tv", "series", "movie")})
	}
	return sec
}

// Shared wide-card artwork may fall back to PosterURL for local library cards.
// Discovery has separate observed poster/backdrop fields: do not turn a vertical
// poster into a pretend landscape image. Keep the source section intact so a
// user's global poster/wall/collage override still has its genuine poster.
func embyRexDiscoveryForStyle(sec plugin.FeedSection, style embyRexCardStyle) plugin.FeedSection {
	switch style {
	case rexFeature, rexLandscape, rexWatch, rexCover, rexList:
		sec.Cards = append([]plugin.CatalogCard(nil), sec.Cards...)
		for i := range sec.Cards {
			if sec.Cards[i].BackdropURL == "" {
				sec.Cards[i].PosterURL = ""
			}
		}
	}
	return sec
}

func (a *app) embyRexMetadataConfiguration(c *ui.Context, p *pluginApp, key string) {
	rawText(c, "配置 TMDB 数据接口后可加载推荐与追剧日历").FontSize(12.5).TextColor(embyRexMuted).MaxLines(2)
	if a.embyRexActionButton(c, key+":settings", "配置 TMDB 数据接口") {
		a.pluginOpenSettings(p)
	}
}

func embyRexCalendarStatus(status string) string {
	switch status {
	case "Ended":
		return "已完结"
	case "Canceled":
		return "已取消"
	case "Returning Series":
		return "仍在播出"
	case "In Production":
		return "制作中"
	case "Planned":
		return "计划中"
	case "Pilot":
		return "试播"
	default:
		return ""
	}
}

func embyRexCalendarEpisodeText(ep *rexmeta.TVEpisode) string {
	if ep == nil {
		return ""
	}
	text := fmt.Sprintf("S%dE%d · %s", ep.SeasonNumber, ep.EpisodeNumber, pluginFirstNonEmpty(ep.AirDate, "日期待定"))
	if ep.Name != "" {
		text += " · " + ep.Name
	}
	return text
}

func (a *app) embyRexDetailCalendar(c *ui.Context, p *pluginApp, pl *pluginPlayer, card plugin.CatalogCard, key string, width float32) {
	// Episode/season provider IDs are not necessarily their parent TV's ID.
	// Do not guess a parent identity from a title or send those IDs to /tv/.
	if (card.ContentKind == "episode" || card.ContentKind == "season") && card.SeriesTMDBID != "" {
		card.TMDBID, card.ContentKind = card.SeriesTMDBID, "series"
	}
	if p == nil || pl == nil || card.ContentKind != "series" {
		return
	}
	s := a.embyRexEnhancements(p)
	if s == nil || s.disabled {
		return
	}
	entry := s.calendarSnapshot(card.TMDBID, false)
	ui.Column(c.Key(key + ":calendar")).Width(width).Gap(8).Children(func() {
		ui.Row(c.Key(key + ":calendar:heading")).Width(width).AlignItems(ui.Center).Gap(12).Children(func() {
			embyRexDetailHeading(c, "追剧日历")
			ui.Box(c).Grow(1)
			if !entry.Loading && entry.Error != "tmdb_not_configured" && entry.Error != "tmdb_id_required" && a.embyRexActionButton(c, key+":calendar:refresh", "刷新追剧日历") {
				s.calendarSnapshot(card.TMDBID, true)
			}
		})
		if entry.Error == "tmdb_not_configured" {
			a.embyRexMetadataConfiguration(c, p, key+":calendar")
			return
		}
		if entry.Error == "tmdb_id_required" {
			rawText(c, "缺少剧集 TMDB ID，暂无排期").FontSize(12.5).TextColor(embyRexMuted)
			return
		}
		if entry.Loading {
			rawText(c, "正在加载排期…").FontSize(12.5).TextColor(embyRexMuted)
		}
		if entry.Error != "" {
			rawText(c, "排期暂时不可用，已有信息仍保留").FontSize(12.5).TextColor(embyRexMuted)
		}
		data := entry.Data
		if data.TMDBID == "" {
			return
		}
		if status := embyRexCalendarStatus(data.Status); status != "" {
			rawText(c, status).FontSize(12.5).TextColor(embyRexGreen)
		}
		if data.Next != nil {
			rawText(c, "下一集 · "+embyRexCalendarEpisodeText(data.Next)).FontSize(13).TextColor(white).MaxLines(3)
		} else if data.Status != "Ended" && data.Status != "Canceled" {
			rawText(c, "下次播出时间未公布").FontSize(12.5).TextColor(embyRexMuted)
		}
		if data.Last != nil {
			rawText(c, "上次播出 · "+embyRexCalendarEpisodeText(data.Last)).FontSize(12.5).TextColor(embyRexMuted).MaxLines(3)
		}
		for _, season := range data.Seasons {
			if season.AirDate == "" {
				continue
			}
			name := pluginFirstNonEmpty(season.Name, fmt.Sprintf("第 %d 季", season.SeasonNumber))
			rawText(c, name+" · 首播 "+season.AirDate).FontSize(12).TextColor(embyRexMuted).MaxLines(2)
		}
		rawText(c, "来源：TMDB · 播出日期不代表媒体库已上架").FontSize(11).TextColor(embyRexFaint).MaxLines(2)
	})
}

func (a *app) embyRexRefreshSubscribedCalendar(p *pluginApp, subs []plugin.WatchlistEntry) {
	s := a.embyRexEnhancements(p)
	if s == nil || s.disabled {
		return
	}
	seen := map[string]bool{}
	for _, sub := range subs {
		id := embyRexCalendarID(sub.TMDBID)
		if id != "" && !seen[id] && (sub.Source == "" || sub.Source == "emby") {
			seen[id] = true
			s.calendarSnapshot(id, true)
		}
		if len(seen) >= 100 {
			break
		}
	}
}

// Nonblocking: every row is a current subscription paired with a snapshot of
// the shared per-TV cache. It never waits for another row or accesses a gateway.
func (a *app) embyRexSubscribedCalendar(p *pluginApp, subs []plugin.WatchlistEntry) []embyCalendarRow {
	if p == nil {
		return nil
	}
	s := a.embyRexEnhancements(p)
	if s == nil || s.disabled {
		p.rexCalendarLoading = false
		return nil
	}
	out := make([]embyCalendarRow, 0, len(subs))
	loading := false
	for i, sub := range subs {
		row := embyCalendarRow{ID: sub.ID, Title: sub.Title, PosterURL: sub.PosterURL, TMDBID: sub.TMDBID}
		if sub.Source != "" && sub.Source != "emby" {
			row.Err = "此订阅来源暂无原生排期"
			out = append(out, row)
			continue
		}
		if i >= 100 {
			row.Err = "订阅较多，暂仅加载前 100 条排期"
			out = append(out, row)
			continue
		}
		entry := s.calendarSnapshot(sub.TMDBID, false)
		loading = loading || entry.Loading
		row.Status = embyRexCalendarStatus(entry.Data.Status)
		switch {
		case entry.Error == "tmdb_id_required":
			row.Err = "缺少 TMDB ID，暂无排期"
		case entry.Error == "tmdb_not_configured":
			row.Err = "请配置 TMDB 数据接口"
		case entry.Error != "" && entry.Data.TMDBID == "":
			row.Err = "排期暂时不可用"
		case entry.Data.Next != nil:
			row.Date, row.Season, row.Episode = entry.Data.Next.AirDate, entry.Data.Next.SeasonNumber, entry.Data.Next.EpisodeNumber
		case entry.Loading && entry.Data.TMDBID == "":
			row.Err = "正在加载排期…"
		default:
			if row.Status == "" || entry.Data.Status == "Returning Series" {
				row.Status = "下次播出时间未公布"
			}
			if entry.Data.Last != nil {
				row.Status += " · 上次播出 " + embyRexCalendarEpisodeText(entry.Data.Last)
			}
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date == "" {
			return false
		}
		return out[j].Date == "" || out[i].Date < out[j].Date
	})
	p.rexCalendarLoading, p.rexCalendarRows = loading, out
	if !loading {
		p.rexCalendarAt = time.Now()
	}
	return out
}
