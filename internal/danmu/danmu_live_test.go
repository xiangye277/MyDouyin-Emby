package danmu

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveSourceAsksTheRealAggregator checks the client against a source named
// in DANMU_URL, with DANMU_FILE as the file name: the check to run when a
// source is added or breaks, and skipped otherwise so a normal run needs no
// network.
func TestLiveSourceAsksTheRealAggregator(t *testing.T) {
	raw := os.Getenv("DANMU_URL")
	if raw == "" {
		t.Skip("no DANMU_URL")
	}
	file := os.Getenv("DANMU_FILE")
	if file == "" {
		file = "蜘蛛侠：崭新之日.2026.2160p.iT.WEB-DL.DDP5.1.Atmos.HDR10 .H.265.mkv"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	c := New(Config{Sources: strings.Split(raw, ",")})
	for _, s := range c.Sources() {
		t.Logf("source %s", s)
	}
	m, ok, err := c.Match(ctx, file)
	if err != nil {
		t.Fatalf("Match: %v", err)
	}
	t.Logf("match=%+v ok=%v", m, ok)
	if !ok {
		return
	}
	cues, err := c.Comments(ctx, m)
	if err != nil {
		t.Fatalf("Comments: %v", err)
	}
	t.Logf("%d comments, first %v %q, last %v %q", len(cues),
		cues[0].At.Round(time.Millisecond), cues[0].Text,
		cues[len(cues)-1].At.Round(time.Millisecond), cues[len(cues)-1].Text)
	if len(cues) < 100 {
		t.Fatalf("only %d comments", len(cues))
	}
}
