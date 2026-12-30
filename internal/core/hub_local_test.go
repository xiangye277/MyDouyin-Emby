package core

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func embyHubCall(t *testing.T, c *Core, method, path string, body, out any) {
	t.Helper()
	if status := call(t, c, method, path, body, out); status != http.StatusOK {
		t.Fatalf("%s %s returned %d, want 200", method, strings.SplitN(path, "?", 2)[0], status)
	}
}

func TestHubLocalItemsPutListDelete(t *testing.T) {
	c := startEmbyTestCore(t, Config{})
	const path = "/api/v1/hub/local/items"
	var first localMediaEntry
	embyHubCall(t, c, "POST", path, map[string]any{"uri": "content://media/folder/1", "title": "电影", "kind": "folder"}, &first)
	if first.ID == "" || first.Title != "电影" {
		t.Fatalf("first = %+v", first)
	}
	embyHubCall(t, c, "POST", path, map[string]any{"uri": "content://media/folder/1", "title": "电影 2", "kind": "folder"}, &first)
	var items []localMediaEntry
	embyHubCall(t, c, "GET", path, nil, &items)
	if len(items) != 1 || items[0].Title != "电影 2" {
		t.Fatalf("items = %+v; want one updated item", items)
	}
	embyHubCall(t, c, "DELETE", path+"?id="+items[0].ID, nil, nil)
	items = nil
	embyHubCall(t, c, "GET", path, nil, &items)
	if len(items) != 0 {
		t.Fatalf("items after delete = %+v", items)
	}
}

func TestLocalPlaySessionUsesLocalURI(t *testing.T) {
	c := startEmbyTestCore(t, Config{})
	fileURI := hubLocalTestFileURI(filepath.Join(t.TempDir(), "movie.mp4"))
	var file localMediaEntry
	embyHubCall(t, c, "POST", "/api/v1/hub/local/items", map[string]any{
		"uri": fileURI, "title": "本地电影", "kind": "file",
	}, &file)
	var session PlaySession
	embyHubCall(t, c, "POST", "/api/v1/play/local", map[string]any{"id": file.ID}, &session)
	if session.StreamType != "local" || session.LocalURI != fileURI || session.StreamURL != "" {
		t.Fatalf("session = %+v", session)
	}
	var folder localMediaEntry
	embyHubCall(t, c, "POST", "/api/v1/hub/local/items", map[string]any{
		"uri": hubLocalTestFileURI(t.TempDir()), "title": "文件夹", "kind": "folder",
	}, &folder)
	if _, err := c.localPlayHTTP(httptest.NewRequest(http.MethodPost, "/api/v1/play/local", strings.NewReader(`{"id":"`+folder.ID+`"}`))); err == nil {
		t.Fatal("folder must not be playable")
	}
}
