package rexmeta

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

const beijingCinemaURL = "https://movie.douban.com/cinema/nowplaying/beijing/"

// This is a named Beijing cinema sample, not a nationwide release list. It
// never loads subject details, derives TMDB/IMDb identities from titles, or
// downloads images. The host may match its native Douban ID against an already
// authorized Emby item's ProviderIds.Douban, with no title-based substitution.
func (c *Client) homeCinemaBeijing(ctx context.Context, req homeRequest) (HomeFeed, error) {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return HomeFeed{}, sourceError("douban_cinema", "invalid_timezone")
	}
	out := HomeFeed{Section: "now-playing", Source: "douban", Title: "正在热映 · 北京院线", Semantics: "beijing-now-playing", Region: "CN-BJ", Timezone: "Asia/Shanghai", AsOfDate: req.Now.In(location).Format("2006-01-02"), FetchedAt: req.Now.UTC(), Items: []HomeFeedItem{}, Diagnostics: map[string]string{}}
	local := *c
	local.maxBody = min(c.maxBody, 1<<20)
	body, err := local.get(ctx, "douban_cinema", beijingCinemaURL, http.Header{"Accept": {"text/html"}, "Accept-Language": {"zh-CN,zh;q=0.9"}})
	if err != nil {
		out.Diagnostics["douban_cinema"] = err.Error()
		return out, err
	}
	items, err := parseBeijingCinema(body)
	if err != nil {
		out.Diagnostics["douban_cinema"] = err.Error()
		return out, err
	}
	if ctx.Err() != nil {
		return out, requestError(ctx, "douban_cinema", ctx.Err())
	}
	out.Items = items
	return out, nil
}

func cinemaAttribute(node *html.Node, name string) (string, bool) {
	value := ""
	count := 0
	for _, attribute := range node.Attr {
		if attribute.Key == name {
			value = attribute.Val
			count++
		}
	}
	return value, count == 1
}

func cinemaSubjectID(raw string) string {
	if raw == "" || len(raw) > 19 || !digits(raw) {
		return ""
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 || strconv.FormatInt(n, 10) != raw {
		return ""
	}
	return raw
}

func cinemaTitleText(raw string) string { return strings.Join(strings.Fields(raw), " ") }

func cinemaSubjectLink(node *html.Node, id string) bool {
	found := false
	walk(node, func(n *html.Node) bool {
		if n.Type != html.ElementNode || n.Data != "a" {
			return true
		}
		raw, unique := cinemaAttribute(n, "href")
		if !unique {
			return false
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Host != "movie.douban.com" || u.User != nil || u.Port() != "" || u.Fragment != "" || u.RawPath != "" || u.ForceQuery || u.Path != "/subject/"+id+"/" {
			return false
		}
		query, err := url.ParseQuery(u.RawQuery)
		if err != nil || len(query) > 1 {
			return false
		}
		for key, values := range query {
			if key != "from" || len(values) != 1 || values[0] != "playing_poster" {
				return false
			}
		}
		found = true
		return false
	})
	return found
}

// html.Tokenizer itself drops repeated attribute names in newer x/net builds.
// Scan one raw start tag, respecting quotes, only to reject repeated identity
// attributes. The HTML parser still handles all actual content decoding.
func cinemaUniqueRawAttributes(raw []byte) bool {
	space := func(ch byte) bool { return ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '\f' }
	i := 1
	for i < len(raw) && !space(raw[i]) && raw[i] != '>' && raw[i] != '/' {
		i++
	}
	seen := map[string]bool{}
	for i < len(raw) {
		for i < len(raw) && (space(raw[i]) || raw[i] == '/') {
			i++
		}
		if i == len(raw) || raw[i] == '>' {
			break
		}
		start := i
		for i < len(raw) && !space(raw[i]) && raw[i] != '=' && raw[i] != '>' && raw[i] != '/' {
			i++
		}
		if start == i {
			return false
		}
		name := strings.ToLower(string(raw[start:i]))
		switch name {
		case "id", "data-subject", "data-title", "data-category", "data-showed", "href":
			if seen[name] {
				return false
			}
			seen[name] = true
		}
		for i < len(raw) && space(raw[i]) {
			i++
		}
		if i < len(raw) && raw[i] == '=' {
			i++
			for i < len(raw) && space(raw[i]) {
				i++
			}
			if i < len(raw) && (raw[i] == '\'' || raw[i] == '"') {
				quote := raw[i]
				i++
				for i < len(raw) && raw[i] != quote {
					i++
				}
				if i < len(raw) {
					i++
				}
			} else {
				for i < len(raw) && !space(raw[i]) && raw[i] != '>' {
					i++
				}
			}
		}
	}
	return true
}

func parseBeijingCinema(raw []byte) ([]HomeFeedItem, error) {
	if len(raw) > 1<<20 {
		return nil, sourceError("douban_cinema", "response_too_large")
	}
	// The HTML tree builder may discard duplicate attributes. Inspect tokens
	// first so a second subject/city/link identity cannot be silently hidden.
	tokens := html.NewTokenizer(bytes.NewReader(raw))
	for {
		kind := tokens.Next()
		if kind == html.ErrorToken {
			if tokens.Err() != io.EOF {
				return nil, sourceError("douban_cinema", "invalid_html")
			}
			break
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		if !cinemaUniqueRawAttributes(tokens.Raw()) {
			return nil, sourceError("douban_cinema", "invalid_response")
		}
	}
	doc, err := html.Parse(bytes.NewReader(raw))
	if err != nil {
		return nil, sourceError("douban_cinema", "invalid_html")
	}
	var section *html.Node
	sectionCount, titleCount := 0, 0
	cityTitle, cityHeading := false, false
	walk(doc, func(n *html.Node) bool {
		if n.Type != html.ElementNode {
			return true
		}
		if n.Data == "title" {
			titleCount++
			cityTitle = cinemaTitleText(nodeText(n)) == "北京 - 在线购票&影讯"
		}
		if n.Data == "h1" {
			text := cinemaTitleText(nodeText(n))
			cityHeading = cityHeading || text == "北京 - 在线购票&影讯" || text == "电影票 - 北京"
		}
		if id, unique := cinemaAttribute(n, "id"); unique && id == "nowplaying" {
			section = n
			sectionCount++
		}
		return true
	})
	if titleCount != 1 || !cityTitle || !cityHeading || sectionCount != 1 {
		return nil, sourceError("douban_cinema", "identity_mismatch")
	}
	sectionHeading := false
	walk(section, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "h2" && cinemaTitleText(nodeText(n)) == "正在上映" {
			sectionHeading = true
		}
		return true
	})
	if !sectionHeading {
		return nil, sourceError("douban_cinema", "invalid_response")
	}
	out := []HomeFeedItem{}
	seen := map[string]bool{}
	walk(section, func(n *html.Node) bool {
		if n.Type != html.ElementNode {
			return true
		}
		if n != section {
			if id, _ := cinemaAttribute(n, "id"); id == "upcoming" {
				return false
			}
		}
		if n.Data != "li" {
			return true
		}
		subject, hasSubject := cinemaAttribute(n, "data-subject")
		if !hasSubject {
			return true
		}
		id := cinemaSubjectID(subject)
		nodeID, idUnique := cinemaAttribute(n, "id")
		category, categoryUnique := cinemaAttribute(n, "data-category")
		showed, showedUnique := cinemaAttribute(n, "data-showed")
		rawTitle, titleUnique := cinemaAttribute(n, "data-title")
		title := discoveryTitle(rawTitle)
		if id == "" || !idUnique || nodeID != id || !categoryUnique || category != "nowplaying" || !showedUnique || showed != "True" || !titleUnique || title == "" || seen[id] || !cinemaSubjectLink(n, id) {
			return false
		}
		seen[id] = true
		if len(out) >= 20 {
			return false
		}
		// data-region is production country, NOT the cinema city; data-release
		// is the original release year, NOT evidence of current availability.
		// Score and images are intentionally omitted from this identity feed.
		out = append(out, HomeFeedItem{DiscoveryItem: DiscoveryItem{Source: "douban", ID: id, Kind: "movie", Title: title}})
		return false
	})
	if len(out) == 0 {
		return nil, sourceError("douban_cinema", "no_verified_items")
	}
	return out, nil
}
