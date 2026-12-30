package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEmbyMediaDetailsProjectionWithoutPlayback(t *testing.T) {
	mock, _ := newMockEmbyServer(t, "/emby")
	defer mock.Close()
	var playback atomic.Int32
	sources := []map[string]any{
		{"Id": "one", "Name": "https://private.invalid?api_key=fixture", "Path": "C:\\secret\\movie.mkv", "Container": "mkv", "Size": int64(5 << 30), "Bitrate": 12000000, "RunTimeTicks": 600000000, "SupportsDirectPlay": true, "SupportsTranscoding": false, "MediaStreams": []map[string]any{
			{"Index": 0, "Type": "Video", "DisplayTitle": "https://private.invalid?token=fixture", "Codec": "hevc", "Width": 3840, "Height": 2160, "AverageFrameRate": 23.976, "VideoRangeType": "HDR10", "ColorPrimaries": "bt2020", "ColorSpace": "bt2020nc", "ColorTransfer": "smpte2084", "BitDepth": 10, "Profile": "Main 10"},
			{"Index": 1, "Type": "Audio", "Codec": "aac", "Language": "eng", "Channels": 2, "ChannelLayout": "stereo", "SampleRate": 48000, "IsDefault": true, "DeliveryUrl": "https://private.invalid/audio?token=fixture"},
		}},
		{"Id": "two", "Container": "mp4", "Size": -1, "Bitrate": 0, "MediaStreams": []map[string]any{{"Index": 0, "Type": "Video", "Width": 3840, "Height": 2160, "RealFrameRate": 25, "BitDepth": 0}, {"Index": -1, "Type": "Audio"}}},
		{"Id": "two", "Name": "duplicate"},
	}
	items := map[string]map[string]any{
		"film":   {"Id": "film", "Name": "Fixture film", "Type": "Movie", "MediaSources": sources, "DateCreated": "2026-12-29T15:00:00Z"},
		"series": {"Id": "series", "Name": "Fixture series", "Type": "Series"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "PlaybackInfo") {
			playback.Add(1)
			w.WriteHeader(500)
			return
		}
		for id, item := range items {
			if strings.HasSuffix(r.URL.Path, "/Users/u_admin_01/Items/"+id) {
				_ = json.NewEncoder(w).Encode(item)
				return
			}
		}
		if strings.HasSuffix(r.URL.Path, "/Shows/series/Seasons") {
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": []any{}})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/Shows/series/Episodes") {
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]any{{"Id": "ep", "Name": "Fixture episode", "Type": "Episode", "Overview": "Full episode plot", "IndexNumber": 1, "ParentIndexNumber": 1, "MediaSources": sources}}})
			return
		}
		mock.Config.Handler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	inst := openTestEmby(t, srv.URL, RegistryOptions{})
	base, err := inst.(StagedEnrichment).BaseDetail(context.Background(), "film")
	if err != nil {
		t.Fatal(err)
	}
	d := base.Detail
	if len(d.MediaSources) != 2 || d.DateCreated != "2026-12-29T15:00:00Z" {
		t.Fatal("missing base media metadata or duplicate IDs survived")
	}
	first := d.MediaSources[0]
	if first.ID != "one" || first.SizeBytes != 5<<30 || first.Bitrate != 12000000 || first.DurationSec != 60 || first.SupportsDirectPlay == nil || !*first.SupportsDirectPlay || first.SupportsTranscoding == nil || *first.SupportsTranscoding {
		t.Fatal("source fields lost known values")
	}
	if len(first.Streams) != 2 || first.Streams[0].Index != 0 || first.Streams[0].FrameRate != 23.976 || first.Streams[0].BitDepth != 10 || first.Streams[1].SampleRate != 48000 || first.Streams[1].ChannelLayout != "stereo" {
		t.Fatal("stream fields lost metadata or valid index zero")
	}
	second := d.MediaSources[1]
	if second.SizeBytes != 0 || second.Bitrate != 0 || second.SupportsDirectPlay != nil || len(second.Streams) != 1 || second.Streams[0].FrameRate != 25 || second.Streams[0].VideoRange != "" {
		t.Fatal("unknown source facts were invented or invalid stream retained")
	}
	raw, _ := json.Marshal(d.MediaSources)
	for _, secret := range []string{"private.invalid", "api_key", "token=", "secret", "DeliveryUrl", "Path"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("media projection leaked forbidden field %q", secret)
		}
	}
	eps, err := inst.AllEpisodes(context.Background(), "series")
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 1 || eps[0].Description != "Full episode plot" || len(eps[0].MediaSources) != 2 {
		t.Fatal("episode source or overview not projected")
	}
	if playback.Load() != 0 {
		t.Fatal("metadata inspection triggered playback negotiation")
	}
}

func TestEmbyMediaDetailsCloneAndJSON(t *testing.T) {
	allowed := false
	input := WorkDetail{MediaSources: []MediaSourceInfo{{ID: "s", SupportsDirectPlay: &allowed, Streams: []MediaStreamInfo{{Index: 0, Type: "Video", Width: 3840}}}}, DateCreated: "2026-12-29"}
	got := cloneWorkDetail(input)
	ep := cloneEpisodeItem(EpisodeItem{ID: "ep", Description: "plot", MediaSources: input.MediaSources})
	allowed = true
	input.MediaSources[0].Streams[0].Width = 720
	if *got.MediaSources[0].SupportsDirectPlay || got.MediaSources[0].Streams[0].Width != 3840 || *ep.MediaSources[0].SupportsDirectPlay || ep.MediaSources[0].Streams[0].Width != 3840 || ep.Description != "plot" {
		t.Fatal("media clone aliases nested input")
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var decoded WorkDetail
	if err = json.Unmarshal(raw, &decoded); err != nil || !reflect.DeepEqual(got, decoded) || !strings.Contains(string(raw), `"index":0`) {
		t.Fatal("media DTO did not preserve optional booleans/index-zero through JSON")
	}
}
