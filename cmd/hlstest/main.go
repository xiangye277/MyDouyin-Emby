// Command hlstest opens a stream in a window the way the app does and says
// whether a picture came up: the check for a container the app refuses.
//
//	hlstest <url> [secs]   DY_SHOT=file.png
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/media"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("usage: hlstest <url> [secs]")
		return
	}
	url := os.Args[1]
	secs := 12
	if len(os.Args) > 2 {
		fmt.Sscanf(os.Args[2], "%d", &secs)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(secs+60)*time.Second)
	defer cancel()
	st := time.Now()
	opts := media.StreamOptions{}
	if os.Getenv("TS") != "" {
		opts.TSAsHLS = true
	}
	live, err := media.OpenVideoWithOptions(ctx, url, opts)
	if err != nil {
		fmt.Println("open:", err)
		return
	}
	defer live.Close()
	vp := live.Player()
	if vp == nil {
		fmt.Println("no player")
		return
	}
	live.Play()
	mygo.App.WhenReady(func() {
		w := mygo.NewWindow(mygo.WindowOptions{Title: "hlstest", Width: 960, Height: 560,
			Content: ui.View(func(c *ui.Context) {
				ui.Box(c).Fill().Children(func() { ui.Video(c, vp).Fill().Fit(ui.Contain) })
			})})
		go func() {
			for i := 0; i < secs; i++ {
				time.Sleep(time.Second)
				live.Sync()
				wd, ht := vp.Size()
				fmt.Printf("t=%ds pos=%v ready=%v size=%dx%d err=%v\n", i+1, live.Position().Round(time.Millisecond), vp.Ready(), wd, ht, vp.Err())
			}
			if shot := os.Getenv("DY_SHOT"); shot != "" {
				if b, err := w.CapturePage(); err == nil {
					_ = os.WriteFile(shot, b, 0o644)
					fmt.Println("shot:", shot)
				}
			}
			fmt.Println("elapsed", time.Since(st).Round(time.Millisecond))
			os.Exit(0)
		}()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
