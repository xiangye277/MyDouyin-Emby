package netproxy

// FallbackDial is the dial the providers and the picture loader use.

// A viewer's network often answers the wrong address for the sites a film
// library borrows from: a poisoned resolver hands back an address that either
// refuses the connection or never answers, while the site itself is perfectly
// reachable. The dialer here takes the system's answer when it works — which is
// every healthy network, and costs nothing — and, only when that fails, asks an
// encrypted resolver for the address and dials that. The certificate is still
// checked against the name, so a wrong answer cannot pass for the site.

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// dohServer is a resolver that answers over HTTPS, with the address of the
// resolver itself given, so asking it never needs a working name service. addr
// is that address, host and port.
type dohServer struct {
	name string
	addr string
	path string
}

// dohServers are tried in order. The first two answer inside mainland China;
// the other two answer elsewhere, and are the ones a viewer abroad reaches.
var dohServers = []dohServer{
	{"doh.pub", "1.12.12.12:443", "/dns-query"},
	{"dns.alidns.com", "223.5.5.5:443", "/resolve"},
	{"cloudflare-dns.com", "1.1.1.1:443", "/dns-query"},
	{"dns.google", "8.8.8.8:443", "/resolve"},
}

const (
	// dnsProbe is how long the system's own answer is given before an
	// encrypted resolver is asked. A poisoned address usually answers at
	// once with a refusal; a black-holed one hangs, and this is what bounds
	// the wait.
	dnsProbe = 2 * time.Second
	// dnsDial is the time each address from the resolver gets.
	dnsDial = 5 * time.Second
	// dnsAsk is the whole budget the resolvers get: they are asked at once,
	// and the answers that arrive inside it are the ones used.
	dnsAsk = 2 * time.Second
	// dnsKeep is how long a working address is remembered. The addresses
	// behind these sites outlive it; a day keeps a session from asking
	// again, and a stale one is rediscovered at the next failure.
	dnsKeep = 12 * time.Hour
)

// learnedAddr is an address the encrypted resolver gave and the dial took.
type learnedAddr struct {
	addrs []string
	at    time.Time
}

var dnsCache struct {
	sync.Mutex
	m map[string]learnedAddr
}

// dohTLS is what the resolver calls are made with; a test sets its own.
var dohTLS *tls.Config

// resetDNS forgets what was learned, for a test or a network that changed.
func resetDNS() {
	dnsCache.Lock()
	dnsCache.m = nil
	dnsCache.Unlock()
}

// plainDial is a dial with the timeouts a media client wants.
func plainDial(ctx context.Context, network, addr string) (net.Conn, error) {
	d := net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	return d.DialContext(ctx, network, addr)
}

// FallbackDial connects to addr, taking the system's own answer where it works
// and an encrypted resolver's where it does not.
func FallbackDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || net.ParseIP(host) != nil || !needsNameService(host) {
		return plainDial(ctx, network, addr)
	}
	// An address that connected before is tried first: it is the quickest
	// way back, and the system's answer is known to be useless here.
	if addrs := remembered(host); len(addrs) > 0 {
		if c, ok := dialAny(ctx, network, addrs, port); ok {
			return c, nil
		}
	}
	probe := net.Dialer{Timeout: dnsProbe}
	if c, err := probe.DialContext(ctx, network, addr); err == nil {
		return c, nil
	}
	addrs, derr := resolveEncrypted(ctx, host)
	if derr != nil || len(addrs) == 0 {
		return nil, fmt.Errorf("meta: %s does not answer (%v)", host, err)
	}
	if c, ok := dialAny(ctx, network, addrs, port); ok {
		remember(host, addrs)
		return c, nil
	}
	return nil, fmt.Errorf("netproxy: %s does not answer at %s", host, strings.Join(addrs, ", "))
}

// needsNameService is false for the names a machine resolves by itself.
func needsNameService(host string) bool {
	h := strings.ToLower(host)
	return h != "" && h != "localhost" && !strings.HasSuffix(h, ".local")
}

// dialAny connects to whichever of the addresses answers first. They are the
// same site seen from different places, so some are near and some are not, and
// waiting on them one by one would make the far ones cost what they cost.
func dialAny(ctx context.Context, network string, addrs []string, port string) (net.Conn, bool) {
	if len(addrs) == 0 {
		return nil, false
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	d := net.Dialer{Timeout: dnsDial, KeepAlive: 30 * time.Second}
	type got struct {
		c   net.Conn
		err error
	}
	ch := make(chan got, len(addrs))
	for _, a := range addrs {
		go func(a string) {
			c, err := d.DialContext(ctx, network, net.JoinHostPort(a, port))
			ch <- got{c, err}
		}(a)
	}
	for i := 0; i < len(addrs); i++ {
		g := <-ch
		if g.err == nil {
			return g.c, true
		}
	}
	return nil, false
}

func remembered(host string) []string {
	dnsCache.Lock()
	defer dnsCache.Unlock()
	e, ok := dnsCache.m[host]
	if !ok || time.Since(e.at) > dnsKeep {
		return nil
	}
	return e.addrs
}

func remember(host string, addrs []string) {
	if len(addrs) == 0 {
		return
	}
	dnsCache.Lock()
	if dnsCache.m == nil {
		dnsCache.m = map[string]learnedAddr{}
	}
	dnsCache.m[host] = learnedAddr{addrs: addrs, at: time.Now()}
	dnsCache.Unlock()
}

// resolveEncrypted asks each resolver in turn and gathers every address they
// give: the resolvers see different edges of the same site, and an edge that
// is near one viewer is unreachable from another.
func resolveEncrypted(ctx context.Context, host string) ([]string, error) {
	if len(dohServers) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, dnsAsk)
	defer cancel()
	type answer struct {
		addrs []string
		err   error
	}
	ch := make(chan answer, len(dohServers))
	for _, srv := range dohServers {
		go func(srv dohServer) {
			a, err := askDoH(ctx, srv, host)
			ch <- answer{a, err}
		}(srv)
	}
	var (
		out  []string
		last error
	)
	for i := 0; i < len(dohServers); i++ {
		select {
		case a := <-ch:
			if a.err != nil {
				last = a.err
				continue
			}
			for _, ip := range a.addrs {
				if !containsAddr(out, ip) {
					out = append(out, ip)
				}
			}
		case <-ctx.Done():
			i = len(dohServers)
		}
	}
	if len(out) == 0 && last != nil {
		return nil, last
	}
	return out, nil
}

func containsAddr(list []string, a string) bool {
	for _, v := range list {
		if v == a {
			return true
		}
	}
	return false
}

// askDoH is one question to one resolver: its address is dialed, its name is
// what the certificate is checked against.
func askDoH(ctx context.Context, srv dohServer, host string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, dnsAsk)
	defer cancel()
	dialer := &net.Dialer{Timeout: dnsAsk}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp", srv.addr)
		},
		TLSClientConfig: &tls.Config{ServerName: srv.name, NextProtos: []string{"http/1.1"}},
		Proxy:           nil, // asking through the proxy is what is being avoided
	}
	if dohTLS != nil {
		cfg := dohTLS.Clone()
		if cfg.ServerName == "" {
			cfg.ServerName = srv.name
		}
		tr.TLSClientConfig = cfg
	}
	client := &http.Client{Transport: tr, Timeout: dnsAsk}
	defer tr.CloseIdleConnections()

	q := url.Values{"name": {host}, "type": {"A"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+srv.name+srv.path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/dns-json")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("netproxy: %s answered %d", srv.name, res.StatusCode)
	}
	var ans struct {
		Status int `json:"Status"`
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if err := json.NewDecoder(res.Body).Decode(&ans); err != nil {
		return nil, err
	}
	var out []string
	for _, a := range ans.Answer {
		// Type 1 is an IPv4 address; a CNAME chain ends in one of those,
		// and those are what a dial takes.
		if a.Type == 1 && net.ParseIP(a.Data) != nil {
			out = append(out, a.Data)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("netproxy: %s knows no address for %s", srv.name, host)
	}
	return out, nil
}
