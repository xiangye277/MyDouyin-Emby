package meta

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestTheProviderTransportIsSharedAndProxied: a transport carries a pool of
// connections, so every provider must share one — and it must ask the system
// for a proxy, which is the only way out of the networks these sites are
// blocked from.
func TestTheProviderTransportIsSharedAndProxied(t *testing.T) {
	a, b := metaTransport(), metaTransport()
	if a != b {
		t.Fatal("every call built its own transport, and so its own pool")
	}
	tr, ok := a.(*http.Transport)
	if !ok {
		t.Fatalf("the transport is %T", a)
	}
	if tr.Proxy == nil {
		t.Fatal("the transport asks no proxy: a blocked network would fail every call")
	}
	req, err := http.NewRequest(http.MethodGet, "https://api.themoviedb.org/3/configuration", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Proxy(req); err != nil {
		t.Fatalf("the proxy lookup failed: %v", err)
	}
}

// A client the caller builds is left alone: the app may have its own pool.
func TestAClientsOwnHTTPIsNotOverridden(t *testing.T) {
	own := &http.Client{}
	c := &Client{HTTP: own}
	if got := c.httpClient(); got != own {
		t.Fatal("the client's own http.Client was replaced")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"results":[]}`))
	}))
	t.Cleanup(srv.Close)
	c2 := &Client{TMDBBase: srv.URL, TMDBKey: "k", HTTP: srv.Client()}
	if _, err := c2.TMDBSearch(t.Context(), "x"); err != nil {
		t.Fatal(err)
	}
}
