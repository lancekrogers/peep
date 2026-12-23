package media

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lancekrogers/peep/internal/svg"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == svg.WorkerArgument {
		if err := svg.Worker(os.Stdin, os.Stdout); err != nil {
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

// SVGs need no FFmpeg, so an empty PATH must still give a probe and a frame.
func TestSVGWithoutTools(t *testing.T) {
	t.Setenv("PATH", "")
	path := filepath.Join(t.TempDir(), "wide.SVG")
	if err := os.WriteFile(path, []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 10"><rect width="40" height="10" fill="#00ff00"/></svg>`), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := Probe(t.Context(), path)
	if err != nil || info.Kind != Image || !info.HasVisual || info.Width != 40 || info.Height != 10 {
		t.Fatalf("%+v %v", info, err)
	}
	frame := <-Frames(t.Context(), path, 40, 30, 0, true)
	if frame.Err != nil {
		t.Fatal(frame.Err)
	}
	at := func(x, y int) [3]byte { return [3]byte(frame.RGB[(y*40+x)*3:]) }
	if at(20, 15) != [3]byte{0, 255, 0} || at(20, 2) != [3]byte{} {
		t.Fatalf("picture %v, padding %v", at(20, 15), at(20, 2))
	}
}
