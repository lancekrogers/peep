package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func volumeModel(saved *[]float64) *Model {
	m := imageModel()
	m.volume = 70
	if saved != nil {
		m.SetVolumeSaver(func(v float64) { *saved = append(*saved, v) })
	}
	return m
}

func TestVolumeKeysSaveTheNewVolume(t *testing.T) {
	var saved []float64
	m := volumeModel(&saved)
	runeKey(m, "=")
	runeKey(m, "=")
	runeKey(m, "-")
	if m.volume != 75 {
		t.Fatalf("volume %v, want 75", m.volume)
	}
	want := []float64{75, 80, 75}
	if len(saved) != len(want) {
		t.Fatalf("saved %v, want %v", saved, want)
	}
	for i := range want {
		if saved[i] != want[i] {
			t.Fatalf("saved %v, want %v", saved, want)
		}
	}
}

func TestVolumeStaysBetweenZeroAndAHundred(t *testing.T) {
	var saved []float64
	m := volumeModel(&saved)
	for i := 0; i < 10; i++ {
		runeKey(m, "=")
	}
	if m.volume != 100 {
		t.Fatalf("volume %v, want 100", m.volume)
	}
	for _, v := range saved {
		if v > 100 {
			t.Fatalf("saved %v above 100", v)
		}
	}
	for i := 0; i < 30; i++ {
		runeKey(m, "-")
	}
	if m.volume != 0 {
		t.Fatalf("volume %v, want 0", m.volume)
	}
	for _, v := range saved {
		if v < 0 {
			t.Fatalf("saved %v below 0", v)
		}
	}
}

func TestMuteIsNotSaved(t *testing.T) {
	var saved []float64
	m := volumeModel(&saved)
	runeKey(m, "m")
	runeKey(m, "m")
	if len(saved) != 0 {
		t.Fatalf("mute saved %v", saved)
	}
	if m.volume != 70 {
		t.Fatalf("mute changed the volume to %v", m.volume)
	}
}

func TestVolumeKeysWorkWithoutASaver(t *testing.T) {
	m := volumeModel(nil)
	runeKey(m, "=")
	if m.volume != 75 {
		t.Fatalf("volume %v", m.volume)
	}
	m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("-")})
	if m.volume != 70 {
		t.Fatalf("volume %v", m.volume)
	}
}

func TestSetVolumeClamps(t *testing.T) {
	m := volumeModel(nil)
	for in, want := range map[float64]float64{100: 100, 0: 0, 42: 42, 150: 100, -5: 0} {
		m.SetVolume(in)
		if m.volume != want {
			t.Errorf("SetVolume(%v) gave %v, want %v", in, m.volume, want)
		}
	}
}

func TestSetVolumeDoesNotSave(t *testing.T) {
	var saved []float64
	m := volumeModel(&saved)
	m.SetVolume(40)
	if len(saved) != 0 {
		t.Fatalf("starting at a flag's volume must not save it, saved %v", saved)
	}
}
