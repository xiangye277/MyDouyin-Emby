package media

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func hlsKindProxy(t *testing.T, source string, client *http.Client) string {
	t.Helper()
	p := &streamProxy{routes: map[string]*proxyRoute{}, client: client}
	u, release, err := p.registerOptions(context.Background(), source, StreamOptions{
		Headers: map[string]string{"X-Fixture": "present"}, passthrough: true,
	}, true)
	if err != nil {
		if p.srv != nil {
			_ = p.srv.Close()
		}
		t.Fatal(err)
	}
	t.Cleanup(func() {
		release()
		_ = p.srv.Close()
	})
	return u
}

func hlsKindGet(t *testing.T, rawURL string) (int, string, string) {
	t.Helper()
	resp, err := http.Get(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header.Get("Content-Type"), string(body)
}

func hlsKindURI(t *testing.T, playlist string) string {
	t.Helper()
	for _, line := range strings.Split(playlist, "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "http://") {
			return line
		}
	}
	t.Fatal("playlist did not contain a rewritten local URI")
	return ""
}

// Root sniffing already recognizes extensionless octet-stream manifests. Keep
// that knowledge after the one-shot preflight cache and in nested manifests,
// including a redirect whose final path determines relative segment URLs.
func TestHLSKindExtensionlessRefreshAndRedirect(t *testing.T) {
	for _, root := range []string{"/master.m3u8", "/master"} {
		t.Run(root, func(t *testing.T) {
			var roots, segments atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Fixture") != "present" {
					http.Error(w, "missing fixture header", http.StatusForbidden)
					return
				}
				w.Header().Set("Content-Type", "application/octet-stream")
				switch r.URL.Path {
				case root:
					roots.Add(1)
					io.WriteString(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\n/variant\n")
				case "/variant":
					http.Redirect(w, r, "/nested/variant", http.StatusFound)
				case "/nested/variant":
					io.WriteString(w, "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1,\nsegment\n#EXT-X-ENDLIST\n")
				case "/nested/segment":
					segments.Add(1)
					io.WriteString(w, "fixture-media-bytes")
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			u := hlsKindProxy(t, srv.URL+root, srv.Client())
			for range 3 { // cached initial load, then two genuine refreshes
				status, mime, master := hlsKindGet(t, u)
				if status != http.StatusOK || mime != "application/vnd.apple.mpegurl" {
					t.Fatalf("root status=%d MIME=%q", status, mime)
				}
				variant := hlsKindURI(t, master)
				parsed, _ := url.Parse(variant)
				if !isPlaylistLeaf(parsed.Path) {
					t.Error("master lost the variant's playlist kind")
				}
				status, mime, child := hlsKindGet(t, variant)
				if status != http.StatusOK || mime != "application/vnd.apple.mpegurl" {
					t.Fatalf("child status=%d MIME=%q", status, mime)
				}
				status, mime, body := hlsKindGet(t, hlsKindURI(t, child))
				if status != http.StatusOK || mime != "application/octet-stream" || body != "fixture-media-bytes" {
					t.Fatal("relative segment did not retain its final redirected base, headers and bytes")
				}
			}
			if roots.Load() < 3 || segments.Load() != 3 {
				t.Fatal("test did not exercise uncached root loads and segments")
			}
		})
	}
}

func TestHLSKindSemanticTagsAndOrdinarySegments(t *testing.T) {
	base, _ := url.Parse("https://fixture.example/master.m3u8")
	route := &proxyRoute{sourceHost: base.Hostname()}
	for _, tc := range []struct {
		name, text string
		playlist   bool
	}{
		{"variant", "#EXT-X-STREAM-INF:BANDWIDTH=1\nvariant\n", true},
		{"misleading variant suffix", "#EXT-X-STREAM-INF:BANDWIDTH=1\nvariant.ts\n", true},
		{"audio rendition", "#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"a\",URI=\"audio\"\n", true},
		{"iframe rendition", "#EXT-X-I-FRAME-STREAM-INF:BANDWIDTH=1,URI=\"iframe\"\n", true},
		{"rendition report", "#EXT-X-RENDITION-REPORT:URI=\"report\"\n", true},
		{"initialization bytes", "#EXT-X-MAP:URI=\"init\"\n", false},
		{"ordinary extensionless segment", "#EXTINF:1,\nsegment\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := route.rewriteM3U8("#EXTM3U\n"+tc.text, base, "127.0.0.1:1234", "fixture-route")
			var raw string
			if match := m3u8URIAttr.FindStringSubmatch(text); len(match) > 1 {
				raw = match[1]
			} else {
				raw = hlsKindURI(t, text)
			}
			u, err := url.Parse(raw)
			if err != nil || isPlaylistLeaf(u.Path) != tc.playlist {
				t.Fatalf("semantic playlist kind=%v, want %v", err == nil && isPlaylistLeaf(u.Path), tc.playlist)
			}
		})
	}

	// Do not implement this by sniffing every segment for #EXTM3U. An ordinary
	// opaque resource keeps its bytes, even if they resemble a playlist header.
	const payload = "#EXTM3U\nopaque-segment-fixture\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		if r.URL.Path == "/master.m3u8" {
			io.WriteString(w, "#EXTM3U\n#EXTINF:1,\nsegment\n#EXT-X-ENDLIST\n")
		} else {
			io.WriteString(w, payload)
		}
	}))
	defer srv.Close()
	u := hlsKindProxy(t, srv.URL+"/master.m3u8", srv.Client())
	_, _, master := hlsKindGet(t, u)
	status, mime, got := hlsKindGet(t, hlsKindURI(t, master))
	if status != http.StatusOK || mime != "application/octet-stream" || got != payload {
		t.Fatal("ordinary segment was misclassified or modified")
	}
}

func TestHLSKindRejectsInvalidOrOversizedManifests(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"html", "<html>fixture-private-content</html>"},
		{"not an EXTM3U tag", "#EXTM3UX\nfixture-private-content\n"},
		{"oversized", "#EXTM3U\n" + strings.Repeat("#", maxPlaylistBytes+1)},
	} {
		for _, where := range []string{"child", "declared-child.m3u8", "root-refresh"} {
			t.Run(tc.name+"/"+where, func(t *testing.T) {
				var roots atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/octet-stream")
					if r.URL.Path == "/root" && (roots.Add(1) == 1 || where != "root-refresh") {
						io.WriteString(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\n"+where+"\n")
						return
					}
					io.WriteString(w, tc.body)
				}))
				defer srv.Close()
				u := hlsKindProxy(t, srv.URL+"/root", srv.Client())
				_, _, initial := hlsKindGet(t, u) // consume preflight cache
				if where != "root-refresh" {
					u = hlsKindURI(t, initial)
				}
				status, _, body := hlsKindGet(t, u)
				if status != http.StatusBadGateway || len(body) > 128 || strings.Contains(body, "fixture-private-content") {
					t.Fatalf("invalid manifest must fail boundedly without echoing its body: status=%d bytes=%d", status, len(body))
				}
			})
		}
	}
}

func TestHLSKindRetainsUpstreamFailureStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		if r.URL.Path == "/root.m3u8" {
			io.WriteString(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nchild\n")
			return
		}
		http.Error(w, "fixture forbidden", http.StatusForbidden)
	}))
	defer srv.Close()
	u := hlsKindProxy(t, srv.URL+"/root.m3u8", srv.Client())
	_, _, root := hlsKindGet(t, u)
	status, _, _ := hlsKindGet(t, hlsKindURI(t, root))
	if status != http.StatusForbidden {
		t.Fatalf("upstream 403 became status=%d", status)
	}
}
