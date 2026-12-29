package plugin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWatchlistFailedWriteDoesNotChangeSelection(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(file, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &WatchlistStore{path: filepath.Join(file, "list.json"), entries: []WatchlistEntry{{ID: "kept", Title: "original"}}}
	if s.Add(WatchlistEntry{ID: "new"}) == nil || s.Has("new") {
		t.Fatal("failed add changed the selection")
	}
	if s.Add(WatchlistEntry{ID: "kept", Title: "changed"}) == nil || s.List()[0].Title != "original" {
		t.Fatal("failed edit changed the title")
	}
	if s.Remove("kept") == nil || !s.Has("kept") {
		t.Fatal("failed remove lost the selection")
	}
}

func TestWatchlistStorePersistsAndOrders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "emby-watchlist.json")
	s, err := NewWatchlistStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Add(WatchlistEntry{ID: "a", Title: "A", AddedAt: 10}); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(WatchlistEntry{ID: "b", Title: "B", AddedAt: 20}); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(WatchlistEntry{ID: "a", Title: "A2", AddedAt: 30}); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewWatchlistStore(path)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.List()
	if len(got) != 2 || got[0].ID != "a" || got[0].Title != "A2" || got[1].ID != "b" {
		t.Fatalf("list = %+v", got)
	}
	if !reopened.Has("a") || !reopened.Has("b") {
		t.Fatal("missing expected entries")
	}
	if err := reopened.Remove("a"); err != nil {
		t.Fatal(err)
	}
	if reopened.Has("a") || len(reopened.List()) != 1 {
		t.Fatalf("after remove = %+v", reopened.List())
	}
}
