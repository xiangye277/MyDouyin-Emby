package meta

// Subtitle files, from the three sites that keep them. Each answers with a
// list a viewer picks from and a way to fetch the one picked: the words are
// then drawn by this player, whatever container the film came in.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Subtitle is one file a site offers.
type Subtitle struct {
	Source    string // "opensubtitles", "shooter", "assrt"
	ID        string
	Name      string
	Lang      string
	Hearing   int // 1 when it marks sound effects
	Downloads int
	Rating    float64
	// URL is where the file is, when the site names it in the answer.
	URL string
	// FileID is what the site takes to hand the file out later.
	FileID string
}

// SubtitleQuery is what a viewer is looking for.
type SubtitleQuery struct {
	Query   string // the film's name
	IMDb    string
	TMDB    int64
	Season  int
	Episode int
	// Langs are ISO codes, "zh-cn" first.
	Langs []string
	// Hash is the file's own hash, for the site that indexes by it.
	Hash string
	Size int64
}

// subtitles fetches from every site that is configured, one failure not
// stopping the others.
func (c *Client) Subtitles(ctx context.Context, q SubtitleQuery) ([]Subtitle, error) {
	var out []Subtitle
	var firstErr error
	collect := func(list []Subtitle, err error) {
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return
		}
		out = append(out, list...)
	}
	if c.OpenSubKey != "" {
		collect(c.OpenSubtitles(ctx, q))
	}
	if c.ShooterOn {
		collect(c.Shooter(ctx, q))
	}
	if c.AssrtToken != "" {
		collect(c.Assrt(ctx, q))
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// --- OpenSubtitles ---

var openSubBase = "https://api.opensubtitles.com/api/v1"

func (c *Client) openSubHeaders() map[string]string {
	h := map[string]string{
		"Api-Key":      c.OpenSubKey,
		"User-Agent":   "MyEmby v1.0",
		"Content-Type": "application/json",
	}
	if c.OpenSubUser != "" {
		if tok := c.openSubLogin(); tok != "" {
			h["Authorization"] = "Bearer " + tok
		}
	}
	return h
}

// openSubLogin exchanges the viewer's account for the token a download takes.
func (c *Client) openSubLogin() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.openSubToken != "" {
		return c.openSubToken
	}
	if c.OpenSubUser == "" || c.OpenSubPass == "" {
		return ""
	}
	body := map[string]string{"username": c.OpenSubUser, "password": c.OpenSubPass}
	var ans struct {
		Token string `json:"token"`
	}
	// The login has no context of its own: it is a step of a search.
	if err := doJSON(context.Background(), c.httpClient(), http.MethodPost, openSubBase+"/login",
		map[string]string{"Api-Key": c.OpenSubKey, "User-Agent": "MyEmby v1.0", "Content-Type": "application/json"},
		body, &ans); err == nil {
		c.openSubToken = ans.Token
	}
	return c.openSubToken
}

// OpenSubtitles searches the site with the largest catalogue of Chinese
// subtitles for films.
func (c *Client) OpenSubtitles(ctx context.Context, q SubtitleQuery) ([]Subtitle, error) {
	if c.OpenSubKey == "" {
		return nil, ErrNoKey
	}
	query := url.Values{}
	langs := q.Langs
	if len(langs) == 0 && c.OpenSubLang != "" {
		langs = strings.Split(c.OpenSubLang, ",")
	}
	if len(langs) == 0 {
		langs = []string{"zh-cn", "zh-tw"}
	}
	query.Set("languages", strings.Join(langs, ","))
	if q.IMDb != "" {
		query.Set("imdb_id", strings.TrimPrefix(q.IMDb, "tt"))
	} else if q.TMDB != 0 {
		query.Set("tmdb_id", strconv.FormatInt(q.TMDB, 10))
	} else if q.Query != "" {
		query.Set("query", q.Query)
	} else {
		return nil, ErrNotFound
	}
	if q.Season > 0 {
		query.Set("season_number", strconv.Itoa(q.Season))
	}
	if q.Episode > 0 {
		query.Set("episode_number", strconv.Itoa(q.Episode))
	}
	var ans struct {
		Data []struct {
			ID         string `json:"id"`
			Attributes struct {
				Language  string  `json:"language"`
				Downloads int     `json:"download_count"`
				Hearing   int     `json:"hearing_impaired"`
				Rating    float64 `json:"ratings"`
				Release   string  `json:"release"`
				Feature   string  `json:"feature_details"`
				Files     []struct {
					FileID   int    `json:"file_id"`
					FileName string `json:"file_name"`
				} `json:"files"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := doJSON(ctx, c.httpClient(), http.MethodGet, openSubBase+"/subtitles?"+query.Encode(), c.openSubHeaders(), nil, &ans); err != nil {
		return nil, err
	}
	out := make([]Subtitle, 0, len(ans.Data))
	for _, d := range ans.Data {
		s := Subtitle{
			Source: "opensubtitles", ID: d.ID, Lang: d.Attributes.Language,
			Downloads: d.Attributes.Downloads, Hearing: d.Attributes.Hearing,
			Rating: d.Attributes.Rating, Name: d.Attributes.Release,
		}
		if len(d.Attributes.Files) > 0 {
			s.FileID = strconv.Itoa(d.Attributes.Files[0].FileID)
			s.Name = d.Attributes.Files[0].FileName
		}
		out = append(out, s)
	}
	return out, nil
}

// OpenSubtitlesFile fetches the link a subtitle is downloaded from.
func (c *Client) OpenSubtitlesFile(ctx context.Context, fileID string) (string, error) {
	if c.OpenSubKey == "" {
		return "", ErrNoKey
	}
	var ans struct {
		Link string `json:"link"`
	}
	body := map[string]any{"file_id": atoi(fileID), "sub_format": "srt"}
	if err := doJSON(ctx, c.httpClient(), http.MethodPost, openSubBase+"/download", c.openSubHeaders(), body, &ans); err != nil {
		return "", err
	}
	if ans.Link == "" {
		return "", ErrNotFound
	}
	return ans.Link, nil
}

// --- 伪射手 (shooter.cn) ---

var shooterBase = "https://www.shooter.cn/api/subapi.php"

// Shooter searches the site that keeps the largest archive of Chinese
// subtitles, indexed by the film's own hash and by its path.
func (c *Client) Shooter(ctx context.Context, q SubtitleQuery) ([]Subtitle, error) {
	if !c.ShooterOn {
		return nil, ErrNoKey
	}
	form := url.Values{"format": {"json"}, "pathinfo": {q.Query}}
	if q.Hash != "" {
		form.Set("filehash", q.Hash)
	}
	if q.Size > 0 {
		form.Set("filesize", strconv.FormatInt(q.Size, 10))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, shooterBase, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var ans []struct {
		Desc  string `json:"Desc"`
		Files []struct {
			Link string `json:"Link"`
			Ext  string `json:"Ext"`
		} `json:"Files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ans); err != nil {
		return nil, fmt.Errorf("meta: shooter: %w", err)
	}
	var out []Subtitle
	for _, a := range ans {
		for i, f := range a.Files {
			out = append(out, Subtitle{
				Source: "shooter", ID: a.Desc + "/" + strconv.Itoa(i),
				Name: a.Desc, Lang: shooterLang(a.Desc), URL: f.Link,
			})
		}
	}
	return out, nil
}

// shooterLang reads the language a release name says it is in: the site does
// not name it as a field.
func shooterLang(desc string) string {
	d := strings.ToLower(desc)
	switch {
	case strings.Contains(d, "chs") && strings.Contains(d, "eng"), strings.Contains(d, "双语"):
		return "zh-cn"
	case strings.Contains(d, "cht"), strings.Contains(d, "繁体"):
		return "zh-tw"
	case strings.Contains(d, "chs"), strings.Contains(d, "简体"), strings.Contains(d, "中文"):
		return "zh-cn"
	}
	return ""
}

// --- Assrt ---

var assrtBase = "https://api.assrt.net/v1"

// Assrt searches the site Chinese viewers use for subtitles matched to a
// release, which is the one that stays in step with the film.
func (c *Client) Assrt(ctx context.Context, q SubtitleQuery) ([]Subtitle, error) {
	if c.AssrtToken == "" {
		return nil, ErrNoKey
	}
	query := url.Values{"token": {c.AssrtToken}, "q": {q.Query}, "cnt": {"20"}}
	if q.Season > 0 {
		query.Set("season", strconv.Itoa(q.Season))
	}
	if q.Episode > 0 {
		query.Set("episode", strconv.Itoa(q.Episode))
	}
	var ans struct {
		Sub struct {
			Subs []struct {
				ID         int    `json:"id"`
				NativeName string `json:"native_name"`
				Videolist  []struct {
					Name string `json:"name"`
				} `json:"videolist"`
				Score float64 `json:"score"`
			} `json:"subs"`
		} `json:"sub"`
	}
	if err := doJSON(ctx, c.httpClient(), http.MethodGet, assrtBase+"/sub/search?"+query.Encode(), nil, nil, &ans); err != nil {
		return nil, err
	}
	out := make([]Subtitle, 0, len(ans.Sub.Subs))
	for _, s := range ans.Sub.Subs {
		name := s.NativeName
		if len(s.Videolist) > 0 && name == "" {
			name = s.Videolist[0].Name
		}
		out = append(out, Subtitle{
			Source: "assrt", ID: strconv.Itoa(s.ID), Name: name,
			Lang: "zh-cn", Rating: s.Score,
		})
	}
	return out, nil
}

// AssrtFile is where a subtitle's file is, from its detail call.
func (c *Client) AssrtFile(ctx context.Context, id string) (string, error) {
	if c.AssrtToken == "" {
		return "", ErrNoKey
	}
	query := url.Values{"token": {c.AssrtToken}, "id": {id}}
	var ans struct {
		Sub struct {
			Subs []struct {
				URL string `json:"url"`
			} `json:"subs"`
		} `json:"sub"`
	}
	if err := doJSON(ctx, c.httpClient(), http.MethodGet, assrtBase+"/sub/detail?"+query.Encode(), nil, nil, &ans); err != nil {
		return "", err
	}
	if len(ans.Sub.Subs) == 0 || ans.Sub.Subs[0].URL == "" {
		return "", ErrNotFound
	}
	return ans.Sub.Subs[0].URL, nil
}
