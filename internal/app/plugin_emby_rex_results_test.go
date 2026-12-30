package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
)

func newRexResultsEnv(t *testing.T) (*pluginTestEnv, *pluginApp, *fakeEmbyDesktopPlugin) {
	t.Helper()
	t.Setenv("REX_RESOURCES_MASTER_KEY", "")
	t.Setenv("REX_RESOURCE_KEY", "")
	env := newPluginTestEnv(t)
	fake := newFakeEmbyDesktopPlugin()
	fake.configured = true
	registerFakeEmbyDesktopAs(env.a, fake, "emby")
	env.a.switchMode(pluginMode("emby"))
	return env, env.a.activePlugin(), fake
}

func rexResultsClick(t *testing.T, env *pluginTestEnv, label string) {
	t.Helper()
	if err := env.tt.Click(label); err != nil {
		t.Fatalf("cannot click %q", label)
	}
	env.tt.Frame()
}

func rexResultsFocus(t *testing.T, env *pluginTestEnv, label string) {
	t.Helper()
	field, ok := env.tt.AccessByRole(ui.RoleTextField, label)
	if !ok {
		t.Fatalf("missing field %q", label)
	}
	r := field.Bounds
	env.tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
}

// Synthetic, non-contiguous indices exercise detail selection after filtering.
func showRexResourceFixture(env *pluginTestEnv, p *pluginApp) {
	// This fixture exercises the independently authenticated external gateway,
	// not the new default embedded module registry.
	p.rexResRemote, p.rexResSourceChosen = true, true
	p.rexResLoaded = true
	p.rexResJSON = []byte(`{"providers":[{"id":"a","name":"甲来源"},{"id":"b","name":"乙来源"}],"modules":[
		{"index":2,"title":"样例甲","file":"a.test","providers":["a"],"functions":["sampleOne"]},
		{"index":7,"title":"样例乙","file":"b.test","providers":["b"],"functions":["sampleTwo","sampleThree"]}
	]}`)
	env.a.pluginSelectRoot(pluginRootResources)
	env.tt.Frame()
	env.tt.Frame()
}

func TestPluginEmbyRexResourceDetailAndLocalSearch(t *testing.T) {
	env, p, fake := newRexResultsEnv(t)
	showRexResourceFixture(env, p)
	rexResultsClick(t, env, "甲来源")
	rexResultsFocus(t, env, "搜索资源库")
	env.tt.Type("TWO")
	env.tt.Key(0, ui.KeyEnter)
	if !env.tt.HasText("没有匹配的模块") || p.top() != nil {
		t.Fatal("resource search should intersect the provider filter without navigation")
	}
	rexResultsClick(t, env, "乙来源")
	if env.tt.HasText("样例甲") || !env.tt.HasText("样例乙") {
		t.Fatal("case-insensitive local function filter failed")
	}
	rexResultsClick(t, env, "样例乙")
	if p.rexResModule != 8 || p.rexResParams != "{}" || !env.tt.HasText("sampleTwo") {
		t.Fatal("filtered card did not open its module with default parameters")
	}
	if _, ok := env.tt.AccessByRole(ui.RoleTextField, "搜索资源库"); ok {
		t.Fatal("resource search field still visible on detail")
	}
	rexResultsFocus(t, env, "参数 JSON")
	env.tt.Key(ui.Cmd, ui.KeyA)
	env.tt.Key(0, ui.KeyBackspace)
	env.tt.Frame()
	if p.rexResParams != "" {
		t.Fatal("empty draft was reset while editing")
	}
	env.tt.Type("{")
	gen := p.rexResRunGen
	rexResultsClick(t, env, "sampleTwo")
	if p.rexResRunning || p.rexResRunGen != gen || !env.tt.HasText("参数 JSON 无效") {
		t.Fatal("invalid JSON should be rejected before requesting credentials or dispatching")
	}
	rexResultsFocus(t, env, "参数 JSON")
	env.tt.Key(ui.Cmd, ui.KeyA)
	env.tt.Type("{}")
	if env.tt.HasText("参数 JSON 无效") {
		t.Fatal("editing parameters left the previous error visible")
	}
	rexResultsClick(t, env, "sampleTwo")
	if !env.tt.HasText("未配置 REX_RESOURCES_MASTER_KEY") || p.rexResRunning {
		t.Fatal("valid parameters with no configuration should give local feedback")
	}
	rexResultsClick(t, env, "‹ 返回资源库")
	if p.rexResModule != 0 || p.rexResFn != "" || p.rexResRunErr != "" || p.rexResQuery != "TWO" || p.rexResProvider != "b" || !env.tt.HasText("样例乙") {
		t.Fatal("back should clear the call and restore the filtered directory")
	}
	rexResultsClick(t, env, "刷新资源")
	if !env.tt.HasText("资源库不可用") || !env.tt.HasText("未配置 REX_RESOURCES_MASTER_KEY") || p.rexResJSON != nil || p.rexResQuery != "TWO" || p.rexResProvider != "b" {
		t.Fatal("refresh should retain filters and surface missing configuration instead of an empty list")
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.browseCalls) != 0 {
		t.Fatal("resource search unexpectedly queried the media catalog")
	}
}

func TestPluginEmbyRexResourceCallAndRefreshErrors(t *testing.T) {
	env, p, _ := newRexResultsEnv(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/rex/run":
			if calls.Add(1) == 1 {
				_, _ = w.Write([]byte(`{"sample":true}`))
				return
			}
			http.Error(w, "sample_denied", http.StatusForbidden)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/resources":
			http.Error(w, "sample_unavailable", http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("MYEMBY_GATEWAY_URL", srv.URL)
	t.Setenv("REX_RESOURCES_MASTER_KEY", strings.Repeat("00", 32))
	showRexResourceFixture(env, p)
	rexResultsClick(t, env, "样例乙")
	rexResultsClick(t, env, "sampleTwo")
	env.wait(t, "mock result", func() bool { return !p.rexResRunning && env.tt.HasText(`{"sample":true}`) })
	rexResultsClick(t, env, "sampleThree")
	env.wait(t, "mock call error", func() bool { return !p.rexResRunning && env.tt.HasText("403 sample_denied") })
	if calls.Load() != 2 || p.rexResOut != "" || env.tt.HasText(`{"sample":true}`) {
		t.Fatal("failed call should replace previous output")
	}
	rexResultsClick(t, env, "刷新资源")
	env.wait(t, "mock load error", func() bool { return env.tt.HasText("资源库不可用") && env.tt.HasText("503 sample_unavailable") })
	if p.rexResModule != 0 || p.rexResRunErr != "" || p.rexResJSON != nil {
		t.Fatal("refresh retained stale module state")
	}
}

func TestPluginEmbyRexResourceMalformedDirectory(t *testing.T) {
	env, p, _ := newRexResultsEnv(t)
	p.rexResLoaded, p.rexResJSON = true, []byte(`null`)
	env.a.pluginSelectRoot(pluginRootResources)
	env.tt.Frame()
	if !env.tt.HasText("资源表解析失败") || env.tt.HasText("没有匹配的模块") {
		t.Fatal("missing module collection was treated as a successful filter")
	}
}

func TestPluginEmbyRexSearchAndListNavigation(t *testing.T) {
	env, p, _ := newRexResultsEnv(t)
	env.a.pluginOpenListFor(p, "测试片单", "favorites")
	env.wait(t, "favorites list", func() bool { return env.tt.HasText("收藏影片") })
	list := p.top()
	if env.tt.HasText("‹ 返回") || !env.tt.HasText("片单") {
		t.Fatal("list page must use the host back action only")
	}
	rexResultsClick(t, env, "列表")
	if !list.rexSearchListView {
		t.Fatal("list mode did not activate")
	}
	rexResultsFocus(t, env, "搜索 "+p.displayLabel())
	env.tt.Type("沙丘")
	rexResultsClick(t, env, "搜索按钮")
	env.wait(t, "stacked search", func() bool { return env.tt.HasText("搜索结果") && env.tt.HasText("沙丘 2") })
	search := p.top()
	if search == list || search.query != "沙丘" || search.rexSearchListView || env.tt.HasText("‹ 返回") {
		t.Fatal("search should open a separate page with a single back action")
	}
	rexResultsClick(t, env, "列表")
	if !search.rexSearchListView || !env.tt.HasText("沙丘 2") {
		t.Fatal("search list did not retain results")
	}
	rexResultsClick(t, env, "海报")
	if search.rexSearchListView || !env.tt.HasText("沙丘 2") {
		t.Fatal("poster grid did not retain results")
	}
	rexResultsClick(t, env, "返回")
	if p.top() != list || !list.rexSearchListView || !env.tt.HasText("收藏影片") {
		t.Fatal("back did not restore the previous list and its view mode")
	}
	rexResultsClick(t, env, "返回")
	if p.top() != nil {
		t.Fatal("back did not pop the list")
	}
}
