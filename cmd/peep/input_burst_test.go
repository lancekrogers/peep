package main

import (
	"os"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lancekrogers/peep/internal/render"
)

// TestLargeMouseBurstDoesNotLeak feeds more than one Bubble Tea read (256
// bytes) of SGR mouse events with a sequence straddling the buffer boundary.
// Returning the bytes split at the boundary makes Bubble Tea parse the second
// half as runes and leaks it as a KeyMsg, the original Linux wheel bug.
func TestLargeMouseBurstDoesNotLeak(t *testing.T) {
	const events = 25
	const event = "\x1b[<65;70;26M" // 12 bytes, so byte 256 falls mid-event
	blob := make([]byte, 0, events*len(event))
	for i := 0; i < events; i++ {
		blob = append(blob, event...)
	}
	if len(blob) <= 256 {
		t.Fatalf("blob must exceed the 256-byte read buffer, got %d", len(blob))
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	if _, err := w.Write(blob); err != nil {
		t.Fatal(err)
	}
	w.Close()

	input := render.NewProbeInput(r)
	rec := &burstRecorder{done: make(chan struct{})}
	p := tea.NewProgram(rec, tea.WithInput(input), tea.WithoutRenderer())
	go func() { _, _ = p.Run(); close(rec.done) }()
	select {
	case <-rec.done:
	case <-time.After(5 * time.Second):
		p.Kill()
		<-rec.done
	}

	mice := 0
	for _, msg := range rec.msgs {
		switch v := msg.(type) {
		case tea.MouseMsg:
			mice++
			if v.Button != tea.MouseButtonWheelDown {
				t.Fatalf("unexpected mouse button %v", v.Button)
			}
		case tea.KeyMsg:
			t.Fatalf("mouse burst leaked as KeyMsg %q after %d mouse events", v.String(), mice)
		}
	}
	if mice != events {
		t.Fatalf("got %d mouse events, want %d", mice, events)
	}
}

type burstRecorder struct {
	msgs []tea.Msg
	seen int
	done chan struct{}
}

func (m *burstRecorder) Init() tea.Cmd { return nil }
func (m *burstRecorder) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.msgs = append(m.msgs, msg)
	switch msg.(type) {
	case tea.MouseMsg, tea.KeyMsg:
		m.seen++
	}
	if m.seen >= 25 {
		return m, tea.Quit
	}
	return m, nil
}
func (m *burstRecorder) View() string { return "" }
