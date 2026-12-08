package media

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A bare MPEG-TS file — what most Chinese IPTV rips and Blu-ray remuxes are —
// is a container neither Media Foundation nor AVFoundation opens, so the app
// decodes it in software, a picture at a time through the file reader: 37
// frames a second for 1080p H.264, 25 for 4K HEVC, which is no headroom at
// all, and no help from the graphics card. Both players do read MPEG-TS when
// it comes in the segments of an HLS, which is what every stream of this app
// already is. This plan serves a TS file that way: its byte ranges, cut where
// a six-second segment's frames begin, each with the program tables in front,
// so the player demuxes it itself and decodes it on the GPU.

const (
	tsVODTargetBytes = 48 << 20  // size a segment aims to stay under
	tsVODMaxSegment  = 6.0       // longest a segment may be, in seconds
	tsVODMinSegment  = 1.0       // shortest, for a film that leaves no choice
	tsVODProbeBytes  = 512 << 10 // read to find where a segment begins
	tsVODMaxSegBytes = 96 << 20  // a segment longer than this ends early
	tsVODMaxProbes   = 5         // re-reads before a segment is placed
)

// tsVODPlan is a TS file served as VOD HLS: consecutive slices of the file,
// cut out as the player asks for them, each with the program tables in front.
type tsVODPlan struct {
	life    context.Context
	source  string
	headers map[string]string
	client  *http.Client
	total   int64

	pmtPID    uint16
	pcrPID    uint16
	videoPID  uint16
	videoType byte
	audioPID uint16
	pat, pmt []byte // whole 188-byte packets, the PMT cut to the two streams

	duration float64
	// segDur is how long each segment is: six seconds of ordinary film, and
	// less of a very high bitrate one, so the server sends no segment larger
	// than tsVODTargetBytes. The playlist's #EXTINF says this, so a segment
	// that ended early would drag the bar behind the picture.
	segDur float64
	segs   int
	basePTS  int64 // 90 kHz ticks of the file's first packet

	mu     sync.Mutex
	starts map[int]int64 // where a segment's first packet was found
	bytes  float64       // bytes per second, as the server sends it
}

// tsVODTracks is what a TS file says about its streams: the PIDs worth
// serving and the tables that announce them.
type tsVODTracks struct {
	pmtPID, pcrPID, videoPID, audioPID uint16
	videoType                          byte
	audioType                          byte
	pat, pmt                           []byte
	firstPTS                           int64
}

// newTSVODPlan reads head, the file's first bytes, and total, how long it is,
// to set up the segments; duration is how long it runs, from the caller when
// it knows, else measured from the file's first and last timestamps.
func newTSVODPlan(ctx, life context.Context, client *http.Client, source string, hdrs map[string]string, head []byte, total int64, duration float64, audioPick int) (*tsVODPlan, error) {
	if total <= 0 {
		return nil, fmt.Errorf("media: MPEG-TS of unknown length")
	}
	tr, err := parseTSVODTracks(head, audioPick)
	if err != nil {
		return nil, err
	}
	p := &tsVODPlan{
		life: life, source: source, headers: hdrs, client: client, total: total,
		pmtPID: tr.pmtPID, pcrPID: tr.pcrPID, videoPID: tr.videoPID, videoType: tr.videoType, audioPID: tr.audioPID,
		pat: tr.pat, pmt: tr.pmt, basePTS: tr.firstPTS,
		duration: duration, starts: make(map[int]int64),
	}
	if p.videoPID == 0 {
		return nil, fmt.Errorf("media: MPEG-TS without a video stream")
	}
	if p.duration <= 0 {
		p.duration = p.tailDuration(ctx)
	}
	if p.duration <= 0 {
		return nil, fmt.Errorf("media: MPEG-TS of unknown duration")
	}
	p.segDur = tsVODMaxSegment
	if p.bytes > 0 {
		p.segDur = math.Max(tsVODMinSegment, math.Min(tsVODMaxSegment, float64(tsVODTargetBytes)/p.bytes))
	}
	p.segs = max(1, int(p.duration/p.segDur))
	VideoDiagf("ts plan: %.0fs in %d segments, video pid %#x, sound pid %#x, audio pick %d", p.duration, p.segs, p.videoPID, p.audioPID, audioPick)
	p.bytes = float64(total) / p.duration
	return p, nil
}

// tsTotal is how long the file is, as the preflight's answer states it.
func tsTotal(resp *http.Response) int64 {
	if total, ok := parseContentRangeTotal(resp.Header.Get("Content-Range")); ok && total > 0 {
		return total
	}
	return resp.ContentLength
}

// tsRetryEvery is how many times a range the server refuses is asked for
// again: this server's redirects to its object store expire before they
// arrive, about half the time, and a fresh request usually gets a live one.
const tsRetryEvery = 5

// rangeAt reads bytes start..end of the file, asking again where the server
// answers with an error that is not about the range itself.
func (p *tsVODPlan) rangeAt(ctx context.Context, start, end int64) ([]byte, error) {
	var err error
	for try := 0; try < tsRetryEvery; try++ {
		var buf []byte
		buf, err = fetchMKVRange(ctx, p.client, p.source, p.headers, nil, start, end)
		if err == nil {
			return buf, nil
		}
		if !tsRefused(err) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(60*(try+1)) * time.Millisecond):
		}
	}
	return nil, err
}

// openRange opens the file from off on, asking again as rangeAt does.
func (p *tsVODPlan) openRange(ctx context.Context, off int64) (*http.Response, error) {
	var err error
	for try := 0; try < tsRetryEvery; try++ {
		req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, p.source, nil)
		if rerr != nil {
			return nil, rerr
		}
		for k, v := range p.headers {
			req.Header.Set(k, v)
		}
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", off))
		resp, rerr := fetch(p.client, req)
		if rerr == nil {
			if resp.StatusCode == http.StatusPartialContent || resp.StatusCode == http.StatusOK {
				return resp, nil
			}
			resp.Body.Close()
			rerr = fmt.Errorf("media: upstream HTTP %d", resp.StatusCode)
		}
		err = rerr
		if !tsRefused(err) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(60*(try+1)) * time.Millisecond):
		}
	}
	return nil, err
}

// tsRefused tells an answer worth asking again for: an expired redirect, a
// gateway's 5xx.
func tsRefused(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	for _, code := range []string{"HTTP 403", "HTTP 429", "HTTP 500", "HTTP 502", "HTTP 503", "HTTP 504"} {
		if strings.Contains(msg, code) {
			return true
		}
	}
	return false
}

// tailDuration measures the file's length from the timestamps at its end.
func (p *tsVODPlan) tailDuration(ctx context.Context) float64 {
	const window = 2 << 20
	start := max(0, p.total-window)
	buf, err := p.rangeAt(ctx, start, p.total)
	if err != nil {
		return 0
	}
	last := int64(-1)
	for off := tsSyncOffset(buf, start); off+tsPacketSize <= len(buf); off += tsPacketSize {
		if pts := tsPacketPTS(buf[off:], p.videoPID); pts >= 0 {
			last = pts
		}
	}
	if last < 0 {
		return 0
	}
	return float64(tsUnwrap(last, p.basePTS)) / 90000
}

// playlist is the media playlist of every segment, all of equal length.
func (p *tsVODPlan) playlist() string {
	var b strings.Builder
	b.Grow(160 + p.segs*32)
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-PLAYLIST-TYPE:VOD\n")
	fmt.Fprintf(&b, "#EXT-X-TARGETDURATION:%d\n", int(math.Ceil(p.segDur)))
	b.WriteString("#EXT-X-MEDIA-SEQUENCE:0\n")
	for i := 0; i < p.segs; i++ {
		dur := p.segDur
		if rest := p.duration - float64(i)*p.segDur; rest < dur {
			dur = rest
		}
		fmt.Fprintf(&b, "#EXTINF:%.3f,\nts/%d.ts\n", dur, i)
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.String()
}

// masterPlaylist is the one variant, which names the media playlist.
func (p *tsVODPlan) masterPlaylist() string {
	return fmt.Sprintf("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-STREAM-INF:BANDWIDTH=%d\nmedia.m3u8\n", int64(p.bytes*8))
}

// serve answers the player's requests: the playlist, then each segment.
func (p *tsVODPlan) serve(ctx context.Context, w http.ResponseWriter, r *http.Request, leaf string) {
	switch {
	case strings.HasPrefix(leaf, "stream"), leaf == "index.m3u8":
		serveBytesWithRange(w, r, "application/vnd.apple.mpegurl", []byte(p.masterPlaylist()))
		return
	case strings.HasSuffix(leaf, ".m3u8"):
		serveBytesWithRange(w, r, "application/vnd.apple.mpegurl", []byte(p.playlist()))
		return
	case strings.HasPrefix(leaf, "ts/") && strings.HasSuffix(leaf, ".ts"):
		idx, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(leaf, "ts/"), ".ts"))
		if err != nil || idx < 0 || idx >= p.segs {
			http.NotFound(w, r)
			return
		}
		data, err := p.segment(ctx, idx)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		serveBytesWithRange(w, r, "video/mp2t", data)
		return
	}
	http.NotFound(w, r)
}

// segment cuts segment idx out of the file: the program tables, then the
// packets of its six seconds, its sound and the clock's own.
func (p *tsVODPlan) segment(ctx context.Context, idx int) ([]byte, error) {
	from := float64(idx) * p.segDur
	to := min(from+p.segDur, p.duration)
	off, err := p.locate(ctx, idx)
	if err != nil {
		return nil, err
	}
	resp, err := p.openRange(ctx, off)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	out := make([]byte, 0, 1<<20)
	out = append(out, p.pat...)
	out = append(out, p.pmt...)
	buf := make([]byte, tsPacketSize*2048)
	var carry []byte
	pos := off
	done := false
	for !done {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, rerr := io.ReadFull(resp.Body, buf)
		if n > 0 {
			data := buf[:n]
			if len(carry) > 0 {
				data = append(carry, data...)
			}
			cut := len(data) - len(data)%tsPacketSize
			carry = append([]byte(nil), data[cut:]...)
			for i := 0; i+tsPacketSize <= cut; i += tsPacketSize {
				at := pos + int64(i)
				pkt := data[i : i+tsPacketSize]
				if pkt[0] != 0x47 {
					continue
				}
				pid := uint16(pkt[1]&0x1f)<<8 | uint16(pkt[2])
				switch pid {
				case p.pmtPID, 0:
					continue // the segment has its own tables
				case p.videoPID, p.audioPID, p.pcrPID:
					out = append(out, pkt...)
				}
				if pid == p.videoPID && pkt[1]&0x40 != 0 {
					if pts := tsPacketPTS(pkt, p.videoPID); pts >= 0 && float64(tsUnwrap(pts, p.basePTS))/90000 >= to {
						done = true
					}
				}
				_ = at
			}
			pos += int64(cut)
		}
		if rerr != nil {
			done = true // EOF or a short read ends the film's last segment
		}
		if len(out) > tsVODMaxSegBytes {
			done = true
		}
	}
	if len(out) <= len(p.pat)+len(p.pmt) {
		return nil, fmt.Errorf("media: MPEG-TS segment %d is empty", idx)
	}
	return out, nil
}

// locate is the byte offset a segment's frames begin at: the last one found,
// else a guess from the file's bitrate, corrected by reading a window there
// and following the error until it is under half a second.
func (p *tsVODPlan) locate(ctx context.Context, idx int) (int64, error) {
	p.mu.Lock()
	off, ok := p.starts[idx]
	p.mu.Unlock()
	if ok {
		return off, nil
	}
	target := float64(idx) * p.segDur
	guess := target * p.bytes
	for try := 0; try < tsVODMaxProbes; try++ {
		if guess < 0 {
			guess = 0
		}
		if guess > float64(p.total-tsPacketSize) {
			guess = float64(max(0, p.total-2*tsVODProbeBytes))
		}
		start := int64(guess)
		buf, err := p.rangeAt(ctx, start, min(p.total, start+tsVODProbeBytes))
		if err != nil {
			return 0, err
		}
		foundAt, sec, ok := p.findTime(buf, start)
		if !ok {
			guess += tsVODProbeBytes / 2
			continue
		}
		// Where this part of the file sits tells the bitrate here better
		// than the file's average does, and the correction wants it.
		local := p.bytes
		if sec > 1 && foundAt > 0 {
			local = float64(foundAt) / sec
		}
		if err := sec - target; err > -0.4 && err < 0.4 {
			p.mu.Lock()
			p.starts[idx] = foundAt
			p.mu.Unlock()
			return foundAt, nil
		}
		guess -= (sec - target) * local
	}
	return 0, fmt.Errorf("media: cannot place MPEG-TS segment %d", idx)
}

// findTime is the timestamp of the first video packet in buf, read at start,
// and where that packet is in the file.
func (p *tsVODPlan) findTime(buf []byte, start int64) (int64, float64, bool) {
	for i := tsSyncOffset(buf, start); i+tsPacketSize <= len(buf); i += tsPacketSize {
		if pts := tsPacketPTS(buf[i:], p.videoPID); pts >= 0 {
			return start + int64(i), float64(tsUnwrap(pts, p.basePTS)) / 90000, true
		}
	}
	return 0, 0, false
}

// keyframe reports whether a PES payload begins a picture a player can start
// at: an IDR for H.264, an IRAP for HEVC, any intra picture for MPEG-2.
func (p *tsVODPlan) keyframe(payload []byte) bool {
	// A payload holds several NALs — the parameter sets before an IDR, say —
	// and any of them makes it one to begin at.
	for _, nal := range splitAnnexBNALUs(payload) {
		if len(nal) == 0 {
			continue
		}
		switch p.videoType {
		case 0x1b:
			if nal[0]&0x1f == 5 {
				return true
			}
		case 0x24:
			if t := (nal[0] >> 1) & 0x3f; t >= 16 && t <= 21 {
				return true
			}
		case 0x01, 0x02:
			return true // MPEG-2 video: every I picture stands alone
		default:
			return true
		}
	}
	return false
}

// parseTSVODTracks reads the first bytes of a TS file for its program table,
// the streams to serve, and the first timestamp; the PMT it builds lists only
// those streams, so the player has no PID to wait for that never comes.
func parseTSVODTracks(head []byte, audioPick int) (tsVODTracks, error) {
	var tr tsVODTracks
	var pmtPID uint16
	for off := tsSyncOffset(head, 0); off+tsPacketSize <= len(head); off += tsPacketSize {
		pkt := head[off : off+tsPacketSize]
		if pkt[0] != 0x47 || pkt[1]&0x40 == 0 {
			continue
		}
		pid := uint16(pkt[1]&0x1f)<<8 | uint16(pkt[2])
		payload, has := tsPayload(pkt)
		if !has {
			continue
		}
		switch {
		case pid == 0 && tr.pat == nil:
			pmt := parsePAT(payload, pkt[1]&0x40 != 0)
			if pmt == 0 {
				continue
			}
			pmtPID = pmt
			tr.pat = append([]byte(nil), pkt...)
			tr.pmtPID = pmtPID
		case pid == pmtPID && pmtPID != 0 && tr.pmt == nil:
			streams, pcrPID, progInfo, ok := parseTSPMT(payload)
			if !ok {
				continue
			}
			tr.pcrPID = pcrPID
			video, audio, audioType, videoType := chooseTSStreams(streams, audioPick)
			if video == 0 {
				continue
			}
			tr.videoPID, tr.audioPID, tr.audioType, tr.videoType = video, audio, audioType, videoType
			tr.pmt = buildTSPMT(pmtPID, pcrPID, progInfo, streams, video, audio)
		}
		if tr.pat != nil && tr.pmt != nil && tr.firstPTS != 0 {
			break
		}
		if tr.firstPTS == 0 && tr.videoPID != 0 && pid == tr.videoPID {
			if pts := tsPacketPTS(pkt, pid); pts > 0 {
				tr.firstPTS = pts
			}
		}
	}
	if tr.pat == nil || tr.pmt == nil {
		return tr, fmt.Errorf("media: MPEG-TS without program tables in its first bytes")
	}
	if tr.firstPTS == 0 {
		// The first video packet may not be in these bytes: take whatever
		// timestamp comes first, and measure the rest from it.
		for off := tsSyncOffset(head, 0); off+tsPacketSize <= len(head); off += tsPacketSize {
			if pts := tsPacketPTS(head[off:], tr.videoPID); pts > 0 {
				tr.firstPTS = pts
				break
			}
		}
	}
	return tr, nil
}

// tsSyncOffset is the first offset in buf a packet begins at, the file's own
// packet grid kept: for a buffer read at start, that is start rounded down to
// the next 188-byte boundary inside it.
func tsSyncOffset(buf []byte, start int64) int {
	skip := int(start % tsPacketSize)
	for i := 0; i < tsPacketSize && skip+i < len(buf); i++ {
		if buf[skip+i] == 0x47 {
			return skip + i
		}
	}
	for i := 0; i+tsPacketSize <= len(buf); i++ {
		if buf[i] == 0x47 && buf[i+tsPacketSize] == 0x47 {
			return i
		}
	}
	return 0
}

// tsPacketPTS is the presentation time of a packet that begins a PES, -1 for
// any other.
func tsPacketPTS(pkt []byte, pid uint16) int64 {
	if len(pkt) < tsPacketSize || pkt[0] != 0x47 || pkt[1]&0x40 == 0 {
		return -1
	}
	if uint16(pkt[1]&0x1f)<<8|uint16(pkt[2]) != pid {
		return -1
	}
	payload, has := tsPayload(pkt)
	if !has {
		return -1
	}
	pts, _, _, ok := parsePES(payload)
	if !ok {
		return -1
	}
	return pts
}

// tsUnwrap is ticks measured from base, past the 33-bit wrap.
func tsUnwrap(ticks, base int64) int64 {
	d := ticks - base
	if d < 0 {
		d += tsWrap
	}
	return d
}

// tsPMTStream is one elementary stream of a PMT.
type tsPMTStream struct {
	typ  byte
	pid  uint16
	desc []byte
}

// parseTSPMT is a PMT's streams, its PCR PID and its program descriptors.
func parseTSPMT(payload []byte) (streams []tsPMTStream, pcrPID uint16, progInfo []byte, ok bool) {
	if len(payload) < 2 {
		return nil, 0, nil, false
	}
	sec := payload[1+int(payload[0]):]
	if len(sec) < 16 || sec[0] != 0x02 {
		return nil, 0, nil, false
	}
	end := min(len(sec), 3+int(binary.BigEndian.Uint16(sec[1:3])&0x0fff)-4)
	if end < 12 {
		return nil, 0, nil, false
	}
	pcrPID = binary.BigEndian.Uint16(sec[8:10]) & 0x1fff
	infoLen := int(binary.BigEndian.Uint16(sec[10:12]) & 0x0fff)
	if off := 12; off+infoLen <= end {
		progInfo = append([]byte(nil), sec[12:12+infoLen]...)
		off += infoLen
		for off+5 <= end {
			typ := sec[off]
			pid := binary.BigEndian.Uint16(sec[off+1:off+3]) & 0x1fff
			elen := int(binary.BigEndian.Uint16(sec[off+3:off+5]) & 0x0fff)
			if off+5+elen > end {
				break
			}
			streams = append(streams, tsPMTStream{typ: typ, pid: pid, desc: append([]byte(nil), sec[off+5:off+5+elen]...)})
			off += 5 + elen
		}
	}
	return streams, pcrPID, progInfo, len(streams) > 0
}

// chooseTSStreams picks the video stream and the sound to serve: the one at
// the ordinal the viewer chose, or the one this player decodes best — AAC or
// AC-3 before DTS, which Windows has no decoder for.
func chooseTSStreams(streams []tsPMTStream, pick int) (video, audio uint16, audioType, videoType byte) {
	var sounds []tsPMTStream
	for _, s := range streams {
		if isVideoStreamType(s.typ) {
			if video == 0 {
				video, videoType = s.pid, s.typ
			}
			continue
		}
		sounds = append(sounds, s)
	}
	if pick >= 0 && pick < len(sounds) {
		return video, sounds[pick].pid, sounds[pick].typ, videoType
	}
	rank := func(typ byte) int {
		switch typ {
		case 0x0f, 0x11: // AAC
			return 0
		case 0x81: // AC-3
			return 1
		case 0x87: // E-AC-3
			return 2
		case 0x03, 0x04: // MPEG audio
			return 3
		case 0x82, 0x85, 0x86: // DTS, DTS-HD, DTS-HD MA
			return 5
		case 0x83, 0x84: // TrueHD
			return 6
		}
		return 9
	}
	best := 99
	for _, s := range sounds {
		if r := rank(s.typ); r < best {
			best, audio, audioType = r, s.pid, s.typ
		}
	}
	return video, audio, audioType, videoType
}

// buildTSPMT is a PMT packet announcing just the video and the sound served.
func buildTSPMT(pmtPID, pcrPID uint16, progInfo []byte, all []tsPMTStream, video, audio uint16) []byte {
	body := make([]byte, 0, 64)
	for _, s := range all {
		if s.pid != video && (audio == 0 || s.pid != audio) {
			continue
		}
		body = append(body, s.typ)
		body = append(body, byte(s.pid>>8)&0x1f, byte(s.pid))
		body = append(body, byte(len(s.desc)>>8)&0x0f, byte(len(s.desc)))
		body = append(body, s.desc...)
	}
	sec := make([]byte, 0, 16+len(body)+4)
	sec = append(sec, 0x02)
	length := 9 + len(progInfo) + len(body) + 4
	sec = append(sec, 0xb0|byte(length>>8)&0x0f, byte(length))
	sec = append(sec, 0x00, 0x01) // program_number
	sec = append(sec, 0xc1)       // version 0, current
	sec = append(sec, 0x00, 0x00)
	sec = append(sec, byte(pcrPID>>8)&0x1f, byte(pcrPID))
	sec = append(sec, byte(len(progInfo)>>8)&0x0f, byte(len(progInfo)))
	sec = append(sec, progInfo...)
	sec = append(sec, body...)
	crc := mpegTSCRC32(sec)
	sec = append(sec, byte(crc>>24), byte(crc>>16), byte(crc>>8), byte(crc))

	pkt := make([]byte, tsPacketSize)
	for i := range pkt {
		pkt[i] = 0xff
	}
	pkt[0] = 0x47
	pkt[1] = 0x40 | byte(pmtPID>>8)&0x1f
	pkt[2] = byte(pmtPID)
	pkt[3] = 0x10 // payload only
	pkt[4] = 0x00 // pointer field
	copy(pkt[5:], sec)
	return pkt
}
