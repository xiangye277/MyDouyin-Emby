package app

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"douyin/internal/emby"
)

// embyCandidate is one way the server offers an item: a file, what it holds,
// and — once probed — how long a round trip to it took. A server that has the
// same film on eight lines answers PlaybackInfo with eight sources that look
// almost identical, and the one at index 0 is whichever it listed first.
type embyCandidate struct {
	src     emby.MediaSource
	width   int
	height  int
	bitrate int
	// hdr is the transfer the picture says it has: HDR10, HLG, DV, SDR.
	hdr string
	// demux is whether this player can read the container itself, which is
	// what decides between the file's own bytes and the server's repackage.
	demux bool
	// textSub is whether the source holds a subtitle track of words, which is
	// the only kind this player can show without the server's encoder.
	textSub bool
	// rtt is a round trip to the source, -1 until probed.
	rtt time.Duration
	// down is whether the probe failed: the line is not serving.
	down bool
}

// method is what the server would call this delivery.
func (c embyCandidate) method() string {
	switch {
	case c.demux && (c.src.SupportsDirectPlay || c.src.SupportsDirectStream):
		return emby.PlayDirectPlay
	case c.src.DirectStreamURL != "":
		return emby.PlayDirectStream
	}
	return emby.PlayTranscode
}

// label is how the source panel names it: its resolution, transfer, bitrate
// and size, which is what tells two lines of the same film apart.
func (c embyCandidate) label() string {
	var parts []string
	if c.height > 0 {
		parts = append(parts, embyResolution(c.width, c.height))
	}
	if c.hdr != "" && c.hdr != "SDR" {
		parts = append(parts, c.hdr)
	}
	if c.bitrate > 0 {
		parts = append(parts, embyMbps(c.bitrate))
	}
	if c.src.Size > 0 {
		parts = append(parts, embySize(c.src.Size))
	}
	return strings.Join(parts, " · ")
}

// embyVideoOf is src's video stream, the zero one when it names none.
func embyVideoOf(src emby.MediaSource) emby.MediaStream {
	for _, s := range src.MediaStreams {
		if s.Type == "Video" {
			return s
		}
	}
	return emby.MediaStream{}
}

// embyHDR is the transfer a video track carries, in the player's words. The
// server's own word comes first; a colour transfer it leaves out is read from
// the primaries, which a 10-bit BT.2020 track almost always has.
func embyHDR(v emby.MediaStream) string {
	r := strings.ToLower(strings.TrimSpace(v.VideoRange + " " + v.VideoRangeType))
	switch {
	case strings.Contains(r, "dovi"), strings.Contains(r, "dolbyvision"), strings.Contains(r, "dv"):
		return "DV"
	case strings.Contains(r, "hdr10"), strings.Contains(r, "hdr"):
		return "HDR10"
	case strings.Contains(r, "hlg"):
		return "HLG"
	case strings.Contains(r, "sdr"):
		return "SDR"
	}
	t := strings.ToLower(v.ColorTransfer)
	switch t {
	case "smpte2084", "pq":
		return "HDR10"
	case "arib-std-b67", "hlg":
		return "HLG"
	}
	if strings.EqualFold(v.ColorPrimaries, "bt2020") && v.BitDepth > 8 {
		return "HDR10"
	}
	return "SDR"
}

// embyCanDemux reports whether the loopback proxy has a path for a container:
// an MKV is remuxed to fMP4, an MP4 is served as it is, a bare MPEG-TS becomes
// a virtual HLS, and anything else is left to the server.
func embyCanDemux(container string) bool {
	switch strings.ToLower(strings.TrimSpace(container)) {
	case "mkv", "matroska", "mp4", "m4v", "mov", "ts", "mpegts", "m2ts", "mts":
		return true
	}
	return false
}

// embyCandidates is every source the server offered, ranked: the ones this
// player can read itself first, then the highest bitrate, then the transfer
// this screen can actually show, then the quickest line.
func embyCandidates(info emby.PlaybackInfo) []embyCandidate {
	out := make([]embyCandidate, 0, len(info.Sources))
	for _, src := range info.Sources {
		v := embyVideoOf(src)
		c := embyCandidate{src: src, width: v.Width, height: v.Height, bitrate: src.Bitrate, rtt: -1,
			hdr: embyHDR(v), demux: embyCanDemux(src.Container), textSub: embyHasTextSub(src)}
		if c.bitrate <= 0 {
			c.bitrate = v.BitRate
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool { return embyBetter(out[i], out[j]) })
	return out
}

// embyBetter reports whether a is the source to play before b, which is what
// the picture ends up looking like. Bytes this player can read itself come
// first, then a transfer it can show: the engine hands out eight bits, so an
// HDR film arrives darker than the SDR master of the same film, and the SDR
// source is the better picture until the pipeline carries ten. Then the
// taller picture, the higher bitrate, and the quicker line.
//
// The SDR preference is the one that changes when HDR output lands: drop that
// comparison and the rest of the order stands.
func embyBetter(a, b embyCandidate) bool {
	if a.demux != b.demux {
		return a.demux
	}
	if a.down != b.down {
		return !a.down
	}
	// Subtitles are what the viewer asked for by picking this app over the
	// server's own page: a source that carries a text track comes first.
	if a.textSub != b.textSub {
		return a.textSub
	}
	if (a.hdr == "SDR") != (b.hdr == "SDR") {
		return a.hdr == "SDR"
	}
	if a.height != b.height {
		return a.height > b.height
	}
	if a.bitrate != b.bitrate {
		return a.bitrate > b.bitrate
	}
	if a.rtt >= 0 && b.rtt >= 0 && a.rtt != b.rtt {
		return a.rtt < b.rtt
	}
	if a.rtt >= 0 != (b.rtt >= 0) {
		return a.rtt >= 0 // a probed line over an unprobed one
	}
	return a.src.ID < b.src.ID
}

// embyProbeLines measures a round trip to each candidate, in parallel, and
// keeps the best of three: one probe can land on a stale signed redirect and
// say 403 about a line that is perfectly good.
func embyProbeLines(ctx context.Context, svc *emby.Client, itemID string, cands []embyCandidate) {
	type result struct {
		i   int
		rtt time.Duration
		err error
	}
	done := make(chan result, len(cands))
	for i := range cands {
		i := i
		go func() {
			best := time.Duration(-1)
			var err error
			for try := 0; try < 3; try++ {
				start := time.Now()
				err = svc.Probe(ctx, itemID, cands[i].src)
				if err == nil {
					if d := time.Since(start); best < 0 || d < best {
						best = d
					}
					break
				}
			}
			done <- result{i: i, rtt: best, err: err}
		}()
	}
	for range cands {
		r := <-done
		if r.rtt >= 0 {
			cands[r.i].rtt = r.rtt
			cands[r.i].down = false
		} else {
			cands[r.i].down = r.err != nil
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return embyBetter(cands[i], cands[j]) })
}

// embyGroups is the candidates gathered by what they hold rather than by which
// line they come in on: eight lines of one 80 GB film are one choice with
// eight lines, and a 25 GB version is another choice.
func embyGroups(cands []embyCandidate) [][]int {
	index := map[string]int{}
	var groups [][]int
	for i, c := range cands {
		key := embyGroupKey(c)
		if at, ok := index[key]; ok {
			groups[at] = append(groups[at], i)
			continue
		}
		index[key] = len(groups)
		groups = append(groups, []int{i})
	}
	return groups
}

// embyGroupKey is what two sources must share to be the same choice: the same
// bitrate, length and height.
func embyGroupKey(c embyCandidate) string {
	return embyMbps(c.bitrate) + "|" + c.hdr + "|" + embyResolution(c.width, c.height) +
		"|" + time.Duration(c.src.RunTimeTicks*100).Round(time.Second).String()
}

// embyHasTextSub reports whether src carries a subtitle track of words, which
// is one this player can draw itself.
func embyHasTextSub(src emby.MediaSource) bool {
	for _, st := range src.MediaStreams {
		if st.Type == "Subtitle" && emby.SubtitleKindOfStream(st) == emby.SubtitleText {
			return true
		}
	}
	return false
}

// embyResolution is a picture's size in the player's words.
func embyResolution(w, h int) string {
	switch {
	case h >= 2000:
		return "4K"
	case h >= 1000:
		return "1080p"
	case h >= 700:
		return "720p"
	case h > 0:
		return "SD"
	}
	return ""
}

// embyMbps is a bitrate as a person reads it.
func embyMbps(bps int) string {
	if bps <= 0 {
		return ""
	}
	return strconv.FormatFloat(float64(bps)/1e6, 'f', 1, 64) + " Mbps"
}

// embySize is a file's size as a person reads it.
func embySize(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return strconv.FormatFloat(float64(bytes)/(1<<30), 'f', 1, 64) + " GB"
	case bytes >= 1<<20:
		return strconv.FormatFloat(float64(bytes)/(1<<20), 'f', 0, 64) + " MB"
	}
	return ""
}
