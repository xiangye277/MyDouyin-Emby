// Package meta reaches the sites a film library borrows its knowledge from:
// TMDB for artwork and episode lists, Douban for the Chinese name and score,
// Trakt for where the viewer is, OpenSubtitles, 伪射手 and Assrt for subtitle
// files, three databases for opening and closing credits, and MoviePilot for
// what is wanted but not yet had. Each is optional and each fails on its own,
// so a server behind a firewall still browses.
package meta

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"douyin/internal/netproxy"
)

// Platform is a place a film plays, or a studio that made it: its name, and
// the file of its own logo as TMDB names it, "" when TMDB holds none.
type Platform struct {
	Name string
	Logo string
}

// Kind tells a film from a series.
type Kind int

const (
	KindMovie Kind = iota + 1
	KindSeries
)

func (k Kind) String() string {
	if k == KindSeries {
		return "series"
	}
	return "movie"
}

// Work is one film or series as the providers name it, with every identifier
// they know it by: that is what lets a library entry found by name be the same
// entry a subtitle site knows by hash.
type Work struct {
	Kind          Kind
	TMDB          int64
	IMDb          string
	Trakt         int64
	Douban        string
	TVDB          int64
	Title         string
	OriginalTitle string
	Year          int
	Overview      string
	Poster        string
	Backdrop      string
	Logo          string
	Rating        float64
	Votes         int
	Genres        []string
	Countries     []string // codes, as TMDB writes them
	Runtime       time.Duration

	// Everything below comes from TMDB's extra blocks, which a detail page
	// draws: the words the film was sold with, who made it, who is in it and
	// what it is filed under.
	Tagline       string
	Status        string
	Homepage      string
	CountryNames  []string
	Languages     []string
	Companies     []string
	Networks      []string
	Keywords      []string
	AlsoKnown     []string
	Certification string
	Directors     []string
	Writers       []string
	Creators      []string
	Cast          []Credit
	Crew          []Credit
	Trailer       string
	Budget        int64
	Revenue       int64
	FirstAir      time.Time
	LastAir       time.Time
	InProduction  bool
	Popularity    float64
	Collection    string
	Recommend     []Work
	// Platforms are the places the film plays and the studios that made it,
	// each with the mark TMDB holds for it — the official logo, when there is
	// one. It is a page's platform row.
	Platforms []Platform
	// Seasons and Episodes are set for a series, from whichever provider
	// counted them.
	Seasons  int
	Episodes int
	// Source names the provider that answered, for the page that says where
	// a picture came from.
	Source string
}

// Client holds the providers' settings. A provider without its key is
// skipped rather than failing: every field is optional.
type Client struct {
	// HTTP is what every provider calls through, nil for a client of its own
	// with a timeout.
	HTTP *http.Client

	TMDBBase string
	TMDBKey  string
	TMDBLang string
	// TMDBHosts overrides the hosts a call may use, the first being tried
	// first. nil is the published host and its twin; a test sets one host so
	// that a refusal is not answered by the real site.
	TMDBHosts       []string
	DoubanOn        bool
	TraktID         string
	TraktSecret     string
	TraktToken      string
	OpenSubKey      string
	OpenSubUser     string
	OpenSubPass     string
	OpenSubLang     string
	ShooterOn       bool
	AssrtToken      string
	MoviePilotBase  string
	MoviePilotToken string

	mu           sync.Mutex
	openSubToken string
	// goodName is the TMDB host that answered last, tried first after that.
	goodName string
	goodAt   time.Time
}

// httpClient is the one every provider uses. Behind it is the system's own
// proxy: these sites are unreachable directly from many networks, where a
// proxy the machine already runs is the only way out, and Go reads neither
// the Windows settings nor macOS's by itself.
func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Transport: metaTransport(), Timeout: 25 * time.Second}
}

// metaTransport is shared by every provider: a transport carries a pool of
// connections, and one built per call would open a new one each time. Its
// dialer takes the system's own answer where that answers, and an encrypted
// resolver's where it does not — see dns.go.
var metaTransport = sync.OnceValue(func() http.RoundTripper {
	tr := netproxy.NewTransport(func(req *http.Request) (*url.URL, error) {
		if u := netproxy.System(req.URL.Scheme); u != nil {
			return u, nil
		}
		return http.ProxyFromEnvironment(req)
	})
	tr.DialContext = netproxy.FallbackDial
	return tr
})

// TMDBEndpoint is where TMDB's API answers: the public host, or a mirror the
// viewer set because the public one is out of reach.
func (c *Client) tmdbBase() string {
	if c != nil && c.TMDBBase != "" {
		return strings.TrimRight(c.TMDBBase, "/")
	}
	return "https://api.themoviedb.org"
}

func (c *Client) tmdbLang() string {
	if c != nil && c.TMDBLang != "" {
		return c.TMDBLang
	}
	return "zh-CN"
}

// ErrNoKey is what a provider without its key answers.
var ErrNoKey = errors.New("meta: this provider has no key")

// ErrNotFound is what a provider answers for an identifier it does not know.
var ErrNotFound = errors.New("meta: not found")

// StatusError is a provider's non-2xx answer: the code, and what it said. A
// caller that retries needs the code — a 401 means "this way of asking is
// wrong", a 503 means "this host is not answering".
type StatusError struct {
	Status  int
	Message string
	URL     string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("meta: %s: %s", redact(e.URL), firstLine(e.Message, http.StatusText(e.Status)))
}

// doJSON sends a request and decodes its answer, with the headers a site
// wants. It keeps the body of a failure for the log: these sites say why.
func doJSON(ctx context.Context, h *http.Client, method, rawURL string, hdr map[string]string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := h.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &StatusError{Status: resp.StatusCode, Message: string(data), URL: rawURL}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("meta: %s: %w", redact(rawURL), err)
	}
	return nil
}

// redact hides the keys these sites take in the query string, so a failure can
// be logged.
func redact(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	for _, k := range []string{"api_key", "apikey", "token", "apiKey"} {
		if q.Get(k) != "" {
			q.Set(k, "***")
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func firstLine(s, fallback string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// atoi reads a number a site may send as a string, as TMDB does with ids in
// some of its images.
func atoi(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n
}

// atof reads a decimal a site may send as a string or a number.
func atof(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	case json.Number:
		f, _ := x.Float64()
		return f
	}
	return 0
}
