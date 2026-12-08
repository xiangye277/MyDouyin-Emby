package meta

// TMDB's entry for a film holds far more than a name and a poster: the tagline
// it was sold with, the certificate it was given, who wrote and directed it,
// who is in it and as whom, what it cost and what it took, where it aired and
// what it resembles. A detail page draws all of it, so one call reads it whole.

import (
	"strings"
	"time"
)

// Credit is one person on a film: a cast member with the part they played, or
// a crew member with the job they did.
type Credit struct {
	Name  string
	Role  string
	Photo string
}

// tmdbOrgLogoSize is the size a platform's own logo is asked for: big enough to
// draw 20–28 px tall on a high-density window, small enough to fetch fast.
const tmdbOrgLogoSize = "w300"

// tmdbOrg is a studio, a network or a broadcaster as TMDB names it: with its
// own logo, which is the official mark a page draws instead of setting the
// name in a font we picked.
type tmdbOrg struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Logo  string `json:"logo_path"`
	Place string `json:"origin_country"`
}

// tmdbKeyword is one of the words TMDB files a film under.
type tmdbKeyword struct {
	Name string `json:"name"`
}

// tmdbAltTitle is a name a film was released under somewhere else.
type tmdbAltTitle struct {
	Code  string `json:"iso_3166_1"`
	Title string `json:"title"`
}

// tmdbVideo is one trailer or teaser a film was given.
type tmdbVideo struct {
	Key      string `json:"key"`
	Site     string `json:"site"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Official bool   `json:"official"`
}

// ratingCode is a certificate and the country that gave it.
type ratingCode struct {
	Code  string
	Value string
}

// tmdbRec is one film TMDB suggests after another.
type tmdbRec struct {
	ID     int64   `json:"id"`
	Title  string  `json:"title"`
	Name   string  `json:"name"`
	Poster string  `json:"poster_path"`
	Back   string  `json:"backdrop_path"`
	Date   string  `json:"release_date"`
	Air    string  `json:"first_air_date"`
	Vote   float64 `json:"vote_average"`
	Media  string  `json:"media_type"`
}

// tmdbExtras is what append_to_response adds to an entry. The film and the
// series answer with the same words for most of it, and differ in three: a
// film rates itself through release_dates and files keywords under .keywords,
// a series through content_ratings and under .results. Both are read.
type tmdbExtras struct {
	Tagline      string  `json:"tagline"`
	Status       string  `json:"status"`
	Homepage     string  `json:"homepage"`
	Budget       int64   `json:"budget"`
	Revenue      int64   `json:"revenue"`
	Popularity   float64 `json:"popularity"`
	InProduction bool    `json:"in_production"`
	LastAir      string  `json:"last_air_date"`

	Belongs *struct {
		Name string `json:"name"`
	} `json:"belongs_to_collection"`

	Companies []tmdbOrg `json:"production_companies"`

	Languages []struct {
		Code    string `json:"iso_639_1"`
		English string `json:"english_name"`
		Name    string `json:"name"`
	} `json:"spoken_languages"`

	Networks []tmdbOrg `json:"networks"`

	CreatedBy []struct {
		Name  string `json:"name"`
		Photo string `json:"profile_path"`
	} `json:"created_by"`

	Credits struct {
		Cast []struct {
			Name      string `json:"name"`
			Character string `json:"character"`
			Photo     string `json:"profile_path"`
			Order     int    `json:"order"`
		} `json:"cast"`
		Crew []struct {
			Name       string `json:"name"`
			Job        string `json:"job"`
			Department string `json:"department"`
			Photo      string `json:"profile_path"`
		} `json:"crew"`
	} `json:"credits"`

	Videos struct {
		Results []tmdbVideo `json:"results"`
	} `json:"videos"`

	ReleaseDates struct {
		Results []struct {
			Code  string `json:"iso_3166_1"`
			Dates []struct {
				Cert string `json:"certification"`
				Type int    `json:"type"`
			} `json:"release_dates"`
		} `json:"results"`
	} `json:"release_dates"`

	ContentRatings struct {
		Results []struct {
			Code   string `json:"iso_3166_1"`
			Rating string `json:"rating"`
		} `json:"results"`
	} `json:"content_ratings"`

	Keywords struct {
		Keywords []tmdbKeyword `json:"keywords"`
		Results  []tmdbKeyword `json:"results"`
	} `json:"keywords"`

	AlternativeTitles struct {
		Titles  []tmdbAltTitle `json:"titles"`
		Results []tmdbAltTitle `json:"results"`
	} `json:"alternative_titles"`

	Recommendations struct {
		Results []tmdbRec `json:"results"`
	} `json:"recommendations"`
}

// tmdbApplyExtras folds the extra blocks into the work a page draws.
func tmdbApplyExtras(d *tmdbDetails, w *Work, kind Kind) {
	if d == nil || w == nil {
		return
	}
	x := &d.tmdbExtras
	w.Tagline = strings.TrimSpace(x.Tagline)
	w.Status = strings.TrimSpace(x.Status)
	w.Homepage = strings.TrimSpace(x.Homepage)
	w.Popularity = x.Popularity
	w.InProduction = x.InProduction
	w.Budget, w.Revenue = x.Budget, x.Revenue
	if x.Belongs != nil {
		w.Collection = strings.TrimSpace(x.Belongs.Name)
	}

	// production_countries is read by tmdbDetails itself, which is the
	// shallower field of the two that name it.
	for _, c := range d.Countries {
		w.CountryNames = appendUnique(w.CountryNames, strings.TrimSpace(c.Name))
	}
	for _, l := range x.Languages {
		name := firstNonEmpty(strings.TrimSpace(l.English), strings.TrimSpace(l.Name))
		w.Languages = appendUnique(w.Languages, name)
	}
	// A network is where a film plays; a studio is who made it. The row of
	// marks shows the first before the second, so the networks are read
	// first and the studios follow.
	for _, n := range x.Networks {
		name := strings.TrimSpace(n.Name)
		w.Networks = appendUnique(w.Networks, name)
		w.Platforms = appendPlatform(w.Platforms, name, ImageURL(n.Logo, tmdbOrgLogoSize))
	}

	for _, c := range x.Companies {
		name := strings.TrimSpace(c.Name)
		w.Companies = appendUnique(w.Companies, name)
		w.Platforms = appendPlatform(w.Platforms, name, ImageURL(c.Logo, tmdbOrgLogoSize))
	}
	for _, c := range x.CreatedBy {
		if name := strings.TrimSpace(c.Name); name != "" {
			w.Creators = appendUnique(w.Creators, name)
			w.Crew = appendCredit(w.Crew, Credit{Name: name, Role: "Creator", Photo: ImageURL(c.Photo, "w185")})
		}
	}

	// The cast, in billing order, with the part each one played. TMDB names
	// them in the viewer's language where it has a translation, which is what
	// a Chinese page needs.
	for i, p := range x.Credits.Cast {
		if i >= 20 {
			break
		}
		name := strings.TrimSpace(p.Name)
		if name == "" {
			continue
		}
		w.Cast = append(w.Cast, Credit{Name: name, Role: cleanCharacter(p.Character), Photo: ImageURL(p.Photo, "w185")})
	}
	for _, p := range x.Credits.Crew {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			continue
		}
		switch strings.ToLower(p.Job) {
		case "director":
			w.Directors = appendUnique(w.Directors, name)
			w.Crew = appendCredit(w.Crew, Credit{Name: name, Role: "Director", Photo: ImageURL(p.Photo, "w185")})
		case "writer", "screenplay", "story", "screenstory", "original story":
			w.Writers = appendUnique(w.Writers, name)
			w.Crew = appendCredit(w.Crew, Credit{Name: name, Role: "Writer", Photo: ImageURL(p.Photo, "w185")})
		case "composer":
			w.Crew = appendCredit(w.Crew, Credit{Name: name, Role: "Music", Photo: ImageURL(p.Photo, "w185")})
		case "director of photography":
			w.Crew = appendCredit(w.Crew, Credit{Name: name, Role: "Camera", Photo: ImageURL(p.Photo, "w185")})
		}
	}

	// A film rates itself by certificate, a series by content rating; the
	// viewer's own countries answer first, then the ones a Chinese viewer
	// reads, then anything at all.
	var rated []ratingCode
	if kind == KindSeries {
		for _, r := range x.ContentRatings.Results {
			rated = append(rated, ratingCode{r.Code, strings.TrimSpace(r.Rating)})
		}
	} else {
		for _, c := range x.ReleaseDates.Results {
			for _, d := range c.Dates {
				rated = append(rated, ratingCode{c.Code, strings.TrimSpace(d.Cert)})
			}
		}
	}
	w.Certification = pickRating(rated)

	// Keywords: what the film is about, in TMDB's own words.
	words := x.Keywords.Keywords
	if len(words) == 0 {
		words = x.Keywords.Results
	}
	for i, k := range words {
		if i >= 12 {
			break
		}
		w.Keywords = appendUnique(w.Keywords, strings.TrimSpace(k.Name))
	}

	// The names it was released under elsewhere, kept only where they say
	// something the title does not.
	alts := x.AlternativeTitles.Titles
	if len(alts) == 0 {
		alts = x.AlternativeTitles.Results
	}
	for _, a := range alts {
		if len(w.AlsoKnown) >= 4 {
			break
		}
		t := strings.TrimSpace(a.Title)
		if t == "" || strings.EqualFold(t, w.Title) {
			continue
		}
		w.AlsoKnown = appendUnique(w.AlsoKnown, t)
	}

	w.Trailer = tmdbTrailer(x.Videos.Results)

	for i, r := range x.Recommendations.Results {
		if i >= 12 {
			break
		}
		title := firstNonEmpty(strings.TrimSpace(r.Title), strings.TrimSpace(r.Name))
		if title == "" || r.Poster == "" {
			continue
		}
		w.Recommend = append(w.Recommend, Work{
			Kind: kind, TMDB: r.ID, Title: title,
			Year:   yearOf(firstNonEmpty(r.Date, r.Air)),
			Rating: r.Vote,
			Poster: ImageURL(r.Poster, "w342"),
			Source: "tmdb",
		})
	}

	if t, err := time.Parse("2006-01-02", strings.TrimSpace(x.LastAir)); err == nil {
		w.LastAir = t
	}
}

// appendPlatform keeps a studio's official mark, once per name. Networks come
// before studios, so a page shows where the film plays before who made it.
func appendPlatform(list []Platform, name, logo string) []Platform {
	for _, p := range list {
		if strings.EqualFold(p.Name, name) {
			if p.Logo == "" && logo != "" {
				p.Logo = logo
			}
			return list
		}
	}
	return append(list, Platform{Name: name, Logo: logo})
}

// appendUnique adds s to list when it says something new.
func appendUnique(list []string, s string) []string {
	if strings.TrimSpace(s) == "" {
		return list
	}
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return list
		}
	}
	return append(list, s)
}

// appendCredit adds a person once, whatever their job.
func appendCredit(list []Credit, c Credit) []Credit {
	for _, v := range list {
		if strings.EqualFold(v.Name, c.Name) {
			return list
		}
	}
	return append(list, c)
}

// cleanCharacter drops the voice-actor tail TMDB adds to an animated part.
func cleanCharacter(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "(voice)")
	s = strings.TrimSuffix(s, "(Voice)")
	return strings.TrimSpace(s)
}

// pickRating chooses the certificate to show: this viewer's own countries
// first, then the ones a Chinese viewer reads, then anything that has one.
func pickRating(list []ratingCode) string {
	for _, want := range []string{"CN", "HK", "TW", "SG", "US", "GB"} {
		for _, r := range list {
			if r.Code == want && r.Value != "" {
				return r.Value
			}
		}
	}
	for _, r := range list {
		if r.Value != "" {
			return r.Value
		}
	}
	return ""
}

// tmdbTrailer picks the one video that plays: an official trailer on YouTube
// first, then any trailer, then a teaser.
func tmdbTrailer(list []tmdbVideo) string {
	best, bestScore := "", 0
	for _, v := range list {
		if !strings.EqualFold(v.Site, "YouTube") || v.Key == "" {
			continue
		}
		score := 0
		switch strings.ToLower(v.Type) {
		case "trailer":
			score = 5
		case "teaser":
			score = 2
		default:
			continue
		}
		if v.Official {
			score += 3
		}
		if score > bestScore {
			best, bestScore = v.Key, score
		}
	}
	if best == "" {
		return ""
	}
	return "https://www.youtube.com/watch?v=" + best
}
