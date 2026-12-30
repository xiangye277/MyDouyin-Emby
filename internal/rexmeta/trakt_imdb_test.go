package rexmeta

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTraktIMDBExactIdentityAndConflicts(t *testing.T) {
	for _, tc := range []struct{ name, tmdb, imdb, tmdbRows, imdbRows, wantCode, wantProvenance string }{
		{"IMDb only", "", "tt1234567", "", `[{"type":"movie","movie":{"ids":{"trakt":77,"imdb":"tt1234567","tmdb":42}}}]`, "", "trakt-imdb"},
		{"both agree", "42", "tt1234567", `[{"type":"movie","movie":{"ids":{"trakt":77,"imdb":"tt1234567","tmdb":42}}}]`, "", "", "trakt-tmdb"},
		{"TMDB miss IMDb exact", "42", "tt1234567", `[]`, `[{"type":"movie","movie":{"ids":{"trakt":77,"imdb":"tt1234567","tmdb":42}}}]`, "", "trakt-imdb"},
		{"TMDB lookup missing IMDb", "42", "tt1234567", `[{"type":"movie","movie":{"ids":{"trakt":77,"tmdb":42}}}]`, `[{"type":"movie","movie":{"ids":{"trakt":77,"imdb":"tt1234567","tmdb":42}}}]`, "", "trakt-imdb"},
		{"IMDb conflict", "42", "tt1234567", `[{"type":"movie","movie":{"ids":{"trakt":77,"imdb":"tt7654321","tmdb":42}}}]`, "", "trakt_identity_mismatch", ""},
		{"TMDB conflict", "42", "tt1234567", `[]`, `[{"type":"movie","movie":{"ids":{"trakt":77,"imdb":"tt1234567","tmdb":99}}}]`, "trakt_identity_mismatch", ""},
		{"missing cross ID", "42", "tt1234567", `[]`, `[{"type":"movie","movie":{"ids":{"trakt":77,"imdb":"tt1234567"}}}]`, "trakt_no_exact_match", ""},
		{"ambiguous IMDb", "", "tt1234567", "", `[{"type":"movie","movie":{"ids":{"trakt":77,"imdb":"tt1234567"}}},{"type":"movie","movie":{"ids":{"trakt":78,"imdb":"tt1234567"}}}]`, "trakt_ambiguous_match", ""},
		{"wrong type", "", "tt1234567", "", `[{"type":"show","show":{"ids":{"trakt":77,"imdb":"tt1234567"}}}]`, "trakt_no_exact_match", ""},
		{"invalid IMDb", "42", "https://private.invalid/secret", "", "", "trakt_invalid_imdb_id", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			noEnv(t)
			var ratings atomic.Int32
			hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("type") != "movie" && strings.HasPrefix(r.URL.Path, "/search/") {
					t.Error("wrong media kind")
				}
				switch r.URL.Path {
				case "/search/tmdb/42":
					if tc.tmdbRows == "" {
						t.Error("unexpected TMDB lookup")
					}
					io.WriteString(w, tc.tmdbRows)
				case "/search/imdb/tt1234567":
					if tc.imdbRows == "" {
						t.Error("unexpected IMDb fallback after conflict")
					}
					io.WriteString(w, tc.imdbRows)
				case "/movies/77/ratings":
					ratings.Add(1)
					io.WriteString(w, `{"rating":7.56,"votes":50}`)
				default:
					t.Error("unverified Trakt identity requested")
				}
			})
			value, source, err := New(Config{HTTPClient: hc}).traktRatingIdentity(context.Background(), "movie", tc.tmdb, tc.imdb)
			if tc.wantCode != "" {
				if err == nil || err.Error() != tc.wantCode || value != "" || ratings.Load() != 0 {
					t.Fatalf("unsafe match: %s %s %v", value, source, err)
				}
			} else if err != nil || value != "7.56" || source != tc.wantProvenance || ratings.Load() != 1 {
				t.Fatalf("exact identity: %s %s %v", value, source, err)
			}
		})
	}
}

func TestFetchIMDBOnlyTraktDoesNotRequireTMDB(t *testing.T) {
	noEnv(t)
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "api.trakt.tv" {
			t.Error("IMDb-only selected Trakt requested other source")
		}
		switch r.URL.Path {
		case "/search/imdb/tt1234567":
			io.WriteString(w, `[{"type":"show","show":{"ids":{"trakt":77,"imdb":"tt1234567"}}}]`)
		case "/shows/77/ratings":
			io.WriteString(w, `{"rating":8.25,"votes":100}`)
		default:
			t.Error("unexpected IMDb-only request")
		}
	})
	out := New(Config{HTTPClient: hc}).Fetch(context.Background(), Request{IMDBID: "tt1234567", Type: "tv", Sources: []string{"trakt"}})
	if out.Ratings["trakt"] != "8.25" || out.IMDBID != "tt1234567" || out.TMDBID != "" || out.Provenance["trakt"] != "trakt-imdb" || len(out.Errors) != 0 {
		t.Fatalf("IMDb-only aggregation: %#v", out)
	}
}
