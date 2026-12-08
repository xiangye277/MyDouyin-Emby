package app

import (
	"strings"
	"testing"

	"douyin/internal/emby"
	"github.com/egoist/mygo/ui"
)

// TestEmbyBadgeTextSaysWhatTheStreamsAre: a server names the file, not the
// release, so the words the badge table reads are written from the streams.
func TestEmbyBadgeTextSaysWhatTheStreamsAre(t *testing.T) {
	it := emby.Item{ID: "i1", Name: "隐剑鬼爪", Path: "/media/visual_189fast/movie/隐剑鬼爪 (2004)/隐剑鬼爪.2004.strm"}
	src := emby.MediaSource{
		Name: "隐剑鬼爪.2004 - 37.2G", Container: "matroska", Bitrate: 40311879,
		MediaStreams: []emby.MediaStream{
			{Type: "Video", Codec: "hevc", Width: 3840, Height: 2160, VideoRangeType: "DOVI", BitDepth: 10},
			{Type: "Audio", Codec: "dts", Profile: "DTS-HD MA", Channels: 6, Title: "DTS-HD MA 5.1"},
		},
	}
	text := embyBadgeText(it, src)
	for _, want := range []string{"2160p", "DV", "HEVC", "DTS-HD MA", "5.1"} {
		if !strings.Contains(text, want) {
			t.Errorf("the words lack %q: %s", want, text)
		}
	}
}

// TestEmbyDetailShowsTheBadgesAndTheSources: a page draws the marks of its
// streams, lists every version with the way to play it, and opens the file's
// own facts on request.
func TestEmbyDetailShowsTheBadgesAndTheSources(t *testing.T) {
	a, e := signedInEmby(t)
	a.posted = make(chan func(), 8)
	it := film()
	it.MediaSources = []emby.MediaSource{
		{ID: "ms1", Name: "隐剑鬼爪.2004 - 37.2G", Container: "matroska", Bitrate: 40311879, Size: 40 << 30,
			MediaStreams: []emby.MediaStream{
				{Type: "Video", Codec: "h264", Width: 1920, Height: 1080, VideoRangeType: "SDR", BitDepth: 8},
				{Type: "Audio", Codec: "dts", Profile: "DTS-HD MA", Channels: 6, Language: "jpn"},
				{Type: "Subtitle", Language: "chi"},
			}},
		{ID: "ms2", Name: "隐剑鬼爪.2004 - 8.1G", Container: "mkv", Bitrate: 9000000, Size: 8 << 30,
			MediaStreams: []emby.MediaStream{
				{Type: "Video", Codec: "hevc", Width: 3840, Height: 2160, VideoRangeType: "HDR10"},
			}},
	}
	e.detail = embyDetail{item: it, loaded: true}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Box(c).Size(1200, 1600).Background(ui.RGB(0, 0, 0)).Children(func() { a.embyDetailView(c) })
	}, 1200, 1600, ui.TesterOptions{})
	tt.Frame()
	for _, want := range []string{"播放资源", "2 个资源 · 选一个播放", "隐剑鬼爪.2004 - 37.2G", "展开媒体信息"} {
		if !tt.HasText(want) {
			t.Errorf("%q is not on the page", want)
		}
	}
	if !tt.HasText("播放") {
		t.Error("no way to play a source")
	}
	// The file's own facts stay folded until asked for.
	if tt.HasText("文件大小") {
		t.Error("the media info is open before it was asked for")
	}
	if err := tt.Click("展开媒体信息"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"文件大小", "文件路径", "容器", "码率", "视频", "音频", "字幕",
		"40.0 GB", "MKV", "40.3 Mbps", "H.264 · 1920×1080 · 8 bit", "DTS-HD MA 5.1 · 日语", "1 条（中文）"} {
		if !tt.HasText(want) {
			t.Errorf("%q is not in the media info: %q", want, tt.Texts())
		}
	}
	// Each version says its own picture: the first is the 1080p one, the
	// second the 4K one, and the list says so beside each.
	if !tt.HasText("4K · 8.0 GB · 9.0 Mbps · MKV") {
		t.Errorf("the second version does not say what it is: %q", tt.Texts())
	}
}
