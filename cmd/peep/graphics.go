package main

import (
	"context"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lancekrogers/peep/internal/render"
	"github.com/lancekrogers/peep/internal/tui"
)

// multiplexed reports a program between peep and the terminal.
func multiplexed() bool { return os.Getenv("TMUX") != "" || os.Getenv("STY") != "" }

var forcedProtocols = map[string]render.Protocol{"iterm2": render.ProtocolITerm2, "sixel": render.ProtocolSixel}

// setupGraphics connects the model to a way of drawing pictures. It returns the
// program to run, its output, and a cleanup that is never nil. A nil output
// means color cells on the plain terminal.
func setupGraphics(ctx context.Context, renderer string, model *tui.Model, input *render.ProbeInput) (app tea.Model, output teaOutput, cleanup func(), err error) {
	cleanup = func() {}
	probe := func(choose func(render.Capabilities) render.Protocol) (tea.Model, teaOutput, func(), error) {
		writer := render.NewSwitchWriter(os.Stdout)
		return &probingModel{model: model, input: input, output: writer, ctx: ctx, choose: choose}, writer, func() { _ = writer.Close() }, nil
	}
	if renderer == "cells" {
		return model, nil, cleanup, nil
	}
	if protocol, ok := forcedProtocols[renderer]; ok {
		return probe(func(render.Capabilities) render.Protocol { return protocol })
	}
	tmux, inTmux := render.CurrentTmux()
	inScreen := os.Getenv("STY") != ""
	switch {
	case renderer == "kitty" && (!inTmux || inScreen):
		writer := render.NewKittyWriter(os.Stdout)
		model.SetGraphics(writer)
		return model, writer, func() { _ = writer.Close() }, nil
	case inScreen:
		return model, nil, cleanup, nil
	case !inTmux && os.Getenv("TMUX") == "":
		return probe(render.Capabilities.Protocol)
	case !inTmux:
		return model, nil, cleanup, nil
	}
	if renderer != "kitty" {
		if err := tmux.PlaceholderSupport(ctx); err != nil {
			if tmux.SixelSupport(ctx) != nil {
				return model, nil, cleanup, nil
			}
			return probe(tmuxProtocol)
		}
	}
	restore, err := tmux.AllowPassthrough(ctx)
	if err != nil {
		if renderer == "kitty" {
			return nil, nil, restore, err
		}
		return model, nil, restore, nil
	}
	writer := render.NewPlaceholderWriter(os.Stdout)
	model.SetGraphics(writer)
	return model, writer, func() { _ = writer.Close(); restore() }, nil
}

// teaOutput is what Bubble Tea needs to treat a wrapper as the terminal.
type teaOutput interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Close() error
	Fd() uintptr
}

// tmuxProtocol trusts only what tmux itself draws. Its Sixel answer shows
// whether it was built with support.
func tmuxProtocol(c render.Capabilities) render.Protocol {
	if c.Sixel {
		return render.ProtocolSixel
	}
	return render.ProtocolCells
}

// describeRenderer explains the renderer for --doctor.
func describeRenderer(ctx context.Context, request, mode string) string {
	if request != "auto" {
		return mode
	}
	tmux, ok := render.CurrentTmux()
	switch {
	case os.Getenv("STY") != "":
		return "cells (GNU screen does not pass pictures through)"
	case ok:
		err := tmux.PlaceholderSupport(ctx)
		if err == nil {
			_, err = tmux.Passthrough(ctx)
		} else if tmux.SixelSupport(ctx) == nil {
			return "Sixel through tmux, if this tmux was built with it"
		}
		if err != nil {
			return "cells (tmux: " + err.Error() + ")"
		}
		return "native pictures through tmux"
	case os.Getenv("TMUX") != "":
		return mode
	}
	return "auto (capability probe at startup)"
}
