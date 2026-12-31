package render

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const tmuxTimeout = time.Second

// Tmux decides whether pictures can reach the terminal outside a tmux pane.
type Tmux struct {
	pane string
	run  func(ctx context.Context, args ...string) (string, error)
}

// CurrentTmux finds the tmux pane this process runs in. ok is false outside tmux.
func CurrentTmux() (t Tmux, ok bool) {
	pane := os.Getenv("TMUX_PANE")
	// TMUX is "socket,server pid,session". The socket path may contain commas.
	parts := strings.Split(os.Getenv("TMUX"), ",")
	if pane == "" || len(parts) < 3 {
		return Tmux{}, false
	}
	socket := strings.Join(parts[:len(parts)-2], ",")
	return Tmux{pane: pane, run: func(ctx context.Context, args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, "tmux", append([]string{"-S", socket}, args...)...).Output()
		return strings.TrimSpace(string(out)), err
	}}, true
}

// PlaceholderSupport returns nil when every terminal attached to the session can
// draw Kitty placeholders. Otherwise the error says why not. A picture made of
// placeholder cells is unreadable in a terminal that does not know them, so one
// unsupported viewer is enough to keep color cells.
func (t Tmux) PlaceholderSupport(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, tmuxTimeout)
	defer cancel()
	session, err := t.run(ctx, "display-message", "-p", "-t", t.pane, "#{session_id}")
	if err != nil {
		return fmt.Errorf("ask tmux for its session: %w", err)
	}
	clients, err := t.run(ctx, "list-clients", "-t", session, "-F", "#{client_termtype}|#{client_termname}")
	if err != nil {
		return fmt.Errorf("ask tmux for its terminals: %w", err)
	}
	if clients == "" {
		return errors.New("no terminal is attached to this tmux session")
	}
	for client := range strings.SplitSeq(clients, "\n") {
		// The type is the terminal's own answer; the name is its TERM setting.
		kind, name, _ := strings.Cut(client, "|")
		if !drawsPlaceholders(kind) && (kind != "" || !drawsPlaceholders(strings.TrimPrefix(name, "xterm-"))) {
			if kind == "" {
				kind = name
			}
			return fmt.Errorf("%s does not draw Kitty placeholders", Safe(kind))
		}
	}
	return nil
}

func drawsPlaceholders(terminal string) bool {
	terminal = strings.ToLower(terminal)
	return strings.HasPrefix(terminal, "kitty") || strings.HasPrefix(terminal, "ghostty")
}

// Passthrough reports whether tmux forwards pictures from this pane now. It
// returns an error when the user turned that off for the pane or its window.
func (t Tmux) Passthrough(ctx context.Context) (on bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, tmuxTimeout)
	defer cancel()
	value, err := t.run(ctx, "show-options", "-Apv", "-t", t.pane, "allow-passthrough")
	if err != nil {
		return false, fmt.Errorf("read tmux allow-passthrough: %w", err)
	}
	if value == "on" || value == "all" {
		return true, nil
	}
	for _, scope := range []string{"-pqv", "-wqv"} {
		explicit, err := t.run(ctx, "show-options", scope, "-t", t.pane, "allow-passthrough")
		if err != nil {
			return false, fmt.Errorf("read tmux allow-passthrough: %w", err)
		}
		if explicit != "" {
			return false, errors.New("allow-passthrough is off for this pane")
		}
	}
	return false, nil
}

// AllowPassthrough makes sure tmux forwards pictures from this pane. It leaves
// an explicit pane or window setting alone, and otherwise turns the option on
// for this pane only. restore undoes that and is never nil.
func (t Tmux) AllowPassthrough(ctx context.Context) (restore func(), err error) {
	restore = func() {}
	if on, err := t.Passthrough(ctx); on || err != nil {
		return restore, err
	}
	ctx, cancel := context.WithTimeout(ctx, tmuxTimeout)
	defer cancel()
	if _, err := t.run(ctx, "set-option", "-p", "-t", t.pane, "allow-passthrough", "on"); err != nil {
		return restore, fmt.Errorf("turn on tmux allow-passthrough: %w", err)
	}
	return func() {
		// The program's own context is already cancelled when this runs.
		ctx, cancel := context.WithTimeout(context.Background(), tmuxTimeout)
		defer cancel()
		_, _ = t.run(ctx, "set-option", "-pu", "-t", t.pane, "allow-passthrough")
	}, nil
}
