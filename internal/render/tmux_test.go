package render

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

type fakeTmux struct {
	clients, effective, pane, window string
	err                              error
	set                              []string
}

func (f *fakeTmux) tmux() Tmux {
	return Tmux{pane: "%1", run: func(_ context.Context, args ...string) (string, error) {
		if f.err != nil {
			return "", f.err
		}
		switch command := strings.Join(args[:2], " "); command {
		case "display-message -p":
			return "$1", nil
		case "list-clients -t":
			return f.clients, nil
		case "show-options -Apv":
			return f.effective, nil
		case "show-options -pqv":
			return f.pane, nil
		case "show-options -wqv":
			return f.window, nil
		default:
			f.set = append(f.set, strings.Join(args, " "))
			return "", nil
		}
	}}
}

func TestTmuxPlaceholderSupport(t *testing.T) {
	for name, tt := range map[string]struct {
		clients string
		err     error
		want    string
	}{
		"ghostty":                  {clients: "ghostty 1.2.3|xterm-ghostty"},
		"kitty":                    {clients: "kitty(0.42.1)|xterm-kitty"},
		"name only":                {clients: "|xterm-kitty"},
		"two supported":            {clients: "ghostty 1.2.3|xterm-ghostty\n|xterm-kitty"},
		"type wins over a TERM":    {clients: "WezTerm 2024|xterm-kitty", want: "WezTerm 2024"},
		"one unsupported":          {clients: "ghostty 1.2.3|xterm-ghostty\niTerm2 3.6|xterm-256color", want: "iTerm2 3.6"},
		"nothing attached":         {want: "no terminal"},
		"tmux missing or timedout": {err: errors.New("boom"), want: "boom"},
	} {
		t.Run(name, func(t *testing.T) {
			err := (&fakeTmux{clients: tt.clients, err: tt.err}).tmux().PlaceholderSupport(t.Context())
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestTmuxSixelSupport(t *testing.T) {
	for clients, want := range map[string]bool{
		"XTerm(398)|xterm-256color|256,sixel,title": true,
		"foot 1.2|foot|sixel\niTerm2|xterm|title":   false,
		"kitty(0.42)|xterm-kitty|title":             false,
		"":                                          false,
	} {
		if err := (&fakeTmux{clients: clients}).tmux().SixelSupport(t.Context()); (err == nil) != want {
			t.Errorf("%q: %v", clients, err)
		}
	}
}

func TestTmuxPassthroughOption(t *testing.T) {
	turnOn, undo := "set-option -p -t %1 allow-passthrough on", "set-option -pu -t %1 allow-passthrough"
	for name, tt := range map[string]struct {
		fake    fakeTmux
		wantErr bool
		want    []string
	}{
		"already on":   {fake: fakeTmux{effective: "on"}},
		"already all":  {fake: fakeTmux{effective: "all"}},
		"default off":  {fake: fakeTmux{effective: "off"}, want: []string{turnOn, undo}},
		"pane off":     {fake: fakeTmux{effective: "off", pane: "off"}, wantErr: true},
		"window off":   {fake: fakeTmux{effective: "off", window: "off"}, wantErr: true},
		"tmux missing": {fake: fakeTmux{err: errors.New("boom")}, wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			restore, err := tt.fake.tmux().AllowPassthrough(t.Context())
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v", err)
			}
			restore()
			if !slices.Equal(tt.fake.set, tt.want) {
				t.Errorf("changed %q, want %q", tt.fake.set, tt.want)
			}
		})
	}
}

func TestCurrentTmux(t *testing.T) {
	t.Setenv("TMUX_PANE", "%3")
	t.Setenv("TMUX", "")
	if _, ok := CurrentTmux(); ok {
		t.Error("found tmux without TMUX")
	}
	t.Setenv("TMUX", "/tmp/tmux-1/default,42,0")
	if tmux, ok := CurrentTmux(); !ok || tmux.pane != "%3" {
		t.Errorf("tmux = %+v, %v", tmux, ok)
	}
}
