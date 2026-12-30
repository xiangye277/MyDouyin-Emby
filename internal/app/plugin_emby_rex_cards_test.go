package app

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func rexCardsFixture() plugin.FeedSection {
	sec := plugin.FeedSection{ID: "local-library", Title: "真实媒体库", More: "lib:local-library", Type: "latest"}
	for i := range 12 {
		sec.Cards = append(sec.Cards, plugin.CatalogCard{
			ID: fmt.Sprintf("work-%d", i), Title: fmt.Sprintf("测试作品%02d", i+1),
			Year: 2020 + i%5, Genres: []string{"剧情", "冒险"}, Score: "8.2",
			Description: "离线组件测试简介，不会连接媒体服务器。", ContentKind: "movie",
			PositionSec: 90, DurationSec: 7200,
		})
	}
	return sec
}

func TestEmbyRexCardsFamiliesRenderAndOpenRealTargets(t *testing.T) {
	for _, style := range embyRexCardStyles {
		t.Run(string(style), func(t *testing.T) {
			sec := rexCardsFixture()
			opened, lists := "", 0
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Fill().Background(ui.Hex("#000000")).Children(func() {
					embyRexCardsView(c, nil, "shelf", sec, 900, style, nil,
						func(card plugin.CatalogCard) { opened = card.ID }, func() { lists++ })
				})
			}, 900, 520)
			if image := tt.Image(); image == nil || image.Bounds().Dx() != 900 {
				t.Fatal("family did not render a native frame")
			}
			label := "测试作品01"
			if style == rexStack {
				label = "打开片单 · 真实媒体库"
			}
			target, found := tt.AccessByRole(ui.RoleButton, label)
			if !found {
				t.Fatalf("missing gesture target %s", label)
			}
			x, y := target.Bounds.X+target.Bounds.W/2, target.Bounds.Y+target.Bounds.H/2
			tt.Press(x, y)
			tt.Move(x-40, y)
			tt.Move(x, y) // even returning to the starting card must not click it
			tt.Release(x, y)
			if opened != "" || lists != 0 {
				t.Fatalf("%s opened after drag: %s/%d", style, opened, lists)
			}
			if style == rexStack {
				if err := tt.Click("打开片单 · 真实媒体库"); err != nil {
					t.Fatal(err)
				}
				if lists != 1 || opened != "" {
					t.Fatalf("stack opened arbitrary work: %s/%d", opened, lists)
				}
				return
			}
			if err := tt.Click("测试作品01"); err != nil {
				t.Fatal(err)
			}
			if opened != "work-0" || lists != 0 {
				t.Fatalf("wrong route: %s/%d", opened, lists)
			}
		})
	}
}

func TestEmbyRexCardsUseDistinctTemplateGeometry(t *testing.T) {
	poster, watch := embyRexCardLayout(rexPoster, 1400), embyRexCardLayout(rexWatch, 1400)
	if poster.imageHeight/poster.width != 1.5 {
		t.Fatal("poster-full must preserve 2:3 artwork")
	}
	if math.Abs(float64(watch.imageHeight/watch.width-90.0/151.0)) > .001 {
		t.Fatal("watch-progress-full must use template's 151:90 artwork")
	}
	for _, style := range []embyRexCardStyle{rexWall, rexCollage, rexList, rexCompact} {
		sec := rexCardsFixture()
		tt := ui.NewTester(func(c *ui.Context) {
			embyRexCardsView(c, nil, "geometry", sec, 900, style, nil, func(plugin.CatalogCard) {}, func() {})
		}, 900, 600)
		one, ok1 := tt.AccessByRole(ui.RoleButton, "测试作品01")
		two, ok2 := tt.AccessByRole(ui.RoleButton, "测试作品02")
		if !ok1 || !ok2 {
			t.Fatalf("missing accessible artwork for %s", style)
		}
		switch style {
		case rexWall:
			if two.Bounds.Y < one.Bounds.Y+one.Bounds.H || two.Bounds.X != one.Bounds.X {
				t.Fatal("wall is not two stacked posters per column")
			}
		case rexCollage:
			if two.Bounds.X <= one.Bounds.X || one.Bounds.W >= poster.width {
				t.Fatal("collage is not small staggered mosaic tiles")
			}
		case rexList, rexCompact:
			if two.Bounds.Y <= one.Bounds.Y || one.Bounds.W < 200 {
				t.Fatal("list has not become full-width rows")
			}
		}
	}
}

func TestEmbyRexCardsSectionHasNoLocalDisplayControlsOrEnglishSubtitle(t *testing.T) {
	sec := rexCardsFixture()
	sec.Subtitle = "Recently Added"
	a, p := &app{}, &pluginApp{id: "emby"}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.pluginEmbyRexHomeSection(c, p, "picker", sec, 800, false) })
	}, 900, 800)
	for _, text := range []string{"样式", "卡片样式", "Recently Added", "按住卡片左右拖动", "上一屏", "下一屏"} {
		if strings.Contains(strings.Join(tt.Texts(), "\n"), text) {
			t.Fatalf("section still displays redundant control/copy: %q", text)
		}
	}
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleButton && (strings.Contains(node.Name, "卡片样式") || strings.Contains(node.Name, "上一屏") || strings.Contains(node.Name, "下一屏")) {
			t.Fatalf("section still has a redundant accessible control: %q", node.Name)
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "查看全部"); !ok {
		t.Fatal("real list navigation was removed with the redundant controls")
	}
}

func TestEmbyRexCardsCompactLastRowIsFullyVisible(t *testing.T) {
	sec := rexCardsFixture()
	opened := ""
	tt := ui.NewTester(func(c *ui.Context) {
		embyRexCardsView(c, nil, "compact", sec, 900, rexCompact, nil, func(card plugin.CatalogCard) { opened = card.ID }, nil)
	}, 900, 500)
	last, ok := tt.AccessByRole(ui.RoleButton, "测试作品06")
	if !ok || last.Bounds.H < 33.5 || last.Bounds.Y+last.Bounds.H > embyRexCardLayout(rexCompact, 900).height+3.5 {
		t.Fatalf("sixth compact row is clipped: %+v (present=%v)", last.Bounds, ok)
	}
	if err := tt.Click("测试作品06"); err != nil {
		t.Fatal(err)
	}
	if opened != "work-5" {
		t.Fatal("last row must remain clickable")
	}
	if embyRexCollageHeight(366, 7) >= embyRexCollageHeight(366, 12) {
		t.Fatal("a short collage should not leave a whole empty row")
	}
}

func TestEmbyRexCardsProgressIsTruthfulAndClamped(t *testing.T) {
	for _, tc := range []struct {
		card plugin.CatalogCard
		want float64
	}{
		{plugin.CatalogCard{}, 0}, {plugin.CatalogCard{ProgressPercent: 140}, 1},
		{plugin.CatalogCard{PositionSec: 25, DurationSec: 100}, .25},
		{plugin.CatalogCard{ProgressPercent: math.NaN()}, 0},
		{plugin.CatalogCard{PositionSec: 500, DurationSec: 100}, 1},
		{plugin.CatalogCard{Watched: true}, 1},
	} {
		if got := embyRexProgress(tc.card); got != tc.want {
			t.Fatalf("progress=%v want=%v", got, tc.want)
		}
	}
	if embyRexHasProgress(plugin.CatalogCard{}) || embyRexWatchTime(plugin.CatalogCard{}) != "" {
		t.Fatal("missing/next-up progress must stay absent")
	}
	if text := embyRexWatchTime(plugin.CatalogCard{PositionSec: 90, DurationSec: 300}); !strings.Contains(text, "看到") || !strings.Contains(text, "剩余") {
		t.Fatal(text)
	}
	if embyRexDefaultCardStyle(plugin.FeedSection{Type: "nextup"}, false) != rexLandscape {
		t.Fatal("NextUp is not resume progress")
	}
}
