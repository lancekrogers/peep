package render

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

const (
	// Kitty numbers placeholder rows and columns with a table of 297 marks.
	maxPlaceholderCells = 297
	// Document images use slots 1 to 8. The single picture uses slot 0 and
	// this second buffer, inside the writer's range of 64 image ids.
	placeholderBuffer = 32
	maxDocumentImages = 8
)

// PlaceholderWriter draws pictures inside tmux with Kitty Unicode placeholders.
//
// The picture travels to the outer terminal in tmux passthrough sequences. What
// peep prints in the pane is ordinary text: cells whose color names the picture
// and whose combining marks name the row and column to show. tmux moves, clips
// and repaints those cells like any other text, so the picture follows the pane.
type PlaceholderWriter struct {
	mu      sync.Mutex
	out     io.Writer
	fd      uintptr
	timer   *time.Timer
	closed  bool
	imageID int
	buffer  int
	rows    rowMemory
	frames  frameMeter
	wanted  map[int]placeholderImage
	drawn   map[int]placeholderImage
}

// placeholderImage shows rows row to row+rect.Rows of a picture that is
// totalRows tall. id is set once the picture is uploaded.
type placeholderImage struct {
	source         ImagePlacement
	rect           Placement
	row, totalRows int
	id             int
}

func (p placeholderImage) sameCells(q placeholderImage) bool {
	return p.rect == q.rect && p.row == q.row && p.totalRows == q.totalRows
}

func (p placeholderImage) same(q placeholderImage) bool {
	return p.source.Key == q.source.Key && p.sameCells(q)
}

func NewPlaceholderWriter(out *os.File) *PlaceholderWriter {
	return &PlaceholderWriter{out: out, fd: out.Fd(), imageID: os.Getpid() * 64}
}

func (w *PlaceholderWriter) Fd() uintptr { return w.fd }

func (w *PlaceholderWriter) Read(p []byte) (int, error) {
	if r, ok := w.out.(io.Reader); ok {
		return r.Read(p)
	}
	return 0, io.EOF
}

func (w *PlaceholderWriter) Set(data []byte, key int, rect Placement, visible bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wanted = map[int]placeholderImage{}
	if visible && len(data) > 0 && rect.Columns > 0 && rect.Rows > 0 {
		if spare := rect.Rows - maxPlaceholderCells; spare > 0 {
			rect.Y, rect.Rows = rect.Y+spare/2, maxPlaceholderCells
		}
		w.wanted[0] = newPlaceholderImage(ImagePlacement{PNG: data, Key: key, Rect: rect})
	}
	w.schedule()
}

func (w *PlaceholderWriter) SetImages(images []ImagePlacement) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wanted = map[int]placeholderImage{}
	for i, p := range images[:min(len(images), maxDocumentImages)] {
		w.wanted[i+1] = newPlaceholderImage(p)
	}
	w.schedule()
}

func newPlaceholderImage(p ImagePlacement) placeholderImage {
	rect := p.Rect
	if spare := rect.Columns - maxPlaceholderCells; spare > 0 {
		rect.X, rect.Columns = rect.X+spare/2, maxPlaceholderCells
	}
	return placeholderImage{source: p, rect: rect, row: p.Row, totalRows: max(p.TotalRows, p.Row+rect.Rows)}
}

func (w *PlaceholderWriter) needsDraw() bool {
	if len(w.wanted) != len(w.drawn) {
		return true
	}
	for slot, p := range w.wanted {
		if old, ok := w.drawn[slot]; !ok || !old.same(p) {
			return true
		}
	}
	return false
}

func (w *PlaceholderWriter) schedule() {
	if w.closed || w.timer != nil || !w.needsDraw() {
		return
	}
	w.timer = time.AfterFunc(time.Second/60, func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.timer = nil
		if !w.closed && w.needsDraw() {
			_, _ = w.writeLocked(nil)
		}
	})
}

func (w *PlaceholderWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writeLocked(p)
}

func (w *PlaceholderWriter) writeLocked(p []byte) (int, error) {
	if bytes.Contains(p, []byte("\x1b[?1049h")) {
		w.closed = false
		w.rows = rowMemory{}
	}
	if bytes.Contains(p, []byte("\x1b[?1049l")) {
		w.closed = true
	}
	if w.closed {
		w.wanted = nil
	}
	var buf bytes.Buffer
	buf.WriteString("\x1b[?2026h")
	repainted := map[int]bool{}
	mark := func(rows []int) {
		for _, y := range rows {
			repainted[y] = true
		}
	}
	for slot, old := range w.drawn {
		next, ok := w.wanted[slot]
		if ok && next.rect == old.rect {
			continue
		}
		buf.WriteString("\x1b7")
		mark(w.rows.replay(&buf, old.rect.Y, old.rect.Rows))
		buf.WriteString("\x1b8")
		if !ok {
			buf.WriteString(w.deleteImage(old.id))
			delete(w.drawn, slot)
		}
	}
	buf.Write(p)
	mark(w.rows.observe(p))
	newFrame := false
	for slot, p := range w.wanted {
		sent, err := w.draw(&buf, slot, p, repainted)
		if err != nil {
			// The rest of the interface must still be painted.
			delete(w.wanted, slot)
			continue
		}
		newFrame = newFrame || (sent && slot == 0)
	}
	buf.WriteString("\x1b[?2026l")
	if _, err := w.out.Write(buf.Bytes()); err != nil {
		return 0, err
	}
	if newFrame {
		w.frames.add(time.Now())
	}
	return len(p), nil
}

// draw uploads a picture if the terminal lacks it, then prints the cells that
// are new or were painted over. It reports whether it uploaded.
func (w *PlaceholderWriter) draw(buf *bytes.Buffer, slot int, p placeholderImage, repainted map[int]bool) (bool, error) {
	old, shown := w.drawn[slot]
	upload := !shown || old.source.Key != p.source.Key || (p.cropped() && !old.same(p))
	p.id = old.id
	if upload {
		data := p.source.PNG
		if p.cropped() {
			var err error
			if data, err = cropPNG(data, p.source); err != nil {
				return false, err
			}
		}
		p.id = w.imageID + slot
		if shown && old.id == p.id {
			p.id += placeholderBuffer
		}
		for _, chunk := range kittyChunks(data, p.id) {
			buf.WriteString(ansi.TmuxPassthrough(chunk))
		}
	}
	if upload || old.rect.Columns != p.rect.Columns || old.totalRows != p.totalRows {
		_, rows := p.window()
		buf.WriteString(ansi.TmuxPassthrough(fmt.Sprintf("\x1b_Ga=p,U=1,i=%d,c=%d,r=%d,q=2\x1b\\", p.id, p.rect.Columns, rows)))
	}
	all := upload || !old.sameCells(p)
	buf.WriteString("\x1b7")
	for y := range p.rect.Rows {
		if all || repainted[p.rect.Y+y] {
			first, _ := p.window()
			fmt.Fprintf(buf, "\x1b[%d;%dH\x1b[0m%s", p.rect.Y+y+1, p.rect.X+1, w.rows.styleAt(p.rect.X, p.rect.Y+y))
			writePlaceholders(buf, p.id, first+y, p.rect.Columns)
		}
	}
	buf.WriteString("\x1b[0m\x1b8")
	if shown && old.id != p.id {
		buf.WriteString(w.deleteImage(old.id))
	}
	if w.drawn == nil {
		w.drawn = map[int]placeholderImage{}
	}
	p.source.PNG = nil
	w.drawn[slot] = p
	return upload, nil
}

// cropped reports a picture with more rows than there are row marks. Only its
// visible part is uploaded.
func (p placeholderImage) cropped() bool { return p.totalRows > maxPlaceholderCells }

// window returns the first uploaded row to show and the uploaded row count.
func (p placeholderImage) window() (first, rows int) {
	if p.cropped() {
		return 0, p.rect.Rows
	}
	return p.row, p.totalRows
}

// writePlaceholders prints one row of cells. The foreground color carries the
// low 24 bits of the image id and a third mark carries the rest.
func writePlaceholders(buf *bytes.Buffer, id, row, columns int) {
	fmt.Fprintf(buf, "\x1b[38;2;%d;%d;%dm", id>>16&0xff, id>>8&0xff, id&0xff)
	for column := range columns {
		buf.WriteRune(kitty.Placeholder)
		buf.WriteRune(kitty.Diacritic(row))
		buf.WriteRune(kitty.Diacritic(column))
		if high := id >> 24 & 0xff; high > 0 {
			buf.WriteRune(kitty.Diacritic(high))
		}
	}
}

func (w *PlaceholderWriter) deleteImage(id int) string {
	return ansi.TmuxPassthrough(kittyDelete(id))
}

func (w *PlaceholderWriter) FrameRate() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.frames.rate()
}

func (w *PlaceholderWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	var b strings.Builder
	for _, p := range w.drawn {
		b.WriteString(w.deleteImage(p.id))
	}
	w.wanted, w.drawn = nil, nil
	if b.Len() == 0 {
		return nil
	}
	_, err := io.WriteString(w.out, b.String())
	return err
}

// cropPNG returns the part of a picture that a placement shows.
func cropPNG(data []byte, p ImagePlacement) ([]byte, error) {
	source, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode picture: %w", err)
	}
	area := image.Rect(p.X, p.Y, p.X+p.Width, p.Y+p.Height).Add(source.Bounds().Min).Intersect(source.Bounds())
	if area.Empty() {
		return nil, errors.New("picture crop is empty")
	}
	part := image.NewNRGBA(image.Rect(0, 0, area.Dx(), area.Dy()))
	draw.Draw(part, part.Bounds(), source, area.Min, draw.Src)
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, part); err != nil {
		return nil, fmt.Errorf("encode picture: %w", err)
	}
	return out.Bytes(), nil
}
