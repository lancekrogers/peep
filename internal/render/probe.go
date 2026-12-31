package render

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// ProbeInput preserves the terminal file interface, strips replies to our
// graphics queries, and passes ordinary keys to Bubble Tea. It holds back a
// trailing escape sequence a terminal split across reads, so a fragment is
// never parsed as literal text or a stray shortcut.
type ProbeInput struct {
	*os.File
	id      int
	replies chan reply
	pending []byte
}

func NewProbeInput(file *os.File) *ProbeInput {
	return &ProbeInput{File: file, id: os.Getpid() + 100000, replies: make(chan reply, 16)}
}

// Detect asks the terminal what it can draw, without creating an image. The
// last question is one nearly every terminal answers, and answers come in
// order, so that reply ends the wait. A terminal that answers nothing gets
// color cells.
//
// direct says no multiplexer is in between. tmux and GNU screen take the Kitty
// query for a new window title, so it is left out there.
func (p *ProbeInput) Detect(ctx context.Context, out io.Writer, direct bool) Capabilities {
	var found Capabilities
	query := terminalQueries
	if direct {
		query = fmt.Sprintf("\x1b_Gi=%d,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\", p.id) + query
	}
	if _, err := io.WriteString(out, query); err != nil {
		return found
	}
	timer := time.NewTimer(350 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case r := <-p.replies:
			if r.apply(&found) {
				return found
			}
		case <-timer.C:
			return found
		case <-ctx.Done():
			return Capabilities{}
		}
	}
}

func (p *ProbeInput) Read(dst []byte) (int, error) {
	if len(p.pending) > 0 {
		head, tail := splitInput(p.pending, len(dst))
		p.pending = tail
		return copy(dst, head), nil
	}
	chunk := make([]byte, 256)
	var data []byte
	var err error
	// A terminal reply or an escape sequence may be fragmented. Give the
	// terminal a bounded moment and size to finish an incomplete trailing
	// sequence before Bubble Tea parses the bytes. Ordinary input never waits.
	const maxAssembled = 1 << 16
	var deadline time.Time
	for {
		n, readErr := p.File.Read(chunk)
		if readErr != nil {
			err = readErr
		}
		if n > 0 {
			data = append(data, chunk[:n]...)
		}
		if n == 0 || len(data) >= maxAssembled || !incompleteInput(data) {
			break
		}
		if deadline.IsZero() {
			deadline = time.Now().Add(100 * time.Millisecond)
		}
		if time.Now().After(deadline) {
			break
		}
		fds := []unix.PollFd{{Fd: int32(p.Fd()), Events: unix.POLLIN}}
		ready, pollErr := unix.Poll(fds, 20)
		if pollErr != nil {
			break
		}
		if ready == 0 {
			// A lone Escape is most likely the key itself. Anything longer is
			// certainly the start of a sequence, so give it the full wait.
			if last := len(data) - 1; data[last] == 0x1b && !incompleteInput(data[:last]) {
				break
			}
			continue
		}
		if fds[0].Revents&unix.POLLIN == 0 {
			break
		}
	}
	clean, replies := stripReplies(data, p.id)
	for _, r := range replies {
		select {
		case p.replies <- r:
		default:
		}
	}
	head, tail := splitInput(clean, len(dst))
	p.pending = append([]byte(nil), tail...)
	return copy(dst, head), err
}

// splitInput returns the longest prefix of data no longer than limit that does
// not end inside an escape sequence. A sequence that would straddle the limit
// is left whole for the next call: Bubble Tea parses a fragment as literal
// runes, which is exactly the Linux mouse-wheel leak this wrapper prevents.
func splitInput(data []byte, limit int) (head, tail []byte) {
	if len(data) <= limit {
		return data, nil
	}
	head = data[:limit]
	if !incompleteInput(head) {
		return head, data[limit:]
	}
	i := bytes.LastIndexByte(head, 0x1b)
	if i <= 0 {
		// The sequence does not fit in one read at all; split it rather than
		// stall, since there is no smaller boundary to cut at.
		return head, data[limit:]
	}
	return head[:i], data[i:]
}

// incompleteInput reports whether data ends in the middle of a terminal escape
// sequence. Holding a split sequence for a moment keeps Bubble Tea from parsing
// the fragment as literal runes, which surfaces as stray text and shortcuts. A
// lone Escape is held briefly because it may begin a sequence.
func incompleteInput(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	i := bytes.LastIndexByte(data, 0x1b)
	if i < 0 {
		return false
	}
	rest := data[i:]
	if len(rest) == 1 {
		return true
	}
	switch rest[1] {
	case '_', 'P': // APC or DCS opener with no terminator after it: still incomplete
		return true
	case '[': // CSI: parameters and intermediates, then a final byte 0x40-0x7e
		for _, b := range rest[2:] {
			if b >= 0x40 && b <= 0x7e {
				return false
			}
		}
		return true
	case 'O': // SS3: ESC O and one final byte
		return len(rest) < 3
	}
	return false
}
