package rex

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMetadataNetworkPolicy(t *testing.T) {
	for _, raw := range []string{
		"http://api.trakt.tv/movies/trending", "https://localhost/calendar", "https://127.0.0.1/calendar", "https://[::1]/calendar", "https://169.254.169.254/latest/meta-data", "https://api.rexnow.tv/api", "https://api.trakt.tv.evil.test/movies/trending", "https://user:pass@api.trakt.tv/movies/trending", "https://api.trakt.tv:444/movies/trending", "https://api.trakt.tv/users/private/history", "https://raw.githubusercontent.com/other/repository/file", "https://api.jikan.moe/v4/anime/movie.mp4", "https://api.jikan.moe/v4/anime/../private", "https://api.jikan.moe/v4/anime/%2e%2e/private",
	} {
		if _, err := allowedMetadataURL(raw, "GET"); err == nil {
			t.Errorf("allowed %s", raw)
		}
	}
	for _, raw := range []string{"https://api.trakt.tv/movies/trending?page=1", "https://api.jikan.moe/v4/top/anime", "https://bgm.tv/anime/browser", "https://www.rottentomatoes.com/browse/movies_at_home/sort:popular"} {
		if _, err := allowedMetadataURL(raw, "GET"); err != nil {
			t.Errorf("blocked %s", raw)
		}
	}
	if _, err := allowedMetadataURL("https://api.trakt.tv/movies/trending", "POST"); err == nil {
		t.Fatal("write method allowed")
	}
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "192.168.1.1", "169.254.1.1", "100.64.0.1", "0.0.0.0", "::1", "::ffff:127.0.0.1", "fe80::1", "fc00::1", "224.0.0.1", "192.0.2.1", "2001:db8::1"} {
		if publicIP(netip.MustParseAddr(ip)) {
			t.Errorf("public IP accepted: %s", ip)
		}
	}
	if !publicIP(netip.MustParseAddr("8.8.8.8")) {
		t.Fatal("public IP refused")
	}
	for _, path := range []string{"https://evil.test/path", "//evil.test/movie/1", "/movie/../../account", "/movie/%2e%2e/account", "/movie/1?api_key=x", "/account/1"} {
		if validTMDBPath(path) {
			t.Errorf("TMDB path allowed: %s", path)
		}
	}
}

func TestMetadataRedirectHeadersAndBytes(t *testing.T) {
	t.Run("redirect", func(t *testing.T) {
		var calls atomic.Int32
		s, err := newSession(context.Background(), Config{HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls.Add(1)
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://127.0.0.1/private"}}, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
		})}}, true)
		if err != nil {
			t.Fatal(err)
		}
		defer s.close()
		_, err = s.httpRequest(context.Background(), httpInput{URL: "https://api.jikan.moe/v4/top/anime", Decodable: true})
		if err == nil || calls.Load() != 1 {
			t.Fatalf("redirect err=%v calls=%d", err, calls.Load())
		}
	})
	t.Run("headers", func(t *testing.T) {
		var calls atomic.Int32
		s, err := newSession(context.Background(), Config{HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls.Add(1)
			return reply(req, "application/json", "{}"), nil
		})}}, true)
		if err != nil {
			t.Fatal(err)
		}
		defer s.close()
		for _, header := range []string{"Authorization", "Cookie", "Host", "Proxy-Authorization"} {
			_, err = s.httpRequest(context.Background(), httpInput{URL: "https://api.jikan.moe/v4/top/anime", Decodable: true, Headers: map[string]any{header: "fixture-not-secret"}})
			if err == nil {
				t.Errorf("allowed header %s", header)
			}
		}
		if calls.Load() != 0 {
			t.Fatal("unsafe header reached transport")
		}
	})
	t.Run("bytes", func(t *testing.T) {
		s, err := newSession(context.Background(), Config{MaxResponseBytes: 32, HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			res := reply(req, "application/json", strings.Repeat("x", 100))
			res.ContentLength = -1
			return res, nil
		})}}, true)
		if err != nil {
			t.Fatal(err)
		}
		defer s.close()
		_, err = s.httpRequest(context.Background(), httpInput{URL: "https://api.jikan.moe/v4/top/anime", Decodable: true})
		if err == nil || err.Error() != "metadata_response_limit" {
			t.Fatalf("body limit err=%v", err)
		}
	})
	t.Run("media", func(t *testing.T) {
		s, err := newSession(context.Background(), Config{HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) { return reply(req, "video/mp4", "not-read"), nil })}}, true)
		if err != nil {
			t.Fatal(err)
		}
		defer s.close()
		_, err = s.httpRequest(context.Background(), httpInput{URL: "https://api.jikan.moe/v4/top/anime", Decodable: true})
		if err == nil {
			t.Fatal("media content accepted")
		}
	})
}

type cancelledBody struct{ ctx context.Context }

func (b cancelledBody) Read([]byte) (int, error) { <-b.ctx.Done(); return 0, b.ctx.Err() }
func (b cancelledBody) Close() error             { return nil }

func TestMetadataBodyCancellationAndRequestBudget(t *testing.T) {
	t.Run("body", func(t *testing.T) {
		s, err := newSession(context.Background(), Config{HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: cancelledBody{req.Context()}, ContentLength: -1, Request: req}, nil
		})}}, true)
		if err != nil {
			t.Fatal(err)
		}
		defer s.close()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		_, err = s.httpRequest(ctx, httpInput{URL: "https://api.jikan.moe/v4/top/anime", Decodable: true})
		if err == nil || err.Error() != "metadata_timeout" {
			t.Fatalf("body cancellation err=%v", err)
		}
	})
	t.Run("budget", func(t *testing.T) {
		var calls atomic.Int32
		s, err := newSession(context.Background(), Config{TMDBGet: func(context.Context, string, map[string]any) (any, error) { calls.Add(1); return map[string]any{}, nil }}, true)
		if err != nil {
			t.Fatal(err)
		}
		defer s.close()
		var result []any
		err = runFixtureScript(t, s, `(async()=>{const work=[];for(let i=0;i<70;i++){try{work.push(Widget.tmdb.get('/movie/1').catch(()=>null))}catch(e){}}return await Promise.all(work)})()`, &result)
		if err != nil || calls.Load() > maxRequests || s.warnings()["metadata_request_limit"] == 0 {
			t.Fatalf("request budget calls=%d warnings=%v err=%v", calls.Load(), s.warnings(), err)
		}
	})
	t.Run("sanitized", func(t *testing.T) {
		r := New(Config{TMDBGet: func(context.Context, string, map[string]any) (any, error) {
			return nil, errors.New("secret-example-token https://host/path")
		}})
		_, err := r.Run(context.Background(), "05_MakkaPakka-ALL.js", "routeTrendsHub", map[string]any{"hub_source": "imdb"})
		if err == nil || strings.Contains(err.Error(), "secret-example-token") {
			t.Fatalf("unsafe error=%v", err)
		}
	})
}
