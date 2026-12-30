package rexmeta

import (
	"context"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// PublicDiscovery preserves the provider's identity. A Trakt/MAL/Bangumi ID
// must never be passed to an Emby or TMDB resolver as though it were that ID.
type PublicDiscovery struct {
	Source       string          `json:"source"`
	Title        string          `json:"title"`
	Items        []DiscoveryItem `json:"items"`
	FallbackFrom string          `json:"fallbackFrom,omitempty"`
	PrimaryError string          `json:"primaryError,omitempty"` // stable provider code, never an error body or URL
}

type DiscoveryItem struct {
	Source   string `json:"source"`
	ID       string `json:"id"`
	TMDBID   string `json:"tmdbId,omitempty"`
	IMDBID   string `json:"imdbId,omitempty"`
	Kind     string `json:"kind"`
	Category string `json:"category,omitempty"` // anime is a category, not a guessed TMDB type
	Network  string `json:"network,omitempty"`  // observed series broadcaster, never a licence claim
	Weekday  int    `json:"weekday,omitempty"`  // observed weekly slot, not a next-episode date
	Title    string `json:"title"`
	Poster   string `json:"poster,omitempty"`
	Backdrop string `json:"backdrop,omitempty"`
	Year     int    `json:"year,omitempty"`
	Score    string `json:"score,omitempty"`
}

// DiscoverPublic uses the same public metadata providers referenced by the
// supplied modules, without the modules' mandatory TMDB remapping step.
func (c *Client) DiscoverPublic(ctx context.Context, section string) (PublicDiscovery, error) {
	if c == nil {
		return PublicDiscovery{}, sourceError("discovery", "unavailable")
	}
	ctx, cancel := c.boundedContext(ctx)
	defer cancel()
	ctx, budgetCancel := context.WithTimeout(ctx, 8*time.Second)
	defer budgetCancel()
	if ctx.Err() != nil {
		return PublicDiscovery{}, requestError(ctx, "discovery", ctx.Err())
	}
	switch section {
	case "popular":
		return c.traktDiscovery(ctx)
	case "top-rated":
		return c.publicDiscoveryFallback(ctx, "jikan", c.jikanDiscovery, "/movies/watched/weekly", "本周热看电影 · Trakt", "movie")
	case "on-air":
		return c.publicDiscoveryFallback(ctx, "bangumi", c.bangumiDiscovery, "/shows/trending", "热门剧集 · Trakt", "series")
	default:
		return PublicDiscovery{}, sourceError("discovery", "unsupported_section")
	}
}

func (c *Client) publicDiscoveryFallback(ctx context.Context, source string, primary func(context.Context) (PublicDiscovery, error), endpoint, title, kind string) (PublicDiscovery, error) {
	primaryCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	out, primaryErr := primary(primaryCtx)
	cancel()
	if primaryErr == nil {
		return out, nil
	}
	if ctx.Err() != nil {
		return PublicDiscovery{}, requestError(ctx, "discovery", ctx.Err())
	}
	out, err := c.traktDiscoveryFeed(ctx, endpoint, title, kind)
	if err != nil {
		return PublicDiscovery{}, err
	}
	out.FallbackFrom, out.PrimaryError = source, primaryErr.Error()
	return out, nil
}

func PublicDiscoveryImage(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) > 2048 {
		return ""
	}
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	if strings.HasPrefix(raw, "images.trakt.tv/") || strings.HasPrefix(raw, "walter-r2.trakt.tv/") || strings.HasPrefix(raw, "media.trakt.tv/") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || strings.Contains(u.Path, "..") {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "images.trakt.tv", "walter-r2.trakt.tv", "media.trakt.tv", "cdn.myanimelist.net", "lain.bgm.tv", "image.tmdb.org", "media.themoviedb.org":
	default:
		return ""
	}
	if !strings.HasPrefix(u.Path, "/") || strings.Contains(u.Path, "//") {
		return ""
	}
	for _, ch := range u.Path {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || strings.ContainsRune("/_.-", ch)) {
			return ""
		}
	}
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".jpg", ".jpeg", ".png", ".webp":
	default:
		return ""
	}
	u.Host = host
	return u.String()
}

func discoveryImage(candidates ...string) string {
	for _, raw := range candidates {
		if image := PublicDiscoveryImage(raw); image != "" {
			return image
		}
	}
	return ""
}

func discoveryTitle(raw string) string {
	title := strings.TrimSpace(raw)
	if title == "" || !utf8.ValidString(title) || utf8.RuneCountInString(title) > 300 {
		return ""
	}
	for _, ch := range title {
		if unicode.IsControl(ch) || ch >= 0x202a && ch <= 0x202e || ch >= 0x2066 && ch <= 0x2069 {
			return ""
		}
	}
	return title
}

func discoveryYear(year int) int {
	if year < 1800 || year > 2199 {
		return 0
	}
	return year
}

type traktDiscoveryMedia struct {
	Title  string  `json:"title"`
	Year   int     `json:"year"`
	Rating float64 `json:"rating"`
	Votes  int     `json:"votes"`
	IDs    struct {
		Trakt int64  `json:"trakt"`
		TMDB  int64  `json:"tmdb"`
		IMDB  string `json:"imdb"`
	} `json:"ids"`
	Images struct {
		Poster []string `json:"poster"`
		Fanart []string `json:"fanart"`
	} `json:"images"`
}

func (c *Client) traktDiscovery(ctx context.Context) (PublicDiscovery, error) {
	return c.traktDiscoveryFeed(ctx, "/movies/trending", "Trakt 热门电影", "movie")
}

func (c *Client) traktDiscoveryFeed(ctx context.Context, endpoint, title, kind string) (PublicDiscovery, error) {
	ctx, cancel := context.WithTimeout(ctx, 6500*time.Millisecond)
	defer cancel()
	// Only internal fixed endpoints are accepted; this is not a public URL fetcher.
	switch endpoint {
	case "/movies/trending", "/movies/watched/weekly":
		if kind != "movie" {
			return PublicDiscovery{}, sourceError("trakt", "invalid_request")
		}
	case "/shows/trending":
		if kind != "series" {
			return PublicDiscovery{}, sourceError("trakt", "invalid_request")
		}
	default:
		return PublicDiscovery{}, sourceError("trakt", "invalid_request")
	}
	var rows []struct {
		Movie traktDiscoveryMedia `json:"movie"`
		Show  traktDiscoveryMedia `json:"show"`
	}
	if err := c.traktJSON(ctx, endpoint+"?limit=20&extended=full,images", &rows); err != nil {
		return PublicDiscovery{}, err
	}
	if rows == nil {
		return PublicDiscovery{}, sourceError("trakt", "invalid_response")
	}
	out := PublicDiscovery{Source: "trakt", Title: title, Items: []DiscoveryItem{}}
	seen := map[int64]bool{}
	for _, row := range rows {
		m := row.Movie
		if kind == "series" {
			m = row.Show
		}
		title := discoveryTitle(m.Title)
		if m.IDs.Trakt <= 0 || title == "" || seen[m.IDs.Trakt] {
			continue
		}
		seen[m.IDs.Trakt] = true
		item := DiscoveryItem{Source: "trakt", ID: strconv.FormatInt(m.IDs.Trakt, 10), Kind: kind, Title: title, Year: discoveryYear(m.Year)}
		item.IMDBID = canonicalIMDBID(m.IDs.IMDB)
		if m.IDs.TMDB > 0 {
			item.TMDBID = strconv.FormatInt(m.IDs.TMDB, 10)
		}
		for _, p := range m.Images.Poster {
			if item.Poster = PublicDiscoveryImage(p); item.Poster != "" {
				break
			}
		}
		for _, p := range m.Images.Fanart {
			if item.Backdrop = PublicDiscoveryImage(p); item.Backdrop != "" {
				break
			}
		}
		if m.Votes > 0 && m.Rating > 0 && m.Rating <= 10 {
			item.Score = strconv.FormatFloat(m.Rating, 'f', 1, 64)
		}
		out.Items = append(out.Items, item)
		if len(out.Items) == 20 {
			break
		}
	}
	return out, nil
}

func (c *Client) jikanDiscovery(ctx context.Context) (PublicDiscovery, error) {
	var body struct {
		Data *[]struct {
			ID       int64   `json:"mal_id"`
			Title    string  `json:"title"`
			Type     string  `json:"type"`
			Year     int     `json:"year"`
			Score    float64 `json:"score"`
			ScoredBy int     `json:"scored_by"`
			Images   struct {
				JPG struct {
					URL   string `json:"image_url"`
					Large string `json:"large_image_url"`
				} `json:"jpg"`
			} `json:"images"`
		} `json:"data"`
	}
	if err := c.getJSON(ctx, "jikan", "https://api.jikan.moe/v4/top/anime?limit=20", http.Header{"Accept": {"application/json"}}, &body); err != nil {
		return PublicDiscovery{}, err
	}
	if body.Data == nil {
		return PublicDiscovery{}, sourceError("jikan", "invalid_response")
	}
	out := PublicDiscovery{Source: "jikan", Title: "高分动漫 · MyAnimeList", Items: []DiscoveryItem{}}
	seen := map[int64]bool{}
	for _, m := range *body.Data {
		title := discoveryTitle(m.Title)
		if m.ID <= 0 || title == "" || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		kind := "series"
		if strings.EqualFold(m.Type, "Movie") {
			kind = "movie"
		}
		item := DiscoveryItem{Source: "jikan", ID: strconv.FormatInt(m.ID, 10), Kind: kind, Category: "anime", Title: title, Year: discoveryYear(m.Year), Poster: discoveryImage(m.Images.JPG.Large, m.Images.JPG.URL)}
		if m.ScoredBy > 0 && m.Score > 0 && m.Score <= 10 {
			item.Score = strconv.FormatFloat(m.Score, 'f', 1, 64)
		}
		out.Items = append(out.Items, item)
		if len(out.Items) == 20 {
			break
		}
	}
	return out, nil
}

func (c *Client) bangumiDiscovery(ctx context.Context) (PublicDiscovery, error) {
	var days []struct {
		Weekday struct {
			ID int `json:"id"`
		} `json:"weekday"`
		Items []struct {
			ID      int64  `json:"id"`
			Type    int    `json:"type"`
			Name    string `json:"name"`
			Chinese string `json:"name_cn"`
			AirDate string `json:"air_date"`
			Images  struct {
				Large  string `json:"large"`
				Common string `json:"common"`
			} `json:"images"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, "bangumi", "https://api.bgm.tv/calendar", http.Header{"Accept": {"application/json"}}, &days); err != nil {
		return PublicDiscovery{}, err
	}
	if days == nil {
		return PublicDiscovery{}, sourceError("bangumi", "invalid_response")
	}
	// A public weekly calendar, not invented next-episode dates for a title.
	out := PublicDiscovery{Source: "bangumi", Title: "本周动漫放送 · Bangumi", Items: []DiscoveryItem{}}
	seen := map[int64]bool{}
	for _, day := range days {
		if day.Weekday.ID < 1 || day.Weekday.ID > 7 {
			continue
		}
		for _, m := range day.Items {
			if m.ID <= 0 || seen[m.ID] || m.Type != 0 && m.Type != 2 {
				continue
			}
			title := firstText(discoveryTitle(m.Chinese), discoveryTitle(m.Name))
			if title == "" {
				continue
			}
			seen[m.ID] = true
			year := 0
			if d, err := time.Parse("2006-01-02", m.AirDate); err == nil {
				year = discoveryYear(d.Year())
			}
			out.Items = append(out.Items, DiscoveryItem{Source: "bangumi", ID: strconv.FormatInt(m.ID, 10), Kind: "series", Category: "anime", Weekday: day.Weekday.ID, Title: title, Year: year, Poster: discoveryImage(m.Images.Large, m.Images.Common)})
			if len(out.Items) == 20 {
				return out, nil
			}
		}
	}
	return out, nil
}
