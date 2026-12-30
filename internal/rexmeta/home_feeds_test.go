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
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func homeTestNow() time.Time {
	return time.Date(2026, 12, 31, 3, 15, 0, 0, time.FixedZone("test+8", 8*3600))
}

func homeMock(t *testing.T, handler roundTripFunc, config Config) *Client {
	t.Helper()
	noEnv(t)
	config.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Scheme != "https" || r.URL.User != nil || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("nonpublic request")
		}
		if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) > 6*time.Second {
			t.Error("home request exceeded its six-second budget")
		}
		switch r.URL.Host {
		case "api.trakt.tv":
			if r.Header.Get("Trakt-Api-Key") != DefaultTraktClientID || r.Header.Get("Trakt-Api-Version") != "2" {
				t.Error("public Trakt application headers missing")
			}
		case "www.themoviedb.org", "movie.douban.com":
			if r.Header.Get("Trakt-Api-Key") != "" {
				t.Error("Trakt header crossed source boundary")
			}
		default:
			t.Error("unexpected home metadata origin")
			return nil, errors.New("unexpected_origin")
		}
		return handler(r)
	})}
	return New(config)
}

func homeResponse(r *http.Request, body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
}

func homeMedia(id int, title string) map[string]any {
	return map[string]any{"ids": map[string]any{"trakt": id, "tmdb": 1000 + id, "imdb": "tt1234567"}, "title": title, "year": 1990, "rating": 8.5, "votes": 20, "images": map[string]any{"poster": []string{"https://private.invalid/a.jpg", "media.trakt.tv/shows/1/medium/poster.webp"}, "fanart": []string{"media.trakt.tv/shows/1/medium/fanart.webp"}}}
}

func homeEvent(id, episode int, at string, genres []string) map[string]any {
	show := homeMedia(id, fmt.Sprintf("Observed show %d", id))
	show["genres"] = genres
	show["network"] = "Sample network"
	return map[string]any{"first_aired": at, "show": show, "episode": map[string]any{"ids": map[string]any{"trakt": episode}, "season": 1, "number": episode, "first_aired": at}}
}

func encodeHome(t *testing.T, value any) string {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestHomeWeeklyUsesObservedCountsAndNativeIdentity(t *testing.T) {
	valid := map[string]any{"watcher_count": 100, "play_count": 130, "movie": homeMedia(1, "Observed movie")}
	other := map[string]any{"watcher_count": 99, "play_count": 150, "movie": homeMedia(2, "Second movie")}
	missing := map[string]any{"watcher_count": 5, "movie": homeMedia(3, "Missing count")}
	negative := map[string]any{"watcher_count": -1, "play_count": 2, "movie": homeMedia(4, "Negative count")}
	contradict := map[string]any{"watcher_count": 6, "play_count": 5, "movie": homeMedia(5, "Impossible counts")}
	large := map[string]any{"watcher_count": int64(1e12) + 1, "play_count": int64(1e12) + 1, "movie": homeMedia(6, "Huge count")}
	rows := []any{valid, other, valid, missing, negative, contradict, large}
	requests := 0
	c := homeMock(t, func(r *http.Request) (*http.Response, error) {
		requests++
		if r.URL.Host != "api.trakt.tv" || r.URL.Path != "/movies/watched/weekly" || r.URL.Query().Get("limit") != "20" || r.URL.Query().Get("extended") != "full,images" {
			t.Error("wrong weekly endpoint")
		}
		return homeResponse(r, encodeHome(t, rows)), nil
	}, Config{})
	out, err := c.HomeFeed(context.Background(), HomeFeedRequest{Section: "weekly", Now: homeTestNow()})
	if err != nil || out.Section != "weekly" || out.Source != "trakt" || out.Semantics != "weekly-watch-count" || out.Region != "GLOBAL" || out.Timezone != "Asia/Shanghai" || out.AsOfDate != "2026-12-31" || len(out.Items) != 2 || requests != 1 {
		t.Fatalf("weekly contract: %#v %v", out, err)
	}
	first := out.Items[0]
	if first.ID != "1" || first.TMDBID != "1001" || first.IMDBID != "tt1234567" || first.WeekWatchers != 100 || first.WeekPlays != 130 || first.Kind != "movie" || first.Poster == "" || !first.AirsAt.IsZero() {
		t.Fatalf("weekly identity/metrics: %#v", first)
	}
	if out.Items[1].ID != "2" {
		t.Fatal("provider watched ranking was silently sorted by a different metric")
	}
	encoded := encodeHome(t, out)
	if strings.Contains(encoded, "private.invalid") || strings.Contains(encoded, "growth") || strings.Contains(encoded, "percentChange") {
		t.Fatal("unsafe URL or invented trend persisted")
	}
}

func TestHomeCalendarOneRequestAndShanghaiMidnightBoundaries(t *testing.T) {
	rows := []any{
		homeEvent(1, 1, "2026-12-30T15:59:59Z", []string{"anime"}), // Yesterday locally.
		homeEvent(2, 2, "2026-12-30T16:00:00Z", []string{"animation"}),
		homeEvent(2, 3, "2026-12-30T18:00:00Z", []string{"animation"}), // Same show, later episode.
		homeEvent(3, 4, "2026-12-31T15:59:59Z", []string{"anime"}),
		homeEvent(4, 5, "2026-12-31T16:00:00Z", []string{"anime"}), // Tomorrow locally.
		homeEvent(5, 6, "2026-12-31T10:00:00Z", []string{"drama"}),
		homeEvent(6, 7, "2027-01-06T15:59:59Z", []string{"animation"}),
		homeEvent(7, 8, "2027-01-06T16:00:00Z", []string{"animation"}), // Outside seven local days.
	}
	requests := 0
	c := homeMock(t, func(r *http.Request) (*http.Response, error) {
		requests++
		if r.URL.Path != "/calendars/all/shows/2026-12-30/8" {
			t.Errorf("wrong UTC coverage: %s", r.URL.Path)
		}
		return homeResponse(r, encodeHome(t, rows)), nil
	}, Config{})
	onAir, anime, err := c.HomeCalendar(context.Background(), HomeFeedRequest{Now: homeTestNow()})
	if err != nil || requests != 1 || len(onAir.Items) != 5 || len(anime.Items) != 2 {
		t.Fatalf("calendar counts: %d %d requests=%d err=%v", len(onAir.Items), len(anime.Items), requests, err)
	}
	if onAir.Region != "GLOBAL" || anime.Region != "GLOBAL" || anime.Semantics != "calendar-local-date-animation" || onAir.Semantics != "calendar-next-7-local-days" {
		t.Fatal("calendar scope mislabelled")
	}
	if anime.Items[0].ID != "2" || anime.Items[0].EpisodeID != "2" || anime.Items[1].ID != "3" || anime.Items[0].Network != "Sample network" {
		t.Fatalf("day/duplicate selection wrong: %#v", anime.Items)
	}
	for _, item := range anime.Items {
		if item.AirDate != "2026-12-31" || item.AirsAt.Location().String() != "Asia/Shanghai" || item.Year != 1990 || item.AirDate == fmt.Sprint(item.Year) {
			t.Fatalf("premiere year substituted for current episode: %#v", item)
		}
	}
	// Each surface owns its slices/maps. UI callers can safely retain both.
	onAir.Items[0].Title = "caller mutation"
	onAir.Diagnostics["caller"] = "local"
	if anime.Items[0].Title == "caller mutation" || anime.Diagnostics["caller"] != "" {
		t.Fatal("calendar outputs share mutable state")
	}
}

func TestHomeCalendarDSTUsesLocalDateNotTwentyFourHours(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name              string
		now               time.Time
		start, last, next string
		wantDate          string
	}{
		{"spring", time.Date(2026, 3, 8, 12, 0, 0, 0, location), "2026-03-08T05:00:00Z", "2026-03-09T03:59:59Z", "2026-03-09T04:00:00Z", "2026-03-08"},
		{"fall", time.Date(2026, 11, 1, 12, 0, 0, 0, location), "2026-11-01T04:00:00Z", "2026-11-02T04:59:59Z", "2026-11-02T05:00:00Z", "2026-11-01"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := homeMock(t, func(r *http.Request) (*http.Response, error) {
				return homeResponse(r, encodeHome(t, []any{homeEvent(1, 1, tc.start, []string{"animation"}), homeEvent(2, 2, tc.last, []string{"animation"}), homeEvent(3, 3, tc.next, []string{"animation"})})), nil
			}, Config{})
			onAir, anime, err := c.HomeCalendar(context.Background(), HomeFeedRequest{Timezone: "America/New_York", Now: tc.now})
			if err != nil || anime.AsOfDate != tc.wantDate || len(anime.Items) != 2 || len(onAir.Items) != 3 {
				t.Fatalf("DST contract: %#v %#v %v", onAir, anime, err)
			}
		})
	}
}

func TestHomeCalendarRejectsAmbiguousDatesAndBadIdentities(t *testing.T) {
	valid := homeEvent(1, 1, "2026-12-31T01:00:00Z", []string{"animation"})
	mismatch := homeEvent(2, 2, "2026-12-31T01:00:00Z", []string{"animation"})
	mismatch["episode"].(map[string]any)["first_aired"] = "2026-12-31T02:00:00Z"
	noZone := homeEvent(3, 3, "2026-12-31T01:00:00", []string{"animation"})
	badSeason := homeEvent(4, 4, "2026-12-31T01:00:00Z", []string{"animation"})
	badSeason["episode"].(map[string]any)["season"] = -1
	badID := homeEvent(5, 5, "2026-12-31T01:00:00Z", []string{"animation"})
	badID["show"].(map[string]any)["ids"] = map[string]any{"trakt": 0, "tmdb": 123}
	badOptional := homeEvent(6, 6, "2026-12-31T01:00:00Z", []string{"animation"})
	badOptional["show"].(map[string]any)["ids"] = map[string]any{"trakt": 6, "tmdb": -1, "imdb": "https://private.invalid"}
	c := homeMock(t, func(r *http.Request) (*http.Response, error) {
		return homeResponse(r, encodeHome(t, []any{valid, mismatch, noZone, badSeason, badID, badOptional})), nil
	}, Config{})
	onAir, anime, err := c.HomeCalendar(context.Background(), HomeFeedRequest{Now: homeTestNow()})
	if err != nil || len(onAir.Items) != 2 || len(anime.Items) != 2 {
		t.Fatalf("unsafe rows retained: %#v %v", onAir, err)
	}
	if onAir.Items[1].ID != "6" || onAir.Items[1].TMDBID != "" || onAir.Items[1].IMDBID != "" {
		t.Fatalf("optional IDs guessed: %#v", onAir.Items[1])
	}
}

func TestHomeCalendarLimitsAndNoTodayIsNotFallback(t *testing.T) {
	var rows []any
	for i := 1; i <= 40; i++ {
		rows = append(rows, homeEvent(i, i, "2027-01-01T01:00:00Z", []string{"animation"}))
	}
	requests := 0
	c := homeMock(t, func(r *http.Request) (*http.Response, error) {
		requests++
		return homeResponse(r, encodeHome(t, rows)), nil
	}, Config{})
	onAir, anime, err := c.HomeCalendar(context.Background(), HomeFeedRequest{Now: homeTestNow()})
	if err != nil || len(onAir.Items) != 20 || len(anime.Items) != 0 || requests != 1 {
		t.Fatalf("limit/empty date contract: %d %d %v", len(onAir.Items), len(anime.Items), err)
	}
	got, err := c.HomeFeed(context.Background(), HomeFeedRequest{Section: "anime-today", Now: homeTestNow()})
	if err != nil || got.Section != "anime-today" || len(got.Items) != 0 || requests != 2 {
		t.Fatal("empty today invented a popular fallback")
	}
}

func TestHomeFeedInputValidationDoesNotRequest(t *testing.T) {
	c := homeMock(t, func(*http.Request) (*http.Response, error) {
		t.Error("invalid request reached transport")
		return nil, errors.New("unexpected")
	}, Config{})
	for _, req := range []HomeFeedRequest{{Section: "private"}, {Section: "weekly", Region: "WORLD"}, {Section: "weekly", Timezone: "Local"}, {Section: "weekly", Timezone: "../../profile"}, {Section: "weekly", Timezone: "Not/AZone"}, {Section: "weekly", Now: time.Date(1, 1, 1, 1, 0, 0, 0, time.UTC)}} {
		if _, err := c.HomeFeed(context.Background(), req); err == nil {
			t.Fatalf("invalid request accepted: %#v", req)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.HomeFeed(ctx, HomeFeedRequest{Section: "weekly"}); err == nil || err.Error() != "home_canceled" {
		t.Fatalf("cancel: %v", err)
	}
	if _, _, err := c.HomeCalendar(ctx, HomeFeedRequest{}); err == nil || err.Error() != "home_canceled" {
		t.Fatalf("calendar cancel: %v", err)
	}
	var missing *Client
	if _, err := missing.HomeFeed(context.Background(), HomeFeedRequest{Section: "weekly"}); err == nil {
		t.Fatal("nil client accepted")
	}
}

func TestHomeFeedFailuresAreBoundedRedactedAndIndependent(t *testing.T) {
	for _, failure := range []string{"403", "redirect", "transport", "timeout", "oversize", "gzip", "null", "object", "malformed"} {
		t.Run(failure, func(t *testing.T) {
			c := homeMock(t, func(r *http.Request) (*http.Response, error) {
				switch failure {
				case "403":
					res := homeResponse(r, "PRIVATE response")
					res.StatusCode = 403
					return res, nil
				case "redirect":
					res := homeResponse(r, "")
					res.StatusCode = 302
					res.Header.Set("Location", "https://private.invalid?api_key=PRIVATE")
					return res, nil
				case "transport":
					return nil, errors.New("https://private.invalid?api_key=PRIVATE")
				case "timeout":
					<-r.Context().Done()
					return nil, r.Context().Err()
				case "oversize":
					return homeResponse(r, strings.Repeat("x", 129)), nil
				case "gzip":
					var b bytes.Buffer
					gz := gzip.NewWriter(&b)
					gz.Write([]byte(strings.Repeat("x", 129)))
					gz.Close()
					res := homeResponse(r, b.String())
					res.Header.Set("Content-Encoding", "gzip")
					return res, nil
				case "null":
					return homeResponse(r, "null"), nil
				case "object":
					return homeResponse(r, `{"error":"PRIVATE"}`), nil
				default:
					return homeResponse(r, `[{"show":PRIVATE]`), nil
				}
			}, Config{Timeout: 20 * time.Millisecond, MaxResponseBytes: 128})
			out, err := c.HomeFeed(context.Background(), HomeFeedRequest{Section: "weekly"})
			if err == nil || len(out.Items) != 0 || strings.Contains(err.Error(), "PRIVATE") || strings.Contains(err.Error(), "private.invalid") {
				t.Fatalf("unsafe failure: %#v %v", out, err)
			}
			onAir, anime, err := c.HomeCalendar(context.Background(), HomeFeedRequest{Now: homeTestNow()})
			if err == nil || len(onAir.Items) != 0 || len(anime.Items) != 0 || strings.Contains(err.Error(), "PRIVATE") {
				t.Fatalf("unsafe calendar failure: %v", err)
			}
		})
	}
}

func TestHomeNowPlayingNeverSubstitutesWeeklyOrReleaseCalendar(t *testing.T) {
	for _, status := range []int{403, 200} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			requests := 0
			c := homeMock(t, func(r *http.Request) (*http.Response, error) {
				requests++
				if r.URL.String() != beijingCinemaURL {
					t.Error("now playing called an unrelated source")
				}
				res := homeResponse(r, `<html><title>In Theatres</title><a href="/movie/1-old-movie">A premiere date is not region proof</a></html>`)
				res.StatusCode = status
				return res, nil
			}, Config{})
			out, err := c.HomeFeed(context.Background(), HomeFeedRequest{Section: "now-playing", Now: homeTestNow()})
			if err == nil || len(out.Items) != 0 || requests != 1 || out.Region != "CN-BJ" || out.Source != "douban" {
				t.Fatalf("invented cinema feed: %#v %v requests=%d", out, err, requests)
			}
			want := "douban_cinema_identity_mismatch"
			if status == 403 {
				want = "douban_cinema_http_403"
			}
			if err.Error() != want {
				t.Fatalf("now playing error=%v", err)
			}
		})
	}
}

func TestHomeFeedJSONKeepsProviderAndCalendarFields(t *testing.T) {
	onAir := newHomeFeed(homeRequest{HomeFeedRequest: HomeFeedRequest{Now: homeTestNow()}, location: time.FixedZone("+8", 8*3600), start: homeTestNow()}, "on-air")
	onAir.Items = []HomeFeedItem{{DiscoveryItem: DiscoveryItem{Source: "trakt", ID: "77", TMDBID: "88", IMDBID: "tt1234567", Kind: "series", Title: "Public show"}, EpisodeID: "99", Season: 2, Episode: 3, AirsAt: homeTestNow(), AirDate: "2026-12-31"}}
	var roundTrip HomeFeed
	if err := json.Unmarshal([]byte(encodeHome(t, onAir)), &roundTrip); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(roundTrip.Items[0].DiscoveryItem, onAir.Items[0].DiscoveryItem) || !roundTrip.Items[0].AirsAt.Equal(onAir.Items[0].AirsAt) || roundTrip.Items[0].EpisodeID != "99" {
		t.Fatal("home DTO lost provider identity/calendar information")
	}
}

// Explicit opt-in only: two public JSON requests. The separately gated cinema
// probe uses the fixed Beijing page, never the previously denied TMDB page.
// No images, trailers, media bytes, private keys or profile access.
func TestHomeFeedsLiveMetadataOnly(t *testing.T) {
	if os.Getenv("REX_HOME_FEEDS_SMOKE") != "1" {
		t.Skip("set REX_HOME_FEEDS_SMOKE=1 for public metadata-only smoke")
	}
	noEnv(t)
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	t.Cleanup(tr.CloseIdleConnections)
	c := New(Config{HTTPClient: &http.Client{Transport: tr}, Timeout: 6 * time.Second, MaxResponseBytes: 3 << 20})
	now := time.Now()
	req := HomeFeedRequest{Timezone: "Asia/Shanghai", Region: "CN", Now: now}
	start := time.Now()
	req.Section = "weekly"
	weekly, err := c.HomeFeed(context.Background(), req)
	if err != nil {
		t.Errorf("weekly actual source=%s", err.Error())
	} else {
		t.Logf("weekly source=%s semantics=%s items=%d elapsedMs=%d mediaDownloads=0", weekly.Source, weekly.Semantics, len(weekly.Items), time.Since(start).Milliseconds())
		if len(weekly.Items) == 0 {
			t.Error("live weekly empty")
		}
	}
	start = time.Now()
	req.Section = ""
	onAir, anime, err := c.HomeCalendar(context.Background(), req)
	if err != nil {
		t.Errorf("calendar actual source=%s", err.Error())
	} else {
		t.Logf("calendar source=%s region=%s timezone=%s date=%s onAir=%d animeToday=%d elapsedMs=%d requests=1 mediaDownloads=0", onAir.Source, onAir.Region, onAir.Timezone, onAir.AsOfDate, len(onAir.Items), len(anime.Items), time.Since(start).Milliseconds())
		for _, item := range anime.Items {
			if item.AirDate != anime.AsOfDate || item.AirsAt.IsZero() || item.EpisodeID == "" {
				t.Error("live anime date/identity invalid")
			}
		}
	}
	if os.Getenv("REX_HOME_NOW_PLAYING_SMOKE") == "1" {
		start = time.Now()
		req.Section = "now-playing"
		movies, err := c.HomeFeed(context.Background(), req)
		if err != nil {
			t.Logf("now-playing source=%s region=%s result=%s elapsedMs=%d items=%d mediaDownloads=0", movies.Source, movies.Region, err.Error(), time.Since(start).Milliseconds(), len(movies.Items))
		} else if movies.Region != "CN-BJ" || movies.Source != "douban" || movies.Semantics != "beijing-now-playing" {
			t.Error("cinema success lost the verified Beijing sample scope")
		}
	}
}
