package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/lancekrogers/peep/internal/media"
	"github.com/lancekrogers/peep/internal/render"
)

// Full window mode gives the picture the whole terminal window except a two-row control bar:
// a progress bar above a row of clickable buttons.
const fullWindowBarRows = 2

// fullWindowActive reports whether the window is showing full window mode. The mode only exists on
// top of focus mode for a picture, and gives way to anything that draws over it.
func (m *Model) fullWindowActive() bool {
	return m.fullWindow && m.focus && m.doc == nil && !m.help && m.filePrompt == nil && !m.editing &&
		!m.timeline && !m.showQueue && !m.filtering && !m.sortMenu && m.width >= 35 && m.height >= 12
}

// pictureArea is the picture's rectangle in terminal cells. Graphics placement, the cell renderer and the
// decoder's pixel box all take it from here.
func (m *Model) pictureArea() (x, y, columns, rows int) {
	if m.fullWindowActive() {
		return 0, 0, m.width, max(1, m.height-fullWindowBarRows)
	}
	l := m.layout()
	x = 2
	if l.files > 0 {
		x += l.files + 1
	}
	return x, 3, l.preview - 2, l.body
}

// hasPicture reports whether there is something to show full window.
func (m *Model) hasPicture() bool {
	return m.doc == nil && m.preview.HasVisual && m.preview.Kind != media.Audio
}

// fullWindowTransport reports whether the bar shows playback controls. A still image has none.
func (m *Model) fullWindowTransport() bool {
	return m.displayingActive && m.active.Path != "" && (m.active.Kind == media.Video || m.active.Kind == media.GIF)
}

// toggleFullWindow enters or leaves full window mode.
func (m *Model) toggleFullWindow() tea.Cmd {
	if m.fullWindow && m.focus {
		m.fullWindow = false
		return m.resizeFrame()
	}
	if !m.hasPicture() {
		m.notice = "Full window needs a video or image: select one first"
		return nil
	}
	m.timeline, m.showQueue, m.filtering = false, false, false
	m.browserOnly = false
	m.focus, m.fullWindow = true, true
	return m.resizeFrame()
}

// barTarget is one clickable button on the control bar. key is what pressing it does.
type barTarget struct {
	label  string
	key    string
	x0, x1 int // columns x0 <= x < x1
}

// fullWindowTargets lays out the buttons. The renderer and the mouse both use it, so they cannot disagree.
func (m *Model) fullWindowTargets() []barTarget {
	type spec struct{ label, key string }
	var specs []spec
	if m.fullWindowTransport() {
		play := "▶ Play"
		if m.state == "Playing" {
			play = "Ⅱ Pause"
		}
		specs = append(specs, spec{"◀◀ -" + m.seekLabel(), "["}, spec{play, " "}, spec{"+" + m.seekLabel() + " ▶▶", "]"})
	}
	specs = append(specs, spec{"⤢ Exit full window", "w"})
	targets := make([]barTarget, 0, len(specs))
	at := 1
	for _, s := range specs {
		width := ansi.StringWidth(s.label) + 2
		targets = append(targets, barTarget{s.label, s.key, at, at + width})
		at += width + 2
	}
	return targets
}

func (m *Model) fullWindowProgressRow() int { return m.height - fullWindowBarRows }

// fullWindowSeekAt converts a click on the progress bar into a position in seconds.
func (m *Model) fullWindowSeekAt(x int) float64 {
	n := max(1, m.width-2)
	return float64(max(0, min(n, x-1))) / float64(n) * m.duration
}

func (m *Model) fullWindowView() string {
	w, h := m.width, m.height
	body := max(1, h-fullWindowBarRows)
	lines := make([]string, 0, h)
	var rows []string
	if m.graphics == nil || (m.displayingActive && m.active.Kind == media.Audio) {
		rows = m.previewRows(w, body)
	}
	for i := 0; i < body; i++ {
		row := ""
		if i < len(rows) {
			row = rows[i]
		}
		lines = append(lines, fill(row, w, bg))
	}

	n := max(1, w-2)
	done := 0
	if m.duration > 0 && m.fullWindowTransport() {
		done = min(n, max(0, int(float64(n)*m.position/m.duration)))
	}
	lines = append(lines, fill(" "+color(strings.Repeat("━", done), accent)+color(strings.Repeat("─", n-done), border), w, bg))

	row := " "
	for i, t := range m.fullWindowTargets() {
		if i > 0 {
			row += "  "
		}
		row += fill(" "+t.label+" ", ansi.StringWidth(t.label)+2, selectedBG)
	}
	name := "image"
	if m.active.Path != "" {
		name = render.Safe(filepath.Base(m.active.Path))
	} else if m.preview.Path != "" {
		name = render.Safe(filepath.Base(m.preview.Path))
	}
	info := ""
	if m.fullWindowTransport() {
		total := "--:--"
		if m.duration > 0 {
			total = stamp(m.duration)
		}
		info = color(fmt.Sprintf("[%s] %s / %s", m.state, stamp(m.position), total), accent)
	}
	switch {
	case m.notice != "":
		info += color("  · "+render.Safe(m.notice), muted)
	case m.fullWindowTransport():
		info += color("  · "+name+"  · click the picture to play or pause", muted)
	default:
		if m.preview.Simplified {
			name += " · simplified preview"
		}
		info += color("  · "+name, muted)
	}
	lines = append(lines, fill(row+"  "+info, w, bg))
	return strings.Join(lines, "\n")
}

// fullWindowKey handles a key while full window mode is showing. It returns handled=false when the key
// should carry on through the normal key handling.
func (m *Model) fullWindowKey(key string) (cmd tea.Cmd, handled bool) {
	press := func(r string) tea.Cmd { return m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(r)}) }
	switch key {
	case "w", "esc":
		m.fullWindow = false
		return m.resizeFrame(), true
	case "f", "Q", "t", "tab", "shift+tab", "B", "S", "/", "ctrl+f":
		// These change what is on screen: leave full window mode first, then act as usual.
		m.fullWindow = false
		return nil, false
	case "R":
		if m.svgPicture() {
			m.fullWindow = false
		}
		return nil, false
	case "left":
		return press("["), true
	case "right":
		return press("]"), true
	case "shift+left":
		return press("{"), true
	case "shift+right":
		return press("}"), true
	case " ", "p", "s", "n", "b", "[", "]", "{", "}", ",", "0", "r", "z", "x", "c", "-", "=", "m", "F", "?":
		return nil, false
	}
	return nil, true
}

// pictureClick plays or pauses a playing video when its picture is clicked.
func (m *Model) pictureClick(x, y int) (tea.Cmd, bool) {
	if !m.focus || m.doc != nil || !m.clockedVideo() {
		return nil, false
	}
	ax, ay, columns, rows := m.pictureArea()
	if x < ax || x >= ax+columns || y < ay || y >= ay+rows {
		return nil, false
	}
	return m.toggle(), true
}

// fullWindowClick handles a left click while full window mode is showing.
func (m *Model) fullWindowClick(x, y int) tea.Cmd {
	if y == m.fullWindowProgressRow() {
		if m.fullWindowTransport() && m.duration > 0 {
			return m.seek(m.fullWindowSeekAt(x))
		}
		return nil
	}
	if y == m.height-1 {
		for _, t := range m.fullWindowTargets() {
			if x >= t.x0 && x < t.x1 {
				if t.key == "w" {
					m.fullWindow = false
					return m.resizeFrame()
				}
				return m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(t.key)})
			}
		}
		return nil
	}
	cmd, _ := m.pictureClick(x, y)
	return cmd
}
