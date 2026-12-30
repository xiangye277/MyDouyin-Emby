package rexcache

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testNamespace = "public:CN:v1:source"

type testClock struct {
	mu sync.Mutex
	at time.Time
}

func clock() *testClock                  { return &testClock{at: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)} }
func (c *testClock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.at }
func (c *testClock) add(d time.Duration) { c.mu.Lock(); c.at = c.at.Add(d); c.mu.Unlock() }

func openTest(t *testing.T, dir string, opts Options) *Store {
	t.Helper()
	s, err := Open(dir, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func putTest(t *testing.T, s *Store, key string, value any) {
	t.Helper()
	if err := s.Put(testNamespace, key, value, time.Hour); err != nil {
		t.Fatal(err)
	}
}

func TestReopenWarmHitAndExactExpiry(t *testing.T) {
	dir, now := t.TempDir(), clock()
	opts := Options{Now: now.now}
	s := openTest(t, dir, opts)
	want := map[string]any{"tmdbId": "314", "type": "movie", "ratings": map[string]string{"tmdb": "8.4"}, "title": "公共电影"}
	putTest(t, s, "movie:314:tmdb", want)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	now.add(10 * time.Minute)
	s = openTest(t, dir, opts)
	var got map[string]any
	entry, ok := s.Get(testNamespace, "movie:314:tmdb", &got)
	if !ok || !entry.Hit || got["title"] != "公共电影" {
		t.Fatalf("warm hit: %v %#v", ok, got)
	}
	if !entry.StoredAt.Equal(now.now().Add(-10*time.Minute)) || !entry.ExpiresAt.Equal(entry.StoredAt.Add(time.Hour)) {
		t.Fatalf("hit refreshed TTL: %+v", entry)
	}
	called := false
	_, err := s.Load(context.Background(), testNamespace, "movie:314:tmdb", &got, time.Hour, func(context.Context) (any, error) { called = true; return nil, errors.New("must not fetch") })
	if err != nil || called {
		t.Fatalf("warm Load fetched: %v %v", called, err)
	}
	now.add(50 * time.Minute)
	got = map[string]any{"unchanged": true}
	if _, ok := s.Get(testNamespace, "movie:314:tmdb", &got); ok || got["unchanged"] != true {
		t.Fatalf("expired output changed: %#v", got)
	}
	if st := s.Stats(); st.Entries != 0 || st.Bytes != 0 {
		t.Fatalf("expired stats: %+v", st)
	}
}

func TestLRUTouchSurvivesReopen(t *testing.T) {
	dir, now := t.TempDir(), clock()
	opts := Options{Now: now.now, MaxEntries: 2}
	s := openTest(t, dir, opts)
	putTest(t, s, "movie:1", map[string]string{"title": "A"})
	now.add(time.Minute)
	putTest(t, s, "movie:2", map[string]string{"title": "B"})
	now.add(time.Minute)
	var got map[string]string
	if _, ok := s.Get(testNamespace, "movie:1", &got); !ok {
		t.Fatal("missing A")
	}
	s.Close()
	s = openTest(t, dir, opts)
	now.add(time.Minute)
	putTest(t, s, "movie:3", map[string]string{"title": "C"})
	if _, ok := s.Get(testNamespace, "movie:2", &got); ok {
		t.Fatal("untouched B survived LRU")
	}
	for _, key := range []string{"movie:1", "movie:3"} {
		if _, ok := s.Get(testNamespace, key, &got); !ok {
			t.Fatalf("missing %s", key)
		}
	}
	if st := s.Stats(); st.Entries != 2 {
		t.Fatalf("LRU stats: %+v", st)
	}
}

func TestLRUUsesAccessOrderWhenClockDoesNotAdvance(t *testing.T) {
	dir, now := t.TempDir(), clock()
	opts := Options{Now: now.now, MaxEntries: 2}
	s := openTest(t, dir, opts)
	putTest(t, s, "movie:1", map[string]string{"title": "A"})
	putTest(t, s, "movie:2", map[string]string{"title": "B"})
	var got map[string]string
	if _, ok := s.Get(testNamespace, "movie:1", &got); !ok {
		t.Fatal("missing A")
	}
	s.Close()
	s = openTest(t, dir, opts)
	putTest(t, s, "movie:3", map[string]string{"title": "C"})
	if _, ok := s.Get(testNamespace, "movie:2", &got); ok {
		t.Fatal("equal-time LRU lost persisted order")
	}
	if _, ok := s.Get(testNamespace, "movie:1", &got); !ok {
		t.Fatal("most recently used A was evicted")
	}
}

func TestByteEntryBudgetsAndAtomicOverwrite(t *testing.T) {
	dir, now := t.TempDir(), clock()
	s := openTest(t, dir, Options{Now: now.now, MaxBytes: 1800, MaxEntries: 10, MaxEntryBytes: 700})
	for i := 0; i < 10; i++ {
		now.add(time.Second)
		putTest(t, s, fmt.Sprintf("movie:%d", i), map[string]string{"title": strings.Repeat("public ", 60)})
		if st := s.Stats(); st.Bytes > st.MaxBytes || st.Entries > 2 {
			t.Fatalf("unbounded cache: %+v", st)
		}
	}
	putTest(t, s, "movie:9", map[string]string{"title": "Replacement"})
	var diskBytes int64
	rows, err := os.ReadDir(filepath.Join(dir, Directory))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if !ownedFile(row.Name()) {
			t.Fatalf("non-atomic leftover: %s", row.Name())
		}
		info, err := row.Info()
		if err != nil {
			t.Fatal(err)
		}
		diskBytes += info.Size()
	}
	if st := s.Stats(); st.Bytes != diskBytes {
		t.Fatalf("disk=%d stats=%+v", diskBytes, st)
	}
	if err := s.Put(testNamespace, "movie:huge", map[string]string{"title": strings.Repeat("x", 701)}, time.Hour); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("large entry accepted: %v", err)
	}
	for _, ttl := range []time.Duration{0, -time.Second, maxTTL + time.Second} {
		if err := s.Put(testNamespace, "movie:badttl", 1, ttl); !errors.Is(err, ErrInvalidTTL) {
			t.Fatalf("TTL %s: %v", ttl, err)
		}
	}
}

func TestPublicDTOsAndSensitiveStrings(t *testing.T) {
	s := openTest(t, t.TempDir(), Options{})
	good := []any{
		map[string]any{"tmdbId": "1", "type": "movie", "title": "春天", "ratings": map[string]string{"tmdb": "8.4", "rotten-critics": "95%"}, "ratingArtwork": map[string]string{"tmdb": "tmdb"}},
		map[string]any{"platforms": []any{map[string]any{"id": 1, "name": "Public network", "source": "tmdb-watch-provider", "logoUrl": "https://image.tmdb.org/t/p/w500/public-logo.png", "url": "https://www.themoviedb.org/movie/1/watch?locale=CN"}}},
		map[string]any{"tmdbId": "1", "source": "tmdb", "status": "Returning Series", "next": map[string]any{"id": 1, "name": "Episode 1", "airDate": "2027-01-01", "seasonNumber": 1, "episodeNumber": 1}},
		[]any{map[string]string{"ID": "1", "Kind": "tv", "Title": "Discovery", "Poster": "https://image.tmdb.org/t/p/w500/p.jpg", "Backdrop": "https://image.tmdb.org/t/p/w780/b.jpg", "Date": "2027-01-01"}},
	}
	for i, value := range good {
		if err := s.Put(testNamespace, fmt.Sprintf("public:%d", i), value, time.Hour); err != nil {
			t.Fatalf("public DTO %d: %v", i, err)
		}
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	bad := []any{
		map[string]any{"api_key": "opaque-secret"},
		map[string]any{"nested": []any{map[string]any{"AccessToken": "opaque-secret"}}},
		map[string]any{"Title": "https://10.0.0.8/emby/Items/1?X-Emby-Token=TOP_SECRET"},
		map[string]any{"name": "Bearer TOP_SECRET"},
		map[string]any{"Errors": map[string]string{"tmdb": "Authorization: Basic TOP_SECRET"}},
		map[string]any{"name": "token=TOP_SECRET"},
		map[string]any{"title": "api%5Fkey%3DTOP_SECRET"},
		map[string]any{"title": "api%25255Fkey%25253DTOP_SECRET"},
		map[string]any{"title": "public%00hidden"},
		map[string]any{"title": "https%3A%2F%2Flocalhost%2FItems%3Fapi_key%3DTOP_SECRET"},
		map[string]any{"title": "See https://private.example/Items"},
		map[string]any{"url": "https://user:TOP_SECRET@image.tmdb.org/t/p/w500/a.jpg"},
		map[string]any{"url": "https://image.tmdb.org.evil.example/t/p/w500/a.jpg"},
		map[string]any{"url": "https://image.tmdb.org/t/p/w500/a.jpg?api_key=TOP_SECRET"},
		map[string]any{"url": "https://www.themoviedb.org/movie/1/watch?locale=CN&session_id=TOP_SECRET"},
		map[string]any{"title": `C:\Users\Private\profile.json`},
		map[string]any{"title": "file:///home/private/profile"},
		map[string]any{"title": "eyJhbGciOiJIUzI1NiJ9.c2VjcmV0.signature"},
		map[string]any{"username": "private-account"},
		json.RawMessage(`{"title":"Bearer TOP_SECRET","title":"public"}`),
	}
	for i, value := range bad {
		if err := s.Put(testNamespace, fmt.Sprintf("unsafe:%d", i), value, time.Hour); !errors.Is(err, ErrUnsafe) {
			t.Fatalf("unsafe DTO %d accepted: %v", i, err)
		}
	}
	if st := s.Stats(); st.Entries != 0 || st.Bytes != 0 {
		t.Fatalf("unsafe values persisted: %+v", st)
	}
}

func TestNamespaceAndCredentialKeys(t *testing.T) {
	dir := t.TempDir()
	s := openTest(t, dir, Options{})
	for _, ns := range []string{"../source", "private:CN:v1:source", "public:cn:v1:source", "public:CN:v2:source", "public:CN:v1:account", "public:CN:v1:source:extra"} {
		if err := s.Put(ns, "movie:1", 1, time.Hour); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("namespace accepted: %s %v", ns, err)
		}
	}
	for _, key := range []string{"", "api_key=TOP_SECRET", "https://private.example/emby?token=TOP_SECRET", "authorization:Bearer TOP_SECRET", "movie:1:account_states"} {
		if err := s.Put(testNamespace, key, 1, time.Hour); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("key accepted: %v", err)
		}
	}
	putTest(t, s, "movie:314:tmdb", map[string]string{"title": "Public"})
	rows, err := os.ReadDir(filepath.Join(dir, Directory))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if !ownedFile(row.Name()) {
			t.Fatalf("raw file name: %s", row.Name())
		}
		b, err := os.ReadFile(filepath.Join(dir, Directory, row.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, raw := range []string{"movie:314:tmdb", "TOP_SECRET", testNamespace} {
			if bytes.Contains(b, []byte(raw)) || strings.Contains(row.Name(), raw) {
				t.Fatal("raw key or credential persisted")
			}
		}
	}
}

func TestPublicDiscoveryImageCDNsRemainScoped(t *testing.T) {
	dir := t.TempDir()
	s := openTest(t, dir, Options{})
	const namespace = "public:CN:v1:discovery"
	hosts := []string{"images.trakt.tv", "walter-r2.trakt.tv", "media.trakt.tv", "cdn.myanimelist.net", "lain.bgm.tv"}
	for i, host := range hosts {
		url := "https://" + host + "/images/public-cover.jpg"
		dto := map[string]any{"source": "jikan", "title": "高分动漫 · MyAnimeList", "items": []any{map[string]any{"source": "jikan", "id": "42", "kind": "series", "category": "anime", "title": "公共动漫", "poster": url}}}
		if err := s.Put(namespace, fmt.Sprintf("module:%d", i), dto, time.Hour); err != nil {
			t.Fatalf("public CDN %s: %v", host, err)
		}
		for _, bad := range []string{
			"http://" + host + "/images/a.jpg", "https://user:secret@" + host + "/a.jpg", "https://" + host + ":443/a.jpg",
			"https://" + host + "/a.jpg?token=SECRET", "https://" + host + "/a.jpg?", "https://" + host + "/a.jpg#SECRET",
			"https://" + host + "/../a.jpg", "https://" + host + "/%2e%2e/a.jpg", "https://" + host + "/a%2fb.jpg", "https://" + host + "/a//b.jpg",
			"https://" + host + ".private.example/a.jpg", "https://" + host + "/api/account", "https://10.0.0.1/emby/a.jpg?api_key=SECRET",
		} {
			if err := s.Put(namespace, "unsafe", map[string]string{"poster": bad}, time.Hour); !errors.Is(err, ErrUnsafe) {
				t.Fatalf("unsafe CDN URL accepted (%s): %v", host, err)
			}
		}
	}
	s.Close()
	s = openTest(t, dir, Options{})
	for i := range hosts {
		var dto map[string]any
		if _, ok := s.Get(namespace, fmt.Sprintf("module:%d", i), &dto); !ok {
			t.Fatalf("public discovery warm miss: %d", i)
		}
	}
}

func TestCorruptionFailsClosedOnGetAndReopen(t *testing.T) {
	cases := map[string]func(record, []byte) []byte{
		"truncated": func(_ record, b []byte) []byte { return b[:len(b)/2] },
		"checksum":  func(_ record, b []byte) []byte { return bytes.Replace(b, []byte("Public"), []byte("Edited"), 1) },
		"schema":    func(r record, _ []byte) []byte { r.Version++; b, _ := encodeRecord(r); return b },
		"unsafe string": func(r record, _ []byte) []byte {
			r.Payload = json.RawMessage(`{"title":"Bearer TOP_SECRET"}`)
			r.PayloadBytes = int64(len(r.Payload))
			b, _ := encodeRecord(r)
			return b
		},
		"wrong length": func(r record, _ []byte) []byte { r.PayloadBytes++; b, _ := encodeRecord(r); return b },
		"future": func(r record, _ []byte) []byte {
			r.StoredAt = r.StoredAt.Add(time.Hour)
			r.ExpiresAt = r.StoredAt.Add(time.Hour)
			r.AccessedAt = r.StoredAt
			b, _ := encodeRecord(r)
			return b
		},
		"duplicate header": func(_ record, b []byte) []byte { return append([]byte(`{"version":0,`), b[1:]...) },
		"oversize":         func(_ record, _ []byte) []byte { return bytes.Repeat([]byte("x"), (1<<20)+envelopeAllowance+1) },
	}
	for name, corrupt := range cases {
		t.Run(name, func(t *testing.T) {
			for _, reopen := range []bool{false, true} {
				dir, now := t.TempDir(), clock()
				s := openTest(t, dir, Options{Now: now.now})
				putTest(t, s, "movie:1", map[string]string{"title": "Public"})
				path := filepath.Join(dir, Directory, filename(hash(testNamespace), hash("movie:1")))
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				var r record
				if err := json.Unmarshal(b, &r); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, corrupt(r, b), 0600); err != nil {
					t.Fatal(err)
				}
				if reopen {
					s.Close()
					s = openTest(t, dir, Options{Now: now.now})
				}
				out := map[string]string{"title": "unchanged"}
				if _, ok := s.Get(testNamespace, "movie:1", &out); ok || out["title"] != "unchanged" {
					t.Fatalf("corrupt value escaped (reopen=%v): %#v", reopen, out)
				}
				if st := s.Stats(); st.Entries != 0 || st.Bytes != 0 {
					t.Fatalf("corrupt stats: %+v", st)
				}
			}
		})
	}
}

func TestClearOnlyOwnedNamespace(t *testing.T) {
	dir := t.TempDir()
	s := openTest(t, dir, Options{})
	putTest(t, s, "movie:1", map[string]string{"title": "Public"})
	sentinels := []string{filepath.Join(dir, "images", "sentinel"), filepath.Join(dir, "public-meta-v2", "sentinel"), filepath.Join(dir, Directory, "notes.txt")}
	for _, path := range sentinels {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("DO_NOT_DELETE"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	looksLikeFile := filepath.Join(dir, Directory, hash("directory")+".json")
	if err := os.Mkdir(looksLikeFile, 0700); err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(dir, Directory, ".pending-"+strings.Repeat("a", 32)+".tmp")
	if err := os.WriteFile(temp, []byte("interrupted"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	for _, path := range sentinels {
		b, err := os.ReadFile(path)
		if err != nil || string(b) != "DO_NOT_DELETE" {
			t.Fatalf("neighbor removed: %s %v", filepath.Base(path), err)
		}
	}
	if info, err := os.Stat(looksLikeFile); err != nil || !info.IsDir() {
		t.Fatal("clear removed unknown subdirectory")
	}
	if _, err := os.Stat(temp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary not removed: %v", err)
	}
	if st := s.Stats(); st.Entries != 0 || st.Bytes != 0 {
		t.Fatalf("clear stats: %+v", st)
	}
}

func waitForWaiters(t *testing.T, s *Store, want int) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		s.mu.Lock()
		n := 0
		for _, f := range s.flights {
			n += f.waiters
		}
		s.mu.Unlock()
		if n == want {
			return
		}
		select {
		case <-deadline.C:
			t.Fatalf("waiters=%d want=%d", n, want)
		case <-tick.C:
		}
	}
}

func TestLoadSingleflightAndWaiterCancellation(t *testing.T) {
	s := openTest(t, t.TempDir(), Options{})
	gate := make(chan struct{})
	var calls atomic.Int32
	fetch := func(ctx context.Context) (any, error) {
		calls.Add(1)
		select {
		case <-gate:
			return map[string]string{"title": "Public"}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	canceled := make(chan error, 1)
	go func() {
		var out map[string]string
		_, err := s.Load(ctx, testNamespace, "movie:1", &out, time.Hour, fetch)
		canceled <- err
	}()
	const followers = 12
	results := make(chan error, followers)
	for i := 0; i < followers; i++ {
		go func() {
			var out map[string]string
			_, err := s.Load(context.Background(), testNamespace, "movie:1", &out, time.Hour, fetch)
			if err == nil && out["title"] != "Public" {
				err = errors.New("wrong result")
			}
			results <- err
		}()
	}
	waitForWaiters(t, s, followers+1)
	cancel()
	if err := <-canceled; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	close(gate)
	for i := 0; i < followers; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 || s.Stats().Entries != 1 {
		t.Fatalf("calls=%d stats=%+v", calls.Load(), s.Stats())
	}
}

func TestClearPreventsInflightResurrection(t *testing.T) {
	s := openTest(t, t.TempDir(), Options{})
	gate, done := make(chan struct{}), make(chan error, 1)
	go func() {
		var out map[string]string
		_, err := s.Load(context.Background(), testNamespace, "movie:1", &out, time.Hour, func(context.Context) (any, error) { <-gate; return map[string]string{"title": "Public"}, nil })
		done <- err
	}()
	waitForWaiters(t, s, 1)
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	close(gate)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if st := s.Stats(); st.Entries != 0 || st.Bytes != 0 {
		t.Fatalf("inflight resurrected cache: %+v", st)
	}
	var out map[string]string
	if _, ok := s.Get(testNamespace, "movie:1", &out); ok {
		t.Fatal("cleared flight persisted")
	}
}

func TestFailuresNeverPersistOrLeak(t *testing.T) {
	s := openTest(t, t.TempDir(), Options{})
	var out map[string]string
	_, err := s.Load(context.Background(), testNamespace, "movie:1", &out, time.Hour, func(context.Context) (any, error) {
		return nil, errors.New("https://private.example?api_key=TOP_SECRET")
	})
	if !errors.Is(err, ErrFetch) || strings.Contains(err.Error(), "TOP_SECRET") || s.Stats().Entries != 0 {
		t.Fatalf("unsafe failure: %v", err)
	}
	_, err = s.Load(context.Background(), testNamespace, "movie:1", &out, time.Hour, func(context.Context) (any, error) { return map[string]string{"title": "Public"}, nil })
	if err != nil || out["title"] != "Public" {
		t.Fatalf("failure poisoned retry: %v", err)
	}
}

func TestLoadCancelsUnobservedFetch(t *testing.T) {
	s := openTest(t, t.TempDir(), Options{})
	ctx, cancel := context.WithCancel(context.Background())
	fetchDone := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		var out map[string]string
		_, err := s.Load(ctx, testNamespace, "movie:1", &out, time.Hour, func(ctx context.Context) (any, error) {
			<-ctx.Done()
			close(fetchDone)
			return map[string]string{"title": "Public"}, nil
		})
		done <- err
	}()
	waitForWaiters(t, s, 1)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("uncanceled waiter: %v", err)
	}
	select {
	case <-fetchDone:
	case <-time.After(5 * time.Second):
		t.Fatal("unobserved fetch was not canceled")
	}
	waitForWaiters(t, s, 0)
	if st := s.Stats(); st.Entries != 0 {
		t.Fatalf("canceled response persisted: %+v", st)
	}
}

func TestEmptyRootIsDisabledAndOutputIsAtomic(t *testing.T) {
	s := openTest(t, "", Options{})
	if err := s.Put(testNamespace, "movie:1", 1, time.Hour); !errors.Is(err, ErrDisabled) {
		t.Fatalf("empty root enabled: %v", err)
	}
	var out map[string]string
	if _, ok := s.Get(testNamespace, "movie:1", &out); ok {
		t.Fatal("disabled cache hit")
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	s = openTest(t, t.TempDir(), Options{})
	putTest(t, s, "movie:1", map[string]any{"title": "Public", "number": "not-an-integer"})
	var target struct {
		Title  string `json:"title"`
		Number int    `json:"number"`
	}
	target.Title = "unchanged"
	if _, ok := s.Get(testNamespace, "movie:1", &target); ok || target.Title != "unchanged" {
		t.Fatalf("partial decode escaped: %+v", target)
	}
}

func TestSymlinksDoNotEscapeNamespace(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	link := filepath.Join(dir, "linked-parent")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip("symlinks unavailable in this test environment")
	}
	if s, err := Open(link, Options{}); !errors.Is(err, ErrUnavailable) {
		if s != nil {
			s.Close()
		}
		t.Fatalf("linked parent accepted: %v", err)
	}
	s := openTest(t, dir, Options{})
	target := filepath.Join(outside, "sentinel")
	if err := os.WriteFile(target, []byte("DO_NOT_READ_OR_DELETE"), 0600); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, Directory, filename(hash(testNamespace), hash("movie:1")))
	if err := os.Symlink(target, name); err != nil {
		t.Fatal(err)
	}
	var out any
	if _, ok := s.Get(testNamespace, "movie:1", &out); ok {
		t.Fatal("symlink hit")
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "DO_NOT_READ_OR_DELETE" {
		t.Fatal("symlink target changed")
	}
}
