package meta

import (
	"context"
	"strings"
	"testing"
	"time"
)

// aRichMovie is a film as TMDB answers one with everything appended: the
// words, the people, the certificate, the sums, the trailer and what it
// resembles.
const aRichMovie = `{
  "id": 34019, "title": "隐剑鬼爪", "original_title": "隠し剣 鬼の爪",
  "overview": "幕末，一名剑客的故事。", "tagline": "刀是最后的答案。",
  "release_date": "2004-10-30", "runtime": 132, "status": "Released",
  "homepage": "https://example.jp/tasogare", "budget": 1200000000, "revenue": 45000000,
  "popularity": 18.42, "vote_average": 7.6, "vote_count": 12345,
  "imdb_id": "tt0442286",
  "belongs_to_collection": {"id": 9, "name": "武士三部曲"},
  "genres": [{"name": "剧情"}, {"name": "动作"}],
  "production_companies": [{"name": "松竹"}, {"name": "松竹"}],
  "production_countries": [{"iso_3166_1": "JP", "name": "Japan"}],
  "spoken_languages": [{"iso_639_1": "ja", "english_name": "Japanese", "name": "日本語"}],
  "credits": {
    "cast": [
      {"name": "永濑正敏", "character": "片桐宗藏", "profile_path": "/a.jpg", "order": 0},
      {"name": "松隆子", "character": "绢 (voice)", "profile_path": "/b.jpg", "order": 1}
    ],
    "crew": [
      {"name": "山田洋次", "job": "Director", "department": "Directing"},
      {"name": "朝间义隆", "job": "Screenplay", "department": "Writing"},
      {"name": "富田勋", "job": "Composer", "department": "Sound"}
    ]
  },
  "videos": {"results": [
    {"key": "teaser1", "site": "YouTube", "type": "Teaser", "official": true},
    {"key": "trailer1", "site": "YouTube", "type": "Trailer", "official": true}
  ]},
  "release_dates": {"results": [
    {"iso_3166_1": "US", "release_dates": [{"certification": "R", "type": 3}]},
    {"iso_3166_1": "CN", "release_dates": [{"certification": "", "type": 4}]}
  ]},
  "keywords": {"keywords": [{"name": "武士"}, {"name": "幕末"}]},
  "alternative_titles": {"titles": [
    {"iso_3166_1": "HK", "title": "隐剑鬼爪"},
    {"iso_3166_1": "US", "title": "The Hidden Blade"}
  ]},
  "recommendations": {"results": [
    {"id": 111, "title": "黄昏清兵卫", "release_date": "2002-11-02", "poster_path": "/r1.jpg", "vote_average": 8.1},
    {"id": 112, "title": "没有海报的", "release_date": "2000-01-01", "poster_path": ""}
  ]}
}`

func TestAMovieEntryIsReadWhole(t *testing.T) {
	srv := serve(t, aRichMovie, nil)
	c := &Client{TMDBBase: srv.URL, TMDBKey: "k", TMDBLang: "zh-CN"}
	w, err := c.TMDBWork(context.Background(), KindMovie, 34019)
	if err != nil {
		t.Fatal(err)
	}
	if w.Tagline != "刀是最后的答案。" {
		t.Errorf("tagline is %q", w.Tagline)
	}
	if w.Status != "Released" || w.Homepage == "" {
		t.Errorf("status %q, homepage %q", w.Status, w.Homepage)
	}
	if w.Budget != 1200000000 || w.Revenue != 45000000 {
		t.Errorf("budget %d, revenue %d", w.Budget, w.Revenue)
	}
	if w.Collection != "武士三部曲" {
		t.Errorf("collection is %q", w.Collection)
	}
	if want := "松竹"; len(w.Companies) != 1 || w.Companies[0] != want {
		t.Errorf("companies are %q, want one %q", w.Companies, want)
	}
	if len(w.CountryNames) != 1 || w.CountryNames[0] != "Japan" {
		t.Errorf("countries are %q", w.CountryNames)
	}
	if len(w.Languages) != 1 || w.Languages[0] != "Japanese" {
		t.Errorf("languages are %q", w.Languages)
	}
	if w.Certification != "R" {
		t.Errorf("certificate is %q, want the US one when there is no Chinese one", w.Certification)
	}
	if len(w.Cast) != 2 || w.Cast[0].Name != "永濑正敏" || w.Cast[0].Role != "片桐宗藏" {
		t.Fatalf("cast is %+v", w.Cast)
	}
	if w.Cast[1].Role != "绢" {
		t.Errorf("a voice part kept its tail: %q", w.Cast[1].Role)
	}
	if !strings.HasSuffix(w.Cast[0].Photo, "/w185/a.jpg") {
		t.Errorf("a portrait is %q", w.Cast[0].Photo)
	}
	if len(w.Directors) != 1 || w.Directors[0] != "山田洋次" {
		t.Errorf("directors are %q", w.Directors)
	}
	if len(w.Writers) != 1 || w.Writers[0] != "朝间义隆" {
		t.Errorf("writers are %q", w.Writers)
	}
	if w.Trailer != "https://www.youtube.com/watch?v=trailer1" {
		t.Errorf("trailer is %q, want the official one over the teaser", w.Trailer)
	}
	if len(w.Keywords) != 2 || w.Keywords[0] != "武士" {
		t.Errorf("keywords are %q", w.Keywords)
	}
	if len(w.AlsoKnown) != 1 || w.AlsoKnown[0] != "The Hidden Blade" {
		t.Errorf("also known as %q, want the name the title does not already say", w.AlsoKnown)
	}
	if len(w.Recommend) != 1 || w.Recommend[0].Title != "黄昏清兵卫" {
		t.Errorf("recommendations are %+v", w.Recommend)
	}
	if !w.FirstAir.Equal(time.Date(2004, 10, 30, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("release date is %v", w.FirstAir)
	}
	if w.Runtime != 132*time.Minute {
		t.Errorf("runtime is %v", w.Runtime)
	}
}

// aRichSeries answers with the shapes a series uses: content_ratings,
// keywords.results, alternative_titles.results and its networks.
const aRichSeries = `{
  "id": 203483, "name": "两京十五日", "original_name": "两京十五日",
  "first_air_date": "2026-01-08", "last_air_date": "2026-11-29",
  "status": "Ended", "in_production": false,
  "number_of_seasons": 1, "number_of_episodes": 26, "vote_average": 8.4, "vote_count": 900,
  "networks": [{"name": "CCTV-8"}],
  "created_by": [{"name": "马伯庸", "profile_path": "/m.jpg"}],
  "genres": [{"name": "剧情"}],
  "content_ratings": {"results": [{"iso_3166_1": "KR", "rating": "15"}]},
  "keywords": {"results": [{"name": "明朝"}]},
  "alternative_titles": {"results": [{"iso_3166_1": "CN", "title": "River of No Return"}]},
  "credits": {"cast": [{"name": "成毅", "character": "朱瞻基", "order": 0}], "crew": []},
  "recommendations": {"results": [{"id": 5, "name": "赴山海", "first_air_date": "2025-09-11", "poster_path": "/f.jpg"}]}
}`

func TestASeriesEntryUsesTheSeriesShapes(t *testing.T) {
	srv := serve(t, aRichSeries, nil)
	c := &Client{TMDBBase: srv.URL, TMDBKey: "k"}
	w, err := c.TMDBWork(context.Background(), KindSeries, 203483)
	if err != nil {
		t.Fatal(err)
	}
	if w.Certification != "15" {
		t.Errorf("certificate is %q, want the content rating", w.Certification)
	}
	if len(w.Keywords) != 1 || w.Keywords[0] != "明朝" {
		t.Errorf("keywords are %q", w.Keywords)
	}
	if len(w.AlsoKnown) != 1 {
		t.Errorf("also known as %q", w.AlsoKnown)
	}
	if len(w.Networks) != 1 || w.Networks[0] != "CCTV-8" {
		t.Errorf("networks are %q", w.Networks)
	}
	if len(w.Creators) != 1 || w.Creators[0] != "马伯庸" {
		t.Errorf("creators are %q", w.Creators)
	}
	if w.LastAir.IsZero() {
		t.Error("the last air date was not read")
	}
	if w.InProduction {
		t.Error("a finished series says it is still in production")
	}
	if len(w.Recommend) != 1 || w.Recommend[0].Title != "赴山海" || w.Recommend[0].Year != 2025 {
		t.Errorf("recommendations are %+v", w.Recommend)
	}
	if len(w.Cast) != 1 || w.Cast[0].Role != "朱瞻基" {
		t.Errorf("cast is %+v", w.Cast)
	}
}

// A film TMDB barely knows answers with empty blocks; nothing may be invented
// to fill them.
func TestAnEmptyEntrySaysNothing(t *testing.T) {
	srv := serve(t, `{"id":1,"title":"疍家风云","release_date":"2026-01-01"}`, nil)
	c := &Client{TMDBBase: srv.URL, TMDBKey: "k"}
	w, err := c.TMDBWork(context.Background(), KindMovie, 1)
	if err != nil {
		t.Fatal(err)
	}
	if w.Tagline != "" || len(w.Cast) != 0 || len(w.Keywords) != 0 || w.Budget != 0 {
		t.Fatalf("an empty entry invented %+v", w)
	}
	if w.Certification != "" || w.Trailer != "" {
		t.Fatalf("certificate %q trailer %q", w.Certification, w.Trailer)
	}
}
