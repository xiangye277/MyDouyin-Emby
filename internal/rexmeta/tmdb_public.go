package rexmeta

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

const publicTMDBBase = "https://www.themoviedb.org"

// PublicTMDB reads only an exact movie/series ID's public HTML metadata. It
// never uses an API key, cookie, hidden endpoint or browser challenge bypass.
// The caller's transport is retained (including its configured proxy), while
// redirects are restricted to at most two same-origin, same-kind/ID slug hops.
// This method does not supply platform availability or episode schedules.
func (c *Client) PublicTMDB(ctx context.Context, typ, rawID string) (Result, error) {
	if c == nil {
		return Result{}, sourceError("tmdb_public", "unavailable")
	}
	if typ != "movie" && typ != "tv" {
		return Result{}, sourceError("tmdb_public", "invalid_media_type")
	}
	id := canonicalTMDBID(rawID)
	if id == "" {
		return Result{}, sourceError("tmdb_public", "id_required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return Result{}, requestError(ctx, "tmdb_public", ctx.Err())
	}
	local := *c
	client := *c.http
	client.Jar = nil
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > 2 || !publicTMDBIdentityURL(req.URL.String(), typ, id) {
			return http.ErrUseLastResponse
		}
		// No authentication ever crosses from the API into this client.
		req.Header.Del("Authorization")
		req.Header.Del("Cookie")
		return nil
	}
	local.http = &client
	local.timeout = min(c.timeout, 4*time.Second)
	local.maxBody = min(c.maxBody, 2<<20)
	data, err := local.get(ctx, "tmdb_public", publicTMDBBase+"/"+typ+"/"+id, http.Header{"Accept": {"text/html"}, "Accept-Language": {"en-US,en;q=0.9"}})
	if err != nil {
		return Result{}, err
	}
	out, err := parsePublicTMDB(data, typ, id, c.region)
	if ctx.Err() != nil {
		return Result{}, requestError(ctx, "tmdb_public", ctx.Err())
	}
	return out, err
}

func canonicalTMDBID(raw string) string {
	id := strings.TrimSpace(raw)
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 || !digits(id) {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

func canonicalIMDBID(raw string) string {
	id := strings.TrimSpace(raw)
	if !strings.HasPrefix(id, "tt") || len(id) < 9 || len(id) > 12 || !digits(id[2:]) {
		return ""
	}
	n, err := strconv.ParseUint(id[2:], 10, 64)
	if err != nil || n == 0 {
		return ""
	}
	return id
}

func publicTMDBIdentityURL(raw, typ, id string) bool {
	if len(raw) > 2048 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "www.themoviedb.org" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || u.Opaque != "" {
		return false
	}
	prefix := "/" + typ + "/" + id
	if u.Path == prefix {
		return true
	}
	if !strings.HasPrefix(u.Path, prefix+"-") {
		return false
	}
	slug := strings.TrimPrefix(u.Path, prefix+"-")
	if slug == "" {
		return false
	}
	for _, ch := range slug {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

func publicJSON(raw []byte) (any, bool) {
	if len(raw) == 0 || len(raw) > 512<<10 {
		return nil, false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	nodes := 0
	var walk func(int) (any, bool)
	walk = func(depth int) (any, bool) {
		nodes++
		if depth > 24 || nodes > 40000 {
			return nil, false
		}
		t, err := d.Token()
		if err != nil {
			return nil, false
		}
		switch v := t.(type) {
		case json.Delim:
			switch v {
			case '{':
				m := map[string]any{}
				for d.More() {
					k, err := d.Token()
					key, ok := k.(string)
					if err != nil || !ok {
						return nil, false
					}
					if _, exists := m[key]; exists {
						return nil, false
					}
					value, ok := walk(depth + 1)
					if !ok {
						return nil, false
					}
					m[key] = value
				}
				end, err := d.Token()
				return m, err == nil && end == json.Delim('}')
			case '[':
				var a []any
				for d.More() {
					value, ok := walk(depth + 1)
					if !ok {
						return nil, false
					}
					a = append(a, value)
				}
				end, err := d.Token()
				return a, err == nil && end == json.Delim(']')
			default:
				return nil, false
			}
		case string, json.Number, bool, nil:
			return v, true
		default:
			return nil, false
		}
	}
	value, ok := walk(0)
	if !ok {
		return nil, false
	}
	_, err := d.Token()
	return value, err == io.EOF
}

func publicNumber(value any) (float64, bool) {
	var raw string
	switch v := value.(type) {
	case json.Number:
		raw = string(v)
	case string:
		raw = v
	default:
		return 0, false
	}
	n, err := strconv.ParseFloat(raw, 64)
	return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
}

func publicYear(value any) string {
	raw, ok := value.(string)
	if !ok {
		return ""
	}
	if len(raw) == 4 {
		return validYear(raw)
	}
	if len(raw) != 10 {
		return ""
	}
	if _, err := time.Parse("2006-01-02", raw); err != nil {
		return ""
	}
	return validYear(raw[:4])
}

func parsePublicTMDB(raw []byte, typ, id, region string) (Result, error) {
	if len(raw) > 2<<20 {
		return Result{}, sourceError("tmdb_public", "response_too_large")
	}
	doc, err := html.Parse(bytes.NewReader(raw))
	if err != nil {
		return Result{}, sourceError("tmdb_public", "invalid_html")
	}
	canonical := ""
	canonicalCount := 0
	var documents []any
	invalid := false
	walk(doc, func(n *html.Node) bool {
		if n.Type != html.ElementNode {
			return true
		}
		if n.Data == "link" && strings.EqualFold(strings.TrimSpace(attr(n, "rel")), "canonical") {
			canonical = attr(n, "href")
			canonicalCount++
		}
		if n.Data == "script" && strings.EqualFold(strings.TrimSpace(attr(n, "type")), "application/ld+json") {
			var b strings.Builder
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == html.TextNode {
					b.WriteString(child.Data)
				}
			}
			value, ok := publicJSON([]byte(b.String()))
			if !ok || len(documents) >= 24 {
				invalid = true
				return false
			}
			documents = append(documents, value)
			return false
		}
		return true
	})
	if invalid {
		return Result{}, sourceError("tmdb_public", "invalid_json")
	}
	if canonicalCount != 1 || !publicTMDBIdentityURL(canonical, typ, id) {
		return Result{}, sourceError("tmdb_public", "identity_mismatch")
	}
	wanted := "Movie"
	if typ == "tv" {
		wanted = "TVSeries"
	}
	var selected map[string]any
	matches := 0
	var inspectJSON func(any)
	inspectJSON = func(value any) {
		switch v := value.(type) {
		case []any:
			for _, item := range v {
				inspectJSON(item)
			}
		case map[string]any:
			if graph, ok := v["@graph"]; ok {
				inspectJSON(graph)
			}
			kind, _ := v["@type"].(string)
			target, _ := v["url"].(string)
			if kind == wanted && target == canonical && publicTMDBIdentityURL(target, typ, id) {
				matches++
				selected = v
			}
		}
	}
	for _, doc := range documents {
		inspectJSON(doc)
	}
	if matches != 1 {
		return Result{}, sourceError("tmdb_public", "identity_mismatch")
	}
	name, _ := selected["name"].(string)
	name = discoveryTitle(name)
	if name == "" {
		return Result{}, sourceError("tmdb_public", "identity_mismatch")
	}
	rating, ok := selected["aggregateRating"].(map[string]any)
	if !ok {
		return Result{}, sourceError("tmdb_public", "rating_unavailable")
	}
	value, validValue := publicNumber(rating["ratingValue"])
	votes, validVotes := publicNumber(rating["ratingCount"])
	best, validBest := publicNumber(rating["bestRating"])
	worst, validWorst := publicNumber(rating["worstRating"])
	if _, exists := rating["worstRating"]; !exists {
		worst, validWorst = 0, true
	}
	if !validValue || !validVotes || !validBest || !validWorst || best != 10 || worst < 0 || worst > 1 || value < worst || value > best || votes <= 0 || votes != math.Trunc(votes) || votes > 1e12 {
		return Result{}, sourceError("tmdb_public", "rating_unavailable")
	}
	// name is a public display title, not proof of its original/English language.
	return Result{TMDBID: id, Type: typ, Title: name, Year: publicYear(selected["datePublished"]), Region: region, IdentityVerified: true,
		Ratings: map[string]string{"tmdb": strconv.FormatFloat(value, 'f', 1, 64)}, RatingArtwork: map[string]string{"tmdb": "rating.tmdb"},
		Platforms: []Platform{}, Errors: map[string]string{}, Provenance: map[string]string{"tmdb": "tmdb-public-page"}, Diagnostics: map[string]string{}}, nil
}

func (c *Client) tmdbRatingEvent(ctx context.Context, typ, id string) metadataEvent {
	e := metadataEvent{source: "tmdb"}
	// A blocked API domain must not spend most of the visible rating budget
	// before trying the independent official public-page path.
	apiCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	e.detail, e.err = c.detail(apiCtx, typ, id)
	cancel()
	if e.err == nil {
		e.provenance = "tmdb-api"
		return e
	}
	e.diagnostics = map[string]string{"tmdb_api": e.err.Error()}
	if ctx.Err() != nil {
		return e
	}
	public, pageErr := c.PublicTMDB(ctx, typ, id)
	if pageErr != nil {
		e.diagnostics["tmdb_public"] = pageErr.Error()
		return e
	}
	e.public = &public
	e.err = nil
	e.provenance = "tmdb-public-page"
	return e
}
