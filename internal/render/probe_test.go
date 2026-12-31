package render

import (
	"bytes"
	"context"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestProbeRepliesPreserveKeys(t *testing.T) {
	for _, tt := range []struct {
		name, input string
		replies     []reply
		want        string
	}{
		{"success", "/cat\x1b_Gi=42;OK\x1b\\\r", []reply{{kittyReply, "OK"}}, "/cat\r"},
		{"error", "\x1b_Gi=42;EINVAL: unsupported\x1b\\q", []reply{{kittyReply, "EINVAL: unsupported"}}, "q"},
		{"other image", "\x1b_Gi=43;OK\x1b\\", nil, "\x1b_Gi=43;OK\x1b\\"},
		{"other fields", "\x1b_Gp=1,i=42;OK\x1b\\", []reply{{kittyReply, "OK"}}, ""},
		{"incomplete", "\x1b_Gi=42;OK", nil, "\x1b_Gi=42;OK"},
		{"keys", "\x1b[A\x03\x1b", nil, "\x1b[A\x03\x1b"},
		{"everything between keys", "a\x1bP>|WezTerm 2024\x1b\\b\x1b[6;18;9tc\x1b[?2;0;1000;900Sd\x1b[?62;4;22ce",
			[]reply{{nameReply, "WezTerm 2024"}, {cellReply, "18;9"}, {sixelSizeReply, "0;1000;900"}, {attributesReply, "62;4;22"}}, "abcde"},
		{"palette answer", "a\x1b[?1;0;256Sb", []reply{{colorsReply, "0;256"}}, "ab"},
		{"lookalike keys", "\x1bP\x1b[6~\x1b[1;5C\x1b[<65;70;26M", nil, "\x1bP\x1b[6~\x1b[1;5C\x1b[<65;70;26M"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, replies := stripReplies([]byte(tt.input), 42)
			if string(got) != tt.want || !slices.Equal(replies, tt.replies) {
				t.Fatalf("got %q %v", got, replies)
			}
		})
	}
}

func TestDetect(t *testing.T) {
	for name, tt := range map[string]struct {
		replies []reply
		want    Capabilities
		use     Protocol
	}{
		"kitty":            {[]reply{{kittyReply, "OK"}}, Capabilities{Kitty: true}, ProtocolKitty},
		"xterm with sixel": {[]reply{{nameReply, "XTerm(398)"}, {cellReply, "18;9"}, {sixelSizeReply, "0;1000;900"}, {attributesReply, "64;4"}}, Capabilities{Name: "XTerm(398)", CellWidth: 9, CellHeight: 18, MaxWidth: 1000, MaxHeight: 900, Sixel: true}, ProtocolSixel},
		"wezterm":          {[]reply{{kittyReply, "ENOTSUP"}, {nameReply, "WezTerm 2024"}, {attributesReply, "65;4;6"}}, Capabilities{Name: "WezTerm 2024", Sixel: true}, ProtocolITerm2},
		"no graphics":      {[]reply{{sixelSizeReply, "3;0"}, {attributesReply, "62;14;22"}}, Capabilities{}, ProtocolCells},
	} {
		t.Run(name, func(t *testing.T) {
			p := &ProbeInput{id: 42, replies: make(chan reply, 16)}
			for _, r := range tt.replies {
				p.replies <- r
			}
			start := time.Now()
			got := p.Detect(t.Context(), io.Discard, true)
			if got != tt.want || got.Protocol() != tt.use {
				t.Errorf("got %+v, protocol %v", got, got.Protocol())
			}
			if time.Since(start) > 200*time.Millisecond {
				t.Error("a settled answer still waited for the timeout")
			}
		})
	}
}

func TestProbeCancellationAndTimeout(t *testing.T) {
	p := &ProbeInput{id: 42, replies: make(chan reply, 1)}
	var out bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if p.Detect(ctx, &out, true).Protocol() != ProtocolCells {
		t.Fatal("cancelled probe succeeded")
	}
	if !strings.Contains(out.String(), "a=q") || !strings.HasSuffix(out.String(), "\x1b[c") {
		t.Fatalf("queries = %q", out.String())
	}
	out.Reset()
	start := time.Now()
	if p.Detect(context.Background(), &out, false).Protocol() != ProtocolCells {
		t.Fatal("unanswered probe succeeded")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("probe stalled for %s", elapsed)
	}
	if strings.Contains(out.String(), "\x1b_G") {
		t.Fatal("the Kitty query went to a multiplexer, which shows it as a title")
	}
}

func TestSplitInputKeepsSequencesWhole(t *testing.T) {
	event := []byte("\x1b[<65;70;26M") // 12 bytes
	data := bytes.Repeat(event, 22)    // 264 bytes
	head, tail := splitInput(data, 256)
	if len(head)%len(event) != 0 || len(head) > 256 {
		t.Fatalf("head %d is not a whole number of events within 256", len(head))
	}
	if len(head)+len(tail) != len(data) {
		t.Fatalf("split lost bytes: %d+%d != %d", len(head), len(tail), len(data))
	}
	if incompleteInput(head) {
		t.Fatal("head ends inside an escape sequence")
	}
	if string(head) != string(data[:len(head)]) || string(tail) != string(data[len(head):]) {
		t.Fatal("split reordered bytes")
	}
	// Everything fits: no split at all.
	if head, tail := splitInput(data[:10], 256); len(tail) != 0 || len(head) != 10 {
		t.Fatalf("small input split: head=%d tail=%d", len(head), len(tail))
	}
}

func TestIncompleteInput(t *testing.T) {
	for _, tt := range []struct {
		name string
		data string
		want bool
	}{
		{"empty", "", false},
		{"plain text", "ls -la", false},
		{"lone escape", "\x1b", true},
		{"complete arrow", "\x1b[A", false},
		{"incomplete sgr mouse", "\x1b[<65;70;2", true},
		{"complete sgr mouse", "\x1b[<65;70;26M", false},
		{"text then incomplete csi", "ab\x1b[<6", true},
		{"text then complete csi", "ab\x1b[<65;70;26M", false},
		{"incomplete apc", "\x1b_Gi=42;OK", true},
		{"complete apc", "\x1b_Gi=42;OK\x1b\\", false},
		{"incomplete ss3", "\x1bO", true},
		{"complete ss3", "\x1bOP", false},
		{"bracketed paste start", "\x1b[200~", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := incompleteInput([]byte(tt.data)); got != tt.want {
				t.Fatalf("incompleteInput(%q) = %v, want %v", tt.data, got, tt.want)
			}
		})
	}
}

// TestReadAssemblesSplitSequence reproduces the Linux scroll-wheel bug: a
// terminal that writes an SGR mouse sequence in pieces must not let the first
// fragment reach Bubble Tea as literal runes.
func TestReadAssemblesSplitSequence(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	p := &ProbeInput{File: r, id: 7, replies: make(chan reply, 1)}
	go func() {
		_, _ = w.Write([]byte("\x1b[<65;70;2"))
		time.Sleep(5 * time.Millisecond)
		_, _ = w.Write([]byte("6M"))
	}()
	buf := make([]byte, 256)
	n, err := p.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(buf[:n]), "\x1b[<65;70;26M"; got != want {
		t.Fatalf("Read = %q, want %q", got, want)
	}
}

func TestReadAssemblesSplitProbeReply(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	p := &ProbeInput{File: r, id: 42, replies: make(chan reply, 1)}
	go func() {
		_, _ = w.Write([]byte("\x1b_Gi=42;OK\x1b"))
		// Longer than one poll: slow links split replies by more than that.
		time.Sleep(40 * time.Millisecond)
		_, _ = w.Write([]byte("\\q"))
	}()
	buf := make([]byte, 256)
	n, _ := p.Read(buf)
	if got := string(buf[:n]); got != "q" {
		t.Fatalf("Read = %q, want %q", got, "q")
	}
	select {
	case r := <-p.replies:
		if r != (reply{kittyReply, "OK"}) {
			t.Fatal("reply not reported as supported")
		}
	case <-time.After(time.Second):
		t.Fatal("probe reply not delivered")
	}
}
