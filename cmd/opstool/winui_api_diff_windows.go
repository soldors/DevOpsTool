package main

// P33 · API 响应正文对比 WinUI 视图（modalAPIDiff）。
// 打开时一次性绑定 Before/After 快照与 apiLineDiff/apiLineDiffVisible 结果，
// 转换为 widget.DiffLine（折叠段用 DiffEqual 中性行，不计入 hunk/跳转）。
// 差异算法、apiUnifiedDiffText 复制格式、可用性门禁均沿用 api_resp_diff_windows.go。

import (
	"fmt"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

const (
	p33DiffCmdPrev host.CommandID = 3301 + iota
	p33DiffCmdNext
	p33DiffCmdCopy
	p33DiffCmdClose
	p33DiffCmdList

	p33DiffListWidgetID uint64 = 4411
)

type winuiAPIDiffView struct {
	d   *nativeWindow
	win *host.Window

	diff    apiResponseBodyDiff
	result  apiLineDiffResult
	visible []apiLineDiffEntry
	folded  int
	lines   []widget.DiffLine
	dv      widget.DiffView

	curHunk     int // 1-based 当前定位的 hunk 序号；0 表示尚未跳转
	statusMsg   string
	statusErr   bool
	closed      bool
	draggingSel bool
	dragAnchor  int
	lineH       int32
	visibleRows int

	// 布局矩形（Draw 刷新，命中与测试共用，物理像素）。
	diffBox  gfx.Rect
	summaryR gfx.Rect
	msgR     gfx.Rect
	prevR    gfx.Rect
	nextR    gfx.Rect
	copyR    gfx.Rect
	closeR   gfx.Rect
}

// p33FitButtonRow 按可用宽度等比收缩按钮宽度，保证任意窄窗下按钮不重叠且全部落在 [left,right] 内。
func p33FitButtonRow(left, right int32, widths []int32, gap, minW int32) []gfx.Rect {
	n := len(widths)
	out := make([]gfx.Rect, n)
	room := right - left
	if n == 0 || room <= 0 {
		return out
	}
	if gap < 0 {
		gap = 0
	}
	gapsTotal := int64(gap) * int64(n-1)
	if gapsTotal >= int64(room) {
		gap = 0
		gapsTotal = 0
	}
	avail := int64(room) - gapsTotal
	w := make([]int64, n)
	var sum int64
	for i := 0; i < n; i++ {
		if widths[i] < minW {
			widths[i] = minW
		}
		w[i] = int64(widths[i])
		sum += w[i]
	}
	if sum > avail && sum > 0 {
		for i := 0; i < n; i++ {
			w[i] = avail * w[i] / sum
			if w[i] < int64(minW) && avail/int64(n) >= int64(minW) {
				w[i] = int64(minW)
			}
		}
	}
	// 二次精确归一，消除整数舍入导致的总宽超界。
	var total int64
	for _, v := range w {
		total += v
	}
	if total != avail && avail > 0 {
		// 把所有余量/超量放到最后一个按钮（已保证不小于合理下限或按比例兜底）。
		w[n-1] += avail - total
		if w[n-1] < 1 {
			// 极端窄到放不下时按等比精确分配。
			for i := 0; i < n; i++ {
				w[i] = avail * int64(i+1) / int64(n)
				if i > 0 {
					w[i] -= avail * int64(i) / int64(n)
				}
			}
		}
	}
	x := left
	for i := 0; i < n; i++ {
		r := x + int32(w[i])
		if r > right {
			r = right
		}
		if r < x {
			r = x
		}
		out[i] = gfx.Rect{Left: x, Top: 0, Right: r, Bottom: 0}
		x = r + gap
	}
	return out
}

func (d *nativeWindow) openWinUIAPIResponseDiff() bool {
	a := &d.app.api
	pair := a.responseBodyDiff // 值拷贝绑定打开时的 Before/After 字符串与摘要
	res := apiLineDiff(pair.BeforeBody, pair.AfterBody)
	vis := apiLineDiffVisible(res.Entries)
	lines := make([]widget.DiffLine, 0, len(vis))
	folds := 0
	for _, e := range vis {
		switch e.Kind {
		case apiLineDiffAdd:
			lines = append(lines, widget.DiffLine{Op: widget.DiffInsert, RightNo: e.NewNo, RightText: e.Text})
		case apiLineDiffDelete:
			lines = append(lines, widget.DiffLine{Op: widget.DiffDelete, LeftNo: e.OldNo, LeftText: e.Text})
		case apiLineDiffFold:
			// 折叠段作为中性相等行：无行号、不着增删色、不计入 HunkCount/NextHunk。
			folds++
			lines = append(lines, widget.DiffLine{Op: widget.DiffEqual, LeftText: e.Text, RightText: e.Text})
		default:
			lines = append(lines, widget.DiffLine{Op: widget.DiffEqual, LeftNo: e.OldNo, RightNo: e.NewNo, LeftText: e.Text, RightText: e.Text})
		}
	}
	st := &winuiAPIDiffView{
		d: d, diff: pair, result: res, visible: vis, folded: folds, lines: lines, lineH: 20,
	}
	st.dv.Mode = widget.DiffSideBySide
	st.dv.Reset(lines) // 仅在构造（数据绑定）时 Reset；Draw 内绝不重新 diff/Reset
	if !d.openWinUIModal(modalAPIDiff, "响应正文对比", 860, 580, st, func() {
		st.closeView()
	}) {
		st.closeView()
		return false
	}
	st.win = d.modal.winuiWin
	d.modal.apiDiff = st
	return true
}

func (st *winuiAPIDiffView) closeView() {
	if st == nil || st.closed {
		return
	}
	st.closed = true
	st.dv.Reset(nil)
	st.lines = nil
	st.visible = nil
	st.diff = apiResponseBodyDiff{}
	st.result = apiLineDiffResult{}
	if st.d != nil && st.d.modal.apiDiff == st {
		st.d.modal.apiDiff = nil
	}
	st.win = nil
	st.d = nil
}

func (st *winuiAPIDiffView) summaryText() string {
	if st == nil {
		return ""
	}
	return fmt.Sprintf("状态 %d → %d · 耗时 %d ms → %d ms · 新增 %d 行 · 删除 %d 行",
		st.diff.Before.Code, st.diff.After.Code,
		st.diff.Before.Elapsed.Milliseconds(), st.diff.After.Elapsed.Milliseconds(),
		st.result.Added, st.result.Removed)
}

func (st *winuiAPIDiffView) messageText() (string, bool) {
	if st == nil {
		return "", false
	}
	if st.result.TooLarge {
		return st.result.Message, true
	}
	if st.statusMsg != "" {
		return st.statusMsg, st.statusErr
	}
	hc := st.dv.HunkCount()
	if st.result.Added == 0 && st.result.Removed == 0 {
		return "两份响应正文一致", false
	}
	if st.curHunk > 0 && hc > 0 {
		return fmt.Sprintf("当前变更定位：第 %d / %d 处（折叠段已合并为中性行）", st.curHunk, hc), false
	}
	return fmt.Sprintf("共 %d 处变更 · 折叠 %d 段（可用上一处/下一处或 F3 跳转）", hc, st.folded), false
}

func (st *winuiAPIDiffView) canNav() bool {
	return st != nil && !st.closed && !st.result.TooLarge && st.dv.HunkCount() > 0
}

func (st *winuiAPIDiffView) nextChange() {
	if !st.canNav() {
		return
	}
	hc := st.dv.HunkCount()
	if st.dv.NextHunk() {
		if st.curHunk <= 0 || st.curHunk >= hc {
			st.curHunk = 1
		} else {
			st.curHunk++
		}
		st.statusMsg = ""
	}
}

func (st *winuiAPIDiffView) prevChange() {
	if !st.canNav() {
		return
	}
	hc := st.dv.HunkCount()
	if st.dv.PrevHunk() {
		if st.curHunk <= 1 {
			st.curHunk = hc
		} else {
			st.curHunk--
		}
		st.statusMsg = ""
	}
}

func (st *winuiAPIDiffView) copyDiff(w *host.Window) {
	if st == nil || st.closed || st.d == nil {
		return
	}
	text := apiUnifiedDiffText(st.diff.BeforeBody, st.diff.AfterBody)
	ok := st.d.copyForInput(text, func() {
		if !st.closed {
			st.statusMsg = "已复制 unified diff（完整快照，不受折叠/选区/屏幕滚动影响）"
			st.statusErr = false
		}
		if w != nil {
			w.Invalidate()
		}
	})
	if !ok {
		st.statusMsg = "复制 unified diff 失败：剪贴板被占用或写入被拒绝"
		st.statusErr = true
		if w != nil {
			w.Invalidate()
		}
	}
}

func (st *winuiAPIDiffView) layoutRects(f *host.Frame) {
	b, px := f.Bounds, f.Px
	left, right := b.Left+px(20), b.Right-px(20)
	st.summaryR = gfx.Rect{Left: left, Top: b.Top + px(8), Right: right, Bottom: b.Top + px(28)}
	st.msgR = gfx.Rect{Left: left, Top: b.Top + px(30), Right: right, Bottom: b.Top + px(50)}
	btnY := b.Bottom - px(38)
	btnH := px(30)
	l := left
	fTop := btnY - px(8)
	if fTop < b.Top+px(90) {
		fTop = b.Top + px(90)
	}
	st.diffBox = gfx.Rect{Left: left, Top: b.Top + px(56), Right: right, Bottom: fTop}
	if st.diffBox.Bottom < st.diffBox.Top+px(40) {
		st.diffBox.Bottom = st.diffBox.Top + px(40)
	}
	gap := px(8)
	boxes := p33FitButtonRow(l, right, []int32{px(108), px(108), px(152), px(72)}, gap, px(28))
	for i := range boxes {
		boxes[i].Top, boxes[i].Bottom = btnY, btnY+btnH
		if boxes[i].Bottom > b.Bottom {
			boxes[i].Bottom = b.Bottom
			if boxes[i].Bottom > boxes[i].Top {
				boxes[i].Top = boxes[i].Bottom - min(btnH, boxes[i].Bottom-boxes[i].Top)
			}
		}
	}
	st.prevR, st.nextR, st.copyR, st.closeR = boxes[0], boxes[1], boxes[2], boxes[3]
}

func (st *winuiAPIDiffView) Draw(f *host.Frame) {
	if st == nil || st.closed || f == nil {
		return
	}
	b, c, px := f.Bounds, f.Theme, f.Px
	f.Fill(b, c.CardSurface)
	st.layoutRects(f)
	st.lineH = px(20)
	if st.lineH <= 0 {
		st.lineH = 1
	}
	st.visibleRows = max(1, int((st.diffBox.Bottom-st.diffBox.Top)/st.lineH))

	f.WithClip(st.summaryR, func() {
		f.Text(st.summaryR, gfx.FontSub, c.Text, st.summaryText(), gfx.AlignLeft)
	})
	msg, warn := st.messageText()
	msgInk := c.Muted
	if warn {
		msgInk = c.Danger
	} else if st.statusMsg != "" || st.curHunk > 0 {
		msgInk = c.Text
	}
	f.WithClip(st.msgR, func() {
		f.Text(st.msgR, gfx.FontSub, msgInk, msg, gfx.AlignLeft)
	})
	f.Fill(gfx.Rect{Left: st.summaryR.Left, Top: st.msgR.Bottom + px(2), Right: st.summaryR.Right, Bottom: st.msgR.Bottom + px(2) + 1}, c.SoftBorder)

	// 数据在打开时已经 Reset；Draw 只读当前 Lines/Offset 绘制，绝不重新 diff 或 Reset。
	st.dv.Draw(f, f.ID(p33DiffListWidgetID), p33DiffCmdList, st.diffBox)

	navStyle := widget.Style(0)
	if !st.canNav() {
		navStyle = widget.Disabled
	}
	widget.Button(f, f.ID(uint64(p33DiffCmdPrev)), p33DiffCmdPrev, st.prevR, "上一处变更", navStyle)
	widget.Button(f, f.ID(uint64(p33DiffCmdNext)), p33DiffCmdNext, st.nextR, "下一处变更", navStyle)
	widget.Button(f, f.ID(uint64(p33DiffCmdCopy)), p33DiffCmdCopy, st.copyR, "复制 unified diff", widget.Primary)
	widget.Button(f, f.ID(uint64(p33DiffCmdClose)), p33DiffCmdClose, st.closeR, "关闭", 0)
}

func (st *winuiAPIDiffView) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	if st == nil || st.closed || st.d == nil || st.d.modal.apiDiff != st {
		return
	}
	switch cmd {
	case p33DiffCmdPrev:
		st.prevChange()
	case p33DiffCmdNext:
		st.nextChange()
	case p33DiffCmdCopy:
		st.copyDiff(w)
	case p33DiffCmdClose:
		if w != nil {
			w.Close()
		} else {
			st.d.closeModal()
		}
		return
	case p33DiffCmdList:
		shift := w != nil && w.Activation().Shift
		st.dv.Click(id, shift)
	}
	if w != nil {
		w.Invalidate()
	}
}

func (st *winuiAPIDiffView) Drag(id host.WidgetID, cmd host.CommandID, p gfx.Point, start bool) bool {
	if st == nil || st.closed || cmd != p33DiffCmdList {
		return false
	}
	// 先用 IsScrollBar 区分滚动条与正文，避免拖动滚动条触发选行/定位逻辑。
	if st.dv.IsScrollBar(id) {
		st.draggingSel = false
		return st.dv.Drag(int32(p.Y), start)
	}
	if len(st.lines) == 0 || st.lineH <= 0 {
		return false
	}
	trackPad := st.lineH / 2
	if trackPad < 4 {
		trackPad = 4
	}
	bodyRight := st.diffBox.Right - trackPad
	if len(st.dv.Lines) > 0 && p.X >= bodyRight {
		return false
	}
	if p.Y < st.diffBox.Top || p.Y >= st.diffBox.Bottom {
		return false
	}
	rowIdx := st.dv.Offset + int((p.Y-st.diffBox.Top)/st.lineH)
	rowIdx = max(0, min(len(st.lines)-1, rowIdx))
	if start {
		st.dragAnchor = rowIdx
		st.dv.SetSelection(rowIdx, rowIdx)
		st.draggingSel = true
		if st.win != nil {
			st.win.Invalidate()
		}
		return true
	}
	if !st.draggingSel {
		return false
	}
	st.dv.SetSelection(st.dragAnchor, rowIdx)
	if st.win != nil {
		st.win.Invalidate()
	}
	return true
}

func (st *winuiAPIDiffView) Wheel(p gfx.Point, delta int) {
	if st == nil || st.closed {
		return
	}
	st.dv.Wheel(p, delta)
	if st.win != nil {
		st.win.Invalidate()
	}
}

func (st *winuiAPIDiffView) ensureLineVisible(idx int) {
	vis := max(1, st.visibleRows)
	if idx < st.dv.Offset {
		st.dv.Offset = max(0, idx)
	} else if idx >= st.dv.Offset+vis {
		st.dv.Offset = max(0, idx-vis+1)
	}
	maxOff := max(0, len(st.lines)-vis)
	st.dv.Offset = max(0, min(maxOff, st.dv.Offset))
}

func (st *winuiAPIDiffView) Key(w *host.Window, ev host.KeyEvent) bool {
	if st == nil || st.closed || ev.Alt {
		return false
	}
	if ev.Ctrl && (ev.Key == 'C' || ev.Key == 'c') {
		if !ev.Repeat {
			st.copyDiff(w)
		}
		return true
	}
	if ev.Key == 0x72 { // F3：下一处；Shift+F3：上一处
		if ev.Shift {
			st.prevChange()
		} else {
			st.nextChange()
		}
		if w != nil {
			w.Invalidate()
		}
		return true
	}
	if len(st.lines) == 0 {
		return false
	}
	cur := st.dv.Active
	if cur < 0 || cur >= len(st.lines) {
		cur = st.dv.Offset
	}
	next := cur
	switch ev.Key {
	case 38: // Up
		next = max(0, cur-1)
	case 40: // Down
		next = min(len(st.lines)-1, cur+1)
	case 33: // PageUp
		next = max(0, cur-max(1, st.visibleRows))
	case 34: // PageDown
		next = min(len(st.lines)-1, cur+max(1, st.visibleRows))
	case 36: // Home
		next = 0
	case 35: // End
		next = len(st.lines) - 1
	default:
		return false
	}
	if ev.Shift {
		st.dv.SetSelection(st.dv.Anchor, next)
	} else {
		st.dv.SetSelection(next, next)
	}
	st.ensureLineVisible(next)
	if w != nil {
		w.Invalidate()
	}
	return true
}
