package emby

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// extraServer answers the calls the client makes beyond browsing: next up,
// genres, people, similar, playlists, quick connect, transcoding and
// subtitles.
type extraServer struct {
	t     *testing.T
	srv   *httptest.Server
	seen  map[string]int
	query map[string]string
}

func newExtraServer(t *testing.T) *extraServer {
	s := &extraServer{t: t, seen: map[string]int{}, query: map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/System/Info/Public", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ServerName": "书房", "Version": "4.8.0", "Id": "srv-2"})
	})
	mux.HandleFunc("/Shows/NextUp", func(w http.ResponseWriter, r *http.Request) {
		s.seen["nextup"]++
		if r.URL.Query().Get("UserId") != "u1" {
			t.Errorf("nextup userId = %q", r.URL.Query().Get("UserId"))
		}
		writeJSON(w, map[string]any{"Items": []map[string]any{
			{"Id": "e9", "Name": "尾聲", "Type": "Episode", "SeriesId": "s2", "SeriesName": "黑镜"},
		}})
	})
	mux.HandleFunc("/Genres", func(w http.ResponseWriter, r *http.Request) {
		s.seen["genres"]++
		if r.URL.Query().Get("ParentId") != "lib1" {
			t.Errorf("genres parent = %q", r.URL.Query().Get("ParentId"))
		}
		writeJSON(w, map[string]any{"Items": []map[string]any{
			{"Id": "g1", "Name": "科幻"}, {"Id": "g2", "Name": "纪录片"},
		}})
	})
	mux.HandleFunc("/Users/u1/Items/i7", func(w http.ResponseWriter, r *http.Request) {
		s.seen["item"]++
		writeJSON(w, map[string]any{
			"Id": "i7", "Name": "沙丘 2", "Type": "Movie", "Overview": "沙漠",
			"People": []map[string]any{
				{"Id": "p1", "Name": "提莫西", "Role": "保罗", "Type": "Actor", "PrimaryImageTag": "pt1"},
			},
		})
	})
	mux.HandleFunc("/Items/i7/Similar", func(w http.ResponseWriter, r *http.Request) {
		s.seen["similar"]++
		writeJSON(w, map[string]any{"Items": []map[string]any{{"Id": "i8", "Name": "银翼杀手", "Type": "Movie"}}})
	})
	mux.HandleFunc("/Items", func(w http.ResponseWriter, r *http.Request) {
		s.seen["items"]++
		q := r.URL.Query()
		if q.Get("IncludeItemTypes") == "Playlist" {
			writeJSON(w, map[string]any{"Items": []map[string]any{{"Id": "pl1", "Name": "周末", "ChildCount": 3}}})
			return
		}
		if q.Get("Filters") == "IsFavorite" {
			writeJSON(w, map[string]any{"Items": []map[string]any{{"Id": "i8", "Name": "银翼杀手", "Type": "Movie"}}, "TotalRecordCount": 1})
			return
		}
		writeJSON(w, map[string]any{"Items": []map[string]any{}})
	})
	mux.HandleFunc("/Playlists/pl1/Items", func(w http.ResponseWriter, r *http.Request) {
		s.seen["playlist-items"]++
		writeJSON(w, map[string]any{"Items": []map[string]any{
			{"Id": "i8", "Name": "银翼杀手", "Type": "Movie"},
			{"Id": "i7", "Name": "沙丘 2", "Type": "Movie"},
		}})
	})
	mux.HandleFunc("/QuickConnect/Initiate", func(w http.ResponseWriter, r *http.Request) {
		s.seen["qc-init"]++
		writeJSON(w, map[string]any{"Secret": "sec-1", "Code": "1234"})
	})
	mux.HandleFunc("/QuickConnect/Connect", func(w http.ResponseWriter, r *http.Request) {
		s.seen["qc-poll"]++
		if r.URL.Query().Get("Secret") != "sec-1" {
			t.Errorf("qc secret = %q", r.URL.Query().Get("Secret"))
		}
		writeJSON(w, map[string]any{"Authenticated": true, "User": map[string]any{"Id": "u1", "Name": "alice"}})
	})
	mux.HandleFunc("/Users/AuthenticateWithQuickConnect", func(w http.ResponseWriter, r *http.Request) {
		s.seen["qc-auth"]++
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["Secret"] != "sec-1" {
			t.Errorf("qc auth secret = %v", body["Secret"])
		}
		writeJSON(w, map[string]any{"AccessToken": "tok-qc", "ServerId": "srv-2", "User": map[string]any{"Id": "u1", "Name": "alice"}})
	})
	mux.HandleFunc("/Items/i7/PlaybackInfo", func(w http.ResponseWriter, r *http.Request) {
		s.seen["playback"]++
		var body map[string]any
		if r.Method == http.MethodPost {
			json.NewDecoder(r.Body).Decode(&body)
			if body["DeviceProfile"] == nil {
				t.Errorf("playback body has no DeviceProfile: %v", body)
			}
		}
		field := func(key string) string {
			if v, ok := body[key]; ok {
				return fmt.Sprint(v)
			}
			return r.URL.Query().Get(key)
		}
		s.query["max"] = field("MaxStreamingBitrate")
		s.query["audio"] = field("AudioStreamIndex")
		s.query["sub"] = field("SubtitleStreamIndex")
		sources := []map[string]any{{
			"Id": "ms1", "Container": "mkv", "Bitrate": 40_000_000,
			"SupportsDirectPlay": true, "SupportsDirectStream": true, "SupportsTranscoding": true,
			"DirectStreamUrl": "/videos/i7/stream?Static=true&MediaSourceId=ms1",
			"TranscodingUrl":  "/videos/i7/master.m3u8?MediaSourceId=ms1&VideoCodec=h264&AudioCodec=aac",
			"MediaStreams": []map[string]any{
				{"Index": 0, "Type": "Video", "Codec": "hevc", "Height": 2160},
				{"Index": 1, "Type": "Audio", "Codec": "truehd", "Language": "eng", "DisplayTitle": "英语 TrueHD 7.1"},
				{"Index": 2, "Type": "Audio", "Codec": "aac", "Language": "chi", "DisplayTitle": "国语 AAC"},
				{"Index": 5, "Type": "Subtitle", "Codec": "srt", "Language": "chi", "DisplayTitle": "简体中文", "IsExternal": true},
				{"Index": 6, "Type": "Subtitle", "Codec": "pgs", "Language": "eng", "DisplayTitle": "English PGS"},
			},
		}}
		writeJSON(w, map[string]any{"PlaySessionId": "sess-2", "MediaSources": sources})
	})
	mux.HandleFunc("/Videos/i7/ms1/Subtitles/5/Stream.srt", func(w http.ResponseWriter, r *http.Request) {
		s.seen["subtitle"]++
		w.Write([]byte("1\n00:00:01,000 --> 00:00:03,000\n你好\n"))
	})
	s.srv = httptest.NewServer(mux)
	return s
}

func TestQuickConnect(t *testing.T) {
	s := newExtraServer(t)
	defer s.srv.Close()
	ctx := context.Background()
	c := New(Config{ServerURL: s.srv.URL})

	qc, err := c.StartQuickConnect(ctx)
	if err != nil {
		t.Fatalf("StartQuickConnect: %v", err)
	}
	if qc.Secret != "sec-1" || qc.Code != "1234" {
		t.Fatalf("quick connect = %+v", qc)
	}
	cfg, ok, err := c.PollQuickConnect(ctx, qc.Secret)
	if err != nil || !ok {
		t.Fatalf("PollQuickConnect = %v, %v", ok, err)
	}
	if !cfg.SignedIn() || cfg.Token != "tok-qc" || cfg.UserName != "alice" || cfg.ServerName != "书房" {
		t.Fatalf("config = %+v", cfg)
	}
	if s.seen["qc-init"] != 1 || s.seen["qc-poll"] != 1 || s.seen["qc-auth"] != 1 {
		t.Fatalf("seen = %v", s.seen)
	}
}

func TestGenresAndNextUpWithToken(t *testing.T) {
	s := newExtraServer(t)
	defer s.srv.Close()
	ctx := context.Background()
	c := New(Config{ServerURL: s.srv.URL, Token: "tok", UserID: "u1"})

	genres, err := c.Genres(ctx, "lib1")
	if err != nil || len(genres) != 2 || genres[0].Name != "科幻" {
		t.Fatalf("Genres = %+v, %v", genres, err)
	}
	next, err := c.NextUp(ctx, "", 10)
	if err != nil || len(next) != 1 || next[0].ID != "e9" {
		t.Fatalf("NextUp = %+v, %v", next, err)
	}
}

func TestPeopleAndSimilarAndPlaylists(t *testing.T) {
	s := newExtraServer(t)
	defer s.srv.Close()
	ctx := context.Background()
	c := New(Config{ServerURL: s.srv.URL, Token: "tok", UserID: "u1"})

	item, err := c.Item(ctx, "i7")
	if err != nil || len(item.People) != 1 || item.People[0].Role != "保罗" {
		t.Fatalf("Item people = %+v, %v", item.People, err)
	}
	if url := c.PersonImageURL(item.People[0], 160); !strings.Contains(url, "/Items/p1/Images/Primary") || !strings.Contains(url, "tag=pt1") {
		t.Errorf("person image = %q", url)
	}
	similar, err := c.Similar(ctx, "i7", 8)
	if err != nil || len(similar) != 1 || similar[0].Name != "银翼杀手" {
		t.Fatalf("Similar = %+v, %v", similar, err)
	}
}

func TestPlaybackQualityAndTracks(t *testing.T) {
	s := newExtraServer(t)
	defer s.srv.Close()
	ctx := context.Background()
	c := New(Config{ServerURL: s.srv.URL, Token: "tok", UserID: "u1"})

	info, err := c.PlaybackWith(ctx, "i7", PlayOptions{
		Start: 30 * time.Second, Quality: QualityByID("720p-3"), AudioIndex: 2, SubtitleIndex: 5,
	})
	if err != nil {
		t.Fatalf("PlaybackWith: %v", err)
	}
	if s.query["max"] != "3e+06" && s.query["max"] != "3000000" || s.query["audio"] != "2" || s.query["sub"] != "5" {
		t.Fatalf("query = %v", s.query)
	}
	if info.PlaySessionID != "sess-2" || len(info.Sources) != 1 {
		t.Fatalf("info = %+v", info)
	}
	src := info.Sources[0]
	if len(src.MediaStreams) != 5 {
		t.Fatalf("streams = %+v", src.MediaStreams)
	}

	// A cap below the file's bitrate asks for the transcode.
	url, method := c.PlayURL("i7", src, PlayOptions{Quality: QualityByID("720p-3")})
	if !strings.Contains(url, "master.m3u8") || !strings.Contains(url, "api_key=tok") || method != PlayTranscode {
		t.Fatalf("transcode url = %q %q", url, method)
	}
	// The file as it is plays as it is.
	url, method = c.PlayURL("i7", src, PlayOptions{})
	if !strings.Contains(url, "/videos/i7/stream") || method != PlayDirectStream {
		t.Fatalf("direct url = %q %q", url, method)
	}
	if strings.Count(url, "api_key=") != 1 {
		t.Fatalf("token added twice: %q", url)
	}

	sub := c.SubtitleURL("i7", "ms1", 5)
	if !strings.Contains(sub, "/Videos/i7/ms1/Subtitles/5/Stream.srt") {
		t.Fatalf("subtitle url = %q", sub)
	}
	data, err := c.Fetch(ctx, sub)
	if err != nil || !strings.Contains(string(data), "你好") {
		t.Fatalf("Fetch subtitle = %q, %v", data, err)
	}
}

func TestPlaybackWithoutSource(t *testing.T) {
	s := newExtraServer(t)
	defer s.srv.Close()
	c := New(Config{ServerURL: s.srv.URL, Token: "tok", UserID: "u1"})
	_, err := c.PlaybackWith(context.Background(), "missing", PlayOptions{})
	if err == nil {
		t.Fatal("PlaybackWith on an unknown item succeeded")
	}
}

func TestQualityByID(t *testing.T) {
	if q := QualityByID("720p-3"); q.Bitrate != 3_000_000 || q.Height != 720 {
		t.Fatalf("quality = %+v", q)
	}
	if q := QualityByID("nope"); q.ID != Qualities[0].ID {
		t.Fatalf("unknown quality = %+v", q)
	}
}

func TestNormalizeAndDeviceID(t *testing.T) {
	a := deviceID(Config{ServerURL: "http://emby.lan:8096"})
	b := deviceID(Config{ServerURL: "http://emby.lan:8096"})
	c := deviceID(Config{ServerURL: "http://other.lan:8096"})
	if a != b || a == c {
		t.Fatalf("device ids %q %q %q", a, b, c)
	}
	if !strings.HasPrefix(a, "mydouyin-emby-") {
		t.Fatalf("device id = %q", a)
	}
}
