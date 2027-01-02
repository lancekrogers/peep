package media

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVideoBox(t *testing.T) {
	cases := []struct {
		name         string
		paneW, paneH int
		w, h         int
	}{
		{"pane larger than cap", 3000, 1700, VideoCapWidth, VideoCapHeight},
		{"pane smaller than cap", 640, 360, 640, 360},
		{"only width smaller", 400, 1700, 400, VideoCapHeight},
		{"only height smaller", 3000, 200, VideoCapWidth, 200},
		{"unknown pane", 0, 0, VideoCapWidth, VideoCapHeight},
		{"negative pane", -4, -2, VideoCapWidth, VideoCapHeight},
		{"unknown width only", 0, 300, VideoCapWidth, 300},
		{"tiny pane keeps a usable frame", 3, 2, minVideoSide, minVideoSide},
		{"pane exactly the cap", VideoCapWidth, VideoCapHeight, VideoCapWidth, VideoCapHeight},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, h := VideoBox(c.paneW, c.paneH)
			if w != c.w || h != c.h {
				t.Fatalf("VideoBox(%d, %d) = %dx%d, want %dx%d", c.paneW, c.paneH, w, h, c.w, c.h)
			}
		})
	}
}

func TestNativeFilterBoundsAndKeepsAspect(t *testing.T) {
	got := nativeFilter(12, 960, 540)
	for _, want := range []string{"fps=12", "min(iw,960)", "min(ih,540)", "force_original_aspect_ratio=decrease"} {
		if !strings.Contains(got, want) {
			t.Fatalf("filter %q is missing %q", got, want)
		}
	}
}

func TestNativeFramesRejectEmptyBox(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	f := <-NativeFramesInBox(ctx, "unused.mp4", 0, 12, 0, 540)
	if f.Err == nil {
		t.Fatal("empty box accepted")
	}
}

// makeClip writes a two-second clip of the given size with ffmpeg's test pattern.
func makeClip(t *testing.T, w, h int) string {
	t.Helper()
	return makeClipAs(t, w, h, "yuv420p")
}

func makeClipAs(t *testing.T, w, h int, pixels string) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	path := filepath.Join(t.TempDir(), "clip.mp4")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi",
		"-i", fmt.Sprintf("testsrc2=size=%dx%d:rate=24:duration=2", w, h),
		"-pix_fmt", pixels, "-c:v", "libx264", "-preset", "ultrafast", path).CombinedOutput()
	if err != nil {
		t.Skipf("ffmpeg cannot build the test clip: %v: %.200s", err, out)
	}
	return path
}

func firstFrameSize(t *testing.T, path string, box [2]int) (int, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	frames := NativeFramesInBox(ctx, path, 0, 12, box[0], box[1])
	f := <-frames
	if f.Err != nil {
		t.Fatal(f.Err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(f.PNG))
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	for range frames {
	}
	return cfg.Width, cfg.Height
}

func TestNativeFramesInBoxFitsTheBox(t *testing.T) {
	big := makeClip(t, 1920, 1080)
	cases := []struct {
		name string
		clip string
		box  [2]int
		w, h int
	}{
		{"scaled down to the cap", big, [2]int{VideoCapWidth, VideoCapHeight}, 960, 540},
		{"limited by a narrow pane, aspect kept", big, [2]int{400, 400}, 400, 225},
		{"limited by a short pane, aspect kept", big, [2]int{1000, 270}, 480, 270},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, h := firstFrameSize(t, c.clip, c.box)
			if w != c.w || h != c.h {
				t.Fatalf("frame is %dx%d, want %dx%d", w, h, c.w, c.h)
			}
		})
	}
	t.Run("never upscaled", func(t *testing.T) {
		small := makeClip(t, 320, 180)
		if w, h := firstFrameSize(t, small, [2]int{VideoCapWidth, VideoCapHeight}); w != 320 || h != 180 {
			t.Fatalf("small clip became %dx%d", w, h)
		}
	})
}

func TestNativeFramesStayEightBit(t *testing.T) {
	path := makeClipAs(t, 320, 180, "yuv420p10le")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	frames := NativeFramesInBox(ctx, path, 0, 12, VideoCapWidth, VideoCapHeight)
	f := <-frames
	if f.Err != nil {
		t.Fatal(f.Err)
	}
	cancel()
	for range frames {
	}
	// Byte 24 of a PNG is the bit depth in its header.
	if depth := f.PNG[24]; depth != 8 {
		t.Fatalf("10-bit video became a %d-bit PNG", depth)
	}
}
