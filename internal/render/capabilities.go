package render

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
)

// Protocol is a way to draw pictures in a terminal.
type Protocol int

const (
	ProtocolCells Protocol = iota
	ProtocolKitty
	ProtocolITerm2
	ProtocolSixel
)

// Capabilities is what a terminal said about itself. Zero sizes are unknown.
type Capabilities struct {
	Kitty, Sixel bool
	// Name is the terminal's own name and version.
	Name                  string
	CellWidth, CellHeight int
	// MaxWidth and MaxHeight bound one Sixel image in pixels.
	MaxWidth, MaxHeight int
}

// Protocol picks the best way to draw. The iTerm2 protocol comes before Sixel
// because it keeps full color and lets the terminal scale.
func (c Capabilities) Protocol() Protocol {
	switch {
	case c.Kitty:
		return ProtocolKitty
	case strings.HasPrefix(c.Name, "WezTerm"), strings.HasPrefix(c.Name, "iTerm2"):
		return ProtocolITerm2
	case c.Sixel:
		return ProtocolSixel
	}
	return ProtocolCells
}

// terminalQueries asks for the terminal's name, cell size, largest Sixel image
// and device attributes. Device attributes must stay last.
const terminalQueries = "\x1b[>q\x1b[16t\x1b[?2;1;0S\x1b[c"

type replyKind int

const (
	kittyReply replyKind = iota
	nameReply
	cellReply
	sixelSizeReply
	attributesReply
	// colorsReply answers the request for more Sixel colors. Nothing needs it.
	colorsReply
)

type reply struct {
	kind  replyKind
	value string
}

// replyPatterns match answers to our queries. None of them is a key, so they
// are removed from the input even when they arrive after the wait is over.
var replyPatterns = []struct {
	kind    replyKind
	pattern *regexp.Regexp
}{
	{kittyReply, regexp.MustCompile(`^\x1b_G([^\x1b]*)\x1b\\`)},
	{nameReply, regexp.MustCompile(`^\x1bP>\|([^\x1b]*)\x1b\\`)},
	{cellReply, regexp.MustCompile(`^\x1b\[6;(\d+;\d+)t`)},
	{sixelSizeReply, regexp.MustCompile(`^\x1b\[\?2;([\d;]*)S`)},
	{attributesReply, regexp.MustCompile(`^\x1b\[\?([\d;]*)c`)},
	{colorsReply, regexp.MustCompile(`^\x1b\[\?1;([\d;]*)S`)},
}

// stripReplies separates terminal answers from keys. A Kitty answer about an
// image other than id is not ours and stays.
func stripReplies(data []byte, id int) (keys []byte, replies []reply) {
	for len(data) > 0 {
		start := bytes.IndexByte(data, 0x1b)
		if start < 0 {
			break
		}
		keys, data = append(keys, data[:start]...), data[start:]
		length := 0
		for _, r := range replyPatterns {
			match := r.pattern.FindSubmatch(data)
			if match == nil {
				continue
			}
			value := string(match[1])
			if r.kind == kittyReply {
				header, payload, _ := strings.Cut(value, ";")
				if !strings.Contains(","+header+",", ",i="+strconv.Itoa(id)+",") {
					break
				}
				value = payload
			}
			length = len(match[0])
			replies = append(replies, reply{r.kind, value})
			break
		}
		if length == 0 {
			keys, length = append(keys, data[0]), 1
		}
		data = data[length:]
	}
	return append(keys, data...), replies
}

// apply records one answer and reports whether the question is settled.
func (r reply) apply(c *Capabilities) bool {
	switch r.kind {
	case kittyReply:
		c.Kitty = r.value == "OK"
		return c.Kitty
	case nameReply:
		c.Name = r.value
	case cellReply:
		height, width, _ := strings.Cut(r.value, ";")
		c.CellHeight, _ = strconv.Atoi(height)
		c.CellWidth, _ = strconv.Atoi(width)
	case sixelSizeReply:
		// status;width;height, where status 0 is success.
		if fields := strings.Split(r.value, ";"); len(fields) == 3 && fields[0] == "0" {
			c.MaxWidth, _ = strconv.Atoi(fields[1])
			c.MaxHeight, _ = strconv.Atoi(fields[2])
		}
	case attributesReply:
		c.Sixel = strings.Contains(";"+r.value+";", ";4;")
		return true
	}
	return false
}
