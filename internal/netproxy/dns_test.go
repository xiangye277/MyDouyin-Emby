package netproxy

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// aResolver is a resolver that answers over HTTPS with a table, and counts what
// it was asked.
func aResolver(t *testing.T, answers map[string][]string) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var asked atomic.Int64
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		name := strings.TrimSuffix(r.URL.Query().Get("name"), ".")
		w.Header().Set("Content-Type", "application/dns-json")
		var body strings.Builder
		body.WriteString(`{"Status":0,"Answer":[`)
		for i, a := range answers[name] {
			if i > 0 {
				body.WriteString(",")
			}
			fmt.Fprintf(&body, `{"name":"%s.","TTL":60,"type":1,"data":"%s"}`, name, a)
		}
		body.WriteString("]}")
		w.Write([]byte(body.String()))
	}))
	t.Cleanup(srv.Close)
	return srv, &asked
}

// useResolver points the dialer at a resolver of the test's making.
func useResolver(t *testing.T, srv *httptest.Server, path string) {
	t.Helper()
	oldServers, oldTLS := dohServers, dohTLS
	t.Cleanup(func() {
		dohServers, dohTLS = oldServers, oldTLS
		resetDNS()
	})
	dohServers = []dohServer{{name: "127.0.0.1", addr: strings.TrimPrefix(srv.URL, "https://"), path: path}}
	dohTLS = srv.Client().Transport.(*http.Transport).TLSClientConfig
	resetDNS()
}

// aListener is a TCP port that accepts and says nothing, standing in for a
// site the resolver is asked about.
func aListener(t *testing.T) (string, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	return host, port
}

// TestAnAddressThatWorksIsTakenAsItIs: a healthy network costs nothing — the
// resolver is never asked.
func TestAnAddressThatWorksIsTakenAsItIs(t *testing.T) {
	host, port := aListener(t)
	srv, asked := aResolver(t, map[string][]string{})
	useResolver(t, srv, "/dns-query")
	c, err := FallbackDial(context.Background(), "tcp", net.JoinHostPort(host, port))
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if asked.Load() != 0 {
		t.Fatalf("the resolver was asked %d times for an address that answered", asked.Load())
	}
}

// TestAnIpLiteralIsDialledAsGiven: an address is an address.
func TestAnIpLiteralIsDialledAsGiven(t *testing.T) {
	host, port := aListener(t)
	srv, asked := aResolver(t, map[string][]string{})
	useResolver(t, srv, "/dns-query")
	c, err := FallbackDial(context.Background(), "tcp", net.JoinHostPort(host, port))
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if asked.Load() != 0 {
		t.Fatal("an ip literal was resolved")
	}
}

// TestTheResolverAnswersWhenTheNameServiceDoesNot: a name the system cannot
// place is asked of an encrypted resolver, and the address it gives is dialed.
func TestTheResolverAnswersWhenTheNameServiceDoesNot(t *testing.T) {
	host, port := aListener(t)
	const name = "only-the-resolver-knows.invalid"
	srv, asked := aResolver(t, map[string][]string{name: {host}})
	useResolver(t, srv, "/dns-query")
	c, err := FallbackDial(context.Background(), "tcp", net.JoinHostPort(name, port))
	if err != nil {
		t.Fatalf("the resolver's answer was not dialed: %v", err)
	}
	c.Close()
	if asked.Load() == 0 {
		t.Fatal("the resolver was not asked")
	}
}

// TestALearnedAddressIsAskedForAgainOnlyWhenItStopsWorking: the address is
// kept, so the next connection skips both the failing name service and the
// resolver.
func TestALearnedAddressIsAskedForAgainOnlyWhenItStops(t *testing.T) {
	host, port := aListener(t)
	const name = "kept.invalid"
	srv, asked := aResolver(t, map[string][]string{name: {host}})
	useResolver(t, srv, "/dns-query")
	addr := net.JoinHostPort(name, port)
	for i := 0; i < 3; i++ {
		c, err := FallbackDial(context.Background(), "tcp", addr)
		if err != nil {
			t.Fatalf("try %d: %v", i, err)
		}
		c.Close()
	}
	if got := asked.Load(); got != 1 {
		t.Fatalf("the resolver was asked %d times for one working answer", got)
	}
	if addrs := remembered(name); len(addrs) != 1 || addrs[0] != host {
		t.Fatalf("the address kept is %v", addrs)
	}
}

// TestAResolverThatAnswersNothingIsNotBelieved: a resolver with no address for
// the name leaves the connection failing rather than looping.
func TestAResolverThatAnswersNothingIsNotBelieved(t *testing.T) {
	_, port := aListener(t)
	const name = "nowhere.invalid"
	srv, _ := aResolver(t, map[string][]string{})
	useResolver(t, srv, "/dns-query")
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if c, err := FallbackDial(ctx, "tcp", net.JoinHostPort(name, port)); err == nil {
		c.Close()
		t.Fatal("a name nothing knows was connected")
	}
}
