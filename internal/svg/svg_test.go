package svg

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// The built-in converter runs in a child copy of the current executable.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == WorkerArgument {
		if err := Worker(os.Stdin, os.Stdout); err != nil {
			os.Stderr.WriteString(err.Error())
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

func write(t *testing.T, source string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "x.svg")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func drawn(t *testing.T, render func(context.Context, string) ([]byte, error), source string) image.Image {
	t.Helper()
	data, err := render(t.Context(), write(t, source))
	if err != nil {
		t.Fatal(err)
	}
	im, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return im
}

func near(im image.Image, x, y int, want [4]uint32) bool {
	r, g, b, a := im.At(x, y).RGBA()
	for i, v := range []uint32{r >> 8, g >> 8, b >> 8, a >> 8} {
		if max(v, want[i])-min(v, want[i]) > 4 {
			return false
		}
	}
	return true
}

func TestProbeSizes(t *testing.T) {
	t.Setenv("PATH", "")
	for name, tc := range map[string]struct {
		root       string
		w, h       int
		simplified bool
	}{
		"view box":       {`<svg viewBox="0 0 20 10"/>`, 20, 10, false},
		"commas":         {`<svg viewBox="0,0,20,10"/>`, 20, 10, false},
		"no view box":    {`<svg width="100" height="60"/>`, 100, 60, false},
		"units":          {`<svg width="1in" height="72pt"/>`, 96, 96, false},
		"percent":        {`<svg width="100%" height="100%" viewBox="0 0 8 4"/>`, 8, 4, false},
		"one side":       {`<svg width="200" viewBox="0 0 20 10"/>`, 200, 100, false},
		"nothing":        {`<svg/>`, 300, 150, false},
		"not a number":   {`<svg viewBox="0 0 NaN 10"/>`, 300, 150, false},
		"advanced":       {`<svg><defs><mask id="m"/></defs></svg>`, 300, 150, true},
		"entity":         {`<!DOCTYPE svg [<!ENTITY ns "http://www.w3.org/2000/svg">]><svg xmlns="&ns;" viewBox="0 0 5 5"/>`, 5, 5, false},
		"prefixed names": {`<s:svg xmlns:s="http://www.w3.org/2000/svg" viewBox="0 0 5 5"/>`, 5, 5, false},
	} {
		got, err := Probe(t.Context(), write(t, tc.root))
		if want := (Info{tc.w, tc.h, tc.simplified}); err != nil || got != want {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func TestRejectsBrokenFiles(t *testing.T) {
	for name, source := range map[string]string{
		"empty": "", "text": "hello", "other root": "<html/>", "unclosed": `<svg viewBox="0 0 1 1"><g></svg>`,
		"huge": `<svg width="1e9" height="1"/>`, "too large": "<svg>" + strings.Repeat(" ", MaxSource) + "</svg>",
	} {
		path := write(t, source)
		if _, err := Probe(t.Context(), path); err == nil {
			t.Errorf("%s: probed", name)
		}
		if _, err := Render(t.Context(), path); err == nil {
			t.Errorf("%s: rendered", name)
		}
	}
	fifo := filepath.Join(t.TempDir(), "pipe.svg")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Probe(t.Context(), fifo); err == nil {
		t.Error("FIFO probed")
	}
}

func testPicture(t *testing.T) {
	body := `<rect width="50" height="50" fill="#ff0000"/>`
	for name, root := range map[string]string{
		"view box": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 50">`,
		"size":     `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" width="100" height="50">`,
		"doctype":  `<!DOCTYPE svg [<!ENTITY ns "http://www.w3.org/2000/svg">]><svg xmlns="&ns;" style="opacity:1" width="1in" height=".5in" viewBox="0 0 100 50">`,
	} {
		im := drawn(t, Render, root+body+"</svg>")
		if b := im.Bounds(); b.Dx() != maxSide || b.Dy() != maxSide/2 {
			t.Fatalf("%s: size %v", name, b)
		}
		if !near(im, 400, 400, [4]uint32{255, 0, 0, 255}) || !near(im, 1200, 400, [4]uint32{}) {
			t.Errorf("%s: colors %v %v", name, im.At(400, 400), im.At(1200, 400))
		}
	}
	preview := drawn(t, Preview, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 50">`+body+`</svg>`)
	if !near(preview, 400, 400, [4]uint32{255, 0, 0, 255}) || !near(preview, 1210, 10, [4]uint32{134, 139, 150, 255}) && !near(preview, 1210, 10, [4]uint32{152, 157, 168, 255}) {
		t.Errorf("backdrop: %v %v", preview.At(400, 400), preview.At(1210, 10))
	}
}

func TestBuiltInConverter(t *testing.T) {
	t.Setenv("PATH", "")
	testPicture(t)
}

func TestRsvgConverter(t *testing.T) {
	if _, err := exec.LookPath(converter); err != nil {
		if os.Getenv("PEEP_INTEGRATION") != "" {
			t.Fatal(err)
		}
		t.Skip("rsvg-convert is not installed")
	}
	testPicture(t)
	// The built-in converter ignores masks; rsvg-convert must not.
	masked := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 50"><mask id="m"><rect width="25" height="50" fill="#fff"/></mask><rect width="50" height="50" fill="#f00" mask="url(#m)"/></svg>`
	im := drawn(t, Render, masked)
	if !near(im, 200, 400, [4]uint32{255, 0, 0, 255}) || !near(im, 600, 400, [4]uint32{}) {
		t.Errorf("mask ignored: %v %v", im.At(200, 400), im.At(600, 400))
	}
	path := write(t, masked)
	if info, err := Probe(t.Context(), path); err != nil || info.Simplified {
		t.Errorf("%+v %v", info, err)
	}
	// A picture beside the file must not be read.
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "side.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><image href="side.svg" width="10" height="10"/></svg>`), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := Render(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if im, _ := png.Decode(bytes.NewReader(data)); !near(im, 800, 800, [4]uint32{}) {
		t.Error("linked file was drawn")
	}
}

func TestRenderCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Render(ctx, write(t, `<svg/>`)); err == nil {
		t.Fatal("cancelled render succeeded")
	}
}
