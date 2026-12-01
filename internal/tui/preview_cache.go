package tui

import (
	"container/list"
	"context"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/lancekrogers/peep/internal/browser"
	"github.com/lancekrogers/peep/internal/media"
)

// previewCacheBytes bounds the stills kept for instant switching.
const previewCacheBytes = 128 << 20

// A changed size or modification time makes a new key, so a rewritten file is
// decoded again rather than shown stale.
type previewKey struct {
	path           string
	size, modified int64
}

type cachedPreview struct {
	key  previewKey
	info media.Info
	png  []byte
}

type previewCache struct {
	used   int
	order  *list.List
	items  map[previewKey]*list.Element
	failed map[previewKey]bool
}

type prefetchMsg struct {
	key  previewKey
	info media.Info
	png  []byte
	err  error
}

func newPreviewCache() *previewCache {
	return &previewCache{order: list.New(), items: map[previewKey]*list.Element{}, failed: map[previewKey]bool{}}
}

func (c *previewCache) get(k previewKey) (cachedPreview, bool) {
	el, ok := c.items[k]
	if !ok {
		return cachedPreview{}, false
	}
	c.order.MoveToFront(el)
	return el.Value.(cachedPreview), true
}

func (c *previewCache) put(p cachedPreview) {
	if len(p.png) > previewCacheBytes {
		return
	}
	if el, ok := c.items[p.key]; ok {
		c.used -= len(el.Value.(cachedPreview).png)
		c.order.Remove(el)
	}
	c.items[p.key] = c.order.PushFront(p)
	c.used += len(p.png)
	for c.used > previewCacheBytes {
		oldest := c.order.Back()
		old := oldest.Value.(cachedPreview)
		c.order.Remove(oldest)
		delete(c.items, old.key)
		c.used -= len(old.png)
	}
}

func keyFor(e *browser.Entry) (previewKey, bool) {
	if e == nil || e.Dir || !e.Metadata || !isMedia(e.Kind) {
		return previewKey{}, false
	}
	return previewKey{e.Path, e.Size, e.Modified.UnixNano()}, true
}

func isMedia(kind media.Kind) bool {
	return kind == media.Image || kind == media.GIF || kind == media.Video || kind == media.Audio
}

// cachedSelection shows a prepared still for the selection, if there is one.
func (m *Model) cachedSelection(e *browser.Entry) bool {
	k, ok := keyFor(e)
	if !ok || m.graphics == nil || m.previews == nil {
		return false
	}
	hit, ok := m.previews.get(k)
	if !ok {
		return false
	}
	m.preview = hit.info
	m.nativePNG = hit.png
	m.nativeRevision++
	m.rows = nil
	m.previewLoading = false
	return true
}

// remember stores the still that just finished loading for the selection.
func (m *Model) remember(png []byte) {
	k, ok := keyFor(m.selected())
	if !ok || m.displayingActive || k.path != m.preview.Path {
		return
	}
	if m.previews == nil {
		m.previews = newPreviewCache()
	}
	m.previews.put(cachedPreview{k, m.preview, png})
}

// prefetchNeighbours prepares stills next to the selection, mostly in the
// direction of travel, one at a time so browsing stays responsive.
func (m *Model) prefetchNeighbours() tea.Cmd {
	if m.graphics == nil || m.prefetching || m.doc != nil {
		return nil
	}
	if m.previews == nil {
		m.previews = newPreviewCache()
	}
	dir := m.moveDir
	if dir == 0 {
		dir = 1
	}
	wanted, steps := []int{}, 0
	for i := m.cursor + dir; i >= 0 && i < len(m.entries) && len(wanted) < 3 && steps < 8; i += dir {
		steps++
		wanted = append(wanted, i)
	}
	if i := m.cursor - dir; i >= 0 && i < len(m.entries) {
		wanted = append(wanted, i)
	}
	for _, i := range wanted {
		k, ok := keyFor(&m.entries[i])
		if !ok || m.previews.failed[k] {
			continue
		}
		if _, cached := m.previews.items[k]; cached {
			continue
		}
		m.prefetching = true
		ctx, path, kind := m.ctx, k.path, m.entries[i].Kind
		return func() tea.Msg { return prefetch(ctx, k, path, kind) }
	}
	return nil
}

func prefetch(ctx context.Context, k previewKey, path string, kind media.Kind) prefetchMsg {
	info, err := media.Probe(ctx, path)
	if err != nil {
		return prefetchMsg{key: k, err: err}
	}
	var png []byte
	if info.HasVisual {
		png, err = media.PreviewPNG(ctx, path)
	}
	return prefetchMsg{key: k, info: info, png: png, err: err}
}

func (m *Model) prefetched(v prefetchMsg) tea.Cmd {
	m.prefetching = false
	if v.err != nil {
		m.previews.failed[v.key] = true
		return m.prefetchNeighbours()
	}
	m.previews.put(cachedPreview{v.key, v.info, v.png})
	// The selection may have reached this file while it was being prepared.
	if k, ok := keyFor(m.selected()); ok && k == v.key && m.previewLoading && !m.displayingActive {
		if m.previewCancel != nil {
			m.previewCancel()
		}
		m.previewID++
		m.cachedSelection(m.selected())
	}
	return m.prefetchNeighbours()
}
