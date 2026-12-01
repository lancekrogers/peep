package tui

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lancekrogers/peep/internal/browser"
	"github.com/lancekrogers/peep/internal/media"
	"github.com/lancekrogers/peep/internal/render"
)

func galleryModel(names ...string) *Model {
	m := &Model{ctx: context.Background(), dir: "/gallery", width: 100, height: 30, state: "Empty", speed: 1, index: -1, history: map[string]string{}, last: time.Now(), graphics: &render.KittyWriter{}}
	for i, name := range names {
		kind := media.Image
		switch {
		case name == "notes.txt":
			kind = ""
		case name == "folder":
			kind = ""
		}
		m.entries = append(m.entries, browser.Entry{Path: "/gallery/" + name, Name: name, Dir: name == "folder", Kind: kind, Metadata: true, Size: int64(100 + i), Modified: time.Unix(1700000000, 0)})
	}
	return m
}

func settle(m *Model, png string) tea.Cmd {
	_, cmd := m.Update(nativeMsg{id: m.previewID, png: []byte(png)})
	return cmd
}

func TestSwitchingKeepsPictureUntilNextIsReady(t *testing.T) {
	m := galleryModel("a.jpg", "b.jpg")
	m.previewSelection()
	settle(m, "a")
	m.cursor = 1
	if cmd := m.previewSelection(); cmd == nil {
		t.Fatal("uncached image did not start loading")
	}
	if string(m.nativePNG) != "a" || m.preview.Path != "/gallery/b.jpg" {
		t.Fatalf("picture blanked while loading: %q for %s", m.nativePNG, m.preview.Path)
	}
	settle(m, "b")
	if string(m.nativePNG) != "b" {
		t.Fatal("next picture not shown")
	}
}

func TestReturningToAFileShowsItsCachedPictureAtOnce(t *testing.T) {
	m := galleryModel("a.jpg", "b.jpg")
	m.previewSelection()
	settle(m, "a")
	m.cursor = 1
	m.previewSelection()
	settle(m, "b")
	m.cursor = 0
	m.previewSelection()
	if string(m.nativePNG) != "a" || m.previewLoading {
		t.Fatalf("cached picture not shown immediately: %q loading=%v", m.nativePNG, m.previewLoading)
	}
	m.entries[0].Modified = m.entries[0].Modified.Add(time.Second)
	m.cursor = 1
	m.previewSelection()
	m.cursor = 0
	m.previewSelection()
	if !m.previewLoading {
		t.Fatal("a rewritten file reused its old picture")
	}
}

func TestFoldersDocumentsAndErrorsClearThePicture(t *testing.T) {
	m := galleryModel("a.jpg", "folder", "notes.txt")
	m.previewSelection()
	settle(m, "a")
	m.cursor = 1
	m.previewSelection()
	if m.nativePNG != nil {
		t.Fatal("folder kept the previous picture")
	}
	m.cursor = 0
	m.previewSelection()
	m.Update(nativeMsg{id: m.previewID, err: errors.New("broken")})
	if m.nativePNG != nil || m.previewError == "" {
		t.Fatal("failed preview kept another file's picture")
	}
}

func TestPrefetchLooksAheadInTheDirectionOfTravel(t *testing.T) {
	m := galleryModel("a.jpg", "b.jpg", "c.jpg", "d.jpg", "e.jpg")
	m.cursor = 2
	m.previewSelection()
	m.cursor = 1
	m.previewSelection()
	cmd := settle(m, "b")
	if cmd == nil || !m.prefetching {
		t.Fatal("no prefetch after the picture settled")
	}
	if msg := cmd(); msg.(prefetchMsg).key.path != "/gallery/a.jpg" {
		t.Fatalf("moving up should prepare the file above first, got %s", msg.(prefetchMsg).key.path)
	}
}

func TestPrefetchedPictureAnswersAWaitingSelection(t *testing.T) {
	m := galleryModel("a.jpg", "b.jpg")
	m.previewSelection()
	settle(m, "a")
	m.cursor = 1
	m.previewSelection()
	k, _ := keyFor(m.selected())
	m.prefetching = true
	m.Update(prefetchMsg{key: k, info: media.Info{Path: k.path, Kind: media.Image, HasVisual: true}, png: []byte("b")})
	if string(m.nativePNG) != "b" || m.previewLoading {
		t.Fatal("prefetched picture was not used for the waiting selection")
	}
}

func TestPreviewCacheEvictsLeastRecentlyUsed(t *testing.T) {
	c := newPreviewCache()
	big := make([]byte, previewCacheBytes/2)
	c.put(cachedPreview{key: previewKey{path: "a"}, png: big})
	c.put(cachedPreview{key: previewKey{path: "b"}, png: big})
	c.get(previewKey{path: "a"})
	c.put(cachedPreview{key: previewKey{path: "c"}, png: big})
	if _, ok := c.get(previewKey{path: "b"}); ok {
		t.Fatal("least recently used still cached")
	}
	if _, ok := c.get(previewKey{path: "a"}); !ok || c.used > previewCacheBytes {
		t.Fatalf("recently used evicted or budget exceeded: %d", c.used)
	}
}

func TestWheelStepsThroughTheList(t *testing.T) {
	m := galleryModel("a.jpg", "b.jpg", "c.jpg")
	l := m.layout()
	m.mouse(tea.MouseMsg{X: 2, Y: 4, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	if m.cursor != 1 {
		t.Fatalf("wheel over the list: cursor %d", m.cursor)
	}
	if l.preview > 0 {
		m.mouse(tea.MouseMsg{X: l.files + 3, Y: 4, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
		if m.cursor != 2 {
			t.Fatalf("wheel over a picture: cursor %d", m.cursor)
		}
	}
	before := m.cursor
	m.mouse(tea.MouseMsg{X: 2, Y: 4, Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})
	if m.cursor != before-1 {
		t.Fatalf("wheel up: cursor %d", m.cursor)
	}
	m.mouse(tea.MouseMsg{X: 2, Y: 0, Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})
	if m.cursor != before-1 {
		t.Fatalf("wheel outside the body moved the cursor to %d", m.cursor)
	}
}
