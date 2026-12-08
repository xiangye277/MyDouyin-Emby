package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"douyin/internal/emby"
	"douyin/internal/meta"
	"github.com/egoist/mygo/ui"
)

// aTMDB is a TMDB that answers from one table, and remembers what it was
// asked, so a test can tell a match that started from an id from one that
// searched.
type aTMDB struct {
	srv    *httptest.Server
	asked  []string
	search string
	movie  string
	tv     string
	find   string
}

func newTMDB(t *testing.T) *aTMDB {
	t.Helper()
	f := &aTMDB{
		search: `{"results":[]}`,
		movie:  `{"id":1}`,
		tv:     `{"id":1}`,
		find:   `{"movie_results":[],"tv_results":[]}`,
	}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.asked = append(f.asked, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/3/find/"):
			w.Write([]byte(f.find))
		case strings.HasPrefix(r.URL.Path, "/3/movie/"):
			w.Write([]byte(f.movie))
		case strings.HasPrefix(r.URL.Path, "/3/tv/"):
			w.Write([]byte(f.tv))
		case strings.HasPrefix(r.URL.Path, "/3/search/"):
			w.Write([]byte(f.search))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *aTMDB) client() *meta.Client {
	// The host list is the test's alone: a refusal must be answered by the
	// test, not by the real site.
	return &meta.Client{TMDBKey: "k", TMDBLang: "zh-CN", TMDBHosts: []string{f.srv.URL}}
}

// saw reports whether the path was asked for.
func (f *aTMDB) saw(path string) bool {
	for _, p := range f.asked {
		if p == path {
			return true
		}
	}
	return false
}

const (
	aMovieJSON = `{"id":34019,"title":"隐剑鬼爪","original_title":"隠し剣 鬼の爪",
	  "overview":"幕末，一名剑客的故事。","release_date":"2004-10-30","runtime":132,
	  "vote_average":7.6,"vote_count":120,"imdb_id":"tt0442286",
	  "genres":[{"name":"剧情"}],"production_countries":[{"iso_3166_1":"JP"}],
	  "images":{"logos":[{"file_path":"/zh.png","iso_639_1":"zh","vote_average":2}],
	            "posters":[{"file_path":"/p.jpg","iso_639_1":"zh"}],
	            "backdrops":[{"file_path":"/b.jpg","iso_639_1":null}]}}`
	aSeriesJSON = `{"id":261305,"name":"火旺","original_name":"火旺","first_air_date":"2026-01-01",
	  "number_of_seasons":3,"number_of_episodes":24,"vote_average":8.1,"vote_count":9,
	  "images":{"logos":[{"file_path":"/h.png","iso_639_1":"zh","vote_average":1}]}}`
)

func TestAMatchStartsWithTheServersOwnTMDBID(t *testing.T) {
	f := newTMDB(t)
	f.movie = aMovieJSON
	a, e := signedInEmby(t)
	e.mt = f.client()
	it := emby.Item{ID: "i1", Name: "隐剑鬼爪", Type: "Movie", ProductionYear: 2004,
		ProviderIds: map[string]string{"Tmdb": "34019", "Imdb": "tt0442286"}}
	m, err := a.embyResolve(context.Background(), it)
	if err != nil {
		t.Fatal(err)
	}
	if m == nil || m.TMDB != 34019 {
		t.Fatalf("matched to %+v", m)
	}
	if f.saw("/3/search/multi") {
		t.Fatal("an item the server had an id for was searched for anyway")
	}
	if m.Title != "隐剑鬼爪" || m.Year != 2004 || m.Rating != 7.6 {
		t.Fatalf("read %+v", m)
	}
	if !strings.HasSuffix(m.Logo, "/zh.png") {
		t.Fatalf("the title art is %q, want TMDB's Chinese one", m.Logo)
	}
	if m.Kind != "movie" || m.ItemID != "i1" {
		t.Fatalf("the match says %+v", m)
	}
}

func TestAMatchFallsBackToTheNameAndTheYear(t *testing.T) {
	f := newTMDB(t)
	f.search = `{"results":[
	  {"id":2,"media_type":"movie","title":"隐剑鬼爪","release_date":"1990-01-01"},
	  {"id":34019,"media_type":"movie","title":"隐剑鬼爪","release_date":"2004-10-30"}]}`
	f.movie = aMovieJSON
	a, e := signedInEmby(t)
	e.mt = f.client()
	it := emby.Item{ID: "i2", Name: "隐剑鬼爪", Type: "Movie", ProductionYear: 2004,
		Path: "/media/movie/隐剑鬼爪 (2004)/隐剑鬼爪.2004.strm"}
	m, err := a.embyResolve(context.Background(), it)
	if err != nil {
		t.Fatal(err)
	}
	if m.TMDB != 34019 {
		t.Fatalf("matched to %d, want the 2004 film", m.TMDB)
	}
}

func TestASeriesMatchReadsItsSeasonCount(t *testing.T) {
	f := newTMDB(t)
	f.tv = aSeriesJSON
	a, e := signedInEmby(t)
	e.mt = f.client()
	it := emby.Item{ID: "s1", Name: "火旺", Type: "Series", ProviderIds: map[string]string{"Tmdb": "261305"}}
	m, err := a.embyResolve(context.Background(), it)
	if err != nil {
		t.Fatal(err)
	}
	if m.Kind != "series" || m.Seasons != 3 || m.Episodes != 24 {
		t.Fatalf("read %+v", m)
	}
	if !strings.Contains(embyMatchLine(m), "3 季 24 集") {
		t.Fatalf("the line reads %q", embyMatchLine(m))
	}
}

func TestWithoutAKeyNothingIsLookedUp(t *testing.T) {
	f := newTMDB(t)
	a, e := signedInEmby(t)
	e.mt = &meta.Client{} // no key
	a.embyEnsureMatch(emby.Item{ID: "i3", Name: "隐剑鬼爪", Type: "Movie"})
	if len(e.matchBusy) != 0 {
		t.Fatalf("a look-up started without a key: %v", e.matchBusy)
	}
	if len(f.asked) != 0 {
		t.Fatalf("TMDB was asked without a key: %v", f.asked)
	}
}

func TestAManualMatchIsNotReplaced(t *testing.T) {
	f := newTMDB(t)
	f.movie = aMovieJSON
	a, e := signedInEmby(t)
	e.mt = f.client()
	it := emby.Item{ID: "i4", Name: "隐剑鬼爪", Type: "Movie"}
	w := &meta.Work{Kind: meta.KindMovie, TMDB: 999, Title: "我选的"}
	a.embyBindMatch(it, w)
	got, ok := e.matches.get("i4")
	if !ok || !got.Manual || got.TMDB != 999 {
		t.Fatalf("the manual match is %+v", got)
	}
	a.embyEnsureMatch(it) // an automatic one would look 隐剑鬼爪 up again
	if len(e.matchBusy) != 0 {
		t.Fatal("a match the viewer chose was looked up again")
	}
	if len(f.asked) != 0 {
		t.Fatalf("TMDB was asked although a match was chosen: %v", f.asked)
	}
}

func TestMatchesAreKeptBetweenLaunches(t *testing.T) {
	file := filepath.Join(t.TempDir(), "emby-matches.json")
	ms := newEmbyMatches(file)
	ms.set(&embyMatch{ItemID: "i1", Kind: "movie", TMDB: 34019, Title: "隐剑鬼爪",
		Year: 2004, Rating: 7.6, Genres: []string{"剧情"}, At: time.Now()})
	ms.set(&embyMatch{ItemID: "s1", Kind: "series", TMDB: 261305, Title: "火旺", Seasons: 3})
	ms.save()

	back := newEmbyMatches(file)
	got, ok := back.get("i1")
	if !ok || got.TMDB != 34019 || got.Title != "隐剑鬼爪" || len(got.Genres) != 1 {
		t.Fatalf("the film came back as %+v", got)
	}
	if s, ok := back.get("s1"); !ok || s.Kind != "series" || s.Seasons != 3 {
		t.Fatalf("the series came back as %+v", s)
	}
	if _, ok := back.get("nope"); ok {
		t.Fatal("a match nobody made came back")
	}
}

func TestThePagePrefersTheServersOwnWordsAndFallsBackToTMDB(t *testing.T) {
	it := emby.Item{Name: "隐剑鬼爪", Overview: "", Genres: nil, ProductionYear: 0, CommunityRating: 0}
	m := &embyMatch{TMDB: 34019, Title: "隐剑鬼爪", Overview: "幕末。", Year: 2004,
		Rating: 7.6, Genres: []string{"剧情"}, Logo: "https://image.tmdb.org/t/p/w500/zh.png"}
	if got := embyTitleOf(it, m); got != "隐剑鬼爪" {
		t.Fatalf("the title is %q", got)
	}
	// A name in another script is replaced by TMDB's Chinese one; a Chinese
	// name of the server's is kept, because the library's lists use it.
	en := emby.Item{Name: "The Hidden Blade"}
	if got := embyTitleOf(en, m); got != "隐剑鬼爪" {
		t.Fatalf("an English name stayed %q", got)
	}
	zh := emby.Item{Name: "隐剑鬼爪(2004)"}
	if got := embyTitleOf(zh, m); got != "隐剑鬼爪(2004)" {
		t.Fatalf("a Chinese name became %q", got)
	}
	if got := embyOverviewOf(it, m); got != "幕末。" {
		t.Fatalf("the synopsis is %q", got)
	}
	if got := embyMatchGenres(it, m); len(got) != 1 || got[0] != "剧情" {
		t.Fatalf("the genres are %v", got)
	}
	if got := embyYearOf(it, m); got != 2004 {
		t.Fatalf("the year is %d", got)
	}
	if got := embyRatingOf(it, m); got != 7.6 {
		t.Fatalf("the score is %v", got)
	}
	// What the server has wins, so the page never contradicts the library.
	it.Overview, it.Genres, it.ProductionYear, it.CommunityRating = "服务器简介", []string{"动作"}, 2005, 8.2
	if got := embyOverviewOf(it, m); got != "服务器简介" {
		t.Fatalf("the synopsis is %q, want the server's", got)
	}
	if got := embyYearOf(it, m); got != 2005 {
		t.Fatalf("the year is %d, want the server's", got)
	}
	if got := embyRatingOf(it, m); got != 8.2 {
		t.Fatalf("the score is %v, want the server's", got)
	}
}

func TestAnEpisodesMatchBelongsToItsSeries(t *testing.T) {
	it := emby.Item{ID: "e5", Type: "Episode", SeriesID: "s1", SeriesName: "火旺"}
	if got := embyMatchID(it); got != "s1" {
		t.Fatalf("an episode is matched by %q, want its series", got)
	}
	if got := embyMatchID(emby.Item{ID: "m1", Type: "Movie"}); got != "m1" {
		t.Fatalf("a film is matched by %q", got)
	}
}

func TestAProvidersIDIsReadWhateverTheCase(t *testing.T) {
	it := emby.Item{ProviderIds: map[string]string{"tmdb": "34019", "IMDB": "tt0442286"}}
	if got := it.Provider("Tmdb"); got != "34019" {
		t.Fatalf("Tmdb read as %q", got)
	}
	if got := it.Provider("imbd"); got != "" {
		t.Fatalf("a site it does not name read as %q", got)
	}
	if got := atoiSafe(" 34019 "); got != 34019 {
		t.Fatalf("an id with spaces read as %d", got)
	}
	if got := atoiSafe("34O19"); got != 0 {
		t.Fatalf("an id with a letter read as %d", got)
	}
}

// The page draws what the match brought, and says so where a viewer can change
// it.
func TestTheDetailPageDrawsTheMatchAndItsStills(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 32)
	a.mode = modeEmby
	e.mt = &meta.Client{TMDBKey: "k"}
	e.matches.set(&embyMatch{ItemID: "i1", Kind: "movie", TMDB: 34019, Title: "隐剑鬼爪",
		Year: 2004, Rating: 7.6, Genres: []string{"剧情"}, Logo: "https://image.tmdb.org/t/p/w500/zh.png"})
	e.gallery["34019"] = []meta.TMDBImage{{URL: "https://image.tmdb.org/t/p/w1280/s1.jpg", Width: 1920, Height: 1080}}
	e.detail = embyDetail{item: film(), loaded: true}

	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1280, 900).Children(func() { a.embyDetailView(c) })
	}, 1280, 900, ui.TesterOptions{})
	tt.Frame()
	if !tt.HasText("TMDB 34019") {
		t.Fatalf("the page does not say what it was matched to: %q", tt.Texts())
	}
	if !tt.HasText("更改") || !tt.HasText("取消匹配") {
		t.Fatalf("the page offers no way to change the match: %q", tt.Texts())
	}
	if _, ok := tt.Find("剧照"); !ok {
		t.Fatalf("the page draws no stills row: %q", tt.Texts())
	}
}

func TestWithoutAKeyThePageSaysWhatAKeyWouldAdd(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 32)
	a.mode = modeEmby
	e.mt = &meta.Client{}
	e.detail = embyDetail{item: film(), loaded: true}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1280, 900).Children(func() { a.embyDetailView(c) })
	}, 1280, 900, ui.TesterOptions{})
	tt.Frame()
	if !tt.HasText("API 密钥") {
		t.Fatalf("the page says nothing about the key: %q", tt.Texts())
	}
	if _, ok := tt.Find("剧照"); ok {
		t.Fatalf("a stills row was drawn without a key: %q", tt.Texts())
	}
}

func TestSavingAKeyMakesEveryFilmLookAgain(t *testing.T) {
	a, e := signedInEmby(t)
	e.mt = &meta.Client{}
	e.matches.set(&embyMatch{ItemID: "i1", TMDB: 1})
	e.tmdbUsed = ""
	a.embyTMDBKey = "new-key"
	a.embyApplySources()
	if _, ok := e.matches.get("i1"); ok {
		t.Fatal("a match found with the old key survived the new one")
	}
	if !e.mt.TMDBReady() {
		t.Fatal("the client was not rebuilt with the new key")
	}
}

// The key a viewer types is what the client is built with: this is the flow
// they take, end to end.
func TestTheKeyTypedInTheSettingsIsTheOneTMDBIsCalledWith(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 32)
	a.mode = modeEmby
	e.mt = &meta.Client{}

	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1100, 900).Children(func() { a.embySourcesSettings(c) })
	}, 1100, 900, ui.TesterOptions{})
	tt.Frame()
	if !tt.HasText("TMDB API Key") {
		t.Fatalf("the settings do not ask for a key: %q", tt.Texts())
	}
	if !tt.HasText("保存并识别") {
		t.Fatalf("the settings have no way to save the key: %q", tt.Texts())
	}
	// The field sits under its label, 36 pt tall: click where a viewer would.
	lbl, ok := tt.Find("TMDB API Key")
	if !ok {
		t.Fatal("the key's label is not on screen")
	}
	tt.ClickAt(lbl.X+lbl.W/2, lbl.Y+36) // the field's own middle
	tt.Frame()
	tt.Type("my-key-123")
	tt.Frame()
	if a.embyTMDBKey != "my-key-123" {
		t.Fatalf("the field holds %q after typing into it", a.embyTMDBKey)
	}
	if err := tt.Click("保存并识别"); err != nil {
		t.Fatalf("保存并识别 is not clickable: %v", err)
	}
	tt.Frame()
	if !e.mt.TMDBReady() {
		t.Fatalf("TMDB was not given the key: %q", e.mt.TMDBKey)
	}
}

// A key in the settings file must reach the client: it is the only way the
// page's matching ever runs for a viewer who filled it in once.
func TestAKeyInTheSettingsFileReachesTheClient(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")
	body := `{"embyTmdbKey":"saved-key","embyTmdbLang":"zh-TW","embyDouban":true,
	  "embyShooter":true,"embyFfmpeg":true,"embyBoard":"{\"sections\":[]}",
	  "emby":{"serverUrl":"http://127.0.0.1:9","userName":"alice"}}`
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.cacheDir = dir
	a.loadSettings(file)
	if a.embyTMDBKey != "saved-key" {
		t.Fatalf("the key read as %q", a.embyTMDBKey)
	}
	if a.embyTMDBLang != "zh-TW" || !a.embyDouban || !a.embyShooter || !a.embyFFmpeg {
		t.Fatalf("the switches read as %q %v %v %v", a.embyTMDBLang, a.embyDouban, a.embyShooter, a.embyFFmpeg)
	}
	if a.embyBoardSaved == "" {
		t.Fatal("the board did not come back")
	}
	e := a.ensureEmby()
	if !e.mt.TMDBReady() {
		t.Fatal("the client has no key after loading the settings")
	}
	// And it goes back out the same way, so a save never loses it.
	if got := a.current().EmbyTMDBKey; got != "saved-key" {
		t.Fatalf("the settings would save %q", got)
	}
}
