package tui

import (
	"testing"

	"github.com/lancekrogers/peep/internal/media"
	"github.com/lancekrogers/peep/internal/render"
)

func boxModel(width, height, cellW, cellH int) *Model {
	m := imageModel()
	m.width, m.height = width, height
	m.graphics = &render.KittyWriter{}
	m.cellPixels = func() (int, int) { return cellW, cellH }
	return m
}

func TestVideoBoxFollowsThePane(t *testing.T) {
	m := boxModel(80, 24, 8, 16)
	m.focus = true
	columns, rows := previewCells(m.layout())
	w, h := m.videoBox()
	wantW, wantH := media.VideoBox(columns*8, rows*16)
	if w != wantW || h != wantH {
		t.Fatalf("box %dx%d, want %dx%d for a %dx%d cell pane", w, h, wantW, wantH, columns, rows)
	}
	if w >= media.VideoCapWidth || h >= media.VideoCapHeight {
		t.Fatalf("a small pane should give a box under the cap, got %dx%d", w, h)
	}
}

func TestVideoBoxIsCappedOnALargePane(t *testing.T) {
	m := boxModel(400, 120, 12, 24)
	m.focus = true
	w, h := m.videoBox()
	if w != media.VideoCapWidth || h != media.VideoCapHeight {
		t.Fatalf("large pane gave %dx%d, want the %dx%d cap", w, h, media.VideoCapWidth, media.VideoCapHeight)
	}
}

func TestVideoBoxWithoutCellSizeUsesTheCap(t *testing.T) {
	for _, c := range []struct{ w, h int }{{0, 0}, {10, 0}, {0, 20}} {
		m := boxModel(200, 60, c.w, c.h)
		w, h := m.videoBox()
		if w != media.VideoCapWidth || h != media.VideoCapHeight {
			t.Fatalf("cell size %dx%d gave %dx%d, want the cap", c.w, c.h, w, h)
		}
	}
}

func TestVideoBoxBeforeTheFirstResizeUsesTheCap(t *testing.T) {
	m := boxModel(0, 0, 10, 20)
	w, h := m.videoBox()
	if w != media.VideoCapWidth || h != media.VideoCapHeight {
		t.Fatalf("no window size gave %dx%d, want the cap", w, h)
	}
}
