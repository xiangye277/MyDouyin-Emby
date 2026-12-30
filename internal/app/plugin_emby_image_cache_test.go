package app

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/plugin"
)

func embyCacheTestImages(root string, fetch func(string) ([]byte, error)) (*images, chan func()) {
	posted := make(chan func(), 64)
	im := newImages(fetch, func(fn func()) { posted <- fn })
	configureEmbyImages(im, root)
	return im, posted
}

func embyCacheTestNext(t *testing.T, posted <-chan func()) {
	t.Helper()
	select {
	case fn := <-posted:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for a mock image callback")
	}
}

func embyCacheTestLoad(t *testing.T, im *images, posted <-chan func(), raw string, edge int) *ui.Bitmap {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		if bmp := im.getSized(raw, edge); bmp != nil {
			return bmp
		}
		select {
		case fn := <-posted:
			fn()
		case <-deadline.C:
			t.Fatal("timed out loading mock Emby image")
		}
	}
}

func TestEmbyImageCacheLargeRestartWarmAndSizeIdentity(t *testing.T) {
	root := t.TempDir()
	var fetches atomic.Int32
	data := pngBytes(1760, 990)
	fetch := func(string) ([]byte, error) { fetches.Add(1); return data, nil }
	url := "https://fixture.invalid/Items/a/Images/Backdrop?api_key=private-token&tag=one"
	im, posted := embyCacheTestImages(root, fetch)
	defer im.clear()
	large := embyCacheTestLoad(t, im, posted, url, wideCoverEdge)
	if w, h := large.Size(); w != 1760 || h != 990 {
		t.Fatalf("large dimensions = %dx%d", w, h)
	}
	im.embyCache.writes.Wait()
	if got := im.embyCache.Read(url, wideCoverEdge); len(got) == 0 {
		t.Fatal("1760px artwork was not persisted")
	}
	im2, posted2 := embyCacheTestImages(root, fetch)
	defer im2.clear()
	embyCacheTestLoad(t, im2, posted2, url, wideCoverEdge)
	if fetches.Load() != 1 {
		t.Fatalf("restart warm hit fetched again: %d", fetches.Load())
	}
	im2.clear()
	embyCacheTestLoad(t, im2, posted2, url, wideCoverEdge)
	if fetches.Load() != 1 {
		t.Fatal("memory eviction lost the disk warm hit")
	}
	small := embyCacheTestLoad(t, im2, posted2, url, avatarEdge)
	if w, _ := small.Size(); w != avatarEdge {
		t.Fatalf("small variant width = %d", w)
	}
	if len(im2.m) != 2 {
		t.Fatal("size variants did not retain distinct entries")
	}
	if w, _ := im2.getSized(url, wideCoverEdge).Size(); w != wideCoverEdge {
		t.Fatal("loading a small variant changed the large artwork")
	}
	im2.embyCache.writes.Wait()
	im3, posted3 := embyCacheTestImages(root, fetch)
	defer im3.clear()
	embyCacheTestLoad(t, im3, posted3, url, avatarEdge)
	embyCacheTestLoad(t, im3, posted3, url, wideCoverEdge)
	if fetches.Load() != 2 {
		t.Fatalf("warm size variants fetched again: %d", fetches.Load())
	}
}

func TestEmbyImageCacheWarmBypassesBusyNetworkSlots(t *testing.T) {
	root := t.TempDir()
	url := "https://fixture.invalid/Items/a/Images/Logo?api_key=one"
	im, posted := embyCacheTestImages(root, func(string) ([]byte, error) {
		t.Error("warm hit called the network")
		return nil, errors.New("unexpected fetch")
	})
	defer im.clear()
	im.embyCache.Write(url, wideCoverEdge, pngBytes(800, 160), im.embyCache.Generation())
	for range cap(im.slots) {
		im.slots <- struct{}{}
	}
	embyCacheTestLoad(t, im, posted, url, wideCoverEdge)
	if len(im.slots) != cap(im.slots) {
		t.Fatal("disk lookup consumed or released a network slot")
	}
}

func TestEmbyImageCacheMissDoesNotLoopWhileNetworkBusy(t *testing.T) {
	im, posted := embyCacheTestImages(t.TempDir(), func(string) ([]byte, error) {
		t.Error("busy network started a request")
		return nil, errors.New("unexpected fetch")
	})
	defer im.clear()
	for range cap(im.slots) {
		im.slots <- struct{}{}
	}
	im.getSized("mock-miss", coverEdge)
	select {
	case fn := <-posted:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("disk miss did not complete")
	}
	for range 50 {
		im.getSized("mock-miss", coverEdge)
	}
	if len(im.embyLookups) != 0 || len(posted) != 0 {
		t.Fatal("busy network caused repeated disk lookups or redraws")
	}
}

func TestEmbyImageCacheFullURLIsolationAndNoCredentialsOnDisk(t *testing.T) {
	c := newEmbyImageCache(t.TempDir())
	url := "https://private-fixture.invalid/Items/a/Images/Logo?api_key=secret-one&tag=art-one"
	c.Write(url, 480, pngBytes(200, 100), c.Generation())
	for _, other := range []string{
		strings.Replace(url, "secret-one", "secret-two", 1),
		strings.Replace(url, "private-fixture", "other-fixture", 1),
		strings.Replace(url, "art-one", "art-two", 1),
	} {
		if len(c.Read(other, 480)) != 0 {
			t.Fatal("another authorization/source identity reused a cached image")
		}
	}
	if len(c.Read(url, 360)) != 0 {
		t.Fatal("another decode size reused a cached image")
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("cache files = %d, err = %v", len(entries), err)
	}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(c.dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, sensitive := range []string{"private-fixture", "secret-one", "api_key", url} {
			if strings.Contains(entry.Name(), sensitive) || bytes.Contains(data, []byte(sensitive)) {
				t.Fatal("cache persisted a source URL or credential")
			}
		}
	}
}

func TestEmbyImageCacheTTLQuotaCorruptionAndAlpha(t *testing.T) {
	c := newEmbyImageCache(t.TempDir())
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	c.maxFiles = 2
	img := image.NewNRGBA(image.Rect(0, 0, 32, 16))
	img.SetNRGBA(1, 1, color.NRGBA{R: 220, G: 40, B: 90, A: 80})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	data := encoded.Bytes()
	c.Write("a", 480, data, c.Generation())
	now = now.Add(time.Second)
	c.Write("b", 480, data, c.Generation())
	now = now.Add(time.Second)
	if len(c.Read("a", 480)) == 0 {
		t.Fatal("missing fresh image")
	}
	now = now.Add(time.Second)
	c.Write("c", 480, data, c.Generation())
	if len(c.Read("b", 480)) != 0 || len(c.Read("a", 480)) == 0 {
		t.Fatal("file quota did not evict the least recently used image")
	}
	decoded, _, err := image.Decode(bytes.NewReader(c.Read("a", 480)))
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, alpha := decoded.At(1, 1).RGBA()
	if alpha != uint32(80)*257 {
		t.Fatalf("transparent logo alpha = %d", alpha)
	}
	now = now.Add(embyImageCacheTTL + time.Second)
	if len(c.Read("a", 480)) != 0 {
		t.Fatal("read access extended the fixed TTL")
	}
	c.maxBytes = int64(embyImageCacheHeaderSize + len(data))
	c.Write("d", 480, data, c.Generation())
	now = now.Add(time.Second)
	c.Write("e", 480, data, c.Generation())
	if count, size := c.Usage(); count != 1 || size > c.maxBytes {
		t.Fatalf("byte quota usage = %d/%d", count, size)
	}
	path := c.file("e", 480)
	if err := os.WriteFile(path, []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if len(c.Read("e", 480)) != 0 {
		t.Fatal("corrupt cache hit")
	}
	c.maxEntryBytes = int64(len(data) - 1)
	c.Write("too-large", 480, data, c.Generation())
	if _, err := os.Stat(c.file("too-large", 480)); !os.IsNotExist(err) {
		t.Fatal("oversized entry was persisted")
	}
	if err := os.WriteFile(c.file("oversized-on-disk", 480), make([]byte, len(data)+embyImageCacheHeaderSize), 0o600); err != nil {
		t.Fatal(err)
	}
	if len(c.Read("oversized-on-disk", 480)) != 0 {
		t.Fatal("oversized on-disk entry was returned")
	}
}

func TestEmbyImageCacheClearGenerationSharedAndInflight(t *testing.T) {
	root := t.TempDir()
	c, other := newEmbyImageCache(root), newEmbyImageCache(filepath.Join(root, "."))
	if c != other {
		t.Fatal("same root did not share its clear generation")
	}
	old := c.Generation()
	c.Write("before", 640, pngBytes(80, 40), old)
	if err := other.Clear(); err != nil {
		t.Fatal(err)
	}
	c.Write("late", 640, pngBytes(80, 40), old)
	if count, _ := c.Usage(); count != 0 {
		t.Fatal("old generation refilled the cleared directory")
	}
	started, finish := make(chan struct{}), make(chan struct{})
	im, posted := embyCacheTestImages(root, func(string) ([]byte, error) {
		close(started)
		<-finish
		return pngBytes(800, 450), nil
	})
	defer im.clear()
	im.getSized("inflight", wideCoverEdge)
	embyCacheTestNext(t, posted) // disk miss
	im.getSized("inflight", wideCoverEdge)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("mock image request did not start")
	}
	if !clearEmbyCoverCache(root, "emby") {
		t.Fatal("clear wrapper failed")
	}
	close(finish)
	embyCacheTestNext(t, posted)
	c.writes.Wait()
	if count, _ := c.Usage(); count != 0 {
		t.Fatal("in-flight network completion refilled the cleared directory")
	}
}

func TestEmbyImageCacheBurstPersistsWithoutDroppedWrites(t *testing.T) {
	root := t.TempDir()
	var fetches atomic.Int32
	data := pngBytes(320, 180)
	fetch := func(string) ([]byte, error) { fetches.Add(1); return data, nil }
	const count = 32
	loadAll := func(im *images, posted <-chan func()) {
		t.Helper()
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		for {
			ready := 0
			for i := range count {
				if im.getSized(fmt.Sprintf("mock-burst-%d?api_key=one", i), wideCoverEdge) != nil {
					ready++
				}
			}
			if ready == count {
				return
			}
			select {
			case fn := <-posted:
				fn()
			case <-deadline.C:
				t.Fatalf("burst stalled with %d/%d images ready", ready, count)
			}
		}
	}
	im, posted := embyCacheTestImages(root, fetch)
	defer im.clear()
	loadAll(im, posted)
	im.embyCache.writes.Wait()
	if files, _ := embyImageCacheUsage(root); files != count {
		t.Fatalf("burst wrote %d/%d entries", files, count)
	}
	warm, warmPosted := embyCacheTestImages(root, fetch)
	defer warm.clear()
	loadAll(warm, warmPosted)
	if fetches.Load() != count {
		t.Fatalf("warm burst made %d extra network requests", fetches.Load()-count)
	}
}

func TestEmbyImageCacheFailureAndStaleLookupRemainBounded(t *testing.T) {
	var fetches atomic.Int32
	im, posted := embyCacheTestImages(t.TempDir(), func(string) ([]byte, error) {
		fetches.Add(1)
		return nil, errors.New("image HTTP 404")
	})
	defer im.clear()
	const source = "mock-404"
	im.getSized(source, wideCoverEdge)
	embyCacheTestNext(t, posted)
	im.getSized(source, wideCoverEdge)
	embyCacheTestNext(t, posted)
	for range 20 {
		im.getSized(source, wideCoverEdge)
		im.sweep()
	}
	if fetches.Load() != 1 || !im.gaveUp(embyImageVariantKey(source, wideCoverEdge)) {
		t.Fatal("permanent image failure retried on every frame")
	}
	if files, _ := im.embyCache.Usage(); files != 0 {
		t.Fatal("image failure was cached")
	}
	im.embyCache.Write("stale-lookup", wideCoverEdge, pngBytes(120, 60), im.embyCache.Generation())
	im.getSized("stale-lookup", wideCoverEdge)
	im.clear()
	embyCacheTestNext(t, posted)
	if len(im.m) != 0 || im.bytes != 0 {
		t.Fatal("stale disk callback repopulated a cleared image map")
	}
}

func TestEmbyImageCacheOptInDoesNotChangeOtherPlugins(t *testing.T) {
	a := &app{cacheDir: t.TempDir()}
	emby := &pluginApp{id: "emby", manifest: plugin.Manifest{ID: "emby"}}
	other := &pluginApp{id: "other", manifest: plugin.Manifest{ID: "other"}}
	emby.initImages(a)
	other.initImages(a)
	if emby.img.embyCache == nil || emby.img.keep != 96 || emby.img.budget != 64<<20 || emby.img.cacheDir != "" {
		t.Fatal("Emby did not opt into its bounded image policy")
	}
	if other.img.embyCache != nil || other.img.keep != 0 || other.img.cacheDir == "" {
		t.Fatal("another plugin's image policy changed")
	}
}
