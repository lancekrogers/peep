package main

import (
	"os"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lancekrogers/peep/internal/render"
)

type msgRecorder struct {
	msgs []tea.Msg
	quit bool
}

func (m *msgRecorder) Init() tea.Cmd { return nil }
func (m *msgRecorder) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.msgs = append(m.msgs, msg)
	switch msg.(type) {
	case tea.KeyMsg, tea.MouseMsg:
		if !m.quit {
			m.quit = true
			return m, tea.Quit
		}
	}
	return m, nil
}
func (m *msgRecorder) View() string { return "" }

// TestFragmentedMouseSequenceIsAssembled reproduces the Linux scroll-wheel bug:
// a terminal split an SGR mouse sequence across reads, Bubble Tea parsed the
// fragment as runes, and peep fed those runes to the file prompt as text. The
// input wrapper must reassemble the sequence so the model sees a mouse event.
func TestFragmentedMouseSequenceIsAssembled(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	input := render.NewProbeInput(r)
	go func() {
		_, _ = w.Write([]byte("\x1b[<65;70;2"))
		time.Sleep(10 * time.Millisecond)
		_, _ = w.Write([]byte("6M"))
	}()
	rec := &msgRecorder{}
	p := tea.NewProgram(rec, tea.WithInput(input), tea.WithoutRenderer())
	_, _ = p.Run()
	var mouse *tea.MouseMsg
	for i := range rec.msgs {
		if km, ok := rec.msgs[i].(tea.KeyMsg); ok {
			t.Fatalf("fragmented mouse sequence reached the model as %v", km)
		}
		if mm, ok := rec.msgs[i].(tea.MouseMsg); ok {
			mouse = &mm
		}
	}
	if mouse == nil {
		t.Fatalf("no mouse event received; messages: %#v", rec.msgs)
	}
	if mouse.Button != tea.MouseButtonWheelDown || mouse.X != 69 || mouse.Y != 25 {
		t.Fatalf("unexpected mouse event: %+v", mouse)
	}
}
