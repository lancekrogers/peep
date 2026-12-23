// Package svg turns SVG files into PNG pictures. It prefers rsvg-convert and
// falls back to the rasterizer compiled into peep, which runs in a child copy
// of peep so cancellation and timeouts also stop it.
package svg

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	mermaid "github.com/bvolpato/mermaid-go-renderer"
)

const (
	// WorkerArgument starts peep as the built-in converter.
	WorkerArgument = "__peep_svg_png_v1"
	MaxSource      = 8 << 20
	MaxOutput      = 20 << 20
	// maxSide is the picture's longer side. Vector art is scaled up to it, so
	// small icons stay sharp in a large pane.
	maxSide       = 1600
	renderTimeout = 8 * time.Second
	converter     = "rsvg-convert"
)

// Resolve once, before an install/update can switch the public executable link.
var self = func() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}()

// Info describes an SVG without drawing it.
type Info struct {
	Width, Height int
	// Simplified reports that the available converter ignores something the
	// file uses, so its picture may be incomplete.
	Simplified bool
}

// Is reports whether path names an SVG file.
func Is(path string) bool { return strings.EqualFold(filepath.Ext(path), ".svg") }

// Probe validates an SVG and reports its size.
func Probe(ctx context.Context, path string) (Info, error) {
	data, err := read(ctx, path)
	if err != nil {
		return Info{}, err
	}
	doc, err := parse(data)
	if err != nil {
		return Info{}, err
	}
	_, missing := exec.LookPath(converter)
	return Info{
		Width: max(1, int(math.Round(doc.width))), Height: max(1, int(math.Round(doc.height))),
		Simplified: missing != nil && doc.advanced,
	}, nil
}

// Render draws an SVG as a PNG, keeping its transparency.
func Render(ctx context.Context, path string) ([]byte, error) {
	data, err := read(ctx, path)
	if err != nil {
		return nil, err
	}
	doc, err := parse(data)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, renderTimeout)
	defer cancel()
	if tool, err := exec.LookPath(converter); err == nil {
		w, h := doc.raster()
		// Standard input gives the converter no base location, so the file
		// cannot pull in other files.
		return run(ctx, data, tool, "--format=png", "--keep-aspect-ratio", fmt.Sprintf("--width=%d", w), fmt.Sprintf("--height=%d", h))
	}
	if self == "" {
		return nil, fmt.Errorf("SVG converter unavailable; reinstall peep")
	}
	return run(ctx, data, self, WorkerArgument)
}

// Preview is Render with a checkerboard behind transparent areas: neither dark
// nor light artwork disappears into the terminal's background.
func Preview(ctx context.Context, path string) ([]byte, error) {
	data, err := Render(ctx, path)
	if err != nil {
		return nil, err
	}
	picture, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode SVG picture: %w", err)
	}
	if o, ok := picture.(interface{ Opaque() bool }); ok && o.Opaque() {
		return data, nil
	}
	out := checkerboard(picture.Bounds())
	draw.Draw(out, out.Bounds(), picture, picture.Bounds().Min, draw.Over)
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, out); err != nil {
		return nil, fmt.Errorf("encode SVG picture: %w", err)
	}
	return b.Bytes(), nil
}

// Worker is the built-in converter: SVG on in, PNG on out.
func Worker(in io.Reader, out io.Writer) error {
	data, err := io.ReadAll(io.LimitReader(in, MaxSource+1))
	if err != nil {
		return fmt.Errorf("read SVG: %w", err)
	}
	if len(data) > MaxSource {
		return errTooLarge
	}
	doc, err := parse(data)
	if err != nil {
		return err
	}
	picture, err := mermaid.SVGToPNG(doc.sized(data), mermaid.WithBackgroundColor("transparent"))
	if err != nil {
		return fmt.Errorf("draw SVG: %w", err)
	}
	_, err = out.Write(picture)
	return err
}

var errTooLarge = fmt.Errorf("SVG exceeds %d MiB", MaxSource>>20)

func read(ctx context.Context, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Nonblocking, so a FIFO cannot hang the preview.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open SVG: %w", err)
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil {
		return nil, fmt.Errorf("stat SVG: %w", err)
	} else if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", filepath.Base(path))
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxSource+1))
	if err != nil {
		return nil, fmt.Errorf("read SVG: %w", err)
	}
	if len(data) > MaxSource {
		return nil, errTooLarge
	}
	return data, nil
}

type parsed struct {
	root          xml.StartElement
	start, end    int64 // the root tag's bytes
	width, height float64
	viewBox       bool
	advanced      bool
}

var entity = regexp.MustCompile(`<!ENTITY\s+([^\s%"']+)\s+(?:"([^"]*)"|'([^']*)')`)

// parse checks that the whole file is well formed and measures its root.
func parse(data []byte) (parsed, error) {
	var doc parsed
	d := xml.NewDecoder(bytes.NewReader(data))
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	d.Entity = map[string]string{}
	for {
		start := d.InputOffset()
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return doc, fmt.Errorf("invalid SVG: %w", err)
		}
		switch t := token.(type) {
		case xml.Directive:
			// Illustrator declares its namespaces as entities.
			for _, m := range entity.FindAllSubmatch(append([]byte("<!"), t...), -1) {
				d.Entity[string(m[1])] = string(m[2]) + string(m[3])
			}
		case xml.StartElement:
			if doc.end == 0 {
				if t.Name.Local != "svg" {
					return doc, fmt.Errorf("invalid SVG: the root element is <%s>", t.Name.Local)
				}
				doc.root, doc.start, doc.end = t.Copy(), start, d.InputOffset()
				if err := doc.measure(); err != nil {
					return doc, err
				}
			}
			doc.advanced = doc.advanced || advanced(t.Name.Local)
		}
	}
	if doc.end == 0 {
		return doc, fmt.Errorf("invalid SVG: no <svg> element")
	}
	return doc, nil
}

// advanced lists the elements the built-in converter ignores or only partly draws.
func advanced(element string) bool {
	switch element {
	case "filter", "mask", "pattern", "image", "textPath", "foreignObject":
		return true
	}
	return false
}

func (p *parsed) measure() error {
	var boxW, boxH float64
	for _, a := range p.root.Attr {
		if a.Name.Space != "" {
			continue
		}
		switch a.Name.Local {
		case "width":
			p.width = length(a.Value)
		case "height":
			p.height = length(a.Value)
		case "viewBox":
			parts := strings.Fields(strings.ReplaceAll(a.Value, ",", " "))
			if len(parts) == 4 {
				boxW, boxH = positive(parts[2]), positive(parts[3])
			}
		}
	}
	p.viewBox = boxW > 0 && boxH > 0
	switch {
	case p.width > 0 && p.height > 0:
	case p.viewBox && p.width > 0:
		p.height = p.width * boxH / boxW
	case p.viewBox && p.height > 0:
		p.width = p.height * boxW / boxH
	case p.viewBox:
		p.width, p.height = boxW, boxH
	default:
		// The size browsers give an SVG that declares none.
		p.width, p.height = 300, 150
	}
	if p.width > 1e6 || p.height > 1e6 {
		return fmt.Errorf("invalid SVG: unreasonable size")
	}
	return nil
}

func positive(s string) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || !(v > 0) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// length converts a CSS length to pixels; relative ones give 0.
func length(s string) float64 {
	s = strings.ToLower(strings.TrimSpace(s))
	for unit, scale := range map[string]float64{"px": 1, "pt": 96.0 / 72, "pc": 16, "mm": 96 / 25.4, "cm": 96 / 2.54, "in": 96, "em": 16} {
		if n, ok := strings.CutSuffix(s, unit); ok {
			return positive(strings.TrimSpace(n)) * scale
		}
	}
	return positive(s)
}

func (p *parsed) raster() (int, int) {
	scale := maxSide / max(p.width, p.height)
	return max(1, int(math.Round(p.width*scale))), max(1, int(math.Round(p.height*scale)))
}

// sized rewrites the root tag with the size to draw at and drops the prolog,
// which the built-in converter would read as text.
func (p *parsed) sized(data []byte) string {
	w, h := p.raster()
	var b strings.Builder
	b.WriteString("<svg")
	style := ""
	for _, a := range p.root.Attr {
		if a.Name.Space != "" || a.Name.Local == "width" || a.Name.Local == "height" || (a.Name.Local == "viewBox" && !p.viewBox) {
			continue
		}
		if a.Name.Local == "style" {
			style = a.Value + ";"
			continue
		}
		fmt.Fprintf(&b, ` %s="%s"`, a.Name.Local, html.EscapeString(a.Value))
	}
	if !p.viewBox {
		fmt.Fprintf(&b, ` viewBox="0 0 %g %g"`, p.width, p.height)
	}
	style += fmt.Sprintf("width:%dpx!important;height:%dpx!important;min-width:0!important;min-height:0!important;max-width:none!important;max-height:none!important", w, h)
	fmt.Fprintf(&b, ` width="%d" height="%d" style="%s">`, w, h, html.EscapeString(style))
	b.Write(data[p.end:])
	return b.String()
}

func checkerboard(bounds image.Rectangle) *image.RGBA {
	// Mid-tones keep both black and white artwork readable.
	light, dark := image.NewUniform(color.RGBA{152, 157, 168, 255}), image.NewUniform(color.RGBA{134, 139, 150, 255})
	const square = 80
	out := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(out, out.Bounds(), light, image.Point{}, draw.Src)
	for y := 0; y < bounds.Dy(); y += square {
		for x := y % (2 * square); x < bounds.Dx(); x += 2 * square {
			draw.Draw(out, image.Rect(x, y, x+square, y+square), dark, image.Point{}, draw.Src)
		}
	}
	return out
}

type limited struct {
	bytes.Buffer
	limit int
}

func (b *limited) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.limit {
		return 0, fmt.Errorf("SVG converter output exceeds its limit")
	}
	return b.Buffer.Write(p)
}

func run(ctx context.Context, data []byte, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	out, stderr := &limited{limit: MaxOutput}, &limited{limit: 64 << 10}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(data), out, stderr
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("draw SVG: %w", ctx.Err())
		}
		return nil, fmt.Errorf("draw SVG: %w: %.200s", err, strings.TrimSpace(stderr.String()))
	}
	if out.Len() == 0 {
		return nil, fmt.Errorf("SVG converter produced no picture")
	}
	return out.Bytes(), nil
}
