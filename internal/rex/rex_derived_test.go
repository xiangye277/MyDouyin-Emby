package rex

import (
	"context"
	"fmt"
	"testing"
)

// TestWeekCountsEveryDay: the strip counts a whole week out of one feed, and
// marks each entry with the day it airs on.
func TestWeekCountsEveryDay(t *testing.T) {
	c, asked := feed(t, map[string]string{"latest.json": dailyFeed})
	week, err := c.Week(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(week) != 7 {
		t.Fatalf("%d days", len(week))
	}
	counts := map[string]int{}
	for _, d := range week {
		counts[d.Day] = len(d.Items)
		for _, it := range d.Items {
			if it.Day != d.Day {
				t.Fatalf("%q listed under %q", it.Title, d.Day)
			}
		}
	}
	if counts["星期一"] != 2 || counts["星期二"] != 1 || counts["星期三"] != 0 {
		t.Fatalf("counts %v", counts)
	}
	if len(*asked) != 1 {
		t.Fatalf("the week asked %v: one feed holds it", *asked)
	}
}

// TestDerivedModulesSortTheSameFeeds: 评分最高, 冷门佳作 and 最新上线 are the
// catalog sorted, not another source — so they cost no feed of their own.
func TestDerivedModulesSortTheSameFeeds(t *testing.T) {
	routes := map[string]string{
		"latest_bangumi_rank.json":     catalogFeed,
		"latest_bangumi_trending.json": `[]`,
		"latest_bangumi_seasonal.json": `[]`,
	}
	for _, cat := range []string{"tv", "web", "movie", "ova"} {
		routes["latest_bangumi_cat_"+cat+".json"] = `[]`
	}
	c, _ := feed(t, routes)
	ctx := context.Background()

	top, err := c.TopRated(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 3 || top[0].Title != "高分甲" || top[1].Title != "高分乙" {
		t.Fatalf("评分最高 is %+v", top)
	}
	// Equal ratings: the more voted first.
	for i := 1; i < len(top); i++ {
		if top[i-1].Rating < top[i].Rating {
			t.Fatalf("out of order at %d: %+v", i, top)
		}
	}

	hidden, err := c.HiddenGems(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range hidden {
		if it.Rating < 8 || it.VoteCount > 200 || it.Popularity > 60 {
			t.Fatalf("%q is no 冷门佳作: %+v", it.Title, it)
		}
	}
	if len(hidden) != 1 || hidden[0].Title != "冷门甲" {
		t.Fatalf("冷门佳作 is %+v", hidden)
	}

	newest, err := c.Newest(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(newest) != 3 || newest[0].ReleaseDate != "2026-11-01" {
		t.Fatalf("最新上线 is %+v", newest)
	}
}

// TestFindSearchesTheCatalog: 发现's own search reads every title the feeds
// hold, original names included.
func TestFindSearchesTheCatalog(t *testing.T) {
	routes := map[string]string{"latest_bangumi_rank.json": catalogFeed}
	c, _ := feed(t, routes)
	got, err := c.Find(context.Background(), "高分")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("找到 %d 部", len(got))
	}
	got, err = c.Find(context.Background(), "hoshino")
	if err != nil || len(got) != 1 {
		t.Fatalf("by original title: %v %d", err, len(got))
	}
}

// catalogFeed is a ranking of three: two rated high, one a hit with too many
// votes to be 冷门.
const catalogFeed = `[
 {"bangumi_name":"高分甲","bangumi_rank":1,"tmdb_info":{"id":101,"title":"高分甲","originalTitle":"Hoshino A","posterPath":"/a.jpg","rating":9.1,"voteCount":400,"popularity":10.0,"mediaType":"tv","releaseDate":"2025-01-01"}},
 {"bangumi_name":"高分乙","bangumi_rank":2,"tmdb_info":{"id":102,"title":"高分乙","originalTitle":"Koufen B","posterPath":"/b.jpg","rating":8.9,"voteCount":900,"popularity":88.0,"mediaType":"tv","releaseDate":"2026-11-01"}},
 {"bangumi_name":"冷门甲","bangumi_rank":3,"tmdb_info":{"id":103,"title":"冷门甲","posterPath":"/c.jpg","rating":8.4,"voteCount":30,"popularity":4.0,"mediaType":"movie","releaseDate":"2024-06-01"}}
]`

var _ = fmt.Sprintf
