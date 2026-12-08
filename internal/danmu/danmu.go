// Package danmu reads bullet comments from a danmu_api server — the aggregator
// that serves 弹弹play, 腾讯, 爱奇艺, 优酷 and B站 comments behind one address,
// as the servers written down in 弹幕源 do.
//
// One instance answers on /<token>, so a source is a base address and its
// token: https://dm.example.com/654321. A file name is matched to an episode,
// and the episode to its comments, which are the bilibili XML every player
// reads:
//
//	POST /api/v2/match            {"fileName": "..."} -> episodeId
//	GET  /api/v2/search/anime     ?keyword=...         -> animeId, title
//	GET  /api/v2/bangumi/{id}                          -> episodes
//	GET  /api/v2/comment/{id}     ?withRelated=true&format=xml -> <d p="...">
package danmu

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// maxBodyBytes caps a response: a film's comments are about two
	// megabytes of XML, and anything past this is not one.
	maxBodyBytes = 24 << 20
	// defaultTimeout is how long one call may take. The aggregator fetches
	// from its own upstreams while the client waits, so this is generous.
	defaultTimeout = 30 * time.Second
	userAgent      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

// Config is where to look for bullet comments: the sources, in the order they
// are tried, and how long one call may take.
type Config struct {
	Sources []string
	Timeout time.Duration
}

// Client reads bullet comments from the sources it was given.
type Client struct {
	sources []string
	http    *http.Client
}

// Match is what a source made of a file name.
type Match struct {
	// Source is the base address that answered.
	Source string
	// EpisodeID is what the comments are asked for.
	EpisodeID int64
	AnimeID   int64
	Anime     string
	Episode   string
	// Shift is how far the source says its comments are out of step with the
	// file, which a player adds to every comment's time.
	Shift time.Duration
}

// Anime is one title a source offers, as the search reports it.
type Anime struct {
	Source   string
	ID       int64
	Title    string
	Type     string
	Episodes int
}

// Episode is one episode of an anime, which is what comments belong to.
type Episode struct {
	ID     int64
	Title  string
	Number string
}

// Comment is one line of bullets: when it shows, in what manner, and what it
// says.
type Comment struct {
	At   time.Duration
	Mode int // 1 scrolls, 4 sits at the bottom, 5 sits at the top
	Text string
}

// New is a client of cfg's sources. Addresses without a scheme get https, and
// a trailing slash is dropped: a source is pasted, not typed.
func New(cfg Config) *Client {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	var sources []string
	for _, s := range cfg.Sources {
		if b := NormalizeBase(s); b != "" {
			sources = append(sources, b)
		}
	}
	return &Client{sources: sources, http: &http.Client{Timeout: timeout}}
}

// NormalizeBase is a source address as the client wants it: a scheme, no
// trailing slash, and no query.
func NormalizeBase(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return ""
	}
	u.RawQuery, u.Fragment = "", ""
	return strings.TrimRight(u.String(), "/")
}

// Sources are the addresses this client asks, in order.
func (c *Client) Sources() []string {
	if c == nil {
		return nil
	}
	return append([]string(nil), c.sources...)
}

// MatchOptions is what the sources are told about a file, so that a match is
// of this copy and not of a film with the same name.
type MatchOptions struct {
	// FileName is what the file is called: "庆余年 S02E03 2160p WEB-DL".
	FileName string
	// Hash is the source's own file hash, when the container gave one.
	Hash string
	// Size is the file's size in bytes, when it is a file.
	Size int64
	// Duration is how long it runs, which tells a film from its trailer.
	Duration time.Duration
	// Convert asks the source for simplified Chinese, whatever the comments
	// were written in.
	Convert bool
}

// Match finds the episode a file name belongs to: the first source that
// recognises it wins, and a source that is down or has never heard of the film
// is passed over rather than reported.
func (c *Client) Match(ctx context.Context, fileName string) (Match, bool, error) {
	return c.MatchFile(ctx, MatchOptions{FileName: fileName})
}

// MatchFile finds the episode a file belongs to, telling the sources what they
// need to tell one copy from another, and falling back to a search by name
// where a source indexed nothing by file.
func (c *Client) MatchFile(ctx context.Context, opt MatchOptions) (Match, bool, error) {
	name := strings.TrimSpace(opt.FileName)
	if c == nil || name == "" {
		return Match{}, false, errors.New("danmu: empty file name")
	}
	body := map[string]any{"fileName": name, "matchMode": "fileNameOnly"}
	if opt.Hash != "" {
		body["fileHash"] = opt.Hash
	}
	if opt.Size > 0 {
		body["fileSize"] = opt.Size
	}
	if opt.Duration > 0 {
		body["videoDuration"] = int(opt.Duration.Seconds())
	}
	if opt.Convert {
		body["chConvert"] = 1
	}
	var firstErr error
	for _, base := range c.sources {
		if m, ok, err := c.matchAt(ctx, base, body); ok {
			return m, true, nil
		} else if err != nil && firstErr == nil {
			firstErr = err
		}
		if m, ok, err := c.episodesAt(ctx, base, name); ok {
			return m, true, nil
		} else if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return Match{}, false, firstErr
}

// matchAt asks one source to match by file name.
func (c *Client) matchAt(ctx context.Context, base string, body map[string]any) (Match, bool, error) {
	var out struct {
		Matched bool `json:"isMatched"`
		Matches []struct {
			EpisodeID    int64   `json:"episodeId"`
			AnimeID      int64   `json:"animeId"`
			AnimeTitle   string  `json:"animeTitle"`
			EpisodeTitle string  `json:"episodeTitle"`
			Shift        float64 `json:"shift"`
		} `json:"matches"`
	}
	if err := c.post(ctx, base+"/api/v2/match", body, &out); err != nil {
		return Match{}, false, err
	}
	for _, m := range out.Matches {
		if m.EpisodeID == 0 {
			continue
		}
		return Match{
			Source: base, EpisodeID: m.EpisodeID, AnimeID: m.AnimeID,
			Anime: m.AnimeTitle, Episode: m.EpisodeTitle,
			Shift: time.Duration(m.Shift * float64(time.Second)),
		}, true, nil
	}
	return Match{}, false, nil
}

// episodesAt asks one source to find the episode by the name in the file,
// which is what a source without a file index can still answer.
func (c *Client) episodesAt(ctx context.Context, base, name string) (Match, bool, error) {
	word := EpisodeKeyword(name)
	if word == "" {
		return Match{}, false, nil
	}
	var out struct {
		Animes []struct {
			AnimeID    int64  `json:"animeId"`
			AnimeTitle string `json:"animeTitle"`
			Episodes   []struct {
				EpisodeID    int64  `json:"episodeId"`
				EpisodeTitle string `json:"episodeTitle"`
			} `json:"episodes"`
		} `json:"animes"`
	}
	if err := c.post(ctx, base+"/api/v2/search/episodes", map[string]any{"anime": word, "episode": word}, &out); err != nil {
		return Match{}, false, err
	}
	for _, a := range out.Animes {
		for _, e := range a.Episodes {
			if e.EpisodeID == 0 {
				continue
			}
			return Match{Source: base, EpisodeID: e.EpisodeID, AnimeID: a.AnimeID,
				Anime: a.AnimeTitle, Episode: e.EpisodeTitle}, true, nil
		}
	}
	return Match{}, false, nil
}

// EpisodeKeyword cuts a file name down to what a search takes: the title, the
// season and episode marks, without the release's own tags. "庆余年 S02E03
// 2160p WEB-DL" is "庆余年 S02E03".
func EpisodeKeyword(fileName string) string {
	name := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	name = strings.NewReplacer(".", " ", "_", " ").Replace(name)
	fields := strings.Fields(name)
	var keep []string
	for _, f := range fields {
		low := strings.ToLower(f)
		if isReleaseTag(low) {
			break
		}
		keep = append(keep, f)
	}
	return strings.TrimSpace(strings.Join(keep, " "))
}

// isReleaseTag tells a release's own word from one of the title's.
func isReleaseTag(f string) bool {
	switch f {
	case "2160p", "1080p", "720p", "480p", "4k", "bluray", "blu-ray", "webrip", "web-dl",
		"webdl", "hdrip", "dvdrip", "remux", "x264", "x265", "h264", "h265", "hevc", "avc",
		"aac", "ac3", "dts", "truehd", "atmos", "ddp", "hdr", "dv", "sdr", "10bit", "8bit":
		return true
	}
	return false
}

// Search lists the titles the sources know by keyword, best first, without
// repeats: the same film on two aggregators is one choice.
func (c *Client) Search(ctx context.Context, keyword string) ([]Anime, error) {
	word := strings.TrimSpace(keyword)
	if c == nil || word == "" {
		return nil, errors.New("danmu: empty keyword")
	}
	var (
		out      []Anime
		seen     = map[string]bool{}
		firstErr error
	)
	for _, base := range c.sources {
		var got struct {
			Animes []struct {
				AnimeID      int64  `json:"animeId"`
				AnimeTitle   string `json:"animeTitle"`
				Type         string `json:"type"`
				EpisodeCount int    `json:"episodeCount"`
			} `json:"animes"`
		}
		q := url.Values{"keyword": {word}}
		if err := c.get(ctx, base+"/api/v2/search/anime?"+q.Encode(), &got); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, a := range got.Animes {
			if a.AnimeID == 0 || a.AnimeTitle == "" {
				continue
			}
			key := normalizeTitle(a.AnimeTitle)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, Anime{Source: base, ID: a.AnimeID, Title: a.AnimeTitle,
				Type: a.Type, Episodes: a.EpisodeCount})
		}
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// Episodes lists an anime's episodes at the source it came from, which is what
// a film has one of and a series many.
func (c *Client) Episodes(ctx context.Context, anime Anime) ([]Episode, error) {
	if c == nil || anime.ID == 0 || anime.Source == "" {
		return nil, errors.New("danmu: no anime")
	}
	var got struct {
		Bangumi struct {
			Episodes []struct {
				EpisodeID    int64  `json:"episodeId"`
				EpisodeTitle string `json:"episodeTitle"`
				EpisodeNum   string `json:"episodeNumber"`
			} `json:"episodes"`
		} `json:"bangumi"`
	}
	if err := c.get(ctx, fmt.Sprintf("%s/api/v2/bangumi/%d", anime.Source, anime.ID), &got); err != nil {
		return nil, err
	}
	out := make([]Episode, 0, len(got.Bangumi.Episodes))
	for _, e := range got.Bangumi.Episodes {
		if e.EpisodeID == 0 {
			continue
		}
		out = append(out, Episode{ID: e.EpisodeID, Title: e.EpisodeTitle, Number: e.EpisodeNum})
	}
	return out, nil
}

// Comments reads an episode's bullets. withRelated asks the aggregator to fold
// in what its other providers have for the same episode, which is what makes a
// film's comments worth showing at all.
func (c *Client) Comments(ctx context.Context, m Match) ([]Comment, error) {
	if c == nil || m.EpisodeID == 0 {
		return nil, errors.New("danmu: no episode")
	}
	base := m.Source
	if base == "" && len(c.sources) > 0 {
		base = c.sources[0]
	}
	if base == "" {
		return nil, errors.New("danmu: no source")
	}
	link := fmt.Sprintf("%s/api/v2/comment/%d?withRelated=true&format=xml", base, m.EpisodeID)
	body, err := c.fetch(ctx, link)
	if err != nil {
		return nil, err
	}
	cues, err := parseComments(body)
	if err != nil {
		return nil, err
	}
	return cues, nil
}

// parseComments reads the bilibili XML the aggregator serves: one <d> per
// comment, its p holding the seconds, the manner and the size first.
func parseComments(body []byte) ([]Comment, error) {
	dec := xml.NewDecoder(strings.NewReader(string(body)))
	out := make([]Comment, 0, 4096)
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("danmu: parse comments: %w", err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "d" {
			continue
		}
		var text string
		if err := dec.DecodeElement(&text, &start); err != nil {
			continue
		}
		var attr string
		for _, a := range start.Attr {
			if a.Name.Local == "p" {
				attr = a.Value
				break
			}
		}
		c, ok := parseAttr(attr, text)
		if !ok {
			continue
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	return out, nil
}

// parseAttr reads one comment's p: seconds,mode,size,color,created,pool,user,id
// — of which the time, the manner and the words are what a player draws.
func parseAttr(attr, text string) (Comment, bool) {
	text = sanitizeText(text)
	if text == "" {
		return Comment{}, false
	}
	parts := strings.Split(attr, ",")
	if len(parts) == 0 {
		return Comment{}, false
	}
	secs, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	if err != nil || secs < 0 || secs > 86400 {
		return Comment{}, false
	}
	mode := 1
	if len(parts) > 1 {
		if m, err := strconv.Atoi(strings.TrimSpace(parts[1])); err == nil {
			mode = m
		}
	}
	return Comment{At: time.Duration(secs * float64(time.Second)), Mode: mode, Text: text}, true
}

// sanitizeText is a comment as it may be drawn: one line, no control bytes.
func sanitizeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	if len(s) > 200 {
		s = strings.ToValidUTF8(s[:200], "")
	}
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// normalizeTitle is a title reduced to what tells two of them apart: the
// aggregator decorates each with its provider and year, which differ between
// sources for the same film.
func normalizeTitle(s string) string {
	s = strings.ToLower(s)
	for _, mark := range []string{"from ", "【", "】", "[", "]", "(", ")"} {
		s = strings.ReplaceAll(s, mark, " ")
	}
	return strings.Join(strings.Fields(s), "")
}

func (c *Client) get(ctx context.Context, link string, out any) error {
	body, err := c.fetch(ctx, link)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("danmu: parse %s: %w", link, err)
	}
	return nil
}

func (c *Client) post(ctx context.Context, link string, in, out any) error {
	payload, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, link, strings.NewReader(string(payload)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	body, err := c.do(req)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("danmu: parse %s: %w", link, err)
	}
	return nil
}

func (c *Client) fetch(ctx context.Context, link string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json, text/xml, */*")
	req.Header.Set("User-Agent", userAgent)
	return c.do(req)
}

func (c *Client) do(req *http.Request) ([]byte, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, err
	}
	// The aggregator answers 404 with an empty comment list, which is a film
	// it has not indexed rather than a failure.
	if resp.StatusCode == http.StatusNotFound {
		return []byte("{}"), nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("danmu: %s: HTTP %d", req.URL.Host, resp.StatusCode)
	}
	return body, nil
}
