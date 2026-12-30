package rexmeta

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"
)

type traktIdentity struct {
	IDs struct {
		TMDB  int64  `json:"tmdb"`
		Trakt int64  `json:"trakt"`
		IMDB  string `json:"imdb"`
	} `json:"ids"`
}

func (c *Client) traktJSON(ctx context.Context, path string, out any) error {
	if c.traktClientID == "" {
		return sourceError("trakt", "not_configured")
	}
	h := http.Header{"Accept": {"application/json"}, "Trakt-Api-Version": {"2"}, "Trakt-Api-Key": {c.traktClientID}}
	return c.getJSON(ctx, "trakt", traktBase+path, h, out)
}

func (c *Client) traktRating(ctx context.Context, typ, id string) (string, error) {
	value, _, err := c.traktRatingIdentity(ctx, typ, id, "")
	return value, err
}

func (c *Client) traktRatingIdentity(ctx context.Context, typ, rawTMDB, rawIMDB string) (string, string, error) {
	id, imdb := canonicalTMDBID(rawTMDB), canonicalIMDBID(rawIMDB)
	if strings.TrimSpace(rawIMDB) != "" && imdb == "" {
		return "", "", sourceError("trakt", "invalid_imdb_id")
	}
	if id == "" && imdb == "" {
		return "", "", sourceError("trakt", "tmdb_id_required")
	}
	if typ != "movie" && typ != "tv" {
		return "", "", sourceError("trakt", "invalid_media_type")
	}
	scoped, collection := "movie", "movies"
	if typ == "tv" {
		scoped, collection = "show", "shows"
	}
	type lookupRow struct {
		Type  string        `json:"type"`
		Movie traktIdentity `json:"movie"`
		Show  traktIdentity `json:"show"`
	}
	lookup := func(external, identity string) (int64, error) {
		var rows []lookupRow
		if err := c.traktJSON(ctx, "/search/"+external+"/"+identity+"?type="+scoped, &rows); err != nil {
			return 0, err
		}
		var match int64
		for _, row := range rows {
			if row.Type != scoped {
				continue
			}
			item := row.Movie
			if scoped == "show" {
				item = row.Show
			}
			if item.IDs.Trakt <= 0 || external == "tmdb" && strconv.FormatInt(item.IDs.TMDB, 10) != id || external == "imdb" && canonicalIMDBID(item.IDs.IMDB) != imdb {
				continue
			}
			// A provided second ID is a constraint, not an excuse to choose a
			// different title when one lookup fails. Explicit conflicts fail closed.
			if id != "" && item.IDs.TMDB > 0 && strconv.FormatInt(item.IDs.TMDB, 10) != id || imdb != "" && item.IDs.IMDB != "" && canonicalIMDBID(item.IDs.IMDB) != imdb {
				return 0, sourceError("trakt", "identity_mismatch")
			}
			if id != "" && item.IDs.TMDB <= 0 || imdb != "" && item.IDs.IMDB == "" {
				continue
			}
			if match != 0 && match != item.IDs.Trakt {
				return 0, sourceError("trakt", "ambiguous_match")
			}
			match = item.IDs.Trakt
		}
		if match == 0 {
			return 0, sourceError("trakt", "no_exact_match")
		}
		return match, nil
	}
	var match int64
	var err error
	provenance := "trakt-tmdb"
	if id != "" {
		match, err = lookup("tmdb", id)
	}
	if imdb != "" && (id == "" || err != nil && err.Error() == "trakt_no_exact_match") {
		match, err = lookup("imdb", imdb)
		provenance = "trakt-imdb"
	}
	if err != nil {
		return "", "", err
	}
	var d struct {
		Rating *float64 `json:"rating"`
		Votes  int64    `json:"votes"`
	}
	if err := c.traktJSON(ctx, "/"+collection+"/"+strconv.FormatInt(match, 10)+"/ratings", &d); err != nil {
		return "", "", err
	}
	if d.Rating == nil || *d.Rating < 0 || *d.Rating > 10 || d.Votes <= 0 {
		return "", "", sourceError("trakt", "rating_unavailable")
	}
	return strconv.FormatFloat(math.Round(*d.Rating*100)/100, 'f', -1, 64), provenance, nil
}
