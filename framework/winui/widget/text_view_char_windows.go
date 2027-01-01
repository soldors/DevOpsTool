package widget

import (
	"context"
	"errors"
	"io"
	"unicode/utf8"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// CharacterRange is an ordered half-open selection of original UTF-8 bytes.
// Bytes are offsets into the logical line's Text (without line terminator).
type CharacterRange struct {
	StartLine, StartByte int
	EndLine, EndByte     int
}

// TextRangeWriter is an optional source capability used by character selection
// copy/save. It writes the selected range preserving original line terminators
// (CRLF/LF), final blank lines and any source-specific inter-record newlines.
// Implementations must honor ctx cancellation and short writes.
type TextRangeWriter interface {
	WriteTextRange(ctx context.Context, dst io.Writer, startLine, startByte, endLine, endByte int, opt SelectionWriteOptions) (int64, error)
}

// SetCharacterSelectionEnabled opts this TextView into character drag/click
// selection. Default false keeps the original row-selection contract.
func (v *TextView) SetCharacterSelectionEnabled(enabled bool) {
	if v == nil {
		return
	}
	v.charMode = enabled
	if !enabled {
		v.charSel = charSelection{}
	}
}

// CharacterSelectionEnabled reports the opt-in character-selection mode.
func (v *TextView) CharacterSelectionEnabled() bool {
	return v != nil && v.charMode
}

func alignCaret(line string, caret textCaret, row int) textCaret {
	caret.row = row
	caret.byteOff = max(0, min(caret.byteOff, len(line)))
	caret.byteOff = alignRuneDown(line, caret.byteOff)
	return caret
}

// SetCharacterSelection sets a character selection from current row indices
// and original UTF-8 byte offsets. Byte offsets are rounded down to a rune
// start; out-of-range rows return false without changing the selection.
func (v *TextView) SetCharacterSelection(anchorRow, anchorByte, activeRow, activeByte int) bool {
	if v == nil || v.lastSrc == nil {
		return false
	}
	v.syncSourceState(v.lastSrc)
	n := v.count
	if n <= 0 || anchorRow < 0 || anchorRow >= n || activeRow < 0 || activeRow >= n {
		return false
	}
	src := v.lastSrc
	anchor := alignCaret(src.At(anchorRow).Text, textCaret{row: anchorRow, lineID: sourceLineID(src, anchorRow), byteOff: anchorByte}, anchorRow)
	active := alignCaret(src.At(activeRow).Text, textCaret{row: activeRow, lineID: sourceLineID(src, activeRow), byteOff: activeByte}, activeRow)
	v.charMode = true
	v.charSel = charSelection{active: true, anchor: anchor, activeCaret: active}
	v.selected = false
	v.Anchor, v.Active = -1, -1
	v.selByID = false
	return true
}

// ClearCharacterSelection clears only the character selection.
func (v *TextView) ClearCharacterSelection() {
	if v != nil {
		v.charSel = charSelection{}
	}
}

func (v *TextView) resolveCaret(src LogSource, c textCaret) (textCaret, bool) {
	if src == nil {
		return textCaret{}, false
	}
	n := src.Len()
	if n <= 0 {
		return textCaret{}, false
	}
	row := c.row
	if c.lineID != 0 {
		if idx, ok := src.(lineIDIndexer); ok {
			r, found := idx.IndexOfLineID(c.lineID)
			if !found {
				return textCaret{}, false
			}
			row = r
		}
	}
	if row < 0 || row >= n {
		return textCaret{}, false
	}
	text := src.At(row).Text
	c.row = row
	c.byteOff = max(0, min(c.byteOff, len(text)))
	c.byteOff = alignRuneDown(text, c.byteOff)
	return c, true
}

// rebaseCharSelection resolves stable line IDs after head eviction or source
// replacement. Evicted endpoints clamp to the surviving edge; a fully evicted
// selection is cleared and never lands on unrelated rows.
func (v *TextView) rebaseCharSelection(src LogSource) {
	if !v.charSel.active {
		return
	}
	if src == nil || src.Len() == 0 {
		v.charSel = charSelection{}
		return
	}
	a, okA := v.resolveCaret(src, v.charSel.anchor)
	b, okB := v.resolveCaret(src, v.charSel.activeCaret)
	if okA && okB {
		v.charSel.anchor, v.charSel.activeCaret = a, b
		return
	}
	n := src.Len()
	// Compute ordered endpoints from stored IDs/rows, then clamp to retained
	// rows when a source exposes stable IDs.
	origA, origB := v.charSel.anchor, v.charSel.activeCaret
	ordered := func(x, y textCaret) bool {
		if x.lineID != 0 && y.lineID != 0 {
			return x.lineID <= y.lineID
		}
		return x.row < y.row || (x.row == y.row && x.byteOff <= y.byteOff)
	}
	lower, upper := origA, origB
	rev := !ordered(origA, origB)
	if rev {
		lower, upper = upper, lower
	}
	if srcIDs, ok := src.(interface{ BaseLineID() uint64 }); ok && lower.lineID != 0 {
		base := srcIDs.BaseLineID()
		last := base + uint64(n) - 1
		if upper.lineID < base || lower.lineID > last {
			v.charSel = charSelection{}
			return
		}
		if lower.lineID < base {
			lower = textCaret{row: 0, lineID: sourceLineID(src, 0), byteOff: 0}
		}
		if upper.lineID > last {
			lastText := src.At(n - 1).Text
			upper = textCaret{row: n - 1, lineID: sourceLineID(src, n-1), byteOff: len(lastText)}
		}
		lower, _ = v.resolveCaret(src, lower)
		upper, _ = v.resolveCaret(src, upper)
	} else {
		if lower.row >= n && upper.row >= n {
			v.charSel = charSelection{}
			return
		}
		if lower.row < 0 {
			lower.row = 0
		}
		if upper.row >= n {
			upper.row = n - 1
		}
		lower, _ = v.resolveCaret(src, lower)
		upper, _ = v.resolveCaret(src, upper)
	}
	if rev {
		v.charSel.anchor, v.charSel.activeCaret = upper, lower
	} else {
		v.charSel.anchor, v.charSel.activeCaret = lower, upper
	}
}

// CharacterSelection returns anchor/active row and byte offsets (anchor/active
// direction preserved). ok is false when no character selection is active.
func (v *TextView) CharacterSelection() (anchorRow, anchorByte, activeRow, activeByte int, ok bool) {
	if v == nil || !v.charSel.active || v.lastSrc == nil {
		return 0, 0, 0, 0, false
	}
	v.syncSourceState(v.lastSrc)
	a, okA := v.resolveCaret(v.lastSrc, v.charSel.anchor)
	b, okB := v.resolveCaret(v.lastSrc, v.charSel.activeCaret)
	if !okA || !okB {
		return 0, 0, 0, 0, false
	}
	return a.row, a.byteOff, b.row, b.byteOff, true
}

func characterRangeOrdered(a textCaret, b textCaret) (textCaret, textCaret) {
	if a.row < b.row || (a.row == b.row && a.byteOff <= b.byteOff) {
		return a, b
	}
	return b, a
}

func (v *TextView) resolvedCharSelection(src LogSource) (CharacterRange, bool) {
	if v == nil || !v.charSel.active || src == nil {
		return CharacterRange{}, false
	}
	a, okA := v.resolveCaret(src, v.charSel.anchor)
	b, okB := v.resolveCaret(src, v.charSel.activeCaret)
	if !okA || !okB {
		return CharacterRange{}, false
	}
	lo, hi := characterRangeOrdered(a, b)
	return CharacterRange{StartLine: lo.row, StartByte: lo.byteOff, EndLine: hi.row, EndByte: hi.byteOff}, true
}

// CharacterRange returns the current ordered character range for src.
func (v *TextView) CharacterRange(src LogSource) (CharacterRange, bool) {
	if v == nil || src == nil || !v.charSel.active {
		return CharacterRange{}, false
	}
	v.syncSourceState(src)
	if !v.charSel.active {
		return CharacterRange{}, false
	}
	if !sameLogSource(v.lastSrc, src) {
		return CharacterRange{}, false
	}
	n := src.Len()
	if n <= 0 {
		return CharacterRange{}, false
	}
	a, okA := v.resolveCaret(src, v.charSel.anchor)
	b, okB := v.resolveCaret(src, v.charSel.activeCaret)
	if !okA || !okB {
		return CharacterRange{}, false
	}
	lo, hi := characterRangeOrdered(a, b)
	return CharacterRange{StartLine: lo.row, StartByte: lo.byteOff, EndLine: hi.row, EndByte: hi.byteOff}, true
}

func charSelectionRow(cr CharacterRange, row, lineLen int) (lo, hi int, ok bool) {
	if row < cr.StartLine || row > cr.EndLine {
		return 0, 0, false
	}
	lo, hi = 0, lineLen
	if row == cr.StartLine {
		lo = max(0, min(cr.StartByte, lineLen))
	}
	if row == cr.EndLine {
		hi = max(0, min(cr.EndByte, lineLen))
	}
	if hi <= lo {
		return 0, 0, false
	}
	return lo, hi, true
}

var errCharacterRangeLimit = errors.New("winui: character range copy limit")

type charLimitWriter struct {
	buf       []byte
	limit     int64
	truncated bool
}

func (w *charLimitWriter) Write(p []byte) (int, error) {
	room := w.limit - int64(len(w.buf))
	if room <= 0 {
		w.truncated = true
		return 0, errCharacterRangeLimit
	}
	if int64(len(p)) <= room {
		w.buf = append(w.buf, p...)
		return len(p), nil
	}
	// Accept only the allowed prefix, then ask the producer to stop. The caller
	// trims a possibly partial trailing UTF-8 rune before returning the string.
	take := int(room)
	w.buf = append(w.buf, p[:take]...)
	w.truncated = true
	return take, errCharacterRangeLimit
}

// WriteCharacterRangeTo streams an ordered character range. If src implements
// TextRangeWriter the source preserves original CRLF/LF and blank-line bytes;
// otherwise lines are joined with '\n'. The destination is retried on short
// writes, stops on errors, and honors ctx cancellation.
func WriteCharacterRangeTo(ctx context.Context, dst io.Writer, src LogSource, cr CharacterRange, opt SelectionWriteOptions) (int64, error) {
	if dst == nil {
		return 0, errors.New("winui: nil character range destination")
	}
	if src == nil {
		return 0, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	n := src.Len()
	if n <= 0 {
		return 0, nil
	}
	cr.StartLine = max(0, min(cr.StartLine, n-1))
	cr.EndLine = max(0, min(cr.EndLine, n-1))
	if cr.EndLine < cr.StartLine {
		cr.StartLine, cr.EndLine = cr.EndLine, cr.StartLine
	}
	if cr.StartLine == cr.EndLine {
		text := src.At(cr.StartLine).Text
		lo, hi := cr.StartByte, cr.EndByte
		if hi < lo {
			lo, hi = hi, lo
		}
		lo, hi = max(0, min(lo, len(text))), max(0, min(hi, len(text)))
		cr.StartByte, cr.EndByte = lo, hi
	}
	if raw, ok := src.(TextRangeWriter); ok {
		return raw.WriteTextRange(ctx, dst, cr.StartLine, cr.StartByte, cr.EndLine, cr.EndByte, opt)
	}
	chunk := normalizeWriteChunkBytes(opt.ChunkBytes)
	buf := make([]byte, chunk)
	var written int64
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
				return io.ErrShortWrite
			}
		}
		return nil
	}
	writeString := func(s string) error {
		for len(s) > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			take := min(len(s), chunk)
			copy(buf, s[:take])
			if err := writeAll(buf[:take]); err != nil {
				return err
			}
			s = s[take:]
		}
		return nil
	}
	startText := src.At(cr.StartLine).Text
	if cr.StartLine == cr.EndLine {
		return written, writeString(startText[max(0, min(cr.StartByte, len(startText))):max(0, min(cr.EndByte, len(startText)))])
	}
	if err := writeString(startText[max(0, min(cr.StartByte, len(startText))):]); err != nil {
		return written, err
	}
	for row := cr.StartLine + 1; row <= cr.EndLine; row++ {
		if err := writeString("\n"); err != nil {
			return written, err
		}
		if err := ctx.Err(); err != nil {
			return written, err
		}
		text := src.At(row).Text
		if row == cr.EndLine {
			text = text[:max(0, min(cr.EndByte, len(text)))]
		}
		if err := writeString(text); err != nil {
			return written, err
		}
	}
	return written, ctx.Err()
}

// CharacterRangeTextBounded returns at most maxBytes from an ordered character
// range, stopping on a UTF-8 rune boundary. truncated reports that more bytes
// were available than the cap. maxBytes<=0 uses DefaultShortCopyMaxBytes.
func CharacterRangeTextBounded(src LogSource, cr CharacterRange, maxBytes int64) (text string, truncated bool) {
	if src == nil {
		return "", false
	}
	if maxBytes <= 0 {
		maxBytes = DefaultShortCopyMaxBytes
	}
	w := &charLimitWriter{limit: maxBytes}
	_, err := WriteCharacterRangeTo(context.Background(), w, src, cr, SelectionWriteOptions{})
	if err != nil && !errors.Is(err, errCharacterRangeLimit) {
		return string(w.buf), true
	}
	b := w.buf
	for len(b) > 0 {
		r, sz := utf8.DecodeLastRune(b)
		if r == utf8.RuneError && sz == 1 {
			b = b[:len(b)-1]
		} else {
			break
		}
	}
	return string(b), w.truncated
}

// ---- bounded wrapped layout and pointer mapping ----

func textRuneWidth(r rune, cellW, cjkW int32) int32 {
	if cellW <= 0 {
		cellW = 1
	}
	if r == '\t' {
		return cellW * 4
	}
	if gfx.IsCJKRune(r) {
		if cjkW <= 0 {
			cjkW = cellW * 2
		}
		return cjkW
	}
	return cellW
}

// wrapNextStart returns the next visual-segment start after startByte in line,
// or -1 when this segment reaches the end of line. It scans bounded runes only.
func wrapNextStart(line string, startByte int, maxWidth, cellW, cjkW int32) (next int, scanned int) {
	if startByte >= len(line) {
		return -1, 0
	}
	if startByte < 0 {
		startByte = 0
	}
	if maxWidth <= 0 {
		maxWidth = 1
	}
	width := int32(0)
	pos := startByte
	for pos < len(line) {
		r, sz := utf8.DecodeRuneInString(line[pos:])
		if sz <= 0 {
			sz = 1
		}
		rw := textRuneWidth(r, cellW, cjkW)
		if width > 0 && int64(width)+int64(rw) > int64(maxWidth) {
			return pos, scanned
		}
		width += rw
		pos += sz
		scanned += sz
	}
	return -1, scanned
}

// wrapSegments visits at most maxSegs visual segments starting at startByte.
func wrapSegments(line string, startByte int, maxWidth, cellW, cjkW int32, maxSegs int, visit func(start, end int, width int32) bool) (segments, scanned int) {
	if maxSegs <= 0 {
		return 0, 0
	}
	if maxWidth <= 0 {
		maxWidth = 1
	}
	if len(line) == 0 {
		visit(0, 0, 0)
		return 1, 0
	}
	if startByte < 0 || startByte >= len(line) {
		return 0, 0
	}
	pos := startByte
	for pos < len(line) && segments < maxSegs {
		segStart := pos
		width := int32(0)
		for pos < len(line) {
			r, sz := utf8.DecodeRuneInString(line[pos:])
			if sz <= 0 {
				sz = 1
			}
			rw := textRuneWidth(r, cellW, cjkW)
			if width > 0 && int64(width)+int64(rw) > int64(maxWidth) {
				break
			}
			width += rw
			pos += sz
			scanned += sz
		}
		segments++
		if !visit(segStart, pos, width) {
			break
		}
		if pos == segStart {
			break
		}
	}
	return segments, scanned
}

func linePrefixPx(line string, from, to int, cellW, cjkW int32) int32 {
	if to <= from {
		return 0
	}
	from = max(0, min(from, len(line)))
	to = max(from, min(to, len(line)))
	var px int32
	for pos := from; pos < to; {
		r, sz := utf8.DecodeRuneInString(line[pos:])
		if sz <= 0 {
			sz = 1
		}
		px += textRuneWidth(r, cellW, cjkW)
		pos += sz
	}
	return px
}

func lineByteAtVisualX(line string, vis textVisual, x, cellW, cjkW int32) int {
	start := max(0, min(vis.startByte, len(line)))
	end := max(start, min(vis.endByte, len(line)))
	if x <= vis.screenX0 {
		return start
	}
	cur := vis.screenX0
	for pos := start; pos < end; {
		r, sz := utf8.DecodeRuneInString(line[pos:])
		if sz <= 0 {
			sz = 1
		}
		rw := textRuneWidth(r, cellW, cjkW)
		if x < cur+rw/2 {
			return pos
		}
		if x < cur+rw {
			return min(pos+sz, end)
		}
		cur += rw
		pos += sz
	}
	return end
}

// SetWrap toggles soft wrapping. The logical top row and selection/search
// identity are preserved; wrapped visual lines never modify source text.
func (v *TextView) SetWrap(enabled bool) {
	if v == nil || v.wrap == enabled {
		return
	}
	if !enabled {
		v.wrapSavedRow, v.wrapSavedOK = v.Offset, true
	}
	v.wrap = enabled
	v.wrapTopByte = 0
	v.wrapHistory = v.wrapHistory[:0]
	v.hintOffset = -1
	if enabled {
		v.OffsetX = 0
		v.hMaxRowW = 0
		if v.wrapSavedOK && v.lastSrc != nil {
			v.syncSourceState(v.lastSrc)
			v.Offset = max(0, min(v.wrapSavedRow, max(0, v.count-1)))
		}
		v.wrapSavedOK = false
	}
}

// WrapEnabled reports whether soft wrapping is enabled.
func (v *TextView) WrapEnabled() bool { return v != nil && v.wrap }

func (v *TextView) wrapStepWidth() int32 {
	if v.wrapWidth > 0 {
		return v.wrapWidth
	}
	return 320
}

func (v *TextView) wrapNextVisual(row, byteOff int) (int, int, bool) {
	if v.lastSrc == nil || row < 0 || row >= v.lastSrc.Len() {
		return 0, 0, false
	}
	v.ensureInternal()
	line := v.lastSrc.At(row).Text
	if byteOff < 0 {
		byteOff = 0
	}
	byteOff = alignRuneDown(line, byteOff)
	if byteOff < len(line) {
		if next, _ := wrapNextStart(line, byteOff, v.wrapStepWidth(), v.charW, v.cjkW); next >= 0 {
			return row, next, true
		}
	}
	row++
	if row >= v.lastSrc.Len() {
		return 0, 0, false
	}
	return row, 0, true
}

// previousWrapStart recovers one visual segment when a jump, resize or
// history eviction left no exact predecessor. Never scan the full prefix.
func (v *TextView) previousWrapStart(line string, end int) int {
	pos := alignRuneDown(line, min(end, len(line)))
	var width int64
	for pos > 0 {
		r, n := utf8.DecodeLastRuneInString(line[:pos])
		rw := int64(textRuneWidth(r, v.charW, v.cjkW))
		if width > 0 && width+rw > int64(v.wrapStepWidth()) {
			break
		}
		pos -= n
		width += rw
	}
	return pos
}

// Walk back by at most a viewport so End and Follow include the actual
// last character even when the final row spans many screens.
func (v *TextView) followWrappedTail(src LogSource, n int) {
	v.wrapHistory = v.wrapHistory[:0]
	row := n - 1
	line := src.At(row).Text
	at := len(line)
	for left := v.visible; left > 0; left-- {
		at = v.previousWrapStart(line, at)
		if left == 1 {
			break
		}
		if at == 0 {
			if row == 0 {
				break
			}
			row--
			line = src.At(row).Text
			at = len(line)
		}
	}
	v.Offset, v.wrapTopByte = row, at
}

// scrollWrapLines moves the wrapped top visual anchor by delta lines.
func (v *TextView) scrollWrapLines(delta int) bool {
	if v == nil || !v.wrap || v.lastSrc == nil || delta == 0 {
		return false
	}
	v.syncSourceState(v.lastSrc)
	n := v.lastSrc.Len()
	if n <= 0 {
		return false
	}
	v.ensureInternal()
	row := max(0, min(v.Offset, n-1))
	line := v.lastSrc.At(row).Text
	byteOff := max(0, min(v.wrapTopByte, len(line)))
	byteOff = alignRuneDown(line, byteOff)
	if v.wrapTopByte == 0 {
		byteOff = 0
	}
	if delta > 0 {
		hist := v.wrapHistory
		moved := false
		for k := 0; k < delta; k++ {
			nr, nb, ok := v.wrapNextVisual(row, byteOff)
			if !ok {
				break
			}
			hist = append(hist, wrapAnchor{row: row, byte: byteOff})
			row, byteOff = nr, nb
			moved = true
		}
		if len(hist) > 256 {
			hist = append(hist[:0], hist[len(hist)-256:]...)
		}
		v.wrapHistory = hist
		if !moved {
			return false
		}
		v.Offset, v.wrapTopByte = row, byteOff
		v.Follow = false
		return true
	}
	moved := false
	for k := 0; k < -delta; k++ {
		if n := len(v.wrapHistory); n > 0 {
			a := v.wrapHistory[n-1]
			v.wrapHistory = v.wrapHistory[:n-1]
			row, byteOff = a.row, a.byte
			moved = true
			continue
		}
		if byteOff > 0 {
			byteOff = v.previousWrapStart(v.lastSrc.At(row).Text, byteOff)
			moved = true
			continue
		}
		if row > 0 {
			row--
			previous := v.lastSrc.At(row).Text
			byteOff = v.previousWrapStart(previous, len(previous))
			moved = true
			continue
		}
		break
	}
	if !moved {
		return false
	}
	v.Offset, v.wrapTopByte = row, byteOff
	v.Follow = false
	v.clampOffset()
	return true
}

func (v *TextView) visualAt(pt gfx.Point) (textVisual, bool) {
	for i := range v.visuals {
		vis := v.visuals[i]
		if pt.Y >= vis.rect.Top && pt.Y < vis.rect.Bottom && pt.X >= vis.rect.Left && pt.X < vis.rect.Right {
			return vis, true
		}
	}
	// Horizontal x may be outside the view while y still identifies a row
	// during drag; accept the closest row by y.
	for i := range v.visuals {
		vis := v.visuals[i]
		if pt.Y >= vis.rect.Top && pt.Y < vis.rect.Bottom {
			return vis, true
		}
	}
	return textVisual{}, false
}

func (v *TextView) visualForHit(id host.WidgetID) (textVisual, bool) {
	for i := range v.visuals {
		if v.visuals[i].hitID == id {
			return v.visuals[i], true
		}
	}
	return textVisual{}, false
}

func (v *TextView) caretAtVisual(vis textVisual, pt gfx.Point) (textCaret, bool) {
	if v.lastSrc == nil || vis.row < 0 || vis.row >= v.lastSrc.Len() {
		return textCaret{}, false
	}
	line := v.lastSrc.At(vis.row).Text
	if v.ShowLineNo && pt.X < vis.textLeft {
		return textCaret{row: vis.row, lineID: sourceLineID(v.lastSrc, vis.row), byteOff: len(line)}, true
	}
	off := lineByteAtVisualX(line, vis, pt.X, v.charW, v.cjkW)
	return textCaret{row: vis.row, lineID: sourceLineID(v.lastSrc, vis.row), byteOff: off}, true
}

// PointerDown starts a character selection at the hit row/visual segment and
// point. Shift extends the existing anchor. The host DragPressView path calls
// this on mouse down; scrollbar hits are handled before it by the caller.
func (v *TextView) PointerDown(id host.WidgetID, pt gfx.Point, shift bool) bool {
	if v == nil || v.lastSrc == nil || id == 0 {
		return false
	}
	v.syncSourceState(v.lastSrc)
	vis, ok := v.visualForHit(id)
	if !ok {
		return false
	}
	line := v.lastSrc.At(vis.row).Text
	gutter := v.ShowLineNo && pt.X < vis.textLeft
	var caret textCaret
	if gutter {
		caret = textCaret{row: vis.row, lineID: sourceLineID(v.lastSrc, vis.row), byteOff: len(line)}
	} else {
		off := lineByteAtVisualX(line, vis, pt.X, v.charW, v.cjkW)
		caret = textCaret{row: vis.row, lineID: sourceLineID(v.lastSrc, vis.row), byteOff: off}
	}
	v.charMode = true
	v.selected = false
	v.Anchor, v.Active = -1, -1
	v.selByID = false
	v.dragGutter = gutter
	v.dragGutterRow = vis.row
	if gutter {
		startByte := 0
		if shift && v.charSel.active {
			if a, ok := v.resolveCaret(v.lastSrc, v.charSel.anchor); ok {
				v.charSel = charSelection{active: true, anchor: a, activeCaret: caret}
				return true
			}
		}
		v.charSel = charSelection{active: true,
			anchor:      textCaret{row: vis.row, lineID: sourceLineID(v.lastSrc, vis.row), byteOff: startByte},
			activeCaret: caret}
		return true
	}
	if shift && v.charSel.active {
		a, ok := v.resolveCaret(v.lastSrc, v.charSel.anchor)
		if ok {
			v.charSel = charSelection{active: true, anchor: a, activeCaret: caret}
			return true
		}
	}
	v.charSel = charSelection{active: true, anchor: caret, activeCaret: caret}
	return true
}

// PointerDrag extends the active character selection to pt. Dragging outside
// the viewport scrolls vertically/horizontally in bounded steps without
// stealing scrollbar capture.
func (v *TextView) PointerDrag(pt gfx.Point) bool {
	if v == nil || v.lastSrc == nil || !v.charSel.active {
		return false
	}
	if v.dragGutter {
		vis, ok := v.visualAt(pt)
		if !ok {
			// Clamp above/below view.
			if pt.Y < v.view.Top {
				v.clampOffset()
				if v.Offset <= 0 {
					vis, ok = v.visualAt(gfx.Point{X: v.view.Left + 1, Y: v.view.Top + 1})
				}
			} else if pt.Y >= v.view.Bottom && len(v.visuals) > 0 {
				vis, ok = v.visuals[len(v.visuals)-1], true
			}
		}
		if ok {
			line := v.lastSrc.At(vis.row).Text
			caret := textCaret{row: vis.row, lineID: sourceLineID(v.lastSrc, vis.row), byteOff: len(line)}
			if vis.row < v.dragGutterRow {
				caret.byteOff = 0
				v.charSel.anchor = textCaret{row: v.dragGutterRow, lineID: sourceLineID(v.lastSrc, v.dragGutterRow), byteOff: len(v.lastSrc.At(v.dragGutterRow).Text)}
			} else {
				v.charSel.anchor = textCaret{row: v.dragGutterRow, lineID: sourceLineID(v.lastSrc, v.dragGutterRow), byteOff: 0}
			}
			v.charSel.activeCaret = caret
			return true
		}
	}
	scrolled := false
	if pt.Y < v.view.Top {
		if v.scrollWrapLines(-1) {
			scrolled = true
		} else if v.Offset > 0 {
			v.Offset--
			v.wrapTopByte = 0
			scrolled = true
		}
		if scrolled {
			row := v.Offset
			v.charSel.activeCaret = textCaret{row: row, lineID: sourceLineID(v.lastSrc, row), byteOff: 0}
			return true
		}
	}
	if pt.Y >= v.view.Bottom {
		if v.scrollWrapLines(1) {
			scrolled = true
		} else if v.Offset < v.maxOffset() {
			v.Offset++
			v.wrapTopByte = 0
			scrolled = true
		}
		if scrolled {
			if len(v.visuals) > 0 {
				vis := v.visuals[len(v.visuals)-1]
				v.charSel.activeCaret = textCaret{row: vis.row, lineID: sourceLineID(v.lastSrc, vis.row), byteOff: max(vis.startByte, vis.endByte)}
			} else {
				row := min(v.lastSrc.Len()-1, v.Offset+max(0, v.visible-1))
				line := v.lastSrc.At(row).Text
				v.charSel.activeCaret = textCaret{row: row, lineID: sourceLineID(v.lastSrc, row), byteOff: len(line)}
			}
			return true
		}
	}
	if !v.wrap && pt.X < v.view.Left {
		if v.ScrollHorizontal(-max(1, 4*v.charW)) {
			if len(v.visuals) > 0 {
				vis := v.visuals[0]
				v.charSel.activeCaret = textCaret{row: vis.row, lineID: sourceLineID(v.lastSrc, vis.row), byteOff: vis.startByte}
			}
			scrolled = true
		}
	} else if !v.wrap && pt.X >= v.view.Right {
		if v.ScrollHorizontal(max(1, 4*v.charW)) {
			if len(v.visuals) > 0 {
				vis := v.visuals[len(v.visuals)-1]
				v.charSel.activeCaret = textCaret{row: vis.row, lineID: sourceLineID(v.lastSrc, vis.row), byteOff: vis.endByte}
			}
			scrolled = true
		}
	}
	if scrolled {
		return true
	}
	vis, ok := v.visualAt(pt)
	if !ok {
		return false
	}
	caret, ok := v.caretAtVisual(vis, pt)
	if !ok {
		return false
	}
	v.charSel.activeCaret = caret
	return true
}

// drawWrapped lays out only the visual lines needed to fill the viewport. It
// never constructs an all-document visual-line list and never scans past the
// viewport's bounded wrapped slices.
func (v *TextView) drawWrapped(f *host.Frame, id host.WidgetID, cmd host.CommandID, b, view gfx.Rect, needVBar bool, lineH int32, c gfx.Theme, font gfx.Font, src LogSource) {
	px := f.Px
	n := v.count
	oldWidth := v.wrapWidth
	v.wrapWidth = 0
	v.hMaxOff = 0
	v.hTravel = 0
	v.OffsetX = 0
	v.visuals = v.visuals[:0]
	v.lastWrapBytes = 0
	v.view = view
	v.visible = max(1, int((view.Bottom-view.Top)/lineH))
	if v.Offset >= n && n > 0 {
		v.Offset = n - 1
	}
	v.clampOffset()
	if cmd != 0 {
		v.barID = host.HashID(id, 2)
		v.hbarID = 0
	}
	f.Fill(b, c.CardSurface)
	if n == 0 {
		f.Text(b, gfx.FontBody, c.Muted, "暂无文本", gfx.AlignCenter)
		v.bar = ScrollBar{}
		return
	}
	// Keep the top logical line anchor valid after resizing/DPI changes.
	if v.Offset < 0 {
		v.Offset = 0
	}
	topLine := src.At(v.Offset).Text
	if v.wrapTopByte < 0 || v.wrapTopByte >= len(topLine) {
		v.wrapTopByte = 0
	}
	v.wrapTopByte = alignRuneDown(topLine, v.wrapTopByte)
	gutter := int32(0)
	if v.ShowLineNo {
		gutter = max(px(44), px(10)+int32(len(intToDecimalString(n)))*v.charW)
		f.Fill(rect(b.Left, b.Top, b.Left+gutter, view.Bottom), c.Bar)
	}
	textLeft := b.Left + gutter + px(4)
	if textLeft >= view.Right {
		textLeft = view.Right
	}
	textW := max(int32(1), view.Right-textLeft)
	v.wrapWidth = textW
	if v.Follow {
		v.followWrappedTail(src, n)
	}
	if oldWidth > 0 && oldWidth != textW {
		v.wrapHistory = v.wrapHistory[:0]
	}
	cr, hasChar := v.resolvedCharSelection(src)
	visuals := 0
	scanned := 0
	row := v.Offset
	startByte := v.wrapTopByte
	for row < n && visuals < v.visible {
		line := src.At(row).Text
		key := sourceLineID(src, row)
		if key == 0 {
			key = uint64(row + 1)
		}
		baseRID := host.HashID(host.HashID(id, 1), key)
		// Key reusable slices by viewport slot, never by document row.
		slot := row - v.Offset
		rowMatches := v.visMatches[slot][:0]
		for _, m := range v.search.matches {
			if m.Index == row {
				rowMatches = append(rowMatches, m)
			}
		}
		v.visMatches[slot] = rowMatches
		selLo, selHi, selOK := 0, 0, false
		if hasChar {
			selLo, selHi, selOK = charSelectionRow(cr, row, len(line))
		}
		selectedLine := v.hasSelection() && row >= min(v.Anchor, v.Active) && row <= max(v.Anchor, v.Active)
		start := startByte
		segCount, segScanned := wrapSegments(line, start, textW, v.charW, v.cjkW, v.visible-visuals, func(sb, eb int, width int32) bool {
			sy := view.Top + int32(visuals)*lineH
			rowRect := rect(view.Left, sy, view.Right, sy+lineH)
			segID := baseRID
			if sb > 0 {
				segID = host.HashID(baseRID, uint64(sb+1))
			}
			var st host.State
			if cmd != 0 {
				st = f.Hit(segID, cmd, rowRect)
				v.hits[segID] = textHit{row: row, lineID: key}
			}
			fill := c.CardSurface
			if row%2 != 0 {
				fill = c.Stripe
			}
			if st.Hovered {
				fill = c.Hover
			}
			if selectedLine {
				fill = c.AccentSoft
			}
			f.Fill(rowRect, fill)
			if v.ShowLineNo && sb == 0 {
				f.Text(rect(b.Left, sy, b.Left+gutter-px(4), sy+lineH), gfx.FontMono, c.Muted, intToDecimalString(row+1), gfx.AlignRight)
			}
			textRect := rect(textLeft, sy, view.Right, sy+lineH)
			if textRect.Right > textRect.Left {
				f.WithClip(textRect, func() {
					if selOK {
						lo, hi := max(selLo, sb), min(selHi, eb)
						if hi > lo {
							pxLo := linePrefixPx(line, sb, lo, v.charW, v.cjkW)
							pxHi := linePrefixPx(line, lo, hi, v.charW, v.cjkW)
							f.Fill(rect(textLeft+pxLo, sy, textLeft+pxLo+pxHi, sy+lineH), c.AccentSoft)
						}
					}
					for _, m := range rowMatches {
						s0, s1 := max(m.StartByte, sb), min(m.EndByte, eb)
						if s1 <= s0 {
							continue
						}
						px0 := linePrefixPx(line, sb, s0, v.charW, v.cjkW)
						hw := linePrefixPx(line, s0, s1, v.charW, v.cjkW)
						isCur := false
						if cm, ok := v.search.currentMatch(); ok {
							isCur = cm.LineID == m.LineID && cm.StartByte == m.StartByte && (m.LineID != 0 || cm.Index == m.Index)
						}
						bg := c.WarningBg
						if isCur {
							bg = c.AccentSoft
						}
						if hw > 0 && textLeft+px0+hw > textLeft && textLeft+px0 < view.Right {
							f.Fill(rect(textLeft+px0, sy+px(2), textLeft+px0+hw, sy+lineH-px(2)), bg)
						}
					}
					if eb > sb {
						drawR := rect(textLeft, sy, max(textLeft+1, textLeft+width+px(4)), sy+lineH)
						f.Text(drawR, gfx.FontMono, c.Text, line[sb:eb], gfx.AlignLeft)
					}
				})
			}
			v.visuals = append(v.visuals, textVisual{
				row: row, lineID: key, startByte: sb, endByte: eb,
				screenX0: textLeft, textLeft: textLeft, rect: rowRect, hitID: segID,
			})
			visuals++
			return visuals < v.visible
		})
		scanned += segScanned
		if segCount == 0 {
			break
		}
		if visuals >= v.visible {
			break
		}
		row++
		startByte = 0
	}
	v.lastWrapBytes = scanned
	track := rect(b.Right-px(12), b.Top, b.Right, view.Bottom)
	if needVBar {
		v.bar.Draw(f, v.barID, cmd, track, n, v.visible, v.Offset)
	} else {
		v.bar = ScrollBar{}
	}
}
