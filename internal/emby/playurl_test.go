package emby

import (
	"net/url"
	"strings"
	"testing"
)

// playClient is a signed-in client with no server behind it: the addresses
// PlayURL builds are the subject, not the requests.
func playClient() *Client {
	return New(Config{ServerURL: "https://emby.example", Token: "tok", UserID: "u1"})
}

// source is a media source with one video, one sound and the subtitles given.
func source(container string, bitrate int, direct, stream, transcodes bool, streams ...MediaStream) MediaSource {
	return MediaSource{ID: "ms1", Container: container, Bitrate: bitrate,
		SupportsDirectPlay: direct, SupportsDirectStream: stream, SupportsTranscoding: transcodes,
		DirectStreamURL: "/Videos/i1/stream.ts?Static=false", MediaStreams: streams}
}

func video(width, height int, codec string) MediaStream {
	return MediaStream{Index: 0, Type: "Video", Codec: codec, Width: width, Height: height}
}

func subtitle(index int, codec string, external, def bool) MediaStream {
	return MediaStream{Index: index, Type: "Subtitle", Codec: codec, IsExternal: external, IsDefault: def}
}

// TestPlayURLPrefersTheFile is the gate that decides whether the picture is
// the file's own: a server that offers both the file and its repackaging is
// asked for the file, since only that keeps the container's colour boxes.
func TestPlayURLPrefersTheFile(t *testing.T) {
	c := playClient()
	src := source("mkv", 74_540_000, true, true, false, video(3840, 2160, "hevc"))
	u, method := c.PlayURL("i1", src, PlayOptions{File: true})
	if method != PlayDirectPlay {
		t.Fatalf("method = %q, want %q", method, PlayDirectPlay)
	}
	if !strings.Contains(u, "/Videos/i1/stream") || !strings.Contains(u, "static=true") {
		t.Fatalf("url = %q, want the file's own stream", u)
	}
}

// TestPlayURLFallsBackToDirectStream: a container the player cannot demux is
// the server's to repackage, and the address says so.
func TestPlayURLFallsBackToDirectStream(t *testing.T) {
	c := playClient()
	src := source("avi", 5_000_000, true, true, false, video(720, 480, "mpeg4"))
	if _, method := c.PlayURL("i1", src, PlayOptions{File: false}); method != PlayDirectStream {
		t.Fatalf("method = %q, want %q", method, PlayDirectStream)
	}
}

// TestPlayURLRemuxesWhenFileIsNotOnOffer: a server that can only repackage
// is played from its repackaging, not transcoded.
func TestPlayURLRemuxesWhenFileIsNotOnOffer(t *testing.T) {
	c := playClient()
	src := source("mkv", 20_000_000, false, false, true, video(1920, 1080, "h264"))
	u, method := c.PlayURL("i1", src, PlayOptions{File: true})
	if method != PlayDirectStream {
		t.Fatalf("method = %q, want %q (url %q)", method, PlayDirectStream, u)
	}
}

// TestPlayURLNeverBurnsATextSubtitle: an SRT inside the file is a track of
// words, which this player draws itself; asking the server to burn it in
// would turn a 4K HDR film into an 8-bit transcode.
func TestPlayURLNeverBurnsATextSubtitle(t *testing.T) {
	c := playClient()
	src := source("mkv", 74_540_000, true, true, true, video(3840, 2160, "hevc"),
		subtitle(3, "subrip", false, true))
	u, method := c.PlayURL("i1", src, PlayOptions{File: true, SubtitleIndex: 3})
	if method != PlayDirectPlay {
		t.Fatalf("a text subtitle forced %q (url %q), want direct play", method, u)
	}
}

// TestPlayURLBurnsABitmapSubtitle: PGS is pictures of words, and no decoder
// here can put it into the frame, so the server must.
func TestPlayURLBurnsABitmapSubtitle(t *testing.T) {
	c := playClient()
	src := source("mkv", 74_540_000, true, true, true, video(3840, 2160, "hevc"),
		subtitle(4, "pgssub", false, false))
	u, method := c.PlayURL("i1", src, PlayOptions{File: true, SubtitleIndex: 4})
	if method != PlayTranscode {
		t.Fatalf("method = %q, want a transcode that burns the track in", method)
	}
	q, err := url.Parse(u)
	if err != nil {
		t.Fatal(err)
	}
	if got := q.Query().Get("SubtitleMethod"); got != "Encode" {
		t.Fatalf("SubtitleMethod = %q, want Encode", got)
	}
	if got := q.Query().Get("SubtitleStreamIndex"); got != "4" {
		t.Fatalf("SubtitleStreamIndex = %q, want 4", got)
	}
}

// TestTranscodeURLDoesNotBurnByDefault: the HLS the server makes of a file it
// has no address for must not burn a subtitle nobody asked for.
func TestTranscodeURLDoesNotBurnByDefault(t *testing.T) {
	c := playClient()
	src := source("mpg", 3_000_000, false, false, true, video(720, 576, "mpeg2video"))
	u := c.transcodeURL("i1", src, -1, Quality{})
	if strings.Contains(u, "SubtitleMethod") || strings.Contains(u, "SubtitleStreamIndex") {
		t.Fatalf("url = %q, want no subtitle burning", u)
	}
}

// TestPlayURLCapsOnlyWhenAsked: a bitrate cap is the viewer's own choice and
// still goes to the encoder.
func TestPlayURLCapsOnlyWhenAsked(t *testing.T) {
	c := playClient()
	src := source("mkv", 74_540_000, true, true, true, video(3840, 2160, "hevc"))
	if _, method := c.PlayURL("i1", src, PlayOptions{File: true, Quality: Qualities[1]}); method != PlayTranscode {
		t.Fatalf("a 20 Mbps cap played %q, want a transcode", method)
	}
	if _, method := c.PlayURL("i1", src, PlayOptions{File: true}); method != PlayDirectPlay {
		t.Fatalf("no cap played %q, want direct play", method)
	}
}

// TestSubtitleKind reads the words servers use for each kind of track.
func TestSubtitleKind(t *testing.T) {
	text := []string{"subrip", "srt", "ass", "ssa", "mov_text", "webvtt", "VTT", "text"}
	for _, c := range text {
		if got := SubtitleKindOf(c); got != SubtitleText {
			t.Errorf("%q = %v, want text", c, got)
		}
	}
	image := []string{"pgssub", "hdmv_pgs_subtitle", "dvdsub", "dvbsub", "vobsub"}
	for _, c := range image {
		if got := SubtitleKindOf(c); got != SubtitleImage {
			t.Errorf("%q = %v, want image", c, got)
		}
	}
	if got := SubtitleKindOf("weird"); got != SubtitleUnknown {
		t.Errorf("unknown codec = %v", got)
	}
}

// TestDefaultSubtitleFollowsTheServerThenTheLanguage: the track the server
// marks default wins; else the first in the viewer's language; an English-only
// file does not turn subtitles on for a Chinese viewer who did not ask.
func TestDefaultSubtitleFollowsTheServerThenTheLanguage(t *testing.T) {
	langs := []string{"zh-Hans", "zh", "en"}
	withDefault := MediaSource{MediaStreams: []MediaStream{
		subtitle(1, "subrip", false, false), {Index: 2, Type: "Subtitle", Codec: "subrip", IsDefault: true},
	}}
	if got := DefaultSubtitle(withDefault, langs); got != 2 {
		t.Fatalf("default track = %d, want 2", got)
	}
	byLang := MediaSource{MediaStreams: []MediaStream{
		{Index: 1, Type: "Subtitle", Codec: "subrip", Language: "eng"},
		{Index: 2, Type: "Subtitle", Codec: "subrip", Language: "zh-Hans"},
	}}
	if got := DefaultSubtitle(byLang, langs); got != 2 {
		t.Fatalf("language pick = %d, want 2", got)
	}
	// This server tags tracks with the three-letter codes Matroska writes.
	byThreeLetter := MediaSource{MediaStreams: []MediaStream{
		{Index: 1, Type: "Subtitle", Codec: "subrip", Language: "eng"},
		{Index: 2, Type: "Subtitle", Codec: "subrip", Language: "chi"},
	}}
	if got := DefaultSubtitle(byThreeLetter, langs); got != 2 {
		t.Fatalf("chi track = %d, want 2", got)
	}
	// A source whose only default is a bitmap track still finds the text one
	// in the right language, which is the case this server serves most.
	pgsDefault := MediaSource{MediaStreams: []MediaStream{
		{Index: 2, Type: "Subtitle", Codec: "hdmv_pgs_subtitle", Language: "chi", IsDefault: true},
		{Index: 10, Type: "Subtitle", Codec: "subrip", Language: "chi"},
	}}
	if got := DefaultSubtitle(pgsDefault, langs); got != 10 {
		t.Fatalf("text track beside a bitmap default = %d, want 10", got)
	}
	englishOnly := MediaSource{MediaStreams: []MediaStream{
		{Index: 1, Type: "Subtitle", Codec: "subrip", Language: "eng"},
	}}
	if got := DefaultSubtitle(englishOnly, []string{"zh"}); got != -1 {
		t.Fatalf("english-only pick = %d, want none", got)
	}
	imageOnly := MediaSource{MediaStreams: []MediaStream{subtitle(1, "pgssub", false, true)}}
	if got := DefaultSubtitle(imageOnly, langs); got != -1 {
		t.Fatalf("bitmap only pick = %d, want none (it would transcode)", got)
	}
}

// TestLanguageMatchesSpansScripts: a preference of "zh" must find a track
// tagged "zh-Hans", and the other way round.
func TestLanguageMatchesSpansScripts(t *testing.T) {
	cases := [][2]string{{"zh-Hans", "zh"}, {"zh", "zh-Hans"}, {"en-US", "en"}, {"zh-Hant", "zh-Hans"}, {"", "zh"}, {"zh", ""}}
	want := []bool{true, true, true, false, false, false}
	for i, c := range cases {
		if got := languageMatches(c[0], c[1]); got != want[i] {
			t.Errorf("languageMatches(%q,%q) = %v, want %v", c[0], c[1], got, want[i])
		}
	}
}

// TestDeviceProfileAdvertisesOnlyWhatPlays: a profile naming dts or truehd
// makes the server hand over a track Windows cannot decode, and one naming a
// container the proxy cannot demux makes it hand over a file that never plays.
func TestDeviceProfileAdvertisesOnlyWhatPlays(t *testing.T) {
	p := deviceProfile(Quality{})
	raw, ok := p["DirectPlayProfiles"].([]map[string]any)
	if !ok || len(raw) == 0 {
		t.Fatal("no direct play profiles")
	}
	audio := raw[0]["AudioCodec"].(string)
	for _, bad := range []string{"dts", "truehd"} {
		if strings.Contains(audio, bad) {
			t.Errorf("AudioCodec %q names %q", audio, bad)
		}
	}
	for _, good := range []string{"aac", "ac3", "eac3"} {
		if !strings.Contains(audio, good) {
			t.Errorf("AudioCodec %q lacks %q", audio, good)
		}
	}
}
