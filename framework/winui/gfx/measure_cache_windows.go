package gfx

import (
	"strings"
	"sync"
)

const (
	measureCacheEntries = 256
	measureTextLimit    = 128 // bytes; bounds cached text and backing buffers to <= 32 KiB
)

// measureKey contains every input that can change a GDI text measurement:
// concrete font handles (including fallback), DPI, quality, the device context
// and the layout constraint (single line or wrap width). A FontSet-owned cache
// is reached through the concrete primary HFONT; cache data is never shared
// between windows and is discarded by FontSet.Close.
type measureKey struct {
	primary, fallback, dc uintptr
	width                 int32
	dpi                   int32
	quality               byte
	wrapped               bool
	text                  string
}

type measureSize struct{ width, height int32 }

type measureCache struct {
	entries map[measureKey]measureSize
	order   []measureKey
	next    int
}

func (c *measureCache) lookup(key measureKey) (measureSize, bool) {
	if c == nil || c.entries == nil {
		return measureSize{}, false
	}
	v, ok := c.entries[key]
	return v, ok
}

func (c *measureCache) store(key measureKey, v measureSize) {
	if c == nil {
		return
	}
	// Clone short strings so a cached slice never pins the backing storage of
	// a longer text buffer (for example a line slice from a text editor).
	key.text = strings.Clone(key.text)
	if c.entries == nil {
		c.entries = make(map[measureKey]measureSize, measureCacheEntries)
	}
	if len(c.order) < measureCacheEntries {
		c.order = append(c.order, key)
		c.entries[key] = v
		return
	}
	old := c.order[c.next]
	delete(c.entries, old)
	c.order[c.next] = key
	c.entries[key] = v
	c.next = (c.next + 1) % measureCacheEntries
}

// measureOwners routes an existing public Font value (two HFONTs) to the
// FontSet that owns those handles. Only per-window FontSet caches hold
// measurement entries; standalone CreateFont handles deliberately stay
// uncached.
var measureOwners sync.Map // uintptr -> *FontSet

func measureOwner(f Font) *FontSet {
	if f.Primary == 0 {
		return nil
	}
	if v, ok := measureOwners.Load(f.Primary); ok {
		return v.(*FontSet)
	}
	return nil
}

func (s *FontSet) registerFont(h uintptr) {
	if s != nil && h != 0 {
		measureOwners.Store(h, s)
	}
}

func (s *FontSet) unregisterFonts() {
	if s == nil {
		return
	}
	for _, h := range s.fonts {
		measureOwners.Delete(h)
	}
}

func (s *FontSet) measureKey(f Font, dc uintptr, text string, wrapped bool, width int32) measureKey {
	return measureKey{
		primary: f.Primary, fallback: f.Fallback, dc: dc,
		width: width, dpi: s.dpi, quality: s.quality,
		wrapped: wrapped, text: text,
	}
}
