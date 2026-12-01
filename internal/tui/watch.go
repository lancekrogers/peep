package tui

import (
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lancekrogers/peep/internal/browser"
)

// folderWatchInterval is how often the open folder is re-read for changes.
const folderWatchInterval = 1500 * time.Millisecond

type folderTickMsg struct{}
type folderCheckMsg struct {
	id      int
	entries []browser.Entry
	err     error
}

// watchFolder schedules the next check. Only one check is ever in flight: the
// next one is scheduled when the previous result arrives.
func watchFolder() tea.Cmd {
	return tea.Tick(folderWatchInterval, func(time.Time) tea.Msg { return folderTickMsg{} })
}

func (m *Model) checkFolder() tea.Cmd {
	if m.resultsMode || m.allEntries == nil {
		return watchFolder()
	}
	id, path, hidden := m.listID, m.dir, m.hidden
	return func() tea.Msg {
		entries, err := browser.Read(path, hidden, "")
		return folderCheckMsg{id, entries, err}
	}
}

// folderChanged applies a changed listing without moving the selection or
// restarting its preview, unless the selected entry is gone.
func (m *Model) folderChanged(v folderCheckMsg) tea.Cmd {
	if v.id != m.listID || v.err != nil || m.resultsMode || sameEntries(m.allEntries, v.entries) {
		return nil
	}
	selected := ""
	if e := m.selected(); e != nil {
		selected = e.Path
	}
	previous := m.cursor
	m.setEntries(v.entries)
	for i, e := range m.entries {
		if e.Path == selected {
			m.cursor = i
			return nil
		}
	}
	m.cursor = max(0, min(previous, len(m.entries)-1))
	return m.previewSelection()
}

func (m *Model) setEntries(entries []browser.Entry) {
	m.allEntries = entries
	m.entries = browser.Filter(entries, m.filter)
	m.sortEntries()
	if !m.resultsMode && m.filter == "" && filepath.Dir(m.dir) != m.dir {
		m.entries = append([]browser.Entry{{Path: filepath.Dir(m.dir), Name: "..", Dir: true}}, m.entries...)
	}
}

func sameEntries(a, b []browser.Entry) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]browser.Entry, len(a))
	for _, e := range a {
		seen[e.Path] = e
	}
	for _, e := range b {
		old, ok := seen[e.Path]
		if !ok || old.Dir != e.Dir || old.Kind != e.Kind || old.Size != e.Size || !old.Modified.Equal(e.Modified) {
			return false
		}
	}
	return true
}
