package main

import (
	"context"
	"os"

	"github.com/lancekrogers/peep/internal/render"
)

// multiplexed reports a terminal multiplexer between peep and the terminal. The
// Kitty query is not sent through one.
func multiplexed() bool { return os.Getenv("TMUX") != "" || os.Getenv("STY") != "" }

// tmuxGraphics prepares pictures for a tmux pane. It returns a nil writer outside
// tmux, and an error saying why when tmux or its terminal cannot show them.
// forced skips the check of the attached terminals. restore is never nil.
func tmuxGraphics(ctx context.Context, forced bool) (writer *render.PlaceholderWriter, restore func(), err error) {
	restore = func() {}
	tmux, ok := render.CurrentTmux()
	if !ok || os.Getenv("STY") != "" {
		return nil, restore, nil
	}
	if !forced {
		if err := tmux.PlaceholderSupport(ctx); err != nil {
			return nil, restore, err
		}
	}
	if restore, err = tmux.AllowPassthrough(ctx); err != nil {
		return nil, restore, err
	}
	return render.NewPlaceholderWriter(os.Stdout), restore, nil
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
		}
		if err != nil {
			return "cells (tmux: " + err.Error() + ")"
		}
		return "native pictures through tmux"
	case multiplexed():
		return mode
	}
	return "auto (capability probe at startup)"
}
