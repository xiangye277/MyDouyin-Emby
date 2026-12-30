package app

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func TestEmbyRexDisplayDefaultsNormalizeAndPreserveData(t *testing.T) {
	for _, tc := range []struct {
		sec      plugin.FeedSection
		featured bool
		want     embyRexCardStyle
	}{
		{plugin.FeedSection{Type: "resume"}, false, rexWatch},
		{plugin.FeedSection{Type: "nextup"}, false, rexLandscape},
		{plugin.FeedSection{CardAspect: "16:9"}, false, rexLandscape},
		{plugin.FeedSection{Type: "latest"}, true, rexLandscape},
		{plugin.FeedSection{Type: "latest"}, false, rexPoster},
	} {
		if got := (embyRexDisplayPrefs{}).cardStyle(tc.sec, tc.featured); got != tc.want {
			t.Fatalf("automatic family=%s want=%s", got, tc.want)
		}
	}
	if got := (embyRexDisplayPrefs{Style: "unknown", Size: "huge"}).normalized(); got != (embyRexDisplayPrefs{}) {
		t.Fatalf("invalid preferences did not fall back safely: %+v", got)
	}
	sec := rexCardsFixture()
	before, _ := json.Marshal(sec)
	for _, choice := range embyRexDisplayStyles {
		prefs := embyRexDisplayPrefs{Style: choice.id, Size: "small"}
		if got := prefs.cardStyle(sec, false); got != choice.style || prefs.normalized() != prefs {
			t.Fatalf("stable style ID did not round trip: %+v / %s", prefs, got)
		}
		sec.More = ""
		if choice.style == rexStack && prefs.cardStyle(sec, false) != rexPoster {
			t.Fatal("stack without a real list route must preserve individual work access")
		}
		sec.More = "lib:local-library"
	}
	after, _ := json.Marshal(sec)
	if string(before) != string(after) {
		t.Fatal("display preferences altered library data or order")
	}
}

func TestEmbyRexDisplayOneEntryChangesAllSections(t *testing.T) {
	a, p := &app{}, &pluginApp{id: "emby"}
	sections := []plugin.FeedSection{rexCardsFixture(), rexCardsFixture()}
	for i := range sections {
		sections[i].Title = fmt.Sprintf("片区%d", i)
		for j := range sections[i].Cards {
			sections[i].Cards[j].Title = fmt.Sprintf("片区%d作品%d", i, j)
		}
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Gap(12).Children(func() {
			a.pluginEmbyRexDisplaySettings(c, "display")
			for i, sec := range sections {
				a.pluginEmbyRexHomeSection(c, p, fmt.Sprint(i), sec, 900, false)
			}
		})
	}, 900, 1500)
	entries := 0
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleButton && node.Name == "显示设置" {
			entries++
		}
	}
	if entries != 1 {
		t.Fatalf("display entry count=%d, want one for the entire page", entries)
	}
	for _, label := range []string{"显示设置", string(rexLandscape), "小"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	var small [2]float32
	for i := range sections {
		node, ok := tt.AccessByRole(ui.RoleButton, fmt.Sprintf("片区%d作品0", i))
		if !ok || node.Bounds.W <= 0 || node.Bounds.W <= node.Bounds.H {
			t.Fatalf("global landscape style did not reach section %d: %+v", i, node.Bounds)
		}
		small[i] = node.Bounds.W
	}
	if err := tt.Click("大"); err != nil {
		t.Fatal(err)
	}
	for i := range sections {
		node, _ := tt.AccessByRole(ui.RoleButton, fmt.Sprintf("片区%d作品0", i))
		if node.Bounds.W <= small[i] {
			t.Fatalf("global size did not reach section %d: small=%g large=%g", i, small[i], node.Bounds.W)
		}
	}
	if a.embyRexDisplay != (embyRexDisplayPrefs{Style: "landscape", Size: "large"}) {
		t.Fatalf("choices were not stored globally: %+v", a.embyRexDisplay)
	}
	if err := tt.Click("显示设置"); err != nil {
		t.Fatal(err)
	}
	p.rexAccountGen++
	tt.Frame()
	if tt.HasText("卡片尺寸") || tt.HasText("卡片样式") || a.embyRexDisplay.Style != "landscape" {
		t.Fatal("closing panel/account refresh lost the global choice or kept local controls")
	}
}

func TestEmbyRexDisplaySettingsPersistAndParticipateInEquality(t *testing.T) {
	root := t.TempDir()
	for _, key := range []string{"APPDATA", "LOCALAPPDATA", "HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(key, root)
	}
	file := filepath.Join(root, "display-settings.json")
	a := &app{}
	a.loadSettings(file)
	before := a.current()
	a.setEmbyRexDisplay(embyRexDisplayPrefs{Style: "collage", Size: "large"})
	if before.equal(a.current()) {
		t.Fatal("display preferences were left out of settings equality")
	}
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(raw), `"style": "collage"`) || !strings.Contains(string(raw), `"size": "large"`) {
		t.Fatalf("stable IDs were not written: %s / %v", raw, err)
	}
	next := &app{}
	next.loadSettings(file)
	if next.embyRexDisplay != a.embyRexDisplay {
		t.Fatalf("choice did not survive reload: %+v", next.embyRexDisplay)
	}
	next.setEmbyRexDisplay(embyRexDisplayPrefs{})
	if err := next.flushSettings(); err != nil {
		t.Fatal(err)
	}
	restored := &app{}
	restored.loadSettings(file)
	if restored.embyRexDisplay != (embyRexDisplayPrefs{}) {
		t.Fatal("automatic defaults did not survive reload")
	}
	invalid, defaults := settings{EmbyRexDisplay: embyRexDisplayPrefs{Style: "removed", Size: "broken"}}, settings{}
	if !invalid.equal(defaults) {
		t.Fatal("invalid persisted values should compare as automatic defaults")
	}
}

func TestEmbyRexDisplaySizesKeepAspectAndReadableGroupedRows(t *testing.T) {
	if standard := embyRexPosterColumns(1600, ""); standard != 7 || embyRexPosterColumns(1600, "small") <= standard || embyRexPosterColumns(1600, "large") >= standard {
		t.Fatal("catalog density must follow size while retaining its standard seven-column limit")
	}
	if embyRexPosterColumns(40, "large") != 1 {
		t.Fatal("narrow catalog must retain one usable column")
	}
	for _, style := range embyRexCardStyles {
		lastWidth := float32(0)
		for _, size := range []string{"small", "", "large"} {
			g := embyRexSizedCardLayout(style, 1200, size)
			if g.width <= lastWidth || g.height <= 0 {
				t.Fatalf("size not monotonic for %s/%s: %+v", style, size, g)
			}
			lastWidth = g.width
			if style == rexPoster && math.Abs(float64(g.imageHeight/g.width-1.5)) > .001 {
				t.Fatal("size changed poster artwork aspect")
			}
			if style == rexLandscape && math.Abs(float64(g.imageHeight/g.width-9.0/16.0)) > .001 {
				t.Fatal("size changed landscape artwork aspect")
			}
			if style != rexList && style != rexCompact {
				continue
			}
			tt := ui.NewTester(func(c *ui.Context) {
				embyRexCardsView(c, nil, "rows", rexCardsFixture(), 900, style, nil, func(plugin.CatalogCard) {}, nil, size)
			}, 900, 600)
			node, ok := tt.AccessByRole(ui.RoleButton, fmt.Sprintf("测试作品%02d", g.group))
			if !ok || node.Bounds.H < 33.5 {
				t.Fatalf("small/grouped row clipped for %s/%s: %+v", style, size, node.Bounds)
			}
		}
	}
}

func TestEmbyRexDisplayHidesEnglishSubtitleNotOriginalWorkName(t *testing.T) {
	cards := rexHeroTestCards()
	cards[0].Title = "Original Work Name"
	cards[0].EnglishTitle = "Unwanted Secondary English Title"
	env, p, _ := rexHomeFixture(t, cards)
	p.rexHeroHold = true
	env.tt.SetSize(1280, 900)
	env.tt.Frame()
	if !env.tt.HasText(cards[0].Title) || env.tt.HasText(cards[0].EnglishTitle) {
		t.Fatal("extra English subtitle remained or the original work name was removed")
	}
	if p.homeSections[0].Cards[0].EnglishTitle != cards[0].EnglishTitle {
		t.Fatal("presentation cleanup must not delete source metadata")
	}
}
