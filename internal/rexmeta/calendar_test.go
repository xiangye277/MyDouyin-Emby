package rexmeta

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestTVCalendarAuthorizedSingleRequest(t *testing.T) {
	var calls atomic.Int32
	c := New(Config{TMDBFetch: func(_ context.Context, path string, params map[string]any) (any, error) {
		calls.Add(1)
		if path != "/tv/42" || params["language"] != "zh-CN" {
			t.Fatalf("unexpected request %s %#v", path, params)
		}
		return json.RawMessage(`{"id":42,"status":"Returning Series","next_episode_to_air":{"id":901,"name":"下一集","air_date":"2027-01-04","season_number":2,"episode_number":3},"last_episode_to_air":{"id":900,"name":"上次","air_date":"2026-12-28","season_number":2,"episode_number":2},"seasons":[{"id":11,"name":"第二季","season_number":2,"air_date":"2026-12-21","episode_count":8},{"id":10,"name":"特别篇","season_number":0,"air_date":"2025-01-01","episode_count":1},{"id":12,"season_number":2,"air_date":"2026-12-20"}]}`), nil
	}})
	out, err := c.TVCalendar(context.Background(), "0042")
	if err != nil || calls.Load() != 1 || out.TMDBID != "42" || out.Source != "tmdb" || out.Next == nil || out.Next.AirDate != "2027-01-04" || out.Next.EpisodeNumber != 3 || out.Last == nil || out.Last.AirDate != "2026-12-28" {
		t.Fatalf("calendar=%+v calls=%d error=%v", out, calls.Load(), err)
	}
	if len(out.Seasons) != 2 || out.Seasons[0].SeasonNumber != 0 || out.Seasons[1].AirDate != "2026-12-21" {
		t.Fatalf("seasons=%+v", out.Seasons)
	}
}

func TestTVCalendarMissingAndMalformedDataNeverInventsDates(t *testing.T) {
	for _, body := range []string{
		`{"id":42,"status":"Returning Series","next_episode_to_air":null,"last_episode_to_air":null}`,
		`{"id":42,"next_episode_to_air":{"id":7,"air_date":"2027-02-30","season_number":1,"episode_number":2},"seasons":[{"id":1,"season_number":1,"air_date":"tomorrow"},{"id":2,"air_date":"2027-01-01"},{"id":3,"season_number":-1}]}`,
	} {
		c := New(Config{TMDBFetch: func(context.Context, string, map[string]any) (any, error) { return json.RawMessage(body), nil }})
		out, err := c.TVCalendar(context.Background(), "42")
		if err != nil || out.Next != nil && out.Next.AirDate != "" || out.Last != nil || len(out.Seasons) > 1 || len(out.Seasons) == 1 && out.Seasons[0].AirDate != "" {
			t.Fatalf("fabricated calendar: %+v %v", out, err)
		}
	}
}

func TestTVCalendarIdentityCredentialsAndCancellation(t *testing.T) {
	var calls atomic.Int32
	c := New(Config{TMDBFetch: func(context.Context, string, map[string]any) (any, error) {
		calls.Add(1)
		return json.RawMessage(`{"id":43}`), nil
	}})
	for _, id := range []string{"", "../42", "movie.42", "0", "-1"} {
		if _, err := c.TVCalendar(context.Background(), id); err == nil {
			t.Fatalf("accepted %q", id)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("invalid identity reached network")
	}
	if _, err := c.TVCalendar(context.Background(), "42"); err == nil || err.Error() != "tmdb_identity_mismatch" {
		t.Fatalf("identity error=%v", err)
	}
	c = New(Config{TMDBFetch: func(context.Context, string, map[string]any) (any, error) { return nil, ErrTMDBNotConfigured }})
	if _, err := c.TVCalendar(context.Background(), "42"); !errors.Is(err, ErrTMDBNotConfigured) {
		t.Fatalf("credentials=%v", err)
	}
	entered := make(chan struct{})
	c = New(Config{TMDBFetch: func(ctx context.Context, _ string, _ map[string]any) (any, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := c.TVCalendar(ctx, "42"); done <- err }()
	<-entered
	cancel()
	select {
	case err := <-done:
		if err == nil || err.Error() != "tmdb_canceled" {
			t.Fatalf("cancellation=%v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("calendar ignored cancellation")
	}
}
