package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/lancekrogers/peep/internal/desktop"
)

type documentPoint struct{ row, column int }

// documentSelection holds inclusive cells of the composed document.
type documentSelection struct {
	preview          int
	anchor, head     documentPoint
	dragging, active bool
}

func (m *Model) documentSelected() bool {
	return m.doc != nil && m.docSelect.active && m.docSelect.preview == m.previewID
}

// documentSelectMouse handles left-button text selection; false leaves the event to other controls.
func (m *Model) documentSelectMouse(msg tea.MouseMsg) (tea.Cmd, bool) {
	x, y, columns, rows := m.pictureArea()
	if msg.Action == tea.MouseActionPress {
		if msg.Button != tea.MouseButtonLeft {
			return nil, false
		}
		m.docSelect = documentSelection{}
		if m.doc == nil || m.pdfPicture() || msg.X < x || msg.X >= x+columns || msg.Y < y || msg.Y >= y+rows {
			return nil, false
		}
		at := documentPoint{m.docOffset + msg.Y - y, msg.X - x}
		m.docSelect = documentSelection{preview: m.previewID, anchor: at, head: at, dragging: true}
		return nil, true
	}
	if !m.docSelect.dragging {
		return nil, false
	}
	if m.doc == nil || m.docSelect.preview != m.previewID {
		m.docSelect = documentSelection{}
		return nil, true
	}
	if msg.Action == tea.MouseActionRelease {
		m.docSelect.dragging = false
		if !m.docSelect.active {
			return nil, true
		}
		return m.copySelection(), true
	}
	if msg.Y < y {
		m.scrollDocument(-1)
	} else if msg.Y >= y+rows {
		m.scrollDocument(1)
	}
	head := documentPoint{m.docOffset + max(0, min(rows-1, msg.Y-y)), max(0, min(columns-1, msg.X-x))}
	if head != m.docSelect.anchor {
		m.docSelect.active = true
	}
	m.docSelect.head = head
	return m.requestDocumentImages(), true
}

// selectedColumns reports the selected cells [from, to) of a row.
func (m *Model) selectedColumns(row int) (from, to int, ok bool) {
	if !m.documentSelected() {
		return 0, 0, false
	}
	start, end := m.docSelect.anchor, m.docSelect.head
	if end.row < start.row || end.row == start.row && end.column < start.column {
		start, end = end, start
	}
	if row < start.row || row > end.row {
		return 0, 0, false
	}
	to = 1 << 30
	if row == start.row {
		from = start.column
	}
	if row == end.row {
		to = end.column + 1
	}
	return from, to, true
}

// cellBytes converts cells [from, to) to byte offsets, keeping wide characters whole.
func cellBytes(plain string, from, to int) (start, end int) {
	start = len(plain)
	column, at := 0, 0
	for at < len(plain) && column < to {
		_, width, n, _ := ansi.DecodeSequence(plain[at:], 0, nil)
		if start == len(plain) && column+width > from {
			start = at
		}
		column += width
		at += n
	}
	return min(start, at), at
}

func (m *Model) highlightSelection(text string, row int) string {
	from, to, ok := m.selectedColumns(row)
	if !ok {
		return text
	}
	start, end := cellBytes(strings.TrimRight(ansi.Strip(text), " "), from, to)
	if start == end {
		return text
	}
	return highlightDocumentMatches(text, row, []documentMatch{{row, start, row, end}}, 0)
}

func (m *Model) selectedText() string {
	lines, slots := m.documentComposition()
	pictures := map[int]bool{}
	for _, slot := range slots {
		for row := slot.start; row < slot.start+slot.rows; row++ {
			pictures[row] = true
		}
	}
	var out strings.Builder
	previous := -1
	for row, line := range lines {
		from, to, ok := m.selectedColumns(row)
		if !ok || pictures[row] {
			continue
		}
		// Outside rendered Markdown, rows sharing a source line are soft wraps.
		wrapped := previous >= 0 && (m.docSource || m.doc.Kind != "MD") && lines[previous].SourceLine == line.SourceLine
		if previous >= 0 && !wrapped {
			out.WriteByte('\n')
		}
		plain := ansi.Strip(line.Text)
		if m.doc.Kind == "MD" && !m.docSource {
			plain = strings.TrimRight(plain, " ")
		}
		start, end := cellBytes(plain, from, to)
		out.WriteString(plain[start:end])
		previous = row
	}
	return out.String()
}

func (m *Model) copySelection() tea.Cmd {
	text := m.selectedText()
	if strings.TrimSpace(text) == "" {
		m.docSelect = documentSelection{}
		return nil
	}
	if m.copying {
		m.notice = "Clipboard operation in progress"
		return nil
	}
	m.copying = true
	ctx, path := m.ctx, m.doc.Path
	action := fmt.Sprintf("selection (%d characters)", len([]rune(text)))
	return func() tea.Msg { return sharingMsg{action, path, desktop.CopyText(ctx, text)} }
}
