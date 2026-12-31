package render

import (
	"io"
	"time"
)

// Graphics draws pictures over Bubble Tea's text. It wraps the terminal, so it
// is the only writer and can order text and pictures.
type Graphics interface {
	io.Writer
	Fd() uintptr
	// Set shows one picture and replaces any document images.
	Set(png []byte, key int, rect Placement, visible bool)
	// SetImages shows document images and hides the single picture.
	SetImages(images []ImagePlacement)
	// FrameRate counts new video frames sent in the last second.
	FrameRate() int
	Close() error
}

// frameMeter counts complete video frames sent to the terminal in the last
// second. It cannot measure the terminal emulator's physical refresh rate.
type frameMeter struct{ times []time.Time }

func (f *frameMeter) add(now time.Time) {
	f.times = append(f.times, now)
	first := 0
	for first < len(f.times) && now.Sub(f.times[first]) >= time.Second {
		first++
	}
	f.times = f.times[first:]
}

func (f *frameMeter) rate() int {
	count := 0
	for _, at := range f.times {
		if time.Since(at) < time.Second {
			count++
		}
	}
	return count
}
