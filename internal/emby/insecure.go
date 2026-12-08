package emby

import (
	"crypto/tls"
	"net/http"

	"douyin/internal/netproxy"
)

// insecureTransport skips certificate verification, for a server on the
// LAN whose certificate nothing here can check.
func insecureTransport() http.RoundTripper {
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	tr.DialContext = netproxy.FallbackDial
	return tr
}
