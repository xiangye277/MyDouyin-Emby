package app

// The crash this file exists for: a stream opened with ffmpeg answered with a
// frame that had no picture, and the player was built around nothing. The path
// is the one a viewer takes when they press play, so it is tested headlessly,
// without a window and without the server.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/emby"
	"douyin/internal/media"
)

// aLocalFilm writes a short film to play, and points the decoder at ffmpeg.
func aLocalFilm(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("MYEMBY_FFMPEG")
	if dir == "" {
		t.Skip("MYEMBY_FFMPEG is not set: no ffmpeg to play with")
	}
	media.SetFFmpegDir(dir)
	t.Cleanup(func() { media.SetFFmpegDir("") })
	if media.FFmpegPath() == "" {
		t.Fatalf("ffmpeg in %s is not a working pair", dir)
	}
	path := filepath.Join(t.TempDir(), "film.mkv")
	cmd := exec.Command(media.FFmpegPath(), "-y", "-v", "error",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24:duration=3",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=3",
		"-c:v", "libx265", "-pix_fmt", "yuv420p10le", "-x265-params", "log-level=none",
		"-c:a", "aac", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the film: %v: %s", err, out)
	}
	return path
}

func TestAFilmTakesTheSystemDecoderUnlessAsked(t *testing.T) {
	src := emby.MediaSource{Container: "mkv", MediaStreams: []emby.MediaStream{{Type: "Video", Index: 0}}}
	if got := embyStreamOptions(src, nil, nil, -1, -1, false, 1920); got.FFmpeg {
		t.Fatal("a film asked for the system decoder was handed ffmpeg")
	}
	got := embyStreamOptions(src, nil, nil, -1, -1, true, 1920)
	if !got.FFmpeg || got.MaxWidth != 1920 {
		t.Fatalf("asking for ffmpeg gave %+v", got)
	}
}

func TestPlayingAFileBuildsTheStageAroundAPicture(t *testing.T) {
	path := aLocalFilm(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream, err := openVOD(ctx, path, media.StreamOptions{FFmpeg: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	pl, err := vodPlayers(ctx, stream, false, 0)
	if err != nil {
		stream.Close()
		t.Fatalf("building the player: %v", err)
	}
	defer pl.close()
	if pl.vp == nil {
		t.Fatal("the player was built without one")
	}
	if w, h := pl.vp.Size(); w != 320 || h != 180 {
		t.Fatalf("the stage is %dx%d, want 320x180", w, h)
	}
	// The picture the player was built with is handed to the window once,
	// and it is a picture.
	pl.live.Play()
	deadline := time.Now().Add(3 * time.Second)
	pictures := 0
	for time.Now().Before(deadline) && pictures < 3 {
		f, err := pl.live.Frame()
		if err != nil {
			t.Fatalf("the film stopped: %v", err)
		}
		if f.Image != nil {
			pictures++
			if f.Image.Bounds().Dx() != 320 {
				t.Fatalf("a picture is %v", f.Image.Bounds())
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if pictures < 3 {
		t.Fatalf("the film handed out %d pictures in three seconds", pictures)
	}
	if d := pl.live.Duration(); d < 2*time.Second {
		t.Fatalf("the film says it runs %v", d)
	}
	if err := pl.live.SoundError(); err != nil {
		t.Fatalf("the sound: %v", err)
	}
}

func TestAFilmWithoutSoundIsNotAFailure(t *testing.T) {
	dir := os.Getenv("MYEMBY_FFMPEG")
	if dir == "" {
		t.Skip("MYEMBY_FFMPEG is not set")
	}
	media.SetFFmpegDir(dir)
	t.Cleanup(func() { media.SetFFmpegDir("") })
	path := filepath.Join(t.TempDir(), "silent.mkv")
	cmd := exec.Command(media.FFmpegPath(), "-y", "-v", "error",
		"-f", "lavfi", "-i", "testsrc2=size=160x90:rate=12:duration=2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the film: %v: %s", err, out)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream, err := openVOD(ctx, path, media.StreamOptions{FFmpeg: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if err := stream.SoundError(); err != nil {
		t.Fatalf("a film with no sound says its sound failed: %v", err)
	}
}
