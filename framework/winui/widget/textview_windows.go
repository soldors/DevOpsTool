package widget

import (
	"context"
	"errors"
	"io"
	"math"
	"reflect"
	"unicode/utf8"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// DefaultShortCopyMaxBytes is the default maximum UTF-8 byte size for bounded
// in-memory selection copy (256 KiB). WriteSelectionTo streams without a total cap.
const DefaultShortCopyMaxBytes int64 = 256 * 1024

// SelectionWriteOptions controls chunked selection streaming.
type SelectionWriteOptions struct {
	// ChunkBytes caps each Write call payload size (default 32 KiB; minimum 1).
	// A single large line is sliced into bounded chunks via one reusable buffer.
	ChunkBytes int
}

func normalizeWriteChunkBytes(n int) int {
	if n <= 0 {
		return 32 * 1024
	}
	return n
}

// WriteSelectionTo streams rows [startRow, endRow] (ordered internally, clamped
// to [0, src.Len()-1]) joined with '\n' to dst in bounded chunks. It handles short
// writes by continuing to write remaining bytes, returns io.ErrShortWrite on
// zero-progress nil-error writes, stops immediately on the first write error
// (returning bytes accepted so far) and checks ctx cancellation before each line
// and chunk write. Memory use is O(ChunkBytes), independent of selection size.
func WriteSelectionTo(ctx context.Context, dst io.Writer, src LogSource, startRow, endRow int, opt SelectionWriteOptions) (written int64, err error) {
	if dst == nil {
		return 0, errors.New("winui: nil selection destination writer")
	}
	if src == nil {
		return 0, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	n := src.Len()
	lo, hi := min(startRow, endRow), max(startRow, endRow)
	lo, hi = max(0, lo), min(n-1, hi)
	if n <= 0 || lo > hi {
		return 0, nil
	}
	chunk := normalizeWriteChunkBytes(opt.ChunkBytes)
	buf := make([]byte, chunk)
	newline := []byte{'\n'}
	writeAll := func(p []byte) error {
		for len(p) > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			nw, werr := dst.Write(p)
			if nw < 0 || nw > len(p) {
				return io.ErrShortWrite
			}
			written += int64(nw)
			p = p[nw:]
			if werr != nil {
				return werr
			}
			if nw == 0 {
				return io.ErrShortWrite // never spin on zero-progress writer
			}
		}
		return nil
	}
	for r := lo; r <= hi; r++ {
		if err := ctx.Err(); err != nil {
			return written, err
		}
		if r > lo {
			if err := writeAll(newline); err != nil {
				return written, err
			}
		}
		line := src.At(r).Text
		for off := 0; off < len(line); {
			end := off + min(len(line)-off, chunk)
			copy(buf, line[off:end])
			if err := writeAll(buf[:end-off]); err != nil {
				return written, err
			}
			off = end
		}
	}
	return written, nil
}

// selectedTextBounded joins selected rows like LogView.SelectedText but never
// allocates beyond maxBytes; truncation stops on a UTF-8 rune boundary.
func selectedTextBounded(src LogSource, startRow, endRow int, maxBytes int64) (string, bool) {
	if src == nil || maxBytes <= 0 {
		return "", false
	}
	n := src.Len()
	lo, hi := min(startRow, endRow), max(startRow, endRow)
	lo, hi = max(0, lo), min(n-1, hi)
	if n <= 0 || lo > hi {
		return "", false
	}
	capHint := int(min(maxBytes, 64*1024))
	buf := make([]byte, 0, capHint)
	appendStr := func(s string) bool {
		if len(s) == 0 {
			return true
		}
		room := int(min(maxBytes-int64(len(buf)), int64(math.MaxInt)))
		if room <= 0 {
			return false
		}
		if len(s) <= room {
			buf = append(buf, s...) // built-in append([]byte, string...) copies bytes without temp slice
			return true
		}
		take := room
		for take > 0 && take < len(s) && !utf8.RuneStart(s[take]) {
			take--
		}
		buf = append(buf, s[:take]...)
		return false
	}
	for r := lo; r <= hi; r++ {
		if int64(len(buf)) >= maxBytes {
			return string(buf), true
		}
		if r > lo {
			if int64(len(buf))+1 > maxBytes {
				return string(buf), true
			}
			buf = append(buf, '\n')
		}
		if !appendStr(src.At(r).Text) {
			return string(buf), true
		}
	}
	return string(buf), false
}

// findLineWindow computes a visible byte slice [startByte, endByte) and startPx
// (pixel width from line start to startByte) covering pixel window [offsetX, offsetX+viewW).
// Pure Go rune-class arithmetic: no MeasureText, no lowercase or UTF-16 conversion,
// and no allocations. hintByte/hintPx is optional cached start position from a
// prior frame to skip prefix rescan on small horizontal scroll steps.
// Tabs advance 4*cellW; CJK runes advance cjkW; other runes advance cellW.
func findLineWindow(line string, offsetX, viewW int32, cellW, cjkW int32, hintByte int, hintPx int32) (startByte, endByte int, startPx int32) {
	if line == "" || viewW <= 0 {
		return 0, 0, 0
	}
	if offsetX < 0 {
		offsetX = 0
	}
	if cellW <= 0 {
		cellW = 1
	}
	if cjkW <= 0 {
		cjkW = cellW * 2
	}
	runeW := func(r rune) int32 {
		if r == '\t' {
			return cellW * 4
		}
		if gfx.IsCJKRune(r) {
			return cjkW
		}
		return cellW
	}

	pos := 0
	px := int32(0)
	if hintByte > 0 && hintByte < len(line) && hintPx >= 0 && hintPx <= offsetX && utf8.RuneStart(line[hintByte]) {
		pos, px = hintByte, hintPx
	}
	for pos < len(line) {
		r, sz := utf8.DecodeRuneInString(line[pos:])
		if sz <= 0 {
			sz = 1
		}
		nw := runeW(r)
		if nw > offsetX-px { // rune overlaps left viewport edge -> keep whole rune
			break
		}
		px += nw
		pos += sz
	}
	startByte, startPx = pos, px
	for pos < len(line) && int64(px) < int64(offsetX)+int64(viewW) {
		r, sz := utf8.DecodeRuneInString(line[pos:])
		if sz <= 0 {
			sz = 1
		}
		px = int32(min(int64(math.MaxInt32), int64(px)+int64(runeW(r))))
		pos += sz
	}
	return startByte, pos, startPx
}

// TextView is a read-only, monospaced, non-wrapping text view for large text and
// logs backed by LogSource (or *BoundedLogSource). Zero value is usable.
//
// Geometry and follow: Offset is top visible row index, OffsetX is horizontal
// pixel scroll (>= 0), Follow pins bottom on tail growth and is cleared when the
// user scrolls up. Selection is by current row indices with internal stable line
// ID anchoring on sources exposing LineID: after head eviction the closed ID
// interval is intersected with the retained ID interval (shrinking selection or
// clearing it when empty, never selecting wrong rows). Draw reads only visible
// rows (via ListRange) and draws/measures only bounded visible byte slices.
type TextView struct {
	Offset     int
	OffsetX    int32
	Follow     bool
	ShowLineNo bool
	Anchor     int
	Active     int

	bar      ScrollBar
	barID    host.WidgetID
	hbarID   host.WidgetID
	hThumb   int32
	hThumbW  int32
	hTrackL  int32
	hTrackR  int32
	hTravel  int32
	hMaxOff  int32
	hMaxRowW int32
	hGrab    int32
	view     gfx.Rect
	visible  int
	count    int
	wheel    int
	hits     map[host.WidgetID]textHit
	selected bool

	selByID  bool
	selIDMin uint64
	selIDMax uint64

	lastSrc    LogSource
	lastGen    uint64
	lastBaseID uint64
	srcEpoch   uint64

	charW      int32
	cjkW       int32
	visMatches map[int][]LineMatch

	hintOffset int
	hintByte   []int
	hintPx     []int32

	search   textSearchController
	position matchPosition

	wrap          bool
	wrapTopByte   int
	wrapHistory   []wrapAnchor
	charMode      bool
	charSel       charSelection
	visuals       []textVisual
	lastWrapBytes int
	wrapWidth     int32
	dragGutter    bool
	dragGutterRow int
	wrapSavedRow  int
	wrapSavedOK   bool
}

type wrapAnchor struct{ row, byte int }

// ViewRect returns the text viewport rectangle (excluding scrollbars) from last Draw.
func (v *TextView) ViewRect() gfx.Rect {
	if v == nil {
		return gfx.Rect{}
	}
	return v.view
}

// VisibleRows returns visible row capacity from last Draw.
func (v *TextView) VisibleRows() int {
	if v == nil {
		return 0
	}
	return v.visible
}

func (v *TextView) ensureInternal() {
	if v.hits == nil {
		v.hits = make(map[host.WidgetID]textHit, 64)
	}
	if v.visMatches == nil {
		v.visMatches = make(map[int][]LineMatch, 64)
	}
	if v.charW <= 0 {
		v.charW = 8
	}
	if v.cjkW <= 0 {
		v.cjkW = 16
	}
	v.search.ensureDefaults()
}

func (v *TextView) maxOffset() int {
	if v.wrap {
		return max(0, v.count-1)
	}
	return max(0, v.count-v.visible)
}

func (v *TextView) clampOffset() {
	v.Offset = max(0, min(v.Offset, v.maxOffset()))
}

// ScrollToBottom enables Follow and jumps to last row page.
func (v *TextView) ScrollToBottom() {
	if v == nil {
		return
	}
	v.Follow = true
	v.count = max(0, v.count)
	v.Offset = max(0, v.count-v.visible)
	v.wrapTopByte = 0
	v.wrapHistory = v.wrapHistory[:0]
	v.wrapSavedOK = false
}

// SetShowLineNo toggles line-number gutter.
func (v *TextView) SetShowLineNo(show bool) {
	if v != nil {
		v.ShowLineNo = show
	}
}

// ScrollHorizontal scrolls horizontally by delta physical pixels (clamped >= 0).
func (v *TextView) ScrollHorizontal(delta int32) bool {
	if v == nil || v.wrap || delta == 0 {
		return false
	}
	nx := int32(max(int64(0), min(int64(math.MaxInt32), int64(v.OffsetX)+int64(delta))))
	if nx == v.OffsetX {
		return false
	}
	v.OffsetX = nx
	return true
}

// SetSelection sets a zero-based row range (negative endpoint clears).
func (v *TextView) SetSelection(anchor, active int) {
	if v == nil {
		return
	}
	v.charSel = charSelection{}
	v.Anchor, v.Active = anchor, active
	v.selected = anchor >= 0 && active >= 0
	if !v.selected {
		v.selByID = false
		return
	}
	v.bindSelectionIDs(v.lastSrc)
}

// Named slices and maps can implement LogSource. Comparing those
// interfaces with == panics. For opaque value sources callers signal
// replacement explicitly with SetSource or provide a Generation.
func sameLogSource(a, b LogSource) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	if va.Type() != vb.Type() {
		return false
	}
	if va.Comparable() && vb.Comparable() {
		return a == b
	}
	switch va.Kind() {
	case reflect.Slice, reflect.Map:
		return va.Pointer() == vb.Pointer()
	}
	return true
}

func (v *TextView) bindSelectionIDs(src LogSource) {
	if src == nil {
		v.selByID = false
		return
	}
	if !sameLogSource(src, v.lastSrc) {
		v.lastSrc = src
		v.lastGen = sourceGenerationOf(src)
		v.lastBaseID = baseLineIDOf(src)
	}
	aID := sourceLineID(src, v.Anchor)
	bID := sourceLineID(src, v.Active)
	if aID != 0 && bID != 0 {
		v.selByID = true
		v.selIDMin = min(aID, bID)
		v.selIDMax = max(aID, bID)
	} else {
		v.selByID = false
	}
}

func baseLineIDOf(src LogSource) uint64 {
	if b, ok := src.(interface{ BaseLineID() uint64 }); ok {
		return b.BaseLineID()
	}
	return 0
}

func (v *TextView) hasSelection() bool {
	return v != nil && v.selected && v.Anchor >= 0 && v.Active >= 0
}

type textHit struct {
	row    int
	lineID uint64
}

type textCaret struct {
	row     int
	lineID  uint64
	byteOff int
}

type charSelection struct {
	active      bool
	anchor      textCaret
	activeCaret textCaret
}

type textVisual struct {
	row       int
	lineID    uint64
	startByte int
	endByte   int
	screenX0  int32
	textLeft  int32
	rect      gfx.Rect
	hitID     host.WidgetID
}

// Click selects the hit row from the last frame; shift extends from Anchor.
func (v *TextView) Click(id host.WidgetID, shift bool) bool {
	if v == nil || v.hits == nil {
		return false
	}
	hit, ok := v.hits[id]
	i := hit.row
	if !ok {
		return false
	}
	if keyed, ok := v.lastSrc.(lineIDIndexer); ok {
		if v.lastGen != sourceGenerationOf(v.lastSrc) {
			return false
		}
		current, ok := keyed.IndexOfLineID(hit.lineID)
		if !ok {
			return false
		}
		v.syncSourceState(v.lastSrc)
		i = current
	}
	if shift && v.hasSelection() {
		v.SetSelection(v.Anchor, i)
	} else {
		v.SetSelection(i, i)
	}
	return true
}

// syncSourceState keeps Offset, selection and source epoch consistent with head
// eviction and generation changes. Safe to call repeatedly with no changes (idempotent).
func (v *TextView) syncSourceState(src LogSource) {
	if v == nil || src == nil {
		return
	}
	n := src.Len()
	if !sameLogSource(v.lastSrc, src) {
		v.SetSelection(-1, -1)
		v.charSel = charSelection{}
		v.wrapTopByte = 0
		v.wrapHistory = v.wrapHistory[:0]
		v.wrapSavedOK = false
		if !v.Follow {
			v.Offset = 0
		}
		v.lastSrc = src
		v.lastGen = sourceGenerationOf(src)
		v.lastBaseID = baseLineIDOf(src)
		v.srcEpoch++
		v.OffsetX = 0
		clear(v.hits)
		v.hMaxRowW = 0
		v.hintByte = nil
		v.hintPx = nil
		v.count = n
		return
	}
	if gen := sourceGenerationOf(src); gen != v.lastGen {
		v.SetSelection(-1, -1)
		v.charSel = charSelection{}
		v.wrapTopByte = 0
		v.wrapHistory = v.wrapHistory[:0]
		v.wrapSavedOK = false
		if !v.Follow {
			v.Offset = 0
		}
		v.lastGen = gen
		v.lastBaseID = baseLineIDOf(src)
		v.srcEpoch++
		v.OffsetX = 0
		clear(v.hits)
		v.hMaxRowW = 0
		v.hintByte = nil
		v.hintPx = nil
	}
	if n > 0 {
		if idxSrc, ok := src.(interface{ BaseLineID() uint64 }); ok {
			curBase := idxSrc.BaseLineID()
			if v.lastBaseID != 0 && curBase > v.lastBaseID {
				evicted := int64(curBase) - int64(v.lastBaseID)
				if int64(v.Offset) < evicted {
					v.wrapTopByte = 0
				}
				v.wrapHistory = v.wrapHistory[:0]
				v.wrapSavedOK = false
				v.Offset = int(max(int64(0), int64(v.Offset)-evicted))
				v.hintOffset = -1
			}
			v.lastBaseID = curBase
		}
	}

	if v.selected {
		if idxSrc, ok := src.(interface{ IndexOfLineID(uint64) (int, bool) }); ok {
			if !v.selByID {
				v.bindSelectionIDs(src)
			}
			if v.selByID && n > 0 {
				baseID := baseLineIDOf(src)
				lastID := baseID + uint64(n) - 1
				loID := max(v.selIDMin, baseID)
				hiID := min(v.selIDMax, lastID)
				if loID > hiID {
					v.SetSelection(-1, -1)
				} else if loR, okLo := idxSrc.IndexOfLineID(loID); okLo {
					if hiR, okHi := idxSrc.IndexOfLineID(hiID); okHi {
						if v.Anchor > v.Active {
							v.Anchor, v.Active = hiR, loR
						} else {
							v.Anchor, v.Active = loR, hiR
						}
					}
				} else {
					v.SetSelection(-1, -1)
				}
			} else if n == 0 {
				v.SetSelection(-1, -1)
			}
		} else {
			if v.Anchor >= n || v.Active >= n {
				v.Anchor = min(v.Anchor, n-1)
				v.Active = min(v.Active, n-1)
				if v.Anchor < 0 || v.Active < 0 {
					v.SetSelection(-1, -1)
				}
			}
		}
	}
	v.rebaseCharSelection(src)
	v.count = n
}

// SetSource notifies view of source replacement/change and restarts search if active.
func (v *TextView) SetSource(w *host.Window, src LogSource) {
	if v == nil {
		return
	}
	// Explicit replacement also handles two opaque sources of the same type.
	v.SetSelection(-1, -1)
	v.charSel = charSelection{}
	v.wrapTopByte = 0
	v.wrapHistory = v.wrapHistory[:0]
	v.wrapSavedOK = false
	v.Offset, v.OffsetX, v.hMaxRowW = 0, 0, 0
	v.hintOffset = -1
	clear(v.hits)
	v.srcEpoch++
	v.lastSrc = src
	v.lastGen = sourceGenerationOf(src)
	v.lastBaseID = baseLineIDOf(src)
	v.count = 0
	if src != nil {
		v.count = src.Len()
	}
	v.search.setQuery(w, src, v.search.query, v.search.matchCase, v.search.opts, v.srcEpoch)
}

// NotifySourceUpdated triggers incremental search & view rebase after appending
// or updating external source content. External LogSource is read only on UI thread.
func (v *TextView) NotifySourceUpdated(w *host.Window, src LogSource) {
	if v == nil {
		return
	}
	v.syncSourceState(src)
	v.search.syncForSource(w, src, v.srcEpoch)
}

// SelectedTextBounded returns bounded copy of selected rows (joined with '\n')
// up to maxBytes (default DefaultShortCopyMaxBytes when <= 0). Never changes the
// old LogView/DiffView SelectedText contracts.
func (v *TextView) SelectedTextBounded(src LogSource, maxBytes int64) (text string, truncated bool) {
	if v == nil || src == nil {
		return "", false
	}
	if maxBytes <= 0 {
		maxBytes = DefaultShortCopyMaxBytes
	}
	v.syncSourceState(src)
	if cr, ok := v.CharacterRange(src); ok {
		return CharacterRangeTextBounded(src, cr, maxBytes)
	}
	if !v.hasSelection() {
		return "", false
	}
	return selectedTextBounded(src, v.Anchor, v.Active, maxBytes)
}

// WriteSelectedTo streams current selected rows to dst via WriteSelectionTo.
func (v *TextView) WriteSelectedTo(ctx context.Context, dst io.Writer, src LogSource, opt SelectionWriteOptions) (int64, error) {
	if v == nil || src == nil {
		return 0, nil
	}
	v.syncSourceState(src)
	if cr, ok := v.CharacterRange(src); ok {
		return WriteCharacterRangeTo(ctx, dst, src, cr, opt)
	}
	if !v.hasSelection() {
		return 0, nil
	}
	return WriteSelectionTo(ctx, dst, src, v.Anchor, v.Active, opt)
}

// SetSearchOptions sets limits for subsequent SetSearch calls.
func (v *TextView) SetSearchOptions(opt SearchOptions) {
	if v == nil {
		return
	}
	v.search.opts = normalizeSearchOptions(opt)
}

// SetSearch starts (or replaces) literal search for query with case option.
// Async batches run on UI thread via w.Post for external LogSource, and on a
// background worker over immutable owned snapshots for *BoundedLogSource.
// Passing query == "" clears search. Cancellation and stale-result guards apply.
func (v *TextView) SetSearch(w *host.Window, src LogSource, query string, matchCase bool, opt ...SearchOptions) {
	if v == nil {
		return
	}
	if src != nil {
		v.syncSourceState(src)
	}
	if len(opt) > 0 {
		v.search.opts = normalizeSearchOptions(opt[0])
	}
	v.search.setQuery(w, src, query, matchCase, v.search.opts, v.srcEpoch)
}

// CancelSearch cancels in-flight background/UI batches and bumps generation so
// no stale results can be written afterwards. Already found matches remain shown.
func (v *TextView) CancelSearch() {
	if v == nil {
		return
	}
	v.search.cancelGeneration()
}

// ClearSearch cancels tasks and clears query and all search matches/highlights.
func (v *TextView) ClearSearch() {
	if v == nil {
		return
	}
	v.search.clearSearch()
}

// StepSearchBatch executes one bounded search batch synchronously on the calling
// (UI) thread and returns whether more work remains for current query.
func (v *TextView) StepSearchBatch(src LogSource) bool {
	if v == nil || src == nil || v.search.query == "" {
		return false
	}
	if !sameLogSource(v.search.src, src) || sourceGenerationOf(src) != v.search.srcGen {
		v.SetSearch(nil, src, v.search.query, v.search.matchCase, v.search.opts)
	}
	if v.search.incrActive || v.search.searching || v.search.nav != nil {
		canScan := !v.search.incrActive && !v.search.searching
		if v.search.incrActive {
			v.search.stepIncrBatch(src)
		} else if v.search.searching {
			v.search.stepInitialBatch(src)
		}
		v.search.stepNavigation(canScan)
		return v.search.incrActive || v.search.searching || v.search.nav != nil
	}
	// Start an initial step if never stepped:
	if v.search.scanPos == 0 && v.search.scanByte == 0 && len(v.search.matches) == 0 && !v.search.partial {
		v.search.searching = true
		more := v.search.stepInitialBatch(src)
		return more || v.search.searching
	}
	return false
}

func (v *TextView) scrollToCurrentMatch() {
	m, ok := v.search.currentMatch()
	if !ok {
		return
	}
	row := m.Index
	if v.lastSrc != nil {
		if idxSrc, ok := v.lastSrc.(interface{ IndexOfLineID(uint64) (int, bool) }); ok && m.LineID != 0 {
			if r, found := idxSrc.IndexOfLineID(m.LineID); found {
				row = r
			}
		}
	}
	vis := max(1, v.visible)
	if row < v.Offset || row >= v.Offset+vis {
		v.Offset = max(0, row-vis/3)
	}
	v.clampOffset()
	v.Follow = false
	v.wrapSavedOK = false
	v.hintOffset = -1
	if v.lastSrc == nil || row < 0 || row >= v.lastSrc.Len() {
		return
	}
	line := v.lastSrc.At(row).Text
	at := alignRuneDown(line, min(m.StartByte, len(line)))
	// Start a short distance before the hit. Walk backwards only within
	// the viewport, even when the hit is megabytes into a wrapped row.
	start := at
	room := max(int32(0), v.view.Right-v.view.Left) / 4
	if v.wrap {
		room = v.wrapWidth / 4
	}
	var before int32
	for start > 0 && before < room {
		ch, n := utf8.DecodeLastRuneInString(line[:start])
		before += textRuneWidth(ch, v.charW, v.cjkW)
		start -= n
	}
	if v.wrap {
		v.Offset, v.wrapTopByte, v.OffsetX = row, start, 0
		v.wrapHistory = v.wrapHistory[:0]
		return
	}
	pos := v.matchPosition(row, line, at)
	width := int64(pos.columns)*int64(max(1, v.charW)) + int64(pos.cjk)*int64(max(1, v.cjkW))
	v.OffsetX = int32(min(int64(math.MaxInt32-1000), max(int64(0), width-int64(before))))
	v.hMaxRowW = max(v.hMaxRowW, int32(min(int64(math.MaxInt32), width+int64(max(0, v.view.Right-v.view.Left)))))
	if slot := row - v.Offset; slot >= 0 && slot < len(v.hintByte) && v.OffsetX > 0 && width < math.MaxInt32-1000 {
		clear(v.hintByte)
		v.hintOffset = v.Offset
		v.hintByte[slot], v.hintPx[slot] = start, v.OffsetX
	}
}

// Cache counts, not source strings. A new font can reuse the same counts.
type matchPosition struct {
	epoch, generation         uint64
	row, size, at, runes, cjk int
	columns                   int64
}

func (v *TextView) matchPosition(row int, line string, at int) matchPosition {
	p := v.position
	if p.epoch != v.srcEpoch || p.generation != v.search.gen || p.row != row || p.size != len(line) || p.at > at {
		p = matchPosition{epoch: v.srcEpoch, generation: v.search.gen, row: row, size: len(line)}
	}
	for _, r := range line[p.at:at] {
		p.runes++
		switch {
		case r == '\t':
			p.columns += 4
		case r >= 128 && gfx.IsCJKRune(r):
			p.cjk++
		default:
			p.columns++
		}
	}
	p.at = at
	v.position = p
	return p
}

// NextMatch accepts a navigation request. Cached hits move immediately.
// For distant hits, wait for SearchStats().Searching to clear, driving
// StepSearchBatch when w is nil.
func (v *TextView) NextMatch(w *host.Window, src LogSource) bool {
	return v.navigate(w, src, false)
}

// PrevMatch navigates backwards with the same batching rules as NextMatch.
func (v *TextView) PrevMatch(w *host.Window, src LogSource) bool {
	return v.navigate(w, src, true)
}

// SearchStats returns value snapshot of search progress, cache and worker count.
func (v *TextView) SearchStats() SearchStats {
	if v == nil {
		return SearchStats{}
	}
	v.search.ensureDefaults()
	return v.search.stats()
}

// SearchMatches returns a fresh bounded copy of currently retained matches.
func (v *TextView) SearchMatches() []LineMatch {
	if v == nil || len(v.search.matches) == 0 {
		return nil
	}
	out := make([]LineMatch, len(v.search.matches))
	copy(out, v.search.matches)
	return out
}

// CurrentMatch returns currently selected match (from Next/Prev) and ok.
func (v *TextView) CurrentMatch() (LineMatch, bool) {
	if v == nil {
		return LineMatch{}, false
	}
	return v.search.currentMatch()
}

// JumpToLine scrolls logical line (1-based) into view and disables Follow.
// Out-of-range input leaves the viewport unchanged and returns false.
func (v *TextView) JumpToLine(line int) bool {
	if v == nil || line < 1 || v.lastSrc == nil {
		return false
	}
	v.syncSourceState(v.lastSrc)
	if line > v.count {
		return false
	}
	v.Offset = line - 1
	v.Follow = false
	v.wrapSavedOK = false
	v.clampOffset()
	if v.wrap {
		v.wrapTopByte = 0
		v.wrapHistory = v.wrapHistory[:0]
	}
	return true
}

// CurrentMatchPosition returns the current hit's 1-based logical line and
// 1-based rune column (the hit's start byte), or ok=false without a current
// match. Column counts Unicode code points, not UTF-16 units or bytes.
func (v *TextView) CurrentMatchPosition(src LogSource) (line, column int, ok bool) {
	if v == nil || src == nil {
		return 0, 0, false
	}
	m, found := v.CurrentMatch()
	if !found {
		return 0, 0, false
	}
	row := m.Index
	if m.LineID != 0 {
		if idxSrc, has := src.(lineIDIndexer); has {
			if r, located := idxSrc.IndexOfLineID(m.LineID); located {
				row = r
			} else {
				return 0, 0, false
			}
		}
	}
	n := src.Len()
	if row < 0 || row >= n {
		return 0, 0, false
	}
	text := src.At(row).Text
	at := max(0, min(m.StartByte, len(text)))
	at = alignRuneDown(text, at)
	if !sameLogSource(src, v.lastSrc) {
		return row + 1, utf8.RuneCountInString(text[:at]) + 1, true
	}
	return row + 1, v.matchPosition(row, text, at).runes + 1, true
}

// SearchQuery returns active literal query.
func (v *TextView) SearchQuery() string {
	if v == nil {
		return ""
	}
	return v.search.query
}

// Wheel handles vertical mouse wheel at client point pt.
func (v *TextView) Wheel(pt gfx.Point, delta int) bool {
	if v == nil || delta == 0 || !pointIn(v.view, pt) || v.visible <= 0 {
		return false
	}
	v.wheel += delta
	steps := v.wheel / 120
	if steps == 0 {
		return false
	}
	v.wheel -= steps * 120
	if v.wrap {
		return v.scrollWrapLines(-steps * 3)
	}
	old := v.Offset
	v.Offset -= steps * 3
	v.wrapSavedOK = false
	v.clampOffset()
	if v.Offset != old {
		v.Follow = v.Offset >= v.maxOffset()
	}
	return v.Offset != old
}

// IsScrollBar identifies vertical scrollbar track in last frame.
func (v *TextView) IsScrollBar(id host.WidgetID) bool {
	return v != nil && id != 0 && id == v.barID && v.bar.travel > 0
}

// Drag maps vertical scrollbar pointer drag to Offset.
func (v *TextView) Drag(y int32, start bool) bool {
	if v == nil || !v.IsScrollBar(v.barID) {
		return false
	}
	old := v.Offset
	v.Offset = v.bar.Drag(y, start)
	v.wrapSavedOK = false
	v.wrapTopByte = 0
	v.wrapHistory = v.wrapHistory[:0]
	v.clampOffset()
	if v.Offset != old {
		v.Follow = v.Offset >= v.maxOffset()
	}
	return start || v.Offset != old
}

// IsHScrollBar identifies horizontal scrollbar track in last frame.
func (v *TextView) IsHScrollBar(id host.WidgetID) bool {
	return v != nil && id != 0 && id == v.hbarID && v.hTravel > 0 && v.hMaxOff > 0
}

// HDrag maps horizontal scrollbar pointer drag to OffsetX.
func (v *TextView) HDrag(x int32, start bool) bool {
	if v == nil || !v.IsHScrollBar(v.hbarID) {
		return false
	}
	if start {
		v.hGrab = x - v.hThumb
		if v.hGrab < 0 || v.hGrab >= v.hThumbW {
			v.hGrab = v.hThumbW / 2
		}
	}
	dx := x - v.hTrackL - v.hGrab
	if dx <= 0 {
		v.OffsetX = 0
	} else if dx >= v.hTravel {
		v.OffsetX = v.hMaxOff
	} else {
		v.OffsetX = int32(int64(dx) * int64(v.hMaxOff) / int64(v.hTravel))
	}
	return start || v.OffsetX != 0
}

// Key handles read-only navigation and F3 / Shift+F3 search navigation keys.
func (v *TextView) Key(w *host.Window, ev host.KeyEvent) bool {
	if v == nil {
		return false
	}
	page := max(1, v.visible-1)
	if ev.Key >= 33 && ev.Key <= 40 && ev.Key != 37 && ev.Key != 39 {
		v.wrapSavedOK = false
	}
	switch ev.Key {
	case 38:
		if v.wrap {
			return v.scrollWrapLines(-1)
		}
		v.Offset = max(0, v.Offset-1)
		v.Follow = false
		return true
	case 40:
		if v.wrap {
			return v.scrollWrapLines(1)
		}
		v.Offset = min(v.maxOffset(), v.Offset+1)
		v.Follow = v.Offset >= v.maxOffset()
		return true
	case 33:
		if v.wrap {
			return v.scrollWrapLines(-page)
		}
		v.Offset = max(0, v.Offset-page)
		v.Follow = false
		return true
	case 34:
		if v.wrap {
			return v.scrollWrapLines(page)
		}
		v.Offset = min(v.maxOffset(), v.Offset+page)
		v.Follow = v.Offset >= v.maxOffset()
		return true
	case 36:
		v.Offset = 0
		v.wrapTopByte = 0
		v.wrapHistory = v.wrapHistory[:0]
		v.Follow = false
		return true
	case 35:
		v.ScrollToBottom()
		return true
	case 37:
		if v.wrap {
			return false
		}
		v.ScrollHorizontal(-max(1, 4*v.charW))
		return true
	case 39:
		if v.wrap {
			return false
		}
		v.ScrollHorizontal(max(1, 4*v.charW))
		return true
	case 114:
		if v.lastSrc == nil {
			return false
		}
		if ev.Shift {
			return v.PrevMatch(w, v.lastSrc)
		}
		return v.NextMatch(w, v.lastSrc)
	}
	return false
}

// Draw paints visible rows only (read-only, monospaced, no wrap), line numbers,
// search highlights and scrollbars. Long lines are sliced by pure rune-width
// window so neither UTF-16 conversion nor MeasureText touches the whole line.
func (v *TextView) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, b gfx.Rect, src LogSource) {
	if v == nil {
		return
	}
	v.ensureInternal()
	v.barID = 0
	v.hbarID = 0
	clear(v.hits)
	// Reuse slice backing arrays across frames (reset len only, never delete map keys):
	// avoids per-frame reallocations when a single row has thousands of matches.
	for k := range v.visMatches {
		v.visMatches[k] = v.visMatches[k][:0]
	}
	if f == nil || b.Right <= b.Left || b.Bottom <= b.Top || src == nil {
		return
	}
	c, px := f.Theme, f.Px
	v.syncSourceState(src)
	if !sameLogSource(v.search.src, src) || v.search.srcGen != v.lastGen {
		v.search.setQuery(nil, src, v.search.query, v.search.matchCase, v.search.opts, v.srcEpoch)
	}
	v.search.rebaseMatchesOnly(src)

	oldCW, oldCJK := v.charW, v.cjkW
	font := f.Fonts.Font(gfx.FontMono)
	cw, _ := font.MeasureText(f.DC, "0")
	if cw > 0 {
		v.charW = cw
	}
	cjkW, _ := font.MeasureText(f.DC, "中")
	if cjkW > 0 {
		v.cjkW = cjkW
	}
	if oldCW != v.charW || oldCJK != v.cjkW {
		v.hintOffset = -1
		v.hMaxRowW = 0
		v.wrapHistory = v.wrapHistory[:0]
	}
	v.search.charW = v.charW

	v.count = max(0, src.Len())
	n := v.count
	lineH := px(20)
	if lineH <= 0 {
		return
	}

	// Measure a tiny bounded prefix sample per visible probe row to estimate horizontal extent:
	view := b
	needVBar := n > int((b.Bottom-b.Top)/lineH)
	if needVBar {
		view.Right = max(b.Left, view.Right-px(12))
	}
	if v.wrap {
		v.drawWrapped(f, id, cmd, b, view, needVBar, lineH, c, font, src)
		return
	}
	probeFirst := max(0, min(v.Offset, max(0, n-max(1, v.visible))))
	probeCount := min(6, max(0, n-probeFirst))
	maxRowW := int32(0)
	for k := 0; k < probeCount; k++ {
		t := src.At(probeFirst + k).Text
		sample := t
		if len(sample) > 128 {
			sample = sample[:alignRuneDown(sample, 128)]
		}
		probeBytes := len(sample) // must be measured AFTER slicing sample for extrapolation
		w, _ := font.MeasureText(f.DC, sample)
		if len(t) > probeBytes && probeBytes > 0 {
			est := int64(w) * int64(len(t)) / int64(probeBytes)
			if est > math.MaxInt32 {
				w = math.MaxInt32
			} else {
				w = int32(est)
			}
		}
		if w > maxRowW {
			maxRowW = w
		}
	}
	if maxRowW > v.hMaxRowW {
		v.hMaxRowW = maxRowW
	}
	hasHBar := v.hMaxRowW > (view.Right-view.Left) || v.OffsetX > 0
	if hasHBar {
		view.Bottom = max(view.Top, view.Bottom-px(12))
	}
	v.view = view
	v.visible = int((view.Bottom - view.Top) / lineH)
	if v.visible <= 0 {
		return
	}
	if v.Follow {
		v.Offset = v.maxOffset()
	}
	v.clampOffset()
	if v.OffsetX < 0 {
		v.OffsetX = 0
	}
	v.hMaxOff = max(int32(0), v.hMaxRowW-(view.Right-view.Left))

	if cmd != 0 {
		v.barID = host.HashID(id, 2)
		v.hbarID = host.HashID(id, 3)
	}

	f.Fill(b, c.CardSurface)
	if n == 0 {
		f.Text(b, gfx.FontBody, c.Muted, "暂无文本", gfx.AlignCenter)
		v.bar = ScrollBar{}
		v.hTravel = 0
		return
	}

	first, end := ListRange(n, v.Offset, view.Bottom-view.Top, lineH)
	v.Offset = first
	cr, hasCharSel := v.resolvedCharSelection(src)
	v.visuals = v.visuals[:0]
	v.lastWrapBytes = 0
	for _, m := range v.search.matches {
		if m.Index >= first && m.Index < end {
			v.visMatches[m.Index-first] = append(v.visMatches[m.Index-first], m)
		}
	}

	gutter := int32(0)
	if v.ShowLineNo {
		gutter = max(px(44), px(10)+int32(len(intToDecimalString(n)))*v.charW)
		f.Fill(rect(b.Left, b.Top, b.Left+gutter, view.Bottom), c.Bar)
	}
	textLeft := b.Left + gutter + px(4)
	if textLeft >= view.Right {
		textLeft = view.Right
	}
	textW := max(int32(0), view.Right-textLeft)

	if len(v.hintByte) != v.visible {
		v.hintByte = make([]int, v.visible)
		v.hintPx = make([]int32, v.visible)
		v.hintOffset = -1
	}

	for i := first; i < end; i++ {
		y := view.Top + int32(i-first)*lineH
		rowRect := rect(view.Left, y, view.Right, y+lineH)
		selected := v.hasSelection() && i >= min(v.Anchor, v.Active) && i <= max(v.Anchor, v.Active)
		var st host.State
		key := sourceLineID(src, i)
		if key == 0 {
			key = uint64(i + 1)
		}
		rid := host.HashID(host.HashID(id, 1), key)
		if cmd != 0 {
			st = f.Hit(rid, cmd, rowRect)
			v.hits[rid] = textHit{i, key}
		}
		fill := c.CardSurface
		if i%2 != 0 {
			fill = c.Stripe
		}
		if st.Hovered {
			fill = c.Hover
		}
		if selected {
			fill = c.AccentSoft
		}
		f.Fill(rowRect, fill)
		if v.ShowLineNo {
			f.Text(rect(b.Left, y, b.Left+gutter-px(4), y+lineH), gfx.FontMono, c.Muted, intToDecimalString(i+1), gfx.AlignRight)
		}

		line := src.At(i).Text
		slot := i - first
		hintB, hintP := 0, int32(0)
		if v.hintOffset == first {
			hintB, hintP = v.hintByte[slot], v.hintPx[slot]
		}
		startB, endB, startPx := findLineWindow(line, v.OffsetX, textW, v.charW, v.cjkW, hintB, hintP)
		v.hintByte[slot], v.hintPx[slot] = startB, startPx
		if startB < 0 || endB < startB || endB > len(line) {
			continue
		}
		vis := line[startB:endB]
		textRect := rect(textLeft, y, view.Right, y+lineH)
		xStart := textLeft + startPx - v.OffsetX
		if textRect.Right > textRect.Left && vis != "" {
			f.WithClip(textRect, func() {
				if hasCharSel {
					if lo, hi, ok := charSelectionRow(cr, i, len(line)); ok {
						s0, s1 := max(lo, startB), min(hi, endB)
						if s1 > s0 {
							r0, r1 := s0-startB, s1-startB
							pw, _ := font.MeasureText(f.DC, vis[:r0])
							hw, _ := font.MeasureText(f.DC, vis[r0:r1])
							f.Fill(rect(xStart+pw, y, xStart+pw+hw, y+lineH), c.AccentSoft)
						}
					}
				}
				for _, m := range v.visMatches[slot] {
					s0 := max(m.StartByte, startB)
					s1 := min(m.EndByte, endB)
					if s1 <= s0 {
						continue
					}
					r0, r1 := s0-startB, s1-startB
					pw, _ := font.MeasureText(f.DC, vis[:r0])
					hw, _ := font.MeasureText(f.DC, vis[r0:r1])
					hx := xStart + pw
					isCur := false
					if cm, okCur := v.search.currentMatch(); okCur {
						isCur = cm.LineID == m.LineID && cm.StartByte == m.StartByte && (m.LineID != 0 || cm.Index == m.Index)
					}
					bg := c.WarningBg
					if isCur {
						bg = c.AccentSoft
					}
					if hw > 0 && hx+hw > textLeft && hx < view.Right {
						f.Fill(rect(hx, y+px(2), hx+hw, y+lineH-px(2)), bg)
					}
				}
				sw, _ := font.MeasureText(f.DC, vis)
				drawR := gfx.Rect{Left: xStart, Top: y, Right: xStart + sw + px(4), Bottom: y + lineH}
				f.Text(drawR, gfx.FontMono, c.Text, vis, gfx.AlignLeft)
			})
		}
		v.visuals = append(v.visuals, textVisual{
			row: i, lineID: key, startByte: startB, endByte: endB,
			screenX0: xStart, textLeft: textLeft, rect: rowRect, hitID: rid,
		})
	}
	v.hintOffset = first

	track := rect(b.Right-px(12), b.Top, b.Right, view.Bottom)
	if needVBar {
		v.bar.Draw(f, v.barID, cmd, track, n, v.visible, v.Offset)
	} else {
		v.bar = ScrollBar{}
	}
	if hasHBar {
		ht := rect(b.Left+gutter, view.Bottom, b.Right-px(12), b.Bottom)
		v.drawHBar(f, cmd, ht)
	} else {
		v.hTravel = 0
	}
}

func (v *TextView) drawHBar(f *host.Frame, cmd host.CommandID, track gfx.Rect) {
	v.hTrackL, v.hTrackR = track.Left, track.Right
	w := track.Right - track.Left
	h := track.Bottom - track.Top
	if w <= 0 || h <= 0 {
		v.hTravel = 0
		return
	}
	f.Fill(track, f.Theme.Bar)
	estTotal := max(int64(w), int64(v.hMaxOff)+int64(w))
	thumbW := int32(max(int64(8), int64(w)*int64(w)/max(int64(1), estTotal)))
	thumbW = min(w, thumbW)
	travel := max(int32(0), w-thumbW)
	thumb := track.Left
	if v.hMaxOff > 0 && travel > 0 {
		thumb += int32(int64(travel) * int64(min(v.OffsetX, v.hMaxOff)) / int64(v.hMaxOff))
	}
	v.hTravel = travel
	v.hThumb = thumb
	v.hThumbW = thumbW
	f.Fill(rect(thumb, track.Top+f.Px(2), min(track.Right, thumb+thumbW), track.Bottom-f.Px(2)), f.Theme.BorderStrong)
	if cmd != 0 {
		f.Hit(v.hbarID, cmd, track)
	}
}

func intToDecimalString(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
