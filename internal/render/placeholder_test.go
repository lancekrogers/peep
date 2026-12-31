package render

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi/kitty"
)

func testPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// outside returns what the terminal around tmux receives.
func outside(s string) string {
	var out strings.Builder
	for {
		_, rest, ok := strings.Cut(s, "\x1bPtmux;")
		if !ok {
			return out.String()
		}
		for i := 0; i < len(rest); i++ {
			if rest[i] == 0x1b {
				if rest[i+1] == '\\' {
					s = rest[i+2:]
					break
				}
				i++
			}
			out.WriteByte(rest[i])
		}
	}
}

func cells(s string) int { return strings.Count(s, string(kitty.Placeholder)) }

func newTestPlaceholders() (*PlaceholderWriter, *bytes.Buffer) {
	out := &bytes.Buffer{}
	w := &PlaceholderWriter{out: out, imageID: 128}
	_, _ = w.Write([]byte("\x1b[?1049h"))
	_, _ = w.Write([]byte("\x1b[Hr0\r\nr1\r\nr2\r\nr3\r\nr4"))
	out.Reset()
	return w, out
}

func flush(w *PlaceholderWriter, out *bytes.Buffer, text string) string {
	out.Reset()
	_, _ = w.Write([]byte(text))
	return out.String()
}

func TestPlaceholderPictureLifecycle(t *testing.T) {
	w, out := newTestPlaceholders()
	defer w.Close()
	picture := testPNG(t, 8, 8)
	rect := Placement{X: 4, Y: 1, Columns: 3, Rows: 2}
	w.Set(picture, 1, rect, true)
	got := flush(w, out, "")
	if commands := outside(got); !strings.Contains(commands, "a=t,f=100,t=d,i=128") || !strings.Contains(commands, "a=p,U=1,i=128,c=3,r=2") {
		t.Fatalf("terminal received %q", commands)
	}
	if n := cells(got); n != 6 {
		t.Fatalf("printed %d cells, want 6", n)
	}
	if strings.Contains(strings.ReplaceAll(got, "\x1b\x1b", ""), "\x1b_G") {
		t.Fatal("a graphics command reached tmux without passthrough")
	}
	if got = flush(w, out, "\x1b[H\r\nR1\r\n\r\n\r\n"); cells(got) != 3 || outside(got) != "" {
		t.Errorf("repainting one row printed %d cells and sent %q", cells(got), outside(got))
	}
	if got = flush(w, out, "\x1b[HR0\r\n\r\n\r\n\r\n"); cells(got) != 0 {
		t.Errorf("repainting another row printed %d cells", cells(got))
	}
	w.Set(picture, 2, rect, true)
	commands := outside(flush(w, out, ""))
	upload, remove := strings.Index(commands, "a=t,f=100,t=d,i=160"), strings.Index(commands, "a=d,d=I,i=128")
	if upload < 0 || remove < upload {
		t.Errorf("a new frame must arrive before the old one goes: %q", commands)
	}
	w.Set(nil, 3, rect, false)
	got = flush(w, out, "")
	if !strings.Contains(got, "R1") || !strings.Contains(got, "r2") || strings.Contains(got, "r3") {
		t.Errorf("hiding did not restore exactly the covered text: %q", got)
	}
	if !strings.Contains(outside(got), "a=d,d=I,i=160") {
		t.Error("the hidden picture was not deleted")
	}
}

func TestPlaceholderScrollReusesUpload(t *testing.T) {
	w, out := newTestPlaceholders()
	defer w.Close()
	p := ImagePlacement{PNG: testPNG(t, 8, 80), Key: 1, Rect: Placement{Columns: 2, Rows: 4}, Width: 8, Height: 32, TotalRows: 10}
	w.SetImages([]ImagePlacement{p})
	if got := outside(flush(w, out, "")); !strings.Contains(got, "c=2,r=10") {
		t.Fatalf("placement does not cover the whole picture: %q", got)
	}
	p.Row, p.Y = 5, 40
	w.SetImages([]ImagePlacement{p})
	got := flush(w, out, "")
	if outside(got) != "" {
		t.Errorf("scrolling sent %q", outside(got))
	}
	if want := string([]rune{kitty.Placeholder, kitty.Diacritic(5), kitty.Diacritic(0)}); !strings.Contains(got, want) || cells(got) != 8 {
		t.Errorf("scrolled cells = %q", got)
	}
}

func TestPlaceholderTallPictureIsCropped(t *testing.T) {
	w, out := newTestPlaceholders()
	defer w.Close()
	w.SetImages([]ImagePlacement{{PNG: testPNG(t, 4, 800), Key: 1, Rect: Placement{Columns: 2, Rows: 4}, Y: 600, Width: 4, Height: 8, Row: 300, TotalRows: 400}})
	if got := outside(flush(w, out, "")); !strings.Contains(got, "c=2,r=4") {
		t.Errorf("crop was not placed on its own: %q", got)
	}
	w.SetImages([]ImagePlacement{{PNG: []byte("not a picture"), Key: 2, Rect: Placement{Columns: 2, Rows: 4}, Row: 300, TotalRows: 400}})
	if got := flush(w, out, "\x1b[Hstill here"); !strings.Contains(got, "still here") {
		t.Errorf("a broken picture stopped the text: %q", got)
	}
}

func TestPlaceholderHighImageID(t *testing.T) {
	var buf bytes.Buffer
	writePlaceholders(&buf, 0x05010203, 1, 1)
	want := "\x1b[38;2;1;2;3m" + string([]rune{kitty.Placeholder, kitty.Diacritic(1), kitty.Diacritic(0), kitty.Diacritic(5)})
	if buf.String() != want {
		t.Errorf("cell = %q, want %q", buf.String(), want)
	}
}

func TestPlaceholderExitAndClose(t *testing.T) {
	w, out := newTestPlaceholders()
	w.Set(testPNG(t, 2, 2), 1, Placement{Columns: 1, Rows: 1}, true)
	_, _ = w.Write(nil)
	if got := outside(flush(w, out, "\x1b[?1049l")); !strings.Contains(got, "a=d,d=I,i=128") {
		t.Errorf("leaving the screen kept the picture: %q", got)
	}
	w.Set(testPNG(t, 2, 2), 2, Placement{Columns: 1, Rows: 1}, true)
	if got := flush(w, out, "shell"); cells(got) != 0 {
		t.Error("a picture was drawn on the normal screen")
	}
	_, _ = w.Write([]byte("\x1b[?1049h"))
	w.Set(testPNG(t, 2, 2), 3, Placement{Columns: 1, Rows: 1}, true)
	_, _ = w.Write(nil)
	out.Reset()
	if err := w.Close(); err != nil || !strings.Contains(outside(out.String()), "a=d,d=I") {
		t.Errorf("close = %v, sent %q", err, outside(out.String()))
	}
}
