package player

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func eventually(t *testing.T, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if f() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("playback condition timed out")
}
func TestPlayback(t *testing.T) {
	if os.Getenv("PEEP_INTEGRATION") == "" {
		t.Skip("set PEEP_INTEGRATION=1")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	p, err := New(ctx, "null", 70)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for _, name := range []string{"03-video.mp4", "04-audio.wav", "02-animation.gif"} {
		t.Run(name, func(t *testing.T) {
			path, _ := filepath.Abs(filepath.Join("../../tmp/fixtures", name))
			if err := p.Load(ctx, path); err != nil {
				t.Fatal(err)
			}
			if err := p.Pause(ctx, false); err != nil {
				t.Fatal(err)
			}
			eventually(t, func() bool { return p.Snapshot().Position > 0.2 })
			if err := p.Pause(ctx, true); err != nil {
				t.Fatal(err)
			}
			eventually(t, func() bool { return p.Snapshot().Paused })
			pos := p.Snapshot().Position
			time.Sleep(180 * time.Millisecond)
			if math.Abs(p.Snapshot().Position-pos) > 0.12 {
				t.Fatal("paused clock advanced")
			}
			if err := p.Seek(ctx, 1.5); err != nil {
				t.Fatal(err)
			}
			eventually(t, func() bool { return math.Abs(p.Snapshot().Position-1.5) < 0.15 })
			if err := p.Seek(ctx, 0); err != nil {
				t.Fatal(err)
			}
			eventually(t, func() bool { return p.Snapshot().Position < 0.15 })
		})
	}
	if err := p.Load(ctx, "/nonexistent/peep-missing.mp4"); err == nil {
		t.Fatal("missing file load succeeded")
	}
	dir := p.dir
	p.Close()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("IPC directory not removed")
	}
}

func TestMpvArgsStartAtTheGivenVolume(t *testing.T) {
	for volume, want := range map[float64]string{70: "--volume=70", 100: "--volume=100", 0: "--volume=0", 72.5: "--volume=72.5", 35: "--volume=35"} {
		args := mpvArgs("/tmp/ipc", "", volume)
		found := 0
		for _, a := range args {
			if a == want {
				found++
			}
			if len(a) > 9 && a[:9] == "--volume=" && a != want {
				t.Errorf("volume %v: unexpected argument %s", volume, a)
			}
		}
		if found != 1 {
			t.Errorf("volume %v: %q appears %d times in %v", volume, want, found, args)
		}
	}
	args := mpvArgs("/tmp/ipc", "null", 70)
	hasAO, hasSocket := false, false
	for _, a := range args {
		hasAO = hasAO || a == "--ao=null"
		hasSocket = hasSocket || a == "--input-ipc-server=/tmp/ipc"
	}
	if !hasAO || !hasSocket {
		t.Fatalf("audio output or socket missing from %v", args)
	}
	for _, a := range mpvArgs("/tmp/ipc", "", 70) {
		if len(a) > 5 && a[:5] == "--ao=" {
			t.Fatalf("no audio output was requested but %s was passed", a)
		}
	}
}
