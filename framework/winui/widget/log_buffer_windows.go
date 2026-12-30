package widget

import (
	"bytes"
	"strings"
	"sync"
	"unicode/utf8"
)

// BoundedLogConfig configures a BoundedLogSource. Non-positive values fall back
// to defaults except MaxBytes positive small budgets (useful for tight limits).
type BoundedLogConfig struct {
	// MaxLines caps retained complete lines (default 10000).
	MaxLines int
	// MaxBytes caps total UTF-8 bytes of retained lines PLUS current pending tail
	// bytes at all times (default 16 MiB).
	MaxBytes int64
	// MaxLineBytes caps a single stored line and the pending partial-line buffer
	// (default min(64 KiB, MaxBytes)); values above MaxBytes are clamped to MaxBytes.
	MaxLineBytes int
}

// BoundedLogStats is an atomic snapshot of bounded log capacity and loss counters.
type BoundedLogStats struct {
	Lines          int    // currently retained complete lines
	Bytes          int64  // retained complete line UTF-8 payload bytes
	PendingBytes   int    // bytes currently buffered in incomplete tail line
	EvictedLines   uint64 // cumulative complete lines evicted from head by caps
	EvictedBytes   uint64 // cumulative payload bytes of evicted head lines
	DroppedBytes   uint64 // cumulative input bytes dropped by per-line size truncation
	TruncatedLines uint64 // cumulative emitted lines truncated by per-line cap
	Generation     uint64 // increments on Reset(); never 0 after construction
	Revision       uint64 // bumps on any content/pending change
	BaseLineID     uint64 // LineID of row 0 (0 when empty)
	MaxLines       int
	MaxBytes       int64
	MaxLineBytes   int
}

type boundedLineSlot struct {
	id        uint64
	text      string
	bytes     int
	truncated bool
}

// BoundedLogSource is an optional bounded log source implementing LogSource
// (Len/At). It retains the newest lines subject to both MaxLines and MaxBytes
// (including incomplete pending bytes within MaxBytes). Per-line size cap bounds
// endless newline-free input; truncation cuts on UTF-8 boundaries, is observable
// via LineTruncated and DroppedBytes in Stats, and never shares chunk backings.
//
// Rules (documented in docs/LARGE_TEXT.md):
//   - '\n' terminates a line; a preceding '\r' is part of CRLF. A lone '\r' not
//     followed by '\n' also terminates a line. A trailing '\r' at chunk end emits
//     its line and defers swallowing a leading '\n' of the next chunk (so CRLF
//     split across chunks is identical to unsplit CRLF).
//   - Consecutive delimiters produce empty lines ("").
//   - Invalid UTF-8 bytes in stored lines are replaced with U+FFFD via
//     strings.ToValidUTF8, so every stored Line is valid UTF-8.
//   - A final line without trailing newline stays in bounded pending buffer until
//     a terminator, Flush(), or maxLineBytes overflow. Flush() commits a non-empty
//     (or truncated) pending tail and never adds a phantom line after a terminator.
//   - Line IDs are strictly increasing consecutive integers starting at 1, never
//     reused even across Reset(); Reset() increments Generation and clears rows.
//
// Safe for concurrent reads (RWMutex); appends are intended on the producer/UI thread.
type BoundedLogSource struct {
	mu sync.RWMutex

	maxLines     int
	maxBytes     int64
	maxLineBytes int

	ring  []boundedLineSlot
	head  int
	count int

	totalLineBytes int64
	nextLineID     uint64
	generation     uint64
	revision       uint64

	pending      []byte
	pendingCR    bool
	pendingTrunc bool

	evictedLines   uint64
	evictedBytes   uint64
	droppedBytes   uint64
	truncatedLines uint64
}

// NewBoundedLogSource constructs an empty bounded source with Generation 1.
func NewBoundedLogSource(cfg BoundedLogConfig) *BoundedLogSource {
	maxLines := cfg.MaxLines
	if maxLines <= 0 {
		maxLines = 10000
	}
	maxBytes := cfg.MaxBytes
	if maxBytes <= 0 {
		maxBytes = 16 << 20
	}
	maxLineBytes := cfg.MaxLineBytes
	if maxLineBytes <= 0 {
		maxLineBytes = 64 * 1024
	}
	if int64(maxLineBytes) > maxBytes {
		maxLineBytes = int(maxBytes)
	}
	if maxLineBytes < 1 {
		maxLineBytes = 1
	}
	initCap := min(maxLines, 64)
	return &BoundedLogSource{
		maxLines:     maxLines,
		maxBytes:     maxBytes,
		maxLineBytes: maxLineBytes,
		ring:         make([]boundedLineSlot, initCap),
		nextLineID:   1,
		generation:   1,
		pending:      make([]byte, 0, min(maxLineBytes, 4096)),
	}
}

func indexCRorLF(p []byte) int {
	// IndexAny for ASCII control set is SIMD/byte-set optimized in stdlib.
	return bytes.IndexAny(p, "\r\n")
}

// AppendLine appends one explicit complete line immediately (including an empty
// line), independently of streaming pending bytes. Input is capped to
// MaxLineBytes at a UTF-8 boundary and sanitized to valid UTF-8.
func (b *BoundedLogSource) AppendLine(line string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	kept, dropped := capRawLinePrefix(line, b.maxLineBytes)
	txt := strings.ToValidUTF8(kept, "\uFFFD")
	var extraDrop uint64
	txt, extraDrop = capValidUTF8String(txt, b.maxLineBytes)
	dropped += extraDrop
	b.droppedBytes += dropped
	// Own the bytes even when line is a short substring of a large caller buffer.
	b.insertLineLocked(strings.Clone(txt), dropped > 0)
	for b.count > 0 && b.totalLineBytes+int64(len(b.pending)) > b.maxBytes {
		b.evictOldestLocked()
	}
	b.revision++
}

func capRawLinePrefix(s string, maxBytes int) (kept string, dropped uint64) {
	if len(s) <= maxBytes {
		return s, 0
	}
	keep := maxBytes
	for keep > 0 && !utf8.RuneStart(s[keep]) {
		keep--
	}
	// Note: s[keep] with keep < len(s) is rune start; prefix s[:keep] ends before s[keep].
	return s[:keep], uint64(len(s) - keep)
}

func capValidUTF8String(s string, maxBytes int) (string, uint64) {
	if len(s) <= maxBytes {
		return s, 0
	}
	n := len(s)
	for n > maxBytes {
		_, sz := utf8.DecodeLastRuneInString(s[:n])
		if sz <= 0 {
			sz = 1
		}
		n -= sz
	}
	return s[:n], uint64(len(s) - n)
}

func (b *BoundedLogSource) appendPending(seg []byte) {
	if len(seg) == 0 {
		return
	}
	if b.pendingTrunc {
		b.droppedBytes += uint64(len(seg))
		return
	}
	take := min(len(seg), b.maxLineBytes-len(b.pending))
	b.pending = append(b.pending, seg[:take]...)
	if take == len(seg) {
		return
	}
	b.pendingTrunc = true
	b.droppedBytes += uint64(len(seg) - take)
	// Inspect the combined prefix, not just the last chunk. Once a
	// truncated rune is removed no subsequent chunk may refill its slot.
	if !utf8.RuneStart(seg[take]) && len(b.pending) > 0 {
		pos := len(b.pending) - 1
		for pos > 0 && !utf8.RuneStart(b.pending[pos]) {
			pos--
		}
		if !utf8.FullRune(b.pending[pos:]) {
			b.droppedBytes += uint64(len(b.pending) - pos)
			b.pending = b.pending[:pos]
		}
	}
}

func (b *BoundedLogSource) evictOldestLocked() {
	if b.count == 0 || len(b.ring) == 0 {
		return
	}
	s := b.ring[b.head]
	b.ring[b.head] = boundedLineSlot{} // drop string reference promptly
	b.head = (b.head + 1) % len(b.ring)
	b.count--
	b.totalLineBytes -= int64(s.bytes)
	b.evictedLines++
	b.evictedBytes += uint64(s.bytes)
}

func (b *BoundedLogSource) growRingLocked() {
	if b.count < len(b.ring) || b.count >= b.maxLines {
		return
	}
	newCap := len(b.ring) * 2
	if newCap < 16 {
		newCap = 16
	}
	newCap = min(newCap, b.maxLines)
	nr := make([]boundedLineSlot, newCap)
	for k := 0; k < b.count; k++ {
		nr[k] = b.ring[(b.head+k)%len(b.ring)]
	}
	b.ring = nr
	b.head = 0
}

func (b *BoundedLogSource) insertLineLocked(txt string, trunc bool) {
	lineBytes := int64(len(txt))
	if lineBytes > b.maxBytes {
		// Defensive: truncate again to guarantee total byte budget.
		var extra uint64
		txt, extra = capValidUTF8String(txt, int(b.maxBytes))
		lineBytes = int64(len(txt))
		b.droppedBytes += extra
		trunc = true
	}
	// Evict oldest lines until both line count and total byte caps have room.
	for b.count > 0 && (b.count >= b.maxLines || b.totalLineBytes+lineBytes > b.maxBytes) {
		b.evictOldestLocked()
	}
	b.growRingLocked()
	if b.count >= len(b.ring) || b.count >= b.maxLines {
		// Guard against inserting over cap (maxLines >= 1 always).
		return
	}
	id := b.nextLineID
	b.nextLineID++
	idx := (b.head + b.count) % len(b.ring)
	b.ring[idx] = boundedLineSlot{id: id, text: txt, bytes: len(txt), truncated: trunc}
	b.count++
	b.totalLineBytes += lineBytes
	if trunc {
		b.truncatedLines++
	}
}

func (b *BoundedLogSource) emitLineLocked(allowEmpty bool) {
	if !allowEmpty && len(b.pending) == 0 && !b.pendingTrunc {
		return
	}
	// Copy exact pending bytes into a fresh string (never retains chunk array).
	txt := strings.ToValidUTF8(string(b.pending), "\uFFFD")
	if int64(len(txt)) > b.maxBytes || len(txt) > b.maxLineBytes {
		limit := b.maxLineBytes
		if int64(limit) > b.maxBytes {
			limit = int(b.maxBytes)
		}
		var extra uint64
		txt, extra = capValidUTF8String(txt, limit)
		b.droppedBytes += extra
		b.pendingTrunc = true
	}
	trunc := b.pendingTrunc
	b.pending = b.pending[:0]
	b.pendingTrunc = false
	b.insertLineLocked(txt, trunc)
	b.revision++
}

// AppendChunk feeds streaming bytes. Complete lines are emitted immediately;
// partial tail stays bounded in MaxLineBytes (and total MaxBytes budget) until
// a terminator, next chunk or Flush(). Newline-free input can never grow memory
// without bound; dropped excess bytes are accumulated into Stats().DroppedBytes.
func (b *BoundedLogSource) AppendChunk(data []byte) {
	if b == nil || len(data) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	pos := 0
	for pos < len(data) {
		if b.pendingCR {
			b.pendingCR = false
			if data[pos] == '\n' {
				pos++
				continue // swallow LF of CRLF split across chunks
			}
		}
		idx := indexCRorLF(data[pos:])
		if idx < 0 {
			b.appendPending(data[pos:])
			pos = len(data)
			break
		}
		c := data[pos+idx]
		b.appendPending(data[pos : pos+idx])
		if c == '\r' {
			b.emitLineLocked(true)
			b.revision++
			if pos+idx+1 < len(data) {
				if data[pos+idx+1] == '\n' {
					pos += idx + 2 // CRLF in same chunk
				} else {
					pos += idx + 1 // lone CR in same chunk
				}
			} else {
				b.pendingCR = true // trailing CR: swallow leading LF next chunk
				pos = len(data)
			}
		} else { // '\n' (any preceding CR was consumed in the CR branch)
			b.emitLineLocked(true)
			pos += idx + 1
		}
	}
	// Enforce total byte budget inclusive of pending partial line by evicting old lines.
	for b.count > 0 && b.totalLineBytes+int64(len(b.pending)) > b.maxBytes {
		b.evictOldestLocked()
	}
	b.revision++
}

// Flush commits a non-empty (or truncated) incomplete tail line and clears CR
// lookahead state. Safe to call at end of a batch or stream.
func (b *BoundedLogSource) Flush() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pendingCR = false
	b.emitLineLocked(false)
	b.revision++
}

// Reset clears retained lines and pending tail, increments Generation, and keeps
// line IDs monotonic (never reuses prior line IDs).
func (b *BoundedLogSource) Reset() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.ring)
	b.head = 0
	b.count = 0
	b.totalLineBytes = 0
	b.pending = b.pending[:0]
	b.pendingCR = false
	b.pendingTrunc = false
	b.generation++
	b.revision++
}

// Len implements LogSource.
func (b *BoundedLogSource) Len() int {
	if b == nil {
		return 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.count
}

// At implements LogSource. Returns LogInfo level (bounded source stores plain lines).
func (b *BoundedLogSource) At(index int) LogEntry {
	if b == nil {
		return LogEntry{}
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	if index < 0 || index >= b.count {
		return LogEntry{}
	}
	s := b.ring[(b.head+index)%len(b.ring)]
	return LogEntry{Level: LogInfo, Text: s.text}
}

// LineID returns the monotonic stable ID of row index (0 when out of range).
func (b *BoundedLogSource) LineID(index int) uint64 {
	if b == nil {
		return 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	if index < 0 || index >= b.count {
		return 0
	}
	return b.ring[(b.head+index)%len(b.ring)].id
}

// BaseLineID returns the LineID of row 0 (0 when empty).
func (b *BoundedLogSource) BaseLineID() uint64 {
	return b.LineID(0)
}

// IndexOfLineID returns the current row index of stable line ID id in O(1).
// ok is false when id was evicted, not yet emitted or from a prior epoch.
func (b *BoundedLogSource) IndexOfLineID(id uint64) (int, bool) {
	if b == nil || id == 0 {
		return 0, false
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.count == 0 {
		return 0, false
	}
	baseID := b.ring[b.head].id
	if id < baseID || id-baseID >= uint64(b.count) {
		return 0, false
	}
	idx := int(id - baseID)
	if b.ring[(b.head+idx)%len(b.ring)].id != id {
		return 0, false
	}
	return idx, true
}

// Generation returns the source generation (increments on Reset).
func (b *BoundedLogSource) Generation() uint64 {
	if b == nil {
		return 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.generation
}

// Revision returns a counter bumped on content/pending changes.
func (b *BoundedLogSource) Revision() uint64 {
	if b == nil {
		return 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.revision
}

// LineTruncated reports whether retained row index was size-truncated.
func (b *BoundedLogSource) LineTruncated(index int) bool {
	if b == nil {
		return false
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	if index < 0 || index >= b.count {
		return false
	}
	return b.ring[(b.head+index)%len(b.ring)].truncated
}

// Stats returns capacity, byte usage, eviction and truncation counters.
func (b *BoundedLogSource) Stats() BoundedLogStats {
	if b == nil {
		return BoundedLogStats{}
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	baseID := uint64(0)
	if b.count > 0 {
		baseID = b.ring[b.head].id
	}
	return BoundedLogStats{
		Lines:          b.count,
		Bytes:          b.totalLineBytes,
		PendingBytes:   len(b.pending),
		EvictedLines:   b.evictedLines,
		EvictedBytes:   b.evictedBytes,
		DroppedBytes:   b.droppedBytes,
		TruncatedLines: b.truncatedLines,
		Generation:     b.generation,
		Revision:       b.revision,
		BaseLineID:     baseID,
		MaxLines:       b.maxLines,
		MaxBytes:       b.maxBytes,
		MaxLineBytes:   b.maxLineBytes,
	}
}

// SnapshotBatch returns fresh owned slices of line strings and line IDs for
// rows [start, start+maxCount), plus current generation. Strings are immutable
// and independent of subsequent ring eviction; the returned slices are owned by
// the caller and safe for worker goroutines (no mutable source or UI refs inside).
func (b *BoundedLogSource) SnapshotBatch(start, maxCount int) (texts []string, ids []uint64, gen uint64) {
	if b == nil || maxCount <= 0 {
		return nil, nil, 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	if start < 0 {
		start = 0
	}
	end := start + min(maxCount, b.count-start)
	if start >= b.count || end <= start {
		return nil, nil, b.generation
	}
	n := end - start
	texts = make([]string, n)
	ids = make([]uint64, n)
	for k := 0; k < n; k++ {
		s := b.ring[(b.head+start+k)%len(b.ring)]
		texts[k] = s.text
		ids[k] = s.id
	}
	return texts, ids, b.generation
}

// snapshotAfter returns fresh owned slices of up to maxCount rows with LineID
// strictly greater than afterID (starting at first retained row when afterID
// already evicted or 0). Returned slices and string headers are immutable and
// independent of later ring eviction; gen is the generation in the same lock.
func (b *BoundedLogSource) snapshotAfter(afterID uint64, maxCount int) (texts []string, ids []uint64, firstRow int, gen uint64) {
	if b == nil || maxCount <= 0 {
		return nil, nil, 0, 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	start := 0
	if b.count > 0 && afterID > 0 {
		baseID := b.ring[b.head].id
		if afterID >= baseID {
			rel := afterID - baseID + 1 // number of retained rows to skip
			if rel >= uint64(b.count) {
				return nil, nil, b.count, b.generation
			}
			start = int(rel)
		}
	}
	end := min(b.count, start+maxCount)
	if end <= start {
		return nil, nil, start, b.generation
	}
	n := end - start
	texts = make([]string, n)
	ids = make([]uint64, n)
	for k := 0; k < n; k++ {
		s := b.ring[(b.head+start+k)%len(b.ring)]
		texts[k] = s.text
		ids[k] = s.id
	}
	return texts, ids, start, b.generation
}

// snapshotFromLineID returns fresh owned slices of up to maxCount rows with
// LineID >= id (clamped to first retained row when id < BaseLineID), plus the
// current row index of texts[0] and generation. Strings are immutable and
// independent of later eviction.
func (b *BoundedLogSource) snapshotFromLineID(id uint64, maxCount int) (texts []string, ids []uint64, firstRow int, gen uint64) {
	if b == nil || maxCount <= 0 {
		return nil, nil, 0, 0
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	start := 0
	if b.count == 0 {
		return nil, nil, 0, b.generation
	}
	baseID := b.ring[b.head].id
	if id >= baseID {
		rel := id - baseID
		if rel >= uint64(b.count) {
			return nil, nil, b.count, b.generation
		}
		start = int(rel)
	}
	end := min(b.count, start+maxCount)
	if end <= start {
		return nil, nil, start, b.generation
	}
	n := end - start
	texts = make([]string, n)
	ids = make([]uint64, n)
	for k := 0; k < n; k++ {
		s := b.ring[(b.head+start+k)%len(b.ring)]
		texts[k] = s.text
		ids[k] = s.id
	}
	return texts, ids, start, b.generation
}
