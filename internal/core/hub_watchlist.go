package core

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"douyin/internal/atomicfile"
	"douyin/internal/hub"
)

type watchlistRecord struct {
	Source   string `json:"source"`
	ID       string `json:"id"`
	Title    string `json:"title"`
	Author   string `json:"author,omitempty"`
	Cover    string `json:"cover,omitempty"`
	Backdrop string `json:"backdrop,omitempty"`
	TMDBID   string `json:"tmdbId,omitempty"`
	Kind     string `json:"kind,omitempty"`
	AddedAt  int64  `json:"addedAt"`
}

type coreWatchlist struct {
	mu    sync.Mutex
	path  string
	items []watchlistRecord
}

func watchlistExtra(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

var coreWatchlists sync.Map

func (c *Core) watchlistStore() *coreWatchlist {
	path := ""
	if c.env != nil && strings.TrimSpace(c.env.profileDir) != "" {
		path = filepath.Join(c.env.profileDir, "hub-watchlist.json")
	}
	key := path
	if key == "" {
		key = fmt.Sprintf("memory:%p", c)
	}
	v, _ := coreWatchlists.LoadOrStore(key, &coreWatchlist{path: path})
	s := v.(*coreWatchlist)
	s.mu.Lock()
	defer s.mu.Unlock()
	if path != "" && s.items == nil {
		if raw, err := os.ReadFile(path); err == nil && len(raw) > 0 {
			_ = json.Unmarshal(raw, &s.items)
		}
	}
	return s
}

func (s *coreWatchlist) saveLocked() error {
	if s.path == "" {
		return nil
	}
	raw, err := json.Marshal(s.items)
	if err != nil {
		return err
	}
	return atomicfile.Write(s.path, raw, 0o600)
}

func (c *Core) watchlistHTTP(r *http.Request) (any, error) {
	s := c.watchlistStore()
	switch r.Method {
	case http.MethodPut:
		var card MediaCard
		if err := decodeBody(r, &card); err != nil {
			return nil, err
		}
		if _, ok := c.parseMode(string(card.Source)); !ok || strings.TrimSpace(card.ID) == "" {
			return nil, errBadRequest("待看缺少来源或内容 ID")
		}
		kind, _ := card.Extra["contentKind"].(string)
		rec := watchlistRecord{Source: string(card.Source), ID: card.ID, Title: card.Title,
			Author: card.Author, Cover: rawCover(card.Cover), Kind: kind, AddedAt: time.Now().UnixMilli(),
			Backdrop: watchlistExtra(card.Extra, "backdrop", "backdropUrl"),
			TMDBID:   watchlistExtra(card.Extra, "tmdbId", "tmdb_id")}
		s.mu.Lock()
		defer s.mu.Unlock()
		replaced := false
		for i := range s.items {
			if s.items[i].Source == rec.Source && s.items[i].ID == rec.ID {
				rec.AddedAt = s.items[i].AddedAt
				if rec.Cover == "" {
					rec.Cover = s.items[i].Cover
				}
				if rec.Backdrop == "" {
					rec.Backdrop = s.items[i].Backdrop
				}
				if rec.TMDBID == "" {
					rec.TMDBID = s.items[i].TMDBID
				}
				if rec.Kind == "" {
					rec.Kind = s.items[i].Kind
				}
				s.items[i] = rec
				replaced = true
				break
			}
		}
		if !replaced {
			s.items = append(s.items, rec)
		}
		return map[string]bool{"ok": true}, s.saveLocked()
	case http.MethodDelete:
		q := r.URL.Query()
		if q.Get("source") == "" || q.Get("id") == "" {
			return nil, errBadRequest("缺少来源或内容 ID")
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		out := s.items[:0]
		for _, it := range s.items {
			if it.Source == q.Get("source") && it.ID == q.Get("id") {
				continue
			}
			out = append(out, it)
		}
		s.items = out
		return map[string]bool{"ok": true}, s.saveLocked()
	default:
		s.mu.Lock()
		defer s.mu.Unlock()
		items := append([]watchlistRecord(nil), s.items...)
		cards := make([]MediaCard, 0, len(items))
		for _, it := range items {
			m, ok := c.parseMode(it.Source)
			if !ok {
				continue
			}
			hi := hub.Item{Source: hubSource(m), ID: it.ID, Title: it.Title, Author: it.Author, Cover: it.Cover, ContentKind: it.Kind}
			card := c.itemCard(hi)
			if card.Extra == nil {
				card.Extra = map[string]any{}
			}
			if it.Kind != "" {
				card.Extra["contentKind"] = it.Kind
			}
			if it.Backdrop != "" {
				card.Extra["backdrop"] = it.Backdrop
			}
			if it.TMDBID != "" {
				card.Extra["tmdbId"] = it.TMDBID
			}
			card.Extra["watchlist"] = true
			cards = append(cards, card)
		}
		return cards, nil
	}
}
