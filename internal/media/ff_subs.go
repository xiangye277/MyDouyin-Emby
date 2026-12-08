package media

// A file's own subtitles, read by ffmpeg into the text form every cue list
// takes. Pictures of words — PGS, VobSub — come back as an error: this player
// burns those in instead.

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// ffSubtitleCues reads the track at ordinal, counted among the file's
// subtitle tracks, as cues.
func ffSubtitleCues(ctx context.Context, src string, hdr map[string]string, info *ffInfo, ordinal int) ([]EmbeddedCue, error) {
	if ordinal < 0 || ordinal >= len(info.Subs) {
		return nil, nil
	}
	t := ffLocate()
	if t == nil {
		return nil, fmt.Errorf("media: no ffmpeg on this machine")
	}
	args := []string{"-v", "error", "-nostdin"}
	args = append(args, ffInputArgs(src, hdr)...)
	args = append(args, "-map", fmt.Sprintf("0:s:%d", ordinal), "-f", "srt", "pipe:1")
	cmd := exec.CommandContext(ctx, t.exe("ffmpeg"), args...)
	hideWindow(cmd)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("media: ffmpeg subtitles: %s", firstLine(errb.String()))
	}
	return parseSRT(out.String()), nil
}

// parseSRT reads SubRip into cues: a line of times, then the words until a
// blank one.
func parseSRT(text string) []EmbeddedCue {
	var cues []EmbeddedCue
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var start, end time.Duration
	var on bool
	var words []string
	flush := func() {
		if on && len(words) > 0 {
			cues = append(cues, EmbeddedCue{Start: start, End: end, Text: strings.Join(words, "\n")})
		}
		words, on = nil, false
	}
	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		if strings.Contains(line, "-->") {
			flush()
			if s, e, ok := srtTimes(line); ok {
				start, end, on = s, e, true
			}
			continue
		}
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if on {
			words = append(words, strings.TrimSpace(stripSubtitleMarkup(line)))
		}
	}
	flush()
	return cues
}

// stripSubtitleMarkup removes what a cue says about how it looks: the ASS
// overrides a file may still carry, and the tags SubRip writes -- <i>, <b>,
// <font color=...>. The words are what the window draws.
func stripSubtitleMarkup(line string) string {
	line = stripASSOverrides(line)
	if !strings.ContainsAny(line, "<>") {
		return line
	}
	var b strings.Builder
	depth := 0
	for _, r := range line {
		switch r {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// srtTimes reads a cue's two times, "0:00:01,000 --> 0:00:03,000".
func srtTimes(line string) (time.Duration, time.Duration, bool) {
	left, right, ok := strings.Cut(line, "-->")
	if !ok {
		return 0, 0, false
	}
	start, ok1 := srtTime(left)
	end, ok2 := srtTime(right)
	if !ok1 || !ok2 {
		return 0, 0, false
	}
	return start, end, true
}

func srtTime(s string) (time.Duration, bool) {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, " "); i > 0 {
		s = s[:i]
	}
	s = strings.Replace(s, ",", ".", 1)
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	sec, err3 := strconv.ParseFloat(parts[2], 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, false
	}
	return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute +
		time.Duration(sec*float64(time.Second)), true
}
