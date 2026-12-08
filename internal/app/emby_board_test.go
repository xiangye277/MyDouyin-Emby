package app

import (
	"testing"

	"douyin/internal/emby"
)

// embyItemPlayed is a film of runSeconds with playedSeconds behind it: the
// server says both in ticks.
func embyItemPlayed(runSeconds, playedSeconds int64) emby.Item {
	return emby.Item{
		RunTimeTicks: runSeconds * 10_000_000,
		UserData:     &emby.UserData{PlaybackPositionTicks: playedSeconds * 10_000_000},
	}
}

func TestTheBoardKeepsWhatItSaves(t *testing.T) {
	b := embyBoard{Sections: []embyBoardSection{
		{Title: "今天", Widgets: []embyWidget{
			{Kind: embyWidgetBanner, Source: "banner"},
			{Kind: embyWidgetShelf, Source: "latest", Title: "最新添加", Limit: 12},
		}},
	}}
	saved := embyBoardJSON(b)
	got := embyBoardParse(saved)
	if len(got.Sections) != 1 || len(got.Sections[0].Widgets) != 2 {
		t.Fatalf("read back %+v", got)
	}
	w := got.Sections[0].Widgets[1]
	if w.Kind != embyWidgetShelf || w.Source != "latest" || w.Limit != 12 {
		t.Fatalf("the shelf came back as %+v", w)
	}
	if got.Sections[0].Title != "今天" {
		t.Fatalf("the section's title came back as %q", got.Sections[0].Title)
	}
}

func TestABrokenBoardFallsBackToTheDefaultOne(t *testing.T) {
	for _, saved := range []string{"", "   ", "{", `{"sections":[{"widgets":[{"kind":"nope","source":"latest"}]}]}`} {
		b := embyBoardParse(saved)
		if len(b.Sections) == 0 {
			t.Fatalf("%q gave an empty board", saved)
		}
		for _, sec := range b.Sections {
			for _, w := range sec.Widgets {
				if !w.Kind.known() || w.Source == "" {
					t.Fatalf("%q kept a block it cannot draw: %+v", saved, w)
				}
			}
		}
	}
}

func TestEveryLayoutSaysWhatItIs(t *testing.T) {
	for _, k := range embyWidgetKinds {
		if k.label() == "" || k.label() == string(k) {
			t.Fatalf("the layout %q has no name", k)
		}
		if !k.known() {
			t.Fatalf("%q is not offered", k)
		}
	}
	if embyWidgetKind("wat").known() {
		t.Fatal("an unknown layout was accepted")
	}
}

func TestTheEditorCyclesThroughEveryLayout(t *testing.T) {
	seen := map[embyWidgetKind]bool{}
	k := embyWidgetKinds[0]
	for i := 0; i < len(embyWidgetKinds); i++ {
		seen[k] = true
		k = embyWidgetKinds[(embyWidgetIndex(k)+1)%len(embyWidgetKinds)]
	}
	if len(seen) != len(embyWidgetKinds) {
		t.Fatalf("the cycle reached %d of %d layouts", len(seen), len(embyWidgetKinds))
	}
	if k != embyWidgetKinds[0] {
		t.Fatalf("the cycle ended at %q rather than where it began", k)
	}
}

func TestTheSourceCycleIncludesTheLibrariesAndTheModules(t *testing.T) {
	e := &embyApp{}
	list := embySources(e)
	if len(list) < 5 {
		t.Fatalf("the editor offers %d sources", len(list))
	}
	if list[0] != "banner" {
		t.Fatalf("the first source is %q", list[0])
	}
	for i := 0; i < len(list); i++ {
		if got := embySourceIndex(list, list[i]); got != i {
			t.Fatalf("%q is at %d, found at %d", list[i], i, got)
		}
	}
}

func TestABlockDrawsNoMoreThanItSaysAndNoFewerThanOne(t *testing.T) {
	if n := embyWidgetDefaultLimit(embyWidgetShelf); n <= 0 {
		t.Fatalf("a shelf draws %d", n)
	}
	if n := embyWidgetDefaultLimit(embyWidgetWall); n <= embyWidgetDefaultLimit(embyWidgetRank) {
		t.Fatalf("a wall draws %d and a chart %d", n, embyWidgetDefaultLimit(embyWidgetRank))
	}
}

func TestPlayedShareReadsThePosition(t *testing.T) {
	it := embyItemPlayed(1000, 250)
	if got := embyPlayedShare(it); got < 0.24 || got > 0.26 {
		t.Fatalf("a quarter played reads as %v", got)
	}
	if got := embyPlayedShare(embyItemPlayed(0, 0)); got != 0 {
		t.Fatalf("a film with no length reads as %v", got)
	}
}
