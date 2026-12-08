package emby

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeEmby is a server answering the calls the client makes, and recording
// what it was asked.
type fakeEmby struct {
	t        *testing.T
	srv      *httptest.Server
	seen     map[string]int
	lastAuth string
	lastBody map[string]any
	progress []map[string]any
}

func newFakeEmby(t *testing.T) *fakeEmby {
	f := &fakeEmby{t: t, seen: map[string]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/System/Info/Public", func(w http.ResponseWriter, r *http.Request) {
		f.seen["info"]++
		writeJSON(w, map[string]any{"ServerName": "客厅 Emby", "Version": "4.8.10", "Id": "srv-1"})
	})
	mux.HandleFunc("/Users/AuthenticateByName", func(w http.ResponseWriter, r *http.Request) {
		f.seen["login"]++
		f.lastAuth = r.Header.Get("X-Emby-Authorization")
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.t.Errorf("login body: %v", err)
		}
		f.lastBody = body
		if body["Username"] != "alice" || body["Pw"] != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			writeJSON(w, map[string]any{"Message": "用户名或密码不对"})
			return
		}
		writeJSON(w, map[string]any{
			"AccessToken": "tok-1",
			"ServerId":    "srv-1",
			"User":        map[string]any{"Id": "u1", "Name": "alice"},
		})
	})
	mux.HandleFunc("/Users/u1/Views", func(w http.ResponseWriter, r *http.Request) {
		f.seen["views"]++
		if r.Header.Get("X-Emby-Token") != "tok-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		writeJSON(w, map[string]any{"Items": []map[string]any{
			{"Id": "lib-movie", "Name": "电影", "CollectionType": "movies"},
			{"Id": "lib-tv", "Name": "剧集", "CollectionType": "tvshows"},
		}})
	})
	mux.HandleFunc("/Users/u1/Items", func(w http.ResponseWriter, r *http.Request) {
		f.seen["items"]++
		q := r.URL.Query()
		if q.Get("Recursive") != "true" || !strings.Contains(q.Get("Fields"), "Overview") {
			f.t.Errorf("items query = %v", q)
		}
		if q.Get("SearchTerm") == "星际" {
			writeJSON(w, map[string]any{"Items": []map[string]any{
				{"Id": "m1", "Name": "星际穿越", "Type": "Movie", "ProductionYear": 2014,
					"RunTimeTicks": int64(169 * 60 * TicksPerSecond), "ImageTags": map[string]any{"Primary": "tag1"}},
			}, "TotalRecordCount": 1})
			return
		}
		writeJSON(w, map[string]any{"Items": []map[string]any{
			{"Id": "s1", "Name": "黑镜", "Type": "Series", "ImageTags": map[string]any{"Primary": "stag"}},
		}, "TotalRecordCount": 42})
	})
	mux.HandleFunc("/Users/u1/Items/Latest", func(w http.ResponseWriter, r *http.Request) {
		f.seen["latest"]++
		// A server that answers this with library folders is why the client
		// asks Items instead; anyone calling it again gets the folders.
		writeJSON(w, []map[string]any{{"Id": "lib-movie", "Name": "电影", "Type": "Folder"}})
	})
	mux.HandleFunc("/Users/u1/Items/i1", func(w http.ResponseWriter, r *http.Request) {
		f.seen["item"]++
		writeJSON(w, map[string]any{"Id": "i1", "Name": "沙丘", "Type": "Movie", "Overview": "沙漠星球"})
	})
	mux.HandleFunc("/Shows/s1/Seasons", func(w http.ResponseWriter, r *http.Request) {
		f.seen["seasons"]++
		writeJSON(w, map[string]any{"Items": []map[string]any{{"Id": "sea1", "Name": "第 1 季", "Type": "Season", "IndexNumber": 1}}})
	})
	mux.HandleFunc("/Shows/s1/Episodes", func(w http.ResponseWriter, r *http.Request) {
		f.seen["episodes"]++
		if r.URL.Query().Get("SeasonId") != "sea1" {
			f.t.Errorf("episodes season = %q", r.URL.Query().Get("SeasonId"))
		}
		writeJSON(w, map[string]any{"Items": []map[string]any{
			{"Id": "e1", "Name": "国歌", "Type": "Episode", "IndexNumber": 1, "ParentIndexNumber": 1, "SeriesName": "黑镜"},
		}})
	})
	mux.HandleFunc("/Items/i1/PlaybackInfo", func(w http.ResponseWriter, r *http.Request) {
		f.seen["playback"]++
		if r.Method != http.MethodPost {
			f.t.Errorf("playback method = %s, want POST", r.Method)
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["UserId"] != "u1" || body["StartTimeTicks"] == nil || body["DeviceProfile"] == nil {
			f.t.Errorf("playback body = %v", body)
		}
		writeJSON(w, map[string]any{
			"PlaySessionId": "sess-9",
			"MediaSources": []map[string]any{{
				"Id":              "ms1",
				"Container":       "mkv",
				"DirectStreamUrl": "/videos/i1/stream?Static=true&MediaSourceId=ms1",
			}},
		})
	})
	mux.HandleFunc("/Sessions/Playing", func(w http.ResponseWriter, r *http.Request) {
		f.seen["playing"]++
		f.record(r)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/Sessions/Playing/Progress", func(w http.ResponseWriter, r *http.Request) {
		f.seen["progress"]++
		f.record(r)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/Sessions/Playing/Stopped", func(w http.ResponseWriter, r *http.Request) {
		f.seen["stopped"]++
		f.record(r)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/Users/u1/PlayedItems/i1", func(w http.ResponseWriter, r *http.Request) {
		f.seen["played-"+r.Method]++
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/Items/i1/Images/Primary", func(w http.ResponseWriter, r *http.Request) {
		f.seen["image"]++
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte{0xff, 0xd8, 0xff, 0xd9})
	})
	f.srv = httptest.NewServer(mux)
	return f
}

func (f *fakeEmby) record(r *http.Request) {
	var body map[string]any
	json.NewDecoder(r.Body).Decode(&body)
	f.progress = append(f.progress, body)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func TestNormalizeURL(t *testing.T) {
	cases := map[string]string{
		"":                         "",
		"192.168.1.9:8096":         "http://192.168.1.9:8096",
		"https://emby.lan/":        "https://emby.lan",
		"  http://emby.lan:8096/ ": "http://emby.lan:8096",
		"https://emby.lan/emby":    "https://emby.lan/emby",
	}
	for in, want := range cases {
		if got := NormalizeURL(in); got != want {
			t.Errorf("NormalizeURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSignInAndBrowse(t *testing.T) {
	f := newFakeEmby(t)
	defer f.srv.Close()
	ctx := context.Background()

	c := New(Config{ServerURL: f.srv.URL + "/"})
	if _, err := c.Login(ctx, "alice", "secret"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if !strings.Contains(f.lastAuth, `DeviceId="mydouyin-emby-`) {
		t.Errorf("auth header = %q", f.lastAuth)
	}
	cfg := c.Config()
	if !cfg.SignedIn() || cfg.UserName != "alice" || cfg.ServerName != "客厅 Emby" {
		t.Fatalf("config = %+v", cfg)
	}

	views, err := c.Views(ctx)
	if err != nil || len(views) != 2 || views[0].Name != "电影" {
		t.Fatalf("Views = %+v, %v", views, err)
	}

	page, err := c.Items(ctx, ItemsQuery{ParentID: "lib-movie", IncludeTypes: []string{"Movie"}, Recursive: true, Limit: 24})
	if err != nil {
		t.Fatalf("Items: %v", err)
	}
	if page.TotalRecordCount != 42 || len(page.Items) != 1 || page.Items[0].Name != "黑镜" {
		t.Fatalf("page = %+v", page)
	}

	// Recently added is an Items query sorted by date: the Latest endpoint
	// answers with library folders on a real server (and 500s on some).
	recent, err := c.Recent(ctx, 10)
	if err != nil || len(recent) != 1 || recent[0].ID != "s1" {
		t.Fatalf("Recent = %+v, %v", recent, err)
	}

	found, err := c.Items(ctx, ItemsQuery{Recursive: true, SearchTerm: "星际", Limit: 20})
	if err != nil || len(found.Items) != 1 || found.Items[0].Name != "星际穿越" {
		t.Fatalf("Search = %+v, %v", found, err)
	}
	if d := found.Items[0].Duration(); d != 169*time.Minute {
		t.Errorf("Duration = %v", d)
	}

	if _, err := c.Login(ctx, "alice", "wrong"); err == nil {
		t.Fatal("Login with a wrong password succeeded")
	}
}

func TestSeriesDetailAndEpisodes(t *testing.T) {
	f := newFakeEmby(t)
	defer f.srv.Close()
	ctx := context.Background()
	c := New(Config{ServerURL: f.srv.URL})
	if _, err := c.Login(ctx, "alice", "secret"); err != nil {
		t.Fatalf("Login: %v", err)
	}

	it, err := c.Item(ctx, "i1")
	if err != nil || it.Overview != "沙漠星球" {
		t.Fatalf("Item = %+v, %v", it, err)
	}
	seasons, err := c.Seasons(ctx, "s1")
	if err != nil || len(seasons) != 1 || seasons[0].ID != "sea1" {
		t.Fatalf("Seasons = %+v, %v", seasons, err)
	}
	eps, err := c.Episodes(ctx, "s1", "sea1")
	if err != nil || len(eps) != 1 {
		t.Fatalf("Episodes = %+v, %v", eps, err)
	}
}

func TestPlaybackAndProgress(t *testing.T) {
	f := newFakeEmby(t)
	defer f.srv.Close()
	ctx := context.Background()
	c := New(Config{ServerURL: f.srv.URL})
	if _, err := c.Login(ctx, "alice", "secret"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	info, err := c.PlaybackWith(ctx, "i1", PlayOptions{Start: 90 * time.Second, AudioIndex: -1, SubtitleIndex: -2})
	if err != nil {
		t.Fatalf("PlaybackWith: %v", err)
	}
	if info.PlaySessionID != "sess-9" || len(info.Sources) != 1 || info.Sources[0].Container != "mkv" {
		t.Fatalf("info = %+v", info)
	}
	url, method := c.PlayURL("i1", info.Sources[0], PlayOptions{})
	want := f.srv.URL + "/videos/i1/stream?Static=true&MediaSourceId=ms1&api_key=tok-1"
	if url != want || method != PlayDirectStream {
		t.Fatalf("play url = %q %q, want %q DirectStream", url, method, want)
	}

	prog := Progress{ItemID: "i1", MediaSourceID: "ms1", PlaySessionID: "sess-9", Position: 2 * time.Minute, CanSeek: true, PlayMethod: PlayDirectStream}
	if err := c.ReportStart(ctx, prog); err != nil {
		t.Fatalf("ReportStart: %v", err)
	}
	if err := c.ReportProgress(ctx, prog); err != nil {
		t.Fatalf("ReportProgress: %v", err)
	}
	if err := c.ReportStopped(ctx, prog); err != nil {
		t.Fatalf("ReportStopped: %v", err)
	}
	if f.seen["playing"] != 1 || f.seen["progress"] != 1 || f.seen["stopped"] != 1 {
		t.Fatalf("reports = %v", f.seen)
	}
	last := f.progress[len(f.progress)-1]
	if last["ItemId"] != "i1" || last["PositionTicks"].(float64) != float64(2*60*TicksPerSecond) || last["PlayMethod"] != "DirectStream" {
		t.Fatalf("progress body = %+v", last)
	}

	if err := c.SetPlayed(ctx, "i1", true); err != nil {
		t.Fatalf("SetPlayed: %v", err)
	}
	if err := c.SetPlayed(ctx, "i1", false); err != nil {
		t.Fatalf("SetPlayed false: %v", err)
	}
	if f.seen["played-POST"] != 1 || f.seen["played-DELETE"] != 1 {
		t.Fatalf("played = %v", f.seen)
	}
}

func TestImageURL(t *testing.T) {
	c := New(Config{ServerURL: "http://emby.lan:8096/", Token: "tok", UserID: "u1"})
	it := Item{ID: "i1", ImageTags: map[string]string{"Primary": "p1"}, BackdropImageTags: []string{"b1"}}
	poster := c.ImageURL(it, "primary", 320)
	if !strings.Contains(poster, "/Items/i1/Images/Primary?") || !strings.Contains(poster, "tag=p1") || !strings.Contains(poster, "api_key=tok") {
		t.Errorf("poster url = %q", poster)
	}
	if got := c.ImageURL(it, "backdrop", 0); !strings.Contains(got, "tag=b1") {
		t.Errorf("backdrop url = %q", got)
	}
	if got := c.ImageURL(Item{ID: "x"}, "primary", 0); got != "" {
		t.Errorf("no-picture url = %q", got)
	}
	// An episode borrows its series' backdrop.
	ep := Item{ID: "e1", ParentBackdropItemID: "s1", ParentBackdropTags: []string{"sb"}}
	if got := c.ImageURL(ep, "backdrop", 0); !strings.Contains(got, "/Items/s1/Images/Backdrop") {
		t.Errorf("episode backdrop = %q", got)
	}
}

func TestImageFetch(t *testing.T) {
	f := newFakeEmby(t)
	defer f.srv.Close()
	c := New(Config{ServerURL: f.srv.URL, Token: "tok-1", UserID: "u1"})
	b, err := c.Image(context.Background(), f.srv.URL+"/Items/i1/Images/Primary?maxWidth=100")
	if err != nil || len(b) != 4 {
		t.Fatalf("Image = %v, %v", b, err)
	}
	if f.seen["image"] != 1 {
		t.Fatalf("server saw %v", f.seen)
	}
	if _, err := c.Image(context.Background(), ""); err == nil {
		t.Fatal("Image with no address succeeded")
	}
}

func TestNotConfigured(t *testing.T) {
	c := New(Config{})
	if _, err := c.Views(context.Background()); err != ErrNotConfigured {
		t.Fatalf("Views err = %v", err)
	}
	if _, err := c.Login(context.Background(), "a", "b"); err != ErrNotConfigured {
		t.Fatalf("Login err = %v", err)
	}
	if err := c.ReportStart(context.Background(), Progress{}); err != ErrNotSignedIn {
		t.Fatalf("ReportStart err = %v", err)
	}
}
