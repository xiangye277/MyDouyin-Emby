package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type remoteSkipRequest struct {
	BaseURL, Source, TMDBID, MediaType string
	Season, Episode                    int
}

type remoteSkipFetcher func(context.Context, remoteSkipRequest) (embySkipMark, error)

// status is a lock-protected snapshot. Source is emby/native/gateway; native
// means the direct TheIntroDB endpoint, not the Emby server. Error is a
// fixed diagnostic category, never an endpoint, response body or raw exception.
type remoteSkipStatus struct {
	State, Source, Error           string
	Loading, Tried                 bool
	HasIntro, HasCredits, HasRecap bool
	UpdatedAt                      time.Time
	Mark                           embySkipMark
}

// A completed identity is not re-started by repeated detail/enrichment events.
// Every asynchronous run owns its cancel context and generation, including when
// a cancelled title is reopened with the same identity (the ABA case).
type remoteSkipState struct {
	mu            sync.RWMutex
	key           string
	playbackScope string
	run           uint64
	loading       bool
	tried         bool
	introDone     bool
	mark          embySkipMark
	err           error
	stop          context.CancelFunc
	source        string
	state         string
	updatedAt     time.Time
	fetcher       remoteSkipFetcher // explicit mock injection; nil uses native HTTP in production only
}

func (s *remoteSkipState) startRun(key, source string) (context.Context, uint64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if key == "" || s.key == key && (s.loading || s.tried) {
		return nil, 0, false
	}
	if s.stop != nil {
		s.stop()
	}
	done := s.playbackScope != "" && s.introDone
	s.run++
	s.key, s.loading, s.tried, s.introDone = key, true, false, done
	s.mark, s.err, s.state, s.updatedAt = embySkipMark{}, nil, "loading", time.Now()
	if source != "native" && source != "gateway" {
		source = ""
	}
	s.source = source
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	s.stop = stop
	return ctx, s.run, true
}

// start/finish remain convenient for synchronous state fixtures. Network work
// must use startRun/finishRun so an old same-key completion cannot publish.
func (s *remoteSkipState) start(key string) bool {
	_, _, ok := s.startRun(key, "native")
	return ok
}

func (s *remoteSkipState) finish(key string, mark embySkipMark, err error) {
	s.mu.RLock()
	run := s.run
	s.mu.RUnlock()
	s.finishRun(key, run, mark, err)
}

func (s *remoteSkipState) finishRun(key string, run uint64, mark embySkipMark, err error) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.key != key || s.run != run || !s.loading {
		return false
	}
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	mark = mark.validatedAt(0)
	mark.Source = s.source
	s.loading, s.tried, s.err, s.updatedAt = false, true, err, time.Now()
	if err != nil {
		s.mark, s.state = embySkipMark{Source: s.source}, "error"
		return true
	}
	s.mark = mark
	s.state = "empty"
	if mark.HasIntro || mark.HasCredits || mark.HasRecap {
		s.state = "ready"
	}
	return true
}

func (s *remoteSkipState) cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetLocked("cancelled")
}

func (s *remoteSkipState) resetLocked(state string) {
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
	s.run++
	s.key, s.loading, s.tried, s.introDone = "", false, false, false
	s.playbackScope = ""
	s.mark, s.err, s.state, s.updatedAt = embySkipMark{}, nil, state, time.Now()
}

func (s *remoteSkipState) unavailable() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetLocked("unavailable")
	s.source = ""
}

func (s *remoteSkipState) get() embySkipMark {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.mark
}

func remoteSkipErrorCode(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	var networkError net.Error
	if errors.As(err, &networkError) && networkError.Timeout() {
		return "timeout"
	}
	var typed *embySegmentsError
	if errors.As(err, &typed) {
		return typed.code
	}
	return "request_failed"
}

func (s *remoteSkipState) status() remoteSkipStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	state := s.state
	if state == "" {
		state = "idle"
	}
	return remoteSkipStatus{State: state, Source: s.source, Error: remoteSkipErrorCode(s.err),
		Loading: s.loading, Tried: s.tried, HasIntro: s.mark.HasIntro, HasCredits: s.mark.HasCredits,
		HasRecap: s.mark.HasRecap, UpdatedAt: s.updatedAt, Mark: s.mark}
}

// takeIntro consumes the one-shot only inside a real known interval or once its
// end has passed. Null start metadata may inform a manual rule, not an auto-seek.
func (s *remoteSkipState) takeIntro(at time.Duration) (time.Duration, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.introDone || !s.mark.HasIntro || !s.mark.HasIntroStart || s.mark.IntroEnd <= s.mark.IntroStart || at < 0 {
		return 0, false
	}
	if at >= s.mark.IntroEnd-3*time.Second {
		s.introDone = true
		return 0, false
	}
	if at < s.mark.IntroStart {
		return 0, false
	}
	s.introDone = true
	return s.mark.IntroEnd, true
}

func (s *remoteSkipState) creditsStart(at time.Duration) (time.Duration, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.mark.HasCredits || s.mark.CreditsStart <= 0 || at < s.mark.CreditsStart {
		return 0, false
	}
	return s.mark.CreditsStart, true
}

// Other legacy module APIs still use this helper; only skip metadata defaults
// to the public API. Do not redirect ratings/resources to a timing-only server.
func gatewayBaseURL() string {
	if v := strings.TrimSpace(os.Getenv("MYEMBY_GATEWAY_URL")); v != "" {
		return v
	}
	return "http://127.0.0.1:8787"
}

var embyRemoteEpisodeKey = regexp.MustCompile(`(?i)^S([0-9]{1,4})E([0-9]{1,6})$`)

func embyRemoteSkipEpisode(pl *pluginPlayer) (season, episode int, ok bool) {
	if pl == nil {
		return 0, 0, false
	}
	ep, found := pl.currentEpisode()
	wanted := strings.TrimSpace(pl.wantEpToken)
	if wanted != "" && (!found || strings.TrimSpace(ep.Token) != wanted) {
		found = false
		for _, candidate := range pl.episodes {
			if strings.TrimSpace(candidate.Token) == wanted {
				ep, found = candidate, true
				break
			}
		}
	}
	if !found {
		return 0, 0, false
	}
	match := embyRemoteEpisodeKey.FindStringSubmatch(strings.TrimSpace(ep.Key))
	if match == nil {
		return 0, 0, false // never guess season 1 from a display label such as 第二季
	}
	season, errS := strconv.Atoi(match[1])
	episode, errE := strconv.Atoi(match[2])
	if errS != nil || errE != nil || season < 0 || season > 9999 || episode <= 0 || episode > 999999 ||
		(ep.Number > 0 && ep.Number != episode) {
		return 0, 0, false
	}
	return season, episode, true
}

func embyRemoteSkipRequest(p *pluginApp, pl *pluginPlayer) (remoteSkipRequest, bool) {
	if p == nil || p.id != "emby" || pl == nil {
		return remoteSkipRequest{}, false
	}
	card := pl.card
	kind := strings.ToLower(strings.TrimSpace(card.ContentKind))
	if kind == "episode" || kind == "season" {
		if seriesID, known := validEmbyTMDBID(card.SeriesTMDBID); known {
			card.TMDBID, kind = seriesID, "series"
		}
	}
	if kind == "episode" || kind == "season" {
		// Episode.ProviderIds.Tmdb is not a series TMDB id. Only a separately
		// identified series card can authorize a TV lookup for a resume card.
		found := false
		for _, section := range p.homeSections {
			for _, series := range section.Cards {
				if card.WorkID != "" && series.ID == card.WorkID && (series.ContentKind == "series" || series.ContentKind == "tv") {
					card, kind, found = series, "series", true
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			return remoteSkipRequest{}, false
		}
	}
	id, ok := validEmbyTMDBID(card.TMDBID)
	if !ok {
		return remoteSkipRequest{}, false
	}
	r := remoteSkipRequest{BaseURL: strings.TrimSpace(os.Getenv("MYEMBY_GATEWAY_URL")), TMDBID: id}
	switch kind {
	case "movie":
		r.MediaType = "movie"
	case "tv", "series":
		r.MediaType = "tv"
		var known bool
		r.Season, r.Episode, known = embyRemoteSkipEpisode(pl)
		if !known {
			return remoteSkipRequest{}, false
		}
	default:
		return remoteSkipRequest{}, false
	}
	_, r.Source, _ = embySegmentsEndpoint(r.BaseURL)
	return r, true
}

func (a *app) pluginStartRemoteSkipFetch(p *pluginApp, pl *pluginPlayer) {
	if pl == nil || p == nil || p.id != "emby" {
		return
	}
	if pl.detailOnly || pl.loading || pl.pl.vp == nil || pl.stream.StreamURL == "" {
		return // only a selected, successfully opened version needs playback markers
	}
	scope := embyPlaybackSkipScope(pl.stream)
	if scope != "" {
		scope = fmt.Sprintf("%d:%s", p.rexAccountGen, scope)
	}
	pl.remoteSkip.bindPlaybackScope(scope)
	if mark, ok := embyNativeSkipMark(pl.stream, pl.duration()); ok {
		if (pl.wantEpID == "" || pl.wantEpID == pl.stream.EpisodeID) && (pl.wantEpToken == "" || pl.wantEpToken == pl.stream.EpisodeToken) {
			pl.remoteSkip.installNative(scope, mark)
			return
		}
	}
	pl.remoteSkip.discardNative()
	if a != nil && a.embyPublicSkipOff {
		pl.remoteSkip.disablePublic()
		return
	}
	pl.remoteSkip.mu.RLock()
	fetcher := pl.remoteSkip.fetcher
	pl.remoteSkip.mu.RUnlock()
	if testing.Testing() && fetcher == nil {
		return // ordinary UI tests never contact native or configured gateway servers
	}
	r, valid := embyRemoteSkipRequest(p, pl)
	if !valid {
		pl.remoteSkip.unavailable()
		return
	}
	key := fmt.Sprintf("%d|%s|%s|%s|%d|%d|%s|%s", p.rexAccountGen, r.BaseURL, r.MediaType, r.TMDBID, r.Season, r.Episode, scope, pl.stream.MediaSourceID)
	ctx, run, started := pl.remoteSkip.startRun(key, r.Source)
	if !started {
		return
	}
	if fetcher == nil {
		client := embyMetadataHTTPClient(p)
		fetcher = func(ctx context.Context, r remoteSkipRequest) (embySkipMark, error) {
			return fetchEmbySkipMarks(ctx, client, r.BaseURL, r.TMDBID, r.MediaType, r.Season, r.Episode)
		}
	}
	go func() {
		mark, err := fetcher(ctx, r)
		if err == nil && ctx.Err() != nil {
			err = ctx.Err()
		}
		if pl.remoteSkip.finishRun(key, run, mark, err) && a != nil && a.win != nil {
			a.win.Invalidate()
		}
	}()
}
