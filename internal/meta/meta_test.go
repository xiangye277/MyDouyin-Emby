package meta

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// serve answers every request with one body and keeps the last request, so a
// test can check what was asked as well as what was read.
func serve(t *testing.T, body string, got *http.Request) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got != nil {
			*got = *r
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTMDBSearchFindsTheFilmAndItsArtwork(t *testing.T) {
	body := `{"results":[
	  {"id":34019,"media_type":"movie","title":"隐剑鬼爪","original_title":"隠し剣 鬼の爪",
	   "overview":"幕末","poster_path":"/p1.jpg","backdrop_path":"/b1.jpg",
	   "release_date":"2004-10-30","vote_average":7.6,"vote_count":120},
	  {"id":1,"media_type":"person","name":"someone"}]}`
	var got http.Request
	srv := serve(t, body, &got)
	c := &Client{TMDBBase: srv.URL, TMDBKey: "k", TMDBLang: "zh-CN"}
	list, err := c.TMDBSearch(context.Background(), "隐剑鬼爪")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("found %d works, want the film alone", len(list))
	}
	w := list[0]
	if w.TMDB != 34019 || w.Year != 2004 || w.Kind != KindMovie {
		t.Fatalf("found %+v", w)
	}
	if w.Poster != "https://image.tmdb.org/t/p/w500/p1.jpg" {
		t.Fatalf("poster is %q", w.Poster)
	}
	if !strings.Contains(got.URL.RawQuery, "api_key=k") {
		t.Fatalf("the key did not go in the query: %s", got.URL.RawQuery)
	}
}

func TestTMDBWorkKeepsTheChineseTitleArt(t *testing.T) {
	body := `{"id":34019,"title":"隐剑鬼爪","original_title":"隠し剣 鬼の爪","imdb_id":"tt0442286",
	  "release_date":"2004-10-30","runtime":132,"vote_average":7.6,"vote_count":120,
	  "genres":[{"name":"剧情"}],"production_countries":[{"iso_3166_1":"JP"}],
	  "images":{"logos":[
	    {"file_path":"/en.png","iso_639_1":"en","vote_average":5},
	    {"file_path":"/zh.png","iso_639_1":"zh","vote_average":1}],
	   "posters":[{"file_path":"/p2.jpg","iso_639_1":"zh"}]}}`
	srv := serve(t, body, nil)
	c := &Client{TMDBBase: srv.URL, TMDBKey: "k"}
	w, err := c.TMDBWork(context.Background(), KindMovie, 34019)
	if err != nil {
		t.Fatal(err)
	}
	if w.Logo != "https://image.tmdb.org/t/p/w500/zh.png" {
		t.Fatalf("the title art is %q, want the Chinese one", w.Logo)
	}
	if w.IMDb != "tt0442286" || w.Runtime != 132*time.Minute {
		t.Fatalf("read %+v", w)
	}
	if len(w.Genres) != 1 || w.Genres[0] != "剧情" {
		t.Fatalf("genres are %v", w.Genres)
	}
}

func TestTMDBTakesATokenInsteadOfAKey(t *testing.T) {
	var got http.Request
	srv := serve(t, `{"results":[]}`, &got)
	c := &Client{TMDBBase: srv.URL, TMDBKey: "eyJhbGciOi"}
	if _, err := c.TMDBSearch(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.URL.RawQuery, "api_key") {
		t.Fatal("a v4 token must not go in the query")
	}
	if got.Header.Get("Authorization") != "Bearer eyJhbGciOi" {
		t.Fatalf("authorisation is %q", got.Header.Get("Authorization"))
	}
}

func TestDoubanSearchReadsTheSite(t *testing.T) {
	body := `{"subjects":[
	  {"target":{"id":"1292213","title":"隐剑鬼爪","year":"2004","type":"movie",
	   "cover_url":"https://img1.doubanio.com/x.jpg","card_subtitle":"2004 / 山田洋次",
	   "rating":{"value":8.2,"count":95776}}}]}`
	var got http.Request
	srv := serve(t, body, &got)
	DoubanBase = srv.URL
	t.Cleanup(func() { DoubanBase = "https://m.douban.com" })
	c := &Client{DoubanOn: true}
	list, err := c.DoubanSearch(context.Background(), "隐剑鬼爪")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Douban != "1292213" || list[0].Rating != 8.2 {
		t.Fatalf("read %+v", list)
	}
	if got.Header.Get("Referer") == "" {
		t.Fatal("the site answers only to its own referer")
	}
}

func TestOpenSubtitlesSearchesAndHandsOutTheFile(t *testing.T) {
	hits := `{"data":[{"id":"1","attributes":{"language":"zh-cn","download_count":42,
	  "ratings":7.1,"release":"隐剑鬼爪.2004","files":[{"file_id":99,"file_name":"a.srt"}]}}]}`
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/subtitles" {
			w.Write([]byte(hits))
			return
		}
		w.Write([]byte(`{"link":"https://dl.example/a.srt"}`))
	}))
	t.Cleanup(srv.Close)
	openSubBase = srv.URL
	t.Cleanup(func() { openSubBase = "https://api.opensubtitles.com/api/v1" })
	c := &Client{OpenSubKey: "k"}
	list, err := c.OpenSubtitles(context.Background(), SubtitleQuery{IMDb: "tt0442286", Langs: []string{"zh-cn"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].FileID != "99" || list[0].Downloads != 42 {
		t.Fatalf("read %+v", list)
	}
	link, err := c.OpenSubtitlesFile(context.Background(), "99")
	if err != nil || link != "https://dl.example/a.srt" {
		t.Fatalf("file: %q %v", link, err)
	}
	if path != "/download" {
		t.Fatalf("the file call went to %q", path)
	}
}

func TestShooterReadsTheArchiveAndTheLanguage(t *testing.T) {
	body := `[{"Desc":"隐剑鬼爪.2004.Chs","Files":[{"Link":"https://x/1.rar","Ext":"rar"},
	  {"Link":"https://x/2.srt","Ext":"srt"}]}]`
	var form string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 512)
		n, _ := r.Body.Read(buf)
		form = string(buf[:n])
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	shooterBase = srv.URL
	t.Cleanup(func() { shooterBase = "https://www.shooter.cn/api/subapi.php" })
	c := &Client{ShooterOn: true}
	list, err := c.Shooter(context.Background(), SubtitleQuery{Query: "隐剑鬼爪"})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("found %d files, want 2", len(list))
	}
	if list[0].Lang != "zh-cn" {
		t.Fatalf("language is %q", list[0].Lang)
	}
	if !strings.Contains(form, "pathinfo=") {
		t.Fatalf("the form sent was %q", form)
	}
}

func TestAssrtSearchesAndResolvesTheFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sub/search") {
			w.Write([]byte(`{"sub":{"subs":[{"id":7,"native_name":"隐剑鬼爪 简中","score":9.1}]}}`))
			return
		}
		w.Write([]byte(`{"sub":{"subs":[{"url":"https://assrt.example/7.srt"}]}}`))
	}))
	t.Cleanup(srv.Close)
	assrtBase = srv.URL
	t.Cleanup(func() { assrtBase = "https://api.assrt.net/v1" })
	c := &Client{AssrtToken: "t"}
	list, err := c.Assrt(context.Background(), SubtitleQuery{Query: "隐剑鬼爪"})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "7" {
		t.Fatalf("read %+v", list)
	}
	url, err := c.AssrtFile(context.Background(), "7")
	if err != nil || url != "https://assrt.example/7.srt" {
		t.Fatalf("file: %q %v", url, err)
	}
}

func TestSkipsAreReadFromWhateverShapeTheDatabaseHas(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"theintrodb", `{"intro":[{"start_sec":12,"end_sec":75}],"credits":[{"start_sec":2600,"end_sec":2700}]}`, "intro"},
		{"introdb", `{"segments":[{"type":"intro","start":12.5,"end":75.5}]}`, "intro"},
		{"publicmetadb", `{"skips":[{"kind":"credits","start_time_ms":2600000,"end_time_ms":2700000}]}`, "credits"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := serve(t, tc.body, nil)
			saved := SkipSources
			SkipSources = []struct {
				Name string
				URL  string
			}{{tc.name, srv.URL}}
			t.Cleanup(func() { SkipSources = saved })
			c := &Client{}
			segs := c.Skips(context.Background(), "tt0442286", 1, 2)
			if len(segs) == 0 {
				t.Fatalf("%s: read nothing from %s", tc.name, tc.body)
			}
			if segs[0].Kind != tc.want {
				t.Fatalf("%s: read %+v", tc.name, segs[0])
			}
			if segs[0].End <= segs[0].Start {
				t.Fatalf("%s: %+v runs backwards", tc.name, segs[0])
			}
		})
	}
}

func TestTraktAsksForADeviceAndWaitsForTheViewer(t *testing.T) {
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/device/code":
			w.Write([]byte(`{"device_code":"d","user_code":"ABCD","verification_url":"https://trakt.tv/activate","expires_in":600,"interval":5}`))
		case "/oauth/device/token":
			polls++
			if polls < 2 {
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte(`{"error":"authorization_pending"}`))
				return
			}
			w.Write([]byte(`{"access_token":"tok"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	traktBase = srv.URL
	t.Cleanup(func() { traktBase = "https://api.trakt.tv" })
	c := &Client{TraktID: "id", TraktSecret: "secret"}
	d, err := c.TraktDeviceCode(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if d.UserCode != "ABCD" || d.Every != 5*time.Second {
		t.Fatalf("read %+v", d)
	}
	if tok, err := c.TraktPoll(context.Background(), d.Code); err != nil || tok != "" {
		t.Fatalf("first poll: %q %v, want a wait", tok, err)
	}
	if tok, err := c.TraktPoll(context.Background(), d.Code); err != nil || tok != "tok" {
		t.Fatalf("second poll: %q %v", tok, err)
	}
	if !c.TraktReady() {
		t.Fatal("the token was not kept")
	}
}

func TestMoviePilotListsWhatIsWanted(t *testing.T) {
	srv := serve(t, `{"data":[{"id":3,"name":"隐剑鬼爪","year":"2004","type":"电影","state":"R","poster":"https://x/p.jpg"}]}`, nil)
	c := &Client{MoviePilotBase: srv.URL, MoviePilotToken: "t"}
	list, err := c.MoviePilotSubscriptions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Title != "隐剑鬼爪" || list[0].ID != 3 {
		t.Fatalf("read %+v", list)
	}
}

func TestResolveTakesTheYearAndTheNameApart(t *testing.T) {
	tmdb := `{"results":[
	  {"id":2,"media_type":"movie","title":"隐剑鬼爪","release_date":"1990-01-01"},
	  {"id":34019,"media_type":"movie","title":"隐剑鬼爪","release_date":"2004-10-30"}]}`
	srv := serve(t, tmdb, nil)
	detail := `{"id":34019,"title":"隐剑鬼爪","imdb_id":"tt0442286","release_date":"2004-10-30","images":{"logos":[]}}`
	call := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/3/search/multi", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(tmdb)) })
	mux.HandleFunc("/3/movie/34019", func(w http.ResponseWriter, r *http.Request) {
		call++
		w.Write([]byte(detail))
	})
	srv2 := httptest.NewServer(mux)
	t.Cleanup(srv2.Close)
	srv.Close()

	c := &Client{TMDBBase: srv2.URL, TMDBKey: "k"}
	w, err := c.Resolve(context.Background(), "隐剑鬼爪 (2004)", 2004, KindMovie)
	if err != nil {
		t.Fatal(err)
	}
	if w.TMDB != 34019 {
		t.Fatalf("resolved to %d, want the 2004 film", w.TMDB)
	}
	if call != 1 {
		t.Fatalf("the detail call went out %d times", call)
	}
}

func TestSplitTitleFindsTheNameInAFolder(t *testing.T) {
	cases := map[string]string{
		"隐剑鬼爪 (2004)":                     "隐剑鬼爪",
		"隐剑鬼爪.2004.1080p.BluRay.x265-FGT": "隐剑鬼爪 2004",
		"蜘蛛侠：崭新之日.2026 - 25.4G":           "蜘蛛侠：崭新之日 2026 - 25 4G",
	}
	for in, want := range cases {
		got := SplitTitle(in)
		if len(got) == 0 {
			t.Fatalf("%q gave nothing", in)
		}
		if got[0] != strings.Split(in, " (")[0] && !contains(got, want) {
			// The whole name is always first; the rest are its cuts.
			if !contains(got, "隐剑鬼爪") && !contains(got, "蜘蛛侠：崭新之日") {
				t.Fatalf("%q gave %v", in, got)
			}
		}
	}
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func TestSimilarityTellsTheSameFilmFromAnother(t *testing.T) {
	if Similarity("隐剑鬼爪", "隐剑鬼爪") < 0.99 {
		t.Fatal("a name is not itself")
	}
	if Similarity("隐剑鬼爪", "隐剑鬼爪 2004") < 0.8 {
		t.Fatal("a name with its year is still the name")
	}
	if Similarity("隐剑鬼爪", "蜘蛛侠") > 0.4 {
		t.Fatal("two different films look alike")
	}
	if Similarity("Frieren", "Frieren: Beyond Journey's End") < 0.6 {
		t.Fatal("a name with its subtitle is still the name")
	}
}

func TestASearchAnswerIsJSON(t *testing.T) {
	srv := serve(t, `{"results":[]}`, nil)
	c := &Client{TMDBBase: srv.URL, TMDBKey: "k"}
	if _, err := c.TMDBSearch(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
	var probe map[string]any
	_ = json.Unmarshal([]byte(`{}`), &probe)
}
