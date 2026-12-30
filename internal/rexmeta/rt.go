package rexmeta

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

func (c *Client) rtHTML(ctx context.Context, path string) (*html.Node, error) {
	h := http.Header{"Accept": {"text/html,application/xhtml+xml"}, "Accept-Language": {"en-US,en;q=0.9"}}
	body, err := c.get(ctx, "rt", rtBase+path, h)
	if err != nil {
		return nil, err
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, sourceError("rt", "invalid_html")
	}
	return doc, nil
}

func (c *Client) rtRatings(ctx context.Context, typ, slug string, titles []string, year string) (string, string, error) {
	if slug == "" {
		var err error
		slug, err = c.rtSearch(ctx, typ, titles, year)
		if err != nil {
			return "", "", err
		}
	} else if !validSlug(slug) {
		return "", "", sourceError("rt", "invalid_slug")
	}
	prefix := "/m/"
	if typ == "tv" {
		prefix = "/tv/"
	}
	doc, err := c.rtHTML(ctx, prefix+slug)
	if err != nil {
		return "", "", err
	}
	critics, audience := rtScores(doc)
	if critics == "" && audience == "" {
		return "", "", sourceError("rt", "scores_unavailable")
	}
	if critics == "" || audience == "" {
		return critics, audience, sourceError("rt", "partial_scores")
	}
	return critics, audience, nil
}

func validSlug(s string) bool {
	if len(s) == 0 || len(s) > 200 {
		return false
	}
	for _, ch := range s {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

func titleKey(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func (c *Client) rtSearch(ctx context.Context, typ string, titles []string, year string) (string, error) {
	if validYear(year) == "" {
		return "", sourceError("rt", "identity_required")
	}
	queries := make([]string, 0, 3)
	wanted := map[string]bool{}
	for _, title := range titles {
		title = strings.TrimSpace(title)
		key := titleKey(title)
		if key != "" && len(title) <= 500 && !wanted[key] {
			wanted[key] = true
			queries = append(queries, title)
			if len(queries) == 3 {
				break
			}
		}
	}
	if len(queries) == 0 {
		return "", sourceError("rt", "identity_required")
	}
	for _, query := range queries {
		doc, err := c.rtHTML(ctx, "/search?"+url.Values{"search": {query}}.Encode())
		if err != nil {
			return "", err
		}
		matches := rtSearchMatches(doc, typ, wanted, year)
		if len(matches) > 1 {
			return "", sourceError("rt", "ambiguous_match")
		}
		for slug := range matches {
			return slug, nil
		}
	}
	return "", sourceError("rt", "no_exact_match")
}

func rtSearchMatches(doc *html.Node, typ string, titles map[string]bool, year string) map[string]bool {
	matches := map[string]bool{}
	walk(doc, func(row *html.Node) bool {
		if row.Type != html.ElementNode || row.Data != "search-page-media-row" {
			return true
		}
		rowYear := firstText(attr(row, "releaseyear"), attr(row, "release-year"), attr(row, "year"))
		if rowYear == "" && typ == "tv" {
			rowYear = firstText(attr(row, "startyear"), attr(row, "start-year"))
		}
		if validYear(rowYear) != year {
			return false
		}
		walk(row, func(a *html.Node) bool {
			if a.Type != html.ElementNode || a.Data != "a" {
				return true
			}
			if titles[titleKey(nodeText(a))] {
				if slug := rtLinkSlug(attr(a, "href"), typ); slug != "" {
					matches[slug] = true
				}
			}
			return false
		})
		return false
	})
	return matches
}

func rtLinkSlug(raw, typ string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Port() != "" {
		return ""
	}
	if u.IsAbs() && (u.Scheme != "https" || u.Host != "www.rottentomatoes.com") || !u.IsAbs() && u.Host != "" {
		return ""
	}
	prefix := "/m/"
	if typ == "tv" {
		prefix = "/tv/"
	}
	if !strings.HasPrefix(u.Path, prefix) {
		return ""
	}
	slug := strings.TrimSuffix(strings.TrimPrefix(u.Path, prefix), "/")
	if !validSlug(slug) {
		return ""
	}
	return slug
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// Iterative traversal avoids recursion on untrusted HTML nesting.
func walk(root *html.Node, visit func(*html.Node) bool) {
	stack := []*html.Node{root}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if !visit(n) {
			continue
		}
		for child := n.LastChild; child != nil; child = child.PrevSibling {
			stack = append(stack, child)
		}
	}
}

func nodeText(root *html.Node) string {
	var b strings.Builder
	walk(root, func(n *html.Node) bool {
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style") {
			return false
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		return true
	})
	return strings.TrimSpace(b.String())
}

func scoreScope(n *html.Node) bool {
	return n.Type == html.ElementNode && (n.Data == "media-scorecard" || n.Data == "score-board" || n.Data == "score-pairs")
}

func recommendation(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	switch n.Data {
	case "search-page-media-row", "discovery-media-list-item", "tile-dynamic", "media-card", "script", "style", "template":
		return true
	}
	return false
}

func rtScores(doc *html.Node) (string, string) {
	scopes := []*html.Node{}
	walk(doc, func(n *html.Node) bool {
		if recommendation(n) {
			return false
		}
		if scoreScope(n) {
			scopes = append(scopes, n)
			return false
		}
		return true
	})
	if len(scopes) == 0 {
		// Some current pages expose rt-text slots without the older score
		// container. Accept only unique scores, never an arbitrary first hit.
		scopes = append(scopes, doc)
	}
	critics, audience := map[string]bool{}, map[string]bool{}
	for _, scope := range scopes {
		walk(scope, func(n *html.Node) bool {
			if recommendation(n) {
				return false
			}
			if scoreScope(n) {
				if s := percent(attr(n, "tomatometerscore"), false); s != "" {
					critics[s] = true
				}
				if s := percent(attr(n, "audiencescore"), false); s != "" {
					audience[s] = true
				}
			}
			if n.Type != html.ElementNode || n.Data != "rt-text" {
				return true
			}
			s := percent(nodeText(n), true)
			if s == "" {
				return false
			}
			switch attr(n, "slot") {
			case "criticsScore", "critics-score":
				critics[s] = true
			case "audienceScore", "audience-score":
				audience[s] = true
			}
			return false
		})
	}
	return uniqueScore(critics), uniqueScore(audience)
}

func uniqueScore(scores map[string]bool) string {
	if len(scores) == 1 {
		for score := range scores {
			return score
		}
	}
	return ""
}

func percent(raw string, requireSign bool) string {
	s := strings.TrimSpace(raw)
	if requireSign && !strings.HasSuffix(s, "%") {
		return ""
	}
	s = strings.TrimSpace(strings.TrimSuffix(s, "%"))
	if !digits(s) || len(s) > 3 {
		return ""
	}
	n, err := strconv.Atoi(s)
	if err != nil || n > 100 {
		return ""
	}
	return strconv.Itoa(n) + "%"
}

func rtArtwork(score string, audience bool) string {
	n, _ := strconv.Atoi(strings.TrimSuffix(score, "%"))
	if audience {
		if n >= 60 {
			return "upright"
		}
		return "spilled"
	}
	if n >= 60 {
		return "fresh"
	}
	return "rotten"
}
