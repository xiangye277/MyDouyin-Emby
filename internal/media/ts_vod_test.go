package media

import (
	"encoding/binary"
	"testing"
)

// TestBuildTSPMTSurvivesItsOwnParser: the table the plan writes must read back
// as the two streams it names, with a valid CRC — a zeroed
// section_syntax_indicator makes Windows refuse every segment with
// E_UNEXPECTED, which reads like a container bug.
func TestBuildTSPMTSurvivesItsOwnParser(t *testing.T) {
	all := []tsPMTStream{
		{typ: 0x1b, pid: 0x1021},
		{typ: 0x86, pid: 0x102c, desc: []byte{0x05, 0x04, 'D', 'T', 'S', '1'}},
		{typ: 0x81, pid: 0x102d, desc: []byte{0x05, 0x04, 'A', 'C', '-', '3'}},
	}
	pkt := buildTSPMT(0x100, 0x1001, nil, all, 0x1021, 0x102d)
	if len(pkt) != tsPacketSize || pkt[0] != 0x47 {
		t.Fatalf("packet is not one TS packet: %x", pkt[:8])
	}
	payload, ok := tsPayload(pkt)
	if !ok {
		t.Fatal("no payload")
	}
	streams, pcr, _, ok := parseTSPMT(payload)
	if !ok {
		t.Fatal("the table does not parse")
	}
	if pcr != 0x1001 {
		t.Fatalf("pcr pid = %#x, want 0x1001", pcr)
	}
	if len(streams) != 2 {
		t.Fatalf("streams = %+v, want the video and one sound", streams)
	}
	if streams[0].typ != 0x1b || streams[0].pid != 0x1021 {
		t.Fatalf("video = %+v", streams[0])
	}
	if streams[1].typ != 0x81 || streams[1].pid != 0x102d {
		t.Fatalf("sound = %+v, want AC-3 at 0x102d (DTS left out)", streams[1])
	}
	// The CRC covers the section from its first byte to the one before it.
	sec := payload[1+int(payload[0]):]
	end := 3 + int(binary.BigEndian.Uint16(sec[1:3])&0x0fff)
	if end > len(sec) {
		t.Fatalf("section length %d over a payload of %d", end, len(sec))
	}
	if got := mpegTSCRC32(sec[:end]); got != 0 {
		t.Fatalf("CRC over the whole section = %#x, want 0", got)
	}
	if sec[1]&0x80 == 0 {
		t.Fatal("section_syntax_indicator is clear")
	}
	if sec[0] != 0x02 {
		t.Fatalf("table id = %#x, want a PMT (0x02)", sec[0])
	}
}

// TestChooseTSStreamsPrefersADecodableSound: rank must put AAC before AC-3,
// AC-3 before DTS, and DTS last — Windows has no DTS decoder, so picking it
// means a silent picture.
func TestChooseTSStreamsPrefersADecodableSound(t *testing.T) {
	streams := []tsPMTStream{
		{typ: 0x24, pid: 0x1001},
		{typ: 0x86, pid: 0x1002}, // DTS-HD MA
		{typ: 0x81, pid: 0x1003}, // AC-3
		{typ: 0x0f, pid: 0x1004}, // AAC
	}
	video, audio, typ, vtyp := chooseTSStreams(streams, -1)
	if video != 0x1001 || vtyp != 0x24 {
		t.Fatalf("video = %#x/%#x", video, vtyp)
	}
	if audio != 0x1004 || typ != 0x0f {
		t.Fatalf("sound = %#x/%#x, want the AAC track", audio, typ)
	}
	// A viewer's own choice wins, counted among the sound streams only: the
	// second sound here is the AC-3 track.
	if _, audio, _, _ := chooseTSStreams(streams, 1); audio != 0x1003 {
		t.Fatalf("picked sound = %#x, want the second sound (AC-3)", audio)
	}
}

// TestTSUnwrapCrossesThe33BitWrap: timestamps are 33 bits and wrap about every
// 26 hours; a segment past the wrap must measure from the file's start.
func TestTSUnwrapCrossesThe33BitWrap(t *testing.T) {
	base := int64(tsWrap - 90000) // one second before the wrap
	if got := tsUnwrap(tsWrap-1, base); got != 89999 {
		t.Fatalf("unwrap before the wrap = %d, want 89999", got)
	}
	if got := tsUnwrap(10, base); got != 90010 {
		t.Fatalf("unwrap after the wrap = %d, want 90010", got)
	}
	if got := tsUnwrap(90000, 0); got != 90000 {
		t.Fatalf("unwrap from zero = %d", got)
	}
}

// TestTSSyncOffsetKeepsThePacketGrid: a buffer read at an awkward offset must
// be aligned to the file's own 188-byte grid, not to the buffer's start.
func TestTSSyncOffsetKeepsThePacketGrid(t *testing.T) {
	buf := make([]byte, 4*tsPacketSize)
	for i := 0; i < len(buf); i++ {
		buf[i] = 0xAA
	}
	for i := 0; i < len(buf); i += tsPacketSize {
		buf[i] = 0x47
	}
	if got := tsSyncOffset(buf, 0); got != 0 {
		t.Fatalf("aligned buffer -> %d", got)
	}
	if got := tsSyncOffset(buf, tsPacketSize); got != 0 {
		t.Fatalf("a read at a packet boundary -> %d, want 0", got)
	}
	if got := tsSyncOffset(buf, 100); got != tsPacketSize {
		t.Fatalf("a read mid-packet -> %d, want %d", got, tsPacketSize)
	}
}

// TestTSVODPlaylistIsVDHLS: the playlist must declare its length and end, or
// Media Engine waits for segments that never come.
func TestTSVODPlaylistIsVDHLS(t *testing.T) {
	p := &tsVODPlan{duration: 13.5, segs: 3, bytes: 1e6}
	body := p.playlist()
	for _, want := range []string{"#EXTM3U", "#EXT-X-PLAYLIST-TYPE:VOD", "#EXT-X-ENDLIST", "ts/0.ts", "ts/2.ts"} {
		if !contains(body, want) {
			t.Errorf("playlist lacks %q:\n%s", want, body)
		}
	}
	if contains(body, "ts/3.ts") {
		t.Errorf("playlist names a segment past the film:\n%s", body)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
