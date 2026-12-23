package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lancekrogers/peep/internal/browser"
	"github.com/lancekrogers/peep/internal/media"
	"github.com/lancekrogers/peep/internal/render"
)

func svgModel(t *testing.T) *Model {
	t.Helper()
	path := filepath.Join(t.TempDir(), "logo.svg")
	if err := os.WriteFile(path, []byte("<svg viewBox=\"0 0 4 2\">\n<g/>\n</svg>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Left open: the writer may still flush from its timer.
	return &Model{ctx: context.Background(), width: 100, height: 30, state: "Empty", speed: 1, index: -1, last: time.Now(),
		history: map[string]string{}, dir: filepath.Dir(path), graphics: render.NewKittyWriter(null),
		entries:   []browser.Entry{{Path: path, Name: "logo.svg", Kind: media.Image}},
		preview:   media.Info{Path: path, Kind: media.Image, HasVisual: true, Width: 4, Height: 2},
		nativePNG: []byte{1}}
}

func TestSVGCodeToggle(t *testing.T) {
	m := svgModel(t)
	m.focus, m.fullWindow = true, true
	cmd := m.key(pressR)
	if cmd == nil || m.fullWindow || m.nativePNG != nil {
		t.Fatal("R in full window did not open the code")
	}
	m.Update(cmd())
	if m.doc == nil || m.doc.Kind != "SVG" || m.docSource || !strings.Contains(plainText(m), "viewBox") {
		t.Fatalf("code not shown: %+v", m.doc)
	}
	if m.svgPicture() || !strings.HasPrefix(m.documentTitle(), "SVG code") {
		t.Fatal("still a picture")
	}
	m.key(pressR)
	if m.doc != nil || !m.previewLoading || !m.svgPicture() || !m.focus {
		t.Fatal("R did not return to the picture")
	}
}

func TestBrokenSVGShowsCode(t *testing.T) {
	m := svgModel(t)
	failure := errors.New("invalid SVG: oops")
	for name, msg := range map[string]any{
		"probe": previewMsg{id: 7, err: failure}, "native": nativeMsg{id: 7, err: failure},
		"cells": frameMsg{id: 7, frame: media.Frame{Err: failure}, ok: true},
	} {
		m = svgModel(t)
		m.previewID = 7
		_, cmd := m.Update(msg)
		if cmd == nil {
			t.Fatalf("%s: no fallback", name)
		}
		m.Update(cmd())
		if m.doc == nil || m.notice != failure.Error() || m.previewError != "" {
			t.Fatalf("%s: doc %v notice %q", name, m.doc, m.notice)
		}
	}
	// While a queue plays, a failure stays an error instead of taking over the pane.
	m = svgModel(t)
	m.previewID, m.displayingActive = 7, true
	if m.Update(nativeMsg{id: 7, err: failure}); m.previewError == "" {
		t.Fatal("playing error hidden")
	}
}

func TestSimplifiedSVGIsLabelled(t *testing.T) {
	m := svgModel(t)
	m.preview.Simplified = true
	if view := strings.Join(plain(m.View()), "\n"); !strings.Contains(view, "simplified") || !strings.Contains(view, "peep setup") {
		t.Fatal(view)
	}
}

var pressR = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("R")}

func plainText(m *Model) string { return strings.Join(plain(m.View()), "\n") }
