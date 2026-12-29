package plugin

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
)

// WatchlistEntry is a title the user explicitly put on the "待看" shelf:
// separate from HistoryEntry (already started) and from Social.Collected.
type WatchlistEntry struct {
	Source      string `json:"source,omitempty"`
	ID          string `json:"id"`
	Title       string `json:"title"`
	PosterURL   string `json:"cover,omitempty"`
	BackdropURL string `json:"backdrop,omitempty"`
	TMDBID      string `json:"tmdbId,omitempty"`
	AddedAt     int64  `json:"addedAt"`
}

// WatchlistStore is a thread-safe JSON store; path == "" keeps it in memory.
type WatchlistStore struct {
	mu      sync.Mutex
	path    string
	entries []WatchlistEntry
}

func NewWatchlistStore(path string) (*WatchlistStore, error) {
	path = strings.TrimSpace(path)
	s := &WatchlistStore{path: path}
	if path == "" {
		return s, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, err
	}
	if strings.TrimSpace(string(raw)) == "" {
		return s, nil
	}
	if err := json.Unmarshal(raw, &s.entries); err != nil {
		return nil, err
	}
	s.normalizeLocked()
	return s, nil
}

func (s *WatchlistStore) normalizeLocked() {
	out := s.entries[:0]
	seen := map[string]bool{}
	for _, e := range s.entries {
		e.ID = strings.TrimSpace(e.ID)
		if e.ID == "" || seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		out = append(out, e)
	}
	s.entries = out
	slices.SortStableFunc(s.entries, func(a, b WatchlistEntry) int {
		if a.AddedAt == b.AddedAt {
			return strings.Compare(a.ID, b.ID)
		}
		if a.AddedAt > b.AddedAt {
			return -1
		}
		return 1
	})
}

func (s *WatchlistStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	raw, err := json.Marshal(s.entries)
	if err != nil {
		return err
	}
	return writeFileAtomic0600(s.path, raw)
}

func (s *WatchlistStore) List() []WatchlistEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.entries)
}

func (s *WatchlistStore) Has(id string) bool {
	id = strings.TrimSpace(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.entries, func(e WatchlistEntry) bool { return e.ID == id })
}

func (s *WatchlistStore) Add(e WatchlistEntry) error {
	e.ID = strings.TrimSpace(e.ID)
	if e.ID == "" {
		return errors.New("watchlist entry id is empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := slices.Clone(s.entries)
	for i := range s.entries {
		if s.entries[i].ID == e.ID {
			s.entries[i] = e
			return s.commitLocked(previous)
		}
	}
	s.entries = append(s.entries, e)
	return s.commitLocked(previous)
}

// A failed write must not leave a phantom selection in the live UI.
func (s *WatchlistStore) commitLocked(previous []WatchlistEntry) error {
	s.normalizeLocked()
	if err := s.saveLocked(); err != nil {
		s.entries = previous
		return err
	}
	return nil
}

func (s *WatchlistStore) Remove(id string) error {
	id = strings.TrimSpace(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := slices.Clone(s.entries)
	s.entries = slices.DeleteFunc(s.entries, func(e WatchlistEntry) bool { return e.ID == id })
	if len(s.entries) == len(previous) {
		return nil
	}
	return s.commitLocked(previous)
}
