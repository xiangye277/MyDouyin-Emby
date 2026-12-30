// Package rexcache persists bounded, public-only metadata. Callers must project
// provider responses into public DTOs before calling Put: validation is defense
// in depth, not a way to make arbitrary account data public. All disk methods,
// including Open and Stats, belong on workers, never the UI thread.
package rexcache

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"
)

const (
	Directory         = "public-meta-v1"
	version           = 1
	maxTTL            = 30 * 24 * time.Hour
	envelopeAllowance = 4096
)

var (
	ErrDisabled    = errors.New("public_cache_disabled")
	ErrUnavailable = errors.New("public_cache_unavailable")
	ErrInvalidKey  = errors.New("public_cache_invalid_key")
	ErrInvalidTTL  = errors.New("public_cache_invalid_ttl")
	ErrUnsafe      = errors.New("public_cache_unsafe_value")
	ErrTooLarge    = errors.New("public_cache_too_large")
	ErrFetch       = errors.New("public_cache_fetch_failed")
	ErrOutput      = errors.New("public_cache_invalid_output")
)

type Options struct {
	MaxBytes      int64
	MaxEntries    int
	MaxEntryBytes int64
	Now           func() time.Time
}

type Entry struct {
	StoredAt  time.Time
	ExpiresAt time.Time
	Hit       bool
}

type Stats struct {
	Entries    int
	Bytes      int64
	MaxEntries int
	MaxBytes   int64
}

type record struct {
	Version      int             `json:"version"`
	Namespace    string          `json:"namespaceHash"`
	Key          string          `json:"keyHash"`
	StoredAt     time.Time       `json:"storedAt"`
	ExpiresAt    time.Time       `json:"expiresAt"`
	AccessedAt   time.Time       `json:"accessedAt"`
	AccessOrder  uint64          `json:"accessOrder"`
	PayloadBytes int64           `json:"payloadBytes"`
	Payload      json.RawMessage `json:"payload"`
	Checksum     string          `json:"checksum,omitempty"`
}

type indexEntry struct {
	size     int64
	accessed time.Time
	order    uint64
	expires  time.Time
}

type flight struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	value   json.RawMessage
	entry   Entry
	err     error
}

// Store is concurrency-safe. Use one live Store per directory; Close before
// reopening to rebuild the on-disk index. Cache files are disposable and their
// checksums detect corruption, not deliberate modification by a local user.
type Store struct {
	mu          sync.Mutex
	root        *os.Root
	opts        Options
	entries     map[string]indexEntry
	bytes       int64
	closed      bool
	disabled    bool
	generation  uint64
	accessOrder uint64
	flights     map[string]*flight
}

func normalizeOptions(o Options) Options {
	if o.MaxBytes <= 0 {
		o.MaxBytes = 32 << 20
	}
	if o.MaxEntries <= 0 {
		o.MaxEntries = 1024
	}
	if o.MaxEntryBytes <= 0 {
		o.MaxEntryBytes = 1 << 20
	}
	o.MaxBytes = min(o.MaxBytes, 256<<20)
	o.MaxEntries = min(o.MaxEntries, 65536)
	o.MaxEntryBytes = min(o.MaxEntryBytes, 8<<20, o.MaxBytes)
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}

// Open owns only parent/Directory. An empty parent explicitly disables disk
// caching and never falls back to the current directory or a real profile.
func Open(parent string, opts Options) (*Store, error) {
	s := &Store{opts: normalizeOptions(opts), entries: map[string]indexEntry{}, flights: map[string]*flight{}}
	if strings.TrimSpace(parent) == "" {
		s.disabled = true
		return s, nil
	}
	parent, err := filepath.Abs(parent)
	if err != nil || noLinkedAncestor(parent) != nil {
		return nil, ErrUnavailable
	}
	if os.MkdirAll(parent, 0700) != nil || noLinkedAncestor(parent) != nil {
		return nil, ErrUnavailable
	}
	p, err := os.OpenRoot(parent)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer p.Close()
	if err = p.Mkdir(Directory, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, ErrUnavailable
	}
	info, err := p.Lstat(Directory)
	if err != nil || !info.IsDir() || linkedFile(info) {
		return nil, ErrUnavailable
	}
	s.root, err = p.OpenRoot(Directory)
	if err != nil {
		return nil, ErrUnavailable
	}
	if err = s.scanLocked(); err != nil {
		s.root.Close()
		return nil, err
	}
	return s, nil
}

func noLinkedAncestor(path string) error {
	for {
		info, err := os.Lstat(path)
		if err == nil && (!info.IsDir() || linkedFile(info)) {
			return ErrUnavailable
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return ErrUnavailable
		}
		parent := filepath.Dir(path)
		if parent == path {
			return nil
		}
		path = parent
	}
}

func hash(text string) string                { sum := sha256.Sum256([]byte(text)); return hex.EncodeToString(sum[:]) }
func filename(nsHash, keyHash string) string { return hash(nsHash+"\x00"+keyHash) + ".json" }

func ownedFile(name string) bool {
	return len(name) == 69 && strings.HasSuffix(name, ".json") && validHash(name[:64])
}

func ownedTemp(name string) bool {
	return len(name) == len(".pending-")+32+len(".tmp") && strings.HasPrefix(name, ".pending-") && strings.HasSuffix(name, ".tmp") && hexOnly(name[9:len(name)-4])
}

func validHash(s string) bool { return len(s) == 64 && hexOnly(s) }
func hexOnly(s string) bool {
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return s != ""
}

func validKey(namespace, key string) bool {
	parts := strings.Split(namespace, ":")
	if len(parts) != 4 || parts[0] != "public" || len(parts[1]) != 2 || parts[2] != "v1" {
		return false
	}
	for _, c := range parts[1] {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	switch parts[3] {
	case "source", "calendar", "discovery", "tmdb":
	default:
		return false
	}
	return key != "" && len(key) <= 2048 && safeString(key) && !sensitiveKeyText(key)
}

func (s *Store) readLocked(name string) (record, int64, bool) {
	var r record
	info, err := s.root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || linkedFile(info) || info.Size() > s.opts.MaxEntryBytes+envelopeAllowance {
		return r, 0, false
	}
	f, err := s.root.Open(name)
	if err != nil {
		return r, 0, false
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return r, 0, false
	}
	b, err := io.ReadAll(io.LimitReader(f, s.opts.MaxEntryBytes+envelopeAllowance+1))
	if err != nil || int64(len(b)) > s.opts.MaxEntryBytes+envelopeAllowance || !validJSON(b, false) {
		return r, 0, false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil || r.Version != version || !validHash(r.Namespace) || !validHash(r.Key) || name != filename(r.Namespace, r.Key) {
		return record{}, 0, false
	}
	checksum := r.Checksum
	r.Checksum = ""
	canonical, err := json.Marshal(r)
	if err != nil || !validHash(checksum) || hash(string(canonical)) != checksum {
		return record{}, 0, false
	}
	r.Checksum = checksum
	now := s.opts.Now()
	if r.StoredAt.IsZero() || r.StoredAt.After(now) || !r.ExpiresAt.After(r.StoredAt) || r.ExpiresAt.Sub(r.StoredAt) > maxTTL || !now.Before(r.ExpiresAt) || r.AccessedAt.Before(r.StoredAt) || r.AccessedAt.After(now) || r.AccessOrder == 0 || r.AccessOrder >= 1<<63 {
		return record{}, 0, false
	}
	if r.PayloadBytes != int64(len(r.Payload)) || r.PayloadBytes > s.opts.MaxEntryBytes || !validJSON(r.Payload, true) {
		return record{}, 0, false
	}
	return r, int64(len(b)), true
}

func (s *Store) listOwnedLocked(visit func(string) error) error {
	f, err := s.root.Open(".")
	if err != nil {
		return ErrUnavailable
	}
	defer f.Close()
	visited := 0
	limit := min(max(s.opts.MaxEntries*4, 4096), 262144)
	for {
		rows, err := f.ReadDir(128)
		for _, row := range rows {
			visited++
			if visited > limit {
				return ErrUnavailable
			}
			if !row.IsDir() && (ownedFile(row.Name()) || ownedTemp(row.Name())) {
				if visit(row.Name()) != nil {
					return ErrUnavailable
				}
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return ErrUnavailable
		}
	}
}

func (s *Store) scanLocked() error {
	err := s.listOwnedLocked(func(name string) error {
		if ownedTemp(name) {
			return s.removeFileLocked(name)
		}
		r, size, ok := s.readLocked(name)
		if !ok {
			return s.removeFileLocked(name)
		}
		s.entries[name] = indexEntry{size: size, accessed: r.AccessedAt, order: r.AccessOrder, expires: r.ExpiresAt}
		s.accessOrder = max(s.accessOrder, r.AccessOrder)
		s.bytes += size
		return nil
	})
	if err != nil {
		return err
	}
	return s.budgetLocked("", 0, false)
}

func (s *Store) removeFileLocked(name string) error {
	// A directory whose name merely resembles a cache file is not ours to
	// remove. Unlinking a recognized symlink never follows its target.
	if info, err := s.root.Lstat(name); err == nil && info.IsDir() && !linkedFile(info) {
		return ErrUnavailable
	}
	if err := s.root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrUnavailable
	}
	if e, ok := s.entries[name]; ok {
		s.bytes -= e.size
		delete(s.entries, name)
	}
	return nil
}

func (s *Store) budgetLocked(replacing string, added int64, newEntry bool) error {
	now := s.opts.Now()
	for name, e := range s.entries {
		if !now.Before(e.expires) {
			if err := s.removeFileLocked(name); err != nil {
				return err
			}
		}
	}
	for {
		old, exists := s.entries[replacing]
		count := len(s.entries)
		if newEntry && !exists {
			count++
		}
		if s.bytes-old.size+added <= s.opts.MaxBytes && count <= s.opts.MaxEntries {
			return nil
		}
		victim := ""
		var oldest time.Time
		var oldestOrder uint64
		for name, e := range s.entries {
			if name == replacing {
				continue
			}
			if victim == "" || e.accessed.Before(oldest) || e.accessed.Equal(oldest) && (e.order < oldestOrder || e.order == oldestOrder && name < victim) {
				victim, oldest, oldestOrder = name, e.accessed, e.order
			}
		}
		if victim == "" {
			return ErrTooLarge
		}
		if err := s.removeFileLocked(victim); err != nil {
			return err
		}
	}
}

func (s *Store) atomicWriteLocked(name string, b []byte) error {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return ErrUnavailable
	}
	tmp := ".pending-" + hex.EncodeToString(random[:]) + ".tmp"
	f, err := s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return ErrUnavailable
	}
	defer s.root.Remove(tmp)
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return ErrUnavailable
	}
	if info, err := s.root.Lstat(name); err == nil && (!info.Mode().IsRegular() || linkedFile(info)) {
		return ErrUnavailable
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrUnavailable
	}
	if s.root.Rename(tmp, name) != nil {
		return ErrUnavailable
	}
	return nil
}

func encodeRecord(r record) ([]byte, error) {
	r.Checksum = ""
	b, err := json.Marshal(r)
	if err != nil {
		return nil, ErrUnsafe
	}
	r.Checksum = hash(string(b))
	b, err = json.Marshal(r)
	if err != nil {
		return nil, ErrUnsafe
	}
	return b, nil
}

func assign(out any, raw json.RawMessage) bool {
	v := reflect.ValueOf(out)
	if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() {
		return false
	}
	next := reflect.New(v.Elem().Type())
	if json.Unmarshal(raw, next.Interface()) != nil {
		return false
	}
	v.Elem().Set(next.Elem())
	return true
}

// Get never exposes a partially decoded value. A missing, expired, unsafe or
// corrupt file is simply a miss. StoredAt is the original network observation,
// not this hit's time; callers should preserve it in their memory-cache TTL.
func (s *Store) Get(namespace, key string, out any) (Entry, bool) {
	if s == nil || !validKey(namespace, key) {
		return Entry{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getLocked(namespace, key, out)
}

func (s *Store) getLocked(namespace, key string, out any) (Entry, bool) {
	if s.disabled || s.closed {
		return Entry{}, false
	}
	name := filename(hash(namespace), hash(key))
	r, size, ok := s.readLocked(name)
	if !ok {
		_ = s.removeFileLocked(name)
		return Entry{}, false
	}
	if !assign(out, r.Payload) {
		return Entry{}, false
	}
	if old, ok := s.entries[name]; ok {
		s.bytes -= old.size
	}
	s.entries[name] = indexEntry{size: size, accessed: r.AccessedAt, order: r.AccessOrder, expires: r.ExpiresAt}
	s.bytes += size
	r.AccessedAt = s.opts.Now()
	s.accessOrder = max(s.accessOrder, r.AccessOrder) + 1
	r.AccessOrder = s.accessOrder
	if b, err := encodeRecord(r); err == nil && r.AccessedAt.Before(r.ExpiresAt) && int64(len(b)) <= s.opts.MaxBytes && s.budgetLocked(name, int64(len(b)), false) == nil && s.atomicWriteLocked(name, b) == nil {
		if old, ok := s.entries[name]; ok {
			s.bytes -= old.size
		}
		s.bytes += int64(len(b))
		s.entries[name] = indexEntry{size: int64(len(b)), accessed: r.AccessedAt, order: r.AccessOrder, expires: r.ExpiresAt}
	}
	return Entry{StoredAt: r.StoredAt, ExpiresAt: r.ExpiresAt, Hit: true}, true
}

func (s *Store) prepare(value any) (json.RawMessage, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, ErrUnsafe
	}
	if int64(len(raw)) > s.opts.MaxEntryBytes {
		return nil, ErrTooLarge
	}
	if !validJSON(raw, true) {
		return nil, ErrUnsafe
	}
	return raw, nil
}

func (s *Store) putLocked(namespace, key string, raw json.RawMessage, ttl time.Duration) (Entry, error) {
	if s.disabled {
		return Entry{}, ErrDisabled
	}
	if s.closed {
		return Entry{}, ErrUnavailable
	}
	now := s.opts.Now().UTC()
	s.accessOrder++
	r := record{Version: version, Namespace: hash(namespace), Key: hash(key), StoredAt: now, ExpiresAt: now.Add(ttl), AccessedAt: now, AccessOrder: s.accessOrder, PayloadBytes: int64(len(raw)), Payload: raw}
	b, err := encodeRecord(r)
	if err != nil {
		return Entry{}, err
	}
	if int64(len(b)) > s.opts.MaxBytes {
		return Entry{}, ErrTooLarge
	}
	name := filename(r.Namespace, r.Key)
	if err = s.budgetLocked(name, int64(len(b)), true); err != nil {
		return Entry{}, err
	}
	if err = s.atomicWriteLocked(name, b); err != nil {
		return Entry{}, err
	}
	if old, ok := s.entries[name]; ok {
		s.bytes -= old.size
	}
	s.entries[name] = indexEntry{size: int64(len(b)), accessed: now, order: r.AccessOrder, expires: r.ExpiresAt}
	s.bytes += int64(len(b))
	return Entry{StoredAt: now, ExpiresAt: r.ExpiresAt}, nil
}

// Put accepts only public DTOs and positive TTLs of at most 30 days. Committed
// files obey the byte budget; an atomic replacement can temporarily add one
// bounded entry while its temporary file is being synced.
func (s *Store) Put(namespace, key string, value any, ttl time.Duration) error {
	if s == nil {
		return ErrUnavailable
	}
	if !validKey(namespace, key) {
		return ErrInvalidKey
	}
	if ttl <= 0 || ttl > maxTTL {
		return ErrInvalidTTL
	}
	raw, err := s.prepare(value)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.putLocked(namespace, key, raw, ttl)
	return err
}

func (s *Store) Stats() Stats {
	if s == nil {
		return Stats{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed && !s.disabled {
		_ = s.budgetLocked("", 0, false)
	}
	return Stats{Entries: len(s.entries), Bytes: s.bytes, MaxEntries: s.opts.MaxEntries, MaxBytes: s.opts.MaxBytes}
}

// Clear removes only recognizable cache files in this Store's fixed child
// namespace, not parent, image caches, unknown files or subdirectories. Work
// that started before Clear may finish for its callers but cannot repopulate it.
func (s *Store) Clear() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.generation++
	if s.disabled {
		return nil
	}
	if s.closed {
		return ErrUnavailable
	}
	return s.listOwnedLocked(s.removeFileLocked)
}

// Close releases the directory handle. It does not delete cache files.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	s.generation++
	for _, f := range s.flights {
		f.cancel()
	}
	if s.root != nil && s.root.Close() != nil {
		return ErrUnavailable
	}
	return nil
}

// Load coalesces concurrent misses. Its shared fetch has a 30-second deadline;
// an individual waiter's cancellation does not cancel other waiters. The fetch
// is canceled when no waiters remain. Provider errors are not persisted or
// echoed, because they may contain authorized URLs or credentials.
func (s *Store) Load(ctx context.Context, namespace, key string, out any, ttl time.Duration, fetch func(context.Context) (any, error)) (Entry, error) {
	if s == nil {
		return Entry{}, ErrUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}
	if !validKey(namespace, key) {
		return Entry{}, ErrInvalidKey
	}
	if ttl <= 0 || ttl > maxTTL {
		return Entry{}, ErrInvalidTTL
	}
	if fetch == nil {
		return Entry{}, ErrFetch
	}
	if e, ok := s.Get(namespace, key, out); ok {
		return e, nil
	}
	id := filename(hash(namespace), hash(key))
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return Entry{}, ErrUnavailable
	}
	f := s.flights[id]
	if f == nil {
		// A previous flight may have committed between our first Get and this
		// lock; avoid starting a second fetch after its flight was removed.
		if e, ok := s.getLocked(namespace, key, out); ok {
			s.mu.Unlock()
			return e, nil
		}
		shared, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		f = &flight{done: make(chan struct{}), cancel: cancel}
		s.flights[id] = f
		generation := s.generation
		go s.runLoad(shared, namespace, key, id, ttl, generation, f, fetch)
	}
	f.waiters++
	s.mu.Unlock()
	select {
	case <-ctx.Done():
		s.mu.Lock()
		f.waiters--
		if f.waiters == 0 {
			f.cancel()
		}
		s.mu.Unlock()
		return Entry{}, ctx.Err()
	case <-f.done:
		if f.err != nil {
			return Entry{}, f.err
		}
		if !assign(out, f.value) {
			return Entry{}, ErrOutput
		}
		return f.entry, nil
	}
}

func (s *Store) runLoad(ctx context.Context, namespace, key, id string, ttl time.Duration, generation uint64, f *flight, fetch func(context.Context) (any, error)) {
	defer f.cancel()
	value, err := fetch(ctx)
	var raw json.RawMessage
	if ctx.Err() != nil {
		err = ctx.Err()
	} else if err != nil {
		err = ErrFetch
	} else {
		raw, err = s.prepare(value)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f.err, f.value = err, raw
	if err == nil {
		now := s.opts.Now()
		f.entry = Entry{StoredAt: now, ExpiresAt: now.Add(ttl)}
		if generation == s.generation && !s.closed && !s.disabled {
			// A disk failure must not turn a valid public network response into
			// an application failure. Validation errors were handled above.
			if entry, putErr := s.putLocked(namespace, key, raw, ttl); putErr == nil {
				f.entry = entry
			}
		}
	}
	delete(s.flights, id)
	close(f.done)
}
