package rexmeta

import (
	"context"
	"strconv"
	"strings"
)

// Fetch aggregates independent public sources. A missing or failed source
// never removes valid data from another source. No placeholder scores or
// platform logos are synthesized. The complete operation is timeout-bounded.
func (c *Client) Fetch(ctx context.Context, req Request) Result {
	return c.FetchIncremental(ctx, req, nil)
}

// FetchIncremental publishes each source as soon as its result is available,
// without waiting for another source. Updates are cumulative independent
// snapshots of this request's selected sources; callers merge them with their
// own cached, unselected sources. Callbacks run serially on the calling
// goroutine and must return promptly. There are no callbacks after return.
// Cancellation returns acquired data with redacted errors for pending sources;
// cancellation updates are partial (Complete=false), never a complete fetch.
func (c *Client) FetchIncremental(ctx context.Context, req Request, publish func(Update)) Result {
	ctx, cancel := c.boundedContext(ctx)
	defer cancel()
	typ := strings.ToLower(strings.TrimSpace(req.Type))
	if typ == "" {
		typ = "movie"
	}
	out := Result{Type: typ, Title: strings.TrimSpace(req.Title), OriginalTitle: strings.TrimSpace(req.OriginalTitle),
		EnglishTitle: strings.TrimSpace(req.EnglishTitle), Year: validYear(req.Year), Region: c.region,
		Ratings: map[string]string{}, RatingArtwork: map[string]string{},
		Platforms: []Platform{}, Errors: map[string]string{}, Provenance: map[string]string{}, Diagnostics: map[string]string{}, IMDBID: canonicalIMDBID(req.IMDBID)}
	emit := func(source string, complete bool) {
		if publish != nil {
			publish(Update{Source: source, Result: cloneResult(out), Complete: complete && ctx.Err() == nil})
		}
	}
	if typ != "movie" && typ != "tv" {
		out.Errors["request"] = "invalid_media_type"
		emit("request", true)
		return out
	}
	id := strings.TrimSpace(req.TMDBID)
	if n, err := strconv.ParseInt(id, 10, 64); err == nil && n > 0 && digits(id) {
		id = strconv.FormatInt(n, 10)
		out.TMDBID = id
	} else {
		id = ""
	}
	sources := req.Sources
	if sources == nil {
		sources = []string{"tmdb", "trakt", "rottenTomatoes", "platforms"}
	}
	pending := make(map[string]bool, len(sources))
	for _, source := range sources {
		switch source {
		case "tmdb", "trakt", "rottenTomatoes", "platforms":
			pending[source] = true
		default:
			out.Errors["request"] = "invalid_sources"
			emit("request", true)
			return out
		}
	}
	if len(pending) == 0 {
		emit("request", true)
		return out
	}
	// One event per selected source plus at most one RT retry. Workers can
	// finish safely after cancellation without blocking on an absent receiver.
	events := make(chan metadataEvent, len(pending)+1)
	rtSelected := pending["rottenTomatoes"]
	tmdbSettled, tmdbVerified := !pending["tmdb"], false
	rtStarted, rtWaiting, rtRetried := false, false, false
	rtSlug := strings.TrimSpace(req.RTSlug)
	initialTitles := []string{out.EnglishTitle, out.OriginalTitle, out.Title}
	initialYear := out.Year
	startRT := func(titles []string, year string) {
		rtStarted, rtWaiting = true, false
		go func() {
			critics, audience, err := c.rtRatings(ctx, typ, rtSlug, titles, year)
			events <- metadataEvent{source: "rottenTomatoes", critics: critics, audience: audience, err: err}
		}()
	}
	// Retry only an exact no-match using genuinely new verified identity.
	// Ambiguity, bad markup and network failures never relax the matcher.
	retryRT := func() bool {
		if !tmdbVerified || rtRetried || rtSlug != "" || ctx.Err() != nil || out.Year == "" {
			return false
		}
		titles := []string{out.EnglishTitle, out.OriginalTitle, out.Title}
		newIdentity := out.Year != initialYear
		for _, title := range titles {
			key := titleKey(title)
			known := key == ""
			for _, initial := range initialTitles {
				known = known || key == titleKey(initial)
			}
			newIdentity = newIdentity || !known
		}
		if !newIdentity {
			return false
		}
		rtRetried = true
		startRT(titles, out.Year)
		return true
	}
	if ctx.Err() == nil {
		for _, source := range []string{"tmdb", "platforms", "trakt"} {
			if !pending[source] {
				continue
			}
			if id == "" && (source != "trakt" || strings.TrimSpace(req.IMDBID) == "") {
				err := sourceError("tmdb", "id_required")
				if source == "trakt" {
					err = sourceError("trakt", "tmdb_id_required")
				}
				events <- metadataEvent{source: source, err: err}
				continue
			}
			go func(source string) {
				e := metadataEvent{source: source}
				switch source {
				case "tmdb":
					e = c.tmdbRatingEvent(ctx, typ, id)
				case "platforms":
					e.platforms, e.err = c.watchProviders(ctx, typ, id)
				case "trakt":
					e.value, e.provenance, e.err = c.traktRatingIdentity(ctx, typ, id, req.IMDBID)
				}
				events <- e
			}(source)
		}
		// Known RT identity starts immediately. RT-only refreshes never fetch
		// an unselected source to fill missing identity information.
		if rtSelected && (rtSlug != "" || initialYear != "" && firstText(initialTitles...) != "" || tmdbSettled) {
			startRT(initialTitles, initialYear)
		}
	}
	var networks, providers []Platform
	apply := func(e metadataEvent) {
		for key, code := range e.diagnostics {
			out.Diagnostics[key] = code
		}
		if e.err != nil {
			out.Errors[e.source] = e.err.Error()
		} else {
			delete(out.Errors, e.source)
		}
		delete(pending, e.source)
		switch e.source {
		case "tmdb":
			tmdbSettled, tmdbVerified = true, e.err == nil
			if tmdbVerified && e.public != nil {
				public := e.public
				out.Title, out.OriginalTitle, out.EnglishTitle, out.Year = public.Title, public.OriginalTitle, public.EnglishTitle, public.Year
				out.TitleLogoURL = ""
				out.IdentityVerified = public.IdentityVerified
				out.Ratings["tmdb"], out.RatingArtwork["tmdb"] = public.Ratings["tmdb"], public.RatingArtwork["tmdb"]
				out.Provenance["tmdb"] = e.provenance
			} else if tmdbVerified {
				d := e.detail
				out.Title = discoveryTitle(firstText(d.Title, d.Name))
				out.OriginalTitle = discoveryTitle(firstText(d.OriginalTitle, d.OriginalName))
				out.EnglishTitle = discoveryTitle(d.englishTitle())
				out.Year = dateYear(firstText(d.ReleaseDate, d.FirstAirDate))
				out.IdentityVerified = true
				out.Provenance["tmdb"] = e.provenance
				out.TitleLogoURL = d.logoURL()
				networks = d.platforms(typ)
				if rating := d.VoteAverage; rating != nil && *rating >= 0 && *rating <= 10 && d.VoteCount > 0 {
					out.Ratings["tmdb"] = strconv.FormatFloat(*rating, 'f', 1, 64)
					out.RatingArtwork["tmdb"] = "rating.tmdb"
				} else {
					out.Errors["tmdb"] = "tmdb_rating_unavailable"
				}
			}
			if rtSelected && ctx.Err() == nil {
				if !rtStarted {
					// This first attempt already uses enriched identity; it must
					// not be repeated with the same information after a miss.
					rtRetried = true
					startRT([]string{out.EnglishTitle, out.OriginalTitle, out.Title}, out.Year)
				} else if rtWaiting && !retryRT() {
					rtWaiting = false
					delete(pending, "rottenTomatoes")
				}
			}
		case "platforms":
			if e.err == nil {
				providers = e.platforms
				out.Provenance["platforms"] = "tmdb-api"
			}
		case "trakt":
			if e.err == nil && e.value != "" {
				out.Ratings["trakt"] = e.value
				out.RatingArtwork["trakt"] = "trakt"
				out.Provenance["trakt"] = e.provenance
			}
		case "rottenTomatoes":
			if e.critics != "" || e.audience != "" {
				out.Provenance["rottenTomatoes"] = "rottentomatoes"
			}
			if e.critics != "" {
				out.Ratings["rotten-critics"] = e.critics
				out.RatingArtwork["rotten-critics"] = rtArtwork(e.critics, false)
			}
			if e.audience != "" {
				out.Ratings["rotten-audience"] = e.audience
				out.RatingArtwork["rotten-audience"] = rtArtwork(e.audience, true)
			}
			if e.err != nil && e.err.Error() == "rt_no_exact_match" && !rtRetried && rtSlug == "" && ctx.Err() == nil {
				if !tmdbSettled {
					rtWaiting = true
					pending[e.source] = true
				} else if retryRT() {
					pending[e.source] = true
				}
			}
		}
		// Keep the existing stable network-before-watch-provider order even
		// when watch providers arrive before TMDB details.
		out.Platforms = append(append([]Platform{}, networks...), providers...)
		emit(e.source, len(pending) == 0)
	}
	for len(pending) != 0 {
		if ctx.Err() == nil {
			select {
			case e := <-events:
				apply(e)
				continue
			case <-ctx.Done():
			}
		}
		// Preserve results already delivered before the deadline. Never wait
		// for a late delegate/transport and never start new work after cancel.
		for {
			select {
			case e := <-events:
				apply(e)
			default:
				for _, source := range []string{"tmdb", "trakt", "rottenTomatoes", "platforms"} {
					if !pending[source] {
						continue
					}
					if out.Errors[source] == "" {
						prefix := source
						if source == "rottenTomatoes" {
							prefix = "rt"
						} else if source == "platforms" {
							prefix = "tmdb"
						}
						out.Errors[source] = requestError(ctx, prefix, ctx.Err()).Error()
					}
					emit(source, false)
				}
				return out
			}
		}
	}
	return out
}

type metadataEvent struct {
	source            string
	detail            *tmdbDetail
	platforms         []Platform
	value             string
	critics, audience string
	err               error
	public            *Result
	provenance        string
	diagnostics       map[string]string
}

func cloneResult(in Result) Result {
	out := in
	out.Ratings = cloneStrings(in.Ratings)
	out.RatingArtwork = cloneStrings(in.RatingArtwork)
	out.Errors = cloneStrings(in.Errors)
	out.Provenance = cloneStrings(in.Provenance)
	out.Diagnostics = cloneStrings(in.Diagnostics)
	out.Platforms = append([]Platform{}, in.Platforms...)
	return out
}

func cloneStrings(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func digits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
