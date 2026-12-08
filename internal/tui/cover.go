package tui

import (
	"github.com/lancekrogers/peep/internal/media"
	"github.com/lancekrogers/peep/internal/render"
)

// The spectrum needs minSpectrumRows to stay readable and has no use for more than
// maxSpectrumRows. Cover art gets what is left, if that is at least minCoverRows.
const (
	minSpectrumRows = 11
	maxSpectrumRows = 18
	minCoverRows    = 6
)

// playingCover reports whether the playing track has cover art to draw.
func (m *Model) playingCover() bool {
	return m.displayingActive && m.active.Kind == media.Audio && m.active.HasVisual && m.previewError == ""
}

// coverLayout splits a w by h pane into the cover's rectangle and the spectrum's height below it,
// centred together. The rectangle is empty when there is no cover or no room for one.
func (m *Model) coverLayout(w, h int) (cover render.Placement, spectrum int) {
	spectrum = max(minSpectrumRows, min(maxSpectrumRows, h*2/5))
	// A narrow window can have no preview pane at all, which makes w negative.
	if !m.playingCover() || w < 2 || h-spectrum < minCoverRows {
		return render.Placement{}, h
	}
	cellW, cellH := m.pdfCellSize()
	if cellW < 1 || cellH < 1 {
		cellW, cellH = 1, 2
	}
	// The limits are the largest frame the cell decoder is asked for.
	area := render.Placement{Columns: min(w, 120), Rows: min(h-spectrum, 50)}
	// A file can embed several pictures, so prefer the shape of the one actually decoded.
	imgW, imgH := render.PNGSize(m.nativePNG)
	if imgW < 1 || imgH < 1 {
		imgW, imgH = m.active.Width, m.active.Height
	}
	cover = render.FitPlacement(area, imgW, imgH, cellW, cellH)
	cover.X = (w - cover.Columns) / 2
	cover.Y = (h - cover.Rows - spectrum) / 2
	return cover, spectrum
}

// audioRows draws the playing track: cover art above the spectrum.
func (m *Model) audioRows(w, h int) []string {
	cover, spectrum := m.coverLayout(w, h)
	if cover.Rows == 0 {
		return m.spectrumRows(w, h)
	}
	out := make([]string, h)
	// A graphics terminal draws the picture itself; these rows stay blank under it.
	for i := 0; i < min(cover.Rows, len(m.rows)); i++ {
		out[cover.Y+i] = center(m.rows[i], w)
	}
	copy(out[cover.Y+cover.Rows:], m.spectrumRows(w, spectrum))
	return out
}
