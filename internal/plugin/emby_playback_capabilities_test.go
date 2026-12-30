package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// Playback negotiation must not promise combinations the built-in MKV remuxer
// rejects before a decoder even opens. All requests here stay on httptest.
func TestEmbyPlaybackCapabilityProfile(t *testing.T) {
	mock, calls := newMockEmbyServer(t, "")
	defer mock.Close()
	inst := openTestEmby(t, mock.URL, RegistryOptions{})
	if _, err := inst.ResolvePlayable(context.Background(), "mov_dune", ""); err != nil {
		t.Fatal(err)
	}
	calls.mu.Lock()
	defer calls.mu.Unlock()
	if len(calls.playbackInfoBodies) == 0 {
		t.Fatal("PlaybackInfo was not requested")
	}
	profile := calls.playbackInfoBodies[len(calls.playbackInfoBodies)-1]["DeviceProfile"].(map[string]any)
	profiles := profile["DirectPlayProfiles"].([]any)
	wantAudio := map[string]string{"mp4,m4v,mov,ts,m2ts": "aac,mp3,ac3,eac3", "mkv": "aac,ac3,eac3"}
	seen := map[string]bool{}
	var sawH264AAC, sawMKV bool
	for _, raw := range profiles {
		p := raw.(map[string]any)
		if p["Type"] != "Video" {
			continue
		}
		containerList := p["Container"].(string)
		if p["VideoCodec"] != "h264,hevc,h265" || p["AudioCodec"] != wantAudio[containerList] || seen[containerList] {
			t.Error("native capability profile changed its exact container/codec contract")
		}
		seen[containerList] = true
		containers := strings.Split(p["Container"].(string), ",")
		video := strings.Split(p["VideoCodec"].(string), ",")
		audio := strings.Split(p["AudioCodec"].(string), ",")
		if slices.Contains(containers, "mp4") && slices.Contains(video, "h264") && slices.Contains(audio, "aac") {
			sawH264AAC = true
		}
		for _, unsupported := range []string{"dts", "truehd"} {
			if slices.Contains(audio, unsupported) {
				t.Errorf("profile advertises unsupported native audio %s", unsupported)
			}
		}
		if slices.Contains(containers, "mkv") || slices.Contains(containers, "webm") {
			sawMKV = sawMKV || slices.Contains(containers, "mkv")
			for _, codec := range video {
				if !slices.Contains([]string{"h264", "hevc", "h265"}, codec) {
					t.Errorf("MKV profile advertises unsupported video %s", codec)
				}
			}
			for _, codec := range audio {
				if !slices.Contains([]string{"aac", "ac3", "eac3"}, codec) {
					t.Errorf("MKV profile advertises unsupported audio %s", codec)
				}
			}
		}
	}
	if !sawH264AAC || !sawMKV || len(seen) != len(wantAudio) {
		t.Fatal("safe H.264/AAC MP4 and native MKV playback must remain negotiable")
	}
	transcodes := profile["TranscodingProfiles"].([]any)
	if len(transcodes) != 1 {
		t.Fatal("expected one native HLS transcode profile")
	}
	tx := transcodes[0].(map[string]any)
	for field, want := range map[string]string{"Container": "ts", "Type": "Video", "VideoCodec": "h264", "AudioCodec": "aac", "Protocol": "hls", "MaxAudioChannels": "2"} {
		if tx[field] != want {
			t.Errorf("transcode profile changed %s", field)
		}
	}
}

func TestEmbyPlaybackTranscodingCapability(t *testing.T) {
	for _, tc := range []struct {
		name       string
		transcode  any
		direct     bool
		preference string
		wantHLS    bool
		wantError  bool
	}{
		{"disabled with direct", false, true, "", false, false},
		{"disabled without direct", false, false, "", false, true},
		{"disabled audio override", false, true, "audio:1", false, true},
		{"omitted remains compatible", nil, true, "", true, false},
		{"enabled remains available", true, true, "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock, _ := newMockEmbyServer(t, "")
			defer mock.Close()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "/PlaybackInfo") {
					mock.Config.Handler.ServeHTTP(w, r)
					return
				}
				ms := map[string]any{
					"Id": "fixture-source", "Container": "mp4", "SupportsDirectPlay": tc.direct,
					"MediaStreams": []map[string]any{
						{"Index": 0, "Type": "Video", "Codec": "h264", "Width": 1280, "Height": 720},
						{"Index": 1, "Type": "Audio", "Codec": "aac", "Channels": 2},
					},
				}
				if tc.transcode != nil {
					ms["SupportsTranscoding"] = tc.transcode
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"PlaySessionId": "fixture-session", "MediaSources": []any{ms}})
			}))
			defer srv.Close()
			inst := openTestEmby(t, srv.URL, RegistryOptions{})
			ctx := context.Background()
			if _, err := inst.(Configurable).CallAction(ctx, "set_play_strategy", map[string]string{"value": "transcode_first"}); err != nil {
				t.Fatal(err)
			}
			stream, err := inst.ResolvePlayable(ctx, "mov_dune", tc.preference)
			if tc.wantError {
				if err == nil || !strings.Contains(err.Error(), "转码") {
					t.Fatal("disabled transcode must give an explicit capability error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var hls int
			for _, line := range stream.Lines {
				if line.Transcoded || line.URLKind == "hls" {
					hls++
				}
			}
			if (hls > 0) != tc.wantHLS || stream.Transcoded != tc.wantHLS {
				t.Errorf("HLS lines=%d, selected transcoded=%v; want transcode=%v", hls, stream.Transcoded, tc.wantHLS)
			}
			if !tc.wantHLS {
				for _, track := range stream.AudioTracks {
					if track.StreamURL != "" || track.Transcoded {
						t.Error("disabled transcode still exposed an audio transcode URL")
					}
				}
			}
		})
	}
}
