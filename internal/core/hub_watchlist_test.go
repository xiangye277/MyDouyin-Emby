package core

import "testing"

func TestWatchlistMemoryStoreStablePerCore(t *testing.T) {
	c := &Core{env: &env{cacheDir: t.TempDir()}}
	s1 := c.watchlistStore()
	s1.mu.Lock()
	s1.items = append(s1.items, watchlistRecord{Source: "emby", ID: "x", Title: "X"})
	s1.mu.Unlock()
	s2 := c.watchlistStore()
	s2.mu.Lock()
	defer s2.mu.Unlock()
	if len(s2.items) != 1 || s2.items[0].ID != "x" {
		t.Fatalf("memory store not shared: %+v", s2.items)
	}
}

func TestHubWatchlistPutListDelete(t *testing.T) {
	c := startEmbyTestCore(t, Config{})
	m := embyTestManifest()
	m.ID = "emby"
	registerFakeEmby(t, c, m, &fakeEmbyInstance{})
	const path = "/api/v1/hub/watchlist"

	embyHubCall(t, c, "PUT", path, MediaCard{Source: "emby", ID: "movie-1", Title: "星际穿越",
		Extra: map[string]any{"backdrop": "https://img/backdrop.jpg", "tmdbId": "157336", "contentKind": "movie"}}, nil)
	embyHubCall(t, c, "PUT", path, MediaCard{Source: "emby", ID: "movie-1", Title: "星际穿越 4K"}, nil)
	var cards []MediaCard
	embyHubCall(t, c, "GET", path, nil, &cards)
	if len(cards) != 1 || cards[0].Title != "星际穿越 4K" {
		t.Fatalf("watchlist = %+v; want one updated card", cards)
	}
	if watchlist, _ := cards[0].Extra["watchlist"].(bool); !watchlist {
		t.Fatalf("extra.watchlist missing: %+v", cards[0].Extra)
	}
	if cards[0].Extra["backdrop"] != "https://img/backdrop.jpg" || cards[0].Extra["tmdbId"] != "157336" || cards[0].Extra["contentKind"] != "movie" {
		t.Fatalf("watchlist extras = %+v", cards[0].Extra)
	}

	embyHubCall(t, c, "DELETE", path+"?source=emby&id=movie-1", nil, nil)
	cards = nil
	embyHubCall(t, c, "GET", path, nil, &cards)
	if len(cards) != 0 {
		t.Fatalf("watchlist after delete = %+v; want empty", cards)
	}
}

func TestEmbySubscriptionsFreshProfile(t *testing.T) {
	c := startEmbyTestCore(t, Config{})
	m := embyTestManifest()
	m.ID = "emby"
	registerFakeEmby(t, c, m, &fakeEmbyInstance{})
	const path = "/api/v1/hub/subscriptions"
	embyHubCall(t, c, "PUT", path, MediaCard{Source: "emby", ID: "series", Title: "模拟剧集"}, nil)
	var cards []MediaCard
	embyHubCall(t, c, "GET", path, nil, &cards)
	if len(cards) != 1 || cards[0].Extra["subscription"] != true {
		t.Fatal("missing subscription on fresh profile")
	}
	embyHubCall(t, c, "DELETE", path+"?source=emby&id=series", nil, nil)
	embyHubCall(t, c, "GET", path, nil, &cards)
	if len(cards) != 0 {
		t.Fatal("subscription not removed")
	}
}
