package app

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func rexCompositionFixture(id, sectionType, contentKind string, count int) plugin.FeedSection {
	sec := plugin.FeedSection{ID: id, Type: sectionType, Title: "分区 " + id, More: "real:" + id}
	for i := 0; i < count; i++ {
		sec.Cards = append(sec.Cards, plugin.CatalogCard{ID: fmt.Sprintf("%s-item-%d", id, i),
			Title: fmt.Sprintf("%s作品%d", id, i), ContentKind: contentKind, Score: "8.1"})
	}
	return sec
}

func TestEmbyRexCompositionSemanticRoles(t *testing.T) {
	for _, tc := range []struct {
		kind, contentKind string
		want              embyRexCardStyle
	}{
		{"resume", "episode", rexWatch},
		{"nextup", "episode", rexLandscape},
		{"latest", "movie", rexPoster},
		{"latest", "series", rexPoster},
		{"latest", "episode", rexList},
		{"favorites", "movie", rexCollage},
		{"librarylist", plugin.ContentKindList, rexCover},
		{"collection", "movie", rexStack},
		{"collection", plugin.ContentKindList, rexCover},
		{"latest", plugin.ContentKindList, rexCover},
		{"rex-trending", "movie", rexFeature},
		{"rex-top-rated", "movie", rexList},
		{"rex-calendar", "series", rexLandscape},
		{"unknown", "movie", rexPoster},
	} {
		t.Run(tc.kind+"/"+tc.contentKind, func(t *testing.T) {
			sec := rexCompositionFixture("test", tc.kind, tc.contentKind, 8)
			before, _ := json.Marshal(sec)
			if got := embyRexDefaultCardStyle(sec, false); got != tc.want {
				t.Fatalf("default=%s want=%s", got, tc.want)
			}
			after, _ := json.Marshal(sec)
			if string(before) != string(after) {
				t.Fatal("role selection modified source data")
			}
			sec.Title = "Top Rated 热门剧集 收藏"
			if got := embyRexDefaultCardStyle(sec, false); got != tc.want {
				t.Fatal("translated title changed the semantic role")
			}
		})
	}
	for _, tc := range []struct {
		id   string
		want embyRexCardStyle
	}{{"rex:trending:week", rexFeature}, {"rex:top-rated:movie", rexList}, {"rex:calendar:tv", rexLandscape}, {"other:trending", rexPoster}} {
		sec := rexCompositionFixture(tc.id, "", "movie", 8)
		if got := embyRexDefaultCardStyle(sec, false); got != tc.want {
			t.Fatalf("module ID %s style=%s want=%s", tc.id, got, tc.want)
		}
	}
}

func TestEmbyRexCompositionLibraryRhythmStableWithoutMutatingOrder(t *testing.T) {
	var sections []plugin.FeedSection
	for _, id := range []string{"c", "a", "d", "b"} {
		sec := rexCompositionFixture("latest:"+id, "latest", "movie", 12)
		sec.More = "lib:" + id
		sections = append(sections, sec)
	}
	series := rexCompositionFixture("latest:tv", "latest", "series", 12)
	series.More = "lib:tv"
	sections = append(sections, series)
	before, _ := json.Marshal(sections)
	plan := embyRexHomeComposition(sections)
	want := map[string]embyRexCardStyle{"lib:a": rexLandscape, "lib:b": rexPoster, "lib:c": rexWall, "lib:d": rexFeature, "lib:tv": rexPoster}
	if !reflect.DeepEqual(plan, want) {
		t.Fatalf("semantic library rhythm=%v want=%v", plan, want)
	}
	after, _ := json.Marshal(sections)
	if string(before) != string(after) {
		t.Fatal("composition changed the source's section/card order")
	}
	reordered := slices.Clone(sections)
	slices.Reverse(reordered)
	for i := range reordered {
		reordered[i].Title = fmt.Sprintf("renamed-%d", i)
	}
	reordered = append([]plugin.FeedSection{
		rexCompositionFixture("resume", "resume", "episode", 3),
		rexCompositionFixture("favorites", "favorites", "movie", 9),
		rexCompositionFixture("rex:ranked", "rex-top-rated", "movie", 12),
		{Type: "chips"}, {ID: "empty", Type: "latest"},
	}, reordered...)
	if got := embyRexHomeComposition(reordered); !reflect.DeepEqual(got, plan) {
		t.Fatalf("reorder/rename/non-library insertion changed plan: %v", got)
	}
	for _, sec := range sections {
		for _, featured := range []bool{false, true} {
			if got := embyRexHomeCompositionStyle(sec, featured, reordered); got != plan[sec.More] {
				t.Fatalf("featured/index influenced %s: %s", sec.ID, got)
			}
		}
	}
}

func TestEmbyRexCompositionDuplicateLibraryIdentityIsDeterministic(t *testing.T) {
	movie := rexCompositionFixture("latest:a", "latest", "movie", 8)
	movie.More = "lib:a"
	series := rexCompositionFixture("duplicate", "latest", "series", 8)
	series.More = "lib:a"
	empty := plugin.FeedSection{ID: "latest:a", Type: "latest"}
	other := rexCompositionFixture("latest:b", "latest", "movie", 8)
	other.More = "lib:b"
	sections := []plugin.FeedSection{movie, series, empty, other}
	plan := embyRexHomeComposition(sections)
	for i := 0; i < len(sections); i++ {
		sections = append(slices.Clone(sections[1:]), sections[0])
		if got := embyRexHomeComposition(sections); !reflect.DeepEqual(got, plan) || len(got) != 2 {
			t.Fatalf("duplicate library depended on iteration order: %v / %v", got, plan)
		}
	}
	if got := embyRexHomeComposition([]plugin.FeedSection{empty, movie}); got["lib:a"] != rexLandscape {
		t.Fatal("empty duplicate discarded the real library kind")
	}
}

func TestEmbyRexCompositionSafeSparseAndUnknownFallbacks(t *testing.T) {
	for _, count := range []int{0, 1, 3} {
		sec := rexCompositionFixture("favorites", "favorites", "movie", count)
		if got := embyRexDefaultCardStyle(sec, false); got != rexPoster {
			t.Fatalf("sparse collection made a mostly empty collage: %s", got)
		}
		if got := embyRexSafeAutomaticStyle(sec, rexWall); got != rexPoster {
			t.Fatal("sparse shelf made a mostly empty wall")
		}
	}
	sec := rexCompositionFixture("collection", "collection", "movie", 8)
	sec.More = ""
	if got := embyRexDefaultCardStyle(sec, false); got != rexPoster {
		t.Fatal("collection without a real list route hid individual works")
	}
	for _, tc := range []plugin.FeedSection{{CardAspect: "16:9"}, {Aspect: "landscape"}} {
		if embyRexDefaultCardStyle(tc, false) != rexLandscape {
			t.Fatal("explicit wide aspect was ignored")
		}
	}
	if got := embyRexLatestKind(plugin.FeedSection{Title: "TV 电影", Cards: []plugin.CatalogCard{{ContentKind: "movie"}, {ContentKind: "series"}}}); got != "mixed" {
		t.Fatal("mixed content was guessed from a title or first card")
	}
}

func TestEmbyRexCompositionGlobalOverrideWinsOverEveryRole(t *testing.T) {
	var sections []plugin.FeedSection
	for _, kind := range []string{"resume", "nextup", "latest", "favorites", "collection", "rex-trending", "rex-top-rated", "rex-calendar"} {
		sections = append(sections, rexCompositionFixture("latest:"+kind, kind, "movie", 8))
	}
	for _, choice := range embyRexDisplayStyles {
		for _, sec := range sections {
			prefs := embyRexDisplayPrefs{Style: choice.id, Size: "small"}
			if got := prefs.cardStyle(sec, true, sections); got != choice.style {
				t.Fatalf("global %s override lost to %s role: %s", choice.id, sec.Type, got)
			}
			sec.More = ""
			if choice.style == rexStack && prefs.cardStyle(sec, false, sections) != rexPoster {
				t.Fatal("stack override created a dead list route")
			}
		}
	}
}

func TestEmbyRexCompositionDefaultSizesKeepArtworkInsideShelf(t *testing.T) {
	for _, width := range []float32{280, 360, 900, 1600} {
		for _, style := range embyRexCardStyles {
			for _, size := range []string{"small", "", "large"} {
				g := embyRexSizedCardLayout(style, width, size)
				if g.width > width-8 || g.width <= 0 || g.height <= 0 || math.IsNaN(float64(g.height)) {
					t.Fatalf("unsafe default geometry %s/%s width=%g: %+v", style, size, width, g)
				}
				if style == rexWall && math.Abs(float64(g.imageHeight/g.width-1.5)) > .001 {
					t.Fatal("adaptive wall width changed poster aspect")
				}
			}
		}
	}
}

func TestEmbyRexCompositionHomeEntryUsesLibraryPlanAndPreservesDetailStyle(t *testing.T) {
	var sections []plugin.FeedSection
	for _, id := range []string{"a", "b", "c", "d"} {
		sec := rexCompositionFixture("latest:"+id, "latest", "movie", 8)
		sec.More = "lib:" + id
		sections = append(sections, sec)
	}
	a, p := &app{}, &pluginApp{id: "emby", homeSections: sections}
	var detailScroll ui.ScrollState
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			a.pluginEmbyRexHomeSection(c, p, "home", sections[2], 900, false)
			a.pluginEmbyRexHomeSectionWithScroll(c, p, "detail", sections[0], 900, false, &detailScroll)
		})
	}, 900, 1200)
	one, okOne := tt.AccessByRole(ui.RoleButton, sections[2].Cards[0].Title)
	two, okTwo := tt.AccessByRole(ui.RoleButton, sections[2].Cards[1].Title)
	if !okOne || !okTwo || one.Bounds.X != two.Bounds.X || two.Bounds.Y < one.Bounds.Y+one.Bounds.H {
		t.Fatal("home entry did not apply the planned two-row wall")
	}
	detail, ok := tt.AccessByRole(ui.RoleButton, sections[0].Cards[0].Title)
	if !ok || detail.Bounds.H <= detail.Bounds.W {
		t.Fatal("home library plan leaked into a detail page's independent shelf")
	}
	a.embyRexDisplay = embyRexDisplayPrefs{Style: "landscape", Size: "small"}
	tt.Frame()
	one, _ = tt.AccessByRole(ui.RoleButton, sections[2].Cards[0].Title)
	two, _ = tt.AccessByRole(ui.RoleButton, sections[2].Cards[1].Title)
	if two.Bounds.X <= one.Bounds.X || two.Bounds.Y != one.Bounds.Y || one.Bounds.W <= one.Bounds.H {
		t.Fatal("global override did not replace the home plan")
	}
}

func TestEmbyRexCompositionDefaultFamiliesKeepRealTargets(t *testing.T) {
	for _, kind := range []string{"resume", "nextup", "favorites", "librarylist", "collection", "rex-trending", "rex-top-rated", "rex-calendar"} {
		t.Run(kind, func(t *testing.T) {
			contentKind := "movie"
			if kind == "librarylist" {
				contentKind = plugin.ContentKindList
			}
			sec := rexCompositionFixture(kind, kind, contentKind, 8)
			style := (embyRexDisplayPrefs{}).cardStyle(sec, false)
			opened, lists := "", 0
			tt := ui.NewTester(func(c *ui.Context) {
				embyRexCardsView(c, nil, "default", sec, 900, style, nil,
					func(card plugin.CatalogCard) { opened = card.ID }, func() { lists++ })
			}, 900, 600)
			if kind == "collection" {
				if err := tt.Click("打开片单 · " + sec.Title); err != nil {
					t.Fatal(err)
				}
				if lists != 1 || opened != "" {
					t.Fatal("collection preview did not open the real list")
				}
				return
			}
			if err := tt.Click(sec.Cards[1].Title); err != nil {
				t.Fatal(err)
			}
			if opened != sec.Cards[1].ID || lists != 0 {
				t.Fatalf("default %s collapsed work/list-entry navigation: %s/%d", kind, opened, lists)
			}
			if kind == "rex-top-rated" && tt.HasText("媒体库原始顺序") {
				t.Fatal("external ranking was falsely labelled as library order")
			}
		})
	}
}
