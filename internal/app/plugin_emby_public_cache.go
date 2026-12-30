package app

import (
	"context"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"douyin/internal/rexcache"
	"douyin/internal/rexmeta"
)

// The handle is cheap to capture on the UI thread. All methods that touch the
// store run on workers. The epoch also protects manual Get -> fetch -> Put
// pipelines, not just the cache package's optional single-flight loader.
type embyPublicCache struct {
	root   string
	mu     sync.Mutex
	store  *rexcache.Store
	closed bool
	epoch  atomic.Uint64
}

func (a *app) embyPublicCacheHandle() *embyPublicCache {
	owner := a.hostApp()
	if owner.cacheDir == "" {
		return nil
	}
	if owner.embyPublicCache == nil {
		owner.embyPublicCache = &embyPublicCache{root: owner.cacheDir}
	}
	return owner.embyPublicCache
}

func embyPublicNamespace(kind string) string {
	region := strings.ToUpper(strings.TrimSpace(os.Getenv("MYEMBY_REGION")))
	if len(region) != 2 || region[0] < 'A' || region[0] > 'Z' || region[1] < 'A' || region[1] > 'Z' {
		region = "CN"
	}
	return "public:" + region + ":v1:" + kind
}

func (c *embyPublicCache) generation() uint64 {
	if c == nil {
		return 0
	}
	return c.epoch.Load()
}

// openLocked and all callers below are worker-only.
func (c *embyPublicCache) openLocked() *rexcache.Store {
	if c.closed || c.root == "" {
		return nil
	}
	if c.store == nil {
		c.store, _ = rexcache.Open(c.root, rexcache.Options{})
	}
	return c.store
}

func (c *embyPublicCache) get(ns, key string, out any) (rexcache.Entry, bool) {
	if c == nil {
		return rexcache.Entry{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if store := c.openLocked(); store != nil {
		return store.Get(ns, key, out)
	}
	return rexcache.Entry{}, false
}

func (c *embyPublicCache) put(ctx context.Context, epoch uint64, ns, key string, value any, ttl time.Duration) {
	if c == nil || ctx.Err() != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.epoch.Load() != epoch || ctx.Err() != nil {
		return
	}
	if store := c.openLocked(); store != nil {
		_ = store.Put(ns, key, value, ttl)
	}
}

func (c *embyPublicCache) stats() rexcache.Stats {
	if c == nil {
		return rexcache.Stats{MaxBytes: 32 << 20, MaxEntries: 1024}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if store := c.openLocked(); store != nil {
		return store.Stats()
	}
	return rexcache.Stats{MaxBytes: 32 << 20, MaxEntries: 1024}
}

func (c *embyPublicCache) clear() error {
	if c == nil {
		return nil
	}
	c.epoch.Add(1)
	c.mu.Lock()
	defer c.mu.Unlock()
	if store := c.openLocked(); store != nil {
		return store.Clear()
	}
	return rexcache.ErrUnavailable
}

func (c *embyPublicCache) close() {
	if c == nil {
		return
	}
	c.epoch.Add(1)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	if c.store != nil {
		_ = c.store.Close()
		c.store = nil
	}
}

// Never persist the request's title: it may be an administrator's private
// library label, even when a provider response happens to echo it. Ratings,
// official artwork and provider records are projected independently.
func embyPublicSourceProjection(source string, in rexmeta.Result) (rexmeta.Result, bool) {
	if in.Errors[source] != "" || in.Errors["request"] != "" {
		return rexmeta.Result{}, false
	}
	out := rexmeta.Result{TMDBID: in.TMDBID, IMDBID: in.IMDBID, Type: in.Type, Region: in.Region, Ratings: map[string]string{}, RatingArtwork: map[string]string{}, Provenance: map[string]string{source: in.Provenance[source]}}
	for _, key := range embyMetadataSourceRating(source) {
		if in.Ratings[key] != "" {
			out.Ratings[key] = in.Ratings[key]
		}
		if in.RatingArtwork[key] != "" {
			out.RatingArtwork[key] = in.RatingArtwork[key]
		}
	}
	wanted := ""
	if source == "tmdb" {
		wanted = "tmdb-network"
		out.TitleLogoURL = in.TitleLogoURL
		if in.IdentityVerified {
			out.IdentityVerified = true
			out.Title, out.OriginalTitle, out.EnglishTitle, out.Year = in.Title, in.OriginalTitle, in.EnglishTitle, in.Year
		}
	}
	if source == "platforms" {
		wanted = "tmdb-watch-provider"
	}
	for _, p := range in.Platforms {
		if wanted != "" && p.Source == wanted {
			out.Platforms = append(out.Platforms, p)
		}
	}
	return out, len(out.Ratings) > 0 || len(out.Platforms) > 0 || out.TitleLogoURL != ""
}
