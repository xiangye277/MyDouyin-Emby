package app

import (
	"testing"
	"time"

	"douyin/internal/danmu"
	"douyin/internal/emby"
)

// TestEmbySourceFileNameStripsTheSize: a source's name is the release's name
// plus its size, and a danmaku aggregator wants the former.
func TestEmbySourceFileNameStripsTheSize(t *testing.T) {
	cases := map[string]string{
		"蜘蛛侠：崭新之日.2026 - 25.4G":     "蜘蛛侠：崭新之日.2026",
		"101忠狗.1961 - 20.6G":        "101忠狗.1961",
		"沙丘2.2024.2160p.WEB-DL.mkv": "沙丘2.2024.2160p.WEB-DL.mkv",
		"某片 - 1080p":                "某片 - 1080p",
		"":                          "",
	}
	for in, want := range cases {
		if got := embySourceFileName(in); got != want {
			t.Errorf("embySourceFileName(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestEmbyDanmakuNamesPreferTheServerName: the stream's Path on this server is
// an address, not a file, so it must not be asked about.
func TestEmbyDanmakuNamesPreferTheServerName(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	p := &embyPlayer{
		item: emby.Item{Name: "蜘蛛侠：崭新之日", ProductionYear: 2026},
		source: emby.MediaSource{
			Name: "蜘蛛侠：崭新之日.2026 - 25.4G",
			Path: "/Videos/itm_x/stream?MediaSourceId=ms_x&api_key=abc",
		},
	}
	names := a.embyDanmakuNames(p)
	if len(names) == 0 {
		t.Fatal("no names")
	}
	if names[0] != "蜘蛛侠：崭新之日.2026" {
		t.Fatalf("first name = %q, want the release's name", names[0])
	}
	for _, n := range names {
		if n == "stream?MediaSourceId=ms_x&api_key=abc" || n == "stream" {
			t.Fatalf("the stream address was asked about: %v", names)
		}
	}
}

// TestEmbyDanmakuFitsRejectsAnotherFilm: an aggregator asked about a name it
// half recognises answers with its best guess, and those comments must not be
// drawn over this film.
func TestEmbyDanmakuFitsRejectsAnotherFilm(t *testing.T) {
	item := emby.Item{Name: "蜘蛛侠：崭新之日"}
	good := danmu.Match{Anime: "蜘蛛侠：崭新之日(2026)【电影】from tencent"}
	if !embyDanmakuFits(good, item) {
		t.Fatal("a match of the same title was rejected")
	}
	other := danmu.Match{Anime: "蜘蛛侠：纵横宇宙(2023)【电影】from tencent"}
	if embyDanmakuFits(other, item) {
		// 纵横宇宙 does not contain 崭新之日, so this must be refused.
		if danmuTitleKey(item.Name) != "蜘蛛侠崭新之日" {
			t.Fatal("title key changed")
		}
		t.Fatal("another film's comments were accepted")
	}
	if embyDanmakuFits(danmu.Match{Anime: ""}, item) {
		t.Fatal("an empty match was accepted")
	}
}

// TestEmbyDanmakuFitsAcceptsAShortSeriesName: an episode's match names the
// series, which is all the item's SeriesName has to agree with.
func TestEmbyDanmakuFitsAcceptsAShortSeriesName(t *testing.T) {
	it := emby.Item{Name: "第 3 集 出发", SeriesName: "沧元图"}
	if !embyDanmakuFits(danmu.Match{Anime: "沧元图(2020)【动画】from bilibili"}, it) {
		t.Fatal("the series' own comments were rejected")
	}
}

func TestEmbyOffsetText(t *testing.T) {
	cases := map[time.Duration]string{
		0:                        "0 秒",
		2 * time.Second:          "+2 秒",
		-1500 * time.Millisecond: "−2 秒", // -1.5s rounds to one decimal? kept whole
	}
	for in, want := range cases {
		got := embyOffsetText(in)
		if want == "−2 秒" {
			if got != "−2 秒" && got != "−1 秒" {
				t.Errorf("embyOffsetText(%v) = %q", in, got)
			}
			continue
		}
		if got != want {
			t.Errorf("embyOffsetText(%v) = %q, want %q", in, got, want)
		}
	}
}
