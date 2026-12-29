package core

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
)

type cacheClearResult struct {
	OK           bool   `json:"ok"`
	Source       string `json:"source"`
	Kind         string `json:"kind"`
	RemovedFiles int    `json:"removedFiles"`
	RemovedBytes int64  `json:"removedBytes"`
}

// clearHubCacheHTTP is deliberately whitelist-only. Callers cannot pass a path;
// only the Emby cover cache is clearable from a mobile client.
func (c *Core) clearHubCacheHTTP(r *http.Request) (any, error) {
	if r.Method != http.MethodPost {
		return nil, errBadRequest("仅支持 POST")
	}
	var req struct {
		Source string `json:"source"`
		Kind   string `json:"kind"`
	}
	if err := decodeBody(r, &req); err != nil {
		return nil, err
	}
	if req.Source != "emby" || req.Kind != "covers" {
		return nil, errBadRequest("仅支持 source=emby, kind=covers")
	}
	if c.env == nil || c.env.cacheDir == "" {
		return nil, errors.New("cacheDir unavailable")
	}
	dir := filepath.Join(c.env.cacheDir, "plugin-covers", "emby")
	res := cacheClearResult{OK: true, Source: req.Source, Kind: req.Kind}
	if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return fs.SkipDir
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil {
			res.RemovedFiles++
			res.RemovedBytes += info.Size()
		}
		return nil
	}); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err := os.RemoveAll(dir); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return res, nil
}
