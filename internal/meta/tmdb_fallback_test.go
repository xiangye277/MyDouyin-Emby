package meta

// The chain a page depends on: TMDB answers on two hosts, in three languages,
// with the key in one of two places, and a detail call whose appended blocks a
// server may refuse. Each layer here is a refusal a real network produces.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// aHost is a TMDB-shaped server that fails however a test tells it to, and
// counts what it was asked.
type aHost struct {
	*httptest.Server
	asked  atomic.Int64
	paths  atomic.Value // []string
	langs  atomic.Value
	append atomic.Value
}

func newHost(t *testing.T, h func(w http.ResponseWriter, r *http.Request) bool) *aHost {
	t.Helper()
	hx := &aHost{}
	hx.paths.Store([]string{})
	hx.langs.Store([]string{})
	hx.append.Store([]string{})
	hx.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hx.asked.Add(1)
		ps := hx.paths.Load().([]string)
		hx.paths.Store(append(ps, r.URL.Path))
		ls := hx.langs.Load().([]string)
		hx.langs.Store(append(ls, r.URL.Query().Get("language")))
		as := hx.append.Load().([]string)
		hx.append.Store(append(as, r.URL.Query().Get("append_to_response")))
		if h(w, r) {
			return
		}
	}))
	t.Cleanup(hx.Close)
	return hx
}

func (h *aHost) sites() []string     { return h.paths.Load().([]string) }
func (h *aHost) languages() []string { return h.langs.Load().([]string) }
func (h *aHost) appends() []string   { return h.append.Load().([]string) }

// okJSON answers one film, in whatever language was asked, unless the language
// is one the test says is missing.
func okJSON(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Content-Type", "application/json")
	body := map[string]any{"id": 34019, "title": "隐剑鬼爪", "overview": "幕末", "release_date": "2004-10-30"}
	if r.URL.Query().Get("language") == "zh-TW" {
		body = map[string]any{"id": 34019, "title": "隱劍鬼爪", "overview": "幕末", "release_date": "2004-10-30"}
	}
	json.NewEncoder(w).Encode(body)
	return true
}

// TestTMDBAnswersOnItsOtherHost: a network that answers the published host
// with a dead address still has TMDB on api.tmdb.org, and the page must find
// it. The host chain is the first layer.
func TestTMDBAnswersOnItsOtherHost(t *testing.T) {
	good := newHost(t, okJSON)
	// A host that cannot be reached at all: a port nothing listens on.
	dead := newHost(t, func(w http.ResponseWriter, r *http.Request) bool { return true })
	dead.Close()

	// The chain is [asked, default, alt]; the asked one is dead, so the
	// second must be tried. Rather than point at TMDB itself, the test
	// replaces the chain's tail with its own good host.
	c := &Client{TMDBKey: "eyJtest", HTTP: good.Client(),
		TMDBHosts: []string{dead.URL, good.URL}}
	if _, err := c.tmdbGet(context.Background(), "/3/movie/34019", map[string][]string{}, &map[string]any{}); err != nil {
		t.Fatalf("the second host was not tried: %v", err)
	}
	if good.asked.Load() == 0 {
		t.Fatal("the second host was never asked")
	}
}

// TestTMDBTriesTheOtherWayOfCarryingTheKey: a v4 token pasted as a v3 key is a
// 401 every time; the same value sent as a bearer works.
func TestTMDBTriesTheOtherWayOfCarryingTheKey(t *testing.T) {
	host := newHost(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"status_message":"Invalid API key"}`))
			return true
		}
		return okJSON(w, r)
	})
	c := &Client{TMDBKey: "plainlookingv3key", TMDBHosts: []string{host.URL}}
	var out map[string]any
	if _, err := c.tmdbGet(context.Background(), "/3/movie/34019", map[string][]string{}, &out); err != nil {
		t.Fatalf("the key was not tried the other way: %v", err)
	}
}

// TestTMDBFallsToTheNextLanguage: a translation that exists only in Taiwan's
// Chinese is better than a page with no title at all.
func TestTMDBFallsToTheNextLanguage(t *testing.T) {
	host := newHost(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Query().Get("language") == "zh-CN" {
			// The entry exists; the translation does not. This is what TMDB
			// really answers for a film nobody has translated.
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"id":34019,"title":"","overview":""}`))
			return true
		}
		return okJSON(w, r)
	})
	c := &Client{TMDBKey: "k", TMDBHosts: []string{host.URL}, TMDBLang: "zh-CN"}
	var out tmdbDetails
	if _, err := c.tmdbGetWhere(context.Background(), "/3/movie/34019", map[string][]string{}, &out,
		func() bool { return out.Title != "" }); err != nil {
		t.Fatalf("no language answered: %v", err)
	}
	langs := host.languages()
	if len(langs) < 2 || langs[0] != "zh-CN" {
		t.Fatalf("the languages asked were %v", langs)
	}
	if out.Title != "隱劍鬼爪" {
		t.Fatalf("the entry is titled %q, want the Chinese of Taiwan", out.Title)
	}
}

// TestTMDBAsksForFewerBlocksWhenTheFullSetIsRefused: a server that objects to
// one of the appended blocks answers 400 for the call; the entry itself still
// comes back.
func TestTMDBAsksForFewerBlocksWhenTheFullSetIsRefused(t *testing.T) {
	host := newHost(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Query().Get("append_to_response") == tmdbAppend {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"status_message":"Invalid append_to_response"}`))
			return true
		}
		return okJSON(w, r)
	})
	c := &Client{TMDBKey: "k", TMDBHosts: []string{host.URL}}
	w, err := c.TMDBWork(context.Background(), KindMovie, 34019)
	if err != nil {
		t.Fatalf("a refused block failed the whole entry: %v", err)
	}
	if w.Title == "" {
		t.Fatal("the entry came back empty")
	}
	appends := host.appends()
	if len(appends) < 2 || appends[0] != tmdbAppend {
		t.Fatalf("the blocks asked for were %v", appends)
	}
	if appends[1] != tmdbAppendLite {
		t.Errorf("the second request asked for %q, want the lite set", appends[1])
	}
}

// TestTMDBTakesTheLastLayerWhenEveryBlockIsRefused: the entry alone is still a
// page's title, poster and synopsis.
func TestTMDBTakesTheLastLayerWhenEveryBlockIsRefused(t *testing.T) {
	host := newHost(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Query().Get("append_to_response") != "" {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		return okJSON(w, r)
	})
	c := &Client{TMDBKey: "k", TMDBHosts: []string{host.URL}}
	w, err := c.TMDBWork(context.Background(), KindMovie, 34019)
	if err != nil {
		t.Fatalf("the entry alone was not accepted: %v", err)
	}
	if w.Title == "" || w.Year != 2004 {
		t.Fatalf("the plain entry read %+v", w)
	}
}

// TestAKeyThatIsWrongEverywhereSaysSo: the chain must end. A key the site
// refuses in both forms, on every host, is one error, not a loop.
func TestAKeyThatIsWrongEverywhereSaysSo(t *testing.T) {
	var asked atomic.Int64
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer host.Close()
	c := &Client{TMDBKey: "wrong", TMDBHosts: []string{host.URL}}
	_, err := c.tmdbGet(context.Background(), "/3/movie/1", map[string][]string{}, &map[string]any{})
	if err == nil {
		t.Fatal("a refused key was taken for an answer")
	}
	// Two key forms on the first host is where a 401 stops: the other hosts
	// would refuse a bad key the same way, and asking them is a slow way to
	// be told no.
	if n := asked.Load(); n > 2 {
		t.Errorf("the key was tried %d times on one host", n)
	}
}

// TestThePlatformsCarryTheOfficialLogo: a network's own mark comes from TMDB,
// with the studio marks after it, and a name that repeats keeps one mark.
func TestThePlatformsCarryTheOfficialLogo(t *testing.T) {
	body := `{"id":203483,"name":"两京十五日",
	  "networks":[{"id":521,"name":"CCTV-8","logo_path":"/cctv8.png"}],
	  "production_companies":[
	    {"id":1,"name":"Straw Bear 江苏稻草熊影业","logo_path":"/sb.png"},
	    {"id":2,"name":"Booky Pictures","logo_path":null},
	    {"id":3,"name":"Straw Bear 江苏稻草熊影业","logo_path":"/sb.png"}]}`
	srv := serve(t, body, nil)
	c := &Client{TMDBBase: srv.URL, TMDBKey: "k"}
	w, err := c.TMDBWork(context.Background(), KindSeries, 203483)
	if err != nil {
		t.Fatal(err)
	}
	// Three names, one of each kind: the network, a studio with its own mark,
	// and a studio TMDB holds none for. The last is kept with an empty logo —
	// the page decides whether it has anything to draw for it.
	if len(w.Platforms) != 3 {
		t.Fatalf("the platforms are %+v", w.Platforms)
	}
	if w.Platforms[0].Name != "CCTV-8" || w.Platforms[0].Logo != ImageURL("/cctv8.png", tmdbOrgLogoSize) {
		t.Errorf("the network is %+v, want it first and with its own logo", w.Platforms[0])
	}
	if w.Platforms[1].Name != "Straw Bear 江苏稻草熊影业" || w.Platforms[1].Logo == "" {
		t.Errorf("the studio is %+v", w.Platforms[1])
	}
	if w.Platforms[2].Logo != "" {
		t.Errorf("a studio TMDB has no logo for carries one: %+v", w.Platforms[2])
	}
}

// TestTheHostThatAnsweredIsTriedFirst: once a host has answered, the next call
// goes straight to it. Without this every call on a network with a dead
// published host pays the timeout again.
func TestTheHostThatAnsweredIsTriedFirst(t *testing.T) {
	good := newHost(t, okJSON)
	dead := newHost(t, func(w http.ResponseWriter, r *http.Request) bool { return true })
	dead.Close()
	c := &Client{TMDBKey: "eyJk", TMDBHosts: []string{dead.URL, good.URL}}
	var out map[string]any
	if _, err := c.tmdbGet(context.Background(), "/3/movie/34019", map[string][]string{}, &out); err != nil {
		t.Fatal(err)
	}
	if c.goodHost() != good.URL {
		t.Fatalf("the good host is %q", c.goodHost())
	}
	// The chain now leads with it, even though the dead one is listed first.
	chain := c.tmdbHostChain()
	if chain[0] != good.URL {
		t.Fatalf("the chain leads with %q", chain[0])
	}
	before := good.asked.Load()
	if _, err := c.tmdbGet(context.Background(), "/3/movie/34019", map[string][]string{}, &out); err != nil {
		t.Fatal(err)
	}
	if good.asked.Load() != before+1 {
		t.Errorf("the second call asked the good host %d times", good.asked.Load()-before)
	}
}
