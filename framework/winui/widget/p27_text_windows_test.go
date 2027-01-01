package widget

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/soldors/winui/gfx"
)

func p27VisualForRow(tv *TextView, row int) (textVisual, bool) {
	for _, vis := range tv.visuals {
		if vis.row == row {
			return vis, true
		}
	}
	return textVisual{}, false
}

func p27VisualContainingY(tv *TextView, y int32) (textVisual, bool) {
	for _, vis := range tv.visuals {
		if y >= vis.rect.Top && y < vis.rect.Bottom {
			return vis, true
		}
	}
	return textVisual{}, false
}

func p27VisualForByte(tv *TextView, row, byteOff int) (textVisual, bool) {
	for _, vis := range tv.visuals {
		if vis.row == row && byteOff >= vis.startByte && byteOff <= vis.endByte {
			return vis, true
		}
	}
	return textVisual{}, false
}

func TestP27CharacterSelectionRangesCopyAndEviction(t *testing.T) {
	lines := []string{"alpha 中文 😀 tail", "第二行 emoji 😀 end", "", "last"}
	src := NewBoundedLogSource(BoundedLogConfig{MaxLines: 32, MaxBytes: 1 << 20, MaxLineBytes: 1 << 20})
	for _, l := range lines {
		src.AppendLine(l)
	}
	tv := &TextView{}
	tv.SetCharacterSelectionEnabled(true)
	tv.SetSource(nil, src)
	if !tv.CharacterSelectionEnabled() {
		t.Fatal("character selection opt-in not enabled")
	}
	idx := strings.Index(lines[0], "中文")
	if idx < 0 || !tv.SetCharacterSelection(0, idx, 0, idx+len("中文")) {
		t.Fatal("same-line character selection failed")
	}
	aRow, aByte, bRow, bByte, ok := tv.CharacterSelection()
	if !ok || aRow != 0 || bRow != 0 || aByte != idx || bByte != idx+len("中文") {
		t.Fatalf("same-line selection=%d:%d-%d:%d ok=%v", aRow, aByte, bRow, bByte, ok)
	}
	if got, tr := tv.SelectedTextBounded(src, 0); got != "中文" || tr {
		t.Fatalf("same-line copy=%q trunc=%v", got, tr)
	}
	// Reverse direction preserves anchor/active but copies in document order.
	if !tv.SetCharacterSelection(0, idx+len("中文"), 0, idx) {
		t.Fatal("reverse selection failed")
	}
	aRow, aByte, bRow, bByte, _ = tv.CharacterSelection()
	if aByte != idx+len("中文") || bByte != idx {
		t.Fatalf("reverse selection=%d:%d-%d:%d", aRow, aByte, bRow, bByte)
	}
	if got, _ := tv.SelectedTextBounded(src, 0); got != "中文" {
		t.Fatalf("reverse copy=%q", got)
	}
	// Mid-rune offsets round down to valid UTF-8 boundaries.
	if !tv.SetCharacterSelection(0, idx+1, 0, idx+2) {
		t.Fatal("mid-rune selection rejected")
	}
	_, aByte, _, bByte, _ = tv.CharacterSelection()
	if aByte != idx || bByte != idx {
		t.Fatalf("mid-rune offsets not aligned: %d,%d want %d", aByte, bByte, idx)
	}
	if _, ok := tv.CurrentMatch(); ok {
		t.Fatal("unexpected current match")
	}
	if tv.SetCharacterSelection(-1, 0, 0, 0) || tv.SetCharacterSelection(0, 0, 99, 0) {
		t.Fatal("out-of-range character selection accepted")
	}
	// Cross-line selection including Chinese, emoji and an empty line.
	start := strings.Index(lines[0], "中文")
	end := strings.Index(lines[1], "emoji")
	if !tv.SetCharacterSelection(0, start, 1, end) {
		t.Fatal("cross-line selection failed")
	}
	want := lines[0][start:] + "\n" + lines[1][:end]
	if got, tr := tv.SelectedTextBounded(src, 0); got != want || tr {
		t.Fatalf("cross-line copy=%q want %q trunc=%v", got, want, tr)
	}
	if !tv.SetCharacterSelection(0, len(lines[0]), 3, 2) {
		t.Fatal("empty-line spanning selection failed")
	}
	want = lines[0][len(lines[0]):] + "\n" + lines[1] + "\n" + lines[2] + "\n" + lines[3][:2]
	if got, tr := tv.SelectedTextBounded(src, 0); got != want || tr {
		t.Fatalf("empty-line copy=%q want %q trunc=%v", got, want, tr)
	}
	cr, ok := tv.CharacterRange(src)
	if !ok || cr.StartLine != 0 || cr.StartByte != len(lines[0]) || cr.EndLine != 3 || cr.EndByte != 2 {
		t.Fatalf("character range=%+v ok=%v", cr, ok)
	}
	// Bounded copy never splits a UTF-8 rune and preserves cap semantics.
	small, tr := tv.SelectedTextBounded(src, 5)
	if !tr || len(small) > 5 || !utf8.ValidString(small) {
		t.Fatalf("bounded char copy=%q len=%d trunc=%v valid=%v", small, len(small), tr, utf8.ValidString(small))
	}
	// Streaming output matches bounded copy with a deliberately short writer.
	sw := &shortAcceptWriter{maxPerCall: 3, failAfter: -1}
	n, err := tv.WriteSelectedTo(context.Background(), sw, src, SelectionWriteOptions{ChunkBytes: 7})
	if err != nil || int(n) != len(want) || sw.buf.String() != want {
		t.Fatalf("stream char selection n=%d err=%v got=%q want=%q", n, err, sw.buf.String(), want)
	}
	// Cancellation before stream writes nothing.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var zero bytes.Buffer
	if n, err := tv.WriteSelectedTo(ctx, &zero, src, SelectionWriteOptions{}); n != 0 || err == nil || zero.Len() != 0 {
		t.Fatalf("canceled char stream n=%d err=%v len=%d", n, err, zero.Len())
	}
	// Same-line character selection with streamed fallback.
	tv.SetCharacterSelection(0, idx, 0, idx+len("中文"))
	if got, _ := tv.CharacterRange(src); got.StartLine != 0 || got.StartByte != idx || got.EndByte != idx+len("中文") {
		t.Fatalf("same-line range=%+v", got)
	}
	if got, tr := tv.SelectedTextBounded(src, 1); got != "" || !tr {
		t.Fatalf("tiny cap=%q trunc=%v", got, tr)
	}

	// Stable line-ID selection shrinks when head eviction removes old rows and
	// clears when every selected row is gone; it never selects replacement rows.
	ev := NewBoundedLogSource(BoundedLogConfig{MaxLines: 4, MaxBytes: 1 << 20, MaxLineBytes: 4096})
	for i := 0; i < 5; i++ {
		ev.AppendLine(fmt.Sprintf("L%d", i))
	}
	evView := &TextView{}
	evView.SetCharacterSelectionEnabled(true)
	evView.SetSource(nil, ev)
	if evView.SetCharacterSelection(0, 0, 3, 2) == false {
		t.Fatal("eviction initial selection failed")
	}
	checkSel := func(want string) {
		t.Helper()
		got, _ := evView.SelectedTextBounded(ev, 0)
		if got != want {
			t.Fatalf("eviction selection=%q want %q stats=%+v", got, want, ev.Stats())
		}
	}
	checkSel("L1\nL2\nL3\nL4")
	ev.AppendLine("L5")
	checkSel("L2\nL3\nL4")
	ev.AppendLine("L6")
	checkSel("L3\nL4")
	ev.AppendLine("L7")
	checkSel("L4")
	ev.AppendLine("L8")
	if got, _ := evView.SelectedTextBounded(ev, 0); got != "" {
		t.Fatalf("fully evicted selection=%q", got)
	}
	if _, _, _, _, ok := evView.CharacterSelection(); ok {
		t.Fatal("fully evicted character selection still reported")
	}
	// Reset/generation change and explicit source replacement clear selection.
	evView.SetCharacterSelection(0, 0, 0, 2)
	ev.Reset()
	if got, _ := evView.SelectedTextBounded(ev, 0); got != "" {
		t.Fatalf("reset kept selection %q", got)
	}
	ev.AppendLine("new")
	evView.SetCharacterSelection(0, 0, 0, 3)
	evView.SetSource(nil, NewBoundedLogSource(BoundedLogConfig{MaxLines: 4}))
	if _, _, _, _, ok := evView.CharacterSelection(); ok {
		t.Fatal("source replacement kept character selection")
	}
	// Switching to legacy line selection clears character selection.
	evView.SetSource(nil, ev)
	evView.SetCharacterSelection(0, 0, 0, 1)
	evView.SetSelection(0, 0)
	if _, _, _, _, ok := evView.CharacterSelection(); ok {
		t.Fatal("line selection kept character selection")
	}
	if got, _ := evView.SelectedTextBounded(ev, 0); got != "new" {
		t.Fatalf("line selection after char mode=%q", got)
	}
}

func TestP27CharacterPointerDragWrapGutterAndTabs(t *testing.T) {
	f, _ := p15OffscreenDIB(t, 96, false, 560, 360)
	line0 := "alpha 中文 😀 tail"
	line1 := "a\tb中文组合 " + strings.Repeat("wrap-segment-", 16) + "😀end"
	lines := []string{line0, line1, "", "last line"}
	src := NewBoundedLogSource(BoundedLogConfig{MaxLines: 16, MaxBytes: 1 << 20, MaxLineBytes: 1 << 20})
	for _, l := range lines {
		src.AppendLine(l)
	}
	tv := &TextView{ShowLineNo: true}
	tv.SetCharacterSelectionEnabled(true)
	tv.SetSource(nil, src)
	tv.Draw(f, 1, 0, f.Bounds, src)
	vis0, ok := p27VisualForRow(tv, 0)
	if !ok {
		t.Fatal("missing row0 visual")
	}
	idx := strings.Index(line0, "中文")
	x := vis0.screenX0 + linePrefixPx(line0, vis0.startByte, idx, tv.charW, tv.cjkW)
	if !tv.PointerDown(vis0.hitID, gfx.Point{X: x + 1, Y: (vis0.rect.Top + vis0.rect.Bottom) / 2}, false) {
		t.Fatal("PointerDown row0 failed")
	}
	_, aByte, _, bByte, ok := tv.CharacterSelection()
	if !ok || aByte != idx || bByte != idx {
		t.Fatalf("click before CJK boundary=%d/%d want %d", aByte, bByte, idx)
	}
	// Drag to after 中文 (reverse drag from start to end).
	xEnd := vis0.screenX0 + linePrefixPx(line0, vis0.startByte, idx+len("中文"), tv.charW, tv.cjkW)
	if !tv.PointerDrag(gfx.Point{X: xEnd, Y: (vis0.rect.Top + vis0.rect.Bottom) / 2}) {
		t.Fatal("PointerDrag failed")
	}
	if got, _ := tv.SelectedTextBounded(src, 0); got != "中文" {
		t.Fatalf("pointer-selected text=%q", got)
	}
	// Reverse drag back to the start.
	tv.PointerDown(vis0.hitID, gfx.Point{X: xEnd, Y: (vis0.rect.Top + vis0.rect.Bottom) / 2}, false)
	tv.PointerDrag(gfx.Point{X: x + 1, Y: (vis0.rect.Top + vis0.rect.Bottom) / 2})
	_, aByte, _, bByte, _ = tv.CharacterSelection()
	if aByte != idx+len("中文") || bByte != idx {
		t.Fatalf("reverse pointer selection=%d/%d", aByte, bByte)
	}
	if got, _ := tv.SelectedTextBounded(src, 0); got != "中文" {
		t.Fatalf("reverse pointer copy=%q", got)
	}
	// Emoji boundary: click after full emoji and copy valid UTF-8.
	emoji := strings.Index(line0, "😀")
	xEmojiEnd := vis0.screenX0 + linePrefixPx(line0, vis0.startByte, emoji+len("😀"), tv.charW, tv.cjkW)
	tv.PointerDown(vis0.hitID, gfx.Point{X: xEmojiEnd, Y: (vis0.rect.Top + vis0.rect.Bottom) / 2}, false)
	_, aByte, _, bByte, _ = tv.CharacterSelection()
	if aByte != emoji+len("😀") || bByte != emoji+len("😀") || !utf8.ValidString(line0[:aByte]) {
		t.Fatalf("emoji caret=%d want %d", aByte, emoji+len("😀"))
	}
	// Cross-line drag includes empty line in document order.
	startByte := strings.Index(line0, "中文")
	xStart := vis0.screenX0 + linePrefixPx(line0, vis0.startByte, startByte, tv.charW, tv.cjkW)
	tv.PointerDown(vis0.hitID, gfx.Point{X: xStart, Y: (vis0.rect.Top + vis0.rect.Bottom) / 2}, false)
	visLast, ok := p27VisualForRow(tv, 3)
	if !ok {
		t.Fatal("missing row3 visual")
	}
	lastEnd := len(lines[3])
	xLast := visLast.screenX0 + linePrefixPx(lines[3], visLast.startByte, lastEnd, tv.charW, tv.cjkW)
	if !tv.PointerDrag(gfx.Point{X: xLast, Y: (visLast.rect.Top + visLast.rect.Bottom) / 2}) {
		t.Fatal("cross-line pointer drag failed")
	}
	wantCross := line0[startByte:] + "\n" + line1 + "\n" + lines[2] + "\n" + lines[3]
	if got, _ := tv.SelectedTextBounded(src, 0); got != wantCross {
		t.Fatalf("cross-line pointer copy mismatch len=%d want=%d", len(got), len(wantCross))
	}
	// Click in the line-number gutter selects the whole logical line; dragging
	// across gutters selects whole logical lines.
	vis1, ok := p27VisualForRow(tv, 1)
	if !ok {
		t.Fatal("missing row1 visual")
	}
	gx := vis1.rect.Left + 2
	if !tv.PointerDown(vis1.hitID, gfx.Point{X: gx, Y: (vis1.rect.Top + vis1.rect.Bottom) / 2}, false) {
		t.Fatal("gutter PointerDown failed")
	}
	if got, _ := tv.SelectedTextBounded(src, 0); got != line1 {
		t.Fatalf("gutter line selection len=%d want=%d", len(got), len(line1))
	}
	vis2, ok := p27VisualForRow(tv, 2)
	if !ok {
		t.Fatal("missing row2 visual")
	}
	tv.PointerDrag(gfx.Point{X: vis2.rect.Left + 2, Y: (vis2.rect.Top + vis2.rect.Bottom) / 2})
	if got, _ := tv.SelectedTextBounded(src, 0); got != line1+"\n"+lines[2] {
		t.Fatalf("gutter multi-line selection mismatch: %q", got)
	}
	// Tab width maps to the byte after the tab, not a fractional rune offset.
	tabVis, ok := p27VisualForRow(tv, 1)
	if !ok {
		t.Fatal("missing tab row visual")
	}
	xTab := tabVis.screenX0 + linePrefixPx(line1, tabVis.startByte, 2, tv.charW, tv.cjkW)
	tv.PointerDown(tabVis.hitID, gfx.Point{X: xTab, Y: (tabVis.rect.Top + tabVis.rect.Bottom) / 2}, false)
	_, aByte, _, bByte, _ = tv.CharacterSelection()
	if aByte != 2 || bByte != 2 {
		t.Fatalf("tab click byte=%d/%d want 2", aByte, bByte)
	}

	// Soft wrap: a single logical line becomes multiple visual rows, logical
	// segment bytes concatenate without gaps, and selecting across those visual
	// rows still copies one logical byte interval without injected newlines.
	tv.SetWrap(true)
	tv.Draw(f, 1, 0, f.Bounds, src)
	segs := []textVisual{}
	for _, vis := range tv.visuals {
		if vis.row == 1 {
			segs = append(segs, vis)
		}
	}
	if len(segs) < 2 {
		t.Fatalf("long Chinese/emoji line did not wrap: segments=%d lineLen=%d", len(segs), len(line1))
	}
	var rebuilt strings.Builder
	for i, seg := range segs {
		if i > 0 && seg.startByte != segs[i-1].endByte {
			t.Fatalf("wrap gap/overlap: prevEnd=%d start=%d", segs[i-1].endByte, seg.startByte)
		}
		if seg.startByte < 0 || seg.endByte > len(line1) || seg.endByte < seg.startByte {
			t.Fatalf("bad wrapped segment %d..%d", seg.startByte, seg.endByte)
		}
		rebuilt.WriteString(line1[seg.startByte:seg.endByte])
	}
	if rebuilt.String() != line1 || src.At(1).Text != line1 {
		t.Fatal("wrap changed source or dropped bytes")
	}
	// Clicking the continuation segment maps into original line bytes; dragging
	// across visual segments copies a contiguous byte interval.
	cont := segs[1]
	tv.PointerDown(cont.hitID, gfx.Point{X: cont.screenX0 + 1, Y: (cont.rect.Top + cont.rect.Bottom) / 2}, false)
	_, aByte, _, bByte, ok = tv.CharacterSelection()
	if !ok || aByte != cont.startByte || bByte != cont.startByte {
		t.Fatalf("wrapped continuation click=%d/%d want %d", aByte, bByte, cont.startByte)
	}
	// Drag to the start of the next segment.
	next := segs[2]
	tv.PointerDrag(gfx.Point{X: next.screenX0 + 1, Y: (next.rect.Top + next.rect.Bottom) / 2})
	_, aByte, _, bByte, _ = tv.CharacterSelection()
	if bByte != next.startByte || bByte <= aByte {
		t.Fatalf("wrapped drag=%d..%d want end at next segment %d", aByte, bByte, next.startByte)
	}
	if got, _ := tv.SelectedTextBounded(src, 0); got != line1[aByte:bByte] {
		t.Fatal("wrapped selection copy mismatch")
	}
	if tv.ScrollHorizontal(10) || tv.OffsetX != 0 {
		t.Fatal("wrapped view allowed horizontal scroll")
	}
}

func TestP27WrapLazyLayoutLogicalAnchorSearchAndJump(t *testing.T) {
	long := "LOG " + strings.Repeat("中文字符 😀 token ", 120) + "TAIL_NEEDLE"
	lines := []string{"first", long, "third", "fourth", strings.Repeat("line", 200)}
	src := NewBoundedLogSource(BoundedLogConfig{MaxLines: 16, MaxBytes: 8 << 20, MaxLineBytes: 4 << 20})
	for _, l := range lines {
		src.AppendLine(l)
	}
	f, _ := p15OffscreenDIB(t, 96, false, 520, 320)
	tv := &TextView{ShowLineNo: true}
	tv.SetWrap(true)
	tv.SetSource(nil, src)
	tv.Draw(f, 1, 0, f.Bounds, src)
	if !tv.WrapEnabled() || tv.OffsetX != 0 || tv.hTravel != 0 || len(tv.visuals) == 0 || len(tv.visuals) > tv.visible {
		t.Fatalf("wrap initial state enabled=%v offsetX=%d hTravel=%d visuals=%d visible=%d", tv.WrapEnabled(), tv.OffsetX, tv.hTravel, len(tv.visuals), tv.visible)
	}
	for i, vis := range tv.visuals {
		if i > 0 && vis.rect.Top < tv.visuals[i-1].rect.Bottom {
			t.Fatalf("overlapping wrapped visual rows: %+v / %+v", tv.visuals[i-1].rect, vis.rect)
		}
	}
	// Search and jump remain logical-row based and are independent of wrapping.
	tv.SetSearch(nil, src, "TAIL_NEEDLE", true, SearchOptions{MaxMatches: 8, BatchLines: 64})
	for tv.StepSearchBatch(src) {
	}
	tv.NextMatch(nil, src)
	m, ok := tv.CurrentMatch()
	if !ok || m.Index != 1 || m.StartByte != strings.Index(long, "TAIL_NEEDLE") {
		t.Fatalf("wrapped search match=%+v ok=%v", m, ok)
	}
	lineNo, col, locOK := tv.CurrentMatchPosition(src)
	if !locOK || lineNo != 2 || col != utf8.RuneCountInString(long[:m.StartByte])+1 {
		t.Fatalf("wrapped match pos=%d:%d ok=%v", lineNo, col, locOK)
	}
	if !tv.JumpToLine(4) || tv.Offset != 3 || tv.Follow {
		t.Fatalf("JumpToLine after wrap offset=%d follow=%v", tv.Offset, tv.Follow)
	}
	before := tv.Offset
	if tv.JumpToLine(99) || tv.Offset != before {
		t.Fatal("invalid wrapped jump moved offset")
	}
	if !tv.SetCharacterSelection(1, 10, 1, 40) {
		t.Fatal("wrapped character selection failed")
	}
	selText, _ := tv.SelectedTextBounded(src, 0)
	if selText != long[10:40] {
		t.Fatalf("wrapped selection copy changed bytes")
	}
	// Width and DPI changes preserve logical row and original byte selection.
	anchorRow := tv.Offset
	f2, _ := p15OffscreenDIB(t, 144, false, 620, 380)
	tv.Draw(f2, 1, 0, f2.Bounds, src)
	if tv.Offset != anchorRow {
		t.Fatalf("DPI/width change moved logical anchor %d -> %d", anchorRow, tv.Offset)
	}
	if got, _ := tv.SelectedTextBounded(src, 0); got != long[10:40] {
		t.Fatal("DPI/width change changed character selection")
	}
	// Toggling wrap off and on keeps the logical row anchor and source bytes.
	tv.SetWrap(false)
	tv.Draw(f2, 1, 0, f2.Bounds, src)
	if tv.WrapEnabled() || anchorRow < tv.Offset || anchorRow >= tv.Offset+max(1, tv.VisibleRows()) {
		t.Fatalf("wrap off lost logical anchor row %d: offset=%d visible=%d", anchorRow, tv.Offset, tv.VisibleRows())
	}
	if got, _ := tv.SelectedTextBounded(src, 0); got != long[10:40] {
		t.Fatal("wrap off changed character selection")
	}
	tv.SetWrap(true)
	tv.Draw(f2, 1, 0, f2.Bounds, src)
	if tv.Offset != anchorRow || src.At(1).Text != long {
		t.Fatalf("wrap on moved anchor or changed source: offset=%d want=%d", tv.Offset, anchorRow)
	}

	// A 16 MiB single line with a fixed viewport must scan only the bounded
	// slices needed for visible wrapped rows, never the whole line per frame.
	hugeLine := strings.Repeat("x", 16<<20)
	hugeSrc := NewBoundedLogSource(BoundedLogConfig{MaxLines: 2, MaxBytes: 20 << 20, MaxLineBytes: 20 << 20})
	hugeSrc.AppendLine(hugeLine)
	huge := &TextView{}
	huge.SetWrap(true)
	huge.SetSource(nil, hugeSrc)
	f3, _ := p15OffscreenDIB(t, 96, false, 420, 240)
	huge.Draw(f3, 1, 0, f3.Bounds, hugeSrc)
	if huge.lastWrapBytes <= 0 || huge.lastWrapBytes > 64*1024 || len(huge.visuals) > huge.visible {
		t.Fatalf("wrapped 16MiB layout not bounded: bytes=%d visuals=%d visible=%d", huge.lastWrapBytes, len(huge.visuals), huge.visible)
	}
	firstBytes := huge.lastWrapBytes
	huge.Draw(f3, 1, 0, f3.Bounds, hugeSrc)
	if huge.lastWrapBytes <= 0 || huge.lastWrapBytes > firstBytes*2+1024 {
		t.Fatalf("steady wrapped 16MiB layout rescanned unexpectedly: %d vs %d", huge.lastWrapBytes, firstBytes)
	}
	// Wheel down inside a long wrapped line advances anchored visual lines;
	// wheel up returns to the top through bounded anchor history.
	pt := gfx.Point{X: huge.ViewRect().Left + 20, Y: huge.ViewRect().Top + 20}
	if !huge.Wheel(pt, -120) {
		t.Fatal("wrapped wheel down did not move")
	}
	huge.Draw(f3, 1, 0, f3.Bounds, hugeSrc)
	if huge.Offset != 0 || huge.wrapTopByte <= 0 {
		t.Fatalf("wrapped wheel down anchor offset=%d byte=%d", huge.Offset, huge.wrapTopByte)
	}
	if !huge.Wheel(pt, 120) {
		t.Fatal("wrapped wheel up did not move")
	}
	huge.Draw(f3, 1, 0, f3.Bounds, hugeSrc)
	if huge.Offset != 0 || huge.wrapTopByte != 0 {
		t.Fatalf("wrapped wheel up did not return to top: offset=%d byte=%d", huge.Offset, huge.wrapTopByte)
	}
}

type p27GeneratedSource struct {
	n     int
	calls int
}

func (s *p27GeneratedSource) Len() int { return s.n }
func (s *p27GeneratedSource) At(i int) LogEntry {
	s.calls++
	if i < 0 || i >= s.n {
		return LogEntry{}
	}
	return LogEntry{Text: fmt.Sprintf("generated row %08d short text", i)}
}

func TestP27FixedViewportAllocationsNotProportionalToTotal(t *testing.T) {
	f, _ := p15OffscreenDIB(t, 96, false, 520, 300)
	box := f.Bounds
	tv := &TextView{ShowLineNo: true}
	small := &p27GeneratedSource{n: 1000}
	large := &p27GeneratedSource{n: 1_000_000}
	// Warm fonts, scratch masks, hint/visual slices once.
	tv.Draw(f, 1, 0, box, small)
	v := tv.visuals
	gfx.Flush()
	measure := func(src *p27GeneratedSource) (allocs float64, atCalls int) {
		src.calls = 0
		allocs = testing.AllocsPerRun(12, func() {
			tv.Draw(f, 1, 0, box, src)
		})
		return allocs, src.calls / (12 + 1)
	}
	smallAllocs, smallAt := measure(small)
	largeAllocs, largeAt := measure(large)
	t.Logf("P27 fixed viewport allocations: rows=1000 allocs=%.1f at/frame=%d; rows=1000000 allocs=%.1f at/frame=%d",
		smallAllocs, smallAt, largeAllocs, largeAt)
	if smallAt != largeAt || smallAt <= 0 || smallAt > 64 {
		t.Fatalf("viewport source reads depend on total rows: small=%d large=%d", smallAt, largeAt)
	}
	if largeAllocs > smallAllocs+8 {
		t.Fatalf("fixed viewport allocations scale with total data: small=%.1f large=%.1f", smallAllocs, largeAllocs)
	}
	// Ensure Draw did not retain all-document visual rows or hint slices.
	if len(tv.visuals) > tv.VisibleRows()+1 || len(v) > tv.VisibleRows()+1 {
		t.Fatalf("TextView retained unbounded visual rows: now=%d cached=%d visible=%d", len(tv.visuals), len(v), tv.VisibleRows())
	}
}

func TestP27SearchRevealsLongMatch(t *testing.T) {
	f, _ := p15OffscreenDIB(t, 96, false, 460, 240)
	prefix := strings.Repeat("汉字😀\t", 16000)
	src := NewBoundedLogSource(BoundedLogConfig{MaxLines: 4, MaxBytes: 1 << 20, MaxLineBytes: 1 << 20})
	src.AppendLine(prefix + "needle" + strings.Repeat("x", 8192))
	for _, wrap := range []bool{true, false} {
		var tv TextView
		tv.SetSource(nil, src)
		tv.SetWrap(wrap)
		tv.Draw(f, 1, 0, f.Bounds, src)
		tv.SetSearch(nil, src, "needle", true, SearchOptions{})
		for tv.StepSearchBatch(src) {
		}
		if !tv.NextMatch(nil, src) {
			t.Fatal("navigation refused")
		}
		tv.Draw(f, 1, 0, f.Bounds, src)
		if vis, ok := p27VisualForByte(&tv, 0, len(prefix)); !ok || vis.endByte <= len(prefix) {
			t.Errorf("wrap=%t: cursor moved but match offscreen, x=%d top=%d", wrap, tv.OffsetX, tv.wrapTopByte)
		}
	}
}

func TestP27SearchBatchHardBoundary(t *testing.T) {
	first := strings.Repeat("x", defaultSearchBatchBytes-1)
	second := strings.Repeat("a", 500) + "汉字"
	b := runSearchBatchBudget(nil, func(row int) (string, uint64) { return []string{first, second}[row], 0 }, 0, 0, 2, "汉字", "汉字", false, 4, defaultSearchBatchBytes, nil)
	if b.bytesRead > defaultSearchBatchBytes {
		t.Fatalf("batch %d > %d", b.bytesRead, defaultSearchBatchBytes)
	}
}

func TestP27WrappedScrollingAfterHistoryAndEnd(t *testing.T) {
	f, _ := p15OffscreenDIB(t, 96, false, 440, 240)
	src := NewBoundedLogSource(BoundedLogConfig{MaxLines: 4, MaxBytes: 1 << 20, MaxLineBytes: 1 << 20})
	text := strings.Repeat("汉字😀", 45000) + "needletail"
	src.AppendLine(text)
	var tv TextView
	tv.SetSource(nil, src)
	tv.SetWrap(true)
	tv.Draw(f, 1, 0, f.Bounds, src)
	tv.SetSearch(nil, src, "needletail", true)
	for tv.StepSearchBatch(src) {
	}
	if n := tv.SearchStats().ScannedLines; n != 1 {
		t.Errorf("one logical line counted %d times", n)
	}
	if !tv.NextMatch(nil, src) {
		t.Fatal("no match")
	}
	tv.Draw(f, 1, 0, f.Bounds, src)
	before := tv.wrapTopByte
	if !tv.scrollWrapLines(-1) || tv.wrapTopByte == 0 || tv.wrapTopByte >= before || before-tv.wrapTopByte > 1024 {
		t.Errorf("reverse step after search %d -> %d", before, tv.wrapTopByte)
	}
	tv.ScrollToBottom()
	tv.Draw(f, 1, 0, f.Bounds, src)
	if len(tv.visuals) == 0 || tv.visuals[len(tv.visuals)-1].endByte != len(text) {
		t.Error("End did not reach tail of wrapped line")
	}
}

func TestP27WrappedViewportStorage(t *testing.T) {
	f, _ := p15OffscreenDIB(t, 96, false, 420, 200)
	src := &p27GeneratedSource{n: 1_000_000}
	var tv TextView
	tv.SetSource(nil, src)
	tv.SetWrap(true)
	for row := 1; row < 900000; row += 30000 {
		if !tv.JumpToLine(row) {
			t.Fatal("jump refused")
		}
		tv.Draw(f, 1, 0, f.Bounds, src)
	}
	if len(tv.visMatches) > tv.visible {
		t.Fatalf("retained %d logical rows for %d slots", len(tv.visMatches), tv.visible)
	}
}
