// Command tsprobe opens a media source with the same decoders the window
// uses, and prints what each of them makes of it: the check to run when a
// stream shows no picture but the file is fine.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"douyin/internal/media"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("usage: tsprobe <file|url> [secs]")
		return
	}
	src, tok := os.Args[1], os.Getenv("EMBY_TOKEN")
	fmt.Println("source:", src)
	if f, err := media.Open(src); err != nil {
		fmt.Println("  media.Open (Source Reader):", err)
	} else {
		fmt.Printf("  media.Open (Source Reader): %dx%d %v\n", f.W, f.H, f.Duration)
		f.Close()
	}

	opts := media.StreamOptions{Headers: map[string]string{"User-Agent": "MyEmby/1.0"}}
	if os.Getenv("SR") != "" {
		opts.SourceReader, opts.SourceReaderDirect = true, true
	}
	if tok != "" {
		opts.Headers["X-Emby-Token"] = tok
		opts.Client = &http.Client{Transport: &http.Transport{TLSClientConfig: nil}}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	st := time.Now()
	l, err := media.OpenVideoWithOptions(ctx, src, opts)
	if err != nil {
		fmt.Println("  openVideo:", err, time.Since(st).Round(time.Millisecond))
		return
	}
	defer l.Close()
	l.Play()
	vp := l.Player()
	if vp == nil {
		fmt.Println("  openVideo: no player")
		return
	}
	secs := 12
	if len(os.Args) > 2 {
		fmt.Sscanf(os.Args[2], "%d", &secs)
	}
	fmt.Println("  openVideo ok in", time.Since(st).Round(time.Millisecond), "ready=", vp.Ready())
	for i := 0; i < secs*20; i++ {
		l.Sync()
		time.Sleep(50 * time.Millisecond)
		if i%20 == 19 {
			w, h := vp.Size()
			fmt.Printf("    t=%s pos=%v ready=%v err=%v size=%dx%d\n", time.Since(st).Round(time.Millisecond), l.Position().Round(time.Millisecond), vp.Ready(), vp.Err(), w, h)
			if vp.Ready() && w > 0 {
				fmt.Println("    PICTURE UP")
				return
			}
		}
	}
}
