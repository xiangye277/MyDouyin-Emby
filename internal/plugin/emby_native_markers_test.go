package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func embyNativeMarkerSource(id string, seconds int64, chapters []map[string]any) map[string]any {
	return map[string]any{"Id": id, "Name": "Fixture version", "Container": "mp4", "RunTimeTicks": seconds * 10000000,
		"SupportsDirectPlay": true, "SupportsTranscoding": true, "Chapters": chapters,
		"MediaStreams": []map[string]any{{"Index": 0, "Type": "Video", "Codec": "h264", "Width": 1280, "Height": 720},
			{"Index": 1, "Type": "Audio", "Codec": "aac", "Channels": 2}}}
}

func embyNativeChapter(kind string, ticks any) map[string]any {
	return map[string]any{"MarkerType": kind, "StartPositionTicks": ticks}
}

func embyNativeMarkerFixture(t *testing.T, sources []map[string]any) (Instance, *atomic.Int32) {
	t.Helper()
	base, _ := newMockEmbyServer(t, "")
	t.Cleanup(base.Close)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/PlaybackInfo") {
			calls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"PlaySessionId": "fixture-session", "MediaSources": sources})
			return
		}
		if strings.Contains(r.URL.Path, "/MediaSegments") || strings.Contains(r.URL.Path, "/Images/") || strings.Contains(r.URL.Path, "/Videos/") {
			t.Error("marker projection requested an invented endpoint, image or media")
			http.NotFound(w, r)
			return
		}
		base.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return openTestEmby(t, srv.URL, RegistryOptions{}), &calls
}

func TestEmbyNativeMarkersFollowSelectedVersionAndAudio(t *testing.T) {
	const version2 = "edition/2:cut"
	first := embyNativeMarkerSource("first", 120, []map[string]any{
		embyNativeChapter("IntroStart", 0), embyNativeChapter("IntroEnd", 30*10000000), embyNativeChapter("CreditsStart", 110*10000000),
	})
	second := embyNativeMarkerSource(version2, 180, []map[string]any{
		embyNativeChapter("IntroStart", 50*10000000), embyNativeChapter("IntroEnd", 80*10000000), embyNativeChapter("CreditsStart", 160*10000000),
	})
	blocked := embyNativeMarkerSource("blocked", 240, nil)
	blocked["SupportsDirectPlay"], blocked["SupportsTranscoding"] = false, false
	inst, calls := embyNativeMarkerFixture(t, []map[string]any{first, second, blocked})
	for _, preference := range []string{"source/" + url.PathEscape(version2), "source:" + version2, "source/" + url.PathEscape(version2) + "/audio/1", "hls720:" + version2} {
		before := calls.Load()
		stream, err := inst.ResolvePlayable(context.Background(), "mov_dune", preference)
		if err != nil {
			t.Fatal(err)
		}
		if calls.Load() != before+1 {
			t.Fatal("marker projection repeated PlaybackInfo")
		}
		if stream.MediaSourceID != version2 || stream.DurationSec != 180 || stream.SkipMarkers == nil {
			t.Fatal("selected version kept source zero's identity, runtime or markers")
		}
		mark := stream.SkipMarkers
		if mark.EpisodeID != stream.EpisodeID || mark.MediaSourceID != version2 || mark.ConnectionID != stream.ConnectionID ||
			mark.DurationTicks != 180*10000000 || mark.IntroStartTicks == nil || *mark.IntroStartTicks != 50*10000000 ||
			mark.IntroEndTicks == nil || *mark.IntroEndTicks != 80*10000000 {
			t.Fatal("marker scope or ticks changed while resolving the selected version")
		}
		if strings.HasSuffix(preference, "/audio/1") {
			u, _ := url.Parse(stream.StreamURL)
			if !stream.Transcoded || u.Query().Get("MediaSourceId") != version2 || u.Query().Get("AudioStreamIndex") != "1" {
				t.Fatal("source-specific audio selection returned another version")
			}
		}
		var secondHLS int
		for _, line := range stream.Lines {
			if line.MediaSourceID == version2 {
				if line.Transcoded {
					secondHLS++
				}
				if line.DurationSec != 180 || line.SkipMarkers == nil || line.SkipMarkers.MediaSourceID != version2 {
					t.Fatal("a version's alternative line lost runtime or markers")
				}
			} else if line.MediaSourceID == "first" && (line.SkipMarkers == nil || *line.SkipMarkers.IntroEndTicks != 30*10000000) {
				t.Fatal("version markers leaked into another source")
			}
		}
		if secondHLS != 2 {
			t.Fatal("non-primary source did not receive its own HLS fallback lines")
		}
	}
	for _, preference := range []string{"source/missing", "source/blocked", "source/%zz", "source/first/audio/99", "source/first/audio/9999999999999999999999"} {
		if _, err := inst.ResolvePlayable(context.Background(), "mov_dune", preference); err == nil {
			t.Error("invalid or unplayable selected version silently fell back to primary")
		}
	}
	if stream, err := inst.ResolvePlayable(context.Background(), "mov_dune", "audio:1"); err != nil || stream.MediaSourceID != "first" {
		t.Fatal("legacy audio selection lost compatibility")
	}
}

func TestEmbyNativeMarkersRejectUnknownConflictingAndOutOfRange(t *testing.T) {
	for _, tc := range []struct {
		name     string
		duration int64
		chapters []map[string]any
		intro    bool
		credits  bool
	}{
		{"typed-zero-start", 120, []map[string]any{embyNativeChapter("IntroStart", 0), embyNativeChapter("IntroEnd", 300000000)}, true, false},
		{"plain-names", 120, []map[string]any{{"Name": "IntroStart", "StartPositionTicks": 0}, {"Name": "IntroEnd", "StartPositionTicks": 300000000}}, false, false},
		{"missing-start", 120, []map[string]any{embyNativeChapter("IntroEnd", 300000000)}, false, false},
		{"reversed", 120, []map[string]any{embyNativeChapter("IntroStart", 400000000), embyNativeChapter("IntroEnd", 300000000)}, false, false},
		{"out-of-duration", 20, []map[string]any{embyNativeChapter("IntroStart", 0), embyNativeChapter("IntroEnd", 300000000)}, false, false},
		{"unsafe-number", 120, []map[string]any{embyNativeChapter("IntroStart", 0), embyNativeChapter("IntroEnd", 9223372036854775807)}, false, false},
		{"fractional", 120, []map[string]any{embyNativeChapter("IntroStart", .5), embyNativeChapter("IntroEnd", 300000000)}, false, false},
		{"negative", 120, []map[string]any{embyNativeChapter("IntroStart", -1), embyNativeChapter("IntroEnd", 300000000)}, false, false},
		{"duplicate-same", 120, []map[string]any{embyNativeChapter("IntroStart", 0), embyNativeChapter("IntroEnd", 300000000), embyNativeChapter("IntroEnd", 300000000)}, true, false},
		{"duplicate-conflict-keeps-credits", 120, []map[string]any{embyNativeChapter("IntroStart", 0), embyNativeChapter("IntroEnd", 300000000), embyNativeChapter("IntroEnd", 400000000), embyNativeChapter("CreditsStart", 1000000000)}, false, true},
		{"unknown-runtime", 0, []map[string]any{embyNativeChapter("IntroStart", 0), embyNativeChapter("IntroEnd", 300000000)}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inst, calls := embyNativeMarkerFixture(t, []map[string]any{embyNativeMarkerSource("one", tc.duration, tc.chapters)})
			stream, err := inst.ResolvePlayable(context.Background(), "mov_dune", "")
			if err != nil {
				t.Fatal(err)
			}
			mark := stream.SkipMarkers
			if (mark != nil && mark.IntroStartTicks != nil && mark.IntroEndTicks != nil) != tc.intro ||
				(mark != nil && mark.CreditsStartTicks != nil) != tc.credits || calls.Load() != 1 {
				t.Fatal("typed marker policy failed or added playback requests")
			}
		})
	}
}

func TestEmbyNativeMarkerCloneAndJSON(t *testing.T) {
	start, end, credits := int64(0), int64(300000000), int64(1000000000)
	mark := &PlaybackMarkers{EpisodeID: "item", MediaSourceID: "version", ConnectionID: "opaque", DurationTicks: 1200000000,
		IntroStartTicks: &start, IntroEndTicks: &end, CreditsStartTicks: &credits}
	original := ResolvedStream{SkipMarkers: mark, Lines: []LineOption{{DurationSec: 120, SkipMarkers: mark}}}
	cloned := cloneResolvedStream(original)
	if !reflect.DeepEqual(original, cloned) || cloned.SkipMarkers == mark || cloned.Lines[0].SkipMarkers == mark ||
		cloned.Lines[0].SkipMarkers.IntroStartTicks == cloned.SkipMarkers.IntroStartTicks {
		t.Fatal("runtime clone did not detach marker pointer fields")
	}
	*mark.IntroStartTicks = 50000000
	if *cloned.SkipMarkers.IntroStartTicks != 0 || *cloned.Lines[0].SkipMarkers.IntroStartTicks != 0 {
		t.Fatal("marker clone aliases runtime memory")
	}
	raw, err := json.Marshal(cloned)
	if err != nil || !strings.Contains(string(raw), `"intro_start_ticks":0`) {
		t.Fatal("zero intro start was omitted")
	}
	var roundtrip ResolvedStream
	if json.Unmarshal(raw, &roundtrip) != nil || !reflect.DeepEqual(cloned, roundtrip) {
		t.Fatal("marker identity or optional boundary did not survive JSON")
	}
}
