package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"douyin/internal/media"
)

func TestPluginPlaybackDiagnosticRedactsInputs(t *testing.T) {
	for _, tc := range []struct {
		err      error
		category string
		status   string
		hr       string
	}{
		{nil, "opened", "unknown", "unknown"},
		{errors.New("video: Media Foundation could not play the video (error 4, 0xc00d36c4) https://private.invalid/item-secret?api_key=token-secret"), "mf_error", "unknown", "0xc00d36c4"},
		{errors.New("media: HTTP 502"), "http_error", "502", "unknown"},
		{errors.New("media: HTTP 401 https://private.invalid/?api_key=token-secret"), "open_failed", "unknown", "unknown"},
		{fmt.Errorf("%w: item-secret token-secret", media.ErrNeedsExternalPlayer), "needs_external_player", "unknown", "unknown"},
		{media.ErrSourceForbidden, "http_error", "403", "unknown"},
		{context.Canceled, "cancelled", "unknown", "unknown"},
		{context.DeadlineExceeded, "timeout", "unknown", "unknown"},
		{errors.New("no picture"), "no_picture", "unknown", "unknown"},
	} {
		got := pluginPlaybackDiagnostic("open", "hls", true, tc.err)
		for _, want := range []string{"phase=open", "url_kind=hls", "transcoded=true", "source_codec=unknown", "category=" + tc.category, "http_status=" + tc.status, "mf_hresult=" + tc.hr} {
			if !strings.Contains(got, want) {
				t.Errorf("diagnostic missing %s", want)
			}
		}
		for _, secret := range []string{"item-secret", "token-secret", "private.invalid", "api_key", "https://"} {
			if strings.Contains(got, secret) {
				t.Fatal("diagnostic leaked an untrusted input")
			}
		}
	}
	got := pluginPlaybackDiagnostic("token-secret", "https://private.invalid/item-secret", false, errors.New("token-secret"))
	if strings.Contains(got, "secret") || !strings.Contains(got, "phase=unknown url_kind=unknown") {
		t.Fatal("diagnostic accepted an unbounded phase or kind")
	}
}
