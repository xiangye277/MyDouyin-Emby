// Command decprobe measures how well this computer decodes a stream: the
// time to the first picture and the rate the decoder keeps, which is what
// tells software decode of a 1080p film from the graphics card's.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"douyin/internal/media"
)

// measureDecode reads frames as fast as the decoder gives them, which is the
// rate this computer decodes this stream at: over 1.0x it keeps up with
// playback, and what it is above that is the room a faster stream needs.
func measureDecode(src string, window time.Duration) {
	st := time.Now()
	f, err := media.Open(src)
	if err != nil {
		fmt.Println("open:", err)
		return
	}
	defer f.Close()
	fmt.Printf("opened in %v: %dx%d, %v\n", time.Since(st).Round(time.Millisecond), f.W, f.H, f.Duration)
	dec, err := f.Video()
	if err != nil {
		fmt.Println("video:", err)
		return
	}
	defer dec.Close()
	start := time.Now()
	frames := 0
	for {
		fr, err := dec.Next()
		if err != nil {
			fmt.Println("next:", err, "after", frames, "frames")
			return
		}
		if fr.Image == nil {
			continue
		}
		frames++
		if time.Since(start) > window {
			break
		}
	}
	el := time.Since(start)
	fmt.Printf("%d frames in %v: %.1f fps\n", frames, el.Round(time.Millisecond), float64(frames)/el.Seconds())
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("usage: decprobe <url|file> [secs]")
		return
	}
	src := os.Args[1]
	secs := 6
	if len(os.Args) > 2 {
		fmt.Sscanf(os.Args[2], "%d", &secs)
	}
	if os.Getenv("DECODE") != "" {
		measureDecode(src, time.Duration(secs)*time.Second)
		return
	}
	// The file decoder, as embyPlayer opens a bare MPEG-TS.
	opts := media.StreamOptions{Headers: map[string]string{"User-Agent": "MyEmby/1.0"}}
	if os.Getenv("SR") != "" {
		opts.SourceReader, opts.SourceReaderDirect = true, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	st := time.Now()
	l, err := media.OpenVideoWithOptions(ctx, src, opts)
	if err != nil {
		fmt.Println("open:", err)
		return
	}
	defer l.Close()
	vp := l.Player()
	if vp == nil {
		fmt.Println("no player")
		return
	}
	l.Play()
	for !vp.Ready() {
		l.Sync()
		if time.Since(st) > 2*time.Minute {
			fmt.Println("no picture after 2 m")
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	fmt.Println("first picture after", time.Since(st).Round(time.Millisecond))
	w, h := vp.Size()
	fmt.Printf("size %dx%d\n", w, h)
	mark := time.Now()
	pos0 := l.Position()
	time.Sleep(time.Duration(secs) * time.Second)
	moved := l.Position() - pos0
	fmt.Printf("played %v in %v: %.2fx real time, err=%v\n", moved.Round(time.Millisecond),
		time.Since(mark).Round(time.Millisecond), moved.Seconds()/time.Since(mark).Seconds(), vp.Err())
	if snd := l.SoundError(); snd != nil {
		fmt.Println("sound:", snd)
	}
}
