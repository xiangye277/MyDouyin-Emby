package meta

// A live read of a real entry, kept out of the way of the ordinary run: it
// needs the viewer's own key, and a way to reach api.themoviedb.org, whose
// name is answered by a poisoned DNS on many networks. TMDB_IP pins the
// address the connection goes to while the certificate is still checked
// against the name, which is how a machine behind such a resolver can still
// test the real thing.

import (
	"context"
	"net"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestLiveEntryParses(t *testing.T) {
	key, ip := os.Getenv("TMDB_KEY"), os.Getenv("TMDB_IP")
	if key == "" || ip == "" {
		t.Skip("TMDB_KEY and TMDB_IP are not set")
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", net.JoinHostPort(ip, "443"))
	}}
	defer tr.CloseIdleConnections()
	c := &Client{TMDBKey: key, HTTP: &http.Client{Transport: tr, Timeout: 30 * time.Second}}
	for _, probe := range []struct {
		kind Kind
		id   int64
	}{
		{KindMovie, 1538497},
		{KindSeries, 203483},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		w, err := c.TMDBWork(ctx, probe.kind, probe.id)
		cancel()
		if err != nil {
			t.Fatalf("%s %d: %v", probe.kind, probe.id, err)
		}
		t.Logf("%s %d: %q %d | tagline %q | %d cast %d crew | dir %v | cert %q | %d kw | %d rec | %d langs %d countries | trailer %q",
			probe.kind, probe.id, w.Title, w.Year, w.Tagline, len(w.Cast), len(w.Crew),
			w.Directors, w.Certification, len(w.Keywords), len(w.Recommend),
			len(w.Languages), len(w.CountryNames), w.Trailer)
	}
}

// TestLiveThroughTheDialer reads a real entry over the client's own transport,
// proxy off, on a network whose name service answers the wrong address: this is
// what the window does, and it is the only test that proves the whole path.
func TestLiveThroughTheDialer(t *testing.T) {
	key := os.Getenv("TMDB_KEY")
	if key == "" {
		t.Skip("TMDB_KEY is not set")
	}
	c := &Client{TMDBKey: key}
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	w, err := c.TMDBWork(ctx, KindMovie, 1538497)
	if err != nil {
		t.Fatalf("no entry through the dialer: %v", err)
	}
	t.Logf("%q in %v — %d cast, %d kc, cert %q, %d rec",
		w.Title, time.Since(start).Round(10*time.Millisecond), len(w.Cast), len(w.Keywords), w.Certification, len(w.Recommend))
	list, err := c.TMDBSearch(ctx, "两京十五日")
	if err != nil || len(list) == 0 {
		t.Fatalf("search through the dialer: %v (%d)", err, len(list))
	}
	t.Logf("search: %q %d, %v total", list[0].Title, list[0].Year, time.Since(start).Round(10*time.Millisecond))
}
