package render

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestProbeRepliesPreserveKeys(t *testing.T) {
	for _, tt := range []struct {
		name, reply      string
		found, supported bool
		want             string
	}{
		{"success", "/cat\x1b_Gi=42;OK\x1b\\\r", true, true, "/cat\r"},
		{"error", "\x1b_Gi=42;EINVAL: unsupported\x1b\\q", true, false, "q"},
		{"other image", "\x1b_Gi=43;OK\x1b\\", false, false, "\x1b_Gi=43;OK\x1b\\"},
		{"other fields", "\x1b_Gp=1,i=42;OK\x1b\\", true, true, ""},
		{"incomplete", "\x1b_Gi=42;OK", false, false, "\x1b_Gi=42;OK"},
		{"keys", "\x1b[A\x03\x1b", false, false, "\x1b[A\x03\x1b"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, found, supported := stripProbeReply([]byte(tt.reply), 42)
			if string(got) != tt.want || found != tt.found || supported != tt.supported {
				t.Fatalf("got %q %v %v", got, found, supported)
			}
		})
	}
}
func TestProbeCancellationAndTimeout(t *testing.T) {
	p := &ProbeInput{id: 42, result: make(chan bool, 1)}
	var out bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if p.Detect(ctx, &out) {
		t.Fatal("cancelled probe succeeded")
	}
	if !strings.Contains(out.String(), "a=q") {
		t.Fatal("missing query")
	}
	start := time.Now()
	if p.Detect(context.Background(), &out) {
		t.Fatal("unanswered probe succeeded")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("probe stalled for %s", elapsed)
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
	p := &ProbeInput{File: r, id: 7, result: make(chan bool, 1)}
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
	p := &ProbeInput{File: r, id: 42, result: make(chan bool, 1)}
	go func() {
		_, _ = w.Write([]byte("\x1b_Gi=42;OK"))
		// Longer than one poll: slow links split replies by more than that.
		time.Sleep(40 * time.Millisecond)
		_, _ = w.Write([]byte("\x1b\\q"))
	}()
	buf := make([]byte, 256)
	n, _ := p.Read(buf)
	if got := string(buf[:n]); got != "q" {
		t.Fatalf("Read = %q, want %q", got, "q")
	}
	select {
	case supported := <-p.result:
		if !supported {
			t.Fatal("reply not reported as supported")
		}
	case <-time.After(time.Second):
		t.Fatal("probe reply not delivered")
	}
}
