package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lancekrogers/peep/internal/media"
	"github.com/lancekrogers/peep/internal/render"
)

func videoModel() *Model {
	m := imageModel()
	m.active = media.Info{Path: "video.mp4", Kind: media.Video, HasVisual: true}
	m.preview = m.active
	m.duration = 100
	m.displayingActive = true
	m.graphics = &render.KittyWriter{}
	m.nativePNG = []byte("current")
	m.firstFrameAt = time.Now()
	return m
}
func TestVideoSkipsStaleFramesAndHoldsFutureFrames(t *testing.T) {
	m := videoModel()
	m.position = 5
	for _, at := range []float64{1, 2, 4} {
		m.Update(frameMsg{id: m.previewID, ok: true, frame: media.Frame{Time: at, PNG: []byte("stale")}})
		if string(m.nativePNG) != "current" {
			t.Fatal("presented an overdue frame")
		}
	}
	m.Update(frameMsg{id: m.previewID, ok: true, frame: media.Frame{Time: 5.5, PNG: []byte("future")}})
	if m.pending == nil || string(m.nativePNG) != "current" {
		t.Fatal("future frame was not held")
	}
	m.position = 5.5
	m.Update(tickMsg(time.Now()))
	if m.pending != nil || string(m.nativePNG) != "future" {
		t.Fatal("due frame not presented")
	}
}
func TestVideoDropsPendingFrameAfterClockAdvances(t *testing.T) {
	m := videoModel()
	m.pending = &media.Frame{Time: 2, PNG: []byte("stale")}
	m.position = 4
	m.Update(tickMsg(time.Now()))
	if m.pending != nil || string(m.nativePNG) != "current" {
		t.Fatal("pending backlog was presented")
	}
}
func TestVideoResyncKeepsPictureAndInvalidatesOldDecoder(t *testing.T) {
	m := videoModel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m.ctx = ctx
	m.position = 10
	m.firstFrameAt = time.Now().Add(-3 * time.Second)
	id := m.previewID
	_, cmd := m.Update(frameMsg{id: id, ok: true, frame: media.Frame{Time: 1, PNG: []byte("stale")}})
	if cmd == nil || m.previewID == id || string(m.nativePNG) != "current" {
		t.Fatal("resync did not retain picture and replace decoder")
	}
	if m.previewCancel != nil {
		m.previewCancel()
	}
	m.Update(frameMsg{id: id, ok: true, frame: media.Frame{Time: 10, PNG: []byte("old decoder")}})
	if string(m.nativePNG) != "current" {
		t.Fatal("replaced decoder changed image")
	}
}
func TestVideoGivesFreshDecoderTimeToCatchUp(t *testing.T) {
	m := videoModel()
	m.firstFrameAt = time.Time{}
	m.state = "Playing"
	m.position = 10
	id := m.previewID
	m.Update(frameMsg{id: id, ok: true, frame: media.Frame{Time: 7, PNG: []byte("late first frame")}})
	m.Update(frameMsg{id: id, ok: true, frame: media.Frame{Time: 8, PNG: []byte("catching up")}})
	if m.previewID != id || string(m.nativePNG) != "current" {
		t.Fatal("restarted a decoder before it could catch up from its keyframe")
	}
}
func TestFPSControlsDoNotInterceptTextOrChangeAudio(t *testing.T) {
	m := videoModel()
	m.displayingActive = false
	m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("F")})
	if m.videoFPS() != 24 || !strings.Contains(m.videoFPSLabel(), "24 FPS target") {
		t.Fatal("FPS shortcut or label missing")
	}
	m.filtering = true
	m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("F")})
	if m.filter != "F" || m.videoFPS() != 24 {
		t.Fatal("FPS shortcut intercepted filter")
	}
	m.filtering = false
	m.active.Kind = media.Audio
	m.cycleVideoFPS()
	if m.videoFPS() != 24 || m.videoFPSLabel() != "" {
		t.Fatal("audio exposed video controls")
	}
	m.active.Kind = media.Video
	m.SetVideoFPS(60)
	m.cycleVideoFPS()
	if m.videoFPS() != 1 {
		t.Fatal("FPS choices do not wrap")
	}
}

func TestVideoRateIsCappedAtTheFileRate(t *testing.T) {
	m := videoModel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m.ctx = ctx
	m.active.FrameRate = 23.976
	m.preview = m.active
	m.SetVideoFPS(24)
	id := m.previewID
	m.cycleVideoFPS()
	if m.videoFPS() != 30 || m.decodeFPS(m.active) != 24 || m.previewID != id {
		t.Fatal("raising the target past the file's rate restarted the decoder")
	}
	if !strings.Contains(m.notice, "this file has 24") || !strings.Contains(m.videoFPSLabel(), "/24 FPS sent/target (file's rate)") {
		t.Fatalf("capped rate not explained: %q / %q", m.notice, m.videoFPSLabel())
	}
	m.SetVideoFPS(12)
	if m.decodeFPS(m.active) != 12 {
		t.Fatal("a target below the file's rate was changed")
	}
	m.active.FrameRate = 0
	m.SetVideoFPS(60)
	if m.decodeFPS(m.active) != 60 {
		t.Fatal("an unknown file rate capped the target")
	}
}

func TestPausedOrEndedVideoDoesNotReplayBacklog(t *testing.T) {
	for _, state := range []string{"Paused", "Ended"} {
		m := videoModel()
		m.state, m.position = state, 4
		m.Update(frameMsg{id: m.previewID, ok: true, frame: media.Frame{Time: 1, PNG: []byte("stale")}})
		m.pending = &media.Frame{Time: 2, PNG: []byte("stale")}
		m.Update(tickMsg(time.Now()))
		if m.pending != nil || string(m.nativePNG) != "current" {
			t.Fatalf("%s replayed a stale frame", state)
		}
	}
}
