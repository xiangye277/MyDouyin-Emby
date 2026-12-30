// Package rexmeta reads public movie/TV metadata without a Node gateway.
// It never reads private config files or calls Rex's private metadata API.
package rexmeta

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"
)

// DefaultTraktClientID is the public application ID in the user-supplied
// rex778_modules/05_MakkaPakka-ALL.js, line 18 (DEFAULT_TRAKT_ID).
// It is not an OAuth access token, refresh token, or client secret.
const DefaultTraktClientID = "95b59922670c84040db3632c7aac6f33704f6ffe5cbf3113a056e37cb45cb482"

// ErrTMDBNotConfigured can be detected with errors.Is by runtime hosts, even
// when an embedded module catches the error and returns an empty list.
var ErrTMDBNotConfigured = errors.New("tmdb_not_configured")

type Config struct {
	// TMDBFetch optionally delegates authorized TMDB requests to the host's
	// existing plugin. It takes precedence over TMDBKey/environment and must
	// honor ctx, bound network bodies, and never return credentials. Params
	// are validated, normalized query strings, without authentication fields.
	// Return ErrTMDBNotConfigured (or that exact error code) for a missing key.
	TMDBFetch func(context.Context, string, map[string]any) (any, error)
	// Empty keys fall back to TMDB_API_KEY / TRAKT_CLIENT_ID respectively.
	// Only Trakt has a public default. A TMDB read-access JWT is also accepted.
	TMDBKey       string
	TraktClientID string
	// Region is an ISO 3166-1 alpha-2 watch-provider region. Empty uses
	// MYEMBY_REGION, then CN. Network regions retain their origin_country.
	Region string
	// The client is copied, not modified. Redirects are always rejected.
	HTTPClient *http.Client
	// Timeout bounds Fetch in total, and each standalone TMDBGet including
	// response-body reads. Default 12s, maximum 30s.
	Timeout time.Duration
	// MaxResponseBytes bounds the decoded response body. Default 4 MiB,
	// maximum 8 MiB. Smaller positive values are useful for isolated tests.
	MaxResponseBytes int64
}

type Request struct {
	TMDBID string `json:"tmdbId"`
	// IMDBID is an independently observed title identifier, never a title guess.
	IMDBID        string `json:"imdbId,omitempty"`
	Type          string `json:"type"` // movie or tv; empty means movie
	Title         string `json:"title,omitempty"`
	OriginalTitle string `json:"originalTitle,omitempty"`
	// EnglishTitle is an independently known title, never a translation guess.
	EnglishTitle string `json:"englishTitle,omitempty"`
	Year         string `json:"year,omitempty"` // four digits; required for RT search
	RTSlug       string `json:"rtSlug,omitempty"`
	// Sources selects tmdb, trakt, rottenTomatoes and/or platforms. Nil means
	// all sources; an explicitly empty slice means none. Unselected sources
	// are not requested and do not produce errors. Unknown names are rejected.
	// RT-only refreshes must supply known titles/year or an explicit RTSlug;
	// they never trigger a hidden TMDB lookup.
	Sources []string `json:"sources"`
}

type Platform struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	LogoURL string `json:"logoUrl,omitempty"`
	Region  string `json:"region,omitempty"`
	Source  string `json:"source"` // tmdb-network or tmdb-watch-provider
	Kind    string `json:"kind"`   // network, flatrate, free, ads, rent, buy
	URL     string `json:"url,omitempty"`
}

type Result struct {
	TMDBID        string `json:"tmdbId,omitempty"`
	IMDBID        string `json:"imdbId,omitempty"`
	Type          string `json:"type"`
	Title         string `json:"title,omitempty"`
	OriginalTitle string `json:"originalTitle,omitempty"`
	EnglishTitle  string `json:"englishTitle,omitempty"`
	Year          string `json:"year,omitempty"`
	TitleLogoURL  string `json:"titleLogoUrl,omitempty"`
	Region        string `json:"region"`
	// Missing ratings are absent, never represented by sample values.
	// Keys: tmdb, trakt, rotten-critics, rotten-audience.
	Ratings map[string]string `json:"ratings"`
	// Names of official rating assets, not remote images or certification
	// claims. The host resolves these names to its licensed/bundled assets.
	RatingArtwork map[string]string `json:"ratingArtwork"`
	Platforms     []Platform        `json:"platforms"`
	// Keys: request, tmdb, trakt, rottenTomatoes, platforms. Values are
	// stable redacted codes, never URLs, headers, credentials, or bodies.
	Errors map[string]string `json:"errors"`
	// Provenance identifies the actual successful adapter per source. A public
	// TMDB page supplies ratings/identity, not watch providers or episode dates.
	Provenance map[string]string `json:"provenance,omitempty"`
	// Diagnostics retains stable API/fallback failure codes even when a public
	// page recovers a rating. It never contains URLs, bodies or credentials.
	Diagnostics map[string]string `json:"diagnostics,omitempty"`
	// True only when all title/year fields originate in an identity-verified
	// public response, rather than the request's potentially private library text.
	IdentityVerified bool `json:"identityVerified,omitempty"`
}

// Update is a cumulative snapshot of the selected sources in one fetch, not
// a replacement for the host's cache of unselected sources. Source identifies
// the newly settled source, or request for validation/empty selection. A safe
// RT retry may publish rottenTomatoes twice. Maps and slices are independent
// of other updates and the returned Result; hosts may retain or modify them.
type Update struct {
	Source string `json:"source"`
	Result Result `json:"result"`
	// Complete is true only when all selected sources have settled normally.
	// Cancellation returns a partial Result and never reports completion.
	Complete bool `json:"complete"`
}

// Client is immutable after New and can be used concurrently.
type Client struct {
	tmdbFetch     func(context.Context, string, map[string]any) (any, error)
	tmdbKey       string
	traktClientID string
	region        string
	http          *http.Client
	timeout       time.Duration
	maxBody       int64
}

func New(cfg Config) *Client {
	key := ""
	if cfg.TMDBFetch == nil {
		key = strings.TrimSpace(cfg.TMDBKey)
		if key == "" {
			key = strings.TrimSpace(os.Getenv("TMDB_API_KEY"))
		}
	}
	trakt := strings.TrimSpace(cfg.TraktClientID)
	if trakt == "" {
		trakt = strings.TrimSpace(os.Getenv("TRAKT_CLIENT_ID"))
	}
	if trakt == "" {
		trakt = DefaultTraktClientID
	}
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = strings.TrimSpace(os.Getenv("MYEMBY_REGION"))
	}
	region = country(region)
	if region == "" {
		region = "CN"
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 12 * time.Second
	}
	if timeout > 30*time.Second {
		timeout = 30 * time.Second
	}
	maxBody := cfg.MaxResponseBytes
	if maxBody <= 0 {
		maxBody = 4 << 20
	}
	if maxBody > 8<<20 {
		maxBody = 8 << 20
	}
	hc := *http.DefaultClient
	if cfg.HTTPClient != nil {
		hc = *cfg.HTTPClient
	}
	// Do not send a caller's cookie jar to public metadata providers, and do
	// not forward query/header credentials to any redirect destination.
	hc.Jar = nil
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{tmdbFetch: cfg.TMDBFetch, tmdbKey: key, traktClientID: trakt,
		region: region, http: &hc, timeout: timeout, maxBody: maxBody}
}

func country(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) != 2 || s[0] < 'A' || s[0] > 'Z' || s[1] < 'A' || s[1] > 'Z' {
		return ""
	}
	return s
}

func (c *Client) boundedContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(ctx, c.timeout)
}
