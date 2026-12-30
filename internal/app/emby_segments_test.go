package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParseEmbySkipMark(t *testing.T) {
	body := []byte(`{"source":"theintrodb.org","tmdb_id":157336,"type":"movie","intro":[{"start_ms":null,"end_ms":53000}],"credits":[{"start_ms":9524156,"end_ms":9839830}]}`)
	m, err := parseEmbySkipMark(body)
	if err != nil {
		t.Fatal(err)
	}
	if !m.HasIntro || m.IntroEnd != 53*time.Second {
		t.Fatalf("intro = %v (has=%v), want 53s", m.IntroEnd, m.HasIntro)
	}
	if !m.HasCredits || m.CreditsStart != 9524156*time.Millisecond {
		t.Fatalf("credits = %v (has=%v), want 9524156ms", m.CreditsStart, m.HasCredits)
	}
	if m.HasRecap {
		t.Fatal("unexpected recap")
	}
	if m.Source != "theintrodb.org" {
		t.Fatalf("source = %q", m.Source)
	}
}

func TestParseEmbySkipMarkNullSides(t *testing.T) {
	body := []byte(`{"type":"tv","season":1,"episode":1,"recap":[{"start_ms":0,"end_ms":0}],"credits":[{"start_ms":3387545,"end_ms":null}]}`)
	m, err := parseEmbySkipMark(body)
	if err != nil {
		t.Fatal(err)
	}
	if m.HasIntro || m.HasRecap {
		t.Fatalf("intro/recap should be absent: %+v", m)
	}
	if !m.HasCredits || m.CreditsStart != 3387545*time.Millisecond {
		t.Fatalf("credits = %v (has=%v)", m.CreditsStart, m.HasCredits)
	}
}

func TestFetchEmbySkipMarks(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/segments" {
			t.Errorf("path = %q", r.URL.Path)
		}
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"source":"theintrodb.org","tmdb_id":87739,"type":"tv","season":1,"episode":1,"credits":[{"start_ms":3387545,"end_ms":null}]}`))
	}))
	defer srv.Close()

	m, err := fetchEmbySkipMarks(context.Background(), srv.Client(), srv.URL, "87739", "tv", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if gotQuery != "episode=1&season=1&tmdb=87739&type=tv" {
		t.Fatalf("query = %q", gotQuery)
	}
	if !m.HasCredits || m.CreditsStart != 3387545*time.Millisecond || m.HasIntro {
		t.Fatalf("mark = %+v", m)
	}
}

func TestFetchEmbySkipMarksNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	m, err := fetchEmbySkipMarks(context.Background(), srv.Client(), srv.URL, "999", "movie", 0, 0)
	if err != nil {
		t.Fatalf("404 should be a nil mark, got err %v", err)
	}
	if m.HasIntro || m.HasCredits || m.HasRecap {
		t.Fatalf("mark = %+v", m)
	}
}

func TestRemoteSkipStateTakeIntroAndCredits(t *testing.T) {
	var s remoteSkipState
	s.start("tv|87739|1|1")
	s.finish("tv|87739|1|1", embySkipMark{
		HasIntro: true, HasIntroStart: true, IntroStart: 0, IntroEnd: 53 * time.Second,
		HasCredits: true, CreditsStart: 100 * time.Second,
	}, nil)
	if d, ok := s.takeIntro(10 * time.Second); !ok || d != 53*time.Second {
		t.Fatalf("first intro = %v/%v, want 53s/true", d, ok)
	}
	if _, ok := s.takeIntro(10 * time.Second); ok {
		t.Fatal("intro must only skip once per episode")
	}
	if _, ok := s.creditsStart(99 * time.Second); ok {
		t.Fatal("credits must not fire before CreditsStart")
	}
	if d, ok := s.creditsStart(100 * time.Second); !ok || d != 100*time.Second {
		t.Fatalf("credits = %v/%v, want 100s/true", d, ok)
	}
	// A new episode resets introDone.
	s.start("tv|87739|1|2")
	s.finish("tv|87739|1|2", embySkipMark{HasIntro: true, HasIntroStart: true, IntroEnd: 48 * time.Second}, nil)
	if d, ok := s.takeIntro(5 * time.Second); !ok || d != 48*time.Second {
		t.Fatalf("new episode intro = %v/%v, want 48s/true", d, ok)
	}
}

func TestRemoteSkipStatePastIntroNeverRewinds(t *testing.T) {
	var s remoteSkipState
	s.start("movie|157336|0|0")
	s.finish("movie|157336|0|0", embySkipMark{HasIntro: true, HasIntroStart: true, IntroEnd: 53 * time.Second}, nil)
	if _, ok := s.takeIntro(55 * time.Second); ok {
		t.Fatal("intro end already passed; must not seek backwards")
	}
}

func TestSkipHintUsesRemoteMarks(t *testing.T) {
	pl := &pluginPlayer{}
	pl.remoteSkip.start("movie|157336|0|0")
	pl.remoteSkip.finish("movie|157336|0|0", embySkipMark{
		HasIntro: true, IntroEnd: 53 * time.Second,
		HasCredits: true, CreditsStart: 100 * time.Second,
	}, nil)
	h := pl.skipHint(120 * time.Second)
	if h.intro != 53*time.Second {
		t.Fatalf("hint intro = %v, want 53s", h.intro)
	}
	if h.outro != 20*time.Second {
		t.Fatalf("hint outro = %v, want 20s", h.outro)
	}
}
