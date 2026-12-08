package media

import (
	"context"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// ffTestTools skips a test that needs ffmpeg on a machine without it, and
// points the decoder at the folder the environment names.
func ffTestTools(t *testing.T) {
	t.Helper()
	dir := os.Getenv("MYEMBY_FFMPEG")
	if dir == "" {
		t.Skip("MYEMBY_FFMPEG is not set: no ffmpeg to test against")
	}
	SetFFmpegDir(dir)
	t.Cleanup(func() { SetFFmpegDir("") })
	if !ffAvailable() {
		t.Fatalf("ffmpeg in %s is not a working pair", dir)
	}
}

// ffTestClip writes a short Matroska film: a moving picture, a tone, and a
// subtitle track, so every part of the engine has something to read.
func ffTestClip(t *testing.T, seconds int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "clip.mkv")
	srt := filepath.Join(t.TempDir(), "clip.srt")
	words := "1\n00:00:00,000 --> 00:00:01,500\n first line\n\n2\n00:00:01,500 --> 00:00:03,000\n second line\n"
	if err := os.WriteFile(srt, []byte(words), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(ffLocate().exe("ffmpeg"), "-y", "-v", "error",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24:duration=3",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=3",
		"-i", srt,
		"-map", "0:v", "-map", "1:a", "-map", "2:s",
		"-c:v", "libx265", "-pix_fmt", "yuv420p10le", "-x265-params", "log-level=none",
		"-c:a", "aac", "-c:s", "srt", path)
	hideWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the clip: %v: %s", err, out)
	}
	return path
}

func TestFFmpegReadsThePictureOfAMatroskaFile(t *testing.T) {
	ffTestTools(t)
	path := ffTestClip(t, 3)
	ctx := context.Background()
	info, err := ffProbe(ctx, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != 320 || info.Height != 180 {
		t.Fatalf("probe says %dx%d, want 320x180", info.Width, info.Height)
	}
	if info.FPS != 24 {
		t.Fatalf("probe says %v fps, want 24", info.FPS)
	}
	if len(info.Audio) != 1 || len(info.Subs) != 1 {
		t.Fatalf("probe found %d sounds and %d subtitle tracks, want one of each", len(info.Audio), len(info.Subs))
	}
	dec, err := openFFVideo(path, nil, info, 0, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	var first *image.RGBA
	for i := 0; i < 6; i++ {
		img, at, err := dec.Read()
		if err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		if img.Bounds().Dx() != 320 || img.Bounds().Dy() != 180 {
			t.Fatalf("frame %d is %v, want 320x180", i, img.Bounds())
		}
		if want := time.Duration(i) * time.Second / 24; at != want {
			t.Fatalf("frame %d is at %v, want %v", i, at, want)
		}
		if i == 0 {
			first = img
			continue
		}
		if samePicture(first, img) {
			t.Fatalf("frame %d looks like frame 0: the decoder is repeating one picture", i)
		}
		break
	}
}

// samePicture samples both pictures and reports whether every sample matches.
func samePicture(a, b *image.RGBA) bool {
	if a.Bounds() != b.Bounds() {
		return false
	}
	for y := 0; y < a.Bounds().Dy(); y += 7 {
		for x := 0; x < a.Bounds().Dx(); x += 7 {
			i := y*a.Stride + x*4
			if a.Pix[i] != b.Pix[i] || a.Pix[i+1] != b.Pix[i+1] || a.Pix[i+2] != b.Pix[i+2] {
				return false
			}
		}
	}
	return true
}

func TestFFmpegSeeksToThePlaceItIsTold(t *testing.T) {
	ffTestTools(t)
	path := ffTestClip(t, 3)
	ctx := context.Background()
	info, err := ffProbe(ctx, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := openFFVideo(path, nil, info, 0, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	if _, _, err := dec.Read(); err != nil {
		t.Fatal(err)
	}
	if err := dec.Seek(1500 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	_, at, err := dec.Read()
	if err != nil {
		t.Fatalf("reading after the seek: %v", err)
	}
	if at < 1400*time.Millisecond || at > 1700*time.Millisecond {
		t.Fatalf("the frame after a seek to 1.5 s is at %v", at)
	}
}

func TestFFmpegReadsTheSound(t *testing.T) {
	ffTestTools(t)
	path := ffTestClip(t, 3)
	ctx := context.Background()
	info, err := ffProbe(ctx, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := openFFAudio(path, nil, info, info.Audio[0].Index, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	if dec.SampleRate() != 48000 || dec.Channels() != 2 {
		t.Fatalf("sound is %d Hz %d channels, want 48000 Hz stereo", dec.SampleRate(), dec.Channels())
	}
	if dec.Len() < 47000 || dec.Len() > 49000*4 {
		t.Fatalf("the sound is %d frames, want about 3 s at 48 kHz", dec.Len())
	}
	buf := make([]float32, 48000/10*2) // a tenth of a second
	n, err := dec.Read(buf)
	if err != nil && err != context.Canceled {
		t.Fatalf("reading the sound: %v", err)
	}
	if n != len(buf) {
		t.Fatalf("read %d samples, want %d", n, len(buf))
	}
	loud := 0
	for _, v := range buf {
		if v > 0.05 || v < -0.05 {
			loud++
		}
	}
	if loud == 0 {
		t.Fatal("every sample is silent: the tone did not come through")
	}
}

func TestFFmpegReadsTheFilesOwnSubtitles(t *testing.T) {
	ffTestTools(t)
	path := ffTestClip(t, 3)
	ctx := context.Background()
	info, err := ffProbe(ctx, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	cues, err := ffSubtitleCues(ctx, path, nil, info, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(cues) != 2 {
		t.Fatalf("read %d cues, want 2: %+v", len(cues), cues)
	}
	if cues[0].Text != "first line" || cues[1].Text != "second line" {
		t.Fatalf("the cues say %q and %q", cues[0].Text, cues[1].Text)
	}
	if cues[1].Start != 1500*time.Millisecond {
		t.Fatalf("the second cue starts at %v, want 1.5 s", cues[1].Start)
	}
}

func TestAnOpenedFilmHasAPictureBeforeItPlays(t *testing.T) {
	ffTestTools(t)
	path := ffTestClip(t, 3)
	live, err := openFFLive(context.Background(), path, StreamOptions{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	if w, h := live.Size(); w != 320 || h != 180 {
		t.Fatalf("the stage is %dx%d, want 320x180", w, h)
	}
	if d := live.Duration(); d < 2*time.Second || d > 4*time.Second {
		t.Fatalf("the film runs %v, want about 3 s", d)
	}
	// This is the frame the player is built around: a nil picture here is a
	// crash on the first frame, whatever the reason for it.
	f, err := live.Frame()
	if err != nil {
		t.Fatal(err)
	}
	if f.Image == nil {
		t.Fatal("an opened film answered with no picture")
	}
	if f.Image.Bounds().Dx() != 320 {
		t.Fatalf("the first picture is %v", f.Image.Bounds())
	}
	if f.Duration <= 0 {
		t.Fatalf("the frame says it lasts %v", f.Duration)
	}
}

func TestAPlayedFilmMovesOnAndAPausedOneStands(t *testing.T) {
	ffTestTools(t)
	path := ffTestClip(t, 3)
	live, err := openFFLive(context.Background(), path, StreamOptions{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	// The picture decoded as the film opened is handed out once, then a
	// paused film stands still.
	if f, _ := live.Frame(); f.Image == nil {
		t.Fatal("the film opened without the picture it decoded")
	}
	paused := live.Position()
	time.Sleep(120 * time.Millisecond)
	if got := live.Position(); got != paused {
		t.Fatalf("a paused film moved from %v to %v", paused, got)
	}
	if f, _ := live.Frame(); f.Image != nil {
		t.Fatal("a paused film handed out another picture")
	}
	live.Play()
	defer live.Pause()
	deadline := time.Now().Add(3 * time.Second)
	seen := 0
	for time.Now().Before(deadline) && seen < 4 {
		if f, err := live.Frame(); err == nil && f.Image != nil {
			seen++
		}
		time.Sleep(5 * time.Millisecond)
	}
	if seen < 4 {
		t.Fatalf("a playing film handed out %d pictures in three seconds", seen)
	}
	if live.Position() <= paused {
		t.Fatalf("the clock stands at %v after playing", live.Position())
	}
}

func TestAFilmIsDecodedNoWiderThanTheStage(t *testing.T) {
	ffTestTools(t)
	path := ffTestClip(t, 3) // 320 x 180
	cases := []struct{ cap, w, h int }{
		{0, 320, 180},    // its own size
		{320, 320, 180},  // the same
		{160, 160, 90},   // half, both sides even
		{1000, 320, 180}, // never larger than the film
	}
	for _, tc := range cases {
		info, err := ffProbe(context.Background(), path, nil)
		if err != nil {
			t.Fatal(err)
		}
		live, err := openFFLive(context.Background(), path, StreamOptions{MaxWidth: tc.cap}, tc.cap)
		if err != nil {
			t.Fatalf("cap %d: %v", tc.cap, err)
		}
		w, h := live.Size()
		live.Close()
		if w != tc.w || h != tc.h {
			t.Fatalf("a %dx%d film capped to %d is %dx%d, want %dx%d", info.Width, info.Height, tc.cap, w, h, tc.w, tc.h)
		}
	}
}

func TestACappedFilmHandsOutCappedPictures(t *testing.T) {
	ffTestTools(t)
	path := ffTestClip(t, 3)
	live, err := openFFLive(context.Background(), path, StreamOptions{MaxWidth: 160}, 160)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	live.Play()
	want := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !want {
		f, err := live.Frame()
		if err != nil {
			t.Fatal(err)
		}
		if f.Image != nil {
			if b := f.Image.Bounds(); b.Dx() != 160 || b.Dy() != 90 {
				t.Fatalf("a picture is %v, want 160x90", b)
			}
			want = true
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !want {
		t.Fatal("no picture came in two seconds")
	}
}

func TestSRTSaysWhatItReads(t *testing.T) {
	srt := "1\r\n00:00:01,000 --> 00:00:02,500\r\nHello\r\nthere\r\n\r\n2\r\n00:00:03,000 --> 00:00:04,000\r\n<i>Bye</i>\r\n"
	cues := parseSRT(srt)
	if len(cues) != 2 {
		t.Fatalf("read %d cues, want 2", len(cues))
	}
	if cues[0].Start != time.Second || cues[0].End != 2500*time.Millisecond {
		t.Fatalf("the first cue runs %v to %v", cues[0].Start, cues[0].End)
	}
	if cues[0].Text != "Hello\nthere" {
		t.Fatalf("the first cue says %q", cues[0].Text)
	}
	if cues[1].Text != "Bye" {
		t.Fatalf("the second cue says %q, want the words without their markup", cues[1].Text)
	}
}
