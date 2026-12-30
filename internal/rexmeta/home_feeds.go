package rexmeta

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Windows builds must not depend on an installed IANA database.
)

// HomeFeedRequest contains public filtering inputs, never a URL or credential.
// Now is an injectable reference clock; zero uses time.Now. Empty Region and
// Timezone default to CN and Asia/Shanghai. A Trakt result remains GLOBAL: its
// calendar does not establish availability in the requested cinema region.
type HomeFeedRequest struct {
	Section  string
	Region   string
	Timezone string
	Now      time.Time
}

// Semantics states what the source actually measured. In particular weekly
// watch counts are not a measured increase, and episode air dates do not prove
// that an Emby library has the episode or that a title is in Chinese cinemas.
type HomeFeed struct {
	Section     string            `json:"section"`
	Source      string            `json:"source"`
	Title       string            `json:"title"`
	Semantics   string            `json:"semantics"`
	Region      string            `json:"region"`
	Timezone    string            `json:"timezone"`
	AsOfDate    string            `json:"asOfDate"`
	FetchedAt   time.Time         `json:"fetchedAt"`
	Items       []HomeFeedItem    `json:"items"`
	Diagnostics map[string]string `json:"diagnostics,omitempty"`
}

type HomeFeedItem struct {
	DiscoveryItem
	EpisodeID    string    `json:"episodeId,omitempty"` // Trakt episode ID, not an Emby/TMDB ID
	Season       int       `json:"season,omitempty"`
	Episode      int       `json:"episode,omitempty"`
	AirsAt       time.Time `json:"airsAt,omitzero"`   // observed instant converted to feed Timezone
	AirDate      string    `json:"airDate,omitempty"` // local calendar date, never the show's original premiere
	WeekWatchers int64     `json:"weekWatchers,omitempty"`
	WeekPlays    int64     `json:"weekPlays,omitempty"`
}

type homeRequest struct {
	HomeFeedRequest
	location       *time.Location
	start, timeEnd time.Time
}

func normalizeHomeRequest(req HomeFeedRequest) (homeRequest, error) {
	if req.Region == "" {
		req.Region = "CN"
	}
	if req.Region = country(req.Region); req.Region == "" {
		return homeRequest{}, sourceError("home", "invalid_region")
	}
	if req.Timezone == "" {
		req.Timezone = "Asia/Shanghai"
	}
	if len(req.Timezone) > 64 || req.Timezone == "Local" || strings.Contains(req.Timezone, "..") || strings.HasPrefix(req.Timezone, "/") {
		return homeRequest{}, sourceError("home", "invalid_timezone")
	}
	location, err := time.LoadLocation(req.Timezone)
	if err != nil {
		return homeRequest{}, sourceError("home", "invalid_timezone")
	}
	if req.Now.IsZero() {
		req.Now = time.Now()
	}
	now := req.Now.In(location)
	if now.Year() < 1800 || now.Year() > 2199 {
		return homeRequest{}, sourceError("home", "invalid_date")
	}
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
	return homeRequest{HomeFeedRequest: req, location: location, start: start, timeEnd: start.AddDate(0, 0, 7)}, nil
}

func newHomeFeed(req homeRequest, section string) HomeFeed {
	out := HomeFeed{Section: section, Source: "trakt", Region: "GLOBAL", Timezone: req.location.String(), AsOfDate: req.start.Format("2006-01-02"), FetchedAt: req.Now.UTC(), Items: []HomeFeedItem{}, Diagnostics: map[string]string{}}
	switch section {
	case "weekly":
		out.Title = "周观看排行 · Trakt"
		out.Semantics = "weekly-watch-count"
	case "on-air":
		out.Title = "正在播出 · 今起七日有新集"
		out.Semantics = "calendar-next-7-local-days"
	case "anime-today":
		out.Title = "当日动漫 · Trakt 日历"
		out.Semantics = "calendar-local-date-animation"
	case "now-playing":
		out.Title = "正在热映 · TMDB"
		out.Semantics = "cinema-now-playing"
		out.Source = "tmdb-public-page"
		out.Region = req.Region
	}
	return out
}

func (c *Client) homeClient() *Client {
	local := *c
	local.timeout = min(c.timeout, 6*time.Second)
	local.maxBody = min(c.maxBody, 3<<20)
	client := *c.http
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	local.http = &client
	return &local
}

// HomeFeed fetches one independently failing public section. on-air and
// anime-today callers should prefer HomeCalendar to share their single request.
// No popular/trending list is substituted for a cinema or dated calendar feed.
func (c *Client) HomeFeed(ctx context.Context, req HomeFeedRequest) (HomeFeed, error) {
	if c == nil {
		return HomeFeed{}, sourceError("home", "unavailable")
	}
	if req.Section == "on-air" || req.Section == "anime-today" {
		onAir, anime, err := c.HomeCalendar(ctx, req)
		if req.Section == "anime-today" {
			return anime, err
		}
		return onAir, err
	}
	if req.Section != "weekly" && req.Section != "now-playing" {
		return HomeFeed{}, sourceError("home", "unsupported_section")
	}
	normalized, err := normalizeHomeRequest(req)
	if err != nil {
		return HomeFeed{}, err
	}
	local := c.homeClient()
	ctx, cancel := local.boundedContext(ctx)
	defer cancel()
	out := newHomeFeed(normalized, req.Section)
	if ctx.Err() != nil {
		return out, requestError(ctx, "home", ctx.Err())
	}
	if req.Section == "now-playing" {
		return local.homeNowPlaying(ctx, normalized, out)
	}
	var rows []struct {
		Watchers *int64              `json:"watcher_count"`
		Plays    *int64              `json:"play_count"`
		Movie    traktDiscoveryMedia `json:"movie"`
	}
	if err = local.traktJSON(ctx, "/movies/watched/weekly?limit=20&extended=full,images", &rows); err != nil {
		out.Diagnostics["trakt"] = err.Error()
		return out, err
	}
	if rows == nil {
		return out, sourceError("home", "invalid_response")
	}
	seen := map[string]bool{}
	for _, row := range rows {
		item, ok := homeDiscoveryItem(row.Movie, "movie")
		if !ok || seen[item.ID] || row.Watchers == nil || row.Plays == nil || *row.Watchers < 0 || *row.Plays < 0 || *row.Watchers > 1e12 || *row.Plays > 1e12 || *row.Plays < *row.Watchers || *row.Watchers == 0 {
			continue
		}
		seen[item.ID] = true
		// Preserve the provider's watched-weekly ranking. Both supplied counts
		// are exposed; neither a growth percentage nor a comparison is invented.
		out.Items = append(out.Items, HomeFeedItem{DiscoveryItem: item, WeekWatchers: *row.Watchers, WeekPlays: *row.Plays})
		if len(out.Items) == 20 {
			break
		}
	}
	if len(rows) > 0 && len(out.Items) == 0 {
		return out, sourceError("home", "invalid_response")
	}
	return out, nil
}

func homeDiscoveryItem(media traktDiscoveryMedia, kind string) (DiscoveryItem, bool) {
	title := discoveryTitle(media.Title)
	if media.IDs.Trakt <= 0 || title == "" {
		return DiscoveryItem{}, false
	}
	item := DiscoveryItem{Source: "trakt", ID: strconv.FormatInt(media.IDs.Trakt, 10), Kind: kind, Title: title, Year: discoveryYear(media.Year), IMDBID: canonicalIMDBID(media.IDs.IMDB)}
	if media.IDs.TMDB > 0 {
		item.TMDBID = strconv.FormatInt(media.IDs.TMDB, 10)
	}
	item.Poster = discoveryImage(media.Images.Poster...)
	item.Backdrop = discoveryImage(media.Images.Fanart...)
	if media.Votes > 0 && media.Rating >= 0 && media.Rating <= 10 {
		item.Score = strconv.FormatFloat(media.Rating, 'f', 1, 64)
	}
	return item, true
}

// homeCalendarPath covers the local seven-day window with whole UTC days. The
// returned events are still filtered by exact instants afterwards. Using
// AddDate instead of 7*24h handles daylight-saving transitions correctly.
func homeCalendarPath(req homeRequest) string {
	start := req.start.UTC()
	first := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	days := 0
	for end := first; end.Before(req.timeEnd.UTC()); end = end.AddDate(0, 0, 1) {
		days++
	}
	return "/calendars/all/shows/" + first.Format("2006-01-02") + "/" + strconv.Itoa(days) + "?extended=full,images"
}

type homeCalendarRow struct {
	FirstAired string `json:"first_aired"`
	Show       struct {
		traktDiscoveryMedia
		Genres  []string `json:"genres"`
		Network string   `json:"network"`
	} `json:"show"`
	Episode struct {
		IDs struct {
			Trakt int64 `json:"trakt"`
		} `json:"ids"`
		Season     *int   `json:"season"`
		Number     *int   `json:"number"`
		FirstAired string `json:"first_aired"`
	} `json:"episode"`
}

// HomeCalendar shares one public calendar request for both sections. GLOBAL
// describes provider coverage; Timezone only controls the displayed date, not
// territory rights, local premiere availability or the user's Emby library.
func (c *Client) HomeCalendar(ctx context.Context, req HomeFeedRequest) (onAir, animeToday HomeFeed, err error) {
	if c == nil {
		return HomeFeed{}, HomeFeed{}, sourceError("home", "unavailable")
	}
	if req.Section != "" && req.Section != "on-air" && req.Section != "anime-today" {
		return HomeFeed{}, HomeFeed{}, sourceError("home", "unsupported_section")
	}
	normalized, err := normalizeHomeRequest(req)
	if err != nil {
		return HomeFeed{}, HomeFeed{}, err
	}
	onAir, animeToday = newHomeFeed(normalized, "on-air"), newHomeFeed(normalized, "anime-today")
	local := c.homeClient()
	ctx, cancel := local.boundedContext(ctx)
	defer cancel()
	if ctx.Err() != nil {
		return onAir, animeToday, requestError(ctx, "home", ctx.Err())
	}
	var rows []json.RawMessage
	if err = local.traktJSON(ctx, homeCalendarPath(normalized), &rows); err != nil {
		onAir.Diagnostics["trakt"], animeToday.Diagnostics["trakt"] = err.Error(), err.Error()
		return onAir, animeToday, err
	}
	if rows == nil || len(rows) > 5000 {
		return onAir, animeToday, sourceError("home", "invalid_response")
	}
	var valid []HomeFeedItem
	verifiedRows := 0
	for _, raw := range rows {
		var row homeCalendarRow
		if json.Unmarshal(raw, &row) != nil {
			continue
		}
		item, ok := homeDiscoveryItem(row.Show.traktDiscoveryMedia, "series")
		if !ok || row.Episode.IDs.Trakt <= 0 || row.Episode.Season == nil || *row.Episode.Season < 0 || *row.Episode.Season > 1000 || row.Episode.Number == nil || *row.Episode.Number < 1 || *row.Episode.Number > 100000 {
			continue
		}
		aired, parseErr := time.Parse(time.RFC3339Nano, row.FirstAired)
		if parseErr != nil {
			continue
		}
		if row.Episode.FirstAired != "" {
			episodeTime, parseErr := time.Parse(time.RFC3339Nano, row.Episode.FirstAired)
			if parseErr != nil || !episodeTime.Equal(aired) {
				continue
			}
		}
		verifiedRows++
		if aired.Before(normalized.start) || !aired.Before(normalized.timeEnd) {
			continue
		}
		for _, genre := range row.Show.Genres {
			if genre == "anime" {
				item.Category = "anime"
				break
			}
			if genre == "animation" {
				item.Category = "animation"
			}
		}
		if name := discoveryTitle(row.Show.Network); len([]rune(name)) <= 80 && !strings.ContainsAny(name, "/\\?#=") {
			item.Network = name
		}
		localTime := aired.In(normalized.location)
		valid = append(valid, HomeFeedItem{DiscoveryItem: item, EpisodeID: strconv.FormatInt(row.Episode.IDs.Trakt, 10), Season: *row.Episode.Season, Episode: *row.Episode.Number, AirsAt: localTime, AirDate: localTime.Format("2006-01-02")})
	}
	if len(rows) > 0 && verifiedRows == 0 {
		return onAir, animeToday, sourceError("home", "invalid_response")
	}
	sort.SliceStable(valid, func(i, j int) bool {
		if !valid[i].AirsAt.Equal(valid[j].AirsAt) {
			return valid[i].AirsAt.Before(valid[j].AirsAt)
		}
		if valid[i].ID != valid[j].ID {
			return valid[i].ID < valid[j].ID
		}
		return valid[i].EpisodeID < valid[j].EpisodeID
	})
	seenOnAir, seenAnime := map[string]bool{}, map[string]bool{}
	for _, item := range valid {
		if !seenOnAir[item.ID] && len(onAir.Items) < 20 {
			seenOnAir[item.ID] = true
			onAir.Items = append(onAir.Items, item)
		}
		if item.AirDate == animeToday.AsOfDate && (item.Category == "animation" || item.Category == "anime") && !seenAnime[item.ID] && len(animeToday.Items) < 20 {
			seenAnime[item.ID] = true
			animeToday.Items = append(animeToday.Items, item)
		}
	}
	return onAir, animeToday, nil
}

func (c *Client) homeNowPlaying(ctx context.Context, req homeRequest, out HomeFeed) (HomeFeed, error) {
	if req.Region == "CN" {
		return c.homeCinemaBeijing(ctx, req)
	}
	// No verified no-key cinema source is configured for other territories.
	// Do not issue a predictably unusable request or substitute a popular list.
	out.Source = ""
	err := sourceError("home_now_playing", "region_unavailable")
	out.Diagnostics["cinema"] = err.Error()
	return out, err
}
