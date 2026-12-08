package meta

// TMDB is the one provider that knows a film's artwork in Chinese: its
// posters, backdrops and the transparent title art a page may draw over a
// still. It also counts the seasons and names every episode.

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// tmdbAppend is everything the detail call asks for beside the entry itself:
// one request, and a page has the whole film rather than a name and a poster.
const tmdbAppend = "images,external_ids,credits,videos,release_dates,content_ratings,keywords,alternative_titles,recommendations"

// ImageBase is where TMDB serves the pictures it names.
const ImageBase = "https://image.tmdb.org/t/p"

// TMDBReady reports whether the viewer has given a key.
func (c *Client) TMDBReady() bool { return c != nil && c.TMDBKey != "" }

// tmdbGet calls TMDB through the whole chain — hosts, key forms, languages —
// and reports which language answered.
func (c *Client) tmdbGet(ctx context.Context, path string, query url.Values, out any) (string, error) {
	return c.tmdbFetch(ctx, path, query, out, nil)
}

// tmdbGetWhere is tmdbGet with a test of the answer: an entry with no title in
// it is a translation TMDB does not hold, so the next language is asked.
func (c *Client) tmdbGetWhere(ctx context.Context, path string, query url.Values, out any, good func() bool) (string, error) {
	return c.tmdbFetch(ctx, path, query, out, good)
}

type tmdbSearchAnswer struct {
	Results []struct {
		ID            int64   `json:"id"`
		MediaType     string  `json:"media_type"`
		Title         string  `json:"title"`
		Name          string  `json:"name"`
		OriginalTitle string  `json:"original_title"`
		OriginalName  string  `json:"original_name"`
		Overview      string  `json:"overview"`
		Poster        string  `json:"poster_path"`
		Backdrop      string  `json:"backdrop_path"`
		Date          string  `json:"release_date"`
		FirstAir      string  `json:"first_air_date"`
		Vote          float64 `json:"vote_average"`
		Votes         int     `json:"vote_count"`
		Lang          string  `json:"original_language"`
	} `json:"results"`
}

// TMDBSearch finds films and series by name.
func (c *Client) TMDBSearch(ctx context.Context, q string) ([]Work, error) {
	var ans tmdbSearchAnswer
	query := url.Values{"query": {q}, "include_adult": {"false"}}
	if _, err := c.tmdbGet(ctx, "/3/search/multi", query, &ans); err != nil {
		return nil, err
	}
	out := make([]Work, 0, len(ans.Results))
	for _, r := range ans.Results {
		var kind Kind
		switch r.MediaType {
		case "movie":
			kind = KindMovie
		case "tv":
			kind = KindSeries
		default:
			continue
		}
		w := Work{
			Kind: kind, TMDB: r.ID, Title: firstNonEmpty(r.Title, r.Name),
			OriginalTitle: firstNonEmpty(r.OriginalTitle, r.OriginalName),
			Overview:      r.Overview, Rating: r.Vote, Votes: r.Votes,
			Poster: ImageURL(r.Poster, "w500"), Backdrop: ImageURL(r.Backdrop, "w1280"),
			Year:   yearOf(firstNonEmpty(r.Date, r.FirstAir)),
			Source: "tmdb",
		}
		out = append(out, w)
	}
	return out, nil
}

// tmdbDetails is what the detail call answers, with its artwork, its cast and
// everything append_to_response adds.
type tmdbDetails struct {
	tmdbExtras

	ID            int64   `json:"id"`
	IMDbID        string  `json:"imdb_id"`
	Title         string  `json:"title"`
	Name          string  `json:"name"`
	OriginalTitle string  `json:"original_title"`
	OriginalName  string  `json:"original_name"`
	Overview      string  `json:"overview"`
	Poster        string  `json:"poster_path"`
	Backdrop      string  `json:"backdrop_path"`
	Date          string  `json:"release_date"`
	FirstAir      string  `json:"first_air_date"`
	Vote          float64 `json:"vote_average"`
	Votes         int     `json:"vote_count"`
	Runtime       int     `json:"runtime"`
	EpisodeRun    []int   `json:"episode_run_time"`
	Seasons       int     `json:"number_of_seasons"`
	Episodes      int     `json:"number_of_episodes"`
	Genres        []struct {
		Name string `json:"name"`
	} `json:"genres"`
	Countries []struct {
		Code string `json:"iso_3166_1"`
		Name string `json:"name"`
	} `json:"production_countries"`
	ExternalIDs struct {
		IMDb string `json:"imdb_id"`
		TVDB int64  `json:"tvdb_id"`
	} `json:"external_ids"`
	Images struct {
		Posters []struct {
			File string  `json:"file_path"`
			Lang string  `json:"iso_639_1"`
			W    int     `json:"width"`
			H    int     `json:"height"`
			Vote float64 `json:"vote_average"`
		} `json:"posters"`
		Backdrops []struct {
			File string `json:"file_path"`
			Lang string `json:"iso_639_1"`
			W    int    `json:"width"`
			H    int    `json:"height"`
		} `json:"backdrops"`
		Logos []tmdbLogoImage `json:"logos"`
	} `json:"images"`
}

// TMDBWork reads one film or series, with the artwork a page may use.
func (c *Client) TMDBWork(ctx context.Context, kind Kind, id int64) (*Work, error) {
	path := fmt.Sprintf("/3/movie/%d", id)
	if kind == KindSeries {
		path = fmt.Sprintf("/3/tv/%d", id)
	}
	// The appended blocks are the layer that fails on its own: a proxy that
	// rewrites the query, or a server that refuses one of the blocks, answers
	// 400 for the whole call. So the same entry is asked for with fewer
	// blocks, and last as the entry alone — a page with a title and a poster
	// is a page, a page with an error is not.
	var (
		d    tmdbDetails
		lang string
		err  error
	)
	for _, append := range []string{tmdbAppend, tmdbAppendLite, ""} {
		query := url.Values{"include_image_language": {"zh,en,null"}}
		if append != "" {
			query.Set("append_to_response", append)
		}
		lang, err = c.tmdbGetWhere(ctx, path, query, &d, func() bool {
			return firstNonEmpty(d.Title, d.Name) != ""
		})
		if err == nil {
			break
		}
		if s := tmdbStatusOf(err); s != 400 && s != 422 && s != 500 {
			break // not the shape of the request: asking again would not help
		}
	}
	if err != nil {
		return nil, err
	}
	w := &Work{
		Kind: kind, TMDB: d.ID,
		Title:         firstNonEmpty(d.Title, d.Name),
		OriginalTitle: firstNonEmpty(d.OriginalTitle, d.OriginalName),
		Overview:      d.Overview, Rating: d.Vote, Votes: d.Votes,
		Year:    yearOf(firstNonEmpty(d.Date, d.FirstAir)),
		Seasons: d.Seasons, Episodes: d.Episodes, Source: "tmdb",
	}
	if t, err := time.Parse("2006-01-02", strings.TrimSpace(firstNonEmpty(d.Date, d.FirstAir))); err == nil {
		w.FirstAir = t
	}
	w.IMDb = firstNonEmpty(d.IMDbID, d.ExternalIDs.IMDb)
	w.TVDB = d.ExternalIDs.TVDB
	if d.Runtime > 0 {
		w.Runtime = time.Duration(d.Runtime) * time.Minute
	} else if len(d.EpisodeRun) > 0 {
		w.Runtime = time.Duration(d.EpisodeRun[0]) * time.Minute
	}
	for _, g := range d.Genres {
		w.Genres = append(w.Genres, g.Name)
	}
	for _, c := range d.Countries {
		w.Countries = append(w.Countries, c.Code)
	}
	w.Poster = ImageURL(d.Poster, "w500")
	w.Backdrop = ImageURL(d.Backdrop, "w1280")
	// A title art in Chinese is what a page draws over the still; without one
	// the English is used, which is what a film usually has.
	w.Logo = ImageURL(tmdbLogo(d.Images.Logos, firstNonEmpty(lang, c.tmdbLang())), "w500")
	if w.Poster == "" && len(d.Images.Posters) > 0 {
		w.Poster = ImageURL(d.Images.Posters[0].File, "w500")
	}
	if w.Backdrop == "" && len(d.Images.Backdrops) > 0 {
		w.Backdrop = ImageURL(d.Images.Backdrops[0].File, "w1280")
	}
	tmdbApplyExtras(&d, w, kind)
	return w, nil
}

// tmdbLogoImage is one piece of title art.
type tmdbLogoImage struct {
	File string  `json:"file_path"`
	Lang string  `json:"iso_639_1"`
	W    int     `json:"width"`
	H    int     `json:"height"`
	Vote float64 `json:"vote_average"`
}

// tmdbLogo picks the title art: one in the viewer's language first, the
// English next, any last.
func tmdbLogo(logos []tmdbLogoImage, lang string) string {
	want := "zh"
	if len(lang) >= 2 {
		want = lang[:2]
	}
	best, bestScore := "", -1.0
	for _, l := range logos {
		score := l.Vote
		switch l.Lang {
		case want:
			score += 10
		case "en":
			score += 5
		}
		if score > bestScore {
			best, bestScore = l.File, score
		}
	}
	return best
}

// TMDBImage is one picture TMDB holds for a film.
type TMDBImage struct {
	URL    string
	Lang   string
	Width  int
	Height int
}

// TMDBGallery is every still and title art a film has, for the page that
// shows them.
func (c *Client) TMDBGallery(ctx context.Context, kind Kind, id int64) ([]TMDBImage, error) {
	path := fmt.Sprintf("/3/movie/%d/images", id)
	if kind == KindSeries {
		path = fmt.Sprintf("/3/tv/%d/images", id)
	}
	var d struct {
		Backdrops []struct {
			File string `json:"file_path"`
			Lang string `json:"iso_639_1"`
			W    int    `json:"width"`
			H    int    `json:"height"`
		} `json:"backdrops"`
	}
	query := url.Values{"include_image_language": {"zh,en,null"}}
	if _, err := c.tmdbGet(ctx, path, query, &d); err != nil {
		return nil, err
	}
	out := make([]TMDBImage, 0, len(d.Backdrops))
	for _, b := range d.Backdrops {
		out = append(out, TMDBImage{URL: ImageURL(b.File, "w1280"), Lang: b.Lang, Width: b.W, Height: b.H})
	}
	return out, nil
}

// Episode is one episode as a provider lists it.
type Episode struct {
	Season   int
	Number   int
	Name     string
	Overview string
	Still    string
	Air      time.Time
	Runtime  time.Duration
}

// TMDBSeason lists a season's episodes, which is what a page shows while the
// server's own list is still loading.
func (c *Client) TMDBSeason(ctx context.Context, id int64, season int) ([]Episode, error) {
	var d struct {
		Episodes []struct {
			Season   int    `json:"season_number"`
			Number   int    `json:"episode_number"`
			Name     string `json:"name"`
			Overview string `json:"overview"`
			Still    string `json:"still_path"`
			Air      string `json:"air_date"`
			Runtime  int    `json:"runtime"`
		} `json:"episodes"`
	}
	path := fmt.Sprintf("/3/tv/%d/season/%d", id, season)
	if _, err := c.tmdbGet(ctx, path, url.Values{}, &d); err != nil {
		return nil, err
	}
	out := make([]Episode, 0, len(d.Episodes))
	for _, e := range d.Episodes {
		ep := Episode{
			Season: e.Season, Number: e.Number, Name: e.Name, Overview: e.Overview,
			Still: ImageURL(e.Still, "w300"),
		}
		if e.Runtime > 0 {
			ep.Runtime = time.Duration(e.Runtime) * time.Minute
		}
		if t, err := time.Parse("2006-01-02", e.Air); err == nil {
			ep.Air = t
		}
		out = append(out, ep)
	}
	return out, nil
}

// ImageURL joins a picture TMDB names with the size wanted.
func ImageURL(path, size string) string {
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "http") {
		return path
	}
	return ImageBase + "/" + size + path
}

func yearOf(date string) int {
	if len(date) >= 4 {
		if y := atoi(date[:4]); y > 1800 {
			return int(y)
		}
	}
	return 0
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
