package core

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func hubLocalTestFileURI(path string) string {
	path = filepath.ToSlash(path)
	if runtime.GOOS == "windows" {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

func hubLocalTestCore(t *testing.T) *Core {
	t.Helper()
	c := &Core{env: &env{profileDir: t.TempDir(), cacheDir: t.TempDir()}}
	t.Cleanup(func() { localMediaStores.Delete(filepath.Join(c.env.profileDir, "hub-local-items.json")) })
	return c
}

func hubLocalTestRequest(t *testing.T, method string, body any) *http.Request {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return httptest.NewRequest(method, "/", bytes.NewReader(raw))
}

func hubLocalTestPut(t *testing.T, c *Core, uri, kind string) localMediaEntry {
	t.Helper()
	out, err := c.localMediaHTTP(hubLocalTestRequest(t, http.MethodPost, localMediaEntry{URI: uri, Kind: kind}))
	if err != nil {
		t.Fatal(err)
	}
	return out.(localMediaEntry)
}

func hubLocalTestList(t *testing.T, c *Core) []localMediaEntry {
	t.Helper()
	out, err := c.localMediaHTTP(hubLocalTestRequest(t, http.MethodGet, nil))
	if err != nil {
		t.Fatal(err)
	}
	return out.([]localMediaEntry)
}

func hubLocalTestScan(t *testing.T, c *Core, id string) int {
	t.Helper()
	out, err := c.scanLocalHTTP(hubLocalTestRequest(t, http.MethodPost, map[string]string{"id": id}))
	if err != nil {
		t.Fatal(err)
	}
	return out.(map[string]any)["added"].(int)
}

func hubLocalTestSeed(t *testing.T, c *Core, entries []localMediaEntry) {
	t.Helper()
	raw, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.env.profileDir, "hub-local-items.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestHubLocalURIRejectsNonLocalAndRelativeSources(t *testing.T) {
	invalid := []string{
		"", "https://example.invalid/movie.mp4", "http://127.0.0.1/movie.mp4",
		"file://server.example/movie.mp4", "file://localhost:123/movie.mp4",
		"file://user@localhost/movie.mp4", "file:relative.mp4", "relative/movie.mp4",
		"file://localhost", "file:///invalid%escape",
		"file:////server/share/movie.mp4", "file:///tmp/movie.mp4?download=1",
		"file:///tmp/movie.mp4#fragment", "file:///tmp/movie%00.mp4",
		"content:opaque", "content:///media/1",
	}
	if runtime.GOOS == "windows" {
		invalid = append(invalid, "file:///C:relative.mp4", "file://C:/movie.mp4", "file:///rooted-without-drive.mp4")
	}
	for _, uri := range invalid {
		t.Run(uri, func(t *testing.T) {
			c := hubLocalTestCore(t)
			if _, err := c.localMediaHTTP(hubLocalTestRequest(t, http.MethodPost, localMediaEntry{URI: uri, Kind: "file"})); err == nil {
				t.Fatalf("accepted non-local or invalid URI %q", uri)
			}
			if len(hubLocalTestList(t, c)) != 0 {
				t.Fatal("rejected import changed the library")
			}
		})
	}
}

func TestHubLocalURIKeepsContentProviderContract(t *testing.T) {
	for _, uri := range []string{
		"content://media/external/video/media/42",
		"content://com.android.externalstorage.documents/tree/primary%3AMovies/document/primary%3AMovies%2Fmovie.mp4?access=local",
		"content://10@media/external/video/media/42",
	} {
		t.Run(uri, func(t *testing.T) {
			c := hubLocalTestCore(t)
			item := hubLocalTestPut(t, c, uri, "file")
			out, err := c.localPlayHTTP(hubLocalTestRequest(t, http.MethodPost, map[string]string{"id": item.ID}))
			if err != nil {
				t.Fatal(err)
			}
			session := out.(PlaySession)
			if session.LocalURI != uri || session.StreamURL != "" || session.StreamType != "local" {
				t.Fatalf("provider URI changed: %+v", session)
			}
			folder := hubLocalTestPut(t, c, uri, "folder")
			if _, err := c.scanLocalHTTP(hubLocalTestRequest(t, http.MethodPost, map[string]string{"id": folder.ID})); err == nil {
				t.Fatal("platform content URI was scanned as a host filesystem path")
			}
		})
	}
}

func TestHubLocalURIFilePathAliasesHaveOneIdentity(t *testing.T) {
	c := hubLocalTestCore(t)
	fileURI := hubLocalTestFileURI(filepath.Join(t.TempDir(), "movie name.mp4"))
	original := hubLocalTestPut(t, c, fileURI, "file")
	alias, _ := url.Parse(fileURI)
	alias.Path = strings.TrimSuffix(alias.Path, "movie name.mp4") + "unused/../movie name.mp4"
	alias.OmitHost = true // file:/absolute/path is equivalent to file:///absolute/path
	alias.RawPath = ""
	got := hubLocalTestPut(t, c, alias.String(), "file")
	if got.URI != fileURI || got.ID != original.ID || len(hubLocalTestList(t, c)) != 1 {
		t.Fatalf("equivalent path created a new identity: %+v", got)
	}
}

func TestHubLocalURIScanAndManualImportShareIdentity(t *testing.T) {
	for _, manualFirst := range []bool{false, true} {
		name := "scan-first"
		if manualFirst {
			name = "manual-first"
		}
		t.Run(name, func(t *testing.T) {
			c := hubLocalTestCore(t)
			dir := t.TempDir()
			file := filepath.Join(dir, "movie name #1.MP4")
			if err := os.WriteFile(file, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			fileURI := hubLocalTestFileURI(file)
			folder := hubLocalTestPut(t, c, hubLocalTestFileURI(dir), "folder")
			wantAdded := 1
			var originalID string
			if manualFirst {
				originalID = hubLocalTestPut(t, c, fileURI, "file").ID
				wantAdded = 0
			}
			if added := hubLocalTestScan(t, c, folder.ID); added != wantAdded {
				t.Fatalf("scan added %d, want %d", added, wantAdded)
			}
			for _, item := range hubLocalTestList(t, c) {
				if item.Kind != "file" {
					continue
				}
				u, err := url.Parse(item.URI)
				if err != nil || u.Host != "" || item.URI != fileURI {
					t.Fatalf("scan URI %q does not round-trip to %q", item.URI, fileURI)
				}
				if originalID == "" {
					originalID = item.ID
				}
			}
			alias, _ := url.Parse(fileURI)
			alias.Host = "LOCALHOST"
			item := hubLocalTestPut(t, c, alias.String(), "file")
			if item.ID != originalID || item.URI != fileURI {
				t.Fatalf("localhost alias changed identity: %+v, want %q", item, originalID)
			}
			if runtime.GOOS == "windows" {
				if got := hubLocalTestPut(t, c, strings.ToLower(fileURI), "file"); got.ID != originalID {
					t.Fatal("Windows path case changed the existing ID")
				}
			}
			if got := hubLocalTestList(t, c); len(got) != 2 {
				t.Fatalf("same file imported more than once: %+v", got)
			}
			if added := hubLocalTestScan(t, c, folder.ID); added != 0 {
				t.Fatalf("repeat scan added %d files", added)
			}
		})
	}
}

func TestHubLocalURIPreservesLegacyScanID(t *testing.T) {
	c := hubLocalTestCore(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "legacy.mp4")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(file))
	legacyID := hex.EncodeToString(sum[:8])
	legacyURI := (&url.URL{Scheme: "file", Path: filepath.ToSlash(file)}).String()
	hubLocalTestSeed(t, c, []localMediaEntry{{ID: legacyID, URI: legacyURI, Kind: "file", Title: "kept", AddedAt: 123}})
	fileURI := hubLocalTestFileURI(file)
	out, err := c.localPlayHTTP(hubLocalTestRequest(t, http.MethodPost, map[string]string{"id": legacyID}))
	if err != nil || out.(PlaySession).LocalURI != fileURI {
		t.Fatalf("legacy playback not repaired: %+v, %v", out, err)
	}
	folder := hubLocalTestPut(t, c, hubLocalTestFileURI(dir), "folder")
	if added := hubLocalTestScan(t, c, folder.ID); added != 0 {
		t.Fatalf("scan duplicated legacy entry: %d", added)
	}
	item := hubLocalTestPut(t, c, fileURI, "file")
	if item.ID != legacyID || item.AddedAt != 123 {
		t.Fatalf("legacy ID or creation time changed: %+v", item)
	}
	if got := hubLocalTestList(t, c); len(got) != 2 {
		t.Fatalf("legacy entry duplicated: %+v", got)
	}
}

func TestHubLocalURIRejectsUnsafePersistedEntries(t *testing.T) {
	for _, uri := range []string{"https://example.invalid/movie.mp4", "file://server.example/movie.mp4", "file:relative.mp4"} {
		t.Run(uri, func(t *testing.T) {
			c := hubLocalTestCore(t)
			hubLocalTestSeed(t, c, []localMediaEntry{{ID: "file", URI: uri, Kind: "file"}, {ID: "folder", URI: uri, Kind: "folder"}})
			if _, err := c.localPlayHTTP(hubLocalTestRequest(t, http.MethodPost, map[string]string{"id": "file"})); err == nil {
				t.Fatal("unsafe stored entry became a local play session")
			}
			if _, err := c.scanLocalHTTP(hubLocalTestRequest(t, http.MethodPost, map[string]string{"id": "folder"})); err == nil {
				t.Fatal("unsafe stored folder was scanned")
			}
		})
	}
}

func TestHubLocalURIKeepsExistingDuplicateIDs(t *testing.T) {
	c := hubLocalTestCore(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "duplicate.mp4")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	uri := hubLocalTestFileURI(file)
	hubLocalTestSeed(t, c, []localMediaEntry{
		{ID: "manual-old", URI: uri, Kind: "file", Title: "manual", AddedAt: 11},
		{ID: "scan-old", URI: uri, Kind: "file", Title: "scan", AddedAt: 22},
	})
	if got := hubLocalTestPut(t, c, uri, "file"); got.ID != "manual-old" {
		t.Fatalf("updated import lost its old ID: %+v", got)
	}
	folder := hubLocalTestPut(t, c, hubLocalTestFileURI(dir), "folder")
	if added := hubLocalTestScan(t, c, folder.ID); added != 0 {
		t.Fatalf("scan created another duplicate: %d", added)
	}
	items := hubLocalTestList(t, c)
	if len(items) != 3 || items[1].ID != "scan-old" || items[1].Title != "scan" || items[1].AddedAt != 22 {
		t.Fatalf("existing duplicate was destructively migrated: %+v", items)
	}
	for _, id := range []string{"manual-old", "scan-old"} {
		out, err := c.localPlayHTTP(hubLocalTestRequest(t, http.MethodPost, map[string]string{"id": id}))
		if err != nil || out.(PlaySession).ID != id || out.(PlaySession).LocalURI != uri {
			t.Fatalf("old reference %q no longer plays: %+v, %v", id, out, err)
		}
	}
}
