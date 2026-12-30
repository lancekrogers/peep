package render

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// ProbeInput preserves the terminal file interface, strips replies to our
// graphics query, and passes ordinary keys to Bubble Tea. It holds back a
// trailing escape sequence a terminal split across reads, so a fragment is
// never parsed as literal text or a stray shortcut.
type ProbeInput struct {
	*os.File
	id      int
	result  chan bool
	pending []byte
}

func NewProbeInput(file *os.File) *ProbeInput {
	return &ProbeInput{File: file, id: os.Getpid() + 100000, result: make(chan bool, 1)}
}

// Detect queries without creating an image. A missing or negative reply selects
// cells. Explicit renderer overrides and multiplexers never call this method.
func (p *ProbeInput) Detect(ctx context.Context, out io.Writer) bool {
	query := fmt.Sprintf("\x1b_Gi=%d,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\", p.id)
	if _, err := io.WriteString(out, query); err != nil {
		return false
	}
	timer := time.NewTimer(350 * time.Millisecond)
	defer timer.Stop()
	select {
	case supported := <-p.result:
		return supported
	case <-timer.C:
		return false
	case <-ctx.Done():
		return false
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
			if data[len(data)-1] == 0x1b {
				break
			}
			continue
		}
		if fds[0].Revents&unix.POLLIN == 0 {
			break
		}
	}
	clean, found, supported := stripProbeReply(data, p.id)
	if found {
		select {
		case p.result <- supported:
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
	case '_': // APC opener with no terminator after it: still incomplete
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

func stripProbeReply(data []byte, id int) ([]byte, bool, bool) {
	var clean []byte
	found, supported := false, false
	for len(data) > 0 {
		start := bytes.Index(data, []byte("\x1b_G"))
		if start < 0 {
			clean = append(clean, data...)
			break
		}
		end := bytes.Index(data[start:], []byte("\x1b\\"))
		if end < 0 {
			clean = append(clean, data...)
			break
		}
		end += start + 2
		header, payload, ok := strings.Cut(string(data[start+3:end-2]), ";")
		matches := false
		for _, field := range strings.Split(header, ",") {
			if field == "i="+strconv.Itoa(id) {
				matches = true
			}
		}
		clean = append(clean, data[:start]...)
		if ok && matches {
			found = true
			supported = payload == "OK"
		} else {
			clean = append(clean, data[start:end]...)
		}
		data = data[end:]
	}
	return clean, found, supported
}
