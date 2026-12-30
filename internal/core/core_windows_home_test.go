//go:build windows

package core

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"douyin/internal/dy"
)

// Both the inherited Windows profile and the core's selected profile are
// synthetic. These tests must never inspect the machine's real user profile.
func windowsCoreSentinel(t *testing.T, root, id string) []byte {
	t.Helper()
	profile := filepath.Join(root, "Douyin")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal([]localMediaEntry{{ID: id, URI: "content://fixture/" + id, Kind: "file", Title: id}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "hub-local-items.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	// A non-authentication cookie is just a marker: the native client reads
	// it locally without logging in or making a network request.
	cookies, err := json.Marshal([]dy.Cookie{{Name: "fixture_profile", Value: id}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profile, "cookies.json"), cookies, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { localMediaStores.Delete(filepath.Join(profile, "hub-local-items.json")) })
	return raw
}

func windowsCoreSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		raw, err := os.ReadFile(path)
		if err == nil {
			out[rel] = string(raw)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func windowsCoreInheritedDirs(t *testing.T) (string, string) {
	t.Helper()
	config, cache := t.TempDir(), t.TempDir()
	windowsCoreSentinel(t, config, "inherited-profile-must-not-be-used")
	if err := os.WriteFile(filepath.Join(cache, "sentinel.txt"), []byte("inherited cache"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPDATA", config)
	t.Setenv("LOCALAPPDATA", cache)
	// Start already changes these process-wide variables on non-iOS systems.
	// Register their restoration before starting the core as well.
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(key, os.Getenv(key))
	}
	return config, cache
}

func windowsCoreCheckSelectedProfile(t *testing.T, c *Core, id string) {
	t.Helper()
	client, err := dy.New()
	if err != nil {
		t.Fatal(err)
	}
	cookies, err := client.SavedCookies()
	if err != nil || len(cookies) != 1 || cookies[0].Name != "fixture_profile" || cookies[0].Value != id {
		t.Errorf("new native client read the wrong synthetic profile: %+v, %v; want %q", cookies, err, id)
	}
	out, err := c.localMediaHTTP(httptest.NewRequest(http.MethodGet, "/api/v1/hub/local/items", nil))
	if err != nil {
		t.Fatal(err)
	}
	items := out.([]localMediaEntry)
	if len(items) != 1 || items[0].ID != id {
		t.Errorf("core read the wrong profile: got %+v, want sentinel %q", items, id)
	}
	// Exercise a write too: the sentinel directory must stay byte-for-byte
	// unchanged, not merely be absent from a returned path string.
	request := httptest.NewRequest(http.MethodPost, "/api/v1/hub/local/items", strings.NewReader(`{"uri":"content://fixture/new-local-item","kind":"file"}`))
	if _, err := c.localMediaHTTP(request); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsCoreStartUsesSelectedConfigAndCacheDirs(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		name := "data-dir-default"
		if explicit {
			name = "explicit-config-dir"
		}
		t.Run(name, func(t *testing.T) {
			inheritedConfig, inheritedCache := windowsCoreInheritedDirs(t)
			beforeConfig := windowsCoreSnapshot(t, inheritedConfig)
			beforeCache := windowsCoreSnapshot(t, inheritedCache)
			dataDir, cacheDir := t.TempDir(), t.TempDir()
			wantConfig := dataDir
			cfg := Config{}
			if explicit {
				wantConfig = t.TempDir()
				cfg.ConfigDir = "  " + wantConfig + "  "
			}
			windowsCoreSentinel(t, wantConfig, "selected-profile")
			c, err := Start(dataDir, cacheDir, cfg)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(c.Stop)
			if got := c.env.profileDir; got != filepath.Join(wantConfig, "Douyin") {
				t.Errorf("profileDir = %q, want selected config %q", got, wantConfig)
			}
			if got, err := os.UserConfigDir(); err != nil || got != wantConfig {
				t.Errorf("os.UserConfigDir = %q, %v; want %q", got, err, wantConfig)
			}
			if got, err := os.UserCacheDir(); err != nil || got != cacheDir {
				t.Errorf("os.UserCacheDir = %q, %v; want %q", got, err, cacheDir)
			}
			windowsCoreCheckSelectedProfile(t, c, "selected-profile")
			c.Stop()
			if got := windowsCoreSnapshot(t, inheritedConfig); !reflect.DeepEqual(got, beforeConfig) {
				t.Error("Start or a profile mutation changed the inherited synthetic profile")
			}
			if got := windowsCoreSnapshot(t, inheritedCache); !reflect.DeepEqual(got, beforeCache) {
				t.Error("Start changed the inherited synthetic cache")
			}
		})
	}
}

func TestWindowsCoreStartSeparatesSuccessiveDataDirs(t *testing.T) {
	inheritedConfig, _ := windowsCoreInheritedDirs(t)
	beforeConfig := windowsCoreSnapshot(t, inheritedConfig)
	var firstProfile string
	var firstAfter []byte
	for _, id := range []string{"first-profile", "second-profile"} {
		dataDir, cacheDir := t.TempDir(), t.TempDir()
		windowsCoreSentinel(t, dataDir, id)
		c, err := Start(dataDir, cacheDir, Config{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Stop)
		windowsCoreCheckSelectedProfile(t, c, id)
		c.Stop()
		if firstProfile == "" {
			firstProfile = filepath.Join(dataDir, "Douyin", "hub-local-items.json")
			firstAfter, err = os.ReadFile(firstProfile)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if got, err := os.ReadFile(firstProfile); err != nil || string(got) != string(firstAfter) {
		t.Fatalf("starting a second core changed the first profile: %v", err)
	}
	if got := windowsCoreSnapshot(t, inheritedConfig); !reflect.DeepEqual(got, beforeConfig) {
		t.Fatal("successive cores used the inherited synthetic profile")
	}
}

func TestWindowsCoreStartMakesRelativeDirsStable(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		name := "relative-data-dir"
		if explicit {
			name = "relative-config-override"
		}
		t.Run(name, func(t *testing.T) {
			windowsCoreInheritedDirs(t)
			root := t.TempDir()
			t.Chdir(root)
			wantData, wantCache := filepath.Join(root, "data"), filepath.Join(root, "cache")
			wantConfig := wantData
			cfg := Config{}
			if explicit {
				cfg.ConfigDir = " selected "
				wantConfig = filepath.Join(root, "selected")
			}
			windowsCoreSentinel(t, wantConfig, "relative-selected-profile")
			c, err := Start("data", "cache", cfg)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(c.Stop)
			if c.env.dataDir != wantData || c.env.cacheDir != wantCache || c.env.profileDir != filepath.Join(wantConfig, "Douyin") {
				t.Errorf("relative core paths were not made stable: data=%q cache=%q profile=%q", c.env.dataDir, c.env.cacheDir, c.env.profileDir)
			}
			t.Chdir(t.TempDir())
			if got, err := os.UserConfigDir(); err != nil || got != wantConfig {
				t.Errorf("config changed after chdir: %q, %v; want %q", got, err, wantConfig)
			}
			if got, err := os.UserCacheDir(); err != nil || got != wantCache {
				t.Errorf("cache changed after chdir: %q, %v; want %q", got, err, wantCache)
			}
			windowsCoreCheckSelectedProfile(t, c, "relative-selected-profile")
			c.Stop()
		})
	}
}
