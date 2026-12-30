package app

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *app) embyPickLocalFiles(p *pluginApp) {
	opts := mygo.OpenDialogOptions{Parent: a.win, Title: "选择本地媒体文件", Multiple: true}
	a.embyImportLocalFiles(p, func() ([]string, error) { return mygo.Dialog.Open(opts) })
}

// File selection and dropping share the same session-only list. Never invoke a
// system handler or add the selected paths to the plugin profile.
func (a *app) embyImportLocalFiles(p *pluginApp, selectFiles func() ([]string, error)) {
	if p.rexImportPicking || a.lv.picking {
		return
	}
	p.rexImportPicking = true
	go func() {
		paths, err := selectFiles()
		var files []localFile
		for _, path := range paths {
			if !embyLocalPath(path) || embyRexFileKind(path) == "文件" {
				continue
			}
			if info, e := os.Stat(path); e == nil && info.Mode().IsRegular() {
				files = append(files, localFile{path: filepath.Clean(path), mod: info.ModTime(), size: info.Size()})
			}
		}
		a.postTab(p, func() {
			if !a.pluginAlive(p) {
				return
			}
			p.rexImportPicking = false
			seen := make(map[string]bool, len(p.rexPickedFiles))
			for _, file := range p.rexPickedFiles {
				seen[embyLocalPathKey(file.path)] = true
			}
			for _, file := range files {
				key := embyLocalPathKey(file.path)
				if !seen[key] {
					seen[key] = true
					p.rexPickedFiles = append(p.rexPickedFiles, file)
				}
			}
			if err != nil || (len(paths) != 0 && len(files) == 0) {
				a.toast = "未读取到支持的本地媒体文件"
			} else if len(files) > 0 {
				p.rexLocalQuery = ""
			}
		})
	}()
}

func embyLocalPathKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

func embyLocalPath(path string) bool {
	// Neither a remote file share nor a Windows device path is a local import.
	return filepath.IsAbs(path) && !strings.HasPrefix(filepath.ToSlash(path), "//") && !strings.ContainsRune(path, 0)
}

// Old entries sometimes contain paths or URLs instead of human titles. Use
// only the leaf name for a path and never show a URL, query or internal ID.
func embyLocalTitle(fallback string, candidates ...string) string {
	for _, name := range candidates {
		name = strings.TrimSpace(name)
		if name == "" || strings.Contains(name, "://") || strings.ContainsAny(name, "?\r\n\x00") {
			continue
		}
		name = strings.ReplaceAll(name, `\`, "/")
		if strings.HasSuffix(name, "/") {
			continue
		}
		name = filepath.Base(name)
		if name != "" && name != "." && name != ".." && !strings.Contains(name, ":") {
			return name
		}
	}
	return fallback
}

type embyLocalImportEntry struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	URI         string `json:"uri"`
	DisplayName string `json:"displayName"`
	Kind        string `json:"kind"`
}

func embyLocalImportItems(a *app) []embyLocalImportEntry {
	dir := a.pluginProfileDir()
	if dir == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "hub-local-items.json"))
	if err != nil || len(raw) == 0 {
		return nil
	}
	var out []embyLocalImportEntry
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

func localFileURLPath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" || u.User != nil || (u.Host != "" && !strings.EqualFold(u.Host, "localhost")) {
		return ""
	}
	p := u.Path
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	p = filepath.FromSlash(p)
	if !embyLocalPath(p) {
		return ""
	}
	return filepath.Clean(p)
}

var embyLocalTabs = []string{"下载", "缓存管理", "导入"}

// Keep the legacy entry point on the same local-only rendering and playback rules.
func (a *app) pluginEmbyLocalView(c *ui.Context, p *pluginApp) {
	a.pluginEmbyRexLocalView(c, p)
}

func clearEmbyCoverCache(cacheDir, pluginID string) bool {
	if strings.TrimSpace(cacheDir) == "" || strings.TrimSpace(pluginID) == "" {
		return false
	}
	if pluginID == "emby" {
		return clearEmbyImageCache(cacheDir) == nil
	}
	return os.RemoveAll(filepath.Join(cacheDir, "plugin-covers", sanitizePluginFileID(pluginID))) == nil
}

func embyCoverCacheUsage(cacheDir, pluginID string) (count int, size int64) {
	if strings.TrimSpace(cacheDir) == "" || strings.TrimSpace(pluginID) == "" {
		return 0, 0
	}
	if pluginID == "emby" {
		return embyImageCacheUsage(cacheDir)
	}
	root := filepath.Join(cacheDir, "plugin-covers", sanitizePluginFileID(pluginID))
	_ = filepath.WalkDir(root, func(_ string, entry os.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				count++
				size += info.Size()
			}
		}
		return nil
	})
	return count, size
}
