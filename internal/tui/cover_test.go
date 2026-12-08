package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/lancekrogers/peep/internal/media"
)

func coverModel() *Model {
	m := imageModel()
	m.active = media.Info{Path: "song.mp3", Kind: media.Audio, HasVisual: true, Width: 600, Height: 600}
	m.preview = m.active
	m.displayingActive = true
	return m
}

func TestCoverSitsAboveSpectrum(t *testing.T) {
	m := coverModel()
	const w, h = 60, 30
	cover, spectrum := m.coverLayout(w, h)
	if cover.Rows < minCoverRows || cover.Columns != cover.Rows*2 || cover.Y+cover.Rows+spectrum > h {
		t.Fatalf("cover %+v, spectrum %d", cover, spectrum)
	}
	for i := 0; i < cover.Rows; i++ {
		m.rows = append(m.rows, strings.Repeat("▀", cover.Columns))
	}
	rows := m.previewRows(w, h)
	last, bars := -1, -1
	for i, row := range rows {
		if ansi.StringWidth(row) > w {
			t.Fatalf("row %d is too wide", i)
		}
		if strings.Contains(row, "▀") {
			last = i
		}
		if bars < 0 && strings.Contains(row, "░") {
			bars = i
		}
	}
	if last < 0 || bars <= last {
		t.Fatalf("cover ends at %d, bars start at %d", last, bars)
	}
	if !strings.Contains(strings.Join(rows, "\n"), "AUDIO SPECTRUM") {
		t.Fatal("spectrum label is missing")
	}
}

func TestSpectrumKeepsThePaneWithoutACover(t *testing.T) {
	for name, change := range map[string]func(*Model) int{
		"short pane":    func(*Model) int { return minSpectrumRows + minCoverRows - 1 },
		"no art":        func(m *Model) int { m.active.HasVisual = false; return 30 },
		"decode failed": func(m *Model) int { m.previewError = "bad art"; return 30 },
	} {
		m := coverModel()
		h := change(m)
		if cover, _ := m.coverLayout(-2, 30); cover.Rows != 0 {
			t.Errorf("no preview pane: cover %+v", cover)
		}
		if cover, spectrum := m.coverLayout(60, h); cover.Rows != 0 || spectrum != h {
			t.Errorf("%s: cover %+v, spectrum %d", name, cover, spectrum)
		}
	}
}

func TestPlayingDecodesTheCover(t *testing.T) {
	m := coverModel()
	m.displayingActive = false
	m.rows = []string{"another file"}
	if cmd := m.showActive(); cmd == nil || m.rows != nil {
		t.Fatalf("cmd %v, rows %q", cmd != nil, m.rows)
	}
	m.rows = []string{"this cover"}
	if m.showActive(); len(m.rows) != 1 {
		t.Fatal("the cover blanked while being decoded again")
	}
	m.previewCancel()
}
