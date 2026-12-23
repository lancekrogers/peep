package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/lancekrogers/peep/internal/document"
)

func selectModel(kind string, lines ...document.Line) *Model {
	m := imageModel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Commands must never reach the real clipboard.
	m.ctx = ctx
	m.width, m.height, m.focus = 90, 18, true
	m.doc = &document.Document{Path: "note.md", Kind: kind}
	m.docLayout.Lines = lines
	return m
}

func drag(m *Model, action tea.MouseAction, column, row int) tea.Cmd {
	x, y, _, _ := m.pictureArea()
	return m.mouse(tea.MouseMsg{X: x + column, Y: y + row, Button: tea.MouseButtonLeft, Action: action})
}

func TestDragSelectsDocumentText(t *testing.T) {
	m := selectModel("MD", document.Line{Text: color("Title", accent) + "     "}, document.Line{}, document.Line{Text: "a 界 café  end   ", SourceLine: 2})
	drag(m, tea.MouseActionPress, 2, 0)
	drag(m, tea.MouseActionMotion, 3, 2) // second cell of the wide rune
	if got := m.selectedText(); got != "tle\n\na 界" {
		t.Fatalf("%q", got)
	}
	rows := m.documentRows(86, m.layout().body)
	if !strings.Contains(rows[2], "\x1b[48;2;"+accent+"m") || ansi.Strip(rows[2]) != "a 界 café  end   " {
		t.Fatalf("bad highlight %q", rows[2])
	}
	if cmd := drag(m, tea.MouseActionRelease, 3, 2); cmd == nil || !m.copying {
		t.Fatal("release did not copy")
	}
	m.copying = false

	// Backward drags select the same text.
	drag(m, tea.MouseActionPress, 3, 2)
	drag(m, tea.MouseActionMotion, 2, 0)
	if got := m.selectedText(); got != "tle\n\na 界" {
		t.Fatalf("backward %q", got)
	}
	drag(m, tea.MouseActionRelease, 2, 0)
	m.key(tea.KeyMsg{Type: tea.KeyEsc})
	if m.documentSelected() || !m.focus {
		t.Fatal("Esc should clear the selection and keep reading")
	}
}

func TestClickDoesNotCopy(t *testing.T) {
	m := selectModel("MD", document.Line{Text: "text"})
	drag(m, tea.MouseActionPress, 1, 0)
	if cmd := drag(m, tea.MouseActionRelease, 1, 0); cmd != nil || m.copying || m.documentSelected() {
		t.Fatal("plain click copied text")
	}
	drag(m, tea.MouseActionPress, 0, 4)
	drag(m, tea.MouseActionMotion, 9, 5)
	if cmd := drag(m, tea.MouseActionRelease, 9, 5); cmd != nil || m.copying {
		t.Fatal("blank selection replaced the clipboard")
	}
}

func TestSourceSelectionJoinsSoftWraps(t *testing.T) {
	m := selectModel("MD", document.Line{Text: "one ", SourceLine: 0}, document.Line{Text: "two", SourceLine: 0}, document.Line{Text: "next", SourceLine: 1})
	m.docSource = true
	drag(m, tea.MouseActionPress, 0, 0)
	drag(m, tea.MouseActionMotion, 80, 2)
	if got := m.selectedText(); got != "one two\nnext" {
		t.Fatalf("%q", got)
	}
}

func TestDragPastEdgeScrollsAndReflowDropsSelection(t *testing.T) {
	var lines []document.Line
	for i := range 60 {
		lines = append(lines, document.Line{Text: "row", SourceLine: i})
	}
	m := selectModel("TEXT", lines...)
	body := m.layout().body
	drag(m, tea.MouseActionPress, 0, 0)
	for range 3 {
		drag(m, tea.MouseActionMotion, 2, body)
	}
	if m.docOffset != 3 || strings.Count(m.selectedText(), "row") != body+3 {
		t.Fatalf("offset %d, selected %q", m.docOffset, m.selectedText())
	}
	m.previewID++
	if m.documentSelected() {
		t.Fatal("selection survived a new layout")
	}
	if drag(m, tea.MouseActionRelease, 2, 1) != nil || m.copying {
		t.Fatal("stale selection copied")
	}
}

func TestSelectionSkipsPictureCells(t *testing.T) {
	m := selectModel("MD", document.Line{Text: "before"}, document.Line{Text: "after", SourceLine: 1})
	m.docLayout.Assets = []document.Asset{{Kind: "image", Line: 1}}
	m.docImages = map[int]*documentImage{0: {width: m.documentWidth(), image: document.Image{PNG: []byte("x"), Width: 80, Height: 40, Cells: []string{"▀▀▀▀", "▀▀▀▀"}}}}
	lines, slots := m.documentComposition()
	if len(slots) != 1 || !strings.Contains(lines[1].Text, "▀") {
		t.Fatal("fixture has no cell picture")
	}
	m.docSelect = documentSelection{preview: m.previewID, head: documentPoint{len(lines) - 1, 40}, active: true}
	if got := m.selectedText(); got != "before\nafter" {
		t.Fatalf("%q", got)
	}
}
