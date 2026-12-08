//go:build windows

package media

// The plan that serves a bare MPEG-TS as a virtual HLS is judged against a real
// file: PROBE_URL names one (a stream address or a local file), and the test
// cuts segments out of it and checks where they land. It is skipped without
// that variable, so it costs a normal run nothing.
//

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"
)

// TestTSVODPlanProbe cuts segments out of PROBE_URL, the check that a TS file
// can be served as HLS at all and where its segments land.
func TestTSVODPlanProbe(t *testing.T) {
	src := os.Getenv("PROBE_URL")
	if src == "" {
		t.Skip("no PROBE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	hdrs := map[string]string{"User-Agent": "MyEmby/1.0"}
	client := &http.Client{}
	head, total := fetchTSHead(ctx, t, client, src, hdrs)
	fmt.Printf("head=%d total=%d sync=%d\n", len(head), total, tsSyncOffset(head, 0))
	pids := map[uint16]int{}
	for i := tsSyncOffset(head, 0); i+tsPacketSize <= len(head); i += tsPacketSize {
		pids[uint16(head[i+1]&0x1f)<<8|uint16(head[i+2])]++
	}
	fmt.Printf("pids in head: %v\n", pids)
	plan, err := newTSVODPlan(ctx, ctx, client, src, hdrs, head, total, 0, -1)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("total=%d duration=%.3fs segs=%d video=%#x audio=%#x pcr=%#x pmt=%#x bytes/s=%.0f\n",
		plan.total, plan.duration, plan.segs, plan.videoPID, plan.audioPID, plan.pcrPID, plan.pmtPID, plan.bytes)
	fmt.Printf("playlist first lines:\n%s\n", firstLines(plan.playlist(), 8))
	for _, idx := range []int{0, 1, 120, plan.segs - 1} {
		st := time.Now()
		data, err := plan.segment(ctx, idx)
		if err != nil {
			fmt.Printf("seg %d: %v\n", idx, err)
			continue
		}
		first, last := segmentSpan(data, plan)
		fmt.Printf("seg %d: %d bytes in %v, packets %d, PTS %.2f..%.2f (want %.1f..%.1f)\n",
			idx, len(data), time.Since(st).Round(time.Millisecond), len(data)/tsPacketSize,
			first, last, float64(idx)*plan.segDur, float64(idx)*plan.segDur+plan.segDur)
	}
}

func fetchTSHead(ctx context.Context, t *testing.T, client *http.Client, src string, hdrs map[string]string) ([]byte, int64) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdrs {
		req.Header.Set(k, v)
	}
	req.Header.Set("Range", "bytes=0-")
	var resp *http.Response
	for try := 0; try < 6; try++ {
		resp, err = fetch(client, req)
		if err == nil && resp.StatusCode < 300 {
			break
		}
		if resp != nil {
			resp.Body.Close()
		}
		time.Sleep(100 * time.Millisecond)
		req, _ = http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
		for k, v := range hdrs {
			req.Header.Set(k, v)
		}
		req.Header.Set("Range", "bytes=0-")
	}
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode >= 300 {
		t.Fatalf("upstream HTTP %d", resp.StatusCode)
	}
	defer resp.Body.Close()
	head, _ := io.ReadAll(io.LimitReader(resp.Body, vodHeadCacheSize))
	total := tsTotal(resp)
	return head, total
}

func firstLines(s string, n int) string {
	out := ""
	for i, line := range splitLines(s) {
		if i >= n {
			break
		}
		out += line + "\n"
	}
	return out
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// segmentSpan is the timestamps of a segment's first and last video packets.
func segmentSpan(data []byte, plan *tsVODPlan) (float64, float64) {
	first, last := -1.0, -1.0
	for i := 0; i+tsPacketSize <= len(data); i += tsPacketSize {
		pts := tsPacketPTS(data[i:], plan.videoPID)
		if pts < 0 {
			continue
		}
		at := float64(tsUnwrap(pts, plan.basePTS)) / 90000
		if first < 0 {
			first = at
		}
		last = at
	}
	return first, last
}
