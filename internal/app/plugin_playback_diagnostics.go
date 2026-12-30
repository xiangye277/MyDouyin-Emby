package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"

	"douyin/internal/media"
)

var playbackHRESULT = regexp.MustCompile(`(?i)\b0x[0-9a-f]{8}\b`)

// Only fixed categories, declared container kinds and numeric error codes enter
// this marker. Never include labels, item/session IDs, URLs, headers or raw errors.
// A successful open is not proof of a decoded picture; the later failure marker
// distinguishes that case. Codec/HTTP details absent from this contract stay unknown.
func pluginPlaybackDiagnostic(phase, kind string, transcoded bool, err error) string {
	switch phase {
	case "open", "fallback", "switch", "line_failed":
	default:
		phase = "unknown"
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case "mp4", "m4v", "mov", "mkv", "webm", "ts", "m2ts", "hls", "m3u8":
	default:
		kind = "unknown"
	}
	category, status, hr := "opened", "unknown", "unknown"
	if err != nil {
		category = "open_failed"
		message := err.Error()
		switch {
		case errors.Is(err, context.Canceled):
			category = "cancelled"
		case errors.Is(err, context.DeadlineExceeded):
			category = "timeout"
		case errors.Is(err, media.ErrNeedsExternalPlayer):
			category = "needs_external_player"
		case errors.Is(err, media.ErrSourceForbidden):
			category, status = "http_error", "403"
		case message == "no picture":
			category = "no_picture"
		case strings.HasPrefix(message, "video: Media Foundation "):
			category = "mf_error"
			if code := playbackHRESULT.FindString(message); code != "" {
				hr = strings.ToLower(code)
			}
		default:
			if code, ok := strings.CutPrefix(message, "media: HTTP "); ok && len(code) == 3 {
				if n, parseErr := strconv.Atoi(code); parseErr == nil && n >= 400 && n <= 599 {
					category, status = "http_error", code
				}
			}
		}
	}
	return fmt.Sprintf("emby playback: phase=%s url_kind=%s transcoded=%t source_codec=unknown category=%s http_status=%s mf_hresult=%s", phase, kind, transcoded, category, status, hr)
}

func logPluginPlaybackDiagnostic(id, phase, kind string, transcoded bool, err error) {
	if id == "emby" {
		log.Print(pluginPlaybackDiagnostic(phase, kind, transcoded, err))
	}
}
