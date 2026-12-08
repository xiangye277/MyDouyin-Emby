// Package emby is a pure-Go client for an Emby server's HTTP API: signing
// in, listing libraries and their items, reading a series' seasons and
// episodes, resolving what to play, and reporting how far it got.
//
// It talks to Emby 4.x (/Users/{id}/Items, /Items/{id}/PlaybackInfo,
// /Sessions/Playing), which Jellyfin also serves, so a Jellyfin server
// works wherever it keeps to Emby's routes.
package emby

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"douyin/internal/netproxy"
)

// TicksPerSecond is Emby's time unit: 100 ns a tick, 10,000 ticks a
// millisecond.
const TicksPerSecond = 10_000_000

// ErrNotConfigured is returned by a client with no server address.
var ErrNotConfigured = errors.New("emby: 还没有填写服务器地址")

// ErrNotSignedIn is returned by calls that need a token and user.
var ErrNotSignedIn = errors.New("emby: 还没有登录")

// APIError is a non-2xx answer: the status, and what the server said of it.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("emby: %d %s", e.Status, e.Message)
	}
	return fmt.Sprintf("emby: HTTP %d", e.Status)
}

// Config is where a server is and how to reach it: what the app keeps
// between launches. The password is never kept.
type Config struct {
	ServerURL  string `json:"serverUrl,omitempty"`
	Token      string `json:"token,omitempty"`
	UserID     string `json:"userId,omitempty"`
	UserName   string `json:"userName,omitempty"`
	ServerID   string `json:"serverId,omitempty"`
	ServerName string `json:"serverName,omitempty"`
	// Insecure skips TLS verification, for a server on the LAN with a
	// certificate of its own.
	Insecure bool `json:"insecure,omitempty"`
}

// SignedIn reports whether cfg can make signed-in calls.
func (c Config) SignedIn() bool { return c.Token != "" && c.UserID != "" }

// Client calls one server's API. Its config is read from other goroutines
// (images, progress reports) while the UI may sign in or out, so it is
// behind a lock.
type Client struct {
	mu   sync.RWMutex
	cfg  Config
	base string
	http *http.Client
}

// New returns a client for cfg. Its calls time out after 30 s.
func New(cfg Config) *Client {
	c := &Client{cfg: cfg}
	c.base = NormalizeURL(cfg.ServerURL)
	applyTransport(&c.http, cfg.Insecure)
	return c
}

// Config is the client's current configuration.
func (c *Client) Config() Config {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg
}

// SetConfig has it talk to cfg from now on.
func (c *Client) SetConfig(cfg Config) {
	cfg.ServerURL = NormalizeURL(cfg.ServerURL)
	c.mu.Lock()
	c.cfg = cfg
	c.base = cfg.ServerURL
	applyTransport(&c.http, cfg.Insecure)
	c.mu.Unlock()
}

// HTTPClient is the client behind its calls: a stream opened with it shares
// the certificate choice the API calls made.
func (c *Client) HTTPClient() *http.Client {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.http
}

func (c *Client) setBase() {
	c.mu.Lock()
	c.base = NormalizeURL(c.cfg.ServerURL)
	c.mu.Unlock()
}

// snapshot is the config and base as they are now, for one call.
func (c *Client) snapshot() (Config, string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg, c.base
}

// applyTransport gives the client its connection settings. The dialer is the
// same one the metadata providers use: a picture can live on TMDB's own hosts,
// where a network with a poisoned name service answers an address that never
// connects, and the fallback is what keeps the artwork loading.
func applyTransport(client **http.Client, insecure bool) {
	if *client == nil {
		*client = &http.Client{Timeout: 30 * time.Second}
	}
	if insecure {
		(*client).Transport = insecureTransport()
		return
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = netproxy.FallbackDial
	(*client).Transport = tr
}

// NormalizeURL trims spaces and trailing slashes, and adds http:// to an
// address given without a scheme (192.168.1.9:8096).
func NormalizeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	return strings.TrimRight(raw, "/")
}

// PublicInfo is what a server says of itself before anyone signs in.
type PublicInfo struct {
	ServerName string `json:"ServerName"`
	Version    string `json:"Version"`
	ID         string `json:"Id"`
}

// Info asks the server's public info, which also checks the address.
func (c *Client) Info(ctx context.Context) (PublicInfo, error) {
	var out PublicInfo
	err := c.do(ctx, http.MethodGet, "/System/Info/Public", nil, &out)
	return out, err
}

// Login signs in with a password and keeps the token. The returned config
// carries it, and the server's name.
func (c *Client) Login(ctx context.Context, username, password string) (Config, error) {
	if c.base == "" {
		return c.cfg, ErrNotConfigured
	}
	body := map[string]any{"Username": username, "Pw": password}
	var out struct {
		User struct {
			ID   string `json:"Id"`
			Name string `json:"Name"`
		} `json:"User"`
		AccessToken string `json:"AccessToken"`
		ServerID    string `json:"ServerId"`
	}
	if err := c.do(ctx, http.MethodPost, "/Users/AuthenticateByName", body, &out); err != nil {
		return c.cfg, err
	}
	if out.AccessToken == "" || out.User.ID == "" {
		return c.cfg, errors.New("emby: 登录没有拿到令牌")
	}
	cfg := c.Config()
	cfg.Token, cfg.UserID, cfg.UserName, cfg.ServerID = out.AccessToken, out.User.ID, out.User.Name, out.ServerID
	c.SetConfig(cfg) // the header the info call sends carries the token now
	if info, err := c.Info(ctx); err == nil {
		cfg.ServerName = info.ServerName
		if info.ID != "" {
			cfg.ServerID = info.ID
		}
	}
	c.SetConfig(cfg)
	return cfg, nil
}

// View is one library on the server, as the home page lists them.
type View struct {
	ID             string `json:"Id"`
	Name           string `json:"Name"`
	CollectionType string `json:"CollectionType"`
	// RecursiveItemCount is how much the library holds, when the server says.
	RecursiveItemCount int `json:"RecursiveItemCount"`
}

// Views are the server's libraries the signed-in user may see.
func (c *Client) Views(ctx context.Context) ([]View, error) {
	var out struct {
		Items []View `json:"Items"`
	}
	if err := c.get(ctx, c.userPath("/Views"), url.Values{"Fields": {"RecursiveItemCount"}}, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// UserData is the signed-in user's state of one item.
type UserData struct {
	Played                bool  `json:"Played"`
	PlaybackPositionTicks int64 `json:"PlaybackPositionTicks"`
	IsFavorite            bool  `json:"IsFavorite"`
}

// Item is a movie, series, season, episode or folder.
type Item struct {
	ID                   string            `json:"Id"`
	Name                 string            `json:"Name"`
	Type                 string            `json:"Type"`
	CollectionType       string            `json:"CollectionType"`
	Overview             string            `json:"Overview"`
	ProductionYear       int               `json:"ProductionYear"`
	RunTimeTicks         int64             `json:"RunTimeTicks"`
	CommunityRating      float64           `json:"CommunityRating"`
	OfficialRating       string            `json:"OfficialRating"`
	IndexNumber          int               `json:"IndexNumber"`
	ParentIndexNumber    int               `json:"ParentIndexNumber"`
	SeriesID             string            `json:"SeriesId"`
	SeasonID             string            `json:"SeasonId"`
	SeriesName           string            `json:"SeriesName"`
	ParentID             string            `json:"ParentId"`
	Genres               []string          `json:"Genres"`
	ImageTags            map[string]string `json:"ImageTags"`
	BackdropImageTags    []string          `json:"BackdropImageTags"`
	ParentBackdropItemID string            `json:"ParentBackdropItemId"`
	ParentBackdropTags   []string          `json:"ParentBackdropImageTags"`
	UserData             *UserData         `json:"UserData"`
	RecursiveItemCount   int               `json:"RecursiveItemCount"`
	People               []Person          `json:"People"`
	// Path is where the server keeps the file, which names the source it
	// came from; MediaSources are its versions, each with its streams.
	Path         string        `json:"Path"`
	MediaSources []MediaSource `json:"MediaSources"`
	// Studios are the companies and networks the item came from, which a
	// detail page shows as the platform it belongs to.
	Studios []Studio `json:"Studios"`
	// ProviderIds are the identifiers the server's own scraper found, keyed
	// by site: "Tmdb", "Imdb", "Tvdb". A TMDB match that starts from one of
	// them is exact, and needs no search at all.
	ProviderIds map[string]string `json:"ProviderIds"`
}

// Provider is one of the item's identifiers, by the site's name as the
// server spells it, case apart.
func (it Item) Provider(site string) string {
	for k, v := range it.ProviderIds {
		if strings.EqualFold(k, site) && v != "" {
			return v
		}
	}
	return ""
}

// Studio is a company or network an item came from.
type Studio struct {
	Name string `json:"Name"`
	ID   string `json:"Id"`
}

// Position is how far into the item the user got.
func (it Item) Position() time.Duration {
	if it.UserData == nil || it.UserData.PlaybackPositionTicks <= 0 {
		return 0
	}
	return time.Duration(it.UserData.PlaybackPositionTicks) * 100
}

// Duration is how long it runs; 0 when the server does not say.
func (it Item) Duration() time.Duration {
	if it.RunTimeTicks <= 0 {
		return 0
	}
	return time.Duration(it.RunTimeTicks) * 100
}

// ItemsQuery is one page of a library's items, or of a search.
type ItemsQuery struct {
	ParentID     string
	IncludeTypes []string // Movie,Series,Episode,BoxSet,...
	Recursive    bool
	SortBy       string // SortName, DateCreated, Random, CommunityRating
	SortOrder    string // Ascending, Descending
	StartIndex   int
	Limit        int
	SearchTerm   string
	Filters      []string // IsResumed, IsUnplayed, IsPlayed
	Genres       []string
	Years        []string
	// Fields asks for more than the default JSON carries.
	Fields []string
}

// Page is one page of items, and how many the query has in all.
type Page struct {
	Items            []Item `json:"Items"`
	TotalRecordCount int    `json:"TotalRecordCount"`
}

// defaultFields are what a card and a detail page draw from.
var defaultFields = []string{"Overview", "ProductionYear", "Genres", "CommunityRating", "OfficialRating", "DateCreated", "ChildCount", "RecursiveItemCount", "PrimaryImageAspectRatio", "ProviderIds"}

// Items is a page of a library's items.
func (c *Client) Items(ctx context.Context, q ItemsQuery) (Page, error) {
	values := url.Values{}
	if q.ParentID != "" {
		values.Set("ParentId", q.ParentID)
	}
	if len(q.IncludeTypes) > 0 {
		values.Set("IncludeItemTypes", strings.Join(q.IncludeTypes, ","))
	}
	if q.Recursive {
		values.Set("Recursive", "true")
	}
	if q.SortBy != "" {
		values.Set("SortBy", q.SortBy)
	}
	if q.SortOrder != "" {
		values.Set("SortOrder", q.SortOrder)
	}
	if q.StartIndex > 0 {
		values.Set("StartIndex", fmt.Sprint(q.StartIndex))
	}
	if q.Limit > 0 {
		values.Set("Limit", fmt.Sprint(q.Limit))
	}
	if q.SearchTerm != "" {
		values.Set("SearchTerm", q.SearchTerm)
	}
	if len(q.Filters) > 0 {
		values.Set("Filters", strings.Join(q.Filters, ","))
	}
	if len(q.Genres) > 0 {
		values.Set("Genres", strings.Join(q.Genres, "|"))
	}
	if len(q.Years) > 0 {
		values.Set("Years", strings.Join(q.Years, ","))
	}
	values.Set("Fields", strings.Join(mergeFields(q.Fields), ","))
	values.Set("ImageTypeLimit", "1")
	values.Set("EnableImageTypes", "Primary,Backdrop,Thumb")
	var out Page
	if err := c.get(ctx, c.userPath("/Items"), values, &out); err != nil {
		return Page{}, err
	}
	return out, nil
}

// Recent is what was added last, newest first, across every library. It
// reads the items sorted by date rather than /Items/Latest, which answers
// library folders when it is asked for no parent (Emby 4.9) and fails on
// servers that keep no latest index.
func (c *Client) Recent(ctx context.Context, limit int) ([]Item, error) {
	page, err := c.Items(ctx, ItemsQuery{
		Recursive:    true,
		IncludeTypes: []string{"Movie", "Series"},
		SortBy:       "DateCreated",
		SortOrder:    "Descending",
		Limit:        limit,
	})
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

// Resume is what the user stopped partway through, latest first.
func (c *Client) Resume(ctx context.Context, limit int) ([]Item, error) {
	page, err := c.Items(ctx, ItemsQuery{
		Recursive:    true,
		Filters:      []string{"IsResumed"},
		SortBy:       "DatePlayed",
		SortOrder:    "Descending",
		Limit:        limit,
		IncludeTypes: []string{"Movie", "Series"},
	})
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

// Item reads one item's detail.
func (c *Client) Item(ctx context.Context, id string) (Item, error) {
	var out Item
	values := url.Values{"Fields": {strings.Join(mergeFields([]string{"People", "MediaSources", "Path", "Studios"}), ",")}}
	if err := c.get(ctx, c.userPath("/Items/"+url.PathEscape(id)), values, &out); err != nil {
		return Item{}, err
	}
	return out, nil
}

// Seasons are a series' seasons, in order.
func (c *Client) Seasons(ctx context.Context, seriesID string) ([]Item, error) {
	var out struct {
		Items []Item `json:"Items"`
	}
	values := url.Values{"UserId": {c.cfg.UserID}, "Fields": {"ItemCounts,Overview"}}
	if err := c.get(ctx, "/Shows/"+url.PathEscape(seriesID)+"/Seasons", values, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// Episodes are a series' episodes, of one season or all of them.
func (c *Client) Episodes(ctx context.Context, seriesID, seasonID string) ([]Item, error) {
	var out struct {
		Items []Item `json:"Items"`
	}
	values := url.Values{"UserId": {c.cfg.UserID}, "Fields": {strings.Join(defaultFields, ",")}}
	if seasonID != "" {
		values.Set("SeasonId", seasonID)
	}
	if err := c.get(ctx, "/Shows/"+url.PathEscape(seriesID)+"/Episodes", values, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// StreamURL is item's original file, served as it is: the built-in player
// remuxes the containers it cannot read itself.
func (c *Client) StreamURL(itemID, mediaSourceID string) string {
	cfg, base := c.snapshot()
	if base == "" || itemID == "" {
		return ""
	}
	values := url.Values{"static": {"true"}}
	if mediaSourceID != "" {
		values.Set("MediaSourceId", mediaSourceID)
	}
	if cfg.Token != "" {
		values.Set("api_key", cfg.Token)
	}
	return base + "/Videos/" + url.PathEscape(itemID) + "/stream?" + values.Encode()
}

// PlayMethod is how a report says the item plays.
const (
	PlayDirectPlay   = "DirectPlay"
	PlayDirectStream = "DirectStream"
	PlayTranscode    = "Transcode"
)

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// Progress is one report of playback: at start, while it plays, and as it
// stops.
type Progress struct {
	ItemID        string
	MediaSourceID string
	PlaySessionID string
	Position      time.Duration
	Paused        bool
	CanSeek       bool
	// PlayMethod is how the stream was chosen: PlayDirectPlay,
	// PlayDirectStream or PlayTranscode. "" reads as DirectStream.
	PlayMethod string
}

// ReportStart tells the server an item began playing.
func (c *Client) ReportStart(ctx context.Context, p Progress) error {
	return c.report(ctx, "/Sessions/Playing", p)
}

// ReportProgress tells it how far the item got.
func (c *Client) ReportProgress(ctx context.Context, p Progress) error {
	return c.report(ctx, "/Sessions/Playing/Progress", p)
}

// ReportStopped tells it playback ended, saving where it got to.
func (c *Client) ReportStopped(ctx context.Context, p Progress) error {
	return c.report(ctx, "/Sessions/Playing/Stopped", p)
}

func (c *Client) report(ctx context.Context, path string, p Progress) error {
	if !c.cfg.SignedIn() {
		return ErrNotSignedIn
	}
	body := map[string]any{
		"ItemId":        p.ItemID,
		"MediaSourceId": p.MediaSourceID,
		"PlaySessionId": p.PlaySessionID,
		"PositionTicks": max(0, p.Position.Nanoseconds()/100),
		"IsPaused":      p.Paused,
		"IsMuted":       false,
		"CanSeek":       p.CanSeek,
		"PlayMethod":    firstNonEmpty(p.PlayMethod, PlayDirectStream),
		"RepeatMode":    "RepeatNone",
	}
	return c.do(ctx, http.MethodPost, path, body, nil)
}

// SetPlayed marks an item watched, or unwatched.
func (c *Client) SetPlayed(ctx context.Context, itemID string, played bool) error {
	method, path := http.MethodPost, c.userPath("/PlayedItems/"+url.PathEscape(itemID))
	if !played {
		method = http.MethodDelete
	}
	return c.do(ctx, method, path, nil, nil)
}

// SetFavorite marks an item a favorite, or not.
func (c *Client) SetFavorite(ctx context.Context, itemID string, favorite bool) error {
	method, path := http.MethodPost, c.userPath("/FavoriteItems/"+url.PathEscape(itemID))
	if !favorite {
		method = http.MethodDelete
	}
	return c.do(ctx, method, path, nil, nil)
}

// ImageURL is one of an item's pictures, at most maxWidth wide: "" when it
// has none of that type.
func (c *Client) ImageURL(item Item, typ string, maxWidth int) string {
	if c.base == "" || item.ID == "" {
		return ""
	}
	if strings.EqualFold(typ, "logo") {
		// The title's own art, where the server holds one (#282): a film's
		// logo is its name as it was drawn, not a font we pick.
		if tag := item.ImageTags["Logo"]; tag != "" {
			return c.imageURL(item.ID, "Logo", tag, maxWidth)
		}
		return ""
	}
	if strings.EqualFold(typ, "backdrop") {
		if len(item.BackdropImageTags) > 0 {
			return c.imageURL(item.ID, "Backdrop", item.BackdropImageTags[0], maxWidth)
		}
		if item.ParentBackdropItemID != "" && len(item.ParentBackdropTags) > 0 {
			return c.imageURL(item.ParentBackdropItemID, "Backdrop", item.ParentBackdropTags[0], maxWidth)
		}
		return ""
	}
	if item.ImageTags == nil || item.ImageTags["Primary"] == "" {
		return ""
	}
	return c.imageURL(item.ID, "Primary", item.ImageTags["Primary"], maxWidth)
}

func (c *Client) imageURL(itemID, typ, tag string, maxWidth int) string {
	values := url.Values{}
	if tag != "" {
		values.Set("tag", tag)
	}
	if maxWidth > 0 {
		values.Set("maxWidth", fmt.Sprint(maxWidth))
	}
	values.Set("quality", "90")
	if c.cfg.Token != "" {
		values.Set("api_key", c.cfg.Token)
	}
	return c.base + "/Items/" + url.PathEscape(itemID) + "/Images/" + url.PathEscape(typ) + "?" + values.Encode()
}

// Image fetches a picture the client made an address for, with the token
// too: some servers do not take it in the query alone.
func (c *Client) Image(ctx context.Context, rawURL string) ([]byte, error) {
	if rawURL == "" {
		return nil, errors.New("emby: 没有图片地址")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MyEmby/1.0")
	if c.cfg.Token != "" {
		req.Header.Set("X-Emby-Token", c.cfg.Token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &APIError{Status: resp.StatusCode}
	}
	return io.ReadAll(io.LimitReader(resp.Body, 32<<20))
}

func (c *Client) userPath(suffix string) string {
	cfg, _ := c.snapshot()
	return "/Users/" + url.PathEscape(cfg.UserID) + suffix
}

func (c *Client) abs(path string) string {
	_, base := c.snapshot()
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return base + path
}

func (c *Client) get(ctx context.Context, path string, values url.Values, out any) error {
	return c.doURL(ctx, http.MethodGet, c.abs(path), values, nil, out)
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	return c.doURL(ctx, method, c.abs(path), nil, body, out)
}

func (c *Client) doURL(ctx context.Context, method, full string, query url.Values, body, out any) error {
	cfg, base := c.snapshot()
	if base == "" {
		return ErrNotConfigured
	}
	if cfg.Token != "" {
		if query == nil {
			query = url.Values{}
		}
		// Some deployments only read the token from the query, some only
		// from the headers: both carry it.
		query.Set("api_key", cfg.Token)
	}
	if len(query) > 0 {
		full += amp(full) + query.Encode()
	}
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, full, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MyEmby/1.0")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cfg.Token != "" {
		req.Header.Set("X-Emby-Token", cfg.Token)
	}
	req.Header.Set("X-Emby-Authorization", c.authHeader(cfg))
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &APIError{Status: resp.StatusCode, Message: readError(resp.Body)}
	}
	if out == nil {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
}

func (c *Client) authHeader(cfg Config) string {
	h := fmt.Sprintf(`MediaBrowser Client="MyEmby", Device="Desktop", DeviceId="%s", Version="1.0"`, deviceID(cfg))
	if cfg.Token != "" {
		h += fmt.Sprintf(`, Token="%s"`, cfg.Token)
	}
	if cfg.UserID != "" {
		h += fmt.Sprintf(`, UserId="%s"`, cfg.UserID)
	}
	return h
}

// deviceID is stable per server so the server sees one device, not a new
// one at every launch.
func deviceID(cfg Config) string {
	var sum uint32 = 2166136261
	for _, r := range cfg.ServerURL {
		sum = (sum ^ uint32(r)) * 16777619
	}
	if sum == 0 {
		sum = 1
	}
	return fmt.Sprintf("mydouyin-emby-%08x", sum)
}

func readError(r io.Reader) string {
	b, _ := io.ReadAll(io.LimitReader(r, 4096))
	if len(b) == 0 {
		return ""
	}
	var e struct {
		Message string `json:"Message"`
		Error   string `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil {
		if e.Message != "" {
			return e.Message
		}
		if e.Error != "" {
			return e.Error
		}
	}
	return strings.TrimSpace(string(b))
}

func amp(u string) string {
	if strings.Contains(u, "?") {
		return "&"
	}
	return "?"
}

func mergeFields(extra []string) []string {
	out := make([]string, 0, len(defaultFields)+len(extra))
	out = append(out, defaultFields...)
	for _, f := range extra {
		found := false
		for _, have := range out {
			if strings.EqualFold(have, f) {
				found = true
				break
			}
		}
		if !found {
			out = append(out, f)
		}
	}
	return out
}
