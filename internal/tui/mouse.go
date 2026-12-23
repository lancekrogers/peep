package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	if m.filePrompt != nil || m.editing {
		return nil
	}
	if m.help {
		if msg.Button == tea.MouseButtonWheelDown {
			m.scrollHelp(3)
		}
		if msg.Button == tea.MouseButtonWheelUp {
			m.scrollHelp(-3)
		}
		return nil
	}
	if m.fullWindowActive() {
		// Nothing is selectable here, so the wheel does nothing and only a left click acts.
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			return m.fullWindowClick(msg.X, msg.Y)
		}
		return nil
	}
	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
		step := 1
		if msg.Button == tea.MouseButtonWheelUp {
			step = -1
		}
		l := m.layout()
		x := 1
		if l.files > 0 {
			x += l.files + 1
		}
		inBody := msg.Y >= 3 && msg.Y < 3+l.body
		overPreview := inBody && l.preview > 0 && msg.X >= x && msg.X < x+l.preview
		if m.doc != nil && overPreview {
			if m.pdf != nil {
				return m.pdfNavigate("", 0, 3*step, false)
			}
			m.scrollDocument(3 * step)
			return m.requestDocumentImages()
		}
		// Over the list, or over a picture, the wheel steps through files like j and k.
		overList := inBody && l.files > 0 && msg.X >= 1 && msg.X < 1+l.files
		if !overList && (m.doc != nil || !overPreview) {
			return nil
		}
		if m.showQueue {
			m.queueCursor = max(0, min(len(m.queue)-1, m.queueCursor+step))
			return nil
		}
		next := max(0, min(len(m.entries)-1, m.cursor+step))
		if next == m.cursor {
			return nil
		}
		m.cursor = next
		m.timeline = false
		return m.previewSelection()
	}
	if cmd, handled := m.documentSelectMouse(msg); handled {
		return cmd
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft || m.help {
		return nil
	}
	x, y := msg.X, msg.Y
	if y == 1 && x < 22 {
		return m.parent()
	}
	if m.transportVisible() && y == m.height-5 {
		m.timeline = true
		if m.duration > 0 {
			return m.seek(float64(max(0, min(m.width-4, x-2))) / float64(max(1, m.width-4)) * m.duration)
		}
		return nil
	}
	if m.transportVisible() && y == m.height-4 {
		at := 1
		for _, b := range m.buttons() {
			width := ansi.StringWidth(b.label) + 2
			if x >= at && x < at+width {
				return m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(b.key)})
			}
			at += width + 2
		}
		return nil
	}
	if cmd, handled := m.pictureClick(x, y); handled {
		return cmd
	}
	l := m.layout()
	row := y - 3
	if row < 0 || row >= l.body {
		return nil
	}
	if l.files > 0 && x >= 1 && x < 1+l.files {
		m.timeline = false
		m.cursor = min(len(m.entries)-1, max(0, m.cursor-l.body+1)+row)
		return m.previewSelection()
	}
	queueX := 1
	if l.files > 0 {
		queueX += l.files + 1
	}
	if l.preview > 0 {
		queueX += l.preview + 1
	}
	if l.queue > 0 && x >= queueX {
		m.timeline = false
		m.queueCursor = min(len(m.queue)-1, max(0, m.queueCursor-l.body+1)+row)
	}
	return nil
}
