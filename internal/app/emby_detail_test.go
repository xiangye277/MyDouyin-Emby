package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"douyin/internal/emby"
	"douyin/internal/meta"
	"github.com/egoist/mygo/ui"
)

// TestACardNamesAnEpisodeByItsSeries: a shelf of 接下来 is a shelf of shows, so
// a card says the show's name and, beside it, only the episode's number.
func TestACardNamesAnEpisodeByItsSeries(t *testing.T) {
	ep := emby.Item{Type: "Episode", Name: "双帝之战", SeriesName: "隐剑鬼爪",
		ParentIndexNumber: 1, IndexNumber: 7}
	if got := embyItemTitle(ep); got != "隐剑鬼爪" {
		t.Errorf("an episode's card says %q, want its series", got)
	}
	if got := embyItemLabel(ep); got != "S01E07" {
		t.Errorf("the label beside it says %q, want the number alone", got)
	}
	movie := emby.Item{Type: "Movie", Name: "隐剑鬼爪", ProductionYear: 2004}
	if got := embyItemTitle(movie); got != "隐剑鬼爪" {
		t.Errorf("a film's card says %q", got)
	}
	if got := embyItemLabel(movie); got != "2004" {
		t.Errorf("a film's label says %q", got)
	}
}

// TestNoTitleGluesAnEpisodeToItsShow: the join used to be made inside the title
// function, so it came back on every page that named the work — the banner art,
// the top bar, the player. A name is the show's; the episode is a fact beside it.
func TestNoTitleGluesAnEpisodeToItsShow(t *testing.T) {
	ep := emby.Item{Type: "Episode", Name: "双帝之战", SeriesName: "隐剑鬼爪",
		ParentIndexNumber: 1, IndexNumber: 7, ProductionYear: 2004}
	m := &embyMatch{ItemID: "s1", Kind: "series", TMDB: 1, Title: "隐剑鬼爪"}

	// What the work is called at every place that names it.
	for _, got := range []string{
		embyItemTitle(ep),
		embyTitleOf(ep, m),
		embyTitleOf(ep, nil),
	} {
		if strings.Contains(got, "·") || strings.Contains(got, "双帝之战") {
			t.Errorf("a title still glues the episode on: %q", got)
		}
		if got != "隐剑鬼爪" {
			t.Errorf("an episode is titled %q, want its show", got)
		}
	}
	// And the facts it lost are still said, one line down.
	if line := embyEpisodeLine(ep); !strings.Contains(line, "第 7 集") || !strings.Contains(line, "双帝之战") {
		t.Errorf("the episode line is %q, want the number and the name", line)
	}
	if meta := embyDetailMetaLine(ep, m); !strings.HasPrefix(meta, "第 7 集") {
		t.Errorf("the meta line leads with %q, want the episode", meta)
	}
}

// TestAPlayersLineDoesNotRepeatTheShow: the player's heading is the show's name,
// so its second line carries the number and nothing that names the show again.
func TestAPlayersLineDoesNotRepeatTheShow(t *testing.T) {
	ep := emby.Item{Type: "Episode", Name: "双帝之战", SeriesName: "隐剑鬼爪",
		ParentIndexNumber: 1, IndexNumber: 7}
	if label := embyItemLabel(ep); strings.Contains(label, "隐剑鬼爪") {
		t.Fatalf("the player's second line repeats the show: %q", label)
	}
}

// aDetailedMatch is a match as this build writes one: the flat fields the line
// needs, and the whole entry the page draws.
func aDetailedMatch() *embyMatch {
	w := &meta.Work{
		Kind: meta.KindMovie, TMDB: 34019, IMDb: "tt0442286",
		Title: "隐剑鬼爪", OriginalTitle: "隠し剣 鬼の爪", Year: 2004,
		Overview: "幕末，一名剑客的故事。", Tagline: "刀是最后的答案。",
		Status: "Released", Certification: "PG-13",
		Genres: []string{"剧情", "动作"},
		Rating: 7.6, Votes: 12_345,
		Runtime:   132 * time.Minute,
		Languages: []string{"Japanese"}, CountryNames: []string{"Japan"},
		Companies: []string{"松竹"}, Keywords: []string{"武士", "幕末"},
		Directors: []string{"山田洋次"}, Writers: []string{"朝间义隆"},
		Cast: []meta.Credit{
			{Name: "永濑正敏", Role: "片桐宗藏", Photo: "https://image.tmdb.org/t/p/w185/a.jpg"},
			{Name: "松隆子", Role: "绢"},
		},
		Budget: 1_200_000_000, Revenue: 45_000_000,
		Trailer:  "https://www.youtube.com/watch?v=abc",
		FirstAir: time.Date(2004, 10, 30, 0, 0, 0, 0, time.Local),
	}
	m := embyMatch{ItemID: "i1", Kind: "movie", TMDB: w.TMDB, IMDb: w.IMDb,
		Title: w.Title, Year: w.Year, Rating: w.Rating, Votes: w.Votes,
		Genres: w.Genres, Overview: w.Overview, Detail: w, V: embyMatchV}
	return &m
}

// TestThePageDrawsWhatTMDBKnows: a page says the tagline, who made it, who is
// in it and as whom, and every fact the entry holds, rather than a poster and
// a paragraph.
func TestThePageDrawsWhatTMDBKnows(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 32)
	a.mode = modeEmby
	e.mt = &meta.Client{TMDBKey: "k"}
	m := aDetailedMatch()
	e.matches.set(m)
	e.detail = embyDetail{item: film(), loaded: true}

	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1280, 2400).Background(ui.RGB(0, 0, 0)).Children(func() { a.embyDetailView(c) })
	}, 1280, 2400, ui.TesterOptions{})
	tt.Frame()

	texts := tt.Texts()
	for _, want := range []string{
		"刀是最后的答案。",     // the tagline
		"山田洋次",         // the director
		"朝间义隆",         // the writer
		"永濑正敏", "片桐宗藏", // the cast, and the part
		"松隆子",
		"PG-13", // the certificate
		"武士",    // a keyword
		"详细信息",  // the grid
		"原始片名", "隠し剣 鬼の爪",
		"上映日期", "2004 年 10 月 30 日",
		"片长", "2 小时 12 分",
		"国家/地区", "日本",
		"制作公司", "松竹",
		"预算", "12 亿美元",
		"票房", "4500 万美元",
		"评分人数", "12345 人",
		"IMDb", "tt0442286",
		"主演", "2 位",
		"预告片",
	} {
		if !hasAmong(texts, want) {
			t.Errorf("the page does not show %q", want)
		}
	}
}

// TestAnOldMatchReadsItsEntryAgain: a match kept by a build that knew less is
// read again by its id — never searched for again — and what the viewer chose
// about it stays chosen.
func TestAnOldMatchReadsItsEntryAgain(t *testing.T) {
	f := newTMDB(t)
	f.movie = aMovieJSON
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 32)
	e.mt = f.client()
	e.matches.set(&embyMatch{ItemID: "i1", Kind: "movie", TMDB: 34019, Title: "隐剑鬼爪", Manual: true})
	it := emby.Item{ID: "i1", Name: "隐剑鬼爪", Type: "Movie", ProductionYear: 2004}
	a.embyEnsureMatch(it)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(10 * time.Millisecond):
		}
		if m, ok := e.matches.get("i1"); ok && m.Detail != nil {
			break
		}
	}
	m, _ := e.matches.get("i1")
	if m.Detail == nil || m.Detail.TMDB != 34019 {
		t.Fatalf("the match was not read again: %+v", m)
	}
	if !m.Manual {
		t.Fatal("a match the viewer chose was made automatic again")
	}
	if f.saw("/3/search/multi") {
		t.Fatal("a known film was searched for instead of read by its id")
	}
	if m.Detail == nil || m.Detail.Overview == "" {
		t.Fatal("the entry came back without its synopsis")
	}
}

// TestAFreshMatchIsTheOneThePageDraws: a match this build wrote is not asked
// for again on every frame.
func TestAFreshMatchIsNotAskedForAgain(t *testing.T) {
	f := newTMDB(t)
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 8)
	e.mt = f.client()
	e.matches.set(aDetailedMatch())
	a.embyEnsureMatch(emby.Item{ID: "i1", Name: "隐剑鬼爪", Type: "Movie"})
	for len(a.posted) > 0 {
		(<-a.posted)()
	}
	if len(f.asked) != 0 {
		t.Fatalf("a current match was looked up again: %v", f.asked)
	}
}

// TestAnEpisodeIsMatchedByItsShow: the page of an episode draws the show's
// entry, since that is the entry TMDB has.
func TestAnEpisodeIsMatchedByItsShow(t *testing.T) {
	m := aDetailedMatch()
	m.ItemID = "s1"
	if got := embyMatchID(emby.Item{ID: "e9", Type: "Episode", SeriesID: "s1"}); got != "s1" {
		t.Fatalf("an episode's match key is %q", got)
	}
	if !strings.HasPrefix(m.Title, "隐剑") {
		t.Fatal("the fixture is not the film it says")
	}
}

// TestAMatchThatCannotBeRefreshedIsNotAskedForEveryFrame: a page draws on every
// frame, so what it asks for is asked once. A refresh that fails is remembered
// as failed, and the film keeps drawing the match it has.
func TestAMatchThatCannotBeRefreshedIsNotAskedForEveryFrame(t *testing.T) {
	var asked int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 32)
	e.mt = &meta.Client{TMDBKey: "k", TMDBHosts: []string{srv.URL}}
	old := aDetailedMatch()
	old.V = 0 // written by a build that kept less
	e.matches.set(old)
	it := emby.Item{ID: "i1", Name: "隐剑鬼爪", Type: "Movie"}

	a.embyEnsureMatch(it)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !e.matchFailed["i1"] {
		select {
		case fn := <-a.posted:
			fn()
		case <-time.After(10 * time.Millisecond):
		}
	}
	if !e.matchFailed["i1"] {
		t.Fatal("a failed refresh was not remembered")
	}
	was := asked
	for i := 0; i < 5; i++ {
		a.embyEnsureMatch(it)
		for len(a.posted) > 0 {
			(<-a.posted)()
		}
	}
	if asked != was {
		t.Fatalf("the provider was asked %d times after the failure, want none", asked-was)
	}
	if m, ok := e.matches.get("i1"); !ok || m.Detail == nil {
		t.Fatal("the match the page draws was thrown away")
	}
}

// TestAnEpisodesPageNamesItsShowOnThePage: the page a shelf of 接下来 opens is
// the show's page. Its banner says the show's name once — not that name with
// the episode's glued after it — and the episode is said underneath.
func TestAnEpisodesPageNamesItsShowOnThePage(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 32)
	a.mode = modeEmby
	ep := emby.Item{ID: "e7", Type: "Episode", Name: "双帝之战", SeriesName: "隐剑鬼爪",
		SeriesID: "s1", ParentIndexNumber: 1, IndexNumber: 7, ProductionYear: 2004}
	e.detail = embyDetail{item: ep, loaded: true}

	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1280, 1600).Background(ui.RGB(0, 0, 0)).Children(func() { a.embyDetailView(c) })
	}, 1280, 1600, ui.TesterOptions{})
	tt.Frame()

	texts := tt.Texts()
	var titled bool
	for _, s := range texts {
		if strings.Contains(s, "隐剑鬼爪 · ") {
			t.Fatalf("the page still glues the episode onto the name: %q", s)
		}
		if s == "隐剑鬼爪" {
			titled = true
		}
	}
	if !titled {
		t.Fatalf("the page does not name the show: %q", texts)
	}
	// The episode is still on the page, one line down.
	if !hasAmong(texts, "第 7 集") {
		t.Errorf("the page does not say which episode it is: %q", texts)
	}
}
