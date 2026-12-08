package meta

// Trakt is where a viewer's place in a series lives outside this computer: it
// is told what is playing so that the next device knows, and its history is
// what marks an episode watched.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var traktBase = "https://api.trakt.tv"

// TraktReady reports whether the viewer authorised Trakt.
func (c *Client) TraktReady() bool { return c != nil && c.TraktID != "" && c.TraktToken != "" }

func (c *Client) traktHeaders() map[string]string {
	return map[string]string{
		"Content-Type":      "application/json",
		"trakt-api-key":     c.TraktID,
		"trakt-api-version": "2",
		"Authorization":     "Bearer " + c.TraktToken,
	}
}

// TraktDevice is what the viewer must type into the site to authorise.
type TraktDevice struct {
	Code     string
	UserCode string
	URL      string
	Every    time.Duration
	Expires  time.Duration
}

// TraktDeviceCode begins the authorisation a viewer completes on the site,
// which is how a desktop program asks for an account without a password.
func (c *Client) TraktDeviceCode(ctx context.Context) (*TraktDevice, error) {
	if c.TraktID == "" {
		return nil, ErrNoKey
	}
	var ans struct {
		DeviceCode      string `json:"device_code"`
		UserCode        string `json:"user_code"`
		VerificationURL string `json:"verification_url"`
		ExpiresIn       int    `json:"expires_in"`
		Interval        int    `json:"interval"`
	}
	body := map[string]string{"client_id": c.TraktID}
	if err := doJSON(ctx, c.httpClient(), http.MethodPost, traktBase+"/oauth/device/code", map[string]string{"Content-Type": "application/json"}, body, &ans); err != nil {
		return nil, err
	}
	return &TraktDevice{
		Code: ans.DeviceCode, UserCode: ans.UserCode, URL: ans.VerificationURL,
		Every:   time.Duration(max(1, ans.Interval)) * time.Second,
		Expires: time.Duration(ans.ExpiresIn) * time.Second,
	}, nil
}

// TraktPoll asks once whether the viewer has authorised yet. It answers ""
// while they have not, which is not an error.
func (c *Client) TraktPoll(ctx context.Context, device string) (string, error) {
	body := map[string]string{
		"code": device, "client_id": c.TraktID, "client_secret": c.TraktSecret,
	}
	raw := traktBase + "/oauth/device/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, raw, jsonBody(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusBadRequest {
		return "", nil // still waiting
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("meta: trakt: %s", resp.Status)
	}
	var ans struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ans); err != nil {
		return "", err
	}
	if ans.AccessToken != "" {
		c.mu.Lock()
		c.TraktToken = ans.AccessToken
		c.mu.Unlock()
	}
	return ans.AccessToken, nil
}

// Scrobble is what a player tells Trakt as it plays.
func (c *Client) Scrobble(ctx context.Context, action string, kind Kind, ids map[string]any, progress float64) error {
	if !c.TraktReady() {
		return ErrNoKey
	}
	if action != "start" && action != "pause" && action != "stop" {
		return fmt.Errorf("meta: trakt: no action %q", action)
	}
	key := "movie"
	if kind == KindSeries {
		key = "episode"
	}
	body := map[string]any{
		"progress": progress,
		key:        ids,
	}
	return doJSON(ctx, c.httpClient(), http.MethodPost, traktBase+"/scrobble/"+action, c.traktHeaders(), body, nil)
}

// TraktMarkWatched adds an item to the viewer's history.
func (c *Client) TraktMarkWatched(ctx context.Context, kind Kind, ids map[string]any) error {
	if !c.TraktReady() {
		return ErrNoKey
	}
	key := "movies"
	if kind == KindSeries {
		key = "episodes"
	}
	body := map[string]any{key: []any{ids}}
	return doJSON(ctx, c.httpClient(), http.MethodPost, traktBase+"/sync/history", c.traktHeaders(), body, nil)
}

// TraktWatchlist adds an item to the viewer's list of what to watch.
func (c *Client) TraktWatchlist(ctx context.Context, kind Kind, ids map[string]any) error {
	if !c.TraktReady() {
		return ErrNoKey
	}
	key := "movies"
	if kind == KindSeries {
		key = "shows"
	}
	body := map[string]any{key: []any{ids}}
	return doJSON(ctx, c.httpClient(), http.MethodPost, traktBase+"/sync/watchlist", c.traktHeaders(), body, nil)
}

// TraktIDs is the identifier map Trakt takes, from a work's own ids.
func TraktIDs(w Work, season, episode int) map[string]any {
	ids := map[string]any{}
	if w.Trakt != 0 {
		ids["trakt"] = w.Trakt
	}
	if w.IMDb != "" {
		ids["imdb"] = w.IMDb
	}
	if w.TMDB != 0 {
		ids["tmdb"] = w.TMDB
	}
	if w.TVDB != 0 {
		ids["tvdb"] = w.TVDB
	}
	if w.Kind == KindSeries && season > 0 {
		ids["season"] = season
		ids["episode"] = episode
	}
	return ids
}

// moviePilotBase is where a self-hosted MoviePilot answers.
func (c *Client) moviePilotBase() string {
	if c != nil && c.MoviePilotBase != "" {
		return strings.TrimRight(c.MoviePilotBase, "/")
	}
	return ""
}

// MoviePilotReady reports whether the viewer named a MoviePilot.
func (c *Client) MoviePilotReady() bool { return c != nil && c.moviePilotBase() != "" }

// Subscription is something wanted that the server has not got yet.
type Subscription struct {
	ID     int
	Title  string
	Year   string
	Kind   string
	Season int
	State  string
	Poster string
}

// MoviePilotSubscriptions lists what the viewer asked MoviePilot to find.
func (c *Client) MoviePilotSubscriptions(ctx context.Context) ([]Subscription, error) {
	if !c.MoviePilotReady() {
		return nil, ErrNoKey
	}
	hdr := map[string]string{"Content-Type": "application/json"}
	if c.MoviePilotToken != "" {
		hdr["Authorization"] = "Bearer " + c.MoviePilotToken
	}
	query := url.Values{"page": {"1"}, "count": {"100"}}
	var ans struct {
		Data []struct {
			ID     int    `json:"id"`
			Name   string `json:"name"`
			Year   string `json:"year"`
			Type   string `json:"type"`
			Season int    `json:"season"`
			State  string `json:"state"`
			Poster string `json:"poster"`
		} `json:"data"`
	}
	if err := doJSON(ctx, c.httpClient(), http.MethodGet,
		c.moviePilotBase()+"/api/v1/subscribe/?"+query.Encode(), hdr, nil, &ans); err != nil {
		return nil, err
	}
	out := make([]Subscription, 0, len(ans.Data))
	for _, s := range ans.Data {
		out = append(out, Subscription{
			ID: s.ID, Title: s.Name, Year: s.Year, Kind: s.Type,
			Season: s.Season, State: s.State, Poster: s.Poster,
		})
	}
	return out, nil
}

// jsonBody is a JSON body as a reader, for the calls that cannot use doJSON.
func jsonBody(v any) *bytes.Reader {
	data, _ := json.Marshal(v)
	return bytes.NewReader(data)
}
