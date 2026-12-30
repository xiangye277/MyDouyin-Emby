package rexmeta

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

type tmdbTitle struct {
	Title string `json:"title"`
	Name  string `json:"name"`
}

type tmdbDetail struct {
	ID               int64    `json:"id"`
	MediaType        string   `json:"media_type"`
	Title            string   `json:"title"`
	Name             string   `json:"name"`
	OriginalTitle    string   `json:"original_title"`
	OriginalName     string   `json:"original_name"`
	OriginalLanguage string   `json:"original_language"`
	ReleaseDate      string   `json:"release_date"`
	FirstAirDate     string   `json:"first_air_date"`
	VoteAverage      *float64 `json:"vote_average"`
	VoteCount        int64    `json:"vote_count"`
	Images           struct {
		Logos []struct {
			FilePath    string  `json:"file_path"`
			Language    string  `json:"iso_639_1"`
			VoteAverage float64 `json:"vote_average"`
			VoteCount   int64   `json:"vote_count"`
		} `json:"logos"`
	} `json:"images"`
	Translations struct {
		Translations []struct {
			Language string    `json:"iso_639_1"`
			Country  string    `json:"iso_3166_1"`
			Data     tmdbTitle `json:"data"`
		} `json:"translations"`
	} `json:"translations"`
	AlternativeTitles struct {
		Titles  []tmdbAlternative `json:"titles"`
		Results []tmdbAlternative `json:"results"`
	} `json:"alternative_titles"`
	Networks []struct {
		ID            int64  `json:"id"`
		Name          string `json:"name"`
		LogoPath      string `json:"logo_path"`
		OriginCountry string `json:"origin_country"`
	} `json:"networks"`
}

type tmdbAlternative struct {
	Country string `json:"iso_3166_1"`
	Title   string `json:"title"`
}

func (c *Client) detail(ctx context.Context, typ, id string) (*tmdbDetail, error) {
	var d tmdbDetail
	err := c.tmdbJSON(ctx, "/"+typ+"/"+id, map[string]any{
		"language":               "zh-CN",
		"append_to_response":     "images,translations,alternative_titles",
		"include_image_language": "zh,en,null",
	}, &d)
	if err != nil {
		return nil, err
	}
	if strconv.FormatInt(d.ID, 10) != id || d.MediaType != "" && d.MediaType != typ {
		return nil, sourceError("tmdb", "identity_mismatch")
	}
	return &d, nil
}

func firstText(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func (d *tmdbDetail) englishTitle() string {
	// Never assume an arbitrary original_title is English.
	for _, usOnly := range []bool{true, false} {
		for _, tr := range d.Translations.Translations {
			if tr.Language == "en" && (!usOnly || tr.Country == "US") {
				if title := firstText(tr.Data.Title, tr.Data.Name); title != "" {
					return title
				}
			}
		}
	}
	for _, rows := range [][]tmdbAlternative{d.AlternativeTitles.Titles, d.AlternativeTitles.Results} {
		for _, alt := range rows {
			if alt.Country == "US" && strings.TrimSpace(alt.Title) != "" {
				return strings.TrimSpace(alt.Title)
			}
		}
	}
	if d.OriginalLanguage == "en" {
		return firstText(d.OriginalTitle, d.OriginalName)
	}
	return ""
}

func imageURL(path, size string) string {
	// TMDB images are single-component file paths, not arbitrary remote URLs.
	if len(path) < 2 || len(path) > 300 || path[0] != '/' || strings.Contains(path, "..") {
		return ""
	}
	for _, ch := range path[1:] {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_' || ch == '.') {
			return ""
		}
	}
	return "https://image.tmdb.org/t/p/" + size + path
}

func (d *tmdbDetail) logoURL() string {
	rank := func(language string) int {
		switch language {
		case "zh":
			return 0
		case "en":
			return 1
		case "":
			return 2
		default:
			return 3
		}
	}
	logos := d.Images.Logos
	sort.SliceStable(logos, func(i, j int) bool {
		if rank(logos[i].Language) != rank(logos[j].Language) {
			return rank(logos[i].Language) < rank(logos[j].Language)
		}
		if logos[i].VoteAverage != logos[j].VoteAverage {
			return logos[i].VoteAverage > logos[j].VoteAverage
		}
		return logos[i].VoteCount > logos[j].VoteCount
	})
	for _, logo := range logos {
		if rank(logo.Language) < 3 {
			if image := imageURL(logo.FilePath, "original"); image != "" {
				return image
			}
		}
	}
	return ""
}

func (d *tmdbDetail) platforms(typ string) []Platform {
	// Networks describe the TV show's originating broadcaster, not regional
	// streaming availability. Production companies are deliberately ignored.
	if typ != "tv" {
		return nil
	}
	out := make([]Platform, 0, len(d.Networks))
	seen := map[int64]bool{}
	for _, n := range d.Networks {
		name := strings.TrimSpace(n.Name)
		if n.ID <= 0 || name == "" || seen[n.ID] {
			continue
		}
		seen[n.ID] = true
		out = append(out, Platform{ID: n.ID, Name: name, LogoURL: imageURL(n.LogoPath, "w500"),
			Region: country(n.OriginCountry), Source: "tmdb-network", Kind: "network"})
	}
	return out
}

type tmdbProvider struct {
	ID       int64  `json:"provider_id"`
	Name     string `json:"provider_name"`
	LogoPath string `json:"logo_path"`
}

type tmdbAvailability struct {
	Link     string         `json:"link"`
	Flatrate []tmdbProvider `json:"flatrate"`
	Free     []tmdbProvider `json:"free"`
	Ads      []tmdbProvider `json:"ads"`
	Rent     []tmdbProvider `json:"rent"`
	Buy      []tmdbProvider `json:"buy"`
}

func (c *Client) watchProviders(ctx context.Context, typ, id string) ([]Platform, error) {
	var d struct {
		ID      int64                       `json:"id"`
		Results map[string]tmdbAvailability `json:"results"`
	}
	if err := c.tmdbJSON(ctx, "/"+typ+"/"+id+"/watch/providers", nil, &d); err != nil {
		return nil, err
	}
	if strconv.FormatInt(d.ID, 10) != id {
		return nil, sourceError("tmdb", "identity_mismatch")
	}
	region, found := d.Results[c.region]
	if !found {
		// Do not silently fall back to a different country's availability.
		return nil, sourceError("tmdb", "region_unavailable")
	}
	groups := []struct {
		kind string
		rows []tmdbProvider
	}{{"flatrate", region.Flatrate}, {"free", region.Free}, {"ads", region.Ads}, {"rent", region.Rent}, {"buy", region.Buy}}
	out := make([]Platform, 0)
	for _, group := range groups {
		seen := map[int64]bool{}
		for _, p := range group.rows {
			name := strings.TrimSpace(p.Name)
			if p.ID <= 0 || name == "" || seen[p.ID] {
				continue
			}
			seen[p.ID] = true
			out = append(out, Platform{ID: p.ID, Name: name, LogoURL: imageURL(p.LogoPath, "w500"), Region: c.region,
				Source: "tmdb-watch-provider", Kind: group.kind, URL: providerURL(region.Link)})
		}
	}
	return out, nil
}

func providerURL(raw string) string {
	if len(raw) > 2048 {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || (u.Host != "www.themoviedb.org" && u.Host != "themoviedb.org") {
		return ""
	}
	return u.String()
}

func validYear(s string) string {
	s = strings.TrimSpace(s)
	if len(s) != 4 {
		return ""
	}
	year, err := strconv.Atoi(s)
	if err != nil || year < 1800 || year > 2199 {
		return ""
	}
	return s
}

func dateYear(s string) string {
	if len(s) < 4 {
		return ""
	}
	return validYear(s[:4])
}
