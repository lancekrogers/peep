package tui

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/lancekrogers/peep/internal/browser"
	"github.com/lancekrogers/peep/internal/media"
	"github.com/lancekrogers/peep/internal/player"
	"github.com/lancekrogers/peep/internal/render"
)

// fullWindowModel is a playing video, shown in focus mode on a graphics terminal with 10 × 20 px cells.
func fullWindowModel(t *testing.T) *Model {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	m := imageModel()
	m.ctx = ctx
	m.width, m.height = 100, 30
	m.active = media.Info{Path: "/v/clip.mp4", Kind: media.Video, HasVisual: true, Duration: 100}
	m.preview = m.active
	m.entries = []browser.Entry{{Path: "/v/clip.mp4", Name: "clip.mp4", Kind: media.Video}, {Path: "/v/b.mp4", Name: "b.mp4", Kind: media.Video}}
	m.displayingActive = true
	m.duration, m.position = 100, 10
	m.graphics = &render.KittyWriter{}
	m.cellPixels = func() (int, int) { return 10, 20 }
	m.focus = true
	return m
}

func runeKey(m *Model, s string) tea.Cmd {
	return m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

func click(m *Model, x, y int) tea.Cmd {
	return m.mouse(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
}

func TestPictureArea(t *testing.T) {
	m := fullWindowModel(t)
	l := m.layout()
	if x, y, c, r := m.pictureArea(); x != 2 || y != 3 || c != l.preview-2 || r != l.body {
		t.Fatalf("focus mode area %d,%d %dx%d, want the preview pane", x, y, c, r)
	}
	m.fullWindow = true
	if x, y, c, r := m.pictureArea(); x != 0 || y != 0 || c != 100 || r != 30-fullWindowBarRows {
		t.Fatalf("full window area %d,%d %dx%d, want the whole window minus the bar", x, y, c, r)
	}
}

func TestFullWindowOnlyOnTopOfFocus(t *testing.T) {
	m := fullWindowModel(t)
	m.fullWindow = true
	if !m.fullWindowActive() {
		t.Fatal("not active")
	}
	for name, off := range map[string]func(){
		"focus off":    func() { m.focus = false },
		"help":         func() { m.help = true },
		"queue":        func() { m.showQueue = true },
		"timeline":     func() { m.timeline = true },
		"file prompt":  func() { m.filePrompt = &filePrompt{} },
		"small window": func() { m.width = 30 },
	} {
		m = fullWindowModel(t)
		m.fullWindow = true
		off()
		if m.fullWindowActive() {
			t.Errorf("%s: still active", name)
		}
	}
	m = fullWindowModel(t)
	m.fullWindow, m.focus = true, false
	runeKey(m, "f")
	if !m.focus || m.fullWindowActive() {
		t.Fatal("turning focus back on must not jump into full window mode")
	}
}

func TestFullWindowKeys(t *testing.T) {
	m := fullWindowModel(t)
	runeKey(m, "w")
	if !m.fullWindow || !m.focus {
		t.Fatalf("w did not enter full window mode: fullWindow=%v focus=%v", m.fullWindow, m.focus)
	}
	runeKey(m, "w")
	if m.fullWindow || !m.focus {
		t.Fatalf("w did not leave full window mode, back to focus: fullWindow=%v focus=%v", m.fullWindow, m.focus)
	}
	runeKey(m, "w")
	m.key(tea.KeyMsg{Type: tea.KeyEsc})
	if m.fullWindow || !m.focus {
		t.Fatal("Esc should leave full window mode and keep focus")
	}

	runeKey(m, "w")
	cursor := m.cursor
	runeKey(m, "j")
	m.key(tea.KeyMsg{Type: tea.KeyEnter})
	if m.cursor != cursor || !m.fullWindow {
		t.Fatalf("navigation keys must be ignored in full window mode (cursor %d, fullWindow %v)", m.cursor, m.fullWindow)
	}
	state := m.state
	runeKey(m, " ")
	if m.state == state {
		t.Fatal("Space did not play or pause")
	}
	runeKey(m, "f")
	if m.fullWindow || m.focus {
		t.Fatalf("f should leave full window mode and then toggle focus off: fullWindow=%v focus=%v", m.fullWindow, m.focus)
	}
}

func TestFullWindowNeedsAPicture(t *testing.T) {
	m := fullWindowModel(t)
	m.preview = media.Info{Path: "/v/song.mp3", Kind: media.Audio}
	m.active = m.preview
	runeKey(m, "w")
	if m.fullWindow || m.notice == "" {
		t.Fatalf("audio should not enter full window mode; notice %q", m.notice)
	}
	m = fullWindowModel(t)
	m.preview = media.Info{}
	runeKey(m, "w")
	if m.fullWindow {
		t.Fatal("nothing selected should not enter full window mode")
	}
}

func TestFullWindowFromBrowse(t *testing.T) {
	m := fullWindowModel(t)
	m.focus = false
	m.showQueue = true
	runeKey(m, "w")
	if !m.fullWindow || !m.focus || m.showQueue {
		t.Fatalf("w from browse: fullWindow=%v focus=%v queue=%v", m.fullWindow, m.focus, m.showQueue)
	}
}

func plain(s string) []string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = ansi.Strip(lines[i])
	}
	return lines
}

func TestFullWindowView(t *testing.T) {
	m := fullWindowModel(t)
	m.fullWindow = true
	lines := plain(m.View())
	if len(lines) != m.height {
		t.Fatalf("%d lines, want the window height %d", len(lines), m.height)
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w != m.width {
			t.Fatalf("line %d is %d wide, want %d", i, w, m.width)
		}
	}
	all := strings.Join(lines, "\n")
	for _, chrome := range []string{"peep", "PREVIEW", "Now Playing", "Search files", "NOW PLAYING", "Backspace"} {
		if strings.Contains(all, chrome) {
			t.Fatalf("full window mode still shows %q", chrome)
		}
	}
	bar := lines[len(lines)-1]
	for _, want := range []string{"Ⅱ Pause", "-5s", "+5s", "Exit full window", "00:10 / 01:40", "clip.mp4"} {
		if !strings.Contains(bar, want) {
			t.Fatalf("control bar %q is missing %q", bar, want)
		}
	}
	if !strings.Contains(lines[len(lines)-2], "━") {
		t.Fatalf("progress row %q has no progress", lines[len(lines)-2])
	}
	m.state = "Paused"
	if bar := plain(m.View())[m.height-1]; !strings.Contains(bar, "▶ Play") || strings.Contains(bar, "Ⅱ Pause") {
		t.Fatalf("paused bar %q should offer Play", bar)
	}
}

func TestFullWindowStillImageHasOnlyExit(t *testing.T) {
	m := fullWindowModel(t)
	m.displayingActive = false
	m.active = media.Info{}
	m.preview = media.Info{Path: "/v/pic.png", Kind: media.Image, HasVisual: true}
	m.fullWindow = true
	targets := m.fullWindowTargets()
	if len(targets) != 1 || targets[0].key != "w" {
		t.Fatalf("a still should only have Exit, got %+v", targets)
	}
	if bar := plain(m.View())[m.height-1]; !strings.Contains(bar, "pic.png") || strings.Contains(bar, "Ⅱ Pause") {
		t.Fatalf("still image bar %q", bar)
	}
}

func TestButtonsAreDrawnWhereTheyAreClickable(t *testing.T) {
	m := fullWindowModel(t)
	m.fullWindow = true
	bar := []rune(plain(m.View())[m.height-1])
	for _, tg := range m.fullWindowTargets() {
		if tg.x0 < 1 || tg.x1 > m.width {
			t.Fatalf("%q is outside the window: %d..%d", tg.label, tg.x0, tg.x1)
		}
		drawn := strings.TrimSpace(string(bar[tg.x0:tg.x1]))
		if drawn != tg.label {
			t.Fatalf("columns %d..%d show %q, want the %q button", tg.x0, tg.x1, drawn, tg.label)
		}
	}
}

func TestFullWindowMouse(t *testing.T) {
	m := fullWindowModel(t)
	m.fullWindow = true

	// Clicking the picture plays or pauses.
	state := m.state
	click(m, 40, 10)
	if m.state == state {
		t.Fatal("clicking the picture did not play or pause")
	}
	click(m, 40, 10)
	if m.state != state {
		t.Fatal("a second click did not toggle back")
	}

	// A button acts like its key. A fake player lets the control reach the busy flag.
	var play barTarget
	for _, tg := range m.fullWindowTargets() {
		if tg.key == " " {
			play = tg
		}
	}
	click(m, play.x0+1, m.height-1)
	if m.state == state {
		t.Fatal("the play/pause button did nothing")
	}
	m.state = "Playing"

	m.backend = &player.Player{}
	if click(m, m.fullWindowTargets()[0].x0+1, m.height-1); !m.busy {
		t.Fatal("the seek back button issued no control")
	}
	m.busy = false
	if click(m, 50, m.fullWindowProgressRow()); !m.busy {
		t.Fatal("clicking the progress bar issued no seek")
	}
	m.busy = false
	m.backend = nil

	// Exit leaves full window mode and stays in focus mode.
	var exit barTarget
	for _, tg := range m.fullWindowTargets() {
		if tg.key == "w" {
			exit = tg
		}
	}
	click(m, exit.x0+2, m.height-1)
	if m.fullWindow || !m.focus {
		t.Fatalf("Exit: fullWindow=%v focus=%v", m.fullWindow, m.focus)
	}
}

func TestFullWindowMouseIgnoresEverythingElse(t *testing.T) {
	m := fullWindowModel(t)
	m.fullWindow = true
	state, cursor := m.state, m.cursor
	click(m, 99, m.height-1) // past the last button
	click(m, 0, m.height-1)  // left of the first button
	m.mouse(tea.MouseMsg{X: 40, Y: 10, Action: tea.MouseActionPress, Button: tea.MouseButtonRight})
	m.mouse(tea.MouseMsg{X: 40, Y: 10, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelDown})
	m.mouse(tea.MouseMsg{X: 40, Y: 10, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft})
	if m.state != state || m.cursor != cursor || !m.fullWindow {
		t.Fatalf("state %q cursor %d fullWindow %v changed", m.state, m.cursor, m.fullWindow)
	}
}

func TestFullWindowSeekAt(t *testing.T) {
	m := fullWindowModel(t)
	m.width, m.duration = 102, 100 // 100 columns of bar starting at x=1
	for x, want := range map[int]float64{1: 0, 51: 50, 101: 100, 0: 0, 500: 100} {
		if got := m.fullWindowSeekAt(x); got != want {
			t.Errorf("x=%d seeks to %v, want %v", x, got, want)
		}
	}
}

func TestClickToPauseInFocusModeOnly(t *testing.T) {
	m := fullWindowModel(t)
	state := m.state
	x, y, c, r := m.pictureArea()
	click(m, x+c/2, y+r/2)
	if m.state == state {
		t.Fatal("clicking the picture in focus mode did not play or pause")
	}
	state = m.state
	click(m, x+c/2, 0) // the header, outside the picture
	click(m, x-1, y+1) // left of the picture
	if m.state != state {
		t.Fatal("clicking outside the picture changed playback")
	}

	m = fullWindowModel(t)
	m.focus = false
	state = m.state
	click(m, 60, 10)
	if m.state != state {
		t.Fatal("browse mode must not toggle playback on a click")
	}
}

func TestFullWindowPlacementIsFittedToThePicture(t *testing.T) {
	m := fullWindowModel(t)
	m.fullWindow = true
	_, _, columns, rows := m.pictureArea()
	area := render.Placement{Columns: columns, Rows: rows}
	// 1000×200 px (5:1) in a 100×28 cell area of 10×20 px cells (1000×560 px) must be letterboxed.
	fitted := render.FitPlacement(area, 1000, 200, 10, 20)
	if fitted.Rows >= rows || fitted.Y == 0 {
		t.Fatalf("a wide picture should leave bars above and below, got %+v in %+v", fitted, area)
	}
}

type placedGraphics struct {
	bytes.Buffer
	rect render.Placement
}

func (*placedGraphics) Fd() uintptr                                       { return 0 }
func (*placedGraphics) SetImages([]render.ImagePlacement)                 {}
func (*placedGraphics) FrameRate() int                                    { return 0 }
func (*placedGraphics) Close() error                                      { return nil }
func (g *placedGraphics) Set(_ []byte, _ int, r render.Placement, _ bool) { g.rect = r }

func TestPanePictureKeepsItsShape(t *testing.T) {
	m := fullWindowModel(t)
	g := &placedGraphics{}
	m.graphics = g
	m.cellPixels = func() (int, int) { return 10, 20 }
	var tall bytes.Buffer
	if err := png.Encode(&tall, image.NewGray(image.Rect(0, 0, 100, 400))); err != nil {
		t.Fatal(err)
	}
	m.nativePNG = tall.Bytes()
	m.syncGraphics()
	_, _, columns, rows := m.pictureArea()
	if g.rect.Rows != rows || g.rect.Columns >= columns/2 {
		t.Fatalf("a 1:4 picture was placed at %+v in a %d by %d pane", g.rect, columns, rows)
	}
}
