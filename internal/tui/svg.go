package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/lancekrogers/peep/internal/media"
	"github.com/lancekrogers/peep/internal/svg"
)

// svgPicture reports whether the preview is an SVG shown as a picture.
func (m *Model) svgPicture() bool { return m.doc == nil && svg.Is(m.preview.Path) }

// showSVGCode replaces the picture with the file's code. A broken file lands
// here too, with the reason as the notice.
func (m *Model) showSVGCode(reason string) tea.Cmd {
	path := m.preview.Path
	m.clearDocument()
	if m.previewCancel != nil {
		m.previewCancel()
	}
	m.previewID++
	m.frames, m.pending = nil, nil
	m.displayingActive = false
	m.previewError = ""
	m.notice = reason
	m.clearPicture()
	m.preview = media.Info{Path: path, Kind: media.Image}
	return m.readDocument(path)
}

// showSVGPicture goes back from the code to the picture.
func (m *Model) showSVGPicture() tea.Cmd {
	path := m.doc.Path
	m.notice = ""
	m.clearDocument()
	if e := m.selected(); (e == nil || e.Path != path) && m.active.Path == path {
		return m.showActive()
	}
	return m.previewSelection()
}
