package app

import (
	"strconv"
	"testing"
	"time"

	"douyin/internal/emby"
	"douyin/internal/rex"
	"github.com/egoist/mygo/ui"
)

// TestEmbyDragRowPullsTheShelf: the rows have no bar; the pointer pulls them
// sideways, and a pull that began on a card opens nothing.
func TestEmbyDragRowPullsTheShelf(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.mode = modeEmby
	e := a.ensureEmby()
	e.rows = map[string]*embyRow{}
	opens := 0
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(600, 240).Children(func() {
			a.embyDragRow(c, "row", 10, 140, 220, 12, func(i int, row *embyRow) ui.Element {
				b := ui.ButtonBase(c.Key("card:"+strconv.Itoa(i))).Size(140, 200).Center().Label("卡片")
				b.Children(func() { ui.Text(c, "卡片 "+strconv.Itoa(i)).FontSize(12) })
				row.attach(b, 150)
				if b.Clicked() {
					opens++
				}
				return b
			})
		})
	}, 600, 240, ui.TesterOptions{})
	tt.Frame()
	r, ok := tt.Find("卡片 1")
	if !ok {
		t.Fatalf("no cards: %q", tt.Texts())
	}
	x, y := r.X+r.W/2, r.Y+r.H/2

	// A pull to the left carries the shelf, and opens nothing.
	tt.Press(x, y)
	tt.Frame()
	for k := float32(1); k <= 6; k++ {
		tt.Move(x-160*k/6, y)
		tt.Frame()
	}
	at := e.rows["row"].at.X
	if at > -100 {
		t.Fatalf("a 160 px pull moved the shelf to %v", at)
	}
	tt.Release(x-160, y)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if opens != 0 {
		t.Fatalf("the pull opened %d cards", opens)
	}

	// A press that goes nowhere is a click, and the card takes it.
	after := e.rows["row"].at.X
	tt.Press(x, y)
	tt.Frame()
	tt.Release(x, y)
	tt.Frame()
	if opens != 1 {
		t.Fatalf("a click opened %d cards (row at %v, was %v)", opens, e.rows["row"].at.X, after)
	}
}

// TestEmbyDragRowRestsOnACard: let go anywhere, the shelf comes to rest on a
// card's edge rather than mid-card.
func TestEmbyDragRowRestsOnACard(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.mode = modeEmby
	a.ensureEmby()
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(600, 240).Children(func() {
			a.embyDragRow(c, "row", 10, 140, 220, 12, func(i int, row *embyRow) ui.Element {
				return row.attach(ui.Box(c.Key("c"+strconv.Itoa(i))).Size(140, 200), 150)
			})
		})
	}, 600, 240, ui.TesterOptions{})
	tt.Frame()
	tt.Press(300, 100)
	tt.Frame()
	tt.Move(300-95, 100) // 95 px: not a card's width
	tt.Frame()
	tt.Release(300-95, 100)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	got := a.emby.rows["row"].at.X
	step := float32(150)
	if q := got / step; q != float32(int(q)) && q != float32(int(q))-1 {
		t.Fatalf("the shelf rested at %v, not on a card's edge (%v steps)", got, q)
	}
	if got >= 0 || got < -1200 {
		t.Fatalf("the shelf rested at %v", got)
	}
}

// TestEmbyRexPageShowsWhatTheFeedKnows: a feed title's page carries what the
// modules bring — original name, rating, votes, rank, genres, synopsis — and
// says whether the library holds the film.
func TestEmbyRexPageShowsWhatTheFeedKnows(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 8)
	it := rex.Item{
		ID: 7, Title: "沙丘", OriginalTitle: "Dune", Description: "一个关于香料与沙的故事。",
		Rating: 8.6, VoteCount: 1234, Rank: 2, Genres: "科幻, 冒险", MediaType: "movie",
		ReleaseDate: "2021-09-15", SeasonInfo: "第1季",
	}
	e.disc.hits = map[string]*embyRexHit{"沙丘": {done: true, item: &emby.Item{ID: "i1", Name: "沙丘"}}}
	e.push(&embyPage{kind: embyPageRex, rex: &it})
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1200, 900).Children(func() { a.embyRexDetailView(c) })
	}, 1200, 900, ui.TesterOptions{})
	tt.Frame()
	for _, want := range []string{"沙丘", "一个关于香料与沙的故事。", "评分 8.6", "评分人数 1234", "榜内第 2", "科幻, 冒险", "第1季", "2021",
		"你的 Emby 库里有这一部"} {
		if !tt.HasText(want) {
			t.Errorf("%q is not on the page", want)
		}
	}
	if !tt.HasText("打开") {
		t.Error("the page does not offer the way into the library's copy")
	}
	// Another language's name is not this page's business: 沙丘 is its name.
	if tt.HasText("Dune") {
		t.Error("the page shows a name in another language")
	}
}

// TestEmbyRexPageSaysWhenTheLibraryHasNone: the page answers the only question
// a feed cannot, and the answer is a search rather than a play button.
func TestEmbyRexPageSaysWhenTheLibraryHasNone(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 8)
	it := rex.Item{ID: 9, Title: "不存在的片"}
	e.disc.hits = map[string]*embyRexHit{"不存在的片": {done: true}}
	e.push(&embyPage{kind: embyPageRex, rex: &it})
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1200, 900).Children(func() { a.embyRexDetailView(c) })
	}, 1200, 900, ui.TesterOptions{})
	tt.Frame()
	if !tt.HasText("你的 Emby 库里没有这一部") {
		t.Errorf("the page does not say the library has none: %q", tt.Texts())
	}
	if !tt.HasText("在库里搜") {
		t.Error("no way to look for it on the server")
	}
}
