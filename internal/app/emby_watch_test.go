package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatchingCountsTheHoursAndTheGenres(t *testing.T) {
	now := time.Date(2026, 12, 9, 20, 0, 0, 0, time.Local) // a Wednesday
	entries := []embyWatchEntry{
		{ID: "a", Name: "隐剑鬼爪", Kind: "movie", Genres: []string{"剧情"}, Seconds: 3600,
			At: time.Date(2026, 12, 9, 21, 0, 0, 0, time.Local)},
		{ID: "b", Name: "第三集", Series: "火旺", Kind: "episode", Genres: []string{"动漫"}, Seconds: 1440,
			At: time.Date(2026, 12, 8, 22, 0, 0, 0, time.Local)},
		{ID: "c", Name: "庆余年", Kind: "episode", Genres: []string{"剧情"}, Seconds: 2700,
			At: time.Date(2026, 11, 20, 20, 0, 0, 0, time.Local)},
	}
	s := embyWatchStatsOf(entries, now)
	if s.Total != time.Hour+24*time.Minute+45*time.Minute {
		t.Fatalf("the total is %v", s.Total)
	}
	if s.Movies != 1 || s.Episodes != 2 {
		t.Fatalf("%d films and %d episodes", s.Movies, s.Episodes)
	}
	if s.Days != 3 {
		t.Fatalf("the log spans %d days", s.Days)
	}
	// Wednesday is index 2, Monday first; nine in the evening is hour 21.
	if s.Heat[2][21] != 3600 {
		t.Fatalf("the heat map has %d at Wednesday 21", s.Heat[2][21])
	}
	if s.Heat[1][22] != 1440 {
		t.Fatalf("the heat map has %d at Tuesday 22", s.Heat[1][22])
	}
	if len(s.Genres) != 2 || s.Genres[0].Genre != "剧情" || s.Genres[0].Seconds != 6300 {
		t.Fatalf("the genres are %+v", s.Genres)
	}
	// The last Thursday is the week of the 7th; the ninth is in it.
	if s.ThisWeek != time.Hour+24*time.Minute {
		t.Fatalf("this week is %v", s.ThisWeek)
	}
	if len(s.Weeks) != 12 {
		t.Fatalf("the chart has %d weeks", len(s.Weeks))
	}
	if s.Weeks[11].Seconds != 3600+1440 {
		t.Fatalf("the last bar is %d", s.Weeks[11].Seconds)
	}
	if s.Month[9] != 3600 || s.Month[20] != 0 {
		t.Fatalf("the month reads %v", s.Month)
	}
	if len(s.Trend) != 30 {
		t.Fatalf("the trend has %d days", len(s.Trend))
	}
	if s.Recent[0].ID != "a" {
		t.Fatalf("the report begins with %q", s.Recent[0].ID)
	}
}

func TestAnEmptyLogSaysSo(t *testing.T) {
	s := embyWatchStatsOf(nil, time.Now())
	if s.Total != 0 || s.Days != 0 || len(s.Recent) != 0 {
		t.Fatalf("an empty log reads %+v", s)
	}
	if got := embyWatchSentence(s); got != "还没有记录" {
		t.Fatalf("the line reads %q", got)
	}
}

func TestASpanReadsAsAHoursAndMinutes(t *testing.T) {
	cases := map[time.Duration]string{
		30 * time.Second: "1 分钟",
		45 * time.Minute: "45 分钟",
		time.Hour:        "1 小时",
		90 * time.Minute: "1 小时 30 分",
		0:                "0 分钟",
	}
	for d, want := range cases {
		if got := embySpan(d); got != want {
			t.Fatalf("%v reads %q, want %q", d, got, want)
		}
	}
}

func TestTheLogKeepsOneLineAFilmADay(t *testing.T) {
	file := filepath.Join(t.TempDir(), "emby-watch.json")
	w := newEmbyWatchLog(file)
	day := time.Now()
	w.Note(embyWatchEntry{ID: "a", Name: "隐剑鬼爪", Kind: "movie", Seconds: 600, At: day})
	w.Note(embyWatchEntry{ID: "a", Name: "隐剑鬼爪", Kind: "movie", Seconds: 900, At: day.Add(time.Minute)})
	w.Note(embyWatchEntry{ID: "a", Name: "隐剑鬼爪", Kind: "movie", Seconds: 300, At: day.AddDate(0, 0, -1)})
	all := w.all()
	if len(all) != 2 {
		t.Fatalf("the log holds %d lines, want one per film a day: %+v", len(all), all)
	}
	today := 0
	for _, e := range all {
		if e.At.YearDay() == day.YearDay() {
			today = e.Seconds
		}
	}
	if today != 1500 {
		t.Fatalf("today's line is %d seconds, want 600+900", today)
	}
	w.save()
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the log was not written: %v", err)
	}
	back := newEmbyWatchLog(file)
	if len(back.all()) != 2 {
		t.Fatalf("the log came back with %d lines", len(back.all()))
	}
}

func TestTheHeatRampStaysWithinItsStrength(t *testing.T) {
	if c := embyHeatRamp(0); c.A != 0 && c.A < 8 {
		t.Fatalf("an empty cell is drawn at %d alpha", c.A)
	}
	if embyHeatTint(0, 0).A != embyHeatRamp(0).A {
		t.Fatal("a cell with nothing to divide by is not the empty one")
	}
	full := embyHeatTint(10, 10)
	half := embyHeatTint(5, 10)
	if full.A <= half.A {
		t.Fatalf("the busiest cell (%d) is no darker than half of it (%d)", full.A, half.A)
	}
}
