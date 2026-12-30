package app

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func rexHeroTestCards() []plugin.CatalogCard {
	return []plugin.CatalogCard{
		{ID: "first", Title: "第一部作品", ContentKind: "movie", PosterURL: "fixture-first"},
		{ID: "second", Title: "第二部作品", ContentKind: "movie", PosterURL: "fixture-second"},
		{ID: "third", Title: "第三部作品", ContentKind: "movie", PosterURL: "fixture-third"},
	}
}

func TestEmbyRexHeroMouseSwipeAndIndependentActions(t *testing.T) {
	env, p, _ := rexHomeFixture(t, rexHeroTestCards())
	p.rexHeroHold = true
	env.tt.SetSize(1280, 820)
	env.tt.Frame()
	// The art itself is the drag target, not a scrollbar or an arrow button.
	env.tt.Press(920, 230)
	env.tt.Move(700, 230)
	if p.rexHeroIndex != 0 {
		t.Fatal("hero committed before the pointer was released")
	}
	env.tt.Release(700, 230)
	if p.rexHeroIndex != 1 || p.top() != nil {
		t.Fatal("left drag did not advance exactly once without navigation")
	}
	env.tt.Press(550, 230)
	env.tt.Move(770, 231)
	env.tt.Release(770, 231)
	if p.rexHeroIndex != 0 {
		t.Fatal("right drag did not return to the previous work")
	}
	env.tt.Press(550, 230)
	env.tt.Move(554, 231)
	env.tt.Release(554, 231)
	if p.rexHeroIndex != 0 || p.top() != nil {
		t.Fatal("a small pointer jitter changed or opened the hero")
	}
	clickEmbySecondary(t, env, "加入待看")
	if !p.watchlist.Has("first") || p.top() != nil {
		t.Fatal("hero drag handler swallowed the independent watchlist button")
	}
	clickEmbySecondary(t, env, "切换到第 3 个推荐")
	if p.rexHeroIndex != 2 {
		t.Fatal("hero drag handler swallowed a carousel dot")
	}
	clickEmbySecondary(t, env, "查看详情")
	env.wait(t, "details after dragging", func() bool { return p.player != nil && p.player.detailLoaded })
	if p.player.card.ID != "third" {
		t.Fatal("details opened the previous rather than current slide")
	}
}

func TestEmbyRexHeroCancelVerticalAndAutoAdvance(t *testing.T) {
	env, p, _ := rexHomeFixture(t, rexHeroTestCards())
	env.tt.SetSize(1280, 600)
	env.tt.Press(940, 220)
	env.tt.Move(700, 220)
	env.tt.Advance(10 * time.Second)
	if p.rexHeroIndex != 0 {
		t.Fatal("auto advance moved a hero while the mouse held it")
	}
	env.tt.SetFocused(false)
	env.tt.SetFocused(true)
	env.tt.Frame()
	if p.rexHeroIndex != 0 {
		t.Fatal("canceling pointer capture committed a slide")
	}
	env.tt.Press(900, 330)
	env.tt.Move(902, 200)
	env.tt.Release(902, 200)
	if p.rexHeroIndex != 0 || p.homeScroll.Y <= 0 {
		t.Fatalf("vertical drag should move only the page: index=%d y=%g", p.rexHeroIndex, p.homeScroll.Y)
	}
}

func TestEmbyRexHeroTitleLogoAndFallback(t *testing.T) {
	cards := rexHeroTestCards()
	cards[0].TitleLogoURL = "fixture-title-logo"
	env, p, _ := rexHomeFixture(t, cards)
	img := image.NewNRGBA(image.Rect(0, 0, 400, 100))
	for y := 30; y < 70; y++ {
		for x := 40; x < 360; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 240, G: 245, B: 255, A: 255})
		}
	}
	logoKey := embyImageVariantKey(cards[0].TitleLogoURL, wideCoverEdge)
	p.img.m[logoKey] = &picture{bmp: ui.NewBitmap(img), url: cards[0].TitleLogoURL}
	for _, size := range [][2]int{{1600, 1000}, {640, 720}, {400, 600}} {
		env.tt.SetSize(size[0], size[1])
		env.tt.Frame()
		logo, ok := env.tt.AccessByRole(ui.RoleImage, cards[0].Title)
		if !ok || logo.Bounds.W <= 0 || logo.Bounds.H <= 0 || math.Abs(float64(logo.Bounds.W/logo.Bounds.H-4)) > .001 || logo.Bounds.X+logo.Bounds.W > float32(size[0]) {
			t.Fatalf("title artwork lost its identity/aspect/viewport at %v: %+v", size, logo)
		}
	}
	// Cache churn is not a change of title artwork. Keep the successful image
	// rather than alternating it with Chinese text while it is fetched again.
	p.img.m[logoKey] = &picture{url: cards[0].TitleLogoURL, loading: true}
	env.tt.Frame()
	if _, ok := env.tt.AccessByRole(ui.RoleImage, cards[0].Title); !ok {
		t.Fatal("same-source cache miss discarded a successful title image")
	}
	// A genuinely different source has no retained success and falls back to
	// text until it loads. Never substitute a platform mark or a poster.
	p.homeSections[0].Cards[0].TitleLogoURL = "different-title-logo"
	p.img.m[embyImageVariantKey("different-title-logo", wideCoverEdge)] = &picture{url: "different-title-logo", failed: true}
	env.tt.Frame()
	if _, ok := env.tt.AccessByRole(ui.RoleImage, cards[0].Title); ok || !env.tt.HasText(cards[0].Title) {
		t.Fatal("new unavailable title source did not fall back to the work title")
	}
}

func TestEmbyRexHeroLongFallbackKeepsControlsBelowHeader(t *testing.T) {
	cards := rexHeroTestCards()
	cards[0].Title = strings.Repeat("漫长旅途中的星空与远方", 4)
	cards[0].EnglishTitle = "A very long original title without available artwork"
	cards[0].Description = strings.Repeat("本地模拟简介，用于检查文字换行和按钮边界。", 8)
	cards[0].Genres = []string{"剧情", "冒险", "科幻"}
	cards[0].DurationSec, cards[0].TMDBRating = 10800, "8.7"
	env, p, _ := rexHomeFixture(t, cards)
	p.rexHeroHold = true
	env.tt.SetSize(400, 820)
	env.tt.Frame()
	env.tt.Frame()
	for _, label := range []string{"播放", "加入待看", "收藏", "查看详情"} {
		node, ok := env.tt.AccessByRole(ui.RoleButton, label)
		if !ok || node.Bounds.X < 0 || node.Bounds.X+node.Bounds.W > 400 || node.Bounds.Y < topBarHeight+60 {
			t.Fatalf("long title made %q inaccessible: %+v", label, node.Bounds)
		}
	}
	clickEmbySecondary(t, env, "加入待看")
	if !p.watchlist.Has("first") {
		t.Fatal("long fallback title covered the watchlist action")
	}
}
