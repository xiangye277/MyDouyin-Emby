package plugin

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const setupFileVersion = 2

// setupFile is what <profile>/<id>-setup.json holds: the fields the user typed
// in plain text, and the secret ones sealed by the OS (DPAPI on Windows).
type setupFile struct {
	Version int               `json:"v"`
	Values  map[string]string `json:"values,omitempty"`
	Secrets map[string]string `json:"secrets,omitempty"`
}

// setupStore is the persisted connection form of one plugin. It is loaded on
// first use so rendering settings never reads or decrypts anything.
type setupStore struct {
	dir        string
	id         string
	secretKeys map[string]bool

	mu      sync.Mutex
	loaded  bool
	values  map[string]string
	secrets map[string]string
}

func newSetupStore(dir, id string, secretKeys map[string]bool) *setupStore {
	keys := make(map[string]bool, len(secretKeys))
	for k, v := range secretKeys {
		if v {
			keys[strings.TrimSpace(k)] = true
		}
	}
	return &setupStore{dir: dir, id: strings.TrimSpace(id), secretKeys: keys}
}

func (st *setupStore) path() string {
	if st == nil || st.dir == "" || st.id == "" {
		return ""
	}
	return filepath.Join(st.dir, st.id+"-setup.json")
}

func (st *setupStore) keyPath() string {
	if st == nil || st.dir == "" || st.id == "" {
		return ""
	}
	return filepath.Join(st.dir, "."+st.id+"-setup.key")
}

// isSecret decides what never lands on disk in the clear. The manifest's
// secretKeys win, then a password field, then the names every plugin uses for
// a session token.
func (st *setupStore) isSecret(key string) bool {
	key = strings.TrimSpace(key)
	if st != nil && st.secretKeys[key] {
		return true
	}
	switch strings.ToLower(key) {
	case "password", "passwd", "pwd", "token", "accesstoken", "access_token",
		"apikey", "api_key", "secret", "clientsecret", "qcsecret", "cookie",
		"refreshtoken", "refresh_token":
		return true
	}
	return false
}

func (st *setupStore) loadLocked() {
	if st.loaded {
		return
	}
	st.loaded = true
	st.values = map[string]string{}
	st.secrets = map[string]string{}
	path := st.path()
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var probe map[string]json.RawMessage
	if json.Unmarshal(raw, &probe) != nil {
		return
	}
	// A file written before the versioned format was one flat map of strings;
	// only the shape with "values"/"secrets"/"v" is the current one.
	if _, versioned := probe["values"]; versioned {
		var file setupFile
		if json.Unmarshal(raw, &file) != nil {
			return
		}
		st.applyFileLocked(file)
		return
	}
	if _, versioned := probe["secrets"]; versioned {
		var file setupFile
		if json.Unmarshal(raw, &file) != nil {
			return
		}
		st.applyFileLocked(file)
		return
	}
	var flat map[string]string
	if json.Unmarshal(raw, &flat) != nil {
		return
	}
	for k, v := range flat {
		if st.isSecret(k) {
			st.secrets[k] = v
		} else {
			st.values[k] = v
		}
	}
}

func (st *setupStore) applyFileLocked(file setupFile) {
	for k, v := range file.Values {
		st.values[k] = v
	}
	for k, v := range file.Secrets {
		plain, err := openSecret(st.keyPath(), v)
		if err != nil {
			continue
		}
		st.secrets[k] = plain
	}
}

func (st *setupStore) all() map[string]string {
	if st == nil {
		return map[string]string{}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.loadLocked()
	out := make(map[string]string, len(st.values)+len(st.secrets))
	for k, v := range st.values {
		out[k] = v
	}
	for k, v := range st.secrets {
		out[k] = v
	}
	return out
}

// public returns the values that are safe to show in a form: no tokens, no
// passwords. It never decrypts, so it is cheap to call while rendering.
func (st *setupStore) public() map[string]string {
	if st == nil {
		return map[string]string{}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.loadLocked()
	out := make(map[string]string, len(st.values))
	for k, v := range st.values {
		out[k] = v
	}
	return out
}

// merge writes the submitted fields: an empty value deletes the key, so a
// plugin can clear a stale token with setupSave({token: ""}).
func (st *setupStore) merge(values map[string]string) error {
	if st == nil {
		return errors.New("plugin: setup store is not configured")
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.loadLocked()
	changed := false
	for key, value := range values {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if st.isSecret(key) {
			if value == "" {
				if _, ok := st.secrets[key]; ok {
					delete(st.secrets, key)
					changed = true
				}
				continue
			}
			if st.secrets[key] != value {
				st.secrets[key] = value
				changed = true
			}
			continue
		}
		if value == "" {
			if _, ok := st.values[key]; ok {
				delete(st.values, key)
				changed = true
			}
			continue
		}
		if st.values[key] != value {
			st.values[key] = value
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return st.saveLocked()
}

func (st *setupStore) clear() error {
	if st == nil {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.loaded = true
	st.values = map[string]string{}
	st.secrets = map[string]string{}
	path := st.path()
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (st *setupStore) saveLocked() error {
	path := st.path()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(st.dir, 0o700); err != nil {
		return fmt.Errorf("plugin: create profile dir: %w", err)
	}
	file := setupFile{Version: setupFileVersion, Values: map[string]string{}, Secrets: map[string]string{}}
	for k, v := range st.values {
		file.Values[k] = v
	}
	for k, v := range st.secrets {
		sealed, err := sealSecret(st.keyPath(), v)
		if err != nil {
			return fmt.Errorf("plugin: seal %s: %w", k, err)
		}
		file.Secrets[k] = sealed
	}
	raw, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// sealSecret and openSecret are the OS-backed envelope around one value.
// Windows uses DPAPI bound to the current user (no key file); the other
// platforms use AES-GCM with a key file next to the profile.
func sealSecret(keyPath, plaintext string) (string, error) {
	sealed, err := protectSecret(keyPath, []byte(plaintext))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func openSecret(keyPath, encoded string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return "", err
	}
	plain, err := unprotectSecret(keyPath, raw)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// secretKeySet turns the manifest's secretKeys plus its password fields into the
// set the store consults before writing anything.
func (m Manifest) secretKeySet() map[string]bool {
	out := map[string]bool{}
	for _, key := range m.SetupSecrets {
		if k := strings.TrimSpace(key); k != "" {
			out[k] = true
		}
	}
	if m.Setup != nil {
		for _, key := range m.Setup.SecretKeys {
			if k := strings.TrimSpace(key); k != "" {
				out[k] = true
			}
		}
		for _, f := range m.Setup.Fields {
			if strings.EqualFold(strings.TrimSpace(f.Kind), "password") {
				out[strings.TrimSpace(f.Key)] = true
			}
		}
	}
	return out
}

// HasSetup reports whether the plugin declared a connection form.
func (m Manifest) HasSetup() bool {
	return m.Setup != nil && len(m.Setup.Fields) > 0
}

// isSecretKey answers the same question as setupStore.isSecret for callers that
// only hold the manifest.
func (m Manifest) isSecretKey(key string) bool {
	return newSetupStore("", "", m.secretKeySet()).isSecret(key)
}
