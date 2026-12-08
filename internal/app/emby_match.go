package app

// TMDB is where a film's Chinese name, its title art, its stills and its
// episode list come from when the server's own scraper has none. A match is
// kept per item, so a page opens instantly the second time and the same film
// is never looked up twice.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"douyin/internal/emby"
	"douyin/internal/meta"
)

// embyMatch is one item's TMDB entry: the work, and what the page draws from
// it. Manual marks a match the viewer chose, which an automatic one never
// replaces.
type embyMatch struct {
	ItemID   string    `json:"item"`
	Kind     string    `json:"kind"` // "movie" or "series"
	TMDB     int64     `json:"tmdb"`
	IMDb     string    `json:"imdb,omitempty"`
	Title    string    `json:"title,omitempty"`
	Original string    `json:"original,omitempty"`
	Overview string    `json:"overview,omitempty"`
	Year     int       `json:"year,omitempty"`
	Rating   float64   `json:"rating,omitempty"`
	Votes    int       `json:"votes,omitempty"`
	Genres   []string  `json:"genres,omitempty"`
	Poster   string    `json:"poster,omitempty"`
	Backdrop string    `json:"backdrop,omitempty"`
	Logo     string    `json:"logo,omitempty"`
	Seasons  int       `json:"seasons,omitempty"`
	Episodes int       `json:"episodes,omitempty"`
	Manual   bool      `json:"manual,omitempty"`
	At       time.Time `json:"at"`

	// Detail is the whole TMDB entry — the cast and the crew, the tagline,
	// the certificate, the budget, the trailer and what it resembles — kept
	// with the match so the page opens with everything it draws and asks
	// for none of it twice.
	Detail *meta.Work `json:"detail,omitempty"`
	// V is the shape Detail was written with. A match from an older build is
	// read again in the background, so a newer page never draws half of it.
	V int `json:"v,omitempty"`
}

// embyMatchV is the shape of a match this build writes. Raising it makes
// every kept match read its entry again, which is how a page gains a new
// field without throwing the match away.
const embyMatchV = 2

// kind is the work's kind as TMDB names it.
func (m *embyMatch) kind() meta.Kind {
	if m != nil && m.Kind == "series" {
		return meta.KindSeries
	}
	return meta.KindMovie
}

// embyMatches is every match, kept beside the settings.
type embyMatches struct {
	mu    sync.Mutex
	m     map[string]*embyMatch
	file  string
	dirty bool
}

func newEmbyMatches(file string) *embyMatches {
	ms := &embyMatches{m: map[string]*embyMatch{}, file: file}
	ms.load()
	return ms
}

func (ms *embyMatches) load() {
	if ms == nil || ms.file == "" {
		return
	}
	data, err := os.ReadFile(ms.file)
	if err != nil {
		return
	}
	var list struct {
		Matches []embyMatch `json:"matches"`
	}
	if json.Unmarshal(data, &list) != nil {
		return
	}
	for i := range list.Matches {
		m := list.Matches[i]
		if m.ItemID != "" && m.TMDB != 0 {
			ms.m[m.ItemID] = &m
		}
	}
}

// save writes the matches out.
func (ms *embyMatches) save() {
	if ms == nil || ms.file == "" {
		return
	}
	ms.mu.Lock()
	list := make([]embyMatch, 0, len(ms.m))
	for _, m := range ms.m {
		list = append(list, *m)
	}
	ms.dirty = false
	ms.mu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i].ItemID < list[j].ItemID })
	data := struct {
		Matches []embyMatch `json:"matches"`
	}{list}
	blob, err := json.MarshalIndent(data, "", " ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(ms.file), 0o755); err != nil {
		return
	}
	tmp := ms.file + ".tmp"
	if os.WriteFile(tmp, blob, 0o644) == nil {
		os.Rename(tmp, ms.file)
	}
}

func (ms *embyMatches) get(id string) (*embyMatch, bool) {
	if ms == nil || id == "" {
		return nil, false
	}
	ms.mu.Lock()
	defer ms.mu.Unlock()
	m, ok := ms.m[id]
	if !ok {
		return nil, false
	}
	cp := *m
	return &cp, true
}

func (ms *embyMatches) set(m *embyMatch) {
	if ms == nil || m == nil || m.ItemID == "" {
		return
	}
	ms.mu.Lock()
	ms.m[m.ItemID] = m
	ms.dirty = true
	ms.mu.Unlock()
}

// clear forgets every match, for a key that changed or a library re-scanned.
func (ms *embyMatches) clear() {
	if ms == nil {
		return
	}
	ms.mu.Lock()
	ms.m = map[string]*embyMatch{}
	ms.dirty = true
	ms.mu.Unlock()
	ms.save()
}

func (ms *embyMatches) drop(id string) {
	if ms == nil {
		return
	}
	ms.mu.Lock()
	delete(ms.m, id)
	ms.dirty = true
	ms.mu.Unlock()
}

// --- what a page asks of a match ---

// embyMatchFor is what is known of it, nil when nothing is.
func (a *app) embyMatchFor(it emby.Item) *embyMatch {
	e := a.emby
	if e == nil || e.matches == nil || it.ID == "" {
		return nil
	}
	if m, ok := e.matches.get(it.ID); ok {
		return m
	}
	return nil
}

// embyMatchable is whether TMDB has anything to say about it: a film, a
// series, or an episode whose series it is.
func embyMatchable(it emby.Item) bool {
	switch it.Type {
	case "Movie", "Series", "Episode":
		return true
	}
	return false
}

// embyMatchID is the item a match belongs to: an episode is matched by its
// series, so every episode of one show shares the answer.
func embyMatchID(it emby.Item) string {
	if it.Type == "Episode" && it.SeriesID != "" {
		return it.SeriesID
	}
	return it.ID
}

// embyEnsureMatch looks the item up once, if a key is set and nothing is known
// yet. It is safe to call on every frame: a match under way is not asked for
// twice, and one that failed is not retried until the viewer asks.
func (a *app) embyEnsureMatch(it emby.Item) {
	e := a.emby
	if e == nil || e.mt == nil || !e.mt.TMDBReady() || !embyMatchable(it) {
		return
	}
	id := embyMatchID(it)
	if id == "" {
		return
	}
	mt := e.mt
	old, known := e.matches.get(id)
	if known && old.V >= embyMatchV {
		return
	}
	if e.matchBusy[id] || e.matchFailed[id] {
		return
	}
	if e.matchBusy == nil {
		e.matchBusy = map[string]bool{}
	}
	e.matchBusy[id] = true
	target := it
	if it.Type == "Episode" {
		target = emby.Item{ID: id, Type: "Series", Name: it.SeriesName, ProductionYear: 0}
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		var (
			m   *embyMatch
			err error
		)
		if known && old.TMDB > 0 {
			// The film is already known: read its entry again, which is
			// exact, and keep what the viewer chose about the match.
			var w *meta.Work
			if w, err = mt.TMDBWork(ctx, old.kind(), old.TMDB); err == nil && w != nil {
				m = embyMatchOf(w, it)
				m.Manual = old.Manual
			}
		} else {
			m, err = a.embyResolve(ctx, target)
		}
		a.post(func() {
			delete(e.matchBusy, id)
			if err != nil || m == nil {
				// A match that is merely out of date keeps drawing: the old
				// one is still true, it just knows less. It is not asked for
				// again either — a page that retried every frame would call
				// the providers forever, and the key being changed is what
				// makes it look again.
				if e.matchFailed == nil {
					e.matchFailed = map[string]bool{}
				}
				e.matchFailed[id] = true
				if err != nil && e.matchErr == "" {
					e.matchErr = err.Error()
				}
				return
			}
			e.matches.set(m)
			e.matches.save()
		})
	}()
}

// embyResolve finds the work for it: the server's own TMDB or IMDb id when it
// has one, which is exact, and a search by name when it has not.
func (a *app) embyResolve(ctx context.Context, it emby.Item) (*embyMatch, error) {
	e := a.emby
	mt := e.mt
	if mt == nil {
		return nil, meta.ErrNoKey
	}
	kind := meta.KindMovie
	if it.Type == "Series" {
		kind = meta.KindSeries
	}
	// 1. The server named the id: no search, no guessing.
	if id := atoiSafe(it.Provider("Tmdb")); id > 0 {
		if w, err := mt.TMDBWork(ctx, kind, id); err == nil {
			return embyMatchOf(w, it), nil
		}
	}
	// 2. An IMDb or TVDB id resolves exactly through TMDB's find index.
	if imdb := it.Provider("Imdb"); imdb != "" {
		if w, err := mt.TMDBFind(ctx, "imdb_id", imdb); err == nil {
			return embyMatchOf(w, it), nil
		}
	}
	if tvdb := it.Provider("Tvdb"); tvdb != "" && kind == meta.KindSeries {
		if w, err := mt.TMDBFind(ctx, "tvdb_id", tvdb); err == nil {
			return embyMatchOf(w, it), nil
		}
	}
	// 3. The name: the folder's, then the server's own title.
	names := []string{}
	if it.Path != "" {
		base := filepath.Base(strings.TrimSuffix(it.Path, filepath.Ext(it.Path)))
		names = append(names, base)
		if dir := filepath.Base(filepath.Dir(it.Path)); dir != "" && dir != "." {
			names = append(names, dir)
		}
	}
	names = append(names, it.Name)
	for _, name := range names {
		if strings.TrimSpace(name) == "" {
			continue
		}
		w, err := mt.Resolve(ctx, name, it.ProductionYear, kind)
		if err == nil && w != nil {
			return embyMatchOf(w, it), nil
		}
	}
	return nil, meta.ErrNotFound
}

// embyMatchOf turns a resolved work into the match an item keeps.
func embyMatchOf(w *meta.Work, it emby.Item) *embyMatch {
	if w == nil {
		return nil
	}
	m := &embyMatch{
		ItemID: embyMatchID(it), TMDB: w.TMDB, IMDb: w.IMDb,
		Title: w.Title, Original: w.OriginalTitle, Overview: w.Overview,
		Year: w.Year, Rating: w.Rating, Votes: w.Votes, Genres: w.Genres,
		Poster: w.Poster, Backdrop: w.Backdrop, Logo: w.Logo,
		Seasons: w.Seasons, Episodes: w.Episodes, At: time.Now(),
		Detail: w, V: embyMatchV,
	}
	if w.Kind == meta.KindSeries {
		m.Kind = "series"
	} else {
		m.Kind = "movie"
	}
	return m
}

// embyBindMatch binds a work the viewer picked, which an automatic match never
// replaces: a wrong guess is corrected once and stays corrected.
func (a *app) embyBindMatch(it emby.Item, w *meta.Work) {
	e := a.emby
	if e == nil || w == nil {
		return
	}
	m := embyMatchOf(w, it)
	if m == nil {
		return
	}
	m.Manual = true
	e.matches.set(m)
	e.matches.save()
	if e.matchFailed != nil {
		delete(e.matchFailed, m.ItemID)
	}
	e.matchErr = ""
}

// embyUnbindMatch forgets a match, so the next look searches again.
func (a *app) embyUnbindMatch(it emby.Item) {
	e := a.emby
	if e == nil || e.matches == nil {
		return
	}
	id := embyMatchID(it)
	e.matches.drop(id)
	e.matches.save()
	if e.matchFailed != nil {
		delete(e.matchFailed, id)
	}
	e.matchErr = ""
	a.embyEnsureMatch(it)
}

// atoiSafe reads an id the server sends as a string.
func atoiSafe(s string) int64 {
	var n int64
	for _, r := range strings.TrimSpace(s) {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int64(r-'0')
		if n > 1<<40 {
			return 0
		}
	}
	return n
}

// --- the values a page draws ---

// embyTitleOf is what the page calls it: the server's own name, which the
// library's lists use too, unless TMDB has a Chinese name and the server's is
// in another script — which is the case the match exists for.
func embyTitleOf(it emby.Item, m *embyMatch) string {
	name := embyItemTitle(it)
	if m == nil || m.Title == "" {
		return name
	}
	if name == "" {
		return m.Title
	}
	if hasHanText(m.Title) && !hasHanText(name) {
		return m.Title
	}
	return name
}

// hasHanText reports whether s holds Chinese characters: a name in another
// script is what a Chinese viewer cannot read.
func hasHanText(s string) bool {
	for _, r := range s {
		if r >= 0x4E00 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

// embyOverviewOf is the synopsis: the server's, which is the library's own
// words, and TMDB's where the server has none.
func embyOverviewOf(it emby.Item, m *embyMatch) string {
	if strings.TrimSpace(it.Overview) != "" {
		return it.Overview
	}
	if m != nil {
		return m.Overview
	}
	return ""
}

// embyMatchGenres is the genres, in Chinese where TMDB has them and the server
// has none.
func embyMatchGenres(it emby.Item, m *embyMatch) []string {
	if len(it.Genres) > 0 {
		return it.Genres
	}
	if m != nil {
		return m.Genres
	}
	return nil
}

// embyYearOf is the year the film was made.
func embyYearOf(it emby.Item, m *embyMatch) int {
	if it.ProductionYear > 0 {
		return it.ProductionYear
	}
	if m != nil {
		return m.Year
	}
	return 0
}

// embyRatingOf is the audience's score, the server's when it has one.
func embyRatingOf(it emby.Item, m *embyMatch) float64 {
	if it.CommunityRating > 0 {
		return it.CommunityRating
	}
	if m != nil {
		return m.Rating
	}
	return 0
}

// embyLogoURL is the title art: TMDB's, which is often in Chinese, else the
// server's own.
func (a *app) embyLogoURL(e *embyApp, it emby.Item, m *embyMatch) string {
	if m != nil && m.Logo != "" {
		return m.Logo
	}
	if e == nil || e.svc == nil {
		return ""
	}
	return e.svc.ImageURL(it, "logo", embyArtLogoEdge)
}

// embyBackdropURL is the still behind the page: TMDB's, else the server's.
func (a *app) embyBackdropURL(e *embyApp, it emby.Item, m *embyMatch) string {
	if e != nil && e.svc != nil {
		if url := e.svc.ImageURL(it, "backdrop", embyHeroWidth); url != "" {
			return url
		}
	}
	if m != nil {
		return m.Backdrop
	}
	return ""
}

// embyPosterURL is the poster: the server's own, which is the Chinese cover,
// else TMDB's.
func (a *app) embyPosterURL(e *embyApp, it emby.Item, m *embyMatch) string {
	if e != nil && e.svc != nil {
		if url := e.svc.ImageURL(it, "primary", 420); url != "" {
			return url
		}
	}
	if m != nil {
		return m.Poster
	}
	return ""
}
