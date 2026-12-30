package rexmeta

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func cinemaFixtureItem(id int, title string) string {
	return fmt.Sprintf(`<li id="%d" class="list-item" data-subject="%d" data-title="%s" data-category="nowplaying" data-showed="True" data-release="1986" data-region="美国" data-score="0" data-enough="False"><a href="https://movie.douban.com/subject/%d/?from=playing_poster">%s</a><img src="https://private.invalid/never-fetch.jpg"></li>`, id, id, title, id, title)
}

func cinemaFixture(items string) string {
	return `<html><head><title>北京 - 在线购票&amp;影讯</title></head><body><h1>北京 - 在线购票&amp;影讯</h1><div id="nowplaying"><h2>正在上映</h2><ul class="lists">` + items + `</ul></div><div id="upcoming"><h2>即将上映</h2>` + cinemaFixtureItem(999, "不应混入的待映条目") + `</div></body></html>`
}

func cinemaMock(t *testing.T, handler roundTripFunc, config Config) *Client {
	t.Helper()
	noEnv(t)
	config.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.String() != beijingCinemaURL || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Trakt-Api-Key") != "" {
			t.Error("cinema request escaped fixed no-auth public page")
		}
		if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) > 6*time.Second {
			t.Error("unbounded cinema request")
		}
		return handler(r)
	})}
	return New(config)
}

func TestHomeCinemaBeijingExactIdentityWithoutMediaOrDetails(t *testing.T) {
	requests := 0
	c := cinemaMock(t, func(r *http.Request) (*http.Response, error) {
		requests++
		return homeResponse(r, cinemaFixture(cinemaFixtureItem(101, "真实片名一")+cinemaFixtureItem(102, "真实片名二"))), nil
	}, Config{})
	out, err := c.HomeFeed(context.Background(), HomeFeedRequest{Section: "now-playing", Now: homeTestNow(), Timezone: "America/New_York"})
	if err != nil || out.Source != "douban" || out.Semantics != "beijing-now-playing" || out.Region != "CN-BJ" || out.Title != "正在热映 · 北京院线" || out.Timezone != "Asia/Shanghai" || out.AsOfDate != "2026-12-31" || len(out.Items) != 2 || requests != 1 {
		t.Fatalf("Beijing source contract: %#v %v requests=%d", out, err, requests)
	}
	for i, item := range out.Items {
		if item.ID != fmt.Sprint(101+i) || item.Source != "douban" || item.Kind != "movie" || item.TMDBID != "" || item.IMDBID != "" || item.Poster != "" || item.Backdrop != "" || item.Score != "" || item.Year != 0 || !item.AirsAt.IsZero() {
			t.Fatalf("unverified metadata was borrowed: %#v", item)
		}
	}
	if strings.Contains(encodeHome(t, out), "private.invalid") {
		t.Fatal("untrusted image URL reached public DTO")
	}
}

func TestHomeCinemaBeijingProofAndIdentityFailClosed(t *testing.T) {
	good := cinemaFixture(cinemaFixtureItem(101, "公共影片"))
	for _, tc := range []struct{ name, body string }{
		{"wrong city", strings.ReplaceAll(good, "北京 - 在线购票", "上海 - 在线购票")},
		{"footer not city proof", `<title>电影</title><h1>电影</h1><footer>北京豆网公司</footer>` + `<div id="nowplaying"><h2>正在上映</h2>` + cinemaFixtureItem(101, "公共影片") + `</div>`},
		{"no city heading", strings.Replace(good, `<h1>北京 - 在线购票&amp;影讯</h1>`, `<h1>电影</h1>`, 1)},
		{"no nowplaying section", strings.Replace(good, `id="nowplaying"`, `id="popular"`, 1)},
		{"duplicate section", strings.Replace(good, `</body>`, `<div id="nowplaying"><h2>正在上映</h2></div></body>`, 1)},
		{"wrong heading", strings.Replace(good, `<h2>正在上映</h2>`, `<h2>热门电影</h2>`, 1)},
		{"zero subject", strings.Replace(good, `data-subject="101"`, `data-subject="0"`, 1)},
		{"negative subject", strings.Replace(good, `data-subject="101"`, `data-subject="-101"`, 1)},
		{"ambiguous subject", strings.Replace(good, `data-subject="101"`, `data-subject="00101"`, 1)},
		{"ID mismatch", strings.Replace(good, `data-subject="101"`, `data-subject="102"`, 1)},
		{"duplicate subject attribute", strings.Replace(good, `data-subject="101"`, `data-subject="101" data-subject="102"`, 1)},
		{"unreleased item", strings.Replace(good, `data-showed="True"`, `data-showed="False"`, 1)},
		{"upcoming category", strings.Replace(good, `data-category="nowplaying"`, `data-category="upcoming"`, 1)},
		{"empty title", strings.Replace(good, `data-title="公共影片"`, `data-title=" "`, 1)},
		{"oversized title", strings.Replace(good, `data-title="公共影片"`, `data-title="`+strings.Repeat("长", 301)+`"`, 1)},
		{"wrong linked identity", strings.Replace(good, `/subject/101/`, `/subject/102/`, 1)},
		{"wrong linked origin", strings.Replace(good, `https://movie.douban.com/subject/101/`, `https://private.invalid/subject/101/`, 1)},
		{"credential query", strings.Replace(good, `?from=playing_poster`, `?api_key=secret`, 1)},
		{"challenge", `<html><title>访问验证</title><form action="https://accounts.douban.com/login"><input name="captcha"></form></html>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items, err := parseBeijingCinema([]byte(tc.body))
			if err == nil || len(items) != 0 {
				t.Fatalf("unverified cinema page accepted: %#v %v", items, err)
			}
		})
	}
}

func TestHomeCinemaBeijingOnlyVerifiedSubtreeAndTwentyItems(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 30; i++ {
		b.WriteString(cinemaFixtureItem(i, fmt.Sprintf("Public %d", i)))
	}
	b.WriteString(cinemaFixtureItem(1, "Duplicate"))
	items, err := parseBeijingCinema([]byte(cinemaFixture(b.String())))
	if err != nil || len(items) != 20 {
		t.Fatalf("bound: %d %v", len(items), err)
	}
	for i, item := range items {
		if item.ID != fmt.Sprint(i+1) {
			t.Fatal("source ordering changed or upcoming merged")
		}
	}
	nested := cinemaFixture(cinemaFixtureItem(1, "Public") + `<div id="upcoming">` + cinemaFixtureItem(2, "Hidden upcoming") + `</div>`)
	items, err = parseBeijingCinema([]byte(nested))
	if err != nil || len(items) != 1 || items[0].ID != "1" {
		t.Fatalf("nested upcoming escaped: %#v %v", items, err)
	}
}

func TestHomeCinemaBeijingNoRedirectCookieOrRetry(t *testing.T) {
	for _, failure := range []string{"redirect", "403", "transport", "timeout", "oversize", "gzip"} {
		t.Run(failure, func(t *testing.T) {
			requests := 0
			c := cinemaMock(t, func(r *http.Request) (*http.Response, error) {
				requests++
				switch failure {
				case "redirect":
					res := homeResponse(r, "")
					res.StatusCode = 302
					res.Header.Set("Location", "https://accounts.douban.com/login?token=PRIVATE")
					return res, nil
				case "403":
					res := homeResponse(r, "PRIVATE response")
					res.StatusCode = 403
					return res, nil
				case "transport":
					return nil, errors.New("https://private.invalid?token=PRIVATE")
				case "timeout":
					<-r.Context().Done()
					return nil, r.Context().Err()
				case "oversize":
					return homeResponse(r, strings.Repeat("x", 129)), nil
				default:
					var b bytes.Buffer
					gz := gzip.NewWriter(&b)
					gz.Write([]byte(strings.Repeat("x", 129)))
					gz.Close()
					res := homeResponse(r, b.String())
					res.Header.Set("Content-Encoding", "gzip")
					return res, nil
				}
			}, Config{Timeout: 20 * time.Millisecond, MaxResponseBytes: 128})
			jar, _ := cookiejar.New(nil)
			u, _ := url.Parse(beijingCinemaURL)
			jar.SetCookies(u, []*http.Cookie{{Name: "private", Value: "PRIVATE"}})
			c.http.Jar = jar
			out, err := c.HomeFeed(context.Background(), HomeFeedRequest{Section: "now-playing", Now: homeTestNow()})
			if err == nil || len(out.Items) != 0 || requests != 1 || strings.Contains(err.Error(), "PRIVATE") {
				t.Fatalf("unsafe failure/retry: %#v %v requests=%d", out, err, requests)
			}
			want := map[string]string{"redirect": "douban_cinema_redirect_blocked", "403": "douban_cinema_http_403", "transport": "douban_cinema_request_failed", "timeout": "douban_cinema_timeout", "oversize": "douban_cinema_response_too_large", "gzip": "douban_cinema_response_too_large"}[failure]
			if err.Error() != want {
				t.Fatalf("stable error: got=%v want=%s", err, want)
			}
		})
	}
}

func TestHomeCinemaOtherRegionMakesNoRequest(t *testing.T) {
	c := cinemaMock(t, func(*http.Request) (*http.Response, error) {
		t.Error("unverified region made request")
		return nil, errors.New("unexpected")
	}, Config{})
	for _, region := range []string{"US", "JP", "HK", "GB"} {
		out, err := c.HomeFeed(context.Background(), HomeFeedRequest{Section: "now-playing", Region: region, Now: homeTestNow()})
		if err == nil || err.Error() != "home_now_playing_region_unavailable" || len(out.Items) != 0 || out.Source != "" {
			t.Fatalf("region fallback invented: %#v %v", out, err)
		}
	}
}

// One fixed, public metadata page; never the subject/detail/image links it
// contains. A redirect or denial is reported without retry or challenge work.
func TestHomeCinemaBeijingLiveMetadataOnly(t *testing.T) {
	if os.Getenv("REX_BEIJING_CINEMA_SMOKE") != "1" {
		t.Skip("explicit public cinema metadata-only smoke opt-in required")
	}
	noEnv(t)
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	t.Cleanup(tr.CloseIdleConnections)
	requests := 0
	c := New(Config{Timeout: 6 * time.Second, HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.URL.String() != beijingCinemaURL || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			return nil, errors.New("cinema_unexpected_request")
		}
		return tr.RoundTrip(r)
	})}})
	start := time.Now()
	out, err := c.HomeFeed(context.Background(), HomeFeedRequest{Section: "now-playing", Region: "CN", Timezone: "Asia/Shanghai"})
	if err != nil {
		t.Fatalf("public cinema actual result=%s requests=%d mediaDownloads=0", err.Error(), requests)
	}
	if requests != 1 || len(out.Items) == 0 || out.Region != "CN-BJ" || out.Semantics != "beijing-now-playing" {
		t.Fatalf("unverified actual feed: %#v", out)
	}
	for _, item := range out.Items {
		if item.Source != "douban" || cinemaSubjectID(item.ID) == "" || item.TMDBID != "" || item.IMDBID != "" || item.Poster != "" || item.Backdrop != "" {
			t.Fatal("actual feed leaked guessed identity/image")
		}
	}
	t.Logf("public cinema source=%s region=%s timezone=%s date=%s items=%d elapsedMs=%d requests=%d subjectRequests=0 mediaDownloads=0", out.Source, out.Region, out.Timezone, out.AsOfDate, len(out.Items), time.Since(start).Milliseconds(), requests)
}
