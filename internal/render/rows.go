package render

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// rowMemory remembers the text Bubble Tea last painted on each row.
//
// A picture drawn into text cells is destroyed by text written over it, and
// Bubble Tea never repaints a row it believes is unchanged. Knowing what each
// write repainted tells a writer which pictures to repair, and replaying a row
// paints over a picture that is no longer wanted.
type rowMemory struct{ rows []string }

// observe reads one write and reports the rows it repainted. Bubble Tea sends a
// whole frame in one write: cursor home, then every row, separated by
// newlines. A row it skips is empty; a row it paints blank still carries an
// erase sequence.
func (m *rowMemory) observe(p []byte) []int {
	if bytes.Contains(p, []byte(ansi.EraseEntireScreen)) {
		painted := allRows(len(m.rows))
		clear(m.rows)
		return painted
	}
	frame, ok := bytes.CutPrefix(p, []byte(ansi.CursorHomePosition))
	if !ok || len(frame) == 0 {
		return nil
	}
	var painted []int
	lines := bytes.Split(frame, []byte("\n"))
	m.rows = m.rows[:min(len(m.rows), len(lines))]
	m.rows = append(m.rows, make([]string, len(lines)-len(m.rows))...)
	for y, line := range lines {
		text := strings.Trim(string(line), "\r")
		if y == len(lines)-1 {
			// A frame shorter than the last one erases the rest of the screen,
			// and every frame ends by parking the cursor on its last row.
			text = strings.TrimSuffix(text, ansi.CursorPosition(0, len(lines)))
			text = strings.TrimSuffix(text, ansi.EraseScreenBelow)
		}
		if text != "" {
			m.rows[y] = text
			painted = append(painted, y)
		}
	}
	return painted
}

func allRows(n int) []int {
	rows := make([]int, n)
	for y := range rows {
		rows[y] = y
	}
	return rows
}

// replay paints the remembered text of count rows starting at y.
func (m *rowMemory) replay(buf *bytes.Buffer, y, count int) []int {
	var painted []int
	for row := max(0, y); row < min(y+count, len(m.rows)); row++ {
		fmt.Fprintf(buf, "\x1b[%d;1H\x1b[0m%s\x1b[0m", row+1, m.rows[row])
		if m.rows[row] == "" {
			buf.WriteString(ansi.EraseEntireLine)
		}
		painted = append(painted, row)
	}
	return painted
}

// styleAt returns the style sequences in effect at a cell, so a picture's
// empty margin keeps the pane's own background.
func (m *rowMemory) styleAt(x, y int) string {
	if y < 0 || y >= len(m.rows) {
		return ""
	}
	var style strings.Builder
	var state byte
	column := 0
	for text := m.rows[y]; len(text) > 0 && column <= x; {
		sequence, width, n, next := ansi.DecodeSequence(text, state, nil)
		if width == 0 && strings.HasPrefix(sequence, "\x1b[") && strings.HasSuffix(sequence, "m") {
			style.WriteString(sequence)
		}
		column += width
		state, text = next, text[n:]
	}
	return style.String()
}
