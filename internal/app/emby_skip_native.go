package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"time"

	"douyin/internal/plugin"
)

const embyMarkerTick = 100 * time.Nanosecond

func embyMarkerDuration(ticks int64) (time.Duration, bool) {
	if ticks < 0 || ticks > int64(embySegmentMaxTime/embyMarkerTick) {
		return 0, false
	}
	return time.Duration(ticks) * embyMarkerTick, true
}

// embyPlaybackSkipScope distinguishes the current authorized episode/version,
// including its declared runtime. It never stores a URL or token; ConnectionID
// is the plugin's already opaque authorization-scope label.
func embyPlaybackSkipScope(stream plugin.ResolvedStream) string {
	if stream.ConnectionID == "" || stream.EpisodeID == "" || stream.MediaSourceID == "" {
		return ""
	}
	data, err := json.Marshal([]any{stream.ConnectionID, stream.EpisodeID, stream.MediaSourceID, stream.DurationSec})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// This boundary revalidates the optional plugin payload. A source's chapters
// cannot authorize skips for a different account, item, version or runtime.
// Invalid sides are discarded independently, but an intro always needs its own
// start/end pair; it is never completed with boundaries from a public provider.
func embyNativeSkipMark(stream plugin.ResolvedStream, actualDuration time.Duration) (embySkipMark, bool) {
	m := stream.SkipMarkers
	if m == nil || stream.ConnectionID == "" || stream.EpisodeID == "" || stream.MediaSourceID == "" ||
		m.ConnectionID != stream.ConnectionID || m.EpisodeID != stream.EpisodeID || m.MediaSourceID != stream.MediaSourceID ||
		(stream.EpisodeToken != "" && stream.EpisodeToken != m.EpisodeID) {
		return embySkipMark{}, false
	}
	duration, ok := embyMarkerDuration(m.DurationTicks)
	if !ok || duration <= 0 || math.IsNaN(stream.DurationSec) || math.IsInf(stream.DurationSec, 0) || stream.DurationSec <= 0 ||
		math.Abs(stream.DurationSec-duration.Seconds()) > .001 {
		return embySkipMark{}, false
	}
	out := embySkipMark{Source: "emby"}
	if m.IntroStartTicks != nil && m.IntroEndTicks != nil {
		start, startOK := embyMarkerDuration(*m.IntroStartTicks)
		end, endOK := embyMarkerDuration(*m.IntroEndTicks)
		if startOK && endOK && start < end && end < duration {
			out.IntroStart, out.IntroEnd, out.HasIntroStart, out.HasIntro = start, end, true, true
		}
	}
	if m.CreditsStartTicks != nil {
		start, valid := embyMarkerDuration(*m.CreditsStartTicks)
		if valid && start > 0 && start < duration {
			out.CreditsStart, out.HasCredits = start, true
		}
	}
	out = out.validatedAt(actualDuration)
	return out, out.HasIntro || out.HasCredits
}

func (s *remoteSkipState) bindPlaybackScope(scope string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.playbackScope != scope {
		s.resetLocked("idle")
		s.source, s.playbackScope = "", scope
	}
}

// installNative promotes server markers above public results, invalidates every
// old external run, and does not reset the one-shot on a same-version refresh.
func (s *remoteSkipState) installNative(scope string, mark embySkipMark) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if scope == "" {
		return
	}
	if s.playbackScope != scope {
		s.resetLocked("idle")
		s.playbackScope = scope
	}
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	mark.Source = "emby"
	if s.source == "emby" && s.key == scope && s.mark == mark && !s.loading {
		return
	}
	s.run++
	s.key, s.source, s.state = scope, "emby", "ready"
	s.loading, s.tried, s.err, s.mark, s.updatedAt = false, true, nil, mark, time.Now()
}

func (s *remoteSkipState) discardNative() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.source == "emby" {
		scope := s.playbackScope
		done := s.introDone
		s.resetLocked("unavailable")
		s.source, s.playbackScope, s.introDone = "", scope, done
	}
}

func (s *remoteSkipState) disablePublic() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == "disabled" && s.source == "" {
		return
	}
	scope, done := s.playbackScope, s.introDone
	s.resetLocked("disabled")
	s.source, s.playbackScope, s.introDone = "", scope, done
}
