package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"douyin/internal/atomicfile"
)

var localMediaExts = map[string]bool{
	".mp4": true, ".mkv": true, ".mov": true, ".avi": true, ".webm": true, ".m4v": true, ".ts": true,
	".mp3": true, ".flac": true, ".wav": true, ".aac": true, ".m4a": true, ".ogg": true,
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true,
	".srt": true, ".ass": true, ".vtt": true,
}

type localMediaEntry struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	URI         string `json:"uri"`
	DisplayName string `json:"displayName,omitempty"`
	Kind        string `json:"kind"` // folder or file
	AddedAt     int64  `json:"addedAt"`
}

type localMediaStore struct {
	mu    sync.Mutex
	path  string
	items []localMediaEntry
}

var localMediaStores sync.Map

func (c *Core) localMediaStore() *localMediaStore {
	path := ""
	if c.env != nil && strings.TrimSpace(c.env.profileDir) != "" {
		path = filepath.Join(c.env.profileDir, "hub-local-items.json")
	}
	key := path
	if key == "" {
		key = "local-memory:" + c.env.cacheDir
	}
	v, _ := localMediaStores.LoadOrStore(key, &localMediaStore{path: path})
	s := v.(*localMediaStore)
	s.mu.Lock()
	defer s.mu.Unlock()
	if path != "" && s.items == nil {
		if raw, err := os.ReadFile(path); err == nil && len(raw) > 0 {
			_ = json.Unmarshal(raw, &s.items)
		}
	}
	return s
}

func (s *localMediaStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	raw, err := json.Marshal(s.items)
	if err != nil {
		return err
	}
	return atomicfile.Write(s.path, raw, 0o600)
}

func (c *Core) localMediaHTTP(r *http.Request) (any, error) {
	s := c.localMediaStore()
	switch r.Method {
	case http.MethodPost:
		var req localMediaEntry
		if err := decodeBody(r, &req); err != nil {
			return nil, err
		}
		req.URI = strings.TrimSpace(req.URI)
		if req.URI == "" {
			return nil, errBadRequest("缺少本地 URI")
		}
		if req.Kind == "" {
			req.Kind = "folder"
		}
		if req.Kind != "folder" && req.Kind != "file" {
			return nil, errBadRequest("kind 仅支持 folder 或 file")
		}
		sum := sha256.Sum256([]byte(req.URI))
		req.ID = hex.EncodeToString(sum[:8])
		if req.Title == "" {
			req.Title = req.DisplayName
		}
		req.AddedAt = time.Now().UnixMilli()
		s.mu.Lock()
		defer s.mu.Unlock()
		found := false
		for i := range s.items {
			if s.items[i].ID == req.ID {
				s.items[i] = req
				found = true
				break
			}
		}
		if !found {
			s.items = append(s.items, req)
		}
		return req, s.saveLocked()
	case http.MethodDelete:
		id := r.URL.Query().Get("id")
		if id == "" {
			return nil, errBadRequest("缺少 id")
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		out := s.items[:0]
		for _, it := range s.items {
			if it.ID != id {
				out = append(out, it)
			}
		}
		s.items = out
		return map[string]bool{"ok": true}, s.saveLocked()
	default:
		s.mu.Lock()
		defer s.mu.Unlock()
		return append([]localMediaEntry(nil), s.items...), nil
	}
}

// scanLocalHTTP scans a previously registered file:// folder. Platform content
// URIs (Android content://, iOS security-scoped bookmarks) need their platform
// file APIs and are rejected here rather than guessed.
func (c *Core) scanLocalHTTP(r *http.Request) (any, error) {
	if r.Method != http.MethodPost {
		return nil, errBadRequest("仅支持 POST")
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	s := c.localMediaStore()
	s.mu.Lock()
	var folder *localMediaEntry
	for i := range s.items {
		if s.items[i].ID == req.ID && s.items[i].Kind == "folder" {
			folder = &s.items[i]
			break
		}
	}
	if folder == nil {
		s.mu.Unlock()
		return nil, errBadRequest("未找到本地文件夹")
	}
	sourceURI := folder.URI
	s.mu.Unlock()

	u, err := url.Parse(sourceURI)
	if err != nil || u.Scheme != "file" {
		return nil, errBadRequest("当前仅支持 file:// 文件夹，平台 content URI 需要原生文件 API")
	}
	root := u.Path
	if runtime.GOOS == "windows" && len(root) >= 3 && root[0] == '/' && root[2] == ':' {
		root = root[1:]
	}
	root = filepath.FromSlash(root)
	var found []localMediaEntry
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && path != root {
				return fs.SkipDir
			}
			return nil
		}
		if len(found) >= 2000 {
			return fs.SkipAll
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if !localMediaExts[ext] || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		sum := sha256.Sum256([]byte(path))
		fileURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
		found = append(found, localMediaEntry{
			ID: hex.EncodeToString(sum[:8]), Title: strings.TrimSuffix(d.Name(), ext),
			URI: fileURL, DisplayName: d.Name(), Kind: "file", AddedAt: time.Now().UnixMilli(),
		})
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing := make(map[string]bool, len(s.items))
	for _, it := range s.items {
		existing[it.ID] = true
	}
	added := 0
	for _, it := range found {
		if existing[it.ID] {
			continue
		}
		s.items = append(s.items, it)
		added++
	}
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "scanned": len(found), "added": added}, nil
}

// localPlayHTTP returns a local-only PlaySession. It never sends the URI to a
// remote service and never resolves it as an HTTP stream.
func (c *Core) localPlayHTTP(r *http.Request) (any, error) {
	if r.Method != http.MethodPost {
		return nil, errBadRequest("仅支持 POST")
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	s := c.localMediaStore()
	s.mu.Lock()
	defer s.mu.Unlock()
	var item *localMediaEntry
	for i := range s.items {
		if s.items[i].ID == req.ID && s.items[i].Kind == "file" {
			item = &s.items[i]
			break
		}
	}
	if item == nil {
		return nil, errBadRequest("未找到本地文件")
	}
	return PlaySession{
		SessionID:  "local-" + item.ID,
		Source:     Mode("emby"),
		ID:         item.ID,
		Title:      pluginFirstNonEmptyLocal(item.Title, item.DisplayName, item.ID),
		StreamType: "local",
		LocalURI:   item.URI,
		IsLive:     false,
	}, nil
}

func pluginFirstNonEmptyLocal(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
