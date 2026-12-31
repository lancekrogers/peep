package render

import (
	"io"
	"os"
	"sync"
)

// SwitchWriter is the terminal while peep asks what it can draw. Bubble Tea
// needs its output before the answer arrives, so this remembers the text
// painted so far and hands it to the writer the answer calls for.
type SwitchWriter struct {
	mu     sync.Mutex
	out    *os.File
	rows   rowMemory
	inline bool
	target Graphics
}

func NewSwitchWriter(out *os.File) *SwitchWriter {
	return &SwitchWriter{out: out, target: NewKittyWriter(out)}
}

// Use returns the writer for a protocol, or nil when pictures are color cells.
func (s *SwitchWriter) Use(protocol Protocol, c Capabilities) Graphics {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch protocol {
	case ProtocolCells:
		return nil
	case ProtocolSixel, ProtocolITerm2:
		if protocol == ProtocolSixel {
			// xterm gives its Sixel graphics 16 colors unless asked for more.
			// Terminals with a fixed palette ignore this.
			_, _ = io.WriteString(s.out, "\x1b[?1;3;256S")
		}
		s.target = newInlineWriter(s.out, protocol, c, s.rows)
		s.inline = true
	}
	return s.target
}

func (s *SwitchWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.inline {
		s.rows.observe(p)
	}
	return s.target.Write(p)
}

func (s *SwitchWriter) Read(p []byte) (int, error) { return s.out.Read(p) }

func (s *SwitchWriter) Fd() uintptr { return s.out.Fd() }

func (s *SwitchWriter) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.target.Close()
}
