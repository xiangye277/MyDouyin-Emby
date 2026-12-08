package app

import (
	"testing"

	"douyin/internal/emby"
)

// signedInEmby is an Emby mode that thinks it has a session, with no
// network behind it: what navigation and sign-out must keep tidy.
func signedInEmby(t *testing.T) (*app, *embyApp) {
	t.Helper()
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.mode = modeEmby
	e := a.ensureEmby()
	e.cfg = emby.Config{ServerURL: "http://127.0.0.1:9", Token: "tok", UserID: "u1", UserName: "alice"}
	e.svc.SetConfig(e.cfg)
	e.checked = true
	t.Cleanup(func() { a.embyStopPlayer() })
	return a, e
}

func TestEmbySelectRootStopsPlayer(t *testing.T) {
	a, e := signedInEmby(t)
	item := emby.Item{ID: "i1", Name: "沙丘", Type: "Movie"}
	e.player = &embyPlayer{item: item, svc: e.svc}
	e.push(&embyPage{kind: embyPagePlayer, item: item})
	if !a.embyPlaying() {
		t.Fatal("a player page on top is not playing")
	}
	a.embySelectRoot(e, embyRootHome)
	if e.player != nil {
		t.Fatal("the player outlived the page it played on")
	}
	if len(e.stack) != 0 {
		t.Fatalf("stack left %d pages", len(e.stack))
	}
	if e.root != embyRootHome {
		t.Fatalf("root = %v", e.root)
	}
}

func TestEmbyEscapeClosesMenusThenPages(t *testing.T) {
	a, e := signedInEmby(t)
	p := &embyPlayer{item: emby.Item{ID: "i1"}, svc: e.svc, qualityOpen: true}
	e.player = p
	e.push(&embyPage{kind: embyPagePlayer, item: p.item})

	a.embyEscape() // the quality menu first
	if p.qualityOpen {
		t.Fatal("Escape left the menu open")
	}
	if e.player != p {
		t.Fatal("Escape took the player away with the menu")
	}
	a.embyEscape() // then the player page
	if e.player != nil || len(e.stack) != 0 {
		t.Fatal("Escape left the player page open")
	}
	e.push(&embyPage{kind: embyPageDetail, item: emby.Item{ID: "i2"}})
	a.embyEscape()
	if len(e.stack) != 0 {
		t.Fatal("Escape left the detail page open")
	}
}

func TestEmbySignOutForgetsTheSession(t *testing.T) {
	a, e := signedInEmby(t)
	e.lib = emby.View{ID: "lib1", Name: "电影"}
	e.libList = newEmbyList(emby.ItemsQuery{ParentID: "lib1"})
	e.favorites = newEmbyList(emby.ItemsQuery{})
	e.searchTerm = "星际"
	e.detail = embyDetail{item: emby.Item{ID: "i1"}}
	e.push(&embyPage{kind: embyPageDetail, item: emby.Item{ID: "i1"}})

	a.embySignOut()

	if e.cfg.SignedIn() {
		t.Fatal("still signed in")
	}
	if e.lib.ID != "" || e.libList != nil || e.favorites != nil || e.searchTerm != "" {
		t.Fatalf("library, favorites or search survived: lib=%v list=%v favs=%v term=%q",
			e.lib.ID, e.libList, e.favorites, e.searchTerm)
	}
	if e.detail.item.ID != "" || len(e.stack) != 0 {
		t.Fatalf("detail or pages survived: %q %d", e.detail.item.ID, len(e.stack))
	}
	if e.root != embyRootSetup {
		t.Fatalf("root = %v, want the server page", e.root)
	}
	if a.embyCfg.Token != "" {
		t.Fatal("the settings kept the token")
	}
}

func TestEmbyPatchUserDataReachesEveryCopy(t *testing.T) {
	a, e := signedInEmby(t)
	item := emby.Item{ID: "i9", Name: "银翼杀手", Type: "Movie"}
	e.detail.item = item
	e.detail.episodes = []emby.Item{{ID: "e1"}, item}
	e.libList = newEmbyList(emby.ItemsQuery{})
	e.libList.items = []emby.Item{item}
	e.home.favorites = []emby.Item{item}
	e.player = &embyPlayer{item: item}

	a.embyPatchUserData("i9", func(u *emby.UserData) { u.IsFavorite = true })

	if e.detail.item.UserData == nil || !e.detail.item.UserData.IsFavorite {
		t.Fatal("detail item was not patched")
	}
	if e.libList.items[0].UserData == nil || !e.libList.items[0].UserData.IsFavorite {
		t.Fatal("list item was not patched")
	}
	if e.home.favorites[0].UserData == nil {
		t.Fatal("shelf item was not patched")
	}
	if e.player.item.UserData == nil {
		t.Fatal("the player's item was not patched")
	}
}
