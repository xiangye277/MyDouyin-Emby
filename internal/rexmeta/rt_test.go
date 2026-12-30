package rexmeta

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/net/html"
)

func TestRTSearchExactTitleYearTypeNotFirstOrGuessedSlug(t *testing.T) {
	var searches, scores atomic.Int32
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			searches.Add(1)
			if r.URL.Query().Get("search") != "Exact Title" {
				t.Error("incorrect public search query")
			}
			io.WriteString(w, `<search-page-result type="movie">
<search-page-media-row releaseyear="2021"><a slot="title" href="/m/first_wrong_year">Exact Title</a></search-page-media-row>
<search-page-media-row releaseyear="2020"><a slot="title" href="/m/second_similar">Exact Title II</a></search-page-media-row>
<search-page-media-row releaseyear="2020"><a slot="title" href="/tv/third_wrong_type">Exact Title</a></search-page-media-row>
<search-page-media-row releaseyear="2020"><a slot="thumbnail" href="/m/not_a_title"><img alt="Exact Title"></a><a slot="title" href="https://www.rottentomatoes.com/m/canonical_opaque_id">  EXACT   Title </a></search-page-media-row>
</search-page-result>`)
		case "/m/canonical_opaque_id":
			scores.Add(1)
			io.WriteString(w, `<media-scorecard><rt-text slot="criticsScore">92%</rt-text><rt-text slot="audience-score">81%</rt-text></media-scorecard>`)
		default:
			t.Errorf("RT guessed/selected wrong path: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	critics, audience, err := New(Config{HTTPClient: hc}).rtRatings(context.Background(), "movie", "", []string{"Exact Title"}, "2020")
	if err != nil || critics != "92%" || audience != "81%" || searches.Load() != 1 || scores.Load() != 1 {
		t.Fatalf("RT exact result = %q %q %v", critics, audience, err)
	}
}

func TestRTSearchRejectsAmbiguityAndIncompleteIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, rows, want string
	}{
		{"ambiguous", `<search-page-media-row releaseyear="2020"><a href="/m/a">Exact</a></search-page-media-row><search-page-media-row releaseyear="2020"><a href="/m/b">Exact</a></search-page-media-row>`, "rt_ambiguous_match"},
		{"wrong year", `<search-page-media-row releaseyear="2019"><a href="/m/a">Exact</a></search-page-media-row>`, "rt_no_exact_match"},
		{"wrong title", `<search-page-media-row releaseyear="2020"><a href="/m/a">Not Exact</a></search-page-media-row>`, "rt_no_exact_match"},
		{"external link", `<search-page-media-row releaseyear="2020"><a href="https://elsewhere.invalid/m/a">Exact</a></search-page-media-row>`, "rt_no_exact_match"},
		{"unknown markup", `<a href="/m/guessed">Exact (2020)</a>`, "rt_no_exact_match"},
		{"missing year", `<search-page-media-row><a href="/m/a">Exact</a></search-page-media-row>`, "rt_no_exact_match"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if r.URL.Path != "/search" {
					t.Error("RT requested unverified title page")
				}
				io.WriteString(w, tc.rows)
			})
			critics, audience, err := New(Config{HTTPClient: hc}).rtRatings(context.Background(), "movie", "", []string{"Exact"}, "2020")
			if err == nil || err.Error() != tc.want || critics != "" || audience != "" || hits.Load() != 1 {
				t.Fatalf("unverified result: %q, %q, %v", critics, audience, err)
			}
		})
	}
	var hits atomic.Int32
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1) })
	c := New(Config{HTTPClient: hc})
	for _, tc := range []struct{ slug, title, year, code string }{
		{"", "Exact", "", "rt_identity_required"},
		{"", "", "2020", "rt_identity_required"},
		{"https://elsewhere.invalid/m/title", "", "", "rt_invalid_slug"},
		{"../other", "", "", "rt_invalid_slug"},
	} {
		_, _, err := c.rtRatings(context.Background(), "movie", tc.slug, []string{tc.title}, tc.year)
		if err == nil || err.Error() != tc.code {
			t.Errorf("identity error = %v", err)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("incomplete identity reached RT")
	}
}

func TestRTScoreMarkupVariantsRangesAndRecommendationIsolation(t *testing.T) {
	for _, tc := range []struct{ name, body, critics, audience string }{
		{"camel slots", `<rt-text slot="criticsScore">73%</rt-text><rt-text slot="audienceScore">87%</rt-text>`, "73%", "87%"},
		{"hyphen slots and nested text", `<media-scorecard><rt-text slot='critics-score'><b>100%</b></rt-text><rt-text slot='audience-score'> 0% </rt-text></media-scorecard>`, "100%", "0%"},
		{"legacy board", `<score-board tomatometerscore="60" audiencescore="59"></score-board>`, "60%", "59%"},
		{"legacy pairs", `<score-pairs tomatometerscore="83" audiencescore="94"></score-pairs>`, "83%", "94%"},
		{"invalid scores", `<rt-text slot="criticsScore">101%</rt-text><rt-text slot="audienceScore">-1%</rt-text>`, "", ""},
		{"unrated", `<rt-text slot="criticsScore">--</rt-text><rt-text slot="audienceScore">No score yet</rt-text>`, "", ""},
		{"recommendation before main", `<media-card><rt-text slot="criticsScore">99%</rt-text></media-card><media-scorecard><rt-text slot="criticsScore">71%</rt-text><rt-text slot="audienceScore">80%</rt-text></media-scorecard>`, "71%", "80%"},
		{"unscoped conflicting values", `<rt-text slot="criticsScore">10%</rt-text><rt-text slot="criticsScore">95%</rt-text>`, "", ""},
		{"duplicate equal scores", `<rt-text slot="criticsScore">75%</rt-text><rt-text slot="criticsScore">75%</rt-text>`, "75%", ""},
		{"script and template ignored", `<script>"<rt-text slot='criticsScore'>99%</rt-text>"</script><template><rt-text slot="criticsScore">99%</rt-text></template>`, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := html.Parse(strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			critics, audience := rtScores(doc)
			if critics != tc.critics || audience != tc.audience {
				t.Fatalf("scores = %q %q, want %q %q", critics, audience, tc.critics, tc.audience)
			}
		})
	}
}

func TestRTSearchTVStartYearAndEscapedTitle(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<search-page-media-row startyear="2024"><a href="/tv/opaque_series">Tom &amp; Jerry</a></search-page-media-row>`))
	matches := rtSearchMatches(doc, "tv", map[string]bool{"tom & jerry": true}, "2024")
	if !matches["opaque_series"] || len(matches) != 1 {
		t.Fatalf("TV search identity = %#v", matches)
	}
	if len(rtSearchMatches(doc, "movie", map[string]bool{"tom & jerry": true}, "2024")) != 0 {
		t.Fatal("TV result was accepted as a movie")
	}
}

func TestFetchUsesVerifiedTMDBEnglishIdentityForRT(t *testing.T) {
	noEnv(t)
	hc := mockHTTP(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host + r.URL.Path {
		case "api.themoviedb.org/3/movie/1":
			io.WriteString(w, `{"id":1,"title":"中文标题","original_title":"원래 제목","original_language":"ko","release_date":"2020-02-03","vote_average":0,"vote_count":0,"translations":{"translations":[{"iso_639_1":"en","iso_3166_1":"US","data":{"title":"Verified English"}}]}}`)
		case "api.themoviedb.org/3/movie/1/watch/providers":
			io.WriteString(w, `{"id":1,"results":{}}`)
		case "api.trakt.tv/search/tmdb/1":
			io.WriteString(w, `[]`)
		case "www.rottentomatoes.com/search":
			if r.URL.Query().Get("search") == "中文标题" {
				io.WriteString(w, `<search-page-result type="movie"></search-page-result>`)
				return
			}
			if r.URL.Query().Get("search") != "Verified English" {
				t.Error("RT did not use verified English translation")
			}
			io.WriteString(w, `<search-page-media-row releaseyear="2020"><a href="/m/opaque_slug">Verified English</a></search-page-media-row>`)
		case "www.rottentomatoes.com/m/opaque_slug":
			io.WriteString(w, `<rt-text slot="critics-score">90%</rt-text>`)
		default:
			t.Error(fmt.Sprint("unexpected path ", r.Host, r.URL.Path))
			http.NotFound(w, r)
		}
	})
	client := New(Config{TMDBKey: "fixture-key", HTTPClient: hc})
	for _, req := range []Request{{TMDBID: "1"}, {TMDBID: "1", Title: "中文标题", Year: "2020"}} {
		got := client.Fetch(context.Background(), req)
		if got.Ratings["rotten-critics"] != "90%" || got.Ratings["tmdb"] != "" || got.Errors["rottenTomatoes"] != "rt_partial_scores" || got.Errors["tmdb"] != "tmdb_rating_unavailable" || got.Errors["platforms"] != "tmdb_region_unavailable" {
			t.Fatalf("verified identity partial data = %#v", got)
		}
	}
}
