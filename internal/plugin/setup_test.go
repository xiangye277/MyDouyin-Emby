package plugin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSetupStoreSealsSecrets is the contract the settings card relies on: the
// form values it typed survive a reopen, and nothing secret is readable in the
// file on disk.
func TestSetupStoreSealsSecrets(t *testing.T) {
	dir := t.TempDir()
	store := newSetupStore(dir, "demo", map[string]bool{"apiKey": true})
	if err := store.merge(map[string]string{
		"server":   "http://192.168.1.10:8096",
		"username": "admin",
		"apiKey":   "key-9f3b1",
	}); err != nil {
		t.Fatalf("merge: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "demo-setup.json"))
	if err != nil {
		t.Fatalf("read setup file: %v", err)
	}
	if strings.Contains(string(raw), "key-9f3b1") {
		t.Fatalf("api key is stored in the clear: %s", raw)
	}
	if !strings.Contains(string(raw), "192.168.1.10") {
		t.Fatalf("server address should be readable: %s", raw)
	}

	reopened := newSetupStore(dir, "demo", map[string]bool{"apiKey": true})
	if got := reopened.all()["apiKey"]; got != "key-9f3b1" {
		t.Fatalf("api key after reopen = %q", got)
	}
	if got := reopened.public()["apiKey"]; got != "" {
		t.Fatalf("public values leaked the api key: %q", got)
	}
	if got := reopened.public()["server"]; got != "http://192.168.1.10:8096" {
		t.Fatalf("public server = %q", got)
	}

	// An empty value deletes the key, which is how a plugin drops a stale token.
	if err := reopened.merge(map[string]string{"apiKey": ""}); err != nil {
		t.Fatalf("merge clear: %v", err)
	}
	if _, ok := reopened.all()["apiKey"]; ok {
		t.Fatal("api key survived an empty setupSave")
	}
	// Clearing a key that never existed is not an error.
	if err := reopened.merge(map[string]string{"token": ""}); err != nil {
		t.Fatalf("merge clear missing: %v", err)
	}
}

// TestSetupStoreReadsLegacyFlatFile keeps an install from an older build working:
// the first version of the form was one flat map of strings.
func TestSetupStoreReadsLegacyFlatFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "demo-setup.json")
	if err := os.WriteFile(path, []byte(`{"server":"http://a:8096","username":"u","token":"t-1"}`), 0o600); err != nil {
		t.Fatalf("seed legacy file: %v", err)
	}
	store := newSetupStore(dir, "demo", nil)
	values := store.all()
	if values["server"] != "http://a:8096" || values["username"] != "u" {
		t.Fatalf("legacy values = %+v", values)
	}
	if values["token"] != "t-1" {
		t.Fatalf("legacy token = %q", values["token"])
	}
	// Writing again migrates the file to the versioned shape and seals the token.
	if err := store.merge(map[string]string{"username": "u2"}); err != nil {
		t.Fatalf("merge: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read migrated file: %v", err)
	}
	if strings.Contains(string(raw), "t-1") {
		t.Fatalf("migration left the token in the clear: %s", raw)
	}
	if !strings.Contains(string(raw), `"v"`) {
		t.Fatalf("migration did not write the versioned shape: %s", raw)
	}
}

// TestConnectRejectsMissingRequiredField checks the pre-flight validation, which
// runs before the plugin's own code and therefore needs no server.
func TestConnectMissingRequiredField(t *testing.T) {
	dir := t.TempDir()
	plugins := filepath.Join(dir, "plugins")
	src := filepath.Join(dir, "src", "demo")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"id":"demo","name":"Demo","label":"演示","capabilities":["setup"],
		"setup":{"fields":[{"key":"server","label":"服务器地址","required":true},
		{"key":"token","label":"令牌","kind":"password"}]}}`
	if err := os.WriteFile(filepath.Join(src, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "plugin.ts"), []byte("export async function connect(values: any) { return; }"), 0o644); err != nil {
		t.Fatal(err)
	}
	reg, err := NewRegistry(RegistryOptions{PluginsDir: plugins, ProfileDir: dir, DisableBuiltin: true})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	defer reg.Close()
	bundle, err := BundleFromPath(src)
	if err != nil {
		t.Fatalf("BundleFromPath: %v", err)
	}
	if _, err := reg.Install(bundle); err != nil {
		t.Fatalf("Install: %v", err)
	}
	form, stored, ok := reg.SetupSnapshot("demo")
	if !ok || len(form.Fields) != 2 {
		t.Fatalf("snapshot form = %+v ok=%v", form, ok)
	}
	if len(stored) != 0 {
		t.Fatalf("fresh snapshot values = %+v", stored)
	}
	inst, err := reg.Open("demo")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer inst.Close()
	host, ok := inst.(SetupHost)
	if !ok {
		t.Fatal("instance does not implement SetupHost")
	}
	err = host.Connect(t.Context(), map[string]string{"token": "abc"})
	if err == nil || !strings.Contains(err.Error(), "服务器地址") {
		t.Fatalf("missing required field error = %v", err)
	}
}
