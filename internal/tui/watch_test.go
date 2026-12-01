package tui

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lancekrogers/peep/internal/browser"
)

func folderModel(t *testing.T, names ...string) (*Model, string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := &Model{ctx: context.Background(), dir: dir, width: 100, height: 30, state: "Empty", speed: 1, index: -1, history: map[string]string{}, last: time.Now()}
	entries, err := browser.Read(dir, false, "")
	if err != nil {
		t.Fatal(err)
	}
	m.Update(listMsg{id: m.listID, entries: entries})
	return m, dir
}

func checkNow(t *testing.T, m *Model) tea.Cmd {
	t.Helper()
	_, cmd := m.Update(folderTickMsg{})
	msg := cmd()
	check, ok := msg.(folderCheckMsg)
	if !ok {
		t.Fatalf("expected a folder check, got %T", msg)
	}
	return m.folderChanged(check)
}

func names(m *Model) []string {
	out := []string{}
	for _, e := range m.entries {
		out = append(out, e.Name)
	}
	return out
}

func TestFolderShowsAddedFilesAndKeepsSelection(t *testing.T) {
	m, dir := folderModel(t, "b.txt", "d.txt")
	m.cursor = 2 // d.txt, after ".."
	preview := m.previewID
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "c.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if cmd := checkNow(t, m); cmd != nil {
		t.Fatal("a refresh that kept the selection restarted its preview")
	}
	if got := names(m); len(got) != 5 || got[1] != "a.txt" || got[3] != "c.txt" {
		t.Fatalf("added files missing: %v", got)
	}
	if m.selected().Name != "d.txt" || m.previewID != preview {
		t.Fatalf("selection moved to %q", m.selected().Name)
	}
}

func TestFolderUnchangedLeavesListingAlone(t *testing.T) {
	m, _ := folderModel(t, "a.txt")
	before := &m.entries[0]
	if cmd := checkNow(t, m); cmd != nil || &m.entries[0] != before {
		t.Fatal("an unchanged folder was reapplied")
	}
}

func TestFolderRemovedSelectionMovesToNeighbour(t *testing.T) {
	m, dir := folderModel(t, "a.txt", "b.txt", "c.txt")
	m.cursor = 2 // b.txt
	preview := m.previewID
	if err := os.Remove(filepath.Join(dir, "b.txt")); err != nil {
		t.Fatal(err)
	}
	checkNow(t, m)
	if m.selected().Name != "c.txt" || m.previewID == preview {
		t.Fatalf("selection after removal: %q, preview restarted=%v", m.selected().Name, m.previewID != preview)
	}
}

func TestFolderCheckFromAnotherFolderIsIgnored(t *testing.T) {
	m, dir := folderModel(t, "a.txt")
	_, cmd := m.Update(folderTickMsg{})
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	check := cmd().(folderCheckMsg)
	m.readDir() // navigation started a fresh listing
	if m.folderChanged(check); len(m.entries) != 2 {
		t.Fatalf("stale folder check was applied: %v", names(m))
	}
}

func TestFolderCheckRespectsFilter(t *testing.T) {
	m, dir := folderModel(t, "song.mp4")
	m.filter = "*.mp4"
	m.setEntries(m.allEntries)
	for _, name := range []string{"take.mp4", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	checkNow(t, m)
	if got := names(m); len(got) != 2 || got[0] != "song.mp4" || got[1] != "take.mp4" {
		t.Fatalf("filtered refresh: %v", got)
	}
}
