package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lancekrogers/peep/internal/media"
	"github.com/lancekrogers/peep/internal/player"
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

// startingVideo is a video that has just been loaded: playing for the user, its player held.
func startingVideo(t *testing.T) *Model {
	m := videoModel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // No decoder or player runs here.
	m.ctx = ctx
	m.backend = &player.Player{}
	m.startState = "Playing"
	m.position = 0
	m.Update(loadedMsg{id: m.loadID, info: m.active})
	if !m.soundHeld || m.state != "Playing" || m.busy {
		t.Fatalf("a loaded video did not wait for its picture: holding %v, %s, busy %v", m.soundHeld, m.state, m.busy)
	}
	return m
}

func TestSoundWaitsForTheFirstFrame(t *testing.T) {
	m := startingVideo(t)
	m.Update(tickMsg(time.Now()))
	if !m.soundHeld || m.busy {
		t.Fatal("the player started without a picture")
	}
	m.Update(frameMsg{id: m.previewID, ok: true, frame: media.Frame{PNG: []byte("first")}})
	m.Update(tickMsg(time.Now()))
	if string(m.nativePNG) != "first" || m.soundHeld || !m.busy {
		t.Fatal("the first frame did not start the player")
	}
}

func TestSoundWaitsAgainAfterAJump(t *testing.T) {
	m := videoModel()
	m.backend = &player.Player{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m.ctx = ctx
	to := 40.0
	m.Update(controlMsg{seek: &to})
	if !m.soundHeld || m.position != 40 || string(m.nativePNG) != "current" {
		t.Fatal("a jump while playing did not wait for its picture")
	}
	m.state = "Paused"
	m.soundHeld = false
	m.Update(controlMsg{seek: &to})
	if m.soundHeld {
		t.Fatal("a jump while paused would start playback")
	}
}

func TestHeldPlayerNeverStaysSilentWithoutAPicture(t *testing.T) {
	for name, change := range map[string]func(*Model){
		"decoder gave up":    func(m *Model) { m.Update(frameMsg{id: m.previewID}) },
		"browsing elsewhere": func(m *Model) { m.displayingActive = false },
		"too slow":           func(m *Model) { m.soundHeldSince = time.Now().Add(-holdLimit) },
	} {
		m := startingVideo(t)
		change(m)
		m.Update(tickMsg(time.Now()))
		if m.soundHeld || !m.busy {
			t.Errorf("%s: the sound never started", name)
		}
	}
}

func TestPausingAHeldVideoKeepsItPaused(t *testing.T) {
	m := startingVideo(t)
	m.toggle()
	m.busy = false
	m.Update(frameMsg{id: m.previewID, ok: true, frame: media.Frame{PNG: []byte("first")}})
	m.Update(tickMsg(time.Now()))
	if m.state != "Paused" || m.busy || string(m.nativePNG) != "first" {
		t.Fatal("a pause before the first frame was undone by it")
	}
	m = startingVideo(t)
	m.toggle()
	m.busy = false
	if cmd := m.toggle(); cmd != nil || !m.soundHeld || m.state != "Playing" {
		t.Fatal("resuming before the first frame did not wait for it")
	}
	m.stop()
	if m.soundHeld || m.state != "Stopped" {
		t.Fatal("a stopped video still waits to play")
	}
}

func TestPlayingTheShownVideoKeepsItsStillUntilTheFirstFrame(t *testing.T) {
	m := videoModel()
	m.displayingActive = false
	m.queue = []string{"video.mp4", "other.mp4"}
	m.load(0)
	if string(m.nativePNG) != "current" {
		t.Fatal("the still vanished while its own video loads")
	}
	m.busy = false
	m.load(1)
	if m.nativePNG != nil {
		t.Fatal("another video started behind this one's still")
	}
}
