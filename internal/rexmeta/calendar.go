package rexmeta

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"
)

// TVCalendar contains only observed TMDB dates. A missing Next does not imply
// that a show has ended, and an air date has no implied time of day or timezone.
type TVCalendar struct {
	TMDBID  string     `json:"tmdbId"`
	Status  string     `json:"status,omitempty"`
	Next    *TVEpisode `json:"next,omitempty"`
	Last    *TVEpisode `json:"last,omitempty"`
	Seasons []TVSeason `json:"seasons"`
	Source  string     `json:"source"`
}

type TVEpisode struct {
	ID            int64  `json:"id"`
	Name          string `json:"name,omitempty"`
	AirDate       string `json:"airDate,omitempty"`
	SeasonNumber  int    `json:"seasonNumber"`
	EpisodeNumber int    `json:"episodeNumber"`
}

type TVSeason struct {
	ID           int64  `json:"id"`
	Name         string `json:"name,omitempty"`
	AirDate      string `json:"airDate,omitempty"`
	SeasonNumber int    `json:"seasonNumber"`
	EpisodeCount int    `json:"episodeCount"`
}

type tmdbCalendarEpisode struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	AirDate       string `json:"air_date"`
	SeasonNumber  *int   `json:"season_number"`
	EpisodeNumber *int   `json:"episode_number"`
}

// TVCalendar fetches one TV detail document through the same authorized native
// bridge as TMDBGet. It makes no ratings, watch-provider, per-season or gateway
// requests. Hosts own caching so failures cannot leak between credential scopes.
func (c *Client) TVCalendar(ctx context.Context, tmdbID string) (TVCalendar, error) {
	if c == nil {
		return TVCalendar{}, ErrTMDBNotConfigured
	}
	id := strings.TrimSpace(tmdbID)
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 || !digits(id) {
		return TVCalendar{}, sourceError("tmdb", "id_required")
	}
	id = strconv.FormatInt(n, 10)
	var raw struct {
		ID        int64                `json:"id"`
		MediaType string               `json:"media_type"`
		Status    string               `json:"status"`
		Next      *tmdbCalendarEpisode `json:"next_episode_to_air"`
		Last      *tmdbCalendarEpisode `json:"last_episode_to_air"`
		Seasons   []struct {
			ID           int64  `json:"id"`
			Name         string `json:"name"`
			AirDate      string `json:"air_date"`
			SeasonNumber *int   `json:"season_number"`
			EpisodeCount int    `json:"episode_count"`
		} `json:"seasons"`
	}
	if err := c.tmdbJSON(ctx, "/tv/"+id, map[string]any{"language": "zh-CN"}, &raw); err != nil {
		return TVCalendar{}, err
	}
	if raw.ID != n || raw.MediaType != "" && raw.MediaType != "tv" {
		return TVCalendar{}, sourceError("tmdb", "identity_mismatch")
	}
	out := TVCalendar{TMDBID: id, Status: calendarText(raw.Status, 120), Source: "tmdb", Seasons: []TVSeason{}}
	out.Next, out.Last = calendarEpisode(raw.Next), calendarEpisode(raw.Last)
	seen := map[int]bool{}
	for _, season := range raw.Seasons {
		if season.ID <= 0 || season.SeasonNumber == nil || *season.SeasonNumber < 0 || *season.SeasonNumber > 1000 || season.EpisodeCount < 0 || seen[*season.SeasonNumber] {
			continue
		}
		seen[*season.SeasonNumber] = true
		out.Seasons = append(out.Seasons, TVSeason{ID: season.ID, Name: calendarText(season.Name, 300), AirDate: calendarDate(season.AirDate), SeasonNumber: *season.SeasonNumber, EpisodeCount: season.EpisodeCount})
		if len(out.Seasons) >= 100 {
			break
		}
	}
	sort.SliceStable(out.Seasons, func(i, j int) bool { return out.Seasons[i].SeasonNumber < out.Seasons[j].SeasonNumber })
	return out, nil
}

func calendarEpisode(raw *tmdbCalendarEpisode) *TVEpisode {
	if raw == nil || raw.ID <= 0 || raw.SeasonNumber == nil || raw.EpisodeNumber == nil || *raw.SeasonNumber < 0 || *raw.SeasonNumber > 1000 || *raw.EpisodeNumber < 1 || *raw.EpisodeNumber > 100000 {
		return nil
	}
	return &TVEpisode{ID: raw.ID, Name: calendarText(raw.Name, 300), AirDate: calendarDate(raw.AirDate), SeasonNumber: *raw.SeasonNumber, EpisodeNumber: *raw.EpisodeNumber}
}

func calendarDate(raw string) string {
	if len(raw) != 10 {
		return ""
	}
	d, err := time.Parse("2006-01-02", raw)
	if err != nil || d.Year() < 1800 || d.Year() > 2199 || d.Format("2006-01-02") != raw {
		return ""
	}
	return raw
}

func calendarText(raw string, limit int) string {
	text := strings.TrimSpace(raw)
	if len([]rune(text)) > limit {
		return ""
	}
	return text
}
