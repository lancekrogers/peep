package render

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/sixel"
	"golang.org/x/image/draw"
)

// Assumed when the terminal reports no cell size.
const defaultCellWidth, defaultCellHeight = 10, 20

const sixelBand = 6

// inlineEncoder turns pictures into Sixel or iTerm2 sequences.
type inlineEncoder struct {
	protocol            Protocol
	maxWidth, maxHeight int
}

// inlineImage is a picture and the cells it fills. X, Y, Width and Height crop
// the source in pixels.
type inlineImage struct {
	source                ImagePlacement
	cellWidth, cellHeight int
}

type inlineState struct {
	placedImage
	cellWidth, cellHeight int
}

func (p inlineImage) state() inlineState {
	return inlineState{p.source.state(), p.cellWidth, p.cellHeight}
}

// encode returns sequences that draw p at its place on the screen.
func (e inlineEncoder) encode(p inlineImage) ([]byte, error) {
	r := p.source.Rect
	sourceWidth, sourceHeight := PNGSize(p.source.PNG)
	if sourceWidth == 0 || r.Columns < 1 || r.Rows < 1 {
		return nil, errors.New("not a PNG picture")
	}
	crop := image.Rect(p.source.X, p.source.Y, p.source.X+p.source.Width, p.source.Y+p.source.Height)
	size := image.Pt(r.Columns*p.cellWidth, r.Rows*p.cellHeight)
	whole := crop == image.Rect(0, 0, sourceWidth, sourceHeight)
	if e.protocol == ProtocolITerm2 && whole && sourceWidth <= size.X && sourceHeight <= size.Y {
		// The terminal scales it up, so nothing needs decoding.
		return e.place(r, iterm2File(p.source.PNG, r)), nil
	}
	source, err := png.Decode(bytes.NewReader(p.source.PNG))
	if err != nil {
		return nil, fmt.Errorf("decode picture: %w", err)
	}
	crop = crop.Add(source.Bounds().Min).Intersect(source.Bounds())
	if crop.Empty() {
		return nil, errors.New("picture crop is empty")
	}
	if e.protocol == ProtocolITerm2 {
		scaled := scale(source, crop, image.Pt(min(size.X, crop.Dx()), min(size.Y, crop.Dy())))
		var out bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, scaled); err != nil {
			return nil, fmt.Errorf("encode picture: %w", err)
		}
		return e.place(r, iterm2File(out.Bytes(), r)), nil
	}
	// Sixel draws bands of six pixels. tmux paints the unused part of a last
	// band, and may give it a row of its own, so end on a whole band.
	size.Y = max(sixelBand, size.Y-size.Y%sixelBand)
	return e.sixelTiles(scale(source, crop, size), r, p.cellWidth, p.cellHeight)
}

// sixelTiles splits a picture that is larger than the terminal accepts, which
// for xterm is 1000 pixels a side unless configured otherwise.
func (e inlineEncoder) sixelTiles(picture *image.RGBA, r Placement, cellWidth, cellHeight int) ([]byte, error) {
	columns, rows := r.Columns, r.Rows
	if e.maxWidth > 0 {
		columns = max(1, min(columns, e.maxWidth/cellWidth))
	}
	if e.maxHeight > 0 {
		rows = max(1, min(rows, e.maxHeight/cellHeight))
	}
	// A tile above another one has to end on a whole band too, or it leaves a gap.
	for rows < r.Rows && rows > 1 && rows*cellHeight%sixelBand != 0 {
		rows--
	}
	var out bytes.Buffer
	for y := 0; y < r.Rows; y += rows {
		for x := 0; x < r.Columns; x += columns {
			tile := Placement{X: r.X + x, Y: r.Y + y, Columns: min(columns, r.Columns-x), Rows: min(rows, r.Rows-y)}
			pixels := image.Rect(x*cellWidth, y*cellHeight, (x+tile.Columns)*cellWidth, (y+tile.Rows)*cellHeight).Intersect(picture.Bounds())
			if pixels.Empty() {
				continue
			}
			// The encoder expects a picture whose origin is zero.
			part := image.NewRGBA(image.Rect(0, 0, pixels.Dx(), pixels.Dy()))
			draw.Draw(part, part.Bounds(), picture, pixels.Min, draw.Src)
			var data bytes.Buffer
			if err := (&sixel.Encoder{}).Encode(&data, part); err != nil {
				return nil, fmt.Errorf("encode picture: %w", err)
			}
			// 0;1: square pixels, and leave pixels we do not set alone.
			out.Write(e.place(tile, ansi.SixelGraphics(0, 1, 0, data.Bytes())))
		}
	}
	return out.Bytes(), nil
}

func (inlineEncoder) place(r Placement, sequence string) []byte {
	return fmt.Appendf(nil, "\x1b7\x1b[%d;%dH%s\x1b8", r.Y+1, r.X+1, sequence)
}

func scale(source image.Image, crop image.Rectangle, size image.Point) *image.RGBA {
	scaled := image.NewRGBA(image.Rectangle{Max: size})
	draw.ApproxBiLinear.Scale(scaled, scaled.Bounds(), source, crop, draw.Src, nil)
	return scaled
}

func iterm2File(data []byte, r Placement) string {
	return fmt.Sprintf("\x1b]1337;File=inline=1;size=%d;width=%d;height=%d;preserveAspectRatio=0;doNotMoveCursor=1:%s\x07",
		len(data), r.Columns, r.Rows, base64.StdEncoding.EncodeToString(data))
}
