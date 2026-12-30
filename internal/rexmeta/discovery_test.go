package rexmeta

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func discoveryNoEnv(t *testing.T) {
	t.Helper()
	noEnv(t)
	profile := t.TempDir()
	for _, name := range []string{"APPDATA", "LOCALAPPDATA", "USERPROFILE", "HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(name, profile)
	}
	for _, name := range []string{"MYEMBY_GATEWAY_URL", "MYEMBY_GATEWAY_KEY", "EMBY_URL", "EMBY_TOKEN"} {
		t.Setenv(name, "")
	}
}

func discoveryRequestOK(r *http.Request) bool {
	if r.Method != http.MethodGet || r.URL.Scheme != "https" || r.URL.User != nil || r.URL.Fragment != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
		return false
	}
	switch r.URL.Host + r.URL.Path {
	case "api.trakt.tv/movies/trending", "api.trakt.tv/movies/watched/weekly", "api.trakt.tv/shows/trending":
		return r.URL.Query().Get("limit") == "20" && r.URL.Query().Get("extended") == "full,images" && len(r.URL.Query()) == 2 && r.Header.Get("Trakt-Api-Version") == "2" && r.Header.Get("Trakt-Api-Key") == DefaultTraktClientID
	case "api.jikan.moe/v4/top/anime":
		return r.URL.RawQuery == "limit=20" && r.Header.Get("Trakt-Api-Key") == ""
	case "api.bgm.tv/calendar":
		return r.URL.RawQuery == "" && r.Header.Get("Trakt-Api-Key") == ""
	}
	return false
}

func discoveryHTTP(t *testing.T, handler func(*http.Request) (*http.Response, error)) *http.Client {
	t.Helper()
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if !discoveryRequestOK(r) {
			t.Error("non-public or unexpected discovery request")
			return nil, errors.New("unexpected_discovery_request")
		}
		return handler(r)
	})}
}

func discoveryResponse(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestPublicDiscoveryWithoutTMDBKey(t *testing.T) {
	discoveryNoEnv(t)
	var requests atomic.Int32
	hc := discoveryHTTP(t, func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		switch r.URL.Host {
		case "api.trakt.tv":
			return discoveryResponse(`[{"movie":{"title":" Public movie ","year":2025,"rating":8.4,"votes":20,"ids":{"trakt":51,"tmdb":42,"imdb":"tt1234567"},"images":{"poster":["https://private.example/secret.jpg","images.trakt.tv/posters/a.jpg"],"fanart":["https://walter-r2.trakt.tv/fanart/a.webp"]}}},{"movie":{"title":"duplicate","ids":{"trakt":51}}}]`), nil
		case "api.jikan.moe":
			return discoveryResponse(`{"data":[{"mal_id":51,"tmdb_id":999,"title":" Anime film ","type":"Movie","year":2001,"score":9.1,"scored_by":100,"images":{"jpg":{"large_image_url":"https://private.example/secret.jpg","image_url":"https://cdn.myanimelist.net/images/anime/a.jpg"}}},{"mal_id":52,"title":"Anime series","type":"TV","year":9999,"score":99,"scored_by":100}]}`), nil
		case "api.bgm.tv":
			return discoveryResponse(`[{"weekday":{"id":3},"items":[{"id":51,"type":2,"name":"Japanese name","name_cn":" 中文动漫 ","air_date":"2026-12-01","images":{"large":"https://private.example/secret.jpg","common":"https://lain.bgm.tv/pic/cover/c/a.jpg"}},{"id":52,"type":3,"name":"Not animation"}]},{"weekday":{"id":9},"items":[{"id":53,"type":2,"name":"Invalid day"}]}]`), nil
		}
		return nil, errors.New("unexpected")
	})
	// A supplied TMDB bridge must not be called either: no remapping is needed.
	c := New(Config{HTTPClient: hc, TMDBFetch: func(context.Context, string, map[string]any) (any, error) {
		t.Error("public discovery called TMDB")
		return nil, ErrTMDBNotConfigured
	}})
	if c.tmdbKey != "" {
		t.Fatal("test inherited TMDB credential")
	}
	popular, err := c.DiscoverPublic(context.Background(), "popular")
	if err != nil || popular.Source != "trakt" || popular.Title != "Trakt 热门电影" || len(popular.Items) != 1 {
		t.Fatalf("trakt: %#v %v", popular, err)
	}
	trakt := popular.Items[0]
	if trakt.ID != "51" || trakt.TMDBID != "42" || trakt.IMDBID != "tt1234567" || trakt.Kind != "movie" || trakt.Title != "Public movie" || trakt.Score != "8.4" || trakt.Poster == "" || trakt.Backdrop == "" {
		t.Fatalf("trakt identity: %#v", trakt)
	}
	top, err := c.DiscoverPublic(context.Background(), "top-rated")
	if err != nil || top.Source != "jikan" || !strings.Contains(top.Title, "动漫") || len(top.Items) != 2 {
		t.Fatalf("jikan: %#v %v", top, err)
	}
	for _, item := range top.Items {
		if item.TMDBID != "" || item.Category != "anime" {
			t.Fatalf("MAL ID disguised as TMDB: %#v", item)
		}
	}
	if top.Items[0].ID != "51" || top.Items[0].Kind != "movie" || top.Items[0].Score != "9.1" || top.Items[0].Poster != "https://cdn.myanimelist.net/images/anime/a.jpg" || top.Items[1].Kind != "series" || top.Items[1].Year != 0 || top.Items[1].Score != "" {
		t.Fatalf("anime labels/validation: %#v", top.Items)
	}
	weekly, err := c.DiscoverPublic(context.Background(), "on-air")
	if err != nil || weekly.Source != "bangumi" || !strings.Contains(weekly.Title, "本周动漫") || len(weekly.Items) != 1 {
		t.Fatalf("bangumi: %#v %v", weekly, err)
	}
	item := weekly.Items[0]
	if item.ID != "51" || item.TMDBID != "" || item.Title != "中文动漫" || item.Category != "anime" || item.Weekday != 3 || item.Year != 2026 || item.Poster != "https://lain.bgm.tv/pic/cover/c/a.jpg" {
		t.Fatalf("weekly identity: %#v", item)
	}
	if requests.Load() != 3 {
		t.Fatalf("unexpected metadata/remapping/image requests: %d", requests.Load())
	}
}

func TestPublicDiscoveryImagesAreFixedHTTPS(t *testing.T) {
	good := map[string]string{"images.trakt.tv/posters/a.jpg": "https://images.trakt.tv/posters/a.jpg", "media.trakt.tv/posters/a.webp": "https://media.trakt.tv/posters/a.webp", "//lain.bgm.tv/pic/cover/a.jpg": "https://lain.bgm.tv/pic/cover/a.jpg", "https://CDN.MYANIMELIST.NET/images/anime/a.webp": "https://cdn.myanimelist.net/images/anime/a.webp", "https://walter-r2.trakt.tv/images/a.png": "https://walter-r2.trakt.tv/images/a.png"}
	for raw, want := range good {
		if got := PublicDiscoveryImage(raw); got != want {
			t.Fatalf("public image: %q => %q", raw, got)
		}
	}
	for _, raw := range []string{"http://lain.bgm.tv/a.jpg", "https://localhost/a.jpg", "https://user:secret@lain.bgm.tv/a.jpg", "https://lain.bgm.tv:443/a.jpg", "https://lain.bgm.tv/a.jpg?token=SECRET", "https://lain.bgm.tv/a.jpg?", "https://lain.bgm.tv/a.jpg#SECRET", "https://lain.bgm.tv/../a.jpg", "https://lain.bgm.tv/%2e%2e/a.jpg", "https://lain.bgm.tv/a%2fb.jpg", "https://lain.bgm.tv/a//b.jpg", "https://lain.bgm.tv.evil.example/a.jpg", "https://lain.bgm.tv/api/account", "data:image/png;base64,private", "https://lain.bgm.tv/" + strings.Repeat("a", 2048) + ".jpg"} {
		if PublicDiscoveryImage(raw) != "" {
			t.Fatalf("unsafe image accepted: %q", raw)
		}
	}
}

func TestPublicDiscoveryTraktFallbacks(t *testing.T) {
	for _, tc := range []struct{ section, primary, endpoint, title, kind, wrapper string }{
		{"top-rated", "jikan", "/movies/watched/weekly", "本周热看电影 · Trakt", "movie", "movie"},
		{"on-air", "bangumi", "/shows/trending", "热门剧集 · Trakt", "series", "show"},
	} {
		t.Run(tc.section, func(t *testing.T) {
			discoveryNoEnv(t)
			calls := 0
			c := New(Config{Timeout: 30 * time.Second, HTTPClient: discoveryHTTP(t, func(r *http.Request) (*http.Response, error) {
				calls++
				deadline, ok := r.Context().Deadline()
				if !ok {
					t.Fatal("unbounded public request")
				}
				if r.URL.Host != "api.trakt.tv" {
					if time.Until(deadline) > 1500*time.Millisecond {
						t.Error("primary exceeded 1.5-second budget")
					}
					return nil, errors.New("https://private.example?api_key=SECRET")
				}
				if r.URL.Path != tc.endpoint || time.Until(deadline) > 6500*time.Millisecond {
					t.Error("wrong fallback endpoint/budget")
				}
				return discoveryResponse(fmt.Sprintf(`[{%q:{"title":"Observed fallback","year":2025,"ids":{"trakt":77,"tmdb":88},"images":{"poster":["images.trakt.tv/posters/a.jpg"]}}}]`, tc.wrapper)), nil
			})})
			out, err := c.DiscoverPublic(context.Background(), tc.section)
			if err != nil || out.Source != "trakt" || out.Title != tc.title || out.FallbackFrom != tc.primary || out.PrimaryError != tc.primary+"_request_failed" || len(out.Items) != 1 || calls != 2 {
				t.Fatalf("fallback: %#v %v calls=%d", out, err, calls)
			}
			item := out.Items[0]
			if item.Kind != tc.kind || item.ID != "77" || item.TMDBID != "88" || item.Category != "" || item.Weekday != 0 {
				t.Fatalf("invented fallback identity/schedule: %#v", item)
			}
		})
	}
}

func TestPublicDiscoveryDeadlineAndPrimaryTimeout(t *testing.T) {
	discoveryNoEnv(t)
	c := New(Config{HTTPClient: discoveryHTTP(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.trakt.tv" {
			return nil, context.DeadlineExceeded
		}
		return discoveryResponse(`[{"show":{"title":"Public show","ids":{"trakt":9}}}]`), nil
	})})
	out, err := c.DiscoverPublic(context.Background(), "on-air")
	if err != nil || out.PrimaryError != "bangumi_timeout" || out.Source != "trakt" {
		t.Fatalf("primary timeout fallback: %#v %v", out, err)
	}
	var calls atomic.Int32
	c = New(Config{Timeout: 30 * time.Second, HTTPClient: discoveryHTTP(t, func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = c.DiscoverPublic(ctx, "top-rated")
	if err == nil || err.Error() != "discovery_timeout" || calls.Load() != 1 || time.Since(start) > time.Second {
		t.Fatalf("parent deadline not honored: %v calls=%d", err, calls.Load())
	}
}

func TestPublicDiscoveryBoundsAndInvalidRows(t *testing.T) {
	discoveryNoEnv(t)
	var rows []map[string]any
	for i := 1; i <= 30; i++ {
		rows = append(rows, map[string]any{"mal_id": i, "title": fmt.Sprintf("Anime %d", i), "type": "TV"})
	}
	rows = append([]map[string]any{{"mal_id": -1, "title": "bad ID"}, {"mal_id": 40, "title": strings.Repeat("长", 301)}, {"mal_id": 41, "title": "control\x00title"}, {"mal_id": 42, "title": " "}}, rows...)
	raw, _ := json.Marshal(map[string]any{"data": rows})
	c := New(Config{HTTPClient: discoveryHTTP(t, func(*http.Request) (*http.Response, error) { return discoveryResponse(string(raw)), nil })})
	got, err := c.DiscoverPublic(context.Background(), "top-rated")
	if err != nil || len(got.Items) != 20 || got.Items[0].ID != "1" || got.Items[19].ID != "20" {
		t.Fatalf("bounded rows: %d %v", len(got.Items), err)
	}
}

func TestPublicDiscoveryRejectsFailuresWithoutLeaking(t *testing.T) {
	for _, section := range []string{"popular", "top-rated", "on-air"} {
		for _, failure := range []string{"transport", "redirect", "status", "invalid-json", "invalid-shape", "null", "oversize", "gzip-oversize", "timeout"} {
			t.Run(section+"/"+failure, func(t *testing.T) {
				discoveryNoEnv(t)
				hc := discoveryHTTP(t, func(r *http.Request) (*http.Response, error) {
					switch failure {
					case "transport":
						return nil, errors.New("https://private.example?api_key=SECRET")
					case "timeout":
						<-r.Context().Done()
						return nil, r.Context().Err()
					case "redirect":
						response := discoveryResponse("")
						response.StatusCode = 302
						response.Header.Set("Location", "https://private.example?api_key=SECRET")
						return response, nil
					case "status":
						response := discoveryResponse("SECRET private response")
						response.StatusCode = 429
						return response, nil
					case "invalid-json":
						return discoveryResponse(`{"data":SECRET`), nil
					case "invalid-shape":
						return discoveryResponse(`{"message":"SECRET private response"}`), nil
					case "null":
						return discoveryResponse(`null`), nil
					case "oversize":
						return discoveryResponse(strings.Repeat("x", 200)), nil
					case "gzip-oversize":
						var b bytes.Buffer
						gz := gzip.NewWriter(&b)
						gz.Write([]byte(strings.Repeat("x", 200)))
						gz.Close()
						response := discoveryResponse(b.String())
						response.Header.Set("Content-Encoding", "gzip")
						return response, nil
					}
					return nil, errors.New("unexpected")
				})
				// Client.New strips an inherited cookie jar as well as redirects.
				jar, _ := cookiejar.New(nil)
				u, _ := url.Parse("https://api.bgm.tv")
				jar.SetCookies(u, []*http.Cookie{{Name: "private", Value: "SECRET"}})
				hc.Jar = jar
				c := New(Config{HTTPClient: hc, MaxResponseBytes: 128, Timeout: 10 * time.Millisecond})
				got, err := c.DiscoverPublic(context.Background(), section)
				if err == nil || len(got.Items) != 0 || strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "http") && failure != "status" {
					t.Fatalf("unsafe failure: %v", err)
				}
			})
		}
	}
}

func TestPublicDiscoveryUnsupportedSectionDoesNotRequest(t *testing.T) {
	discoveryNoEnv(t)
	c := New(Config{HTTPClient: discoveryHTTP(t, func(*http.Request) (*http.Response, error) {
		t.Error("unsupported section made request")
		return nil, errors.New("unexpected")
	})})
	if _, err := c.DiscoverPublic(context.Background(), "https://private.example"); err == nil || err.Error() != "discovery_unsupported_section" {
		t.Fatalf("section validation: %v", err)
	}
	var missing *Client
	if _, err := missing.DiscoverPublic(nil, "popular"); err == nil {
		t.Fatal("nil client accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.DiscoverPublic(ctx, "popular"); err == nil || err.Error() != "discovery_canceled" {
		t.Fatalf("canceled request: %v", err)
	}
}

// Explicit opt-in only. This performs exactly three public JSON GETs; the
// transport rejects every image, media or non-allowlisted metadata request.
func TestPublicDiscoveryLiveMetadataOnly(t *testing.T) {
	if os.Getenv("REX_PUBLIC_DISCOVERY_SMOKE") != "1" {
		t.Skip("set REX_PUBLIC_DISCOVERY_SMOKE=1 for public metadata-only smoke")
	}
	discoveryNoEnv(t)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	t.Cleanup(transport.CloseIdleConnections)
	hc := discoveryHTTP(t, func(r *http.Request) (*http.Response, error) {
		response, err := transport.RoundTrip(r)
		if err != nil || r.URL.Host != "api.trakt.tv" {
			return response, err
		}
		// Diagnose missing artwork using only this metadata response, never
		// by following an image URL or printing returned title/URL strings.
		raw, readErr := io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
		response.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		response.Body = io.NopCloser(bytes.NewReader(raw))
		var rows []struct {
			Movie struct {
				Images json.RawMessage `json:"images"`
			} `json:"movie"`
		}
		if json.Unmarshal(raw, &rows) == nil {
			imageRows, posters := 0, 0
			for _, row := range rows {
				if len(row.Movie.Images) > 0 && string(row.Movie.Images) != "null" {
					imageRows++
					var images struct {
						Poster []string `json:"poster"`
					}
					if json.Unmarshal(row.Movie.Images, &images) == nil {
						posters += len(images.Poster)
					}
				}
			}
			t.Logf("Trakt metadata rows=%d imageObjects=%d rawPosterValues=%d", len(rows), imageRows, posters)
		}
		return response, nil
	})
	c := New(Config{HTTPClient: hc, Timeout: 15 * time.Second, MaxResponseBytes: 4 << 20})
	for _, section := range []string{"popular", "top-rated", "on-air"} {
		t.Run(section, func(t *testing.T) {
			out, err := c.DiscoverPublic(context.Background(), section)
			if err != nil {
				t.Fatalf("public metadata result=%s", err.Error())
			}
			withImages := 0
			for _, item := range out.Items {
				if item.Poster != "" {
					withImages++
				}
				if item.Source != out.Source || item.ID == "" {
					t.Fatal("invalid provider identity")
				}
			}
			t.Logf("public metadata source=%s items=%d posterURLs=%d mediaDownloads=0", out.Source, len(out.Items), withImages)
			if len(out.Items) == 0 {
				t.Error("public endpoint returned no usable entries")
			}
		})
	}
}

func TestPublicDiscoveryLiveTraktFallbacksOnly(t *testing.T) {
	if os.Getenv("REX_PUBLIC_DISCOVERY_SMOKE") != "1" {
		t.Skip("explicit metadata-only smoke opt-in required")
	}
	discoveryNoEnv(t)
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	t.Cleanup(transport.CloseIdleConnections)
	c := New(Config{Timeout: 8 * time.Second, HTTPClient: discoveryHTTP(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.trakt.tv" {
			t.Error("fallback smoke requested other provider")
			return nil, errors.New("unexpected_endpoint")
		}
		res, err := transport.RoundTrip(r)
		if err != nil {
			return res, err
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, (4<<20)+1))
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		res.Body = io.NopCloser(bytes.NewReader(raw))
		var rows []struct {
			Movie traktDiscoveryMedia `json:"movie"`
			Show  traktDiscoveryMedia `json:"show"`
		}
		if json.Unmarshal(raw, &rows) == nil && len(rows) > 0 {
			media := rows[0].Movie
			if media.IDs.Trakt == 0 {
				media = rows[0].Show
			}
			if len(media.Images.Poster) > 0 {
				reference := media.Images.Poster[0]
				if !strings.Contains(reference, "://") {
					reference = "https://" + strings.TrimPrefix(reference, "//")
				}
				u, parseErr := url.Parse(reference)
				if parseErr == nil {
					var queryKeys []string
					for key := range u.Query() {
						queryKeys = append(queryKeys, key)
					}
					sort.Strings(queryKeys)
					t.Logf("metadata artwork shape host=%s extension=%s queryKeys=%v rawPath=%t", u.Hostname(), path.Ext(u.Path), queryKeys, u.RawPath != "")
				}
			}
		}
		return res, nil
	})})
	for _, tc := range []struct{ endpoint, title, kind string }{{"/movies/watched/weekly", "本周热看电影 · Trakt", "movie"}, {"/shows/trending", "热门剧集 · Trakt", "series"}} {
		t.Run(tc.kind, func(t *testing.T) {
			out, err := c.traktDiscoveryFeed(context.Background(), tc.endpoint, tc.title, tc.kind)
			if err != nil {
				t.Fatalf("public fallback result=%s", err.Error())
			}
			posters := 0
			for _, item := range out.Items {
				if item.Poster != "" {
					posters++
				}
				if item.Kind != tc.kind || item.Source != "trakt" || item.ID == "" {
					t.Fatal("invalid fallback identity")
				}
			}
			t.Logf("public fallback endpoint=%s items=%d posterURLs=%d mediaDownloads=0", tc.endpoint, len(out.Items), posters)
			if len(out.Items) == 0 {
				t.Error("fallback returned no usable metadata")
			}
		})
	}
}
