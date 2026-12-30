package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	embyImageCacheTTL           = 7 * 24 * time.Hour
	embyImageCacheMaxBytes      = 256 << 20
	embyImageCacheMaxFiles      = 512
	embyImageCacheMaxEntryBytes = 12 << 20
	embyImageCacheHeaderSize    = 16
	embyImageCacheMagic         = "EMBYIMG2"
	embyImagePictureKeep        = 96
	embyImagePictureBudget      = 64 << 20
)

// Emby opts in without changing another site's image identity, disk policy or
// scheduling. The old <=640 cache is not also written. The full source URL,
// including authorization parameters, is hashed; rotating a token intentionally
// produces a cold cache rather than sharing artwork across authorization scopes.
func configureEmbyImages(im *images, cacheRoot string) {
	if im == nil {
		return
	}
	im.cacheDir = ""
	im.embyCache = newEmbyImageCache(cacheRoot)
	im.embyLookups = make(chan struct{}, 4)
	im.keep, im.budget = embyImagePictureKeep, embyImagePictureBudget
}

func embyImageVariantKey(raw string, edge int) string {
	if edge <= 0 {
		edge = pictureEdge
	}
	sum := sha256.Sum256([]byte("emby-image-v2\x00" + strconv.Itoa(edge) + "\x00" + raw))
	return "v2-" + hex.EncodeToString(sum[:])
}

// All windows using the same cache root share the clear epoch and filesystem
// lock. No source URLs or account credentials are retained in this registry.
var embyImageCaches sync.Map

type embyImageCache struct {
	dir           string
	mu            sync.Mutex
	generation    atomic.Uint64
	writes        sync.WaitGroup
	now           func() time.Time
	ttl           time.Duration
	maxFiles      int
	maxBytes      int64
	maxEntryBytes int64
}

func newEmbyImageCache(cacheRoot string) *embyImageCache {
	c := &embyImageCache{now: time.Now, ttl: embyImageCacheTTL, maxFiles: embyImageCacheMaxFiles,
		maxBytes: embyImageCacheMaxBytes, maxEntryBytes: embyImageCacheMaxEntryBytes}
	if strings.TrimSpace(cacheRoot) == "" {
		return c // memory policy still works when persistence is unavailable
	}
	root, err := filepath.Abs(cacheRoot)
	if err != nil {
		return c
	}
	c.dir = filepath.Join(root, "plugin-covers", "emby")
	key := filepath.Clean(c.dir)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	actual, _ := embyImageCaches.LoadOrStore(key, c)
	return actual.(*embyImageCache)
}

func (c *embyImageCache) Generation() uint64 {
	if c == nil {
		return 0
	}
	return c.generation.Load()
}

func (c *embyImageCache) file(key string, edge int) string {
	return filepath.Join(c.dir, embyImageVariantKey(key, edge)+".img")
}

func (c *embyImageCache) validImage(data []byte, edge int) bool {
	if edge <= 0 || edge > wideCoverEdge || len(data) == 0 || int64(len(data)) > c.maxEntryBytes {
		return false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	return err == nil && cfg.Width > 0 && cfg.Height > 0 && max(cfg.Width, cfg.Height) <= edge
}

func (c *embyImageCache) savedAt(header []byte, now time.Time) (time.Time, bool) {
	if len(header) < embyImageCacheHeaderSize || string(header[:8]) != embyImageCacheMagic {
		return time.Time{}, false
	}
	at := time.Unix(0, int64(binary.LittleEndian.Uint64(header[8:16])))
	return at, !at.After(now.Add(time.Minute)) && now.Sub(at) <= c.ttl
}

// Read is bounded before allocating and never refreshes the fixed creation TTL.
// Modtime records LRU separately from the creation timestamp in the small header.
// A corrupt, expired or oversized entry is a miss, not a visible image failure.
func (c *embyImageCache) Read(key string, edge int) []byte {
	if c == nil || c.dir == "" || key == "" || edge <= 0 || edge > wideCoverEdge {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	path := c.file(key, edge)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	if info.Size() <= embyImageCacheHeaderSize || info.Size() > c.maxEntryBytes+embyImageCacheHeaderSize {
		_ = os.Remove(path)
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(f, c.maxEntryBytes+embyImageCacheHeaderSize+1))
	_ = f.Close()
	now := c.now()
	_, fresh := c.savedAt(data, now)
	if err != nil || !fresh || len(data) <= embyImageCacheHeaderSize || !c.validImage(data[embyImageCacheHeaderSize:], edge) {
		_ = os.Remove(path)
		return nil
	}
	_ = os.Chtimes(path, now, now)
	return data[embyImageCacheHeaderSize:]
}

// The loader runs this after publishing its bitmap but before releasing its
// network slot. Writes are therefore bounded by the existing lanes, not dropped
// under a normal cold-page burst or retained in an unbounded second queue.
func (c *embyImageCache) prepareWrite(key string, edge int, data []byte, generation uint64) func() {
	if c == nil || c.dir == "" || len(data) == 0 || int64(len(data)) > c.maxEntryBytes || generation != c.Generation() {
		return nil
	}
	c.writes.Add(1)
	return func() {
		defer c.writes.Done()
		c.Write(key, edge, data, generation)
	}
}

// Write and Clear serialize under one root-wide lock. The epoch is captured
// before network work starts, not when its late result is queued for writing.
func (c *embyImageCache) Write(key string, edge int, data []byte, generation uint64) {
	if c == nil || c.dir == "" || key == "" || !c.validImage(data, edge) || int64(len(data))+embyImageCacheHeaderSize > c.maxBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if generation != c.Generation() {
		return
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return
	}
	f, err := os.CreateTemp(c.dir, ".emby-image-*.tmp")
	if err != nil {
		return
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	var header [embyImageCacheHeaderSize]byte
	copy(header[:8], embyImageCacheMagic)
	now := c.now()
	binary.LittleEndian.PutUint64(header[8:], uint64(now.UnixNano()))
	_, err = f.Write(header[:])
	if err == nil {
		_, err = f.Write(data)
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil || generation != c.Generation() {
		return
	}
	path := c.file(key, edge)
	if os.Rename(tmp, path) != nil {
		return
	}
	_ = os.Chtimes(path, now, now)
	c.pruneLocked(now)
}

type embyImageCacheFile struct {
	path string
	info fs.FileInfo
}

func (c *embyImageCache) filesLocked() []embyImageCacheFile {
	var files []embyImageCacheFile
	_ = filepath.WalkDir(c.dir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				files = append(files, embyImageCacheFile{path, info})
			}
		}
		return nil
	})
	return files
}

func (c *embyImageCache) pruneLocked(now time.Time) {
	var keep []embyImageCacheFile
	var size int64
	for _, file := range c.filesLocked() {
		// Read enforces the fixed creation TTL. Pruning uses the cheaper LRU
		// timestamp to remove definitely expired idle entries without opening
		// every cached file on each write; recently used expired entries are
		// rejected on their next read and remain covered by both hard quotas.
		expired := now.Sub(file.info.ModTime()) > c.ttl
		if expired || file.info.Size() > c.maxEntryBytes+embyImageCacheHeaderSize || strings.HasSuffix(file.info.Name(), ".tmp") {
			if os.Remove(file.path) == nil {
				continue
			}
		}
		keep = append(keep, file)
		size += file.info.Size()
	}
	sort.Slice(keep, func(i, j int) bool {
		if keep[i].info.ModTime().Equal(keep[j].info.ModTime()) {
			return keep[i].path < keep[j].path
		}
		return keep[i].info.ModTime().Before(keep[j].info.ModTime())
	})
	count := len(keep)
	for _, file := range keep {
		if count <= c.maxFiles && size <= c.maxBytes {
			break
		}
		if os.Remove(file.path) == nil {
			count--
			size -= file.info.Size()
		}
	}
}

func (c *embyImageCache) Clear() error {
	if c == nil || c.dir == "" {
		return errors.New("Emby image cache directory unavailable")
	}
	c.generation.Add(1)
	c.mu.Lock()
	defer c.mu.Unlock()
	// dir is an absolute, fixed application-owned child of cacheRoot, never a
	// source URL, plugin ID, profile path, download directory or caller filename.
	return os.RemoveAll(c.dir)
}

func (c *embyImageCache) Usage() (files int, size int64) {
	if c == nil || c.dir == "" {
		return 0, 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, file := range c.filesLocked() {
		files++
		size += file.info.Size()
	}
	return files, size
}

func embyImageCacheUsage(cacheRoot string) (files int, size int64) {
	return newEmbyImageCache(cacheRoot).Usage()
}

func clearEmbyImageCache(cacheRoot string) error {
	return newEmbyImageCache(cacheRoot).Clear()
}

// lookupEmbyPicture owns only an independent lookup slot. A miss leaves a
// non-loading picture; the next visible frame tries the ordinary network lane.
// It does not repeatedly probe disk or create a self-triggered redraw loop when
// every network slot is busy. Disk work and callbacks remain off/on the same
// threads as the existing image loader respectively.
func (im *images) lookupEmbyPicture(key, raw string, p *picture, edge int) {
	var bmp *ui.Bitmap
	if data := im.embyCache.Read(raw, edge); len(data) > 0 {
		bmp, _ = ui.DecodeBitmap(data)
	}
	<-im.embyLookups
	im.post(func() {
		if im.m[key] != p {
			return
		}
		p.loading, p.bmp = false, bmp
		if bmp != nil {
			w, h := bmp.Size()
			p.bytes = w * h * 4
			im.bytes += p.bytes
		}
	})
}
