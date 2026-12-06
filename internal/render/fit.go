package render

import (
	"encoding/binary"
	"math"
)

// PNGSize reads a PNG's pixel size from its header without decoding it. It returns 0, 0
// when data is not a PNG.
func PNGSize(data []byte) (width, height int) {
	if len(data) < 24 || string(data[1:4]) != "PNG" || string(data[12:16]) != "IHDR" {
		return 0, 0
	}
	return int(binary.BigEndian.Uint32(data[16:20])), int(binary.BigEndian.Uint32(data[20:24]))
}

// FitPlacement returns the largest placement inside area that keeps an imgW × imgH picture's
// aspect ratio, centred in the area. The terminal stretches an image to fill the cells it is
// given, so a placement that does not match the picture's shape distorts it.
//
// cellW and cellH are the pixel size of one terminal cell. If either that or the image size is
// unknown, the area is returned unchanged. The result is whole cells, so the shape can differ
// from the picture's by up to half a cell on each side.
func FitPlacement(area Placement, imgW, imgH, cellW, cellH int) Placement {
	if area.Columns < 1 || area.Rows < 1 || imgW < 1 || imgH < 1 || cellW < 1 || cellH < 1 {
		return area
	}
	areaW, areaH := float64(area.Columns*cellW), float64(area.Rows*cellH)
	scale := math.Min(areaW/float64(imgW), areaH/float64(imgH))
	columns := int(math.Round(float64(imgW) * scale / float64(cellW)))
	rows := int(math.Round(float64(imgH) * scale / float64(cellH)))
	columns = max(1, min(area.Columns, columns))
	rows = max(1, min(area.Rows, rows))
	return Placement{
		X:       area.X + (area.Columns-columns)/2,
		Y:       area.Y + (area.Rows-rows)/2,
		Columns: columns,
		Rows:    rows,
	}
}
