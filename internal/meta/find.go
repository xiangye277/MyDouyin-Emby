package meta

// Finding a work from an identifier another site gave: the server's scraper
// usually knows a film's IMDb or TVDB id, which settles the match exactly and
// spares a search that could pick the wrong film of the same name.

import (
	"context"
	"net/url"
)

// TMDBFind resolves an external identifier to the work TMDB knows by it.
// source is "imdb_id", "tvdb_id" or "tvdb_id" for series: TMDB separates its
// find index by what the id names.
func (c *Client) TMDBFind(ctx context.Context, source, id string) (*Work, error) {
	if !c.TMDBReady() {
		return nil, ErrNoKey
	}
	if id == "" {
		return nil, ErrNotFound
	}
	if source == "imdb" {
		source = "imdb_id"
	}
	var ans struct {
		MovieResults   []tmdbFindRow `json:"movie_results"`
		TVResults      []tmdbFindRow `json:"tv_results"`
		EpisodeResults []tmdbFindRow `json:"tv_episode_results"`
	}
	path := "/3/find/" + url.PathEscape(id)
	query := url.Values{"external_source": {source}}
	if _, err := c.tmdbGet(ctx, path, query, &ans); err != nil {
		return nil, err
	}
	if len(ans.MovieResults) > 0 {
		return c.TMDBWork(ctx, KindMovie, ans.MovieResults[0].ID)
	}
	if len(ans.TVResults) > 0 {
		return c.TMDBWork(ctx, KindSeries, ans.TVResults[0].ID)
	}
	return nil, ErrNotFound
}

// tmdbFindRow is one line of a find answer: an id, and what it is.
type tmdbFindRow struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Name  string `json:"name"`
}
