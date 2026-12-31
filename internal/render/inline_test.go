package render

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"
)

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) take() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.b.String()
	l.b.Reset()
	return s
}

const itermMark = "\x1b]1337;File="

func newTestInline() (*InlineWriter, *lockedBuffer) {
	out := &lockedBuffer{}
	w := &InlineWriter{out: out, encoder: inlineEncoder{protocol: ProtocolITerm2}, cellSize: func() (int, int) { return 10, 20 }}
	_, _ = w.Write([]byte("\x1b[?1049h"))
	_, _ = w.Write([]byte("\x1b[Hab....yz\r\ncd....wx\r\nef....uv"))
	out.take()
	return w, out
}

// settled waits for the encoder and returns everything written.
func settled(t *testing.T, w *InlineWriter, out *lockedBuffer) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		w.mu.Lock()
		_, _, pending := w.next()
		busy := pending || w.encoding
		w.mu.Unlock()
		if !busy {
			return out.take()
		}
		if time.Now().After(deadline) {
			t.Fatal("encoder did not finish")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestInlinePictureLifecycle(t *testing.T) {
	w, out := newTestInline()
	defer w.Close()
	picture, rect := halves(t, 8, 8), Placement{X: 2, Y: 0, Columns: 4, Rows: 2}
	w.Set(picture, 1, rect, true)
	if got := settled(t, w, out); strings.Count(got, itermMark) != 1 || !strings.Contains(got, "\x1b[1;3H"+itermMark) {
		t.Fatalf("first draw = %.120q", got)
	}
	_, _ = w.Write([]byte("\x1b[HAB....YZ\r\n\r\n"))
	got := out.take()
	if !strings.Contains(got, "AB") || !strings.Contains(got, "YZ") || strings.Contains(got, "....") {
		t.Errorf("a repainted row wrote over the picture: %q", got)
	}
	if strings.Contains(got, itermMark) {
		t.Error("the picture was sent again although nothing touched it")
	}
	w.Set(picture, 1, rect, true)
	if got := settled(t, w, out); got != "" {
		t.Errorf("an unchanged picture wrote %.80q", got)
	}
	w.Set(nil, 2, rect, false)
	got = settled(t, w, out)
	if !strings.Contains(got, "AB....YZ") || !strings.Contains(got, "cd....wx") || strings.Contains(got, "ef") {
		t.Errorf("hiding did not repaint exactly the covered rows: %q", got)
	}
}

func TestInlineOldPictureStaysUntilReplaced(t *testing.T) {
	w, out := newTestInline()
	defer w.Close()
	w.Set(halves(t, 8, 8), 1, Placement{X: 2, Y: 0, Columns: 4, Rows: 2}, true)
	settled(t, w, out)
	w.Set(halves(t, 8, 4), 2, Placement{X: 2, Y: 0, Columns: 4, Rows: 2}, true)
	got := settled(t, w, out)
	text, draw := strings.Index(got, "ab....yz"), strings.Index(got, itermMark)
	if text < 0 || draw < text || strings.Count(got, "\x1b[?2026h") != 1 {
		t.Errorf("the old shape must be covered and the new one drawn in one update: %.200q", got)
	}
}

func TestInlineITerm2RepaintsTextBesideThePicture(t *testing.T) {
	w, out := newTestInline()
	defer w.Close()
	w.Set(halves(t, 8, 8), 1, Placement{X: 2, Y: 0, Columns: 4, Rows: 2}, true)
	_, after, _ := strings.Cut(settled(t, w, out), itermMark)
	if !strings.Contains(after, "yz") || !strings.Contains(after, "wx") || strings.Contains(after, "....") {
		t.Errorf("after the picture came %q", after[max(0, len(after)-200):])
	}
}

func TestInlineScreenClearRedraws(t *testing.T) {
	w, out := newTestInline()
	defer w.Close()
	w.Set(halves(t, 8, 8), 1, Placement{X: 2, Y: 0, Columns: 4, Rows: 2}, true)
	settled(t, w, out)
	_, _ = w.Write([]byte("\x1b[2J"))
	if got := out.take(); !strings.Contains(got, itermMark) {
		t.Errorf("a cleared screen lost the picture: %q", got)
	}
}

func TestInlineBrokenPictureIsRemoved(t *testing.T) {
	w, out := newTestInline()
	defer w.Close()
	rect := Placement{X: 2, Y: 0, Columns: 4, Rows: 2}
	good := halves(t, 8, 8)
	w.Set(good, 1, rect, true)
	settled(t, w, out)
	broken := append([]byte(nil), good[:40]...)
	w.SetImages([]ImagePlacement{{PNG: broken, Key: 2, Rect: rect, Width: 1, Height: 1}})
	if got := settled(t, w, out); !strings.Contains(got, "ab....yz") || strings.Contains(got, itermMark) {
		t.Errorf("wrote %.120q", got)
	}
}

func TestInlineVideoKeepsShowingFrames(t *testing.T) {
	w, out := newTestInline()
	defer w.Close()
	rect := Placement{X: 2, Y: 0, Columns: 4, Rows: 2}
	for key := range 50 {
		w.Set(halves(t, 200, 200), key, rect, true)
		time.Sleep(time.Millisecond)
	}
	settled(t, w, out)
	if w.FrameRate() < 2 {
		t.Errorf("%d frames shown", w.FrameRate())
	}
}

func TestInlineExitStopsDrawing(t *testing.T) {
	w, out := newTestInline()
	w.Set(halves(t, 400, 400), 1, Placement{Columns: 4, Rows: 2}, true)
	_, _ = w.Write([]byte("\x1b[?1049l"))
	out.take()
	time.Sleep(50 * time.Millisecond)
	if got := out.take(); got != "" {
		t.Errorf("wrote %.80q on the normal screen", got)
	}
	if err := w.Close(); err != nil {
		t.Error(err)
	}
}
