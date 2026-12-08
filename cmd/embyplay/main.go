// Command embyplay opens a server's item with the same media path the
// window uses, and prints how far it played: the check to run when a stream
// shows no picture in the app.
//
//	EMBY_URL=... EMBY_USER=... EMBY_PASS=... go run ./cmd/embyplay [-lib 名称] [-n 0]
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"douyin/internal/emby"
	"douyin/internal/media"
)

func main() {
	libName := flag.String("lib", "", "library name (default: the first of movies)")
	idx := flag.Int("n", 0, "item index in the library")
	id := flag.String("id", "", "item id to play instead of a library index")
	secs := flag.Int("secs", 8, "seconds to watch")
	static := flag.Bool("static", false, "open the original file rather than the server's direct stream")
	seekTo := flag.Int("seek", 0, "seconds to seek to after playing")
	flag.Parse()

	base := os.Getenv("EMBY_URL")
	user, pass := os.Getenv("EMBY_USER"), os.Getenv("EMBY_PASS")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	c := emby.New(emby.Config{ServerURL: base})
	if _, err := c.Login(ctx, user, pass); err != nil {
		fmt.Println("login:", err)
		os.Exit(1)
	}
	views, err := c.Views(ctx)
	if err != nil {
		fmt.Println("views:", err)
		os.Exit(1)
	}
	var lib emby.View
	for _, v := range views {
		if *libName != "" && v.Name == *libName {
			lib = v
			break
		}
		if *libName == "" && lib.ID == "" && v.CollectionType == "movies" {
			lib = v
		}
	}
	if lib.ID == "" {
		fmt.Println("no library")
		os.Exit(1)
	}
	types := []string{"Movie"}
	if lib.CollectionType == "tvshows" {
		types = []string{"Series"}
	}
	var it emby.Item
	if *id != "" {
		if it, err = c.Item(ctx, *id); err != nil {
			fmt.Println("item:", err)
			os.Exit(1)
		}
	} else {
		page, err := c.Items(ctx, emby.ItemsQuery{ParentID: lib.ID, Recursive: true, IncludeTypes: types,
			SortBy: "SortName", SortOrder: "Ascending", Limit: *idx + 1})
		if err != nil || len(page.Items) <= *idx {
			fmt.Println("items:", err, len(page.Items))
			os.Exit(1)
		}
		it = page.Items[*idx]
	}
	if it.Type == "Series" {
		eps, _ := c.Episodes(ctx, it.ID, "")
		if len(eps) == 0 {
			fmt.Println("no episodes")
			os.Exit(1)
		}
		it = eps[0]
	}
	fmt.Println("item:", it.Name, it.ID, it.Duration())

	pb, err := c.PlaybackWith(ctx, it.ID, emby.PlayOptions{Start: 0, Quality: emby.QualityByID("auto"), AudioIndex: -1, SubtitleIndex: -2})
	if err != nil || len(pb.Sources) == 0 {
		fmt.Println("playback:", err)
		os.Exit(1)
	}
	src := pb.Sources[0]
	url, method := c.PlayURL(it.ID, src, emby.PlayOptions{})
	if *static {
		url, method = c.StreamURL(it.ID, src.ID), "DirectPlay(static)"
	}
	fmt.Printf("source: %s %s %d streams (%s)\n", src.Container, method, len(src.MediaStreams), trim(url, 120))

	headers := map[string]string{"User-Agent": "MyEmby/1.0"}
	if tok := c.Config().Token; tok != "" {
		headers["X-Emby-Token"] = tok
	}
	start := time.Now()
	stream, err := media.OpenVideoWithOptions(ctx, url, media.StreamOptions{Headers: headers, Client: c.HTTPClient()})
	if err != nil {
		fmt.Println("!! open failed:", err, "after", time.Since(start).Round(time.Millisecond))
		os.Exit(1)
	}
	fmt.Println("opened in", time.Since(start).Round(time.Millisecond))
	defer stream.Close()
	stream.Play()
	if vp := stream.Player(); vp != nil {
		fmt.Println("engine present: driving Sync as the window does")
		deadline := time.Now().Add(time.Duration(*secs) * time.Second)
		next := time.Now()
		lastReport := time.Now()
		for time.Now().Before(deadline) {
			stream.Sync()
			if time.Now().After(next) {
				next = time.Now().Add(16 * time.Millisecond)
				time.Sleep(4 * time.Millisecond)
			}
			if time.Since(lastReport) >= time.Second {
				lastReport = time.Now()
				fmt.Printf("  pos=%v ready=%v err=%v size=%v\n",
					stream.Position().Round(time.Millisecond), vp.Ready(), vp.Err(), sizeOf(vp))
			}
		}
		if *seekTo > 0 {
			fmt.Println("seeking to", time.Duration(*seekTo)*time.Second)
			stream.Seek(time.Duration(*seekTo) * time.Second)
			deadline = time.Now().Add(8 * time.Second)
			lastReport = time.Now()
			for time.Now().Before(deadline) {
				stream.Sync()
				time.Sleep(4 * time.Millisecond)
				if time.Since(lastReport) >= time.Second {
					lastReport = time.Now()
					fmt.Printf("  after seek pos=%v seeking=%v ready=%v err=%v\n",
						stream.Position().Round(time.Millisecond), stream.Seeking(), vp.Ready(), vp.Err())
				}
			}
		}
		return
	}
	frames := 0
	deadline := time.Now().Add(time.Duration(*secs) * time.Second)
	for time.Now().Before(deadline) {
		f, err := stream.Next()
		if err != nil {
			fmt.Println("  next err:", err)
			time.Sleep(200 * time.Millisecond)
			continue
		}
		frames++
		if frames <= 3 || frames%30 == 0 {
			b := f.Image.Bounds()
			fmt.Printf("  frame %d %dx%d at %v\n", frames, b.Dx(), b.Dy(), time.Now().Format("15:04:05.000"))
		}
	}
	fmt.Printf("frames in %ds: %d, pos=%v\n", *secs, frames, stream.Position().Round(time.Millisecond))
}

func sizeOf(vp interface{ Size() (int, int) }) string {
	w, h := vp.Size()
	return fmt.Sprintf("%dx%d", w, h)
}

func trim(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
