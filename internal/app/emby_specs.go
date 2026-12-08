package app

import (
	"strconv"
	"strings"

	"douyin/internal/emby"
)

// A detail page says what the file actually is — its picture, its sound, its
// size — and which cloud the server keeps it on. The server names the cloud in
// the file's own path: /media/<cloud>/<kind>/<library>/<name>, so the first
// part after /media/ is its word for where the film came from.

// embySpecs are the lines a detail page shows of an item's best version: the
// screen, the codec, its transfer, its bitrate, its sound and its container.
func embySpecs(it emby.Item) []string {
	src, ok := embyBestSource(it)
	if !ok {
		return nil
	}
	var out []string
	video, hasVideo := embyStreamOf(src, "Video")
	if hasVideo {
		if v := embyScreen(video.Width, video.Height); v != "" {
			out = append(out, v)
		}
		if c := embyCodecName(video.Codec); c != "" {
			out = append(out, c)
		}
		if t := embyTransfer(video); t != "" {
			out = append(out, t)
		}
	}
	if r := embyMbps(src.Bitrate); r != "" {
		out = append(out, r)
	}
	if audio, ok := embyStreamOf(src, "Audio"); ok {
		if a := embyAudioName(audio); a != "" {
			out = append(out, a)
		}
	}
	if c := embyContainer(src.Container); c != "" {
		out = append(out, c)
	}
	return out
}

// embyBestSource is the version the player would pick: the biggest picture,
// as the sources are the same film.
func embyBestSource(it emby.Item) (emby.MediaSource, bool) {
	best, found := emby.MediaSource{}, false
	for _, s := range it.MediaSources {
		if !found {
			best, found = s, true
			continue
		}
		bv, _ := embyStreamOf(best, "Video")
		sv, _ := embyStreamOf(s, "Video")
		if sv.Height > bv.Height || (sv.Height == bv.Height && s.Bitrate > best.Bitrate) {
			best = s
		}
	}
	return best, found
}

func embyStreamOf(src emby.MediaSource, typ string) (emby.MediaStream, bool) {
	for _, s := range src.MediaStreams {
		if strings.EqualFold(s.Type, typ) {
			return s, true
		}
	}
	return emby.MediaStream{}, false
}

// embyScreen is the screen as people quote it, with the lines beside it when
// the picture is not one of the shapes a label has a name for.
func embyScreen(w, h int) string {
	label := embyResolution(w, h)
	if h >= 2000 || h >= 1000 || h >= 700 {
		return label
	}
	if h > 0 {
		return strconv.Itoa(h) + "p"
	}
	return label
}

// embyCodecName is a codec as a disc's label names it.
func embyCodecName(codec string) string {
	switch strings.ToLower(codec) {
	case "hevc", "h265":
		return "HEVC"
	case "h264", "avc":
		return "H.264"
	case "av1":
		return "AV1"
	case "vp9":
		return "VP9"
	case "mpeg2video":
		return "MPEG-2"
	case "vc1":
		return "VC-1"
	}
	return strings.ToUpper(codec)
}

// embyTransfer is the picture's transfer, when it is not plain SDR: HDR10,
// Dolby Vision, HLG.
func embyTransfer(v emby.MediaStream) string {
	kind := strings.ToUpper(strings.TrimSpace(v.VideoRangeType))
	rangeWord := strings.ToUpper(strings.TrimSpace(v.VideoRange))
	switch {
	case strings.Contains(kind, "DOVI"), strings.Contains(kind, "DOLBY"):
		return "杜比视界"
	case strings.Contains(kind, "HDR10PLUS"), strings.Contains(kind, "HDR10+"):
		return "HDR10+"
	case strings.Contains(kind, "HDR10"):
		return "HDR10"
	case strings.Contains(kind, "HLG"):
		return "HLG"
	case rangeWord == "HDR":
		return "HDR"
	}
	return ""
}

// embyAudioName is the sound as a player shows it: DTS-HD MA 5.1.
func embyAudioName(s emby.MediaStream) string {
	name := strings.ToUpper(strings.TrimSpace(s.Profile))
	if name == "" {
		name = embyCodecName(s.Codec)
	}
	switch strings.ToLower(s.Codec) {
	case "dts":
		if strings.Contains(strings.ToUpper(s.Profile), "MA") {
			name = "DTS-HD MA"
		} else {
			name = "DTS"
		}
	case "truehd":
		name = "TrueHD"
	case "eac3":
		name = "EAC3"
	case "ac3":
		name = "AC3"
	case "aac":
		name = "AAC"
	case "flac":
		name = "FLAC"
	case "opus":
		name = "Opus"
	}
	if name == "" {
		return ""
	}
	switch s.Channels {
	case 8:
		return name + " 7.1"
	case 6:
		return name + " 5.1"
	case 2:
		return name + " 立体声"
	}
	return name
}

// embyContainer is the file's shape as players label it.
func embyContainer(c string) string {
	switch strings.ToLower(c) {
	case "matroska":
		return "MKV"
	case "mpegts":
		return "TS"
	case "mp4":
		return "MP4"
	case "mov":
		return "MOV"
	case "avi":
		return "AVI"
	case "webm":
		return "WebM"
	}
	return strings.ToUpper(c)
}

// embyGenres are the server's English genre words in Chinese: the metadata
// comes from TMDB, which writes some of them in English.
var embyGenres = map[string]string{
	"action": "动作", "adventure": "冒险", "animation": "动画", "comedy": "喜剧",
	"crime": "犯罪", "documentary": "纪录", "drama": "剧情", "family": "合家欢",
	"fantasy": "奇幻", "history": "历史", "horror": "恐怖", "music": "音乐",
	"mystery": "悬疑", "romance": "爱情", "science fiction": "科幻", "tv movie": "电视电影",
	"thriller": "惊悚", "war": "战争", "western": "西部", "action & adventure": "动作冒险",
	"sci-fi & fantasy": "科幻奇幻", "kids": "儿童", "news": "新闻", "reality": "真人秀",
	"talk": "脱口秀", "soap": "肥皂剧", "war & politics": "战争政治", "documentary ": "纪录",
}

// embyGenre is a genre as the window says it: its Chinese word where the
// server wrote one in English, and the word itself otherwise.
func embyGenre(g string) string {
	if zh, ok := embyGenres[strings.ToLower(strings.TrimSpace(g))]; ok {
		return zh
	}
	return g
}
