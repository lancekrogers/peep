package main

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lancekrogers/peep/internal/render"
	"github.com/lancekrogers/peep/internal/tui"
)

type rendererDetected render.Capabilities

// Keep capability negotiation outside the media model. Tea has entered raw mode
// before Init runs; its normal reader handles keys throughout negotiation.
type probingModel struct {
	model  *tui.Model
	input  *render.ProbeInput
	output *render.SwitchWriter
	ctx    context.Context
	// choose picks the protocol from what the terminal answered.
	choose        func(render.Capabilities) render.Protocol
	width, height int
}

func (m *probingModel) Init() tea.Cmd {
	return tea.Batch(m.model.Init(), func() tea.Msg { return rendererDetected(m.input.Detect(m.ctx, m.output, !multiplexed())) })
}
func (m *probingModel) View() string { return m.model.View() }
func (m *probingModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = v.Width, v.Height
	case rendererDetected:
		found := render.Capabilities(v)
		graphics := m.output.Use(m.choose(found), found)
		if graphics == nil {
			return m, nil
		}
		m.model.SetGraphics(graphics)
		if m.width == 0 || m.height == 0 {
			return m, nil
		}
		msg = tea.WindowSizeMsg{Width: m.width, Height: m.height}
	}
	_, cmd := m.model.Update(msg)
	return m, cmd
}
