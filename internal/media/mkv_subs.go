package media

import (
	"encoding/binary"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// EmbeddedCue is one line of a subtitle track that lives inside the film's own
// container, with the times it shows between.
type EmbeddedCue struct {
	Start time.Duration
	End   time.Duration
	Text  string
	// track is which of the file's tracks the line came from.
	track uint64
}

// Subtitle formats a Matroska file keeps as words. Anything else a file calls a
// subtitle is pictures of words — PGS, VobSub — which no decoder here turns
// back into text.
const (
	mkvSubUTF8   = "S_TEXT/UTF8"
	mkvSubASCII  = "S_TEXT/ASCII"
	mkvSubASS    = "S_TEXT/ASS"
	mkvSubSSA    = "S_TEXT/SSA"
	mkvSubWebVTT = "S_TEXT/WEBVTT"
)

// mkvSubtitleWords reports whether codecID holds words this package reads.
func mkvSubtitleWords(codecID string) bool {
	switch strings.ToUpper(strings.TrimSpace(codecID)) {
	case mkvSubUTF8, mkvSubASCII, mkvSubASS, mkvSubSSA, mkvSubWebVTT:
		return true
	}
	return false
}

// mkvSubtitles reads one of a film's subtitle tracks out of the clusters the
// proxy fetches anyway, as playback goes: a server that will not hand out a
// track of its own (many do not) still leaves the words in the file the player
// is already reading.
type mkvSubtitles struct {
	// tracks are the file's subtitle tracks, in the order the file lists them,
	// which is the order the media server numbers them in.
	tracks []mkvTrack

	mu   sync.Mutex
	cues map[uint64][]EmbeddedCue // by track number
	seen map[string]bool
	// out is the last snapshot handed out, by track, and at is how many cues
	// that track had when it was built: a player asks four times a second and
	// sorting every time would be work for nothing.
	out map[uint64][]EmbeddedCue
	at  map[uint64]int
}

// newMKVSubtitles reads every subtitle track of tracks that holds words: they
// are a few kilobytes of the film, and taking them all means the viewer can
// change tracks without the stream starting over.
func newMKVSubtitles(tracks []mkvTrack, _ int) *mkvSubtitles {
	var subs []mkvTrack
	for _, t := range tracks {
		if t.trackType == mkvTrackTypeSubtitle {
			subs = append(subs, t)
		}
	}
	if len(subs) == 0 {
		return nil
	}
	readable := false
	for _, t := range subs {
		if mkvSubtitleWords(t.codecID) {
			readable = true
			break
		}
	}
	if !readable {
		return nil
	}
	return &mkvSubtitles{tracks: subs, cues: map[uint64][]EmbeddedCue{}, seen: map[string]bool{}}
}

// trackAt is the subtitle track at ordinal, which is how the media server
// numbers them; -1 for the first that holds words when ordinal names none.
func (s *mkvSubtitles) trackAt(ordinal int) (mkvTrack, bool) {
	if s == nil {
		return mkvTrack{}, false
	}
	if ordinal >= 0 && ordinal < len(s.tracks) {
		if t := s.tracks[ordinal]; mkvSubtitleWords(t.codecID) {
			return t, true
		}
		return mkvTrack{}, false
	}
	for _, t := range s.tracks {
		if mkvSubtitleWords(t.codecID) {
			return t, true
		}
	}
	return mkvTrack{}, false
}

// read takes the cues out of the clusters in data, whose timestamps count in
// units of the file's scale starting at zero.
func (s *mkvSubtitles) read(data []byte, timestampScale uint64) {
	if s == nil {
		return
	}
	codec := map[uint64]string{}
	for _, t := range s.tracks {
		if mkvSubtitleWords(t.codecID) {
			codec[t.number] = t.codecID
		}
	}
	if len(codec) == 0 {
		return
	}
	var got []EmbeddedCue
	walkMKVBlocks(data, func(blk []byte, clusterTime uint64, _, _ bool) {
		track, n, _, ok := readEBMLVINT(blk)
		if !ok || len(blk) < n+3 {
			return
		}
		kind, wanted := codec[track]
		if !wanted {
			return
		}
		relTime := int16(binary.BigEndian.Uint16(blk[n : n+2]))
		frames := splitMKVLacedFrames(blk[n+3:], (blk[n+2]>>1)&0x03)
		if len(frames) == 0 {
			return
		}
		text := mkvSubtitleText(frames[0], kind)
		if text == "" {
			return
		}
		ns := (int64(clusterTime) + int64(relTime)) * int64(timestampScale)
		if ns < 0 {
			return
		}
		got = append(got, EmbeddedCue{Start: time.Duration(ns), Text: text, track: track})
	})
	if len(got) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	if s.cues == nil {
		s.cues = map[uint64][]EmbeddedCue{}
	}
	for _, c := range got {
		// The same cluster can be fetched again — after a seek, or when the
		// player asks for a segment twice — and its cues must not double.
		key := strconv.FormatUint(c.track, 10) + "\x00" + c.Start.String() + "\x00" + c.Text
		if s.seen[key] {
			continue
		}
		s.seen[key] = true
		s.cues[c.track] = append(s.cues[c.track], c)
	}
}

// snapshot is every cue read so far, in order, each running until the next one
// begins: a subtitle track carries starts alone, so a line stays up as long as
// nothing replaces it.
func (s *mkvSubtitles) snapshotAt(ordinal int) []EmbeddedCue {
	if s == nil {
		return nil
	}
	track, ok := s.trackAt(ordinal)
	if !ok {
		return nil
	}
	s.mu.Lock()
	raw := s.cues[track.number]
	if s.out == nil {
		s.out, s.at = map[uint64][]EmbeddedCue{}, map[uint64]int{}
	}
	if cached, ok := s.out[track.number]; ok && s.at[track.number] == len(raw) {
		s.mu.Unlock()
		return cached
	}
	out := append([]EmbeddedCue(nil), raw...)
	s.mu.Unlock()
	if len(out) == 0 {
		return nil
	}
	sortEmbeddedCues(out)
	const (
		longest   = 8 * time.Second
		shortest  = 1500 * time.Millisecond
		fromEnd   = 5 * time.Second
	)
	for i := range out {
		end := out[i].Start + longest
		if i+1 < len(out) && out[i+1].Start < end {
			end = out[i+1].Start
		}
		if end-out[i].Start < shortest {
			end = out[i].Start + shortest
		}
		out[i].End = end
	}
	_ = fromEnd
	s.mu.Lock()
	if s.out == nil {
		s.out, s.at = map[uint64][]EmbeddedCue{}, map[uint64]int{}
	}
	s.out[track.number], s.at[track.number] = out, len(raw)
	s.mu.Unlock()
	return out
}

// sortEmbeddedCues orders cues by when they start, keeping their order when two
// start together.
func sortEmbeddedCues(cues []EmbeddedCue) {
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].Start < cues[j].Start })
}

// mkvSubtitleText is one subtitle frame's words, in the form the overlay draws:
// no ass override tags, no format line, real newlines.
func mkvSubtitleText(frame []byte, codecID string) string {
	if len(frame) == 0 {
		return ""
	}
	text := string(frame)
	text = strings.TrimRight(text, "\x00")
	switch strings.ToUpper(strings.TrimSpace(codecID)) {
	case mkvSubASS, mkvSubSSA:
		// ReadOrder,Layer,Style,Name,MarginL,MarginR,MarginV,Effect,Text
		fields := 0
		start := 0
		for i := 0; i < len(text) && fields < 8; i++ {
			if text[i] == ',' {
				fields++
				start = i + 1
			}
		}
		if fields < 8 {
			return ""
		}
		text = text[start:]
	}
	text = stripASSOverrides(text)
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.ReplaceAll(text, `\N`, "\n")
	text = strings.ReplaceAll(text, `\n`, "\n")
	text = strings.ReplaceAll(text, `\h`, " ")
	text = strings.TrimSpace(text)
	return text
}

// stripASSOverrides drops the {\...} groups an ASS line may hold.
func stripASSOverrides(text string) string {
	if !strings.Contains(text, "{") {
		return text
	}
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] != '{' {
			b.WriteByte(text[i])
			continue
		}
		j := strings.IndexByte(text[i:], '}')
		if j < 0 {
			break
		}
		i += j
	}
	return b.String()
}
