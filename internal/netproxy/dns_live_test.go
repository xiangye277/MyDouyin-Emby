package netproxy

// A live check of the dialer against the site the artwork comes from: the name
// service on many networks answers that name with an address that never
// connects, so this is the test that shows a picture still loads. It needs the
// network, so it is skipped unless asked for.

import (
	"io"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestLiveImageThroughTheDialer(t *testing.T) {
	url := os.Getenv("IMAGE_URL")
	if url == "" {
		t.Skip("IMAGE_URL is not set")
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = FallbackDial
	client := &http.Client{Transport: tr, Timeout: 40 * time.Second}
	start := time.Now()
	res, err := client.Get(url)
	if err != nil {
		t.Fatalf("no picture through the dialer: %v", err)
	}
	defer res.Body.Close()
	n, _ := io.Copy(io.Discard, res.Body)
	t.Logf("%s %d bytes in %v", res.Status, n, time.Since(start).Round(10*time.Millisecond))
	if res.StatusCode != 200 || n < 1000 {
		t.Fatalf("the picture did not load: %s, %d bytes", res.Status, n)
	}
}
