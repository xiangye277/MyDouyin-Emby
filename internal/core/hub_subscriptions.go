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

type subscriptionCalendar struct {
	Source           string `json:"source"`
	ID               string `json:"id"`
	Title            string `json:"title"`
	TMDBID           string `json:"tmdbId,omitempty"`
	NextAirDate      string `json:"nextAirDate,omitempty"`
	NextSeason       int    `json:"nextSeason,omitempty"`
	NextEpisode      int    `json:"nextEpisode,omitempty"`
	NextEpisodeTitle string `json:"nextEpisodeTitle,omitempty"`
	Status           string `json:"status,omitempty"`
	Error            string `json:"error,omitempty"`
}

func (c *Core) subscriptionsCalendarHTTP(r *http.Request) (any, error) {
	s := c.subscriptionsStore()
	s.mu.Lock()
	items := append([]watchlistRecord(nil), s.items...)
	s.mu.Unlock()
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("MYEMBY_GATEWAY_URL")), "/")
	if base == "" {
		base = "http://127.0.0.1:8787"
	}
	cli := &http.Client{Timeout: 4 * time.Second}
	out := make([]subscriptionCalendar, 0, len(items))
	for _, it := range items {
		row := subscriptionCalendar{Source: it.Source, ID: it.ID, Title: it.Title, TMDBID: it.TMDBID}
		if it.TMDBID == "" {
			row.Error = "缺少 TMDB ID，暂无排期"
			out = append(out, row)
			continue
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, fmt.Sprintf("%s/v1/calendar?tmdb=%s", base, it.TMDBID), nil)
		if err != nil {
			row.Error = err.Error()
			out = append(out, row)
			continue
		}
		resp, err := cli.Do(req)
		if err != nil {
			row.Error = "排期服务不可用"
			out = append(out, row)
			continue
		}
		var env struct {
			Status string `json:"status"`
			Next   *struct {
				AirDate string `json:"air_date"`
				Season  int    `json:"season"`
				Episode int    `json:"episode"`
				Name    string `json:"name"`
			} `json:"next_episode_to_air"`
		}
		err = json.NewDecoder(resp.Body).Decode(&env)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			row.Error = "暂无排期"
			out = append(out, row)
			continue
		}
		row.Status = env.Status
		if env.Next != nil {
			row.NextAirDate = env.Next.AirDate
			row.NextSeason, row.NextEpisode, row.NextEpisodeTitle = env.Next.Season, env.Next.Episode, env.Next.Name
		}
		out = append(out, row)
	}
	return out, nil
}

type subscriptionStore struct {
	mu    sync.Mutex
	path  string
	items []watchlistRecord
}

var subscriptionStores sync.Map

func (c *Core) subscriptionsStore() *subscriptionStore {
	path := ""
	if c.env != nil && strings.TrimSpace(c.env.profileDir) != "" {
		path = filepath.Join(c.env.profileDir, "hub-subscriptions.json")
	}
	key := path
	if key == "" {
		key = "memory-sub:" + c.env.cacheDir
	}
	v, _ := subscriptionStores.LoadOrStore(key, &subscriptionStore{path: path})
	s := v.(*subscriptionStore)
	s.mu.Lock()
	defer s.mu.Unlock()
	if path != "" && s.items == nil {
		if raw, err := os.ReadFile(path); err == nil && len(raw) > 0 {
			_ = json.Unmarshal(raw, &s.items)
		}
	}
	return s
}

func (s *subscriptionStore) save() error {
	if s.path == "" {
		return nil
	}
	raw, err := json.Marshal(s.items)
	if err != nil {
		return err
	}
	return atomicfile.Write(s.path, raw, 0o600)
}

func (c *Core) subscriptionsHTTP(r *http.Request) (any, error) {
	s := c.subscriptionsStore()
	switch r.Method {
	case http.MethodPut:
		var card MediaCard
		if err := decodeBody(r, &card); err != nil {
			return nil, err
		}
		if _, ok := c.parseMode(string(card.Source)); !ok || strings.TrimSpace(card.ID) == "" {
			return nil, errBadRequest("订阅缺少来源或内容 ID")
		}
		kind, _ := card.Extra["contentKind"].(string)
		rec := watchlistRecord{Source: string(card.Source), ID: card.ID, Title: card.Title,
			Author: card.Author, Cover: rawCover(card.Cover), Kind: kind, AddedAt: time.Now().UnixMilli(),
			Backdrop: watchlistExtra(card.Extra, "backdrop", "backdropUrl"),
			TMDBID:   watchlistExtra(card.Extra, "tmdbId", "tmdb_id")}
		s.mu.Lock()
		defer s.mu.Unlock()
		found := false
		for i := range s.items {
			if s.items[i].Source == rec.Source && s.items[i].ID == rec.ID {
				rec.AddedAt = s.items[i].AddedAt
				s.items[i] = rec
				found = true
				break
			}
		}
		if !found {
			s.items = append(s.items, rec)
		}
		return map[string]bool{"ok": true}, s.save()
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
		return map[string]bool{"ok": true}, s.save()
	default:
		s.mu.Lock()
		defer s.mu.Unlock()
		cards := make([]MediaCard, 0, len(s.items))
		for _, it := range s.items {
			m, ok := c.parseMode(it.Source)
			if !ok {
				continue
			}
			hi := hubItemFor(it, m)
			card := c.itemCard(hi)
			if card.Extra == nil {
				card.Extra = map[string]any{}
			}
			card.Extra["subscription"] = true
			if it.TMDBID != "" {
				card.Extra["tmdbId"] = it.TMDBID
			}
			if it.Backdrop != "" {
				card.Extra["backdrop"] = it.Backdrop
			}
			cards = append(cards, card)
		}
		return cards, nil
	}
}

// hubItemFor is shared by local list stores to avoid duplicating the card mapping.
func hubItemFor(it watchlistRecord, m Mode) hub.Item {
	return hub.Item{Source: hubSource(m), ID: it.ID, Title: it.Title, Author: it.Author, Cover: it.Cover, ContentKind: it.Kind}
}
