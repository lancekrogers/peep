package tui

import (
	"context"
	"fmt"
	"math"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lancekrogers/peep/internal/media"
	"github.com/lancekrogers/peep/internal/player"
)

func (m *Model) SetVideoFPS(fps int) { m.targetFPS = fps }
func (m *Model) videoFPS() int {
	if m.targetFPS < 1 || m.targetFPS > 60 {
		return int(media.FPS)
	}
	return m.targetFPS
}

// decodeFPS caps the target at the file's own frame rate. Above it, ffmpeg
// only encodes and sends duplicate pictures.
func (m *Model) decodeFPS(info media.Info) int {
	fps := m.videoFPS()
	if source := int(math.Ceil(info.FrameRate)); source >= 1 && source < fps {
		return source
	}
	return fps
}
func (m *Model) clockedVideo() bool {
	return m.displayingActive && (m.active.Kind == media.Video || m.active.Kind == media.GIF)
}

// holdLimit is how long the sound waits for a picture that does not come.
const holdLimit = 5 * time.Second

// waitsForPicture reports whether playback of info starts with its first frame. Opening a large
// video can take a second. Started at once, the sound would be that far ahead, and the picture
// would only appear after the decoder had caught up.
func waitsForPicture(info media.Info) bool {
	return info.HasVisual && (info.Kind == media.Video || info.Kind == media.GIF)
}

// holdSound marks the player, which the caller has paused, as waiting for the first frame.
func (m *Model) holdSound() {
	m.soundHeld = true
	m.soundHeldSince = time.Now()
}

// awaitingFrame reports whether a video decoder is running that has not delivered yet.
func (m *Model) awaitingFrame() bool {
	return m.clockedVideo() && m.frames != nil && m.firstFrameAt.IsZero()
}

// releaseSound starts a held player once its picture is there, or will not come: the decoder gave up,
// something else is on screen, or it takes too long.
func (m *Model) releaseSound() tea.Cmd {
	if !m.soundHeld || m.busy || (m.awaitingFrame() && time.Since(m.soundHeldSince) < holdLimit) {
		return nil
	}
	m.soundHeld = false
	if m.state != "Playing" {
		return nil
	}
	return m.control(func(ctx context.Context, p *player.Player) error { return p.Pause(ctx, false) }, nil)
}
func (m *Model) frameTolerance() float64 { return max(0.2, 1.0/float64(m.decodeFPS(m.preview))) }
func (m *Model) restartVideoFrames() tea.Cmd {
	// Keep the last picture while the fresh decoder seeks to the audio clock.
	png, rows := m.nativePNG, m.rows
	cmd := m.showActive()
	m.nativePNG, m.rows = png, rows
	return cmd
}
func (m *Model) cycleVideoFPS() tea.Cmd {
	if m.active.Kind != media.Video && m.active.Kind != media.GIF {
		return nil
	}
	current, next := m.videoFPS(), 1
	for _, rate := range []int{1, 6, 12, 24, 30, 60} {
		if rate > current {
			next = rate
			break
		}
	}
	before := m.decodeFPS(m.active)
	m.targetFPS = next
	m.notice = fmt.Sprintf("Video target %d FPS · F changes rate", next)
	if after := m.decodeFPS(m.active); after < next {
		m.notice = fmt.Sprintf("Video target %d FPS · this file has %d · F changes rate", next, after)
	}
	if m.displayingActive && m.decodeFPS(m.active) != before {
		return m.restartVideoFrames()
	}
	return nil
}
func recentFrames(times []time.Time, now time.Time) []time.Time {
	first := 0
	for first < len(times) && now.Sub(times[first]) >= time.Second {
		first++
	}
	return times[first:]
}
func (m *Model) videoFPSLabel() string {
	if m.active.Kind != media.Video && m.active.Kind != media.GIF {
		return ""
	}
	fps, capped := m.decodeFPS(m.active), ""
	if fps < m.videoFPS() {
		capped = " (file's rate)"
	}
	if !m.displayingActive || m.state != "Playing" {
		return fmt.Sprintf(" · %d FPS target%s · F rate", fps, capped)
	}
	if m.graphics != nil {
		return fmt.Sprintf(" · %d/%d FPS sent/target%s · F rate", m.graphics.FrameRate(), fps, capped)
	}
	return fmt.Sprintf(" · %d/%d FPS rendered/target%s · F rate", len(recentFrames(m.frameTimes, time.Now())), fps, capped)
}

// videoBox is the pixel box video frames are fitted in. A graphics terminal takes each
// frame as base64 text, so frames are no bigger than the pane or the bandwidth cap. When
// the terminal does not report its cell size, only the cap applies.
func (m *Model) videoBox() (int, int) {
	_, _, columns, rows := m.pictureArea()
	cellW, cellH := m.pdfCellSize()
	if columns < 1 || rows < 1 || cellW < 1 || cellH < 1 {
		return media.VideoBox(0, 0)
	}
	return media.VideoBox(columns*cellW, rows*cellH)
}
