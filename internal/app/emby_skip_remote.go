package app

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// remoteSkipState caches the /v1/segments result for the plugin player's
// current title/episode. It is deliberately separate from skipMarks: danmaku
// inference and manual SkipRule stay as fallbacks when the gateway has no marks.
type remoteSkipState struct {
	mu        sync.RWMutex
	key       string
	loading   bool
	tried     bool
	introDone bool
	mark      embySkipMark
	err       error
}

func (s *remoteSkipState) start(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.key == key && s.loading {
		return false
	}
	s.key, s.loading, s.tried, s.introDone, s.mark, s.err = key, true, false, false, embySkipMark{}, nil
	return true
}

func (s *remoteSkipState) finish(key string, mark embySkipMark, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.key != key {
		return
	}
	s.loading, s.tried, s.mark, s.err = false, true, mark, err
}

func (s *remoteSkipState) get() embySkipMark {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.mark
}

// takeIntro returns the remote intro end once per title/episode. When the
// player is already past the intro (or it was skipped), it returns false and
// never pulls playback backwards.
func (s *remoteSkipState) takeIntro(at time.Duration) (time.Duration, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.introDone || !s.mark.HasIntro || s.mark.IntroEnd <= 0 {
		return 0, false
	}
	if at >= s.mark.IntroEnd-3*time.Second {
		s.introDone = true
		return 0, false
	}
	s.introDone = true
	return s.mark.IntroEnd, true
}

// creditsStart reports the ending start when the current position has reached
// it. Credits do not need a "done" flag: finishing the episode clears the player.
func (s *remoteSkipState) creditsStart(at time.Duration) (time.Duration, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.mark.HasCredits || s.mark.CreditsStart <= 0 || at < s.mark.CreditsStart {
		return 0, false
	}
	return s.mark.CreditsStart, true
}

func gatewayBaseURL() string {
	if v := strings.TrimSpace(os.Getenv("MYEMBY_GATEWAY_URL")); v != "" {
		return v
	}
	return "http://127.0.0.1:8787"
}

func firstIntIn(s string) int {
	start := -1
	for i, r := range s {
		if r >= '0' && r <= '9' {
			if start < 0 {
				start = i
			}
		} else if start >= 0 {
			n, _ := strconv.Atoi(s[start:i])
			return n
		}
	}
	if start >= 0 {
		n, _ := strconv.Atoi(s[start:])
		return n
	}
	return 0
}

// pluginStartRemoteSkipFetch fetches /v1/segments when a movie is opened or a
// TV episode is played. Movies are fetched once per title; TV needs season and
// episode, so the caller invokes this again after an episode switch.
func (a *app) pluginStartRemoteSkipFetch(p *pluginApp, pl *pluginPlayer) {
	if pl == nil {
		return
	}
	tmdbID := strings.TrimSpace(pl.card.TMDBID)
	if tmdbID == "" {
		return
	}
	kind := strings.ToLower(strings.TrimSpace(pl.card.ContentKind))
	mediaType := "movie"
	season, episode := 0, 0
	if kind != "" && kind != "movie" {
		mediaType = "tv"
		episode = pl.wantEpNum
		if episode <= 0 && strings.TrimSpace(pl.wantEpToken) == "" {
			return // wait until the first episode is selected
		}
		if episode <= 0 {
			episode = 1
		}
		season = firstIntIn(pl.epSeason)
		if season <= 0 {
			season = 1
		}
	}
	key := fmt.Sprintf("%s|%s|%d|%d", mediaType, tmdbID, season, episode)
	if !pl.remoteSkip.start(key) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		mark, err := fetchEmbySkipMarks(ctx, &http.Client{Timeout: 9 * time.Second}, gatewayBaseURL(), tmdbID, mediaType, season, episode)
		pl.remoteSkip.finish(key, mark, err)
		if a.win != nil {
			a.win.Invalidate()
		}
	}()
}
