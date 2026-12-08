package app

import (
	"testing"

	"douyin/internal/emby"
)

// cand is a media source with one video track, for the ranking tests.
func cand(id, container string, bitrate, width, height int, direct, stream, transcodes bool, hdr, transfer string, depth int) emby.MediaSource {
	return emby.MediaSource{
		ID: id, Container: container, Bitrate: bitrate,
		SupportsDirectPlay: direct, SupportsDirectStream: stream, SupportsTranscoding: transcodes,
		RunTimeTicks: 2 * 3600 * emby.TicksPerSecond,
		MediaStreams: []emby.MediaStream{{
			Index: 0, Type: "Video", Codec: "hevc", Width: width, Height: height,
			VideoRange: hdr, ColorTransfer: transfer, BitDepth: depth,
		}},
	}
}

// TestEmbyCandidatesRankTheFileFirst: the source this player can read itself
// wins over one only the server can repackage, whatever their bitrates.
func TestEmbyCandidatesRankTheFileFirst(t *testing.T) {
	info := emby.PlaybackInfo{Sources: []emby.MediaSource{
		cand("avi", "avi", 40_000_000, 3840, 2160, true, true, false, "SDR", "", 8),
		cand("mkv", "mkv", 20_000_000, 1920, 1080, true, true, false, "SDR", "", 8),
	}}
	got := embyCandidates(info)
	if len(got) != 2 || got[0].src.ID != "mkv" {
		t.Fatalf("order = %v, want the MKV first", []string{got[0].src.ID, got[1].src.ID})
	}
	if !got[0].demux || got[1].demux {
		t.Fatalf("demux flags = %v/%v", got[0].demux, got[1].demux)
	}
}

// TestEmbyCandidatesPreferHigherBitrate: between two files it can read, the
// one with more bits is the better picture.
func TestEmbyCandidatesPreferHigherBitrate(t *testing.T) {
	info := emby.PlaybackInfo{Sources: []emby.MediaSource{
		cand("low", "mkv", 23_000_000, 3840, 2160, true, true, false, "SDR", "", 8),
		cand("high", "mkv", 74_540_000, 3840, 2160, true, true, false, "SDR", "", 8),
	}}
	if got := embyCandidates(info); got[0].src.ID != "high" {
		t.Fatalf("first = %q, want the 74 Mbps file", got[0].src.ID)
	}
}

// TestEmbyCandidatesPreferSDRWhileThescreenIsEightBit: an HDR film shown
// through an 8-bit pipeline is darker than the SDR version of the same film,
// so the SDR one is the better picture until HDR output exists.
func TestEmbyCandidatesPreferSDRWhileTheScreenIsEightBit(t *testing.T) {
	info := emby.PlaybackInfo{Sources: []emby.MediaSource{
		cand("hdr", "mkv", 74_540_000, 3840, 2160, true, true, false, "HDR10", "smpte2084", 10),
		cand("sdr", "mkv", 40_000_000, 3840, 2160, true, true, false, "SDR", "", 8),
	}}
	got := embyCandidates(info)
	if got[0].src.ID != "sdr" {
		t.Fatalf("first = %q (%s), want the SDR file", got[0].src.ID, got[0].hdr)
	}
	if got[1].hdr != "HDR10" {
		t.Fatalf("hdr detect = %q", got[1].hdr)
	}
}

// TestEmbyGroupsFoldLinesOfOneFile: eight lines of the same 80 GB film are one
// choice with eight lines, and a 25 GB version is another choice.
func TestEmbyGroupsFoldLinesOfOneFile(t *testing.T) {
	var sources []emby.MediaSource
	for _, id := range []string{"a", "b", "c"} {
		sources = append(sources, cand(id, "mkv", 74_540_000, 3840, 2160, true, true, false, "SDR", "", 8))
	}
	sources = append(sources, cand("small", "mkv", 23_040_000, 3840, 2160, true, true, false, "SDR", "", 8))
	groups := embyGroups(embyCandidates(emby.PlaybackInfo{Sources: sources}))
	if len(groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(groups))
	}
	if len(groups[0]) != 3 {
		t.Fatalf("first group has %d lines, want 3", len(groups[0]))
	}
}

// TestEmbyHDRReadsTheServersWords: the transfer comes from VideoRange when the
// server says it, and from the colour transfer when it does not.
func TestEmbyHDRReadsTheServersWords(t *testing.T) {
	cases := []struct {
		v    emby.MediaStream
		want string
	}{
		{emby.MediaStream{VideoRange: "HDR"}, "HDR10"},
		{emby.MediaStream{VideoRange: "SDR"}, "SDR"},
		{emby.MediaStream{VideoRangeType: "DOVI"}, "DV"},
		{emby.MediaStream{ColorTransfer: "smpte2084"}, "HDR10"},
		{emby.MediaStream{ColorTransfer: "arib-std-b67"}, "HLG"},
		{emby.MediaStream{ColorPrimaries: "bt2020", BitDepth: 10}, "HDR10"},
		{emby.MediaStream{ColorPrimaries: "bt709", BitDepth: 8}, "SDR"},
	}
	for _, c := range cases {
		if got := embyHDR(c.v); got != c.want {
			t.Errorf("embyHDR(%+v) = %q, want %q", c.v, got, c.want)
		}
	}
}

// TestEmbyBadgesNeverClaimHDR: the state line says HDR→SDR while the picture
// leaves the engine in 8 bits, and says nothing about HDR that is not true.
func TestEmbyBadgesNeverClaimHDR(t *testing.T) {
	p := &embyPlayer{
		playMethod: emby.PlayDirectPlay,
		source: emby.MediaSource{
			ID: "ms1", Bitrate: 74_540_000,
			MediaStreams: []emby.MediaStream{
				{Index: 0, Type: "Video", Codec: "hevc", Width: 3840, Height: 2160, VideoRange: "HDR", BitDepth: 10},
				{Index: 1, Type: "Audio", Codec: "eac3", Channels: 6},
			},
		},
	}
	var texts []string
	for _, b := range p.embyBadges() {
		texts = append(texts, b.text)
		if b.text == "HDR" {
			t.Fatal("the state line claims HDR while the pipeline is 8-bit")
		}
	}
	want := []string{"直连", "4K", "HDR10→SDR", "10-bit→8-bit", "74.5 Mbps", "HEVC", "EAC3 6ch"}
	if len(texts) != len(want) {
		t.Fatalf("badges = %v, want %v", texts, want)
	}
	for i := range want {
		if texts[i] != want[i] {
			t.Fatalf("badge %d = %q, want %q (all %v)", i, texts[i], want[i], texts)
		}
	}
}

// TestEmbyBurnIndexOnlyForBitmapTracks: a text track is drawn here, so it must
// never be the reason a stream is transcoded.
func TestEmbyBurnIndexOnlyForBitmapTracks(t *testing.T) {
	src := emby.MediaSource{MediaStreams: []emby.MediaStream{
		{Index: 0, Type: "Video"},
		{Index: 3, Type: "Subtitle", Codec: "subrip"},
		{Index: 4, Type: "Subtitle", Codec: "pgssub"},
	}}
	if got := burnIndexIn(src, 3); got != -1 {
		t.Fatalf("burnIndexIn(text track) = %d, want none", got)
	}
	if got := burnIndexIn(src, 4); got != 4 {
		t.Fatalf("burnIndexIn(bitmap track) = %d, want 4", got)
	}
	if got := burnIndexIn(src, -2); got != -1 {
		t.Fatalf("burnIndexIn(server pick) = %d, want none", got)
	}
}
