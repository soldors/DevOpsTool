package widget

import (
	"strconv"
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

type DiffOp uint8

const (
	DiffEqual DiffOp = iota
	DiffInsert
	DiffDelete
	DiffModify
)

type DiffLine struct {
	Op        DiffOp
	LeftNo    int
	RightNo   int
	LeftText  string
	RightText string
}

type DiffMode uint8

const (
	DiffSideBySide DiffMode = iota
	DiffUnified
)

const diffMaxCells = 4000000

func splitDiffText(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	if strings.HasSuffix(s, "\n") {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func pairDiffRuns(raw []DiffLine) []DiffLine {
	out := make([]DiffLine, 0, len(raw))
	for i := 0; i < len(raw); {
		if raw[i].Op == DiffEqual {
			out = append(out, raw[i])
			i++
			continue
		}
		var del, ins []DiffLine
		for i < len(raw) && raw[i].Op != DiffEqual {
			if raw[i].Op == DiffInsert {
				ins = append(ins, raw[i])
			} else {
				del = append(del, raw[i])
			}
			i++
		}
		for k := 0; k < max(len(del), len(ins)); k++ {
			switch {
			case k < len(del) && k < len(ins):
				out = append(out, DiffLine{Op: DiffModify, LeftNo: del[k].LeftNo, RightNo: ins[k].RightNo,
					LeftText: del[k].LeftText, RightText: ins[k].RightText})
			case k < len(del):
				out = append(out, del[k])
			default:
				out = append(out, ins[k])
			}
		}
	}
	return out
}

func diffCore(a, b []string, leftBase, rightBase int) []DiffLine {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	raw := make([]DiffLine, 0, len(a)+len(b))
	if len(a) == 0 || len(b) == 0 || int64(len(a))*int64(len(b)) > diffMaxCells {
		for i, s := range a {
			raw = append(raw, DiffLine{Op: DiffDelete, LeftNo: leftBase + i + 1, LeftText: s})
		}
		for j, s := range b {
			raw = append(raw, DiffLine{Op: DiffInsert, RightNo: rightBase + j + 1, RightText: s})
		}
		return pairDiffRuns(raw)
	}
	w := len(b) + 1
	dp := make([]int32, (len(a)+1)*w)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i*w+j] = dp[(i+1)*w+j+1] + 1
			} else {
				dp[i*w+j] = max(dp[(i+1)*w+j], dp[i*w+j+1])
			}
		}
	}
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if a[i] == b[j] {
			raw = append(raw, DiffLine{Op: DiffEqual, LeftNo: leftBase + i + 1, RightNo: rightBase + j + 1, LeftText: a[i], RightText: b[j]})
			i++
			j++
		} else if dp[(i+1)*w+j] >= dp[i*w+j+1] {
			raw = append(raw, DiffLine{Op: DiffDelete, LeftNo: leftBase + i + 1, LeftText: a[i]})
			i++
		} else {
			raw = append(raw, DiffLine{Op: DiffInsert, RightNo: rightBase + j + 1, RightText: b[j]})
			j++
		}
	}
	for ; i < len(a); i++ {
		raw = append(raw, DiffLine{Op: DiffDelete, LeftNo: leftBase + i + 1, LeftText: a[i]})
	}
	for ; j < len(b); j++ {
		raw = append(raw, DiffLine{Op: DiffInsert, RightNo: rightBase + j + 1, RightText: b[j]})
	}
	return pairDiffRuns(raw)
}

// ComputeDiff returns a line-level diff. Common prefix/suffix are trimmed
// before a bounded LCS, so huge equal inputs stay fast; over the guard the
// middle falls back to a linear delete+insert block. Adjacent deletions and
// insertions are paired as DiffModify for side-by-side alignment.
func ComputeDiff(left, right string) []DiffLine {
	a, b := splitDiffText(left), splitDiffText(right)
	p := 0
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	s := 0
	for s < len(a)-p && s < len(b)-p && a[len(a)-1-s] == b[len(b)-1-s] {
		s++
	}
	out := make([]DiffLine, 0, len(a)+len(b))
	for i := 0; i < p; i++ {
		out = append(out, DiffLine{Op: DiffEqual, LeftNo: i + 1, RightNo: i + 1, LeftText: a[i], RightText: b[i]})
	}
	out = append(out, diffCore(a[p:len(a)-s], b[p:len(b)-s], p, p)...)
	for k := 0; k < s; k++ {
		i, j := len(a)-s+k, len(b)-s+k
		out = append(out, DiffLine{Op: DiffEqual, LeftNo: i + 1, RightNo: j + 1, LeftText: a[i], RightText: b[j]})
	}
	return out
}

type DiffView struct {
	// Lines may be reassigned to another slice directly; callers editing Op in
	// place on the same backing array must call Reset to refresh the hunk index.
	Lines     []DiffLine
	Mode      DiffMode
	Offset    int
	OffsetX   int32
	Anchor    int
	Active    int
	bar       ScrollBar
	view      gfx.Rect
	visible   int
	wheel     int
	hits      map[host.WidgetID]int
	barID     host.WidgetID
	selected  bool
	hunk      int
	hunkValid bool
	hunks     []diffHunkRange
	hunkData  *DiffLine
	hunkLen   int
	hunkCache bool
}

// diffHunkRange is one half-open [start, end) run of non-DiffEqual rows.
// Fixed 32-bit bounds keep the cached index compact on both amd64 and 386.
type diffHunkRange struct{ start, end int32 }

func diffFirstLine(lines []DiffLine) *DiffLine {
	if len(lines) == 0 {
		return nil
	}
	return &lines[0]
}

func countDiffHunks(lines []DiffLine) int {
	n, count := len(lines), 0
	for i := 0; i < n; {
		if lines[i].Op == DiffEqual {
			i++
			continue
		}
		j := i + 1
		for j < n && lines[j].Op != DiffEqual {
			j++
		}
		count++
		i = j
	}
	return count
}

func fillDiffHunks(lines []DiffLine, dst []diffHunkRange) {
	n, k := len(lines), 0
	for i := 0; i < n; {
		if lines[i].Op == DiffEqual {
			i++
			continue
		}
		j := i + 1
		for j < n && lines[j].Op != DiffEqual {
			j++
		}
		dst[k] = diffHunkRange{int32(i), int32(j)}
		k++
		i = j
	}
}

// rebuildHunks builds the shared index once and records O(1) slice identity.
// Exact-sized allocation is used for new indexes and severe shrinks so an old
// large index backing array is released when data shrinks to very little.
func (v *DiffView) rebuildHunks() {
	lines := v.Lines
	n := len(lines)
	count := countDiffHunks(lines)
	switch {
	case count == 0:
		v.hunks = nil
	case v.hunks != nil && count <= cap(v.hunks) && count >= cap(v.hunks)/4:
		v.hunks = v.hunks[:count]
		fillDiffHunks(lines, v.hunks)
	default:
		next := make([]diffHunkRange, count)
		fillDiffHunks(lines, next)
		v.hunks = next
	}
	v.hunkLen = n
	v.hunkData = diffFirstLine(lines)
	v.hunkCache = true
}

// hunksIndex returns the cached index for current Lines in O(1) when unchanged.
// Identity covers backing start pointer and length, so swapping in a different
// equal-length slice or clearing Lines rebuilds lazily without per-frame scans.
func (v *DiffView) hunksIndex() []diffHunkRange {
	if v.hunkCache && v.hunkLen == len(v.Lines) && v.hunkData == diffFirstLine(v.Lines) {
		return v.hunks
	}
	v.rebuildHunks()
	return v.hunks
}

func (v *DiffView) HunkCount() int {
	if v == nil {
		return 0
	}
	return len(v.hunksIndex())
}

func (v *DiffView) gotoHunk(start int) {
	v.Offset = max(0, min(start, max(0, len(v.Lines)-v.visible)))
}

func (v *DiffView) NextHunk() bool {
	if v == nil {
		return false
	}
	ranges := v.hunksIndex()
	if len(ranges) == 0 {
		return false
	}
	if !v.hunkValid || v.hunk < 0 || v.hunk >= len(ranges) {
		v.hunk = 0
	} else {
		v.hunk = (v.hunk + 1) % len(ranges)
	}
	v.hunkValid = true
	v.gotoHunk(int(ranges[v.hunk].start))
	return true
}

func (v *DiffView) PrevHunk() bool {
	if v == nil {
		return false
	}
	ranges := v.hunksIndex()
	if len(ranges) == 0 {
		return false
	}
	if !v.hunkValid || v.hunk < 0 || v.hunk >= len(ranges) {
		v.hunk = len(ranges) - 1
	} else {
		v.hunk = (v.hunk - 1 + len(ranges)) % len(ranges)
	}
	v.hunkValid = true
	v.gotoHunk(int(ranges[v.hunk].start))
	return true
}

// Reset replaces Lines and builds the shared hunk index once. It is also the
// explicit invalidation path for in-place Op edits on the same backing array.
func (v *DiffView) Reset(lines []DiffLine) {
	if v == nil {
		return
	}
	v.Lines = lines
	v.hits = nil
	v.barID = 0
	v.Offset, v.OffsetX = 0, 0
	v.SetSelection(-1, -1)
	v.hunk, v.hunkValid = 0, false
	v.rebuildHunks()
}

// SetSelection sets a zero-based range, including (0,0) for the first row.
// A negative endpoint clears the selection.
func (v *DiffView) SetSelection(anchor, active int) {
	v.Anchor, v.Active = anchor, active
	v.selected = anchor >= 0 && active >= 0
}

func (v *DiffView) hasSelection() bool {
	// Honor explicit nonzero Anchor/Active pairs from existing callers.
	return v.Anchor >= 0 && v.Active >= 0 && (v.selected || v.Anchor != 0 || v.Active != 0)
}

func (v *DiffView) Click(id host.WidgetID, shift bool) bool {
	if v == nil {
		return false
	}
	i, ok := v.hits[id]
	if !ok {
		return false
	}
	if shift && v.hasSelection() {
		v.SetSelection(v.Anchor, i)
	} else {
		v.SetSelection(i, i)
	}
	return true
}

func diffLineCopy(l DiffLine) string {
	switch l.Op {
	case DiffDelete:
		return l.LeftText
	case DiffInsert:
		return l.RightText
	case DiffModify:
		if l.RightText == "" {
			return l.LeftText
		}
		return l.LeftText + "\n" + l.RightText
	default:
		if l.RightText != "" {
			return l.RightText
		}
		return l.LeftText
	}
}

func (v *DiffView) SelectedText() string {
	if v == nil || !v.hasSelection() {
		return ""
	}
	lo, hi := min(v.Anchor, v.Active), max(v.Anchor, v.Active)
	lo, hi = max(0, lo), min(len(v.Lines)-1, hi)
	if lo > hi {
		return ""
	}
	parts := make([]string, 0, hi-lo+1)
	for i := lo; i <= hi; i++ {
		parts = append(parts, diffLineCopy(v.Lines[i]))
	}
	return strings.Join(parts, "\n")
}

func (v *DiffView) Wheel(pt gfx.Point, delta int) bool {
	if v == nil || delta == 0 || !pointIn(v.view, pt) || v.visible <= 0 {
		return false
	}
	v.wheel += delta
	steps := v.wheel / 120
	if steps == 0 {
		return false
	}
	v.wheel -= steps * 120
	old := v.Offset
	v.Offset = max(0, min(v.Offset-steps*3, max(0, len(v.Lines)-v.visible)))
	return v.Offset != old
}

// IsScrollBar identifies the interactive track in the last frame.
// In DragView.Drag check this before forwarding the pointer to Drag.
func (v *DiffView) IsScrollBar(id host.WidgetID) bool {
	return v != nil && id != 0 && id == v.barID && v.bar.travel > 0
}

// Drag claims the initial thumb press even if the offset has not changed.
func (v *DiffView) Drag(y int32, start bool) bool {
	if v == nil || !v.IsScrollBar(v.barID) {
		return false
	}
	old := v.Offset
	v.Offset = v.bar.Drag(y, start)
	v.Offset = max(0, min(v.Offset, max(0, len(v.Lines)-v.visible)))
	return start || v.Offset != old
}

func diffRowText(l DiffLine) (marker string, text string) {
	switch l.Op {
	case DiffDelete:
		return "-", l.LeftText
	case DiffInsert:
		return "+", l.RightText
	case DiffModify:
		return "~", l.LeftText + "  →  " + l.RightText
	default:
		if l.RightText != "" {
			return " ", l.RightText
		}
		return " ", l.LeftText
	}
}

func (v *DiffView) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, b gfx.Rect) {
	if v == nil {
		return
	}
	// A directly replaced slice must not keep the old backing array
	// alive via hunkData, even if no hunk navigation follows the swap.
	if v.hunkCache && (v.hunkLen != len(v.Lines) || v.hunkData != diffFirstLine(v.Lines)) {
		v.hunks, v.hunkData, v.hunkLen, v.hunkCache = nil, nil, 0, false
		if len(v.Lines) == 0 {
			v.hunk, v.hunkValid = 0, false
		}
	}
	v.barID = 0
	clear(v.hits)
	if f == nil || b.Right <= b.Left || b.Bottom <= b.Top {
		return
	}
	if v.Anchor >= len(v.Lines) || v.Active >= len(v.Lines) {
		v.SetSelection(-1, -1)
	}
	c, px := f.Theme, f.Px
	lineH := px(20)
	if lineH <= 0 {
		return
	}
	view := b
	if len(v.Lines) > 0 {
		view.Right = max(b.Left, b.Right-px(12))
	}
	v.view = view
	v.visible = int((view.Bottom - view.Top) / lineH)
	if v.visible <= 0 {
		return
	}
	v.Offset = max(0, min(v.Offset, max(0, len(v.Lines)-v.visible)))
	if cmd != 0 {
		if v.hits == nil {
			v.hits = make(map[host.WidgetID]int)
		}
		v.barID = host.HashID(id, 3)
	}
	f.Fill(b, c.Canvas)
	if len(v.Lines) == 0 {
		f.Text(b, gfx.FontBody, c.Muted, "无差异", gfx.AlignCenter)
		v.bar = ScrollBar{}
		return
	}
	first, end := ListRange(len(v.Lines), v.Offset, view.Bottom-view.Top, lineH)
	v.Offset = first
	hunk := [2]int{-1, -1}
	if v.hunkValid {
		if rs := v.hunksIndex(); v.hunk >= 0 && v.hunk < len(rs) {
			hunk = [2]int{int(rs[v.hunk].start), int(rs[v.hunk].end)}
		}
	}
	for i := first; i < end; i++ {
		line := v.Lines[i]
		y := view.Top + int32(i-first)*lineH
		row := rect(view.Left, y, view.Right, y+lineH)
		rid := host.HashID(host.HashID(id, 1), uint64(i+1))
		var st host.State
		if cmd != 0 {
			st = f.Hit(rid, cmd, row)
			v.hits[rid] = i
		}
		selected := v.hasSelection() && i >= min(v.Anchor, v.Active) && i <= max(v.Anchor, v.Active)
		if selected {
			f.Fill(row, c.AccentSoft)
		} else if st.Hovered {
			f.Fill(row, c.Hover)
		}
		if hunk[0] >= 0 && line.Op != DiffEqual && i >= hunk[0] && i < hunk[1] {
			f.Fill(rect(view.Left, y, view.Left+px(2), y+lineH), c.Accent)
		}
		if v.Mode == DiffUnified {
			var bg gfx.Color
			ink := c.Text
			switch line.Op {
			case DiffDelete:
				bg, ink = c.DangerBg, c.Danger
			case DiffInsert:
				bg, ink = c.SuccessBg, c.Success
			case DiffModify:
				bg, ink = c.WarningBg, c.Warning
			}
			if bg != 0 && !selected {
				f.Fill(row, bg)
			}
			marker, text := diffRowText(line)
			f.Text(rect(view.Left+px(8), y, view.Left+px(24), y+lineH), gfx.FontMono, ink, marker, gfx.AlignCenter)
			tr := rect(view.Left+px(24), y, view.Right, y+lineH)
			f.WithClip(tr, func() {
				f.Text(rect(tr.Left-v.OffsetX, y, tr.Right, y+lineH), gfx.FontMono, ink, text, gfx.AlignLeft)
			})
			continue
		}
		sep := view.Left + (view.Right-view.Left)/2
		lc := rect(view.Left, y, sep-1, y+lineH)
		rc := rect(sep+1, y, view.Right, y+lineH)
		var leftBg, rightBg gfx.Color
		leftInk, rightInk := c.Text, c.Text
		switch line.Op {
		case DiffDelete:
			leftBg, leftInk = c.DangerBg, c.Danger
		case DiffInsert:
			rightBg, rightInk = c.SuccessBg, c.Success
		case DiffModify:
			leftBg, rightBg = c.WarningBg, c.WarningBg
			leftInk, rightInk = c.Warning, c.Warning
		}
		if leftBg != 0 && !selected {
			f.Fill(lc, leftBg)
		}
		if rightBg != 0 && !selected {
			f.Fill(rc, rightBg)
		}
		gutter := px(38)
		if line.LeftNo > 0 {
			f.Text(rect(lc.Left, y, lc.Left+gutter-px(4), y+lineH), gfx.FontMono, c.Muted, strconv.Itoa(line.LeftNo), gfx.AlignRight)
		}
		if line.RightNo > 0 {
			f.Text(rect(rc.Left, y, rc.Left+gutter-px(4), y+lineH), gfx.FontMono, c.Muted, strconv.Itoa(line.RightNo), gfx.AlignRight)
		}
		ltr := rect(lc.Left+gutter, y, lc.Right, y+lineH)
		rtr := rect(rc.Left+gutter, y, rc.Right, y+lineH)
		if ltr.Right > ltr.Left {
			f.WithClip(ltr, func() {
				f.Text(rect(ltr.Left-v.OffsetX, y, ltr.Right, y+lineH), gfx.FontMono, leftInk, line.LeftText, gfx.AlignLeft)
			})
		}
		if rtr.Right > rtr.Left {
			f.WithClip(rtr, func() {
				f.Text(rect(rtr.Left-v.OffsetX, y, rtr.Right, y+lineH), gfx.FontMono, rightInk, line.RightText, gfx.AlignLeft)
			})
		}
		f.Fill(rect(sep, y, sep+1, y+lineH), c.Border)
	}
	if v.Mode != DiffUnified {
		f.Fill(rect(view.Left+(view.Right-view.Left)/2, view.Top, view.Left+(view.Right-view.Left)/2+1, view.Bottom), c.Border)
	}
	track := rect(b.Right-px(12), b.Top, b.Right, b.Bottom)
	v.bar.Draw(f, v.barID, cmd, track, len(v.Lines), v.visible, v.Offset)
}
