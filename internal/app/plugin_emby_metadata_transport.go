package app

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"douyin/internal/netproxy"
	"douyin/internal/plugin"
	"golang.org/x/net/http/httpproxy"
)

// Match the plugin's routing precedence, without using its authenticated
// transport/cookie jar for third-party public metadata.
func embyMetadataProxy(direct bool, raw string) func(*http.Request) (*url.URL, error) {
	override, err := netproxy.Parse(raw)
	return func(r *http.Request) (*url.URL, error) {
		if direct || plugin.IsLANOrTailscaleHost(r.URL.Hostname()) {
			return nil, nil
		}
		if err != nil {
			return nil, errors.New("metadata_proxy_invalid")
		}
		if override != nil {
			return override, nil
		}
		cfg := httpproxy.FromEnvironment()
		slot := &cfg.HTTPProxy
		if r.URL.Scheme == "https" {
			slot = &cfg.HTTPSProxy
		}
		if *slot == "" {
			if system := netproxy.System(r.URL.Scheme); system != nil {
				*slot = system.String()
			}
		}
		return cfg.ProxyFunc()(r.URL)
	}
}

var embyMetadataClients = struct {
	sync.Mutex
	byRoute map[string]*http.Client
}{byRoute: map[string]*http.Client{}}

// Reuse connections across cards. Route identities remain memory-only; no
// configured proxy URL (which may contain credentials) reaches logs or caches.
func embyMetadataHTTPClient(p *pluginApp) *http.Client {
	direct, proxy := false, ""
	if p != nil {
		proxy = strings.TrimSpace(p.proxyURL)
		direct = p.manifest.DefaultDirect(proxy)
	}
	key := proxy
	if direct {
		key = "@direct"
	}
	embyMetadataClients.Lock()
	defer embyMetadataClients.Unlock()
	if client := embyMetadataClients.byRoute[key]; client != nil {
		return client
	}
	if len(embyMetadataClients.byRoute) >= 8 {
		for k, c := range embyMetadataClients.byRoute {
			c.CloseIdleConnections()
			delete(embyMetadataClients.byRoute, k)
			break
		}
	}
	tr := netproxy.NewTransport(embyMetadataProxy(direct, proxy))
	tr.ResponseHeaderTimeout = 6 * time.Second
	client := &http.Client{Transport: tr, Timeout: 12 * time.Second}
	embyMetadataClients.byRoute[key] = client
	return client
}
