package media

// FFmpeg is the decoder this player opens on-demand video with: it reads the
// containers Media Foundation will not (Matroska with subtitle and attachment
// tracks, MPEG-TS without an index, Dolby Vision) and it does so without the
// HEVC extension the Store asks for. Media Foundation still plays live
// streams, where its lower latency wins.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ffTools is a folder holding ffmpeg and ffprobe.
type ffTools struct {
	dir string
}

var (
	ffOnce  sync.Once
	ffFound *ffTools
)

// FFmpegPath reports where ffmpeg was found, "" when the machine has none.
func FFmpegPath() string {
	t := ffLocate()
	if t == nil {
		return ""
	}
	return t.exe("ffmpeg")
}

// ffLocate finds the pair once: beside the program, in its ffmpeg folder, in
// the folder installs go to, on the PATH, or wherever the settings point.
func ffLocate() *ffTools {
	ffOnce.Do(func() {
		var dirs []string
		if v := os.Getenv("MYEMBY_FFMPEG"); v != "" {
			if fi, err := os.Stat(v); err == nil && !fi.IsDir() {
				ffFound = &ffTools{dir: filepath.Dir(v)}
				return
			}
			dirs = append(dirs, v)
		}
		if exe, err := os.Executable(); err == nil {
			base := filepath.Dir(exe)
			dirs = append(dirs, filepath.Join(base, "ffmpeg"), base)
		}
		if dir := ffInstallDir(); dir != "" {
			dirs = append(dirs, dir)
		}
		if p, err := exec.LookPath("ffmpeg"); err == nil {
			dirs = append(dirs, filepath.Dir(p))
		}
		for _, d := range dirs {
			if d == "" {
				continue
			}
			t := &ffTools{dir: d}
			if t.ready() {
				ffFound = t
				return
			}
		}
	})
	return ffFound
}

// ffInstallDir is where a download of the pair goes, "" when the system names
// no place for program data.
func ffInstallDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return ""
	}
	return filepath.Join(base, "MyEmby", "ffmpeg")
}

func (t *ffTools) exe(name string) string {
	if t == nil {
		return ""
	}
	p := filepath.Join(t.dir, name+".exe")
	if fi, err := os.Stat(p); err == nil && fi.Size() > 0 {
		return p
	}
	p = filepath.Join(t.dir, name)
	if fi, err := os.Stat(p); err == nil && fi.Size() > 0 {
		return p
	}
	return ""
}

func (t *ffTools) ready() bool { return t.exe("ffmpeg") != "" && t.exe("ffprobe") != "" }

// SetFFmpegDir points the decoder at a folder, for a settings page that names
// where the tools live; "" searches again.
func SetFFmpegDir(dir string) {
	ffOnce = sync.Once{}
	ffFound = nil
	if dir == "" {
		return
	}
	if fi, err := os.Stat(dir); err == nil && !fi.IsDir() {
		dir = filepath.Dir(dir)
	}
	if t := (&ffTools{dir: dir}); t.ready() {
		ffOnce.Do(func() { ffFound = t })
	}
}

// FFmpegVersion is the first line of the tools' own report, "" when they are
// not installed.
func FFmpegVersion(ctx context.Context) string {
	t := ffLocate()
	if t == nil {
		return ""
	}
	cmd := exec.CommandContext(ctx, t.exe("ffmpeg"), "-version")
	hideWindow(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return ""
	}
	return strings.TrimSpace(firstLine(out.String()))
}

// ffAvailable reports whether on-demand video can open at all.
func ffAvailable() bool { return ffLocate() != nil }

// ffInfo is what ffprobe says about a file: the length, the picture, and the
// tracks a viewer may pick.
type ffInfo struct {
	Duration time.Duration
	Format   string
	Bitrate  int
	Width    int
	Height   int
	FPS      float64
	Video    ffTrack
	Audio    []ffTrack
	Subs     []ffTrack
	// Primaries, Transfer, Matrix and Range are the picture's colour, as
	// ffprobe names them: "bt2020", "smpte2084", "bt2020nc", "tv". Empty when
	// the file does not say.
	Primaries string
	Transfer  string
	Matrix    string
	Range     string
	PixFmt    string
	// HDR is true when the picture carries more than 8 bits of light:
	// a PQ or HLG transfer, or a 10-bit format the transfer does not name.
	HDR bool
}

// ffTrack is one stream of a file.
type ffTrack struct {
	Index      int
	Codec      string
	Profile    string
	Lang       string
	Title      string
	Channels   int
	Layout     string
	SampleRate int
	Width      int
	Height     int
	Bitrate    int
	PixelFmt   string
	Default    bool
	Forced     bool
	// Attached names the file an attachment-style subtitle came in, empty for
	// a track the container carries.
	Attachment string
}

type ffProbeJSON struct {
	Streams []struct {
		Index          int               `json:"index"`
		CodecName      string            `json:"codec_name"`
		CodecType      string            `json:"codec_type"`
		Profile        string            `json:"profile"`
		Width          int               `json:"width"`
		Height         int               `json:"height"`
		PixFmt         string            `json:"pix_fmt"`
		AvgFrameRate   string            `json:"avg_frame_rate"`
		RFrameRate     string            `json:"r_frame_rate"`
		Channels       int               `json:"channels"`
		ChannelLayout  string            `json:"channel_layout"`
		SampleRate     string            `json:"sample_rate"`
		BitRate        string            `json:"bit_rate"`
		ColorPrimaries string            `json:"color_primaries"`
		ColorTransfer  string            `json:"color_transfer"`
		ColorSpace     string            `json:"color_space"`
		ColorRange     string            `json:"color_range"`
		Tags           map[string]string `json:"tags"`
		Disposition    struct {
			Default     int `json:"default"`
			Forced      int `json:"forced"`
			AttachedPic int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`
	Format struct {
		FormatName string `json:"format_name"`
		Duration   string `json:"duration"`
		BitRate    string `json:"bit_rate"`
	} `json:"format"`
}

// ffProbe reads a file's length, picture and tracks. It takes one call of
// ffprobe, which reads the headers alone.
func ffProbe(ctx context.Context, src string, hdr map[string]string) (*ffInfo, error) {
	t := ffLocate()
	if t == nil {
		return nil, errors.New("media: no ffmpeg on this machine")
	}
	args := []string{"-v", "error", "-print_format", "json", "-show_format", "-show_streams"}
	args = append(args, ffInputArgs(src, hdr)...)
	cmd := exec.CommandContext(ctx, t.exe("ffprobe"), args...)
	hideWindow(cmd)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("media: ffprobe: %s", firstLine(msg))
	}
	var j ffProbeJSON
	if err := json.Unmarshal(out.Bytes(), &j); err != nil {
		return nil, fmt.Errorf("media: ffprobe: %w", err)
	}
	return ffFromProbe(&j), nil
}

func ffFromProbe(j *ffProbeJSON) *ffInfo {
	info := &ffInfo{Format: j.Format.FormatName}
	if d, err := strconv.ParseFloat(j.Format.Duration, 64); err == nil && d > 0 {
		info.Duration = time.Duration(d * float64(time.Second))
	}
	if br, err := strconv.Atoi(j.Format.BitRate); err == nil {
		info.Bitrate = br
	}
	for _, s := range j.Streams {
		tr := ffTrack{
			Index: s.Index, Codec: s.CodecName, Profile: s.Profile,
			Width: s.Width, Height: s.Height, PixelFmt: s.PixFmt,
			Channels: s.Channels, Layout: s.ChannelLayout,
			Default: s.Disposition.Default == 1, Forced: s.Disposition.Forced == 1,
		}
		if tr.Lang = s.Tags["language"]; tr.Lang == "und" {
			tr.Lang = ""
		}
		tr.Title = s.Tags["title"]
		tr.SampleRate, _ = strconv.Atoi(s.SampleRate)
		tr.Bitrate, _ = strconv.Atoi(s.BitRate)
		switch s.CodecType {
		case "video":
			if s.Disposition.AttachedPic == 1 {
				continue
			}
			if info.Video.Codec == "" {
				info.Video = tr
				info.Width, info.Height, info.PixFmt = tr.Width, tr.Height, tr.PixelFmt
				info.FPS = ffRate(s.AvgFrameRate)
				if info.FPS <= 0 {
					info.FPS = ffRate(s.RFrameRate)
				}
				info.Primaries, info.Transfer = s.ColorPrimaries, s.ColorTransfer
				info.Matrix, info.Range = s.ColorSpace, s.ColorRange
			}
		case "audio":
			info.Audio = append(info.Audio, tr)
		case "subtitle":
			info.Subs = append(info.Subs, tr)
		}
	}
	if info.FPS <= 0 {
		info.FPS = 25
	}
	info.HDR = ffIsHDR(info.Transfer, info.PixFmt)
	if info.Video.Codec == "" {
		return info
	}
	return info
}

// ffIsHDR tells whether a picture carries high dynamic range: a PQ or HLG
// transfer, or 10 bits of a format that names none.
func ffIsHDR(transfer, pixFmt string) bool {
	switch strings.ToLower(transfer) {
	case "smpte2084", "arib-std-b67":
		return true
	}
	p := strings.ToLower(pixFmt)
	if strings.HasSuffix(p, "10le") || strings.HasSuffix(p, "10be") ||
		strings.HasSuffix(p, "12le") || strings.HasSuffix(p, "12be") ||
		p == "yuv420p10" || p == "p010le" || p == "p010be" {
		return strings.ToLower(transfer) != "bt709"
	}
	return false
}

func ffRate(s string) float64 {
	if s == "" || s == "0/0" {
		return 0
	}
	num, den, ok := strings.Cut(s, "/")
	if !ok {
		v, _ := strconv.ParseFloat(s, 64)
		return v
	}
	n, err1 := strconv.ParseFloat(num, 64)
	d, err2 := strconv.ParseFloat(den, 64)
	if err1 != nil || err2 != nil || d == 0 {
		return 0
	}
	return n / d
}

// ffInputArgs is how the tools are told where the file is: a local path, or an
// address with the headers the server asks for.
func ffInputArgs(src string, hdr map[string]string) []string {
	u, err := url.Parse(src)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return []string{"-i", src}
	}
	args := []string{"-reconnect", "1", "-reconnect_streamed", "1", "-reconnect_delay_max", "5"}
	if len(hdr) > 0 {
		var b strings.Builder
		keys := make([]string, 0, len(hdr))
		for k := range hdr {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if strings.EqualFold(k, "user-agent") {
				continue
			}
			fmt.Fprintf(&b, "%s: %s\r\n", k, hdr[k])
		}
		if b.Len() > 0 {
			args = append(args, "-headers", b.String())
		}
	}
	if ua, ok := ffHeader(hdr, "User-Agent"); ok {
		args = append(args, "-user_agent", ua)
	}
	return append(args, "-i", src)
}

func ffHeader(hdr map[string]string, want string) (string, bool) {
	for k, v := range hdr {
		if strings.EqualFold(k, want) {
			return v, true
		}
	}
	return "", false
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return s
}

// ffDrain reads a child's stderr into the log, so a decoder that dies says why.
func ffDrain(r io.Reader, what string) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 4096), 1<<16)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || ffNoise(line) {
			continue
		}
		log.Printf("%s: %s", what, line)
	}
}

// ffNoise is what a decoder says when this player stops it: the pipe it was
// writing broke, which is the point.
func ffNoise(line string) bool {
	for _, s := range []string{
		"Broken pipe", "Last message repeated", "Conversion failed",
		"Error submitting a packet", "Error muxing a packet", "Task finished with error",
		"Terminating thread with error", "Invalid argument",
	} {
		if strings.Contains(line, s) {
			return true
		}
	}
	return false
}

// ffWaitTimeout kills a child that outlives ctx and reaps it.
func ffWaitTimeout(cmd *exec.Cmd) {
	go func() {
		cmd.Wait()
	}()
}

// ffStill decodes one picture at at, scaled to width, for a thumbnail or the
// frame the player shows before it plays.
func ffStill(ctx context.Context, src string, at time.Duration, width int, hdr map[string]string, hw bool) (*bytes.Buffer, int, int, error) {
	t := ffLocate()
	if t == nil {
		return nil, 0, 0, errors.New("media: no ffmpeg on this machine")
	}
	info, err := ffProbe(ctx, src, hdr)
	if err != nil {
		return nil, 0, 0, err
	}
	w, h := ffScale(info, width)
	if w == 0 {
		return nil, 0, 0, errors.New("media: the file has no picture")
	}
	vf := ffFrameFilter(info, w, h)
	args := []string{"-v", "error"}
	if hw {
		args = append(args, "-hwaccel", "d3d11va")
	}
	if at > 0 {
		args = append(args, "-ss", ffSeconds(at))
	}
	args = append(args, ffInputArgs(src, hdr)...)
	args = append(args, "-map", fmt.Sprintf("0:%d", info.Video.Index), "-an", "-sn", "-dn",
		"-vf", vf, "-frames:v", "1", "-f", "image2pipe", "-vcodec", "png", "-")
	cmd := exec.CommandContext(ctx, t.exe("ffmpeg"), args...)
	hideWindow(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, 0, 0, fmt.Errorf("media: ffmpeg still: %w", err)
	}
	if out.Len() == 0 {
		return nil, 0, 0, errors.New("media: ffmpeg still: no picture")
	}
	return &out, info.Width, info.Height, nil
}

// ffSeconds renders a duration as the seconds ffmpeg takes.
func ffSeconds(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', 3, 64)
}

// ffFrameFilter is the chain that turns a file's picture into the RGBA the
// window draws, at the size it draws it: an HDR picture is tone mapped into
// bt709, everything else is converted as it is.
func ffFrameFilter(info *ffInfo, w, h int) string {
	var parts []string
	if info != nil && info.HDR {
		p := ffColorName(info.Primaries, "bt2020")
		tr := ffColorName(info.Transfer, "smpte2084")
		m := ffColorName(info.Matrix, "bt2020nc")
		r := ffColorName(info.Range, "tv")
		parts = append(parts,
			fmt.Sprintf("setparams=color_primaries=%s:color_trc=%s:colorspace=%s:range=%s", p, tr, m, r),
			"zscale=t=linear:npl=100:m="+m+":p="+p,
			"format=gbrpf32le",
			"zscale=p=bt709:m=bt709",
			"tonemap=tonemap=hable:desat=0",
			"zscale=t=bt709:m=bt709:r=tv")
	} else if info != nil && (info.Primaries != "" || info.Matrix != "" || info.Range != "") {
		parts = append(parts, fmt.Sprintf("setparams=color_primaries=%s:color_trc=%s:colorspace=%s:range=%s",
			ffColorName(info.Primaries, "bt709"), ffColorName(info.Transfer, "bt709"),
			ffColorName(info.Matrix, "bt709"), ffColorName(info.Range, "tv")))
	}
	if w > 0 && h > 0 && info != nil && (w != info.Width || h != info.Height) {
		parts = append(parts, fmt.Sprintf("scale=%d:%d:flags=bicubic", w, h))
	}
	parts = append(parts, "format=rgba")
	return strings.Join(parts, ",")
}

// ffColorName keeps the names the filters take: unknown colours fall back to
// the one the caller names.
func ffColorName(v, fallback string) string {
	switch strings.ToLower(v) {
	case "", "unknown", "unspecified", "reserved":
		return fallback
	}
	return strings.ToLower(v)
}
