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

type localMediaLocation struct {
	uri  string
	key  string
	path string // empty for platform content URIs
}

func localMediaDrive(volume string) bool {
	return len(volume) == 2 && volume[1] == ':' &&
		((volume[0] >= 'A' && volume[0] <= 'Z') || (volume[0] >= 'a' && volume[0] <= 'z'))
}

// localMediaFileLocation is shared by registration and scanning. A Windows
// drive belongs in the URL path (/C:/...), never in its authority (file://C:/).
func localMediaFileLocation(path string) (localMediaLocation, error) {
	if !filepath.IsAbs(path) || strings.HasPrefix(filepath.ToSlash(path), "//") || strings.ContainsAny(path, "\x00\r\n") {
		return localMediaLocation{}, errBadRequest("本地文件需要绝对路径，不支持网络共享或设备路径")
	}
	if runtime.GOOS == "windows" && !localMediaDrive(filepath.VolumeName(path)) {
		return localMediaLocation{}, errBadRequest("本地文件需要包含盘符的绝对路径")
	}
	path = filepath.Clean(path)
	urlPath := filepath.ToSlash(path)
	if runtime.GOOS == "windows" {
		urlPath = strings.ToUpper(urlPath[:1]) + urlPath[1:]
		path = filepath.FromSlash(urlPath)
		urlPath = "/" + urlPath
	}
	uri := (&url.URL{Scheme: "file", Path: urlPath}).String()
	key := uri
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	return localMediaLocation{uri: uri, key: key, path: path}, nil
}

func parseLocalMediaURI(raw string, stored bool) (localMediaLocation, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || raw == "" || strings.ContainsAny(u.Path, "\x00\r\n") {
		return localMediaLocation{}, errBadRequest("无效的本地 URI")
	}
	switch u.Scheme {
	case "content":
		if u.Opaque != "" || u.Host == "" {
			return localMediaLocation{}, errBadRequest("content URI 缺少平台提供方")
		}
		// SAF document IDs, escaped slashes, multi-user authorities and queries
		// belong to the provider. Do not treat them as filesystem paths.
		return localMediaLocation{uri: raw, key: raw}, nil
	case "file":
		if u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return localMediaLocation{}, errBadRequest("无效的本地 file URI")
		}
		// Previous Windows scans wrote file://C:/... . Repair only persisted
		// entries, keeping their IDs; newly submitted remote authorities fail.
		if stored && runtime.GOOS == "windows" && localMediaDrive(u.Host) && strings.HasPrefix(u.Path, "/") {
			u.Path = "/" + u.Host + u.Path
			u.Host = ""
		}
		if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
			return localMediaLocation{}, errBadRequest("本地 file URI 不支持远程主机")
		}
		path := u.Path
		if runtime.GOOS == "windows" && len(path) >= 3 && path[0] == '/' && localMediaDrive(path[1:3]) {
			path = path[1:]
		}
		return localMediaFileLocation(filepath.FromSlash(path))
	default:
		return localMediaLocation{}, errBadRequest("本地 URI 仅支持 file 或平台 content")
	}
}

func localMediaID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:8])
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
			for i := range s.items {
				if location, err := parseLocalMediaURI(s.items[i].URI, true); err == nil {
					s.items[i].URI = location.uri
				}
			}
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
		location, err := parseLocalMediaURI(req.URI, false)
		if err != nil {
			return nil, err
		}
		req.URI = location.uri
		if req.Kind == "" {
			req.Kind = "folder"
		}
		if req.Kind != "folder" && req.Kind != "file" {
			return nil, errBadRequest("kind 仅支持 folder 或 file")
		}
		req.ID = localMediaID(location.key)
		if req.Title == "" {
			req.Title = req.DisplayName
		}
		req.AddedAt = time.Now().UnixMilli()
		s.mu.Lock()
		defer s.mu.Unlock()
		found := false
		for i := range s.items {
			previous, err := parseLocalMediaURI(s.items[i].URI, true)
			if err == nil && previous.key == location.key {
				// Legacy scans hashed the OS path rather than the URI. Keep an
				// existing ID so previously issued playback references still work.
				if s.items[i].ID != "" {
					req.ID = s.items[i].ID
				}
				req.AddedAt = s.items[i].AddedAt
				if req.Title == "" {
					req.Title = s.items[i].Title
				}
				if req.DisplayName == "" {
					req.DisplayName = s.items[i].DisplayName
				}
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

	location, err := parseLocalMediaURI(sourceURI, true)
	if err != nil {
		return nil, err
	}
	if location.path == "" {
		return nil, errBadRequest("当前仅支持 file:// 文件夹，平台 content URI 需要原生文件 API")
	}
	root := location.path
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
		file, err := localMediaFileLocation(path)
		if err != nil {
			return err
		}
		found = append(found, localMediaEntry{
			ID: localMediaID(file.key), Title: strings.TrimSuffix(d.Name(), ext),
			URI: file.uri, DisplayName: d.Name(), Kind: "file", AddedAt: time.Now().UnixMilli(),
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
		if location, err := parseLocalMediaURI(it.URI, true); err == nil {
			existing[location.key] = true
		}
	}
	added := 0
	for _, it := range found {
		location, _ := parseLocalMediaURI(it.URI, false) // produced by localMediaFileLocation above
		if existing[location.key] {
			continue
		}
		s.items = append(s.items, it)
		existing[location.key] = true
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
	location, err := parseLocalMediaURI(item.URI, true)
	if err != nil {
		return nil, err
	}
	return PlaySession{
		SessionID:  "local-" + item.ID,
		Source:     Mode("emby"),
		ID:         item.ID,
		Title:      pluginFirstNonEmptyLocal(item.Title, item.DisplayName, item.ID),
		StreamType: "local",
		LocalURI:   location.uri,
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
