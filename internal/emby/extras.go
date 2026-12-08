package emby

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Server is a server the discovery found on the LAN.
type Server struct {
	Name    string
	Address string
	ID      string
}

// discoveryMessage is what Emby's servers answer: a JSON object on the
// discovery port, one per server.
const discoveryMessage = "who is EmbyServer?"

// Discover broadcasts the discovery question on the LAN and collects what
// answers for at most wait. Emby and Jellyfin both answer on UDP 7359.
func Discover(ctx context.Context, wait time.Duration) []Server {
	if wait <= 0 {
		wait = 1500 * time.Millisecond
	}
	addrs, err := broadcastAddrs()
	if err != nil {
		addrs = []string{"255.255.255.255:7359"}
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil
	}
	defer conn.Close()
	for _, a := range addrs {
		conn.WriteToUDP([]byte(discoveryMessage), mustUDPAddr(a))
	}
	deadline := time.Now().Add(wait)
	seen := map[string]bool{}
	var out []Server
	buf := make([]byte, 2048)
	for {
		if ctx.Err() != nil {
			break
		}
		left := time.Until(deadline)
		if left <= 0 {
			break
		}
		conn.SetReadDeadline(time.Now().Add(min(left, 300*time.Millisecond)))
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			break // the socket is gone: no answer is coming
		}
		var s struct {
			Name    string `json:"Name"`
			Address string `json:"Address"`
			ID      string `json:"Id"`
		}
		if json.Unmarshal(buf[:n], &s) != nil || s.Address == "" {
			continue
		}
		s.Address = NormalizeURL(s.Address)
		if seen[s.Address] {
			continue
		}
		seen[s.Address] = true
		out = append(out, Server{Name: s.Name, Address: s.Address, ID: s.ID})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func broadcastAddrs() ([]string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	addrs := []string{"255.255.255.255:7359"}
	for _, in := range ifaces {
		if in.Flags&net.FlagUp == 0 || in.Flags&net.FlagBroadcast == 0 {
			continue
		}
		ias, err := in.Addrs()
		if err != nil {
			continue
		}
		for _, ia := range ias {
			ipnet, ok := ia.(*net.IPNet)
			if !ok || ipnet.IP.To4() == nil {
				continue
			}
			ip := ipnet.IP.To4()
			mask := ipnet.Mask
			if len(mask) != 4 {
				continue
			}
			b := make(net.IP, 4)
			for i := 0; i < 4; i++ {
				b[i] = ip[i] | ^mask[i]
			}
			addrs = append(addrs, b.String()+":7359")
		}
	}
	return addrs, nil
}

func mustUDPAddr(s string) *net.UDPAddr {
	a, err := net.ResolveUDPAddr("udp4", s)
	if err != nil {
		return &net.UDPAddr{IP: net.IPv4bcast, Port: 7359}
	}
	return a
}

// QuickConnect is one pending quick-connect request: the code to show, and
// the secret to poll with.
type QuickConnect struct {
	Secret string `json:"Secret"`
	Code   string `json:"Code"`
	// Authenticated is set by PollQuickConnect once the user approved it.
	Authenticated bool `json:"Authenticated"`
}

// StartQuickConnect asks the server for a code the user approves on it (or
// in another signed-in client).
func (c *Client) StartQuickConnect(ctx context.Context) (QuickConnect, error) {
	var out QuickConnect
	err := c.do(ctx, http.MethodPost, "/QuickConnect/Initiate", nil, &out)
	if err == nil && out.Secret == "" {
		err = errors.New("emby: 服务器没有给出快速连接码")
	}
	return out, err
}

// PollQuickConnect asks whether secret was approved, and with which user.
// Once it is, it signs the client in and returns its config.
func (c *Client) PollQuickConnect(ctx context.Context, secret string) (Config, bool, error) {
	var out struct {
		Authenticated bool `json:"Authenticated"`
		User          struct {
			ID   string `json:"Id"`
			Name string `json:"Name"`
		} `json:"User"`
	}
	values := url.Values{"Secret": {secret}}
	if err := c.get(ctx, "/QuickConnect/Connect", values, &out); err != nil {
		return c.cfg, false, err
	}
	if !out.Authenticated {
		return c.cfg, false, nil
	}
	var auth struct {
		User struct {
			ID   string `json:"Id"`
			Name string `json:"Name"`
		} `json:"User"`
		AccessToken string `json:"AccessToken"`
		ServerID    string `json:"ServerId"`
	}
	if err := c.do(ctx, http.MethodPost, "/Users/AuthenticateWithQuickConnect", map[string]any{"Secret": secret}, &auth); err != nil {
		return c.cfg, false, err
	}
	if auth.AccessToken == "" || auth.User.ID == "" {
		return c.cfg, false, errors.New("emby: 快速连接没有拿到令牌")
	}
	cfg := c.cfg
	cfg.Token, cfg.UserID = auth.AccessToken, auth.User.ID
	cfg.UserName, cfg.ServerID = auth.User.Name, auth.ServerID
	c.cfg = cfg
	if info, err := c.Info(ctx); err == nil {
		cfg.ServerName = info.ServerName
		if info.ID != "" {
			cfg.ServerID = info.ID
		}
	}
	c.SetConfig(cfg)
	return cfg, true, nil
}

// Person is a cast or crew credit on an item.
type Person struct {
	ID              string `json:"Id"`
	Name            string `json:"Name"`
	Role            string `json:"Role"`
	Type            string `json:"Type"`
	PrimaryImageTag string `json:"PrimaryImageTag"`
}

// PersonImageURL is a person's picture, "" when the server has none.
func (c *Client) PersonImageURL(p Person, maxWidth int) string {
	if c.base == "" || p.ID == "" {
		return ""
	}
	return c.imageURL(p.ID, "Primary", p.PrimaryImageTag, maxWidth)
}

// Similar is what the server suggests after itemID.
func (c *Client) Similar(ctx context.Context, itemID string, limit int) ([]Item, error) {
	var out struct {
		Items []Item `json:"Items"`
	}
	values := url.Values{"UserId": {c.cfg.UserID}, "Limit": {fmt.Sprint(limit)},
		"Fields": {strings.Join(defaultFields, ",")}}
	if err := c.get(ctx, "/Items/"+url.PathEscape(itemID)+"/Similar", values, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// NextUp is the episodes to watch next across the series the user follows,
// latest first.
func (c *Client) NextUp(ctx context.Context, seriesID string, limit int) ([]Item, error) {
	var out struct {
		Items []Item `json:"Items"`
	}
	values := url.Values{"UserId": {c.cfg.UserID}, "Limit": {fmt.Sprint(limit)},
		"Fields": {strings.Join(append(defaultFields, "SeriesInfo"), ",")}}
	if seriesID != "" {
		values.Set("SeriesId", seriesID)
	}
	if err := c.get(ctx, "/Shows/NextUp", values, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// Genre is one of a library's genres.
type Genre struct {
	ID   string `json:"Id"`
	Name string `json:"Name"`
}

// Genres are the genres a library holds.
func (c *Client) Genres(ctx context.Context, parentID string) ([]Genre, error) {
	var out struct {
		Items []Genre `json:"Items"`
	}
	values := url.Values{"UserId": {c.cfg.UserID}, "SortBy": {"SortName"}}
	if parentID != "" {
		values.Set("ParentId", parentID)
	}
	if err := c.get(ctx, "/Genres", values, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// MediaStream is one track of a media source: its picture, sound or
// subtitles.
type MediaStream struct {
	Index        int    `json:"Index"`
	Type         string `json:"Type"` // Video, Audio, Subtitle
	Codec        string `json:"Codec"`
	Profile      string `json:"Profile"`
	Language     string `json:"Language"`
	DisplayTitle string `json:"DisplayTitle"`
	IsExternal   bool   `json:"IsExternal"`
	IsDefault    bool   `json:"IsDefault"`
	IsForced     bool   `json:"IsForced"`
	Height       int    `json:"Height"`
	Width        int    `json:"Width"`
	Channels     int    `json:"Channels"`
	BitRate      int    `json:"BitRate"`
	Title        string `json:"Title"`
	// VideoRange is the server's word for the transfer: HDR, HDR10, HLG or
	// SDR; BitDepth is the picture's, which some servers leave out.
	VideoRange     string  `json:"VideoRange"`
	VideoRangeType string  `json:"VideoRangeType"`
	ColorPrimaries string  `json:"ColorPrimaries"`
	ColorTransfer  string  `json:"ColorTransfer"`
	ColorSpace     string  `json:"ColorSpace"`
	BitDepth       int     `json:"BitDepth"`
	FrameRate      float64 `json:"FrameRate"`
}

// MediaSource is one file the server can play an item from.
type MediaSource struct {
	ID                   string        `json:"Id"`
	Name                 string        `json:"Name"`
	Path                 string        `json:"Path"`
	Container            string        `json:"Container"`
	Size                 int64         `json:"Size"`
	Bitrate              int           `json:"Bitrate"`
	RunTimeTicks         int64         `json:"RunTimeTicks"`
	SupportsDirectPlay   bool          `json:"SupportsDirectPlay"`
	SupportsDirectStream bool          `json:"SupportsDirectStream"`
	SupportsTranscoding  bool          `json:"SupportsTranscoding"`
	DirectStreamURL      string        `json:"DirectStreamUrl"`
	TranscodingURL       string        `json:"TranscodingUrl"`
	MediaStreams         []MediaStream `json:"MediaStreams"`
}

// Quality is one choice of the playback quality menu: a bitrate cap, and
// what it is worth calling it.
type Quality struct {
	ID      string
	Label   string
	Bitrate int // 0 plays the file as it is, with no transcode
	Height  int
}

// Qualities are the menu's choices, best first.
var Qualities = []Quality{
	{"auto", "原画（直连）", 0, 0},
	{"1080p-20", "1080p · 20 Mbps", 20_000_000, 1080},
	{"1080p-10", "1080p · 10 Mbps", 10_000_000, 1080},
	{"720p-6", "720p · 6 Mbps", 6_000_000, 720},
	{"720p-3", "720p · 3 Mbps", 3_000_000, 720},
	{"480p-1.5", "480p · 1.5 Mbps", 1_500_000, 480},
	{"360p-0.7", "360p · 700 kbps", 700_000, 360},
}

// QualityByID is the choice called id, or the first.
func QualityByID(id string) Quality {
	for _, q := range Qualities {
		if q.ID == id {
			return q
		}
	}
	return Qualities[0]
}

// PlayOptions are what a playback request asks for.
type PlayOptions struct {
	Start time.Duration
	// File asks for the source's own bytes, which only a caller that can
	// demux the container itself should set: it keeps the container's colour
	// boxes and subtitles that a DirectStream repackage would drop.
	File bool
	// Quality caps the bitrate; the zero Quality plays the file as it is.
	Quality Quality
	// AudioIndex picks a sound track, -1 for the server's default.
	AudioIndex int
	// SubtitleIndex picks a subtitle track, -1 for none, -2 for the default.
	SubtitleIndex int
	MediaSourceID string
}

// PlaybackInfo is how an item can be played now: the sources, and the
// session that reports its progress.
type PlaybackInfo struct {
	PlaySessionID string
	Sources       []MediaSource
}

// ErrNoSource is what a playback request answers when the server knows the
// item but has no file to play for it: a library entry left behind, a
// series with nothing in it.
var ErrNoSource = errors.New("emby: 服务器上没有这个条目的片源")

// PlaybackWith asks how itemID can be played with opts. It asks with a POST,
// as Emby negotiates a device profile there; a server that only answers the
// older GET is asked again that way.
func (c *Client) PlaybackWith(ctx context.Context, itemID string, opts PlayOptions) (PlaybackInfo, error) {
	cfg, _ := c.snapshot()
	body := map[string]any{
		"UserId":             cfg.UserID,
		"StartTimeTicks":     max(0, opts.Start.Nanoseconds()/100),
		"IsPlayback":         true,
		"AutoOpenLiveStream": true,
		"EnableDirectPlay":   true,
		"EnableDirectStream": true,
		"EnableTranscoding":  true,
		"DeviceProfile":      deviceProfile(opts.Quality),
	}
	if opts.Quality.Bitrate > 0 {
		body["MaxStreamingBitrate"] = opts.Quality.Bitrate
	}
	if opts.AudioIndex >= 0 {
		body["AudioStreamIndex"] = opts.AudioIndex
	}
	switch {
	case opts.SubtitleIndex >= 0:
		body["SubtitleStreamIndex"] = opts.SubtitleIndex
	case opts.SubtitleIndex == -1:
		body["SubtitleStreamIndex"] = -1
	}
	if opts.MediaSourceID != "" {
		body["MediaSourceId"] = opts.MediaSourceID
	}
	var out struct {
		PlaySessionID string        `json:"PlaySessionId"`
		MediaSources  []MediaSource `json:"MediaSources"`
	}
	err := c.do(ctx, http.MethodPost, "/Items/"+url.PathEscape(itemID)+"/PlaybackInfo", body, &out)
	if err != nil {
		var api *APIError
		if !errors.As(err, &api) || (api.Status != http.StatusNotFound && api.Status != http.StatusMethodNotAllowed) {
			return PlaybackInfo{}, err
		}
		// The older GET form, for a server that keeps to it.
		values := url.Values{}
		values.Set("UserId", cfg.UserID)
		values.Set("StartTimeTicks", fmt.Sprint(max(0, opts.Start.Nanoseconds()/100)))
		values.Set("AutoOpenLiveStream", "true")
		values.Set("EnableDirectPlay", "true")
		values.Set("EnableDirectStream", "true")
		values.Set("EnableTranscoding", "true")
		if opts.Quality.Bitrate > 0 {
			values.Set("MaxStreamingBitrate", fmt.Sprint(opts.Quality.Bitrate))
		}
		if opts.AudioIndex >= 0 {
			values.Set("AudioStreamIndex", fmt.Sprint(opts.AudioIndex))
		}
		switch {
		case opts.SubtitleIndex >= 0:
			values.Set("SubtitleStreamIndex", fmt.Sprint(opts.SubtitleIndex))
		case opts.SubtitleIndex == -1:
			values.Set("SubtitleStreamIndex", "-1")
		}
		if opts.MediaSourceID != "" {
			values.Set("MediaSourceId", opts.MediaSourceID)
		}
		if err = c.get(ctx, "/Items/"+url.PathEscape(itemID)+"/PlaybackInfo", values, &out); err != nil {
			return PlaybackInfo{}, err
		}
	}
	if len(out.MediaSources) == 0 {
		return PlaybackInfo{PlaySessionID: out.PlaySessionID}, ErrNoSource
	}
	return PlaybackInfo{PlaySessionID: out.PlaySessionID, Sources: out.MediaSources}, nil
}

// deviceProfile is what the client says it can play: the containers the
// built-in player remuxes or reads, and HLS for anything it cannot.
func deviceProfile(q Quality) map[string]any {
	bitrate := q.Bitrate
	if bitrate <= 0 {
		bitrate = 140_000_000
	}
	// Only what this player itself opens: listing a container the loopback
	// proxy cannot demux makes the server hand over a file that never plays,
	// and listing dts or truehd makes it pick a track Windows has no decoder
	// for, so the picture arrives silent.
	profile := map[string]any{
		"MaxStreamingBitrate": bitrate,
		"DirectPlayProfiles": []map[string]any{{
			"Container":  "mkv,mp4,m4v,mov,ts,m2ts,webm",
			"Type":       "Video",
			"VideoCodec": "h264,hevc,vp9,av1,mpeg4,mpeg2video,vc1",
			"AudioCodec": "aac,mp3,ac3,eac3,opus,flac,vorbis",
		}},
		"TranscodingProfiles": []map[string]any{{
			"Container":        "ts",
			"Type":             "Video",
			"VideoCodec":       "h264",
			"AudioCodec":       "aac,mp3",
			"Protocol":         "hls",
			"Context":          "Streaming",
			"MaxAudioChannels": "6",
		}},
		"SubtitleProfiles": []map[string]any{
			{"Format": "srt", "Method": "External"},
			{"Format": "subrip", "Method": "External"},
			{"Format": "ass", "Method": "External"},
			{"Format": "ssa", "Method": "External"},
			{"Format": "vtt", "Method": "External"},
			{"Format": "pgssub", "Method": "Encode"},
			{"Format": "dvdsub", "Method": "Encode"},
		},
		"CodecProfiles": []any{},
	}
	if q.Height > 0 {
		profile["MaxVideoHeight"] = q.Height
	}
	return profile
}

// SubtitleKind is how a subtitle track has to be shown.
type SubtitleKind uint8

const (
	// SubtitleText is a track of words this player draws itself, with no help
	// from the server: an SRT, an ASS, a WebVTT.
	SubtitleText SubtitleKind = iota
	// SubtitleImage is a track of pictures of words — PGS, VobSub, DVB — which
	// only a video encoder can put into the picture.
	SubtitleImage
	SubtitleUnknown
)

// SubtitleKindOf is what kind of track codec names. Emby says "subrip" for an
// SRT inside an MKV, and "pgssub" for a Blu-ray's bitmaps.
func SubtitleKindOf(codec string) SubtitleKind {
	switch strings.ToLower(strings.TrimSpace(codec)) {
	case "subrip", "srt", "ass", "ssa", "mov_text", "webvtt", "vtt", "text", "ttml", "microdvd", "sami", "subviewer", "subviewer1", "jacosub", "mpl2", "realtext", "scc", "stl":
		return SubtitleText
	case "pgssub", "hdmv_pgs_subtitle", "pgs", "dvdsub", "dvd_subtitle", "dvbsub", "dvb_subtitle", "vobsub", "xsub":
		return SubtitleImage
	}
	return SubtitleUnknown
}

// SubtitleKindOfStream is SubtitleKindOf with the track's own word for it: a
// server that leaves the codec out still says the format it converts to.
func SubtitleKindOfStream(st MediaStream) SubtitleKind {
	if k := SubtitleKindOf(st.Codec); k != SubtitleUnknown {
		return k
	}
	if st.IsExternal {
		return SubtitleText // external files are text, whatever their codec says
	}
	return SubtitleUnknown
}

// SubtitleTrack is the subtitle track index, if source has one.
func SubtitleTrack(src MediaSource, index int) (MediaStream, bool) {
	for _, st := range src.MediaStreams {
		if st.Type == "Subtitle" && st.Index == index {
			return st, true
		}
	}
	return MediaStream{}, false
}

// DefaultSubtitle is the track to show without the viewer choosing one: the
// server's default, else a forced one, else the first in a preferred
// language — and none rather than a track in a language nobody asked for.
// langs is a list of language prefixes, most wanted first.
func DefaultSubtitle(src MediaSource, langs []string) int {
	var tracks []MediaStream
	for _, st := range src.MediaStreams {
		if st.Type == "Subtitle" && SubtitleKindOfStream(st) == SubtitleText {
			tracks = append(tracks, st)
		}
	}
	if len(tracks) == 0 {
		return -1
	}
	for _, st := range tracks {
		if st.IsDefault && !st.IsForced {
			return st.Index
		}
	}
	for _, st := range tracks {
		if st.IsForced {
			return st.Index
		}
	}
	for _, want := range langs {
		for _, st := range tracks {
			if languageMatches(st.Language, want) {
				return st.Index
			}
		}
	}
	// Nothing exactly as asked: any track in the language comes next, before
	// a track in a language nobody asked for.
	for _, want := range langs {
		for _, st := range tracks {
			if languageFallsBack(st.Language, want) {
				return st.Index
			}
		}
	}
	return -1
}

// langBase is a language tag reduced to its two-letter language: servers name
// the same track "chi", "zho" or "zh-Hans" depending on what read the file, and
// a preference must match all three.
func langBase(tag string) string {
	t := strings.ToLower(strings.TrimSpace(tag))
	if i := strings.IndexAny(t, "-_"); i > 0 {
		t = t[:i]
	}
	if len(t) == 3 {
		if short, ok := iso639_2to1[t]; ok {
			return short
		}
	}
	return t
}

// iso639_2to1 maps the three-letter codes a container usually carries — the
// bibliographic ones, and the terminological ones Matroska actually writes —
// onto the two-letter tags a preference uses.
var iso639_2to1 = map[string]string{
	"chi": "zh", "zho": "zh", "eng": "en", "fre": "fr", "fra": "fr",
	"ger": "de", "deu": "de", "jpn": "ja", "kor": "ko", "spa": "es",
	"ita": "it", "por": "pt", "rus": "ru", "ara": "ar", "hin": "hi",
	"tha": "th", "vie": "vi", "ind": "id", "may": "ms", "msa": "ms",
	"tur": "tr", "pol": "pl", "dut": "nl", "nld": "nl", "swe": "sv",
	"nor": "no", "nob": "nb", "dan": "da", "fin": "fi", "cze": "cs",
	"ces": "cs", "hun": "hu", "gre": "el", "ell": "el", "heb": "he",
	"hrv": "hr", "rum": "ro", "ron": "ro", "slo": "sk", "slk": "sk",
	"slv": "sl", "srp": "sr", "bul": "bg", "ukr": "uk", "est": "et",
	"lav": "lv", "lit": "lt", "ice": "is", "isl": "is", "per": "fa",
	"fas": "fa", "ben": "bn", "tam": "ta", "tel": "te", "mal": "ml",
	"fil": "tl", "tgl": "tl", "cat": "ca", "baq": "eu", "eus": "eu",
	"glg": "gl", "wel": "cy", "cym": "cy", "gle": "ga", "iri": "ga",
}

// scriptOf is the script a language tag names, "hans" for a Simplified Chinese
// tag, "" for one that names none.
func scriptOf(tag string) string {
	parts := strings.Split(strings.ToLower(tag), "-")
	for _, p := range parts[1:] {
		switch p {
		case "hans", "hant", "latn", "cyrl", "arab", "hebr", "jpan", "kore", "thai":
			return p
		}
	}
	return ""
}

// languageMatches reports whether a track's tag is the language wanted, which
// may name a script or a region and may be spelled with three letters: "chi"
// matches "zh", and "zh-Hans" matches "zh" one way and the other — but a track
// tagged Traditional is not what a preference for Simplified asked for.
func languageMatches(tag, want string) bool {
	tag, want = strings.ToLower(strings.TrimSpace(tag)), strings.ToLower(strings.TrimSpace(want))
	if tag == "" || want == "" {
		return false
	}
	if tag == want || strings.HasPrefix(tag, want+"-") || strings.HasPrefix(want, tag+"-") {
		return true
	}
	if langBase(tag) == "" || langBase(tag) != langBase(want) {
		return false
	}
	st, sw := scriptOf(tag), scriptOf(want)
	return st == "" || sw == "" || st == sw
}

// languageFallsBack reports whether tag is the language of want without being
// what it asked for — any Chinese track for a preference of Simplified, which
// is better than no subtitles at all when the track asked for is not there.
func languageFallsBack(tag, want string) bool {
	if languageMatches(tag, want) {
		return false
	}
	b := langBase(tag)
	return b != "" && b == langBase(want)
}

// PlayURL is source's address for opts, and how the server calls what it
// sends. The file's own bytes come first where the caller can demux them
// itself: Emby's DirectStream repackages a file into MPEG-TS, which keeps the
// picture but drops the container's colour boxes (dvcC/dvvC) and its
// subtitles, and costs the server a remux. Only a bitrate cap and a bitmap
// subtitle need the encoder, and both say so rather than happening quietly.
func (c *Client) PlayURL(itemID string, src MediaSource, opts PlayOptions) (string, string) {
	burn := -1
	if opts.SubtitleIndex >= 0 {
		if st, ok := SubtitleTrack(src, opts.SubtitleIndex); ok && SubtitleKindOfStream(st) == SubtitleImage {
			burn = st.Index
		}
	}
	overCap := opts.Quality.Bitrate > 0 && src.Bitrate > 0 && src.Bitrate > opts.Quality.Bitrate
	if burn >= 0 || overCap {
		if src.TranscodingURL != "" {
			return c.withToken(c.abs(src.TranscodingURL)), PlayTranscode
		}
		if src.SupportsTranscoding {
			return c.transcodeURL(itemID, src, burn, opts.Quality), PlayTranscode
		}
		// No encoder to be had: the file still plays, and the player says
		// what it left out rather than showing nothing.
	}
	if opts.File && (src.SupportsDirectPlay || src.SupportsDirectStream) {
		if u := c.StreamURL(itemID, src.ID); u != "" {
			return u, PlayDirectPlay
		}
	}
	if src.DirectStreamURL != "" {
		return c.withToken(c.abs(src.DirectStreamURL)), PlayDirectStream
	}
	if src.TranscodingURL != "" {
		return c.withToken(c.abs(src.TranscodingURL)), PlayTranscode
	}
	if src.SupportsTranscoding {
		return c.transcodeURL(itemID, src, -1, opts.Quality), PlayTranscode
	}
	if src.SupportsDirectPlay || src.SupportsDirectStream {
		if u := c.StreamURL(itemID, src.ID); u != "" {
			return u, PlayDirectPlay
		}
	}
	return "", ""
}

// transcodeURL is the HLS the server makes of a source that has no address of
// its own. burnIndex is the bitmap subtitle to put into the picture, -1 for
// none: only then does the URL ask for one, so a text track never costs a
// transcode.
func (c *Client) transcodeURL(itemID string, src MediaSource, burnIndex int, q Quality) string {
	_, base := c.snapshot()
	if base == "" || itemID == "" {
		return ""
	}
	values := url.Values{"MediaSourceId": {src.ID}, "VideoCodec": {"h264"}, "AudioCodec": {"aac"},
		"TranscodingMaxAudioChannels": {"6"}}
	if q.Bitrate > 0 {
		values.Set("VideoBitrate", strconv.Itoa(q.Bitrate))
	}
	if q.Height > 0 {
		values.Set("MaxHeight", strconv.Itoa(q.Height))
	}
	if burnIndex >= 0 {
		values.Set("SubtitleMethod", "Encode")
		values.Set("SubtitleStreamIndex", strconv.Itoa(burnIndex))
	}
	return c.withToken(base + "/Videos/" + url.PathEscape(itemID) + "/master.m3u8?" + values.Encode())
}

// Probe asks the server for the first byte of src's file and returns when it
// answers: a round trip, which is what separates two lines of one film that
// differ in nothing else. It reads the same address PlayURL would.
func (c *Client) Probe(ctx context.Context, itemID string, src MediaSource) error {
	u := c.StreamURL(itemID, src.ID)
	if u == "" {
		return ErrNoSource
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Range", "bytes=0-0")
	req.Header.Set("User-Agent", "MyEmby/1.0")
	resp, err := c.HTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusOK {
		return &APIError{Status: resp.StatusCode}
	}
	_, _ = io.CopyN(io.Discard, resp.Body, 1)
	return nil
}

// CheckStream asks for the first bytes of u and refuses what is not media:
// a server that has lost a file answers 404, and some answer an error page
// with 200 and a text body, both of which the player would show as a black
// screen with no reason.
func (c *Client) CheckStream(ctx context.Context, u string) error {
	if u == "" {
		return ErrNoSource
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Range", "bytes=0-1023")
	req.Header.Set("User-Agent", "MyEmby/1.0")
	if cfg := c.Config(); cfg.Token != "" {
		req.Header.Set("X-Emby-Token", cfg.Token)
	}
	resp, err := c.HTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return &APIError{Status: resp.StatusCode, Message: "登录已过期"}
	}
	if resp.StatusCode == http.StatusNotFound {
		return ErrNoSource
	}
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusOK {
		return &APIError{Status: resp.StatusCode}
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "text/") || strings.Contains(ct, "json") || strings.Contains(ct, "html") {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("emby: 服务器返回的不是视频（%s）：%s", ct, strings.TrimSpace(string(body)))
	}
	head := make([]byte, 8)
	n, _ := io.ReadFull(resp.Body, head)
	if n == 0 {
		return ErrNoSource
	}
	return nil
}

// SubtitleURL is subtitle track index's file as SRT: external tracks are
// fetched and drawn by the player, so no transcode is needed for them.
func (c *Client) SubtitleURL(itemID, mediaSourceID string, index int) string {
	if c.base == "" || itemID == "" || index < 0 {
		return ""
	}
	values := url.Values{}
	if c.cfg.Token != "" {
		values.Set("api_key", c.cfg.Token)
	}
	path := "/Videos/" + url.PathEscape(itemID) + "/"
	if mediaSourceID != "" {
		path += url.PathEscape(mediaSourceID) + "/"
	}
	path += fmt.Sprintf("Subtitles/%d/Stream.srt", index)
	if len(values) == 0 {
		return c.base + path
	}
	return c.base + path + "?" + values.Encode()
}

// Fetch gets a server address's bytes with the session's token: a subtitle
// file, an image, or what the client made an address for.
func (c *Client) Fetch(ctx context.Context, rawURL string) ([]byte, error) {
	return c.Image(ctx, rawURL)
}

// withToken adds the token to a server-made URL that lacks one.
func (c *Client) withToken(u string) string {
	cfg, _ := c.snapshot()
	if u == "" || cfg.Token == "" {
		return u
	}
	if strings.Contains(u, "api_key=") || strings.Contains(u, "ApiKey=") {
		return u
	}
	return u + amp(u) + "api_key=" + url.QueryEscape(cfg.Token)
}
