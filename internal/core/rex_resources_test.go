package core

import (
	"testing"
	"time"
)

func TestRexDecryptResourcesNodeVector(t *testing.T) {
	master := make([]byte, 32)
	for i := range master {
		master[i] = 0x44
	}
	body := []byte(`{"v":2,"alg":"HKDF-SHA256+AES-256-GCM","kid":"bb391415c05e","ts":1700000000000,"exp":1700000300000,"salt":"ABEiM0RVZneImaq7zN3u/w==","iv":"AQIDBAUGBwgJCgsM","tag":"mBntt8Vv7S3SWtcwFFpgkA==","data":"baKmcjxBmvNW8/k/PFaHcVU30j6LpxdS"}`)
	plain, err := RexDecryptResources(master, body, time.UnixMilli(1700000000001))
	if err != nil {
		t.Fatal(err)
	}
	if string(plain) != `{"ok":true,"modules":31}` {
		t.Fatalf("plain = %s", plain)
	}
	if _, err := RexDecryptResources(master, body, time.UnixMilli(1700000300001)); err == nil {
		t.Fatal("expired envelope must fail")
	}
}

func TestRexRunAuthNodeVector(t *testing.T) {
	master := make([]byte, 32)
	for i := range master {
		master[i] = 0x44
	}
	got := RexRunAuth(master, 1700000000000, "abc", "05_MakkaPakka-ALL.js", "routeTrendsHub")
	want := "v1.1700000000000.abc.5LNWoE6aGVQXugCY90Sjg017efC7GVhuahTPnp_DdTw"
	if got != want {
		t.Fatalf("auth = %q; want %q", got, want)
	}
}
