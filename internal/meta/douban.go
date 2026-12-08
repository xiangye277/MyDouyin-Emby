package meta

// Douban knows a Chinese film by the name this viewer calls it, and scores it
// for the audience here rather than for TMDB's. Its site API is what its own
// mobile app calls; it answers to that referer alone.

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// DoubanBase is where the site's API answers.
var DoubanBase = "https://m.douban.com"

// doubanHeaders are what the site's own client sends.
var doubanHeaders = map[string]string{
	"Referer":    "https://m.douban.com/",
	"User-Agent": "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1",
}

// DoubanReady reports whether the viewer turned Douban on.
func (c *Client) DoubanReady() bool { return c != nil && c.DoubanOn }

type doubanAnswer struct {
	Subjects []struct {
		Target struct {
			ID     string `json:"id"`
			Title  string `json:"title"`
			Year   string `json:"year"`
			Cover  string `json:"cover_url"`
			Card   string `json:"card_subtitle"`
			Rating struct {
				Value float64 `json:"value"`
				Count int     `json:"count"`
			} `json:"rating"`
			Type      string `json:"type"`
			RatingMax int    `json:"rating_max"`
		} `json:"target"`
	} `json:"subjects"`
}

// DoubanSearch finds films and series by name as the site names them.
func (c *Client) DoubanSearch(ctx context.Context, q string) ([]Work, error) {
	if !c.DoubanReady() {
		return nil, ErrNoKey
	}
	query := url.Values{"q": {q}, "start": {"0"}, "count": {"20"}}
	raw := DoubanBase + "/rexxar/api/v2/search/subjects?" + query.Encode()
	var ans doubanAnswer
	if err := doJSON(ctx, c.httpClient(), http.MethodGet, raw, doubanHeaders, nil, &ans); err != nil {
		return nil, err
	}
	out := make([]Work, 0, len(ans.Subjects))
	for _, s := range ans.Subjects {
		t := s.Target
		kind := KindMovie
		if t.Type == "tv" || strings.Contains(t.Card, "集") {
			kind = KindSeries
		}
		w := Work{
			Kind: kind, Douban: t.ID, Title: t.Title, Year: int(atoi(t.Year)),
			Poster: t.Cover, Rating: t.Rating.Value, Votes: t.Rating.Count,
			Source: "douban",
		}
		// The card line reads "2004 / 山田洋次 / 永濑正敏", which is how the
		// page names the director; the year was already taken.
		out = append(out, w)
	}
	return out, nil
}

// doubanSubject is what a film's own page says, for the score and the genres
// the search answer does not carry.
type doubanSubject struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Original string `json:"original_title"`
	Year     string `json:"year"`
	Intro    string `json:"intro"`
	Cover    string `json:"cover_url"`
	Rating   struct {
		Value float64 `json:"value"`
		Count int     `json:"count"`
	} `json:"rating"`
	Genres    []string `json:"genres"`
	Countries []string `json:"countries"`
	Durations []string `json:"durations"`
	Type      string   `json:"type"`
}

// DoubanWork reads one film or series by its site id.
func (c *Client) DoubanWork(ctx context.Context, id string) (*Work, error) {
	if !c.DoubanReady() {
		return nil, ErrNoKey
	}
	path := "/rexxar/api/v2/movie/"
	if strings.HasPrefix(id, "tv") {
		path = "/rexxar/api/v2/tv/"
	}
	var d doubanSubject
	if err := doJSON(ctx, c.httpClient(), http.MethodGet, DoubanBase+path+strings.TrimPrefix(id, "tv"), doubanHeaders, nil, &d); err != nil {
		return nil, err
	}
	w := &Work{
		Douban: d.ID, Title: d.Title, OriginalTitle: d.Original,
		Year: int(atoi(d.Year)), Overview: d.Intro, Poster: d.Cover,
		Rating: d.Rating.Value, Votes: d.Rating.Count, Genres: d.Genres,
		Countries: d.Countries, Source: "douban",
	}
	if strings.HasPrefix(id, "tv") {
		w.Kind = KindSeries
	}
	return w, nil
}
