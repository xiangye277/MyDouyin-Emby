//go:build windows

package media

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestMKVSubtitleProbe reads a real film's clusters and prints the subtitle
// lines found in them: the check that a track a server will not hand out still
// reaches the player out of the container. PROBE_URL names an MKV.
func TestMKVSubtitleProbe(t *testing.T) {
	src := os.Getenv("PROBE_URL")
	if src == "" {
		t.Skip("no PROBE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	hdrs := map[string]string{"User-Agent": "MyEmby/1.0"}
	client := &http.Client{}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdrs {
		req.Header.Set(k, v)
	}
	req.Header.Set("Range", "bytes=0-")
	resp, err := fetch(client, req)
	if err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 512<<10)
	n, _ := resp.Body.Read(head)
	total, _ := parseContentRangeTotal(resp.Header.Get("Content-Range"))
	resp.Body.Close()
	if total <= 0 {
		total = resp.ContentLength
	}
	fmt.Printf("head=%d total=%d\n", n, total)

	plan, err := newMKVPlan(ctx, ctx, client, src, hdrs, head[:n], total, -1)
	if err != nil {
		t.Fatal(err)
	}
	if plan.subs == nil {
		t.Fatal("no readable subtitle track found in Tracks")
	}
	for i, tr := range plan.subs.tracks {
		fmt.Printf("  subtitle %d: number=%d codec=%q readable=%v\n", i, tr.number, tr.codecID, mkvSubtitleWords(tr.codecID))
	}
	// Read a few segments spread through the film, where dialogue certainly
	// happens, and count the lines each track gives up.
	for _, idx := range []int{0, 40, 120, 400} {
		if idx >= len(plan.segments) {
			continue
		}
		seg := plan.segments[idx]
		data, err := fetchMKVRange(ctx, client, src, hdrs, head[:n], seg.start, seg.end)
		if err != nil {
			t.Fatalf("segment %d: %v", idx, err)
		}
		fmt.Printf("  segment %d: %.2fs..%.2fs, %d bytes\n", idx, seg.startSec, seg.startSec+seg.duration, len(data))
		if _, err := plan.remuxClustersToFMP4(data, uint32(idx+1)); err != nil {
			fmt.Printf("     remux: %v\n", err)
		}
	}
	for i := range plan.subs.tracks {
		cues := plan.subs.snapshotAt(i)
		if len(cues) == 0 {
			continue
		}
		fmt.Printf("track %d: %d cues, first: %v %q\n", i, len(cues), cues[0].Start.Round(time.Millisecond), cues[0].Text)
		if len(cues) > 3 {
			fmt.Printf("   ... %v %q\n", cues[3].Start.Round(time.Millisecond), cues[3].Text)
		}
	}
}
