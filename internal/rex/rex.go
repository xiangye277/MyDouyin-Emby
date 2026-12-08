// Package rex reads the module feeds Rex publishes: static JSON of what is
// airing, what is watched, what ranks, by day, by category, with TMDB ids and
// artwork paths. It is what MyEmby's 发现 page is made of: the modules bring
// discovery, the Emby library decides what can actually be played.
//
// The feeds are the four scripts' data (bangumi.js's five modules, localized
// already): a module is a title, a parameter or none, a cache lifetime it
// declares, and a loader returning items of one shape. Nothing here writes or
// needs a key.
package rex

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultBase is where the feeds live.
const DefaultBase = "https://assets.rexnow.tv/scripts/datas/rex/anime/"

// DefaultImageBase is TMDB's artwork host: a feed gives paths, not URLs.
const DefaultImageBase = "https://image.tmdb.org/t/p/"

// Item is one title a module lists, in the shape every module shares: an id
// to recognize it by, what it is called, when it came out, how it is rated,
// and where its pictures are.
type Item struct {
	ID            int     `json:"id"`
	Type          string  `json:"type"` // "tmdb": the id is TMDB's
	Title         string  `json:"title"`
	OriginalTitle string  `json:"originalTitle"`
	Description   string  `json:"description"`
	ReleaseDate   string  `json:"releaseDate"`
	PosterPath    string  `json:"posterPath"`
	BackdropPath  string  `json:"backdropPath"`
	Rating        float64 `json:"rating"`
	MediaType     string  `json:"mediaType"` // movie or tv
	Genres        string  `json:"genreTitle"`
	Popularity    float64 `json:"popularity"`
	// Rank is the module's own ordering, where it gives one: 排行榜.
	Rank int `json:"bangumi_rank"`
	// VoteCount is how many rated it, which with Popularity tells a 冷门佳作
	// from a hit.
	VoteCount int `json:"voteCount"`
	// BgmURL is the title's page on Bangumi, where the feed gives one.
	BgmURL string `json:"bangumi_url"`
	// SeasonInfo is the feed's own note on the season, e.g. 第2季.
	SeasonInfo string `json:"seasonInfo"`
	// Day is the weekday a schedule entry falls on, set by Week alone.
	Day string `json:"-"`
}

// Year is the year it came out, 0 when the feed gives no date.
func (i Item) Year() int {
	if len(i.ReleaseDate) < 4 {
		return 0
	}
	y := 0
	for _, r := range i.ReleaseDate[:4] {
		if r < '0' || r > '9' {
			return 0
		}
		y = y*10 + int(r-'0')
	}
	return y
}

// IsSeries is whether the feed calls it a series rather than a film.
func (i Item) IsSeries() bool { return i.MediaType == "tv" }

// Param is a module's choice, as WidgetMetadata's enumeration: a label and
// the values it offers.
type Param struct {
	Label   string
	Options []Option
}

// Option is one value of a Param.
type Option struct {
	Title string
	Value string
}

// Module is one entry of the 发现 page: what it is called, what it asks, how
// long its answer may be kept (it declares it, as WidgetMetadata does), and
// how to load it.
type Module struct {
	ID       string
	Title    string
	Subtitle string
	Param    *Param
	Cache    time.Duration
	load     func(*Client, context.Context, string) ([]Item, error)
}

// Modules are the 发现 page, in the order it shows them: the day's schedule,
// what is being watched, the ranking, the season, and the categories.
func Modules() []Module {
	return []Module{
		{ID: "daily", Title: "每日播出", Subtitle: "今天更新的新番", Cache: 30 * time.Minute,
			Param: &Param{Label: "星期", Options: weekdays()},
			load:  func(c *Client, ctx context.Context, day string) ([]Item, error) { return c.Daily(ctx, day) }},
		{ID: "trending", Title: "近期注目", Subtitle: "这一季追得最多", Cache: 30 * time.Minute,
			load: func(c *Client, ctx context.Context, _ string) ([]Item, error) {
				return c.list(ctx, "latest_bangumi_trending.json")
			}},
		{ID: "ranking", Title: "排行榜", Subtitle: "站内评分最高的", Cache: time.Hour,
			load: func(c *Client, ctx context.Context, _ string) ([]Item, error) {
				return c.list(ctx, "latest_bangumi_rank.json")
			}},
		{ID: "seasonal", Title: "年度新番", Subtitle: "今年开播的", Cache: time.Hour,
			load: func(c *Client, ctx context.Context, _ string) ([]Item, error) {
				return c.list(ctx, "latest_bangumi_seasonal.json")
			}},
		{ID: "category", Title: "分类", Subtitle: "按放送形式", Cache: time.Hour,
			Param: &Param{Label: "类型", Options: []Option{{"TV", "tv"}, {"网络", "web"}, {"电影", "movie"}, {"OVA", "ova"}}},
			load: func(c *Client, ctx context.Context, cat string) ([]Item, error) {
				return c.list(ctx, "latest_bangumi_cat_"+cat+".json")
			}},
		// The three below read the same feeds again, sorted another way: they
		// use the data the five modules above already pay for.
		{ID: "top", Title: "评分最高", Subtitle: "订阅里评分最高的四十部", Cache: time.Hour,
			load: func(c *Client, ctx context.Context, _ string) ([]Item, error) { return c.TopRated(ctx, 40) }},
		{ID: "hidden", Title: "冷门佳作", Subtitle: "评分高、看过的人还不多", Cache: time.Hour,
			load: func(c *Client, ctx context.Context, _ string) ([]Item, error) { return c.HiddenGems(ctx, 60) }},
		{ID: "latest", Title: "最新上线", Subtitle: "按首播日期排", Cache: time.Hour,
			load: func(c *Client, ctx context.Context, _ string) ([]Item, error) { return c.Newest(ctx, 60) }},
	}
}

// weekdays are 每日播出's choices, named as the feed's keys are.
func weekdays() []Option {
	// 今天 is its own value, resolved to the weekday when asked: a value equal
	// to today's name would make the two choices the same one, and the control
	// would show the weekday where the user picked 今天.
	out := []Option{{"今天", "今天"}}
	for i := 1; i <= 7; i++ {
		name := "星期" + []string{"一", "二", "三", "四", "五", "六", "日"}[i-1]
		out = append(out, Option{name, name})
	}
	return out
}

// today is the feed's key for the day this computer is in: 星期一 … 星期日.
func today() string {
	switch time.Now().Weekday() {
	case time.Sunday:
		return "星期日"
	case time.Monday:
		return "星期一"
	case time.Tuesday:
		return "星期二"
	case time.Wednesday:
		return "星期三"
	case time.Thursday:
		return "星期四"
	case time.Friday:
		return "星期五"
	}
	return "星期六"
}

// Config says where the feeds and the pictures are, and what to fetch them
// with; the zero value is the published ones.
type Config struct {
	Base      string
	ImageBase string
	Client    *http.Client
	// MaxAge overrides every module's own cache lifetime; zero keeps them.
	MaxAge time.Duration
}

// Client reads the feeds, keeping what it read for as long as each module
// says: switching a day back and forth does not fetch it again.
type Client struct {
	cfg Config
	mu  sync.Mutex
	// cache is keyed by module and parameter; derived holds what the calls
	// over several feeds computed, keyed by their own names.
	cache   map[string]cached
	derived map[string]derived
}

// derived is a value computed over the feeds and how long it may stay.
type derived struct {
	v   any
	at  time.Time
	ttl time.Duration
}

type cached struct {
	items []Item
	at    time.Time
	ttl   time.Duration
}

// New returns a client of cfg, the published feeds where it leaves them out.
func New(cfg Config) *Client {
	if cfg.Base == "" {
		cfg.Base = DefaultBase
	}
	if cfg.ImageBase == "" {
		cfg.ImageBase = DefaultImageBase
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 20 * time.Second}
	}
	return &Client{cfg: cfg, cache: map[string]cached{}, derived: map[string]derived{}}
}

// Poster is the URL of a picture w pixels wide, "" when the feed gave none.
func (c *Client) Poster(i Item, w int) string {
	if i.PosterPath == "" {
		return ""
	}
	return fmt.Sprintf("%sw%d%s", c.cfg.ImageBase, w, i.PosterPath)
}

// Backdrop is the URL of the wide picture w pixels wide, "" when none.
func (c *Client) Backdrop(i Item, w int) string {
	if i.BackdropPath == "" {
		return ""
	}
	return fmt.Sprintf("%sw%d%s", c.cfg.ImageBase, w, i.BackdropPath)
}

// Load runs module m with its parameter, from the cache while it is fresh.
func (c *Client) Load(ctx context.Context, m Module, param string) ([]Item, error) {
	key := m.ID + "\x00" + param
	ttl := m.Cache
	if c.cfg.MaxAge > 0 {
		ttl = c.cfg.MaxAge
	}
	c.mu.Lock()
	if got, ok := c.cache[key]; ok && time.Since(got.at) < got.ttl {
		c.mu.Unlock()
		return got.items, nil
	}
	c.mu.Unlock()
	items, err := m.load(c, ctx, param)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if len(c.cache) > 24 { // a session looks at a handful; never grow without end
		clear(c.cache)
	}
	c.cache[key] = cached{items: items, at: time.Now(), ttl: ttl}
	c.mu.Unlock()
	return items, nil
}

// Forget drops what was cached, for a pull to refresh.
func (c *Client) Forget() {
	c.mu.Lock()
	clear(c.cache)
	clear(c.derived)
	c.mu.Unlock()
}

// Daily is the schedule of day ("今天" for this computer's), and, where the
// feed has no entry for it, whatever the last week's archive holds — as
// bangumi.js falls back — so that the page says "nothing today" rather than
// failing.
func (c *Client) Daily(ctx context.Context, day string) ([]Item, error) {
	if day == "" || day == "今天" {
		day = today()
	}
	all, err := c.schedule(ctx, "latest.json")
	if err == nil {
		if items, ok := all[day]; ok && len(items) > 0 {
			return items, nil
		}
	}
	for back := 0; back < 7; back++ {
		name := fmt.Sprintf("bangumi_enriched_%s.json", time.Now().AddDate(0, 0, -back).Format("20060102"))
		all, err := c.schedule(ctx, name)
		if err != nil {
			continue
		}
		if items, ok := all[day]; ok && len(items) > 0 {
			return items, nil
		}
	}
	return nil, nil
}

// schedule reads a feed keyed by weekday, flattening each entry's tmdb_info
// into the item it belongs to.
func (c *Client) schedule(ctx context.Context, name string) (map[string][]Item, error) {
	var raw map[string][]scheduleEntry
	if err := c.get(ctx, name, &raw); err != nil {
		return nil, err
	}
	out := make(map[string][]Item, len(raw))
	for day, entries := range raw {
		items := make([]Item, 0, len(entries))
		for _, e := range entries {
			items = append(items, e.item())
		}
		out[day] = items
	}
	return out, nil
}

// scheduleEntry is one day's line of latest.json: the feed's name for a
// title, and the TMDB data it was matched to.
type scheduleEntry struct {
	BangumiName string `json:"bangumi_name"`
	BangumiURL  string `json:"bangumi_url"`
	TMDB        *Item  `json:"tmdb_info"`
}

// item is the entry as the page shows it: the TMDB match where there is one,
// the feed's own name where there is not.
func (e scheduleEntry) item() Item {
	if e.TMDB != nil && (e.TMDB.Title != "" || e.TMDB.ID != 0) {
		it := *e.TMDB
		if it.Title == "" {
			it.Title = e.BangumiName
		}
		return it
	}
	return Item{Title: e.BangumiName}
}

// list reads a feed that is a plain list already in Item's shape, filling in
// the feed's name where the match has no title.
func (c *Client) list(ctx context.Context, name string) ([]Item, error) {
	var raw []struct {
		Item
		BangumiName string `json:"bangumi_name"`
		TMDB        *Item  `json:"tmdb_info"`
		Rank        int    `json:"bangumi_rank"`
	}
	if err := c.get(ctx, name, &raw); err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(raw))
	for _, r := range raw {
		it := r.Item
		if r.TMDB != nil {
			it = *r.TMDB
		}
		if it.Title == "" {
			it.Title = r.BangumiName
		}
		it.Rank = r.Rank
		if it.Title != "" {
			out = append(out, it)
		}
	}
	return out, nil
}

// get reads one feed into v.
func (c *Client) get(ctx context.Context, name string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.Base+strings.TrimPrefix(name, "/"), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "MyDouyin/1 MyEmby")
	resp, err := c.cfg.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("rex: %s: %s", name, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

// RatingText is the rating as the cards show it, "" when the feed has none.
func (i Item) RatingText() string {
	if i.Rating <= 0 {
		return ""
	}
	return strconv.FormatFloat(i.Rating, 'f', 1, 64)
}

// MetaLine is the quiet line under a card's title: the year, the form, and
// how it is rated.
func (i Item) MetaLine() string {
	var parts []string
	if y := i.Year(); y > 0 {
		parts = append(parts, strconv.Itoa(y))
	}
	if i.IsSeries() {
		parts = append(parts, "剧集")
	} else if i.MediaType == "movie" {
		parts = append(parts, "电影")
	}
	if r := i.RatingText(); r != "" {
		parts = append(parts, r+"分")
	}
	return strings.Join(parts, " · ")
}

// DaySchedule is one weekday's line of the schedule.
type DaySchedule struct {
	Day   string
	Items []Item
}

// Days are the week's keys in the order the week runs, 星期一 first.
var Days = []string{"星期一", "星期二", "星期三", "星期四", "星期五", "星期六", "星期日"}

// Week is the whole schedule, every day of it: what 每日播出 shows one day at
// a time, and what its strip counts. One request, however many days are read.
func (c *Client) Week(ctx context.Context) ([]DaySchedule, error) {
	if got, ok := c.fresh("week"); ok {
		return got.([]DaySchedule), nil
	}
	all, err := c.schedule(ctx, "latest.json")
	if err != nil {
		// Today's archive still holds the week, as bangumi.js falls back.
		all, err = c.schedule(ctx, "bangumi_enriched_"+time.Now().Format("20060102")+".json")
		if err != nil {
			return nil, err
		}
	}
	out := make([]DaySchedule, 0, len(Days))
	for _, day := range Days {
		items := all[day]
		for i := range items {
			items[i].Day = day
		}
		out = append(out, DaySchedule{Day: day, Items: items})
	}
	c.keep("week", out, 30*time.Minute)
	return out, nil
}

// Catalog is every title the feeds hold, once each: the ranking, what is
// watched, the season and the four categories, folded together by TMDB id.
// One feed failing leaves it shorter, not broken.
func (c *Client) Catalog(ctx context.Context) ([]Item, error) {
	if got, ok := c.fresh("catalog"); ok {
		return got.([]Item), nil
	}
	names := []string{"latest_bangumi_rank.json", "latest_bangumi_trending.json", "latest_bangumi_seasonal.json",
		"latest_bangumi_cat_tv.json", "latest_bangumi_cat_web.json", "latest_bangumi_cat_movie.json", "latest_bangumi_cat_ova.json"}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var all []Item
	seen := map[int]bool{}
	for _, name := range names {
		name := name
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := c.list(ctx, name)
			if err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, it := range items {
				if it.ID != 0 {
					if seen[it.ID] {
						continue
					}
					seen[it.ID] = true
				}
				all = append(all, it)
			}
		}()
	}
	wg.Wait()
	if len(all) == 0 {
		return nil, fmt.Errorf("rex: no feed answered")
	}
	c.keep("catalog", all, 30*time.Minute)
	return all, nil
}

// TopRated is the catalog by rating, the most voted first among equals.
func (c *Client) TopRated(ctx context.Context, n int) ([]Item, error) {
	all, err := c.Catalog(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(all))
	for _, it := range all {
		if it.Rating > 0 {
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Rating != out[j].Rating {
			return out[i].Rating > out[j].Rating
		}
		return out[i].VoteCount > out[j].VoteCount
	})
	if len(out) > n {
		out = out[:n]
	}
	return out, nil
}

// HiddenGems is the catalog's high scores few have voted on: popularity and
// votes say which are the hits to leave out.
func (c *Client) HiddenGems(ctx context.Context, n int) ([]Item, error) {
	all, err := c.Catalog(ctx)
	if err != nil {
		return nil, err
	}
	var out []Item
	for _, it := range all {
		switch {
		case it.Rating < 8:
		case it.VoteCount > 200:
		case it.Popularity > 60:
		default:
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Rating > out[j].Rating })
	if len(out) > n {
		out = out[:n]
	}
	return out, nil
}

// Newest is the catalog by first air date, the latest first.
func (c *Client) Newest(ctx context.Context, n int) ([]Item, error) {
	all, err := c.Catalog(ctx)
	if err != nil {
		return nil, err
	}
	var out []Item
	for _, it := range all {
		if it.ReleaseDate != "" {
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ReleaseDate > out[j].ReleaseDate })
	if len(out) > n {
		out = out[:n]
	}
	return out, nil
}

// Find searches the catalog by title or original title, in any script.
func (c *Client) Find(ctx context.Context, q string) ([]Item, error) {
	all, err := c.Catalog(ctx)
	if err != nil {
		return nil, err
	}
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return nil, nil
	}
	var out []Item
	for _, it := range all {
		if strings.Contains(strings.ToLower(it.Title), q) || strings.Contains(strings.ToLower(it.OriginalTitle), q) {
			out = append(out, it)
		}
	}
	return out, nil
}

// fresh and keep are the cache behind the derived calls, which read feeds the
// modules already loaded rather than asking again.
func (c *Client) fresh(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if got, ok := c.derived[key]; ok && time.Since(got.at) < got.ttl {
		return got.v, true
	}
	return nil, false
}

func (c *Client) keep(key string, v any, ttl time.Duration) {
	c.mu.Lock()
	if len(c.derived) > 12 {
		clear(c.derived)
	}
	c.derived[key] = derived{v: v, at: time.Now(), ttl: ttl}
	c.mu.Unlock()
}

// Today is this computer's weekday, in the feed's own words: the key the week
// strip and 每日播出 use.
func Today() string {
	switch time.Now().Weekday() {
	case time.Sunday:
		return "星期日"
	case time.Monday:
		return "星期一"
	case time.Tuesday:
		return "星期二"
	case time.Wednesday:
		return "星期三"
	case time.Thursday:
		return "星期四"
	case time.Friday:
		return "星期五"
	}
	return "星期六"
}
