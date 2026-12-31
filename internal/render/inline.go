package render

import (
	"bytes"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/sys/unix"
)

// InlineWriter draws pictures with Sixel or the iTerm2 inline image protocol.
//
// These terminals have no picture to move or delete: drawing replaces the
// pixels of some cells, and text written there replaces them again. So the
// writer leaves out the blank cells Bubble Tea would write over a picture, and
// paints remembered text over a picture that has gone.
//
// Encoding takes tens of milliseconds, so it runs on its own goroutine without
// the lock. Until a new picture is ready the old one stays on screen.
type InlineWriter struct {
	mu       sync.Mutex
	out      io.Writer
	fd       uintptr
	encoder  inlineEncoder
	cellSize func() (width, height int)
	rows     rowMemory
	frames   frameMeter
	closed   bool
	encoding bool
	wanted   map[int]inlineImage
	ready    map[int]encodedImage
	drawn    map[int]encodedImage
}

type encodedImage struct {
	state inlineState
	data  []byte
	err   error
}

// newInlineWriter takes over a screen whose text is already in rows.
func newInlineWriter(out *os.File, protocol Protocol, c Capabilities, rows rowMemory) *InlineWriter {
	fallbackWidth, fallbackHeight := c.CellWidth, c.CellHeight
	if fallbackWidth < 1 || fallbackHeight < 1 {
		fallbackWidth, fallbackHeight = defaultCellWidth, defaultCellHeight
	}
	return &InlineWriter{
		out: out, fd: out.Fd(), rows: rows,
		encoder: inlineEncoder{protocol, c.MaxWidth, c.MaxHeight},
		cellSize: func() (int, int) {
			ws, err := unix.IoctlGetWinsize(int(out.Fd()), unix.TIOCGWINSZ)
			if err != nil || ws.Col == 0 || ws.Row == 0 || ws.Xpixel < ws.Col || ws.Ypixel < ws.Row {
				return fallbackWidth, fallbackHeight
			}
			return int(ws.Xpixel) / int(ws.Col), int(ws.Ypixel) / int(ws.Row)
		},
	}
}

func (w *InlineWriter) Fd() uintptr { return w.fd }

func (w *InlineWriter) Set(data []byte, key int, rect Placement, visible bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wanted = map[int]inlineImage{}
	width, height := PNGSize(data)
	if visible && width > 0 && rect.Columns > 0 && rect.Rows > 0 {
		cellWidth, cellHeight := w.cellSize()
		rect = FitPlacement(rect, width, height, cellWidth, cellHeight)
		w.wanted[0] = inlineImage{ImagePlacement{PNG: data, Key: key, Rect: rect, Width: width, Height: height}, cellWidth, cellHeight}
	}
	w.update()
}

func (w *InlineWriter) SetImages(images []ImagePlacement) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wanted = map[int]inlineImage{}
	cellWidth, cellHeight := w.cellSize()
	for i, p := range images[:min(len(images), maxDocumentImages)] {
		w.wanted[i+1] = inlineImage{p, cellWidth, cellHeight}
	}
	w.update()
}

// update starts the encoder when a wanted picture is not encoded yet, and
// removes pictures that are no longer wanted.
func (w *InlineWriter) update() {
	if w.closed {
		return
	}
	if _, _, ok := w.next(); ok && !w.encoding {
		w.encoding = true
		go w.encodeWanted()
	}
	for slot := range w.drawn {
		if _, ok := w.wanted[slot]; !ok {
			_, _ = w.writeLocked(nil)
			return
		}
	}
}

func (w *InlineWriter) next() (int, inlineImage, bool) {
	for slot, p := range w.wanted {
		if done, ok := w.ready[slot]; !ok || done.state != p.state() {
			return slot, p, true
		}
	}
	return 0, inlineImage{}, false
}

func (w *InlineWriter) encodeWanted() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for !w.closed {
		slot, p, ok := w.next()
		if !ok {
			break
		}
		w.mu.Unlock()
		data, err := w.encoder.encode(p)
		w.mu.Lock()
		if w.closed {
			break
		}
		// A newer video frame may be waiting already. This one still goes out if
		// it fits the same cells, or a slow encoder would never show anything.
		now, ok := w.wanted[slot]
		if !ok || !sameCells(now.state(), p.state()) {
			continue
		}
		if w.ready == nil {
			w.ready = map[int]encodedImage{}
		}
		w.ready[slot] = encodedImage{p.state(), data, err}
		_, _ = w.writeLocked(nil)
	}
	w.encoding = false
}

// sameCells reports two pictures that differ only in their pixels.
func sameCells(a, b inlineState) bool {
	a.Key = b.Key
	return a == b
}

func (w *InlineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writeLocked(p)
}

func (w *InlineWriter) writeLocked(p []byte) (int, error) {
	if bytes.Contains(p, []byte("\x1b[?1049h")) {
		w.closed = false
		w.rows = rowMemory{}
	}
	if bytes.Contains(p, []byte("\x1b[?1049l")) {
		// The other screen takes the pictures with it.
		w.closed, w.wanted, w.ready, w.drawn = true, nil, nil, nil
	}
	var buf bytes.Buffer
	buf.WriteString("\x1b[?2026h")
	painted := w.rows.observe(p)
	if bytes.Contains(p, []byte(ansi.EraseEntireScreen)) || bytes.Contains(p, []byte(ansi.EraseScreenBelow)) {
		w.drawn = nil
	}
	if len(w.drawn) == 0 || painted == nil {
		buf.Write(p)
	} else {
		buf.WriteString("\x1b7")
		for _, y := range painted {
			w.paintAround(&buf, y)
		}
		buf.WriteString("\x1b8")
	}
	newFrame := w.replacePictures(&buf)
	buf.WriteString("\x1b[?2026l")
	if _, err := w.out.Write(buf.Bytes()); err != nil {
		return 0, err
	}
	if newFrame {
		w.frames.add(time.Now())
	}
	return len(p), nil
}

// paintAround writes one row of text and skips the cells under pictures.
func (w *InlineWriter) paintAround(buf *bytes.Buffer, y int) {
	var covered []Placement
	for _, d := range w.drawn {
		if r := d.state.Rect; y >= r.Y && y < r.Y+r.Rows {
			covered = append(covered, r)
		}
	}
	if len(covered) == 0 {
		w.rows.replay(buf, y, 1)
		return
	}
	slices.SortFunc(covered, func(a, b Placement) int { return a.X - b.X })
	text := strings.TrimSuffix(w.rows.rows[y], ansi.EraseLineRight)
	x := 0
	for _, r := range append(covered, Placement{X: ansi.StringWidth(text)}) {
		if r.X > x {
			buf.WriteString("\x1b[0m" + ansi.CursorPosition(x+1, y+1) + ansi.Cut(text, x, r.X) + "\x1b[0m")
		}
		x = max(x, r.X+r.Columns)
	}
}

// paintRows writes the text of every row the rectangles touch.
func (w *InlineWriter) paintRows(buf *bytes.Buffer, rects []Placement) {
	if len(rects) == 0 {
		return
	}
	buf.WriteString("\x1b7")
	for _, r := range rects {
		for y := r.Y; y < min(r.Y+r.Rows, len(w.rows.rows)); y++ {
			w.paintAround(buf, y)
		}
	}
	buf.WriteString("\x1b8")
}

// replacePictures covers pictures that moved or went away and draws the ones
// that are ready. It reports whether slot 0 got a new picture.
func (w *InlineWriter) replacePictures(buf *bytes.Buffer) (newFrame bool) {
	var uncovered []Placement
	for slot, old := range w.drawn {
		_, wanted := w.wanted[slot]
		next, encoded := w.ready[slot]
		failed := encoded && next.err != nil
		if wanted && !failed && (!encoded || next.state.Rect == old.state.Rect) {
			continue
		}
		uncovered = append(uncovered, old.state.Rect)
		delete(w.drawn, slot)
	}
	w.paintRows(buf, uncovered)
	var added []Placement
	for slot := range w.wanted {
		next, ok := w.ready[slot]
		old, shown := w.drawn[slot]
		if !ok || next.err != nil || (shown && old.state == next.state) {
			continue
		}
		buf.Write(next.data)
		if w.drawn == nil {
			w.drawn = map[int]encodedImage{}
		}
		w.drawn[slot] = encodedImage{state: next.state}
		added = append(added, next.state.Rect)
		newFrame = newFrame || slot == 0
	}
	if w.encoder.protocol == ProtocolITerm2 {
		// Konsole claims one column more than the picture fills, and shows what
		// was behind it there.
		w.paintRows(buf, added)
	}
	for slot := range w.ready {
		if _, ok := w.wanted[slot]; !ok {
			delete(w.ready, slot)
		}
	}
	return newFrame
}

func (w *InlineWriter) FrameRate() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.frames.rate()
}

func (w *InlineWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed, w.wanted, w.ready, w.drawn = true, nil, nil, nil
	return nil
}

func (w *InlineWriter) Read(p []byte) (int, error) {
	if r, ok := w.out.(io.Reader); ok {
		return r.Read(p)
	}
	return 0, io.EOF
}
