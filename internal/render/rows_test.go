package render

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type rowRecorder struct {
	mu      sync.Mutex
	memory  rowMemory
	painted [][]int
}

func (r *rowRecorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if rows := r.memory.observe(p); rows != nil {
		r.painted = append(r.painted, rows)
	}
	return len(p), nil
}

func (r *rowRecorder) state() ([]string, [][]int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.memory.rows), slices.Clone(r.painted)
}

type viewModel string

func (m viewModel) Init() tea.Cmd { return nil }
func (m viewModel) View() string  { return string(m) }
func (m viewModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if next, ok := msg.(viewModel); ok {
		return next, nil
	}
	return m, nil
}

// The row memory relies on the exact shape of Bubble Tea's frames, so run its
// real renderer. An upgrade that changes the shape must fail here.
func TestRowMemoryFollowsBubbleTea(t *testing.T) {
	recorder := &rowRecorder{}
	program := tea.NewProgram(viewModel("one\ntwo\n\nfour"), tea.WithInput(strings.NewReader("")), tea.WithOutput(recorder), tea.WithAltScreen(), tea.WithoutSignalHandler())
	done := make(chan error, 1)
	go func() { _, err := program.Run(); done <- err }()
	program.Send(tea.WindowSizeMsg{Width: 10, Height: 4})
	wait := func(want ...string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			rows, _ := recorder.state()
			got := make([]string, len(rows))
			for i, row := range rows {
				got[i] = strings.TrimSuffix(row, "\x1b[K")
			}
			if slices.Equal(got, want) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("rows = %q, want %q", got, want)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	wait("one", "two", "", "four")
	_, before := recorder.state()
	program.Send(viewModel("one\nTWO\n\nfour"))
	wait("one", "TWO", "", "four")
	_, after := recorder.state()
	if changed := after[len(before):]; len(changed) != 1 || !slices.Equal(changed[0], []int{1}) {
		t.Errorf("repainted rows = %v, want only row 1", changed)
	}
	program.Send(viewModel("one\nTWO"))
	wait("one", "TWO")
	program.Quit()
	if err := <-done; err != nil && err != io.EOF {
		t.Fatal(err)
	}
}

func TestRowMemoryReplayStaysOnScreen(t *testing.T) {
	var m rowMemory
	m.observe([]byte("\x1b[Ha\r\nb"))
	var buf bytes.Buffer
	if painted := m.replay(&buf, 1, 5); !slices.Equal(painted, []int{1}) || !strings.Contains(buf.String(), "\x1b[2;1H") || strings.Contains(buf.String(), "\x1b[3;1H") {
		t.Errorf("replayed %v as %q", painted, buf.String())
	}
	if painted := m.observe([]byte("\x1b[?25l")); painted != nil {
		t.Errorf("a mode change repainted %v", painted)
	}
	if painted := m.observe([]byte("\x1b[2J")); !slices.Equal(painted, []int{0, 1}) || m.rows[0] != "" {
		t.Errorf("a cleared screen reported %v and kept %q", painted, m.rows)
	}
}

func TestRowMemoryStyleAt(t *testing.T) {
	var m rowMemory
	m.observe([]byte("\x1b[H\x1b[48;2;1;2;3mab\x1b[48;2;4;5;6mcd\x1b[0m"))
	if got, want := m.styleAt(1, 0), "\x1b[48;2;1;2;3m"; got != want {
		t.Errorf("style = %q, want %q", got, want)
	}
	if got, want := m.styleAt(3, 0), "\x1b[48;2;1;2;3m\x1b[48;2;4;5;6m"; got != want {
		t.Errorf("style = %q, want %q", got, want)
	}
}
