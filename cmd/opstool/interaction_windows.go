package main

// D02–D19 · 交互层：鼠标（移动/按下/抬起/滚轮）、键盘（Tab 焦点、快捷键、字符输入、
// 分栏方向键）、动作分派，以及窗口级业务操作（运行/停止/导出/切标签/新建连接等）。

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

const (
	wmMouseWheel     = 0x020A
	wmKeyDown        = 0x0100
	wmChar           = 0x0102
	vkTabKey         = 0x09
	vkEscape         = 0x1B
	vkReturn         = 0x0D
	vkPageUp         = 0x21
	vkPageDown       = 0x22
	vkInsert         = 0x2D
	vkUp             = 0x26
	vkDown           = 0x28
	vkHome           = 0x24
	vkEnd            = 0x23
	vkDelete         = 0x2E
	vkLeft           = 0x25
	vkRight          = 0x27
	vkF5Key          = 0x74
	vkBack           = 0x08
	vkCKey           = 0x43
	vkFind           = 0x46
	wmCaptureChanged = 0x0215
)

var (
	getCapture = user32.NewProc("GetCapture")
)

func msgX(lParam uintptr) int32 { return int32(int16(lParam)) }
func msgY(lParam uintptr) int32 { return int32(int16(lParam >> 16)) }

// gridSelectionCapture 记录框选手势发起时的会话、结果快照与结果视图。
// 任一项变化（切标签、替换结果、切换结果视图、排序/筛选）都让旧手势失效，
// 避免上一次结果上的框选继续改动新结果的选区。
type gridSelectionCapture struct {
	session   int
	snapshot  *resultSnapshot
	resultTab int
	filter    string
	sortKey   string
	sortAsc   bool
	page      int
}

// beginGridSelection 在单元格按下时记录手势归属并进入框选态。
func (d *nativeWindow) beginGridSelection(s *session) {
	d.gridSelecting = true
	d.gridSel = gridSelectionCapture{
		session: s.id, snapshot: s.result.active(), resultTab: s.view.resultTab,
		filter: s.view.filter, sortKey: s.view.sortKey, sortAsc: s.view.sortAsc, page: s.view.page,
	}
}

// gridSelectionMatches 报告当前会话是否仍是发起框选时的会话、结果快照和结果视图。
func (d *nativeWindow) gridSelectionMatches() bool {
	if !d.gridSelecting || d.app.module != moduleSQL {
		return false
	}
	s := d.app.currentSession()
	if s == nil || s.result == nil || s.result.status != statusDone {
		return false
	}
	c := d.gridSel
	return s.id == c.session && s.result.active() == c.snapshot && s.view.resultTab == c.resultTab &&
		s.view.filter == c.filter && s.view.sortKey == c.sortKey && s.view.sortAsc == c.sortAsc &&
		s.view.page == c.page
}

// endGridSelection 作废进行中的框选手势；release 为真时归还本窗口持有的鼠标捕获。
// 它只结束手势，不改动任何会话的选区，因此旧手势不会污染新结果。
func (d *nativeWindow) endGridSelection(release bool) {
	if !d.gridSelecting && d.gridSel.snapshot == nil {
		return
	}
	d.gridSelecting = false
	d.gridSel = gridSelectionCapture{}
	if release {
		d.releaseGridSelectionCapture()
	}
	invalidateRegion(d.hwnd, &d.layout.results)
}

// releaseGridSelectionCapture 在窗口仍是本次手势的捕获持有者时立即释放，
// 并抑制旧手势随后到达的鼠标抬起。捕获已转给其他窗口（如弹窗/右键菜单）时
// 不介入，避免把别人的捕获释放掉。
func (d *nativeWindow) releaseGridSelectionCapture() {
	if d.hwnd == 0 {
		return
	}
	if current, _, _ := getCapture.Call(); current != d.hwnd {
		return
	}
	if ok, _, _ := procReleaseCapture.Call(); ok != 0 {
		d.gridReleaseSuppress = true
	}
}

// cancelGridSelectionForSession 在指定会话的结果被替换/关闭时结束其框选手势。
func (d *nativeWindow) cancelGridSelectionForSession(sessionID int) {
	if d.gridSelecting && d.gridSel.session == sessionID {
		d.endGridSelection(true)
	}
}

func (d *nativeWindow) endExplorerScrollDrag(release bool) {
	s := d.explorerScrollOwner
	if s == nil {
		return
	}
	d.explorerScrollOwner = nil
	s.explorer.scrollDrag = 0
	// Keep the press consumed until mouse-up, even when capture is lost.
	if release && d.hwnd != 0 {
		if capture, _, _ := getCapture.Call(); capture == d.hwnd {
			procReleaseCapture.Call()
		}
	}
	invalidateRegion(d.hwnd, &d.layout.sidebar)
}

func (d *nativeWindow) moveExplorerScrollDrag(x, y int32) bool {
	s := d.explorerScrollOwner
	if s == nil {
		return false
	}
	if d.app.module != moduleSQL || d.visibleExplorerSession() != s {
		d.endExplorerScrollDrag(true)
		return true
	}
	e := &s.explorer
	switch e.scrollDrag {
	case 1:
		span := (e.vTrack.Bottom - e.vTrack.Top) - (e.vThumb.Bottom - e.vThumb.Top)
		if span > 0 {
			next := int64(e.dragBase) + int64(y-e.dragStart)*int64(e.maxScrollY)/int64(span)
			d.app.sidebarScroll = int32(max(0, min(int64(e.maxScrollY), next)))
		}
	case 2:
		span := (e.hTrack.Right - e.hTrack.Left) - (e.hThumb.Right - e.hThumb.Left)
		if span > 0 {
			next := int64(e.dragBase) + int64(x-e.dragStart)*int64(e.maxScrollX)/int64(span)
			e.scrollX = int32(max(0, min(int64(e.maxScrollX), next)))
		}
	}
	invalidateRegion(d.hwnd, &d.layout.sidebar)
	return true
}

func (d *nativeWindow) onMouseMove(lParam uintptr) {
	x, y := msgX(lParam), msgY(lParam)
	if d.home.scrollDrag != 0 {
		d.windowHover.move(d.hwnd, x, y)
		if d.homeScrollbarMouseMove(x, y) {
			return
		}
	}
	if d.moveTracerDrag(x, y) {
		return
	}
	if d.gridScrollbarMouseMove(x, y) || d.moveExplorerScrollDrag(x, y) {
		return
	}
	d.windowHover.move(d.hwnd, x, y)
	d.updateExplorerTooltip(x, y)
	if d.app.module == moduleSSH {
		d.sshTermUpdateURLHover(x, y)
	}
	if d.app.module == moduleAPI && d.app.api.bodyEditor.dragging {
		d.bodyDragTo(x, y)
		return
	}
	if d.app.module == moduleHome {
		if d.homeScrollbarMouseMove(x, y) {
			return
		}
		cur := -1
		for i, r := range d.home.plotRects {
			if r.Bottom > r.Top && inside(r, x, y) {
				cur = i
				break
			}
		}
		if (cur >= 0) != d.home.plotHoverActive {
			d.home.plotHoverActive = cur >= 0
			d.invalidate()
		} else if cur >= 0 {
			d.invalidate()
		}
	}
	if d.app.api.apiSplitDrag {
		d.apiSplitterDragTo(x, d.layout.client)
		return
	}
	if d.moveAPISidebarScroll(x, y) {
		return
	}
	if d.app.api.apiScrollDrag == 3 {
		delta := int64(y-d.app.api.apiScrollStart) * int64(d.app.api.respScrollLimit) / int64(max(1, d.app.api.respTravel))
		d.app.api.respScroll = max(0, min(d.app.api.respScrollLimit, int(d.app.api.apiScrollBase)+int(delta)))
		d.invalidate()
		return
	}
	if d.drawerDragging {
		w := d.drawerBaseW - d.unpx(x-d.drawerStartX)
		d.app.drawerWidth = min(480, max(240, w))
		d.relayout()
		return
	}
	if d.explorerMenu.open {
		d.explorerMenuMouseMove(x, y)
		return
	}
	if s := d.app.currentSession(); s != nil && s.result != nil && s.view.resultTab == 0 {
		if inside(d.layout.results, x, y) {
			if d.gridScrollbarHover(x, y) {
				return
			}
		} else {
			d.gridScrollbarLeaveHover()
		}
	}
	if r, ok := d.hits.at(x, y); ok {
		if r.action.kind == "empty-new-query" || r.action.kind == "empty-snippet" || r.action.kind == "toggle-drawer" || r.action.kind == "toggle-sidebar" || r.action.kind == "toggle-left" || r.action.kind == "status-reclaim-memory" {
			if cur, _, _ := procLoadCursorW.Call(0, 32649); cur != 0 { // IDC_HAND
				procSetCursor.Call(cur)
			}
			return
		}
	}
	resizeHit, _ := d.hits.at(x, y)
	var cursorID uintptr
	switch {
	case d.explorerResizeKind == "audit-split" || resizeHit.action.kind == "audit-split" || d.dragSplit || d.app.tracer.splitDrag || resizeHit.action.kind == "tracer-split":
		cursorID = 32645 // IDC_SIZENS
	case d.explorerResizeKind == sshSplitDragY || resizeHit.action.kind == sshSplitResizeY:
		cursorID = 32645 // IDC_SIZENS（水平分割线）
	case resizeHit.action.kind == "audit-side-resize" || d.explorerDragging || resizeHit.action.kind == "explorer-resize" || resizeHit.action.kind == "col-resize" ||
		resizeHit.action.kind == "inv-sidebar-resize" || resizeHit.action.kind == "api-sidebar-resize" || resizeHit.action.kind == "trace-side-resize" || resizeHit.action.kind == "ssh-side-resize" ||
		resizeHit.action.kind == "ssh-sftp-resize" || resizeHit.action.kind == "inspector-resize" || resizeHit.action.kind == sshSplitResizeX:
		cursorID = 32644 // IDC_SIZEWE
	case resizeHit.action.kind == "splitter":
		cursorID = 32645
	}
	if cursorID != 0 {
		if cursor, _, _ := procLoadCursorW.Call(0, cursorID); cursor != 0 {
			procSetCursor.Call(cursor)
		}
	}

	if d.colResizeKey != "" {
		if s := d.app.currentSession(); s != nil {
			if s.view.colWidths == nil {
				s.view.colWidths = map[string]int32{}
			}
			w := d.colResizeBaseW + (x - d.colResizeStartX)
			w = max(d.px(60), min(d.px(600), w))
			s.view.colWidths[d.colResizeKey] = w
			d.invalidate()
		}
		return
	}
	if d.gridSelecting {
		// 手势归属复核：切换标签、替换结果或切换结果视图后，旧手势立即结束。
		if !d.gridSelectionMatches() {
			d.endGridSelection(true)
			return
		}
		s := d.app.currentSession()
		if s == nil || s.result == nil {
			d.endGridSelection(true)
			return
		}
		row, col := -1, -1
		if hit, ok := d.hits.at(x, y); ok && hit.action.kind == "cell" {
			row = hit.action.n
			col = d.columnIndexByKey(s.result.active(), hit.action.a)
		} else {
			// 拖出表格边界时钳位到首/末行、末列。
			order := visibleRowOrder(s.result.active(), s.view)
			_, headerH, pageH := d.resultGridMetrics(d.layout.results)
			body := d.layout.results
			if y >= body.Bottom-pageH {
				row = len(order) - 1
			} else if y <= body.Top+headerH {
				row = 0
			}
			if x >= body.Right-d.px(16) {
				col = len(s.result.active().columns) - 1
			} else if x <= body.Left+d.px(16) {
				col = 0
			}
		}
		if row >= 0 && col >= 0 {
			s.view.selMode = selRange
			s.view.selRow, s.view.selCol = row, col
			s.view.selected = row
			d.invalidate()
		}
		return
	}
	if d.explorerDragging {
		if d.explorerResizeKind == sshSplitDragX || d.explorerResizeKind == sshSplitDragY {
			d.sshSplitDrag(x, y)
			return
		}
		width := d.unpx(x + d.explorerDragInset)
		if d.explorerResizeKind == "audit-side-resize" {
			d.app.audit.sideW = max(sshSideMin, min(sshSideMax, width))
			d.invalidate()
			return
		}
		if d.explorerResizeKind == "audit-split" {
			d.resizeAuditDetail(y + d.explorerDragInset)
			return
		}
		if d.explorerResizeKind == "trace-side" {
			d.app.tracer.sideW = max(sshSideMin, min(sshSideMax, width))
			d.invalidate()
			return
		}
		if d.explorerResizeKind == "ssh-side" {
			d.app.ssh.sideW = max(sshSideMin, min(sshSideMax, width))
			d.invalidate()
			return
		}
		if d.explorerResizeKind == "ssh-sftp" {
			// SFTP 面板宽度 = 终端右边界 - 光标到面板左的距离。用右内缩换算。
			d.app.ssh.sftpW = d.sshSftpWidthFromCursor(x + d.explorerDragInset)
			d.invalidate()
			return
		}
		if d.explorerResizeKind == "inv-sidebar" {
			d.assetsResizeSidebar(x + d.explorerDragInset)
			return
		}
		if d.app.module == moduleAPI {
			d.app.api.sidebarWidth = d.unpx(d.apiSidebarWidth(d.layout.workArea, max(width, SidebarCompactWidth)))
			d.invalidate()
		} else {
			d.resizeExplorer(width)
		}
		return
	}
	if d.dragSplit {
		dy := y - d.dragStartY
		splitterHeight := d.layout.splitter.Bottom - d.layout.splitter.Top
		avail := d.layout.results.Bottom - d.layout.editor.Top - splitterHeight
		if avail <= 0 {
			return
		}
		// 结果区高度变化 = -dy
		newRatio := clampF(d.dragStartR-float64(dy)/float64(avail), 0.12, 0.85)
		if d.app.resultsHeightRatio != newRatio {
			d.app.resultsHeightRatio = newRatio
			d.relayout()
		}
	}
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (d *nativeWindow) onMouseDown(lParam uintptr) {
	d.app.api.inputEdit.selected = false
	if d.ctActive() && !d.modal.open && d.popup == 0 {
		x, y := msgX(lParam), msgY(lParam)
		if d.ctTypeMenu.open {
			idx := d.ctTypeMenuHitAt(x, y)
			if idx >= 0 {
				d.ctSetFieldType(d.ctSession(), d.ctTypeMenu.source, d.ctTypeMenu.items[idx])
			}
			d.ctTypeMenu = ctTypeMenu{}
			d.invalidate()
			return
		}
		if d.ctHandleMouseDown(x, y) {
			return
		}
	}
	d.finishGridCellInput(true)
	d.endExplorerScrollDrag(true)
	d.endHomeScrollbarDrag(true)
	d.explorerScrollPressed = false
	d.app.api.apiScrollPressed = false
	d.explorerDoubleClick = false
	// 新的一次按下开始新的手势：上一次捕获丢失留下的抬起抑制不能影响本次点击。
	d.gridReleaseSuppress = false
	d.clearExplorerTooltip()
	x, y := msgX(lParam), msgY(lParam)
	if d.app.module == moduleHome && !d.modal.open && d.popup == 0 && d.homeScrollbarMouseDown(x, y) {
		return
	}
	// 新点击默认清除稳定文本目标；若落到搜索框会在抬起派发 focus 时重新设置。
	if k := ""; k != "" {
	}
	// 表格滚动条优先于单元格点选/框选；命中即消费本次按下。
	if s := d.app.currentSession(); s != nil && s.result != nil && s.view.resultTab == 0 &&
		inside(d.layout.results, x, y) && d.gridScrollbarMouseDown(s, x, y) {
		return
	}
	r, ok := d.hits.at(x, y)
	if d.app.module == moduleSSH && ok && r.action.kind == "ssh-term-focus" && !d.modal.open && d.popup == 0 && d.sshTermMouseBegin(x, y, shiftDown(), 0) {
		d.explorerDoubleClick = !d.app.ssh.selDragging && !d.app.ssh.mouseReporting
		return
	}
	if d.app.module == moduleSSH && (!ok || r.action.kind != "ssh-term-focus") {
		d.sshTermBlurViewport()
	}
	d.pressedResultAction = action{}
	if d.captionPressed != "" {
		d.captionPressed = ""
		d.invalidate()
	}
	if ok && r.action.kind == "caption" {
		d.captionPressed = r.action.a
		d.invalidate()
	}
	if ok && (r.action.kind == "row" || r.action.kind == "result-copy-row" ||
		r.action.kind == "grid-row" || r.action.kind == "cell") {
		// 记录按下时的完整命中身份：抬起时结果已替换/重排则不得落到新行。
		d.pressedResultAction = r.action
	}
	if ok && (r.focus || r.action.kind == "row") && d.hwnd != 0 {
		wapi.SetFocus(d.hwnd)
	}
	if ok && d.app.module == moduleAPI && !d.app.api.authModal && r.action.kind == "api-body" {
		d.focusIndex = d.hits.focusIndex(x, y)
		d.keyboardFocus = false
		d.textTargetKind = ""
		d.startBodyDrag(x, y)
		return
	}
	if d.beginTracerDrag(x, y) {
		return
	}
	if ok && r.action.kind == "splitter" {
		d.dragSplit = true
		d.dragStartY = y
		// 记录当前结果区比例
		total := d.layout.splitter.Top - d.layout.editor.Top + (d.layout.results.Bottom - d.layout.splitter.Bottom)
		if total > 0 {
			d.app.resultsHeightRatio = float64(d.layout.results.Bottom-d.layout.splitter.Bottom) / float64(total)
		}
		d.dragStartR = d.app.resultsHeightRatio
		// 捕获鼠标，保证在客户区外松开也能收到 WM_LBUTTONUP。
		procSetCapture.Call(d.hwnd)
		d.splitterCaptured = true
		d.invalidate()
	}
	if ok && r.action.kind == "api-splitter" {
		d.app.api.apiSplitDrag = true
		d.app.api.apiSplitCapture = true
		procSetCapture.Call(d.hwnd)
		d.invalidate()
		return
	}
	if ok && d.app.module == moduleAudit && (r.action.kind == "audit-side-resize" || r.action.kind == "audit-split") {
		d.explorerResizeKind = r.action.kind
		d.explorerDragging = true
		d.explorerDragInset = d.app.audit.sideRect.Right - d.layout.workArea.Left - x
		if r.action.kind == "audit-split" {
			d.explorerDragInset = d.app.audit.detailRect.Top - y
		}
		procSetCapture.Call(d.hwnd)
		return
	}
	if ok && ((r.action.kind == "ssh-side-resize" && d.app.module == moduleSSH) || (r.action.kind == "trace-side-resize" && d.app.module == moduleTrace)) {
		d.explorerResizeKind = "ssh-side"
		if d.app.module == moduleTrace {
			d.explorerResizeKind = "trace-side"
		}
		d.explorerDragInset = r.rect.Left + d.px(ideDividerHitHalf()) - 1 - x
		d.explorerDragging = true
		procSetCapture.Call(d.hwnd)
		d.invalidate()
		return
	}
	if ok && r.action.kind == "ssh-sftp-resize" && d.app.module == moduleSSH {
		d.explorerResizeKind = "ssh-sftp"
		sftp := d.sshSFTPRect(d.sshTerminalRectForPanel())
		d.explorerDragInset = sftp.Left - x
		d.explorerDragging = true
		procSetCapture.Call(d.hwnd)
		d.invalidate()
		return
	}
	// 分屏分割线拖动（左右/上下比例）；只调整窗格布局，不改变会话。
	if ok && (r.action.kind == sshSplitResizeX || r.action.kind == sshSplitResizeY) &&
		d.app.module == moduleSSH && d.app.ssh.splitActive() {
		d.explorerResizeKind = sshSplitDragX
		if r.action.kind == sshSplitResizeY {
			d.explorerResizeKind = sshSplitDragY
		}
		d.explorerDragging = true
		procSetCapture.Call(d.hwnd)
		d.invalidate()
		return
	}
	// 资产页侧栏拖拽：与 API 同款（8px 热区，按下即捕获）。
	if ok && r.action.kind == "inv-sidebar-resize" && d.app.module == moduleAssets {
		d.explorerDragInset = d.assetsSidebarWidth(d.layout.workArea) - x
		d.explorerResizeKind = "inv-sidebar"
		d.explorerDragging = true
		procSetCapture.Call(d.hwnd)
		d.invalidate()
		return
	}
	if ok && r.action.kind == "api-sidebar-resize" && d.app.module == moduleAPI && !d.app.api.authModal {
		d.explorerResizeKind = ""
		_, side, _, _ := d.apiLayout(d.layout.workArea)
		d.explorerDragInset = side.Right - side.Left - x
		d.explorerDragging = true
		procSetCapture.Call(d.hwnd)
		d.invalidate()
		return
	}
	if ok && (r.action.kind == "api-side-sb-v" || r.action.kind == "api-side-sb-h") {
		a := &d.app.api
		a.apiScrollPressed = true
		a.apiScrollTravel = int32(r.action.n)
		if r.action.kind == "api-side-sb-v" {
			a.apiScrollDrag = 1
			a.apiScrollStart, a.apiScrollBase = y, a.sidebarScroll
		} else {
			a.apiScrollDrag = 2
			a.apiScrollStart, a.apiScrollBase = x, a.sidebarScrollX
		}
		procSetCapture.Call(d.hwnd)
		return
	}
	if ok && r.action.kind == "api-resp-sb-v" {
		a := &d.app.api
		a.apiScrollPressed = true
		a.apiScrollDrag = 3
		a.apiScrollStart, a.apiScrollBase = y, int32(a.respScroll)
		procSetCapture.Call(d.hwnd)
		return
	}
	if ok && (r.action.kind == "explorer-scroll-v" || r.action.kind == "explorer-scroll-h" || r.action.kind == "explorer-scroll-v-page" || r.action.kind == "explorer-scroll-h-page") {
		// 滚动条（滑块与轨道）完全消费本次按下：抬起时不得再落回树节点。
		d.explorerScrollPressed = true
		if s := d.visibleExplorerSession(); s != nil && s.id == r.action.n {
			e := &s.explorer
			switch r.action.kind {
			case "explorer-scroll-v":
				e.scrollDrag = 1
				e.dragStart, e.dragBase = y, d.app.sidebarScroll
			case "explorer-scroll-h":
				e.scrollDrag = 2
				e.dragStart, e.dragBase = x, e.scrollX
			case "explorer-scroll-v-page":
				page := max(d.px(120), d.layout.sidebar.Bottom-d.layout.sidebar.Top)
				step := page
				if y < e.vThumb.Top {
					step = -page
				}
				d.app.sidebarScroll = max(0, min(e.maxScrollY, d.app.sidebarScroll+step))
			case "explorer-scroll-h-page":
				page := max(d.px(160), d.layout.sidebar.Right-d.layout.sidebar.Left)
				step := page
				if x < e.hThumb.Left {
					step = -page
				}
				e.scrollX = max(0, min(e.maxScrollX, e.scrollX+step))
			}
			if e.scrollDrag != 0 {
				d.explorerScrollOwner = s
				if d.hwnd != 0 {
					procSetCapture.Call(d.hwnd)
				}
			}
			invalidateRegion(d.hwnd, &d.layout.sidebar)
		}
		return
	}
	if ok && r.action.kind == "inspector-resize" {
		d.drawerDragging = true
		d.drawerStartX = x
		d.drawerBaseW = d.app.drawerWidth
		if d.drawerBaseW < 240 {
			d.drawerBaseW = 300
		}
		procSetCapture.Call(d.hwnd)
		return
	}
	if ok && r.action.kind == "col-resize" {
		d.colResizeKey = r.action.a
		d.colResizeStartX = x
		d.colResizeBaseW = d.lastColWidths[r.action.a]
		if d.colResizeBaseW == 0 {
			d.colResizeBaseW = d.px(110)
		}
		procSetCapture.Call(d.hwnd)
		return
	}
	if ok && r.action.kind == "cell" {
		// 单击立即生效：命中即写入 anchor/active，再标脏重绘（不等待 mouseUp）。
		if s := d.app.currentSession(); s != nil && s.result != nil {
			if _, valid := d.currentResultRowHit(r.action); !valid {
				return
			}
			if col := d.columnIndexByKey(s.result, r.action.a); col >= 0 {
				if shiftDown() && s.view.selMode != selNone {
					s.view.selMode = selRange
				} else {
					s.view.selMode = selCell
					s.view.selAnchorRow, s.view.selAnchorCol = r.action.n, col
				}
				s.view.selRow, s.view.selCol = r.action.n, col
				s.view.selected = r.action.n
				s.view.selSnapshot = s.result
				d.followInspectorResult()
				d.beginGridSelection(s)
				d.gridFocused = true
				// 表格获得键盘焦点：重绘后按命中身份恢复选中单元格，
				// 而不是把旧的 Tab 焦点索引留给其它控件。
				d.focusAfterPaint = r.action
				if d.hwnd != 0 {
					wapi.SetFocus(d.hwnd)
					procSetCapture.Call(d.hwnd)
				}
				d.invalidate()
				return
			}
		}
	}
	if ok && r.action.kind == "explorer-resize" && !d.connPicker.open && !d.queryClosePrompt {
		d.explorerDragInset = d.layout.sidebar.Right - x
		d.explorerDragging = true
		procSetCapture.Call(d.hwnd)
		d.invalidate()
	}
	if d.app.module == moduleSQL {
		if inside(d.layout.results, x, y) && d.app.currentSession() != nil {
			d.gridFocused = true
			wapi.SetFocus(d.hwnd)
		} else if inside(d.layout.editor, x, y) || inside(d.layout.findBar, x, y) {
			d.gridFocused = false
		}
	}
	d.mouseDown = true
}

func (d *nativeWindow) onMouseUp(lParam uintptr) {
	d.mouseDown = false
	if d.app.module == moduleAPI && d.app.api.bodyEditor.dragging {
		d.bodyDragTo(msgX(lParam), msgY(lParam))
		d.endBodyDrag()
		return
	}
	if d.app.module == moduleSSH && d.sshTermMouseEnd(msgX(lParam), msgY(lParam), 0) {
		d.explorerDoubleClick = false
		return
	}
	if d.homeScrollbarMouseUp(msgX(lParam), msgY(lParam)) {
		return
	}
	if d.endTracerDrag(true) {
		return
	}
	if d.app.api.apiSplitDrag {
		d.app.api.apiSplitDrag = false
		d.app.api.apiSplitCapture = false
		procReleaseCapture.Call()
		d.saveUIConfig()
		d.invalidate()
		return
	}
	if d.app.api.apiScrollPressed || d.app.api.apiScrollDrag != 0 {
		wasDragging := d.app.api.apiScrollDrag != 0
		d.moveAPISidebarScroll(msgX(lParam), msgY(lParam))
		d.app.api.apiScrollPressed = false
		d.app.api.apiScrollDrag = 0
		if wasDragging {
			procReleaseCapture.Call()
		}
		d.invalidate()
		return
	}
	if d.explorerScrollPressed {
		d.moveExplorerScrollDrag(msgX(lParam), msgY(lParam))
		d.endExplorerScrollDrag(true)
		d.explorerScrollPressed = false
		return
	}
	if d.gridReleaseSuppress {
		// 捕获已在拖动中丢失：这次抬起属于已作废的旧手势，不再当作点击分发。
		d.gridReleaseSuppress = false
		return
	}
	if d.gridScrollbarMouseUp(msgX(lParam), msgY(lParam)) {
		return
	}
	if d.captionPressed != "" {
		d.captionPressed = ""
		d.invalidate()
	}

	if d.drawerDragging {
		d.drawerDragging = false
		procReleaseCapture.Call()
		d.saveUIConfig()
		return
	}
	if d.colResizeKey != "" {
		d.colResizeKey = ""
		procReleaseCapture.Call()
		return
	}
	if d.gridSelecting {
		// 抬起前再次复核归属；不匹配时只作废旧手势，不触碰新结果的选区。
		d.endGridSelection(true)
		return
	}
	if d.explorerMenu.open {
		d.explorerMenuClick(msgX(lParam), msgY(lParam))
		return
	}

	if s := d.app.currentSession(); s != nil && s.view.gridDrag != 0 {
		s.view.gridDrag = 0
		procReleaseCapture.Call()
		return
	}
	pressed := d.pressedResultAction
	d.pressedResultAction = action{}
	if d.explorerDoubleClick {
		d.explorerDoubleClick = false
		return
	}
	if d.explorerDragging {
		d.endExplorerResize(true)
		return
	}
	if d.dragSplit {
		d.endSplitDrag()
		return
	}
	x, y := msgX(lParam), msgY(lParam)
	r, ok := d.hits.at(x, y)
	if (pressed.kind != "" || r.action.kind == "result-copy-row") && (!ok || r.action != pressed) {
		return
	}
	if d.connPicker.open && r.action.kind != "conn-open" && !inside(d.layout.connPicker, x, y) {
		d.connPickerClose()
	}
	if ok {
		d.cancelInputComposition()
		// 点击落在非搜索框时清除稳定文本目标（搜索框会在派发 focus 时重新设置）。
		if r.action.kind != "api-sidebar-search" && r.action.kind != "ssh-host-filter" {
			d.textTargetKind = ""
		}
		d.focusIndex = d.hits.focusIndex(x, y)
		d.keyboardFocus = false // 鼠标点击后不显示键盘焦点环
		if d.app.module == moduleAPI && !d.app.api.authModal && r.action.kind == "api-url" {
			d.apiURLEditAt(x, y)
		} else if r.action.kind == "api-body" {
			d.bodyClick(x, y)
		} else if r.action.kind != "explorer-hist" {
			if d.app.module == moduleHome && r.action.kind == "home" {
				d.home.clickX, d.home.hasClickX = x, true
			}
			d.dispatch(r.action)
		}
	}
}

func (d *nativeWindow) endExplorerResize(release bool) {
	if !d.explorerDragging {
		return
	}
	wasSSH := d.explorerResizeKind != ""
	d.explorerDragging = false
	d.explorerResizeKind = ""
	if release {
		procReleaseCapture.Call()
	}
	if d.app.module == moduleAPI {
		d.saveUIConfig()
	}
	// 面板变化后同步远端 PTY 尺寸（仅当前活动会话，避免影响其它会话）。
	if wasSSH && d.app.module == moduleSSH {
		d.syncSSHActivePTY()
	}
	d.invalidate()
}

// endSplitDrag 结束分栏拖动并释放鼠标捕获（幂等，供鼠标抬起与失去捕获复用）。
func (d *nativeWindow) endSplitDrag() {
	if !d.dragSplit && !d.splitterCaptured {
		return
	}
	d.dragSplit = false
	if d.splitterCaptured {
		d.splitterCaptured = false
		procReleaseCapture.Call()
	}
	d.invalidate()
}

func (d *nativeWindow) onMouseWheel(wParam uintptr) {
	d.clearExplorerTooltip()
	if d.ctActive() && !d.modal.open && d.popup == 0 {
		delta := int32(int16(uint16(wParam >> 16)))
		if d.ctHandleWheel(delta) {
			return
		}
	}
	if s := d.app.currentSession(); s != nil && s.editTable != nil {
		d.finishGridCellInput(true)
	}
	if d.app.module == moduleSQL && d.windowHover.active && inside(d.layout.sessionBar, d.windowHover.x, d.windowHover.y) {
		delta := int32(int16(uint16(wParam >> 16)))
		d.tabScroll = min(d.tabMaxScroll, max(0, d.tabScroll-int32(delta)*d.px(60)/120))
		invalidateRegion(d.hwnd, &d.layout.sessionBar)
		return
	}
	if d.explorerMenu.open {
		d.explorerMenuClose()
		return
	}
	delta := int16(wParam >> 16)
	if d.app.module == moduleAudit {
		d.auditWheel(int32(delta))
		return
	}
	if d.app.module == moduleTrace && d.app.tracer.enabled {
		d.scrollTracer(d.windowHover.x, d.windowHover.y, int(delta), shiftDown())
		return
	}
	if d.app.module == moduleSSH && d.windowHover.active &&
		inside(d.app.ssh.sidebar.view, d.windowHover.x, d.windowHover.y) {
		step := -int32(delta) * d.px(sshHostRowH) / 120
		d.app.ssh.hostScroll = max(0, d.app.ssh.hostScroll+int(step))
		d.invalidate()
		return
	}
	// SFTP 列表滚轮（仅当指针位于 SFTP 面板内）。
	if d.app.module == moduleSSH && d.windowHover.active && !d.app.ssh.downloadsOpen {
		sess := d.app.ssh.activeSession()
		if sess != nil && sess.sftpOpen && sess.status == sshConnected {
			term := d.sshTerminalRectForPanel()
			sftpRect := d.sshSFTPRect(term)
			if inside(sftpRect, d.windowHover.x, d.windowHover.y) {
				delta := int16(wParam >> 16)
				if d.sftpScrollBy(sess, int32(delta)) {
					d.invalidate()
				}
				return
			}
		}
	}
	// G-TC-M2：下载任务中心滚动（指针在详情列→详情；否则→列表行）。
	if d.app.module == moduleSSH && d.app.ssh.downloadsOpen && d.windowHover.active {
		s := &d.app.ssh
		if s.downloadsDetailLimit > 0 && inside(d.taskCenterDetailHitRect, d.windowHover.x, d.windowHover.y) {
			next := max(0, min(s.downloadsDetailLimit, s.downloadsDetailScroll-int32(delta)*d.px(60)/120))
			if next != s.downloadsDetailScroll {
				s.downloadsDetailScroll = next
				invalidateRegion(d.hwnd, &d.taskCenterHitRect)
			}
			return
		}
		if inside(d.taskCenterHitRect, d.windowHover.x, d.windowHover.y) {
			next := max(0, s.downloadsScroll-int(delta)/40)
			if next != s.downloadsScroll {
				s.downloadsScroll = next
				invalidateRegion(d.hwnd, &d.taskCenterHitRect)
			}
			return
		}
	}
	if d.app.module == moduleAssets && d.windowHover.active {
		inv := &d.app.inventory
		if inside(inv.side, d.windowHover.x, d.windowHover.y) {
			inv.sideScroll = min(inv.sideMax, max(0, inv.sideScroll-int32(delta)*d.px(36)/120))
			d.invalidate()
			return
		}
		if inside(inv.viewport, d.windowHover.x, d.windowHover.y) {
			d.scrollAssets(-int32(delta) * d.px(54) / 120)
			return
		}
	}
	if d.app.module == moduleAPI && d.windowHover.active && !d.app.api.authModal {
		_, sidebar, _, _ := d.apiLayout(d.layout.workArea)
		if inside(sidebar, d.windowHover.x, d.windowHover.y) {
			api := &d.app.api
			if api.sidebarTab == 2 {
				api.envFirst = max(0, api.envFirst-int(delta)*3/120)
				d.invalidate()
				return
			}
			next := max(0, min(api.sidebarScrollLimit, api.sidebarScroll-int32(delta)*d.px(60)/120))
			if next != api.sidebarScroll {
				api.sidebarScroll = next
				invalidateRegion(d.hwnd, &sidebar)
			}
			return
		}
		_, req, _, resp := d.apiLayoutWithSplit(d.layout.workArea)
		if inside(req, d.windowHover.x, d.windowHover.y) {
			a := &d.app.api
			if a.tab == 2 {
				e := a.editor()
				e.top = max(0, min(e.limit, e.top-int(delta)*3/120))
				d.invalidate()
			}
			if a.tab == 0 || a.tab == 1 {
				a.requestRowFirst[a.tab] = max(0, a.requestRowFirst[a.tab]-int(delta)*3/120)
				d.invalidate()
			}
			return
		}
		if inside(resp, d.windowHover.x, d.windowHover.y) {
			api := &d.app.api
			next := max(0, min(api.respScrollLimit, api.respScroll-int(delta)*3/120))
			if next != api.respScroll {
				api.respScroll = next
				invalidateRegion(d.hwnd, &resp)
			}
			return
		}
	}
	if d.app.module == moduleSQL && d.windowHover.active {
		l := d.layout
		x, y := d.windowHover.x, d.windowHover.y
		if d.connPicker.open && inside(l.connPicker, x, y) {
			d.connPickerShift(-int(delta) / 120)
		} else if l.inspectorOn && inside(l.inspector, x, y) {
			d.scrollInspector(-int32(delta) * d.px(96) / 120)
			return
		} else if inside(l.sidebar, x, y) {
			if s := d.visibleExplorerSession(); d.explorerV4 && s != nil {
				e := &s.explorer
				step := int32(delta) * d.px(64) / 120
				if shiftDown() {
					e.scrollX = max(0, min(e.maxScrollX, e.scrollX-step))
				} else {
					d.app.sidebarScroll = max(0, min(e.maxScrollY, d.app.sidebarScroll-step))
				}
				invalidateRegion(d.hwnd, &l.sidebar)
				return
			}
			maxScroll := max(0, d.app.sidebarBottomY-l.sidebar.Bottom+d.app.sidebarScroll)
			next := min(maxScroll, max(0, d.app.sidebarScroll-int32(delta)*d.px(64)/120))
			if next != d.app.sidebarScroll {
				d.app.sidebarScroll = next
				invalidateRegion(d.hwnd, &l.sidebar)
			}
		} else if s := d.app.currentSession(); inside(l.results, x, y) && s != nil && s.result != nil && s.view.resultTab == 0 {
			if shiftDown() {
				offset := int32(delta) * d.px(2) / 120 * 20
				s.view.gridScrollX = max(0, min(s.view.gridScrollLimit, s.view.gridScrollX-offset))
			} else {
				s.view.gridScrollY = max(0, min(s.view.gridScrollYLimit,
					s.view.gridScrollY-int32(delta)*d.preferenceRowHeight(tableRowHeight)*3/120))
			}
			invalidateRegion(d.hwnd, &l.results)
		}
	}
}

func (d *nativeWindow) onKeyDown(wParam uintptr) bool {
	d.imeKeyBoundary()
	if d.ime.active {
		if wParam == vkEscape {
			d.cancelInputComposition()
			return true
		}
		return false
	}
	if d.ctActive() && !d.modal.open && d.popup == 0 {
		if d.ctHandleKey(wParam) {
			return true
		}
		return false
	}
	if d.explorerMenuKey(wParam) {
		return true
	}
	// 追踪模块快捷键：F5 开始/暂停、Ctrl+L 清屏、Ctrl+E 在 SQL 编辑器打开、Ctrl+B 切换左栏。
	if d.app.module == moduleTrace && d.tracerShortcut(wParam, ctrlDown(), shiftDown()) {
		return true
	}
	// SSH 终端查找：Ctrl+Shift+F（终端或主窗聚焦均可打开并聚焦查找输入框）。
	if d.app.module == moduleSSH && ctrlDown() && shiftDown() && (wParam == 'F' || wParam == 'f') &&
		!d.modal.open && !d.settingsDlg.open && !d.app.ssh.prompt.open && !d.app.ssh.hostForm.open && !d.app.ssh.downloadsOpen {
		if d.sshTermFindOpen() {
			return true
		}
	}
	// Ctrl+Shift+Enter：在选中主机上强制新建独立会话（多开）。
	if d.app.module == moduleSSH && ctrlDown() && shiftDown() && wParam == vkReturn &&
		!d.modal.open && !d.app.ssh.hostForm.open {
		s := &d.app.ssh
		if s.hostSel >= 0 && s.hostSel < len(s.hosts) {
			d.sshOpenHostSession(s.hosts[s.hostSel].id)
			return true
		}
	}
	// Ctrl+Alt+方向键：在 SSH 分屏窗格间移动焦点（键盘始终写入焦点窗格）。
	if d.app.module == moduleSSH && d.app.ssh.splitActive() && ctrlDown() && keyDownAsync(0x12) && !shiftDown() {
		switch wParam {
		case vkLeft, vkRight, vkUp, vkDown:
			if d.sshMoveSplitFocus(wParam) {
				return true
			}
		}
	}
	if d.sshSidebarKey(wParam, ctrlDown(), shiftDown(), keyDownAsync(0x12)) {
		return true
	}
	if d.sshTermFocused() {
		return d.sshHandleTermKey(wParam, ctrlDown(), shiftDown(), keyDownAsync(0x12)) // VK_MENU
	}
	if d.app.module == moduleSSH && !d.app.ssh.prompt.open && !d.app.ssh.hostForm.open && !d.app.ssh.downloadsOpen && !ctrlDown() && !shiftDown() {
		if d.app.ssh.sidebar.tab == sshSidebarHosts && d.sshHostListKey(wParam) {
			return true
		}
	}
	if d.app.module == moduleSQL && ctrlDown() && !shiftDown() && wParam == 0x4E { // Ctrl+N
		d.newQueryTab()
		return true
	}
	if d.app.module == moduleSQL && ctrlDown() && shiftDown() && wParam == 0x57 { // Ctrl+Shift+W
		if s := d.app.currentSession(); s != nil {
			d.ToggleReadOnlyOverride(s)
		}
		return true
	}
	if d.app.module == moduleAPI {
		if ctrlDown() && !shiftDown() && wParam == vkReturn {
			d.sendAPI()
			return true
		}
		if ctrlDown() && !shiftDown() && wParam == 0x4E { // Ctrl+N → 新建请求
			d.addAPIRequest()
			return true
		}
		if ctrlDown() && !shiftDown() && wParam == 0x53 { // Ctrl+S
			d.saveAPIRequest()
			return true
		}
		// 集合树焦点：F2 重命名、Delete 删除（走自绘弹窗）。
		if !ctrlDown() && !shiftDown() {
			if d.apiHandleTreeKey(wParam) {
				return true
			}
		}
		if wParam == vkEscape {
			if d.app.api.authModal {
				d.cancelAuthModal()
				return true
			}
			if d.toolPopup.open {
				d.closeToolPopup()
				return true
			}
			if d.app.api.respFindOpen {
				d.apiFindClose()
				return true
			}
			if d.app.api.pending {
				d.cancelAPI()
				return true
			}
		}
	}
	if ctrlDown() && wParam == 0x42 { // Ctrl+B 全局左侧栏收放
		if shiftDown() { // Ctrl+Shift+B 的旧 SQL 右侧抽屉入口已废止
			return true
		}
		d.toggleLeftSidebar()
		return true
	}
	if d.app.module == moduleSQL && ctrlDown() && (wParam == 0x43 || wParam == 0x41) {
		if s := d.app.currentSession(); s != nil && s.result != nil && d.gridFocused {
			if wParam == 0x43 {
				d.copySelection(s)
			} else {
				order := visibleRowOrder(s.result.active(), s.view)
				if len(order) > 0 {
					s.view.selMode = selRange
					s.view.selAnchorRow, s.view.selAnchorCol = 0, 0
					s.view.selRow, s.view.selCol = len(order)-1, len(s.result.active().columns)-1
				}
			}
			d.invalidate()
			return true
		}
	}
	if d.app.module == moduleSQL && inside(d.layout.results, d.windowHover.x, d.windowHover.y) {
		if s := d.app.currentSession(); s != nil && s.result != nil && s.view.selMode != selNone {
			order := visibleRowOrder(s.result.active(), s.view)
			rowH := d.preferenceRowHeight(tableRowHeight)
			moved := false
			switch wParam {
			case vkUp:
				if s.view.selRow > 0 {
					s.view.selRow--
					moved = true
				}
			case vkDown:
				if s.view.selRow < len(order)-1 {
					s.view.selRow++
					moved = true
				}
			case vkLeft:
				if s.view.selCol > 0 {
					s.view.selCol--
					moved = true
				}
			case vkRight:
				if s.view.selCol < len(s.result.active().columns)-1 {
					s.view.selCol++
					moved = true
				}
			}
			if moved {
				if shiftDown() {
					// Shift+方向键：保持锚点扩展矩形选区。
					if s.view.selMode == selNone {
						s.view.selAnchorRow, s.view.selAnchorCol = s.view.selRow, s.view.selCol
					}
					s.view.selMode = selRange
				} else if s.view.selMode == selCell || s.view.selMode == selRange {
					s.view.selAnchorRow, s.view.selAnchorCol = s.view.selRow, s.view.selCol
					s.view.selMode = selCell
				}
				// 保证焦点行在可视区。
				top := s.view.gridScrollY
				visible := d.layout.results.Bottom - d.layout.results.Top - d.px(80)
				rowTop := int32(s.view.selRow) * rowH
				if rowTop < top {
					s.view.gridScrollY = rowTop
				} else if rowTop+rowH > top+visible {
					s.view.gridScrollY = rowTop + rowH - visible
				}
				s.view.gridScrollY = max(0, min(s.view.gridScrollYLimit, s.view.gridScrollY))
				d.invalidate()
				return true
			}
		}
	}
	if wParam == vkInsert && shiftDown() && !ctrlDown() && d.pasteToFocus() {
		return true
	}
	switch wParam {
	case vkDelete:
		if d.apiFieldControl(vkDelete) {
			return true
		}
	case vkLeft, vkRight, vkHome, vkEnd, vkTabKey, vkEscape:
		d.app.api.inputEdit.selected = false
	}
	if d.bodyKey(wParam) {
		return true
	}
	if d.apiURLKeyDown(wParam) {
		return true
	}
	if d.explorerKey(wParam) {
		return true
	}
	if d.app.module == moduleSQL && ctrlDown() && shiftDown() && wParam == 0x46 {
		d.formatCurrentSQL()
		return true
	}
	if d.app.module == moduleSQL && ctrlDown() && wParam == 0xBF {
		d.toggleCurrentSQLComments()
		return true
	}
	if d.app.module == moduleSQL && ctrlDown() && shiftDown() && wParam == 0x55 {
		d.cycleCurrentSQLCase()
		return true
	}
	if d.app.module == moduleSQL && ctrlDown() && wParam == 0x48 {
		d.openHistorySearch()
		return true
	}
	if wParam == vkFind && ctrlDown() && d.app.module == moduleSQL {
		d.sqlFindOpen()
		return true
	}
	// 在 SQL 工作台内，主窗和编辑器均可通过 F5 / Ctrl+Enter 运行。
	if d.app.module == moduleSQL && (wParam == vkF5Key || (wParam == vkReturn && ctrlDown())) {
		d.runCurrent()
		return true
	}
	// 终端输入：回车提交。
	if wParam == vkReturn {
		if r, ok := d.hits.focusRect(d.focusIndex); ok {
			switch r.action.kind {
			case "ssh-more", "ssh-monitor", "ssh-record-toggle", "ssh-toggle", "sftp-follow", "ssh-tunnel-menu", "sftp-toggle", "sftp-download", "sftp-upload", "sftp-hidden", "sftp-path", "taskcenter-toggle", "dl-row", "taskcenter-detail-close", "dl-cancel", "dl-retry", "dl-reconfirm", "ssh-find-prev", "ssh-find-next", "ssh-find-close":
				ssh := &d.app.ssh
				if d.app.module == moduleSSH && !ssh.prompt.open && !ssh.hostForm.open &&
					(d.live == nil || d.sshLive != nil) {
					if r.action.kind != "sftp-download" {
						d.dispatch(r.action)
						return true
					}
					if sess := ssh.activeSession(); sess != nil && sess.sftpOpen {
						d.dispatch(r.action)
						return true
					}
				}
			case "sftp-dir", "sftp-parent":
				// 选中态按 Enter 进入目录 / 返回上级；目录请求在途时忽略。
				if ssh := &d.app.ssh; d.app.module == moduleSSH && !ssh.prompt.open && !ssh.hostForm.open &&
					(d.live == nil || d.sshLive != nil) {
					if sess := ssh.activeSession(); sess != nil && sess.sftpOpen && sess.status == sshConnected && !sess.sftpLoading {
						if r.action.kind == "sftp-parent" {
							d.sftpGoParent(sess)
						} else {
							d.sftpOpenEntry(sess, r.action.a)
						}
						return true
					}
				}
			case "ssh-broadcast-toggle", "ssh-broadcast-send", "ssh-broadcast-send-enter", "ssh-broadcast-livekeys",
				"ssh-broadcast-targets", "ssh-broadcast-targets-panes", "ssh-broadcast-targets-all", "ssh-broadcast-targets-clear",
				"ssh-broadcast-compose", "ssh-unsplit", "ssh-zmodem-cancel":
				if d.app.module == moduleSSH && !d.app.ssh.prompt.open && !d.app.ssh.hostForm.open &&
					(d.live == nil || d.sshLive != nil) {
					d.dispatch(r.action)
					return true
				}
			case "theme", "settings":
				// Mouse clicks retain a Tab navigation anchor, not an Enter target.
				if d.keyboardFocus {
					d.dispatch(r.action)
					return true
				}
			case "restab", "result-pane-toggle", "page", "tab", "tab-cycle", "tab-new", "sql-target-info", "result-copy-row", "export", "inspector",
				"result-trunc-hint", "sql-view-messages",
				"insp-preview", "insp-preview-copy", "insp-preview-insert", "insp-preview-newtab",
				"inv-search", "inv-search-clear", "inv-status-pick", "asset-filter-reset", "asset-copy", "asset-more", "asset-test", "inv-kind-pick", "inv-env-pick", "asset-page", "asset-detail", "asset-detail-close", "asset-open", "asset-new", "sql-new-connection":
				d.dispatch(r.action)
				return true
			case "sql-tools-open", "conn-open", "conn-pick", "conn-page", "sql-find-prev", "sql-find-next", "sql-find-close", "sql-obj-search-clear", "sql-obj-search",
				"explorer-node", "explorer-menu", "explorer-more", "explorer-retry", "explorer-scope", "explorer-search", "explorer-refresh",
				"explorer-tab", "explorer-select", "explorer-select-conn", "explorer-star", "explorer-fav", "explorer-fav-filter", "explorer-fav-insert", "explorer-hist",
				"explorer-hist-insert", "explorer-hist-filter", "explorer-hist-scope", "explorer-hist-clear",
				"explorer-toggle", "explorer-toggle-conn", "explorer-expand", "explorer-collapse", "explorer-open",
				"explorer-toggle-pane", "explorer-options",
				"trace-row", "trace-detail-close", "trace-threshold", "trace-page-prev", "trace-page-next",
				"audit-module", "audit-page-prev", "audit-page-next", "catalog-item", "catalog-up", "catalog-page", "catalog-retry", "catalog-refresh", "ssh-sess-close":
				d.dispatch(r.action)
				return true
			case "browse", "object":
				if d.app.module == moduleSQL && d.app.currentSession() != nil && !d.connPicker.open && !d.queryClosePrompt {
					d.focusAfterPaint = r.action
					d.dispatch(r.action)
					return true
				}
			case "sql-find-input":
				d.sqlFindMove(!shiftDown())
				return true
			case "api-resp-find":
				// Enter 下一个；Shift+Enter 上一个（与 SQL 查找一致）。
				if d.app.module == moduleAPI && !d.app.api.authModal {
					d.apiFindMove(!shiftDown())
					return true
				}
			case "sql-histrow", "hist-detail-close":
				if d.sqlHistoryVisible() {
					d.dispatch(r.action)
					return true
				}
			case "histrow", "audit-detail-close", "audit-copy-summary", "audit-search", "audit-target", "audit-refresh", "audit-status", "audit-view", "audit-period", "audit-duration", "audit-export", "audit-reset", "audit-tab", "audit-chain", "audit-json", "audit-sort":
				if d.app.module == moduleAudit {
					d.dispatch(r.action)
					return true
				}
			case "api-param-paste", "api-tree-fold", "api-tree-copy", "api-ptoggle", "api-htoggle", "api-body-check", "api-body-minify", "api-body-format", "api-body-wrap", "api-body-lineno", "api-body-type", "api-soap-template", "api-network", "api-env-edit", "api-env-pick", "api-batch-start", "api-batch-cancel", "api-assert-add", "api-assert-del", "api-coll-toggle", "api-coll-more", "api-req-more", "api-coll", "api-req", "api-diag-link", "api-details", "api-reqtab", "api-resptab",
				"api-url", "api-pkey", "api-pval", "api-pdel", "api-padd", "api-hdel", "api-hadd", "api-edit-page", "api-req-duplicate", "api-resp-diff", "api-response-clear", "api-resp-overflow", "api-resp-mode", "api-resp-copy", "api-resp-export", "api-resp-find-open", "api-resp-lineno", "api-resp-wrap":
				if !d.app.api.authModal {
					d.dispatch(r.action)
					return true
				}
			}
		}
	}
	// D56：结果表格键盘操作（Ctrl+C 复制选中行原值；上下键移动选中行）。
	if wParam == vkCKey && ctrlDown() && d.copyResultRowShortcut() {
		return true
	}
	// Ctrl+Tab 切标签（非编辑器焦点时也生效）
	switch wParam {
	case vkTabKey:
		d.cancelInputComposition()
		if ctrlDown() {
			if shiftDown() {
				d.cycleTab(-1)
			} else {
				d.cycleTab(1)
			}
			return true
		}
		// Tab 焦点链移动（进入键盘导航，显示焦点环）
		d.keyboardFocus = true
		d.moveFocus(shiftDown())
		d.invalidate()
		return true
	case vkEscape:
		if d.app.module == moduleSQL {
			if d.connPicker.open {
				d.connPickerClose()
				d.focusAfterPaint = act("conn-open", "", 0)
				return true
			}
			if d.find.open {
				d.sqlFindClose()
				return true
			}
			if d.sqlHistoryVisible() && d.sqlHistory.detailOpen {
				d.sqlHistoryDetailClose(true)
				return true
			}
		}
		if d.app.module == moduleTrace && d.app.trace.detailOpen {
			d.traceDetailClose(true)
			return true
		}
		// D57：认证弹窗优先响应 Esc（取消，不改绑定）。
		if d.app.module == moduleAPI && d.app.api.authModal {
			d.cancelAuthModal()
			return true
		}
		if d.app.module == moduleAPI && d.app.api.detailsOpen {
			d.dispatch(act("api-details", "", 0))
			return true
		}
		if d.app.module == moduleAssets && d.app.inventory.detailsOpen {
			d.dispatch(act("asset-detail-close", "", 0))
			return true
		}
		if d.app.module == moduleAudit && d.app.audit.detailOpen {
			d.auditDetailClose(true)
			return true
		}
		// G-TC-M2：任务详情 Esc 优先关详情，再收起面板。
		if d.app.module == moduleSSH && d.app.ssh.downloadsOpen {
			if d.app.ssh.downloadsSel >= 0 {
				d.app.ssh.downloadsSel = -1
				d.invalidate()
				return true
			}
			d.app.ssh.downloadsOpen = false
			d.invalidate()
			return true
		}
		// D53：内联模态优先响应 Esc（取消主机指纹确认/关闭变更阻断），焦点回到发起处。
		if d.app.ssh.prompt.open {
			d.rejectHostKey()
			d.restoreFocus()
			return true
		}
		if d.app.inspector {
			d.closeInspector()
			return true
		}
		if d.keyboardFocus {
			d.keyboardFocus = false
			d.invalidate()
			return true
		}
	case vkUp, vkDown, vkLeft, vkRight:
		if r, ok := d.hits.focusRect(d.focusIndex); ok && r.action.kind == "splitter" {
			step := 0.04
			next := d.currentRatio()
			if wParam == vkUp {
				next = clampF(next+step, 0.12, 0.85)
			} else if wParam == vkDown {
				next = clampF(next-step, 0.12, 0.85)
			}
			// 到达上下限时比例不变，不重复重排。
			if next != d.app.resultsHeightRatio {
				d.app.resultsHeightRatio = next
				d.relayout()
			}
			return true
		}
		if wParam == 0x71 { // F2 edits the focused result cell.
			if hit, ok := d.hits.focusRect(d.focusIndex); ok && hit.action.kind == "cell" && d.startGridCellInput(hit) {
				return true
			}
		}
		if (wParam == vkUp || wParam == vkDown) && d.onResultRowKey(wParam) {
			return true
		}
	}
	return false
}

func (d *nativeWindow) currentRatio() float64 {
	if d.app.resultsHeightRatio > 0 {
		return d.app.resultsHeightRatio
	}
	return 0.4
}

func (d *nativeWindow) imeKeyBoundary() {
	d.ime.echo, d.ime.charEcho = nil, nil
	if !d.ime.active {
		d.ime.target = composeTarget{}
		d.ime.source = 0
		d.ime.canceled = false
	}
}
func (d *nativeWindow) onChar(wParam uintptr) bool {
	if consumeIMEEcho(&d.ime.charEcho, wParam) {
		return true
	}
	if d.ime.active || d.ime.canceled {
		return false
	}
	return d.dispatchChar(wParam)
}
func (d *nativeWindow) dispatchChar(wParam uintptr) bool {
	t := d.inputTarget()
	high := d.ime.high
	d.ime.high = 0
	// TranslateMessage can generate control characters for keys already sent on WM_KEYDOWN.
	if t.field.kind == "ssh-term-focus" && (wParam < 0x20 || wParam == 0x7f) {
		return true
	}
	switch {
	case wParam == 1 || wParam == 3 || wParam == 24 || wParam == 25 || wParam == 26:
		return d.apiFieldControl(wParam)
	case wParam == 0x16: // Ctrl+V, translated by the Win32 message loop
		return d.pasteToFocus()
	case wParam == vkBack:
		return d.applyBackspaceToFocus()
	case wParam >= 0xD800 && wParam <= 0xDBFF:
		d.ime.high, d.ime.highTarget = uint16(wParam), t
		return t.field.kind != ""
	case wParam >= 0xDC00 && wParam <= 0xDFFF:
		if high != 0 && d.ime.highTarget == t && t.field.kind != "" {
			return d.applyTextToFocus(string(utf16.DecodeRune(rune(high), rune(wParam))))
		}
		return t.field.kind != ""
	}
	if wParam == vkReturn && d.app.module == moduleAPI && !d.app.api.authModal && !d.ime.active {
		if field, ok := d.hits.focusRect(d.focusIndex); ok && field.action.kind == "api-body" {
			return d.applyTextToFocus("\n")
		}
	}
	if t.field.kind == "ssh-term-focus" {
		return d.sshHandleTermChar(rune(wParam))
	}
	text := DSHInput(wParam)
	if text == "" {
		return false
	}
	return d.applyTextToFocus(text)
}

// Only the workbench's custom fields need clipboard handling. Native EDIT,
// Scintilla and terminal controls own their respective paste paths.
func (d *nativeWindow) pasteToFocus() bool {
	if d.ime.active || d.modal.open || d.popup != 0 || d.explorerMenu.open || d.settingsDlg.open {
		return false
	}
	kind := d.inputTarget().field.kind
	switch kind {
	case "api-auth-field":
		if effectiveAuthDraftStyle(&d.app.api) == "none" {
			return false
		}
	case "api-url", "api-body", "api-hkey", "api-hval", "api-pkey", "api-pval", "api-sidebar-search", "api-resp-find",
		"sql-obj-search", "sql-find-input", "filter":
	case "trace-search", "audit-search", "inv-search":
		if (kind == "trace-search" && d.app.module != moduleTrace) || (kind == "audit-search" && d.app.module != moduleAudit) || (kind == "inv-search" && d.app.module != moduleAssets) {
			return false
		}
	default:
		return false
	}
	return d.readClipboardForInput(func(text string) bool {
		if kind != "api-body" {
			text = strings.TrimRight(text, "\r\n")
			if strings.ContainsAny(text, "\r\n") {
				d.setToast("此输入框仅支持单行文本")
				return true
			}
			if kind == "api-url" {
				text = strings.TrimSpace(text)
			}
		} else {
			text = strings.ReplaceAll(text, "\r\n", "\n")
		}
		if text != "" {
			// A previous sidebar search must not intercept the currently focused field.
			d.applyTextToField(text)
		}
		return true
	})
}

// applyTextToFocus 把一段已提交文本追加到当前聚焦的文本框（D52 起同时服务 WM_CHAR
// 与 IME 提交结果，保证中文组合输入与直接输入走同一路径）。
func (d *nativeWindow) applyTextToFocus(text string) bool {
	if text == "" {
		return false
	}
	if d.sshTermFocused() {
		d.sshTermCaretsAnchor()
		return d.sshWriteTermBytes([]byte(text))
	}
	// D57：认证弹窗打开时，文本输入落到遮蔽草稿字段。
	if d.app.module == moduleAPI && d.app.api.authModal {
		return d.applyTextToField(text)
	}
	// 稳定文本目标优先：API/SSH 搜索框在过滤后树行数变化会让按序 focusIndex 漂移，
	// 这里按记住的 kind 直接路由，保证连续输入始终落到同一个搜索框。
	switch d.textTargetKind {
	case "api-sidebar-search":
		if d.apiFieldEdit(text, false) {
			return true
		}
		d.setAPISearch(d.app.api.sidebarSearch + text)
		d.invalidate()
		return true
	case "ssh-host-filter":
		d.applySidebarFilter(sidebarFilterSSH, d.sidebarFilterKeyword(sidebarFilterSSH)+text)
		return true
	case "tracer-search":
		d.app.tracer.search += text
		d.invalidate()
		return true
	case "tracer-quick-search":
		d.app.tracer.filter.Keyword += text
		d.tracerFilterChanged()
		return true
	}
	return d.applyTextToField(text)
}

func (d *nativeWindow) applyTextToField(text string) bool {
	if d.find.open && d.inputTarget().field.kind == "sql-find-input" {
		d.sqlFindAppend(text)
		return true
	}
	if d.app.module == moduleAPI && d.app.api.authModal {
		d.appendAuthDraft(text)
		return true
	}
	if d.apiFieldEdit(text, false) {
		return true
	}
	if r, ok := d.hits.focusRect(d.focusIndex); ok {
		switch r.action.kind {
		case "filter":
			if s := d.app.currentSession(); s != nil {
				next := s.view
				next.filter += text
				d.updateResultOrder(s, next)
			}
			d.invalidate()
			return true
		case "ssh-host-filter":
			d.applySidebarFilter(sidebarFilterSSH, d.sidebarFilterKeyword(sidebarFilterSSH)+text)
			return true
		case "sql-obj-search":
			d.sqlObjSearchAppend(text)
			return true
		case "sql-find-input":
			d.sqlFindAppend(text)
			return true
		case "trace-search":
			d.app.trace.search += text
			d.app.trace.page = 0
			d.invalidate()
			return true
		case "audit-search":
			d.app.audit.search += text
			d.app.audit.page = 0
			d.invalidate()
			return true
		case "inv-search":
			d.app.inventory.search += text
			d.app.inventory.cardRow = 0
			d.invalidate()
			return true
		}
	}
	return false
}

// applyBackspaceToFocus 删除当前聚焦文本框末尾一个字符（D52 起与 IME 共用）。
func (d *nativeWindow) applyBackspaceToFocus() bool {
	if d.find.open && d.inputTarget().field.kind == "sql-find-input" {
		d.sqlFindBackspace()
		return true
	}
	// D57：认证弹窗打开时，退格作用于遮蔽草稿字段。
	if d.app.module == moduleAPI && d.app.api.authModal {
		d.backspaceAuthDraft()
		return true
	}
	if d.apiFieldEdit("", true) {
		return true
	}
	if r, ok := d.hits.focusRect(d.focusIndex); ok {
		switch r.action.kind {
		case "audit-search":
			d.app.audit.search = trimLastRune(d.app.audit.search)
			d.app.audit.page = 0
			d.invalidate()
			return true
		case "inv-search":
			d.app.inventory.search = trimLastRune(d.app.inventory.search)
			d.app.inventory.cardRow = 0
			d.invalidate()
			return true
		case "filter":
			if s := d.app.currentSession(); s != nil {
				next := s.view
				next.filter = trimLastRune(next.filter)
				d.updateResultOrder(s, next)
			}
			d.invalidate()
			return true
		case "ssh-host-filter":
			d.applySidebarFilter(sidebarFilterSSH, trimLastRune(d.sidebarFilterKeyword(sidebarFilterSSH)))
			return true
		case "tracer-search":
			d.app.tracer.search = trimLastRune(d.app.tracer.search)
			d.invalidate()
			return true
		case "tracer-quick-search":
			d.app.tracer.filter.Keyword = trimLastRune(d.app.tracer.filter.Keyword)
			d.tracerFilterChanged()
			return true
		case "sql-obj-search":
			d.sqlObjSearchBackspace()
			return true
		case "sql-find-input":
			d.sqlFindBackspace()
			return true
		case "trace-search":
			d.app.trace.search = trimLastRune(d.app.trace.search)
			d.app.trace.page = 0
			d.invalidate()
			return true
		case "ssh-input":
			if sess := d.app.ssh.activeSession(); sess != nil {
				sess.input = trimLastRune(sess.input)
			}
			d.invalidate()
			return true
		}
	}
	return false
}

// DSHInput 把 WM_CHAR 的 wParam 转成可输入字符（不含控制字符）。
func DSHInput(wParam uintptr) string {
	c := rune(wParam)
	if c < 32 {
		return ""
	}
	return string(c)
}

func (d *nativeWindow) moveFocus(back bool) {
	n := d.hits.focusCount()
	if n == 0 {
		return
	}
	// D53：内联模态（主机指纹确认/阻挡）打开时，Tab 焦点限制在模态按钮内，
	// 避免键盘把焦点带到被遮罩覆盖的底层控件上。
	if scope, ok := d.modalFocusScope(); ok && len(scope) > 0 {
		cur := -1
		for i, idx := range scope {
			if idx == d.focusIndex {
				cur = i
				break
			}
		}
		if cur < 0 {
			if back {
				d.focusIndex = scope[len(scope)-1]
			} else {
				d.focusIndex = scope[0]
			}
			return
		}
		if back {
			d.focusIndex = scope[(cur-1+len(scope))%len(scope)]
		} else {
			d.focusIndex = scope[(cur+1)%len(scope)]
		}
		return
	}
	if back {
		d.focusIndex = (d.focusIndex - 1 + n) % n
	} else {
		d.focusIndex = (d.focusIndex + 1) % n
	}
}

// modalFocusScope 返回当前内联模态的焦点索引子集；无内联模态时 ok=false。
// 目前覆盖主机指纹确认对话框（D41/D53）。模态区域以 action.kind 前缀 hostkey- 标识。
func (d *nativeWindow) modalFocusScope() (scope []int, ok bool) {
	if d.app.module == moduleAPI && d.app.api.authModal {
		n := d.hits.focusCount()
		for i := 0; i < n; i++ {
			if r, ok2 := d.hits.focusRect(i); ok2 {
				if strings.HasPrefix(r.action.kind, "api-auth") {
					scope = append(scope, i)
				}
			}
		}
		return scope, true
	}
	if !d.app.ssh.prompt.open {
		return nil, false
	}
	n := d.hits.focusCount()
	for i := 0; i < n; i++ {
		if r, ok2 := d.hits.focusRect(i); ok2 {
			if strings.HasPrefix(r.action.kind, "hostkey-") {
				scope = append(scope, i)
			}
		}
	}
	return scope, true
}

// dispatch 执行命中动作。
func (d *nativeWindow) dispatch(a action) {
	// 追踪模块动作优先分流（仅 tracer-* 前缀，不影响其它模块）。
	switch a.kind {
	case "sql-view-messages":
		d.viewSQLMessages(a)
		return
	case "api-view-response":
		d.viewAPIResponse()
		return
	case "sql-error-page":
		if s := d.app.currentSession(); s != nil && s.result != nil && s.result.runID == a.a {
			s.result.errorPage = a.n
			d.invalidate()
		}
		return
	case "status-reclaim-memory":
		d.reclaimMemoryNow()
		return
	case auditTargetEdit, traceTargetEdit, traceQuickEdit:
		d.focusSidebarFilter(a.kind)
		return
	case "audit-search-clear", "audit-target-clear", "tracer-search-clear", "tracer-quick-search-clear":
		d.clearSidebarFilter(strings.TrimSuffix(a.kind, "-clear"))
		return
	}
	if strings.HasPrefix(a.kind, "tracer-") && d.tracerDispatch(a) {
		return
	}
	if d.app.module == moduleAudit && d.auditDispatch(a) {
		return
	}
	if d.dispatchV34SQL(a) {
		return
	}
	switch a.kind {
	case "home":
		d.homeAction(a)
	case "module":
		d.switchModule(module(a.n))
	case "caption":
		switch a.a {
		case "min":
			wapi.ShowWindow(d.hwnd, xcc.SW_MINIMIZE)
		case "max":
			d.toggleMaximized()
		case "close":
			wapi.PostMessageW(d.hwnd, wmClose, 0, 0)
		}
	case "theme":
		d.setNativeTheme(!d.app.theme.dark)
	case "settings":
		d.openSettings()
	case "tab":
		d.activateSession(a.n)
	case "tab-cycle":
		d.cycleTab(a.n)
	case "sql-target-info":
		if s := d.app.currentSession(); s != nil {
			if target := d.app.assetFor(s.assetID); target != nil {
				label, readOnly := sqlTargetCaption(target)
				if readOnly {
					label += " · 只读"
				}
				d.setToast(target.name + " · " + label)
				d.invalidate()
			}
		}
	case "tab-close":
		d.closeSession(a.n)
	case "tab-step":
		if s := d.app.currentSession(); s != nil {
			next := d.app.active + int(a.n)
			if next >= 0 && next < len(d.app.sessions) {
				d.activateSession(next)
			}
		}
	case "tab-list":
		var pt wapi.POINT
		for _, h := range d.hits.regions {
			if h.action == a {
				pt = wapi.POINT{X: h.rect.Left, Y: h.rect.Bottom}
				break
			}
		}
		if pt.X != 0 || pt.Y != 0 {
			d.openToolbarPopup("tabs", wapi.RECT{Left: pt.X, Top: pt.Y - d.px(26), Right: pt.X + d.px(22), Bottom: pt.Y})
		}
	case "tab-new":
		d.newQueryTab()
	case "browse":
		d.browseAsset(a.a)
	case "explorer-node", "explorer-menu", "explorer-more", "explorer-retry", "explorer-scope", "explorer-search", "explorer-refresh",
		"explorer-tab", "explorer-select", "explorer-select-conn", "explorer-star", "explorer-fav", "explorer-fav-filter", "explorer-fav-insert", "explorer-hist",
		"explorer-hist-insert", "explorer-hist-filter", "explorer-hist-scope", "explorer-hist-clear",
		"explorer-toggle", "explorer-toggle-conn", "explorer-expand", "explorer-collapse", "explorer-open",
		"explorer-toggle-pane", "explorer-options":
		d.explorerAction(a)
	case "catalog-item", "catalog-up", "catalog-page", "catalog-retry", "catalog-refresh":
		if s := d.app.currentSession(); d.app.module == moduleSQL && !d.connPicker.open &&
			!d.queryClosePrompt && d.live != nil && s != nil {
			d.catalogAction(s, a)
		}
	case "object":
		if s := d.app.currentSession(); s != nil {
			d.clearInspectorSelection()
			s.object = a.b
			s.objectAsset = a.a
			s.objectKind = browse.ObjectTable
			d.relayout()
		}
	case "result-pane-toggle":
		d.toggleResultPane(a)
	case "result-trunc-hint":
		msg := "结果集已达预览上限，请使用 TOP / LIMIT 或 WHERE 缩小查询范围"
		if s := d.app.currentSession(); s != nil && s.result != nil && strings.TrimSpace(s.result.message) != "" {
			msg = strings.TrimSpace(s.result.message)
			const hint = "请使用 TOP / LIMIT 或 WHERE 缩小查询范围"
			if !strings.Contains(msg, hint) {
				msg += "；" + hint
			}
		}
		d.setToast(msg)
	case "result-set-select":
		if s := d.app.currentSession(); s != nil {
			d.selectResultSet(s, a.n)
		}
	case "restab":
		if s := d.app.currentSession(); s != nil && !s.view.resultPaneCollapsed {
			if a.n != s.view.resultTab {
				d.endGridDrag()
				d.endGridSelection(true)
				d.gridScrollbarLeaveHover()
				d.closeContextMenu()
				d.sqlHistory = sqlHistoryState{}
			}
			s.view.resultTab = a.n
			d.syncResultPaneLayout(s)
			d.invalidate()
		}
	case "copy-result":
		d.copySelection(d.app.currentSession())
	case "cell":
		if s := d.app.currentSession(); s != nil && s.result != nil {
			// 旧命中（结果已替换/重排/切会话）不得改选当前结果。
			if _, ok := d.currentResultRowHit(a); !ok {
				return
			}
			col := -1
			for i, c := range s.result.active().columns {
				if c.key == a.a {
					col = i
					break
				}
			}
			if col >= 0 {
				if shiftDown() && s.view.selMode != selNone {
					s.view.selMode = selRange
				} else {
					s.view.selMode = selCell
					s.view.selAnchorRow, s.view.selAnchorCol = a.n, col
				}
				s.view.selRow, s.view.selCol = a.n, col
				s.view.selected = a.n
				s.view.selSnapshot = s.result.active()
				d.followInspectorResult()
				d.invalidate()
			}
		}
	case "grid-col":
		if s := d.app.currentSession(); s != nil && s.result != nil {
			col := -1
			for i, c := range s.result.active().columns {
				if c.key == a.a {
					col = i
					break
				}
			}
			order := visibleRowOrder(s.result.active(), s.view)
			if col >= 0 && len(order) > 0 {
				s.view.selMode = selRange
				s.view.selAnchorRow, s.view.selAnchorCol = 0, col
				s.view.selRow, s.view.selCol = len(order)-1, col
				d.gridFocused = true
				d.invalidate()
			}
		}
	case "grid-row":
		if s := d.app.currentSession(); s != nil && s.result != nil {
			if _, ok := d.currentResultRowHit(a); !ok {
				return
			}
			if shiftDown() && s.view.selMode != selNone {
				s.view.selMode = selRange
			} else {
				s.view.selMode = selRow
				s.view.selAnchorRow, s.view.selAnchorCol = a.n, 0
			}
			s.view.selRow = a.n
			s.view.selected = a.n
			if s.view.selMode == selRange {
				s.view.selCol = len(s.result.active().columns) - 1
				s.view.selAnchorCol = 0
			}
			s.view.selSnapshot = s.result.active()
			d.followInspectorResult()
			d.invalidate()
		}
	case "open-snippets-mgr":
		// 独立宽窗：不切换左侧对象树页签与选中态。
		d.openSnippetManager()
	case "cell-copy", "cell-set-null", "cell-undo", "cell-toggle-delete":
		d.handleGridCellMenuAction(d.app.currentSession(), a.kind)
	case "grid-vscroll", "grid-hscroll":
		d.finishGridCellInput(true)
		if s := d.app.currentSession(); s != nil {
			s.view.gridDrag = 1
			if a.kind == "grid-hscroll" {
				s.view.gridDrag = 2
			}
			if s.view.gridDrag == 1 {
				s.view.dragStart, s.view.dragBase = msgY(uintptr(0)), s.view.gridScrollY
			} else {
				s.view.dragStart, s.view.dragBase = 0, s.view.gridScrollX
			}
			procSetCapture.Call(d.hwnd)
		}
	case "grid-vscroll-page":
		d.finishGridCellInput(true)
		if s := d.app.currentSession(); s != nil {
			step := (d.layout.results.Bottom - d.layout.results.Top) / 2
			if s.view.gridScrollY < s.view.gridVThumb.Top {
				step = -step
			}
			s.view.gridScrollY = max(0, min(s.view.gridScrollYLimit, s.view.gridScrollY+step))
			d.invalidate()
		}
	case "grid-hscroll-page":
		d.finishGridCellInput(true)
		if s := d.app.currentSession(); s != nil {
			step := (d.layout.results.Right - d.layout.results.Left) / 2
			s.view.gridScrollX = max(0, min(s.view.gridScrollLimit, s.view.gridScrollX+step))
			d.invalidate()
		}
	case "run":
		d.runCurrent()
	case "format":
		d.formatCurrentSQL()
	case "toggle-comment":
		d.toggleCurrentSQLComments()
	case "cycle-case":
		d.cycleCurrentSQLCase()
	case "stop":
		d.stopCurrent()
	case "conn":
		d.cycleConnection()
	case "sql-tools-open":
		d.openToolbarPopup("sql-tools", d.sqlToolsAnchor)
	case "conn-open":
		d.openToolbarPopup("conn", d.toolbarRects[0])
	case "db-open":
		d.openToolbarPopup("db", d.toolbarRects[1])
	case "timeout-open":
		d.openToolbarPopup("timeout", d.toolbarRects[2])
	case "find-open":
		d.sqlFindOpen()
	case "explain-plan":
		d.explainCurrent()
	case "schema-compare":
		d.openSchemaCompareFromToolbar()
	case "proc-debug":
		d.procDebugOpenToolbar()
	case "grid-update-submit":
		d.commitGridEdit(d.app.currentSession())
	case "grid-update-discard":
		d.finishGridCellInput(false)
		if s := d.app.currentSession(); s != nil && s.gridEdit != nil && !s.gridEdit.committing {
			clear(s.gridEdit.changes)
			s.gridEdit.revision++
			d.invalidate()
		}
	case "save-snippet":
		d.saveCurrentSnippet()
	case "txn-commit", "txn-rollback":
		d.sqlManualTxnAction(a.kind)
	case "txn-toggle":
		if s := d.app.currentSession(); s != nil {
			s.autoCommit = !s.autoCommit
			d.setToast(condStr(s.autoCommit, "自动提交：开启", "自动提交：关闭"))
			d.invalidate()
		}
	case "conn-pick":
		if d.connPicker.open {
			opts := d.sqlConnOptions()
			if a.n >= 0 && a.n < len(opts) && opts[a.n].id == a.a {
				d.connPickerChoose(a.n)
				d.focusAfterPaint = act("conn-open", "", 0)
			}
		}
	case "conn-page":
		d.connPickerShift(a.n)
	case "sql-obj-search":
		d.keyboardFocus = true
		d.focusAfterPaint = act("sql-obj-search", "", 0)
		d.invalidate()
	case "sql-obj-search-submit":
		d.keyboardFocus = true
		d.focusAfterPaint = act("sql-obj-search", "", 0)
		d.submitExplorerSearch()
	case "sql-obj-search-clear":
		d.keyboardFocus = true
		d.sqlObjSearchClear()
		d.focusAfterPaint = act("sql-obj-search", "", 0)
	case "sql-find-prev":
		d.sqlFindPrev()
	case "sql-find-next":
		d.sqlFindNext()
	case "sql-find-close":
		d.sqlFindClose()
	case "sql-find-case":
		d.sqlFindToggleCase()
	case "empty-new-query":
		d.newQueryTab()
		return
	case "empty-snippet":
		d.openEmptySnippet(a.a)
		return
	case "toggle-drawer", "toggle-right", "toggle-sidebar", "toggle-left":
		d.toggleLeftSidebar()
		return
	case "dep-open-fk":
		d.openForeignKeyRelation(a.a, a.n)
		return
	case "deps-refresh":
		if s := d.app.currentSession(); s != nil {
			if n := s.explorer.nodes[a.a]; n != nil {
				if d.deps.ForeignKeys {
					d.fetchForeignKeyRelations(s, n)
				} else {
					d.fetchDependencies(n)
				}
			}
		}
		return
	case "deps-copy":
		var b strings.Builder
		b.WriteString("## 依赖关系 · " + d.deps.Object + "\n\n### 被谁引用\n")
		for _, row := range d.deps.ReferencedBy {
			b.WriteString("- " + row.Name + " (" + row.Type + ")\n")
		}
		b.WriteString("\n### 依赖了谁\n")
		for _, row := range d.deps.DependsOn {
			b.WriteString("- " + row.Name + " (" + row.Type + ")\n")
		}
		d.copyWithToast(b.String(), "已复制依赖清单 Markdown")
		return
	case "dep-open":
		d.openDependencyTarget(a.a)
		return
	case "inspector":
		d.toggleInspector()
	case "inspector-object":
		d.runInspectorObjectAction(a)
	case "inspector-copy-value":
		d.copyInspectorValue(a)
	case "inspector-scroll":
		d.scrollInspector(int32(a.n) * d.px(160))
	case "inv-search":
		d.focusSidebarFilter(sidebarFilterAssets)
	case "inv-search-clear":
		d.clearSidebarFilter(sidebarFilterAssets)
	case "filter", "trace-search", "audit-search", "api-sidebar-search":
		// 聚焦文本框
		if a.kind == "api-sidebar-search" {
			d.textTargetKind = a.kind
			d.focusSidebarFilter(sidebarFilterAPI)
		}
		if a.kind == "ssh-host-filter" {
			d.textTargetKind = a.kind
			d.focusSidebarFilter(sidebarFilterSSH)
		}
	case "sort":
		if s := d.app.currentSession(); s != nil {
			next := s.view
			if next.sortKey == a.a {
				next.sortAsc = !next.sortAsc
			} else {
				next.sortKey, next.sortAsc = a.a, true
			}
			d.updateResultOrder(s, next)
		}
		d.invalidate()
	case "row":
		s := d.app.currentSession()
		if d.app.module == moduleSQL && !d.connPicker.open && !d.queryClosePrompt &&
			s != nil && s.view.resultTab == 0 && s.result != nil && s.result.status == statusDone &&
			a.resultRow.snapshot == s.result.active() && a.resultRow.sessionID == s.id &&
			a.n >= 0 && a.n/d.currentResultPageSize()+1 == s.view.page {
			order := visibleRowOrder(s.result.active(), s.view)
			if a.n >= len(order) || order[a.n] != a.resultRow.sourceIndex {
				return
			}
			s.view.selected = a.n
			// 普通点击只更新选中行，不再自动弹出详情侧栏。
		}
	case "page":
		if s := d.app.currentSession(); s != nil {
			s.view.page += a.n
			if s.view.page < 1 {
				s.view.page = 1
			}
		}
		d.invalidate()
	case "export":
		d.exportDual()
	case "stream-export-cancel":
		if s := d.app.currentSession(); s != nil {
			d.streamExportCancel(s)
		}
	case "result-copy-row":
		if a.resultRow.snapshot == nil || a.resultRow == selectedResultRow(d.app.currentSession()) {
			d.copyResultRowAction()
		}
	case "rs-row-detail":
		d.openRowDetailFromAction(a)
	case "histrow":
		if d.app.module == moduleAudit {
			d.auditRowOpenByIndex(a.n)
		}
	case "sql-histrow":
		if d.sqlHistoryVisible() {
			d.sqlHistoryOpenByIndex(a.n)
		}
	case "hist-detail-close":
		if d.sqlHistoryVisible() && d.sqlHistory.detailOpen {
			d.sqlHistoryDetailClose(true)
		}
	case "audit-detail-close":
		d.auditDetailClose(true)
	case "audit-copy-summary":
		d.auditCopySummary()
	case "sql-new-connection":
		d.openConnectionDialog()
	case "asset-new":
		d.assetsNewForKind()
	case "asset-detail":
		d.assetsEdit(a.a)
	case "asset-detail-close":
		d.app.inventory.detailsOpen = false
		d.invalidate()
	case "asset-open":
		d.assetsOpen(a.a)
	case "asset-copy":
		d.copyAssetAddress(a.a)
	case "asset-test":
		d.testAsset(a.a)
	case "inv-status-pick":
		inv := &d.app.inventory
		if inv.status == a.a {
			inv.status = ""
		} else {
			inv.status = a.a
		}
		inv.scroll = 0
		d.invalidate()
	case "asset-filter-reset":
		inv := &d.app.inventory
		inv.search, inv.status, inv.scroll, inv.cardRow = "", "", 0, 0
		d.invalidate()
	case "asset-more":
		d.assetsMenu(a.a)
	case "asset-select":
		d.app.assetSelection = a.a
		d.invalidate()
	case "trace-threshold":
		d.cycleTraceThreshold()
	case "trace-row":
		d.traceRowOpenByIndex(a.n)
	case "trace-detail-close":
		d.traceDetailClose(true)
	case "trace-page-prev":
		d.tracePageShift(-1)
	case "trace-page-next":
		d.tracePageShift(1)
	case "audit-page-prev":
		d.auditPageShift(-1)
	case "audit-page-next":
		d.auditPageShift(1)
	case "audit-module":
		d.cycleAuditModule()
	case "inv-kind":
		d.cycleInvKind()
	case "inv-kind-pick":
		d.app.inventory.kind, d.app.inventory.cardRow = a.a, 0
		d.invalidate()
	case "inv-env-pick":
		d.app.inventory.env, d.app.inventory.cardRow = a.a, 0
		d.invalidate()
	case "asset-page":
		d.moveAssetRows(a.n)
	case "api-method":
		d.openAPIMethodPopup()
	case "api-request-tab":
		d.activateAPITab(a.n)
	case "api-request-tab-close":
		d.apiCloseTab(a.n)
	case "api-tabs-scroll-left":
		if d.app.api.apiTabScroll > 0 {
			d.app.api.apiTabScroll--
		}
		d.invalidate()
	case "api-tabs-scroll-right":
		a := &d.app.api
		maxStart := max(0, min(a.apiMaxTabScroll, len(a.openTabs)-1))
		if a.apiTabScroll < maxStart {
			a.apiTabScroll++
		}
		d.invalidate()
	case "api-tabs-all":
		an := d.app.api.apiTabsAllAnchor
		if an.Right <= an.Left {
			an = box(0, 0, 2, 2)
		}
		d.openToolPopup("api-tabs-all", an)
		d.invalidate()
	case "api-request-tab-new":
		d.addAPIRequest()
	case "api-sidebar-tab":
		d.app.api.sidebarTab = a.n
		d.app.api.sidebarScroll = 0
		d.invalidate()
	case "api-sidebar-refresh":
		d.app.api.sidebarScroll = 0
		d.app.api.sidebarScrollX = 0
		d.setToast("集合已刷新")
		d.invalidate()
	case "api-new-menu":
		d.openAPINewMenu()
	case "api-env-edit":
		if a.a == "bulk" {
			d.openAPIEnvBulkEditor()
		} else {
			d.environmentDialog(a.a, a.n)
		}
	case "api-env-pick":
		if a.n >= 0 && a.n < len(d.app.api.environments) {
			d.app.api.activeEnv = a.n
			d.app.api.envFirst = 0
			d.invalidate()
		}
	case "api-body-type":
		d.openToolPopup("api-body-type", d.app.api.bodyTypeAnchor)
	case "api-network":
		d.openAPINetworkModal()
	case "api-soap-template":
		an := d.app.api.soapTemplateAnchor
		if an.Right <= an.Left {
			an = box(0, 0, 2, 2)
		}
		d.openToolPopup("api-soap-template", an)
	case "api-assert-add":
		d.addAPIAssert()
	case "api-assert-del":
		if idx := atoiSafe(a.a); idx >= 0 {
			d.deleteAPIAssertAt(idx)
		}
	case "api-curl-import":
		// 空内容/非法命令在弹窗内校验：不关闭弹窗、不弹绿色成功 Toast，红色提示并保持焦点。
		d.showModalValidated(modalInput, "导入 cURL", "粘贴 cURL 命令", "", "", false,
			"仅解析生成草稿，不会自动发送；支持 -k/-x，不支持 -u/-U/-F 文件/证书等参数。", "", "导入",
			func(text string) string {
				_, msg := validateCurlImportInput(text)
				return msg
			},
			func(text string, _ bool) {
				d.importAPICurl(strings.TrimSpace(text))
			})
	case "api-curl-menu":
		an := d.app.api.curlAnchor
		if an.Right <= an.Left {
			an = box(0, 0, 2, 2)
		}
		d.openToolPopup("api-curl-menu", an)
		d.invalidate()
	case "api-resp-tree":
		d.setResponseMode("树形")
	case "api-tree-fold", "api-tree-copy":
		d.apiTreeAction(a.n, a.kind == "api-tree-copy")
	case "api-resp-original":
		d.setResponseMode("")
	case "api-resp-mode":
		if d.app.api.response != nil && !d.app.api.pending {
			d.openToolPopup("api-resp-mode", d.app.api.respModeAnchor)
		}
	case "api-resp-overflow":
		// 打开响应工具栏溢出菜单（详情抽屉展开时收纳的次要操作）。
		an := d.app.api.respOverflowAnchor
		if an.Right <= an.Left {
			an = box(0, 0, 2, 2)
		}
		d.openToolPopup("api-resp-overflow", an)
		d.invalidate()
	case "api-splitter":
		// 由 onMouseDown 接管捕获；此处仅保留键盘/辅助入口。
		d.invalidate()
	case "api-reqtab":
		d.app.api.tab = a.n
		d.app.api.editField = ""
		d.invalidate()
	case "api-resptab":
		d.app.api.respTab = a.n
		d.invalidate()
	case "api-send":
		d.sendAPI()
	case "api-cancel":
		d.cancelAPI()
	case "api-url":
		d.apiURLEditEnter()
	case "api-body":
		d.app.api.editField = "body"
		d.invalidate()
	case "api-body-check":
		d.validateBody()
	case "api-body-format":
		d.formatAPIRequestBody()
	case "api-body-minify":
		d.minifyAPIRequestBody()
	case "api-body-lineno":
		d.app.api.bodyLineNo = !d.app.api.bodyLineNo
		d.invalidate()
	case "api-body-wrap":
		d.app.api.bodyWrap = !d.app.api.bodyWrap
		d.invalidate()
	case "api-resp-format":
		d.formatAPIResponseJSON()
	case "api-resp-minify":
		d.minifyAPIResponseJSON()
	case "api-resp-lineno":
		d.app.api.respLineNo = !d.app.api.respLineNo
		d.invalidate()
	case "api-resp-wrap":
		d.app.api.respWrap = !d.app.api.respWrap
		d.invalidate()
	case "api-resp-copy":
		d.copyAPIResponseBody()
	case "api-resp-export":
		d.exportAPIResponse()
	case "api-hkey":
		d.app.api.editField = "hkey"
		d.app.api.editHeader = a.n
		d.invalidate()
	case "api-hval":
		d.app.api.editField = "hval"
		d.app.api.editHeader = a.n
		d.invalidate()
	case "api-htoggle":
		api := &d.app.api
		if a.n >= 0 && a.n < len(api.headers) {
			api.headers[a.n].disabled = !api.headers[a.n].disabled
			d.setToast(condStr(api.headers[a.n].disabled, "已停用请求头：不发送、不参与变量冻结、不导出 cURL", "已启用请求头"))
			d.invalidate()
		}
	case "api-hadd":
		if len(d.app.api.headers) > 0 {
			d.app.api.headers = append(d.app.api.headers, apiHeader{})
		}
		d.app.api.editField = "hkey"
		d.app.api.editHeader = max(0, len(d.app.api.headers)-1)
		d.app.api.requestRowFirst[1] = d.app.api.editHeader
		d.focusAfterPaint = act("api-hkey", "", d.app.api.editHeader)
		d.invalidate()
	case "api-hdel":
		d.apiHeaderDeleteAt(a.n)
	case "api-pkey", "api-pval":
		d.apiParamEditBegin(strings.TrimPrefix(a.kind, "api-"), a.n)
	case "api-param-paste":
		d.readClipboardForInput(func(text string) bool {
			if !d.app.api.appendParams(text) {
				d.setToast("请粘贴每行一组的 键=值 或制表符分隔的两列，最多 1000 行")
			} else {
				d.setToast("参数已追加到 URL")
				d.invalidate()
			}
			return true
		})
	case "api-ptoggle":
		api := &d.app.api
		api.toggleParam(a.n)
		d.setToast("仅启用的参数写入 URL 并随请求保存")
		d.invalidate()
	case "api-pdel":
		d.apiParamDeleteAt(a.n)
	case "api-padd":
		d.apiParamAddRow()
		d.app.api.requestRowFirst[0] = d.app.api.editHeader
		d.focusAfterPaint = act("api-pkey", "", d.app.api.editHeader)
	case "api-edit-page":
		if a.b == "headers" && d.app.api.tab == 1 {
			d.app.api.requestRowFirst[1] += a.n
		} else if a.b == "params" && d.app.api.tab == 0 {
			d.app.api.requestRowFirst[0] += a.n
		}
		d.invalidate()
	case "api-env":
		d.cycleAPIEnv()
	case "api-env-menu":
		d.openAPIEnvPopup()
	case "api-ssh-route":
		d.chooseSSHRoute(nil, func(id string) {
			if !d.app.api.pending {
				a := &d.app.api
				a.sshRoute = id
				if strings.TrimSpace(id) != "" {
					a.proxyURL = "" // SSH 隧道与 HTTP/SOCKS5 代理严格互斥
				}
				if spec := a.activeRequestSpec(); spec != nil {
					spec.sshRoute, spec.proxyURL = a.sshRoute, a.proxyURL
				}
				d.invalidate()
			}
		})
	case "api-timeout":
		if !d.app.api.pending && !d.app.api.authModal {
			d.openToolPopup("api-timeout", d.app.api.timeoutAnchor)
		}
	case "api-auth":
		// D57：点击认证徽标打开认证设置弹窗（方式/引用/遮蔽录入）。
		d.openAuthModal()
	case "api-auth-style":
		if a.a != "" {
			d.apiAuthSetDraftStyle(a.a)
		} else {
			d.cycleAPIAuth()
			d.app.api.authField = 0
			d.app.api.authDraftKey = ""
			d.app.api.authDraftUser = ""
			d.refreshAuthRefs()
			d.invalidate()
		}
	case "api-auth-save":
		d.commitAuthDraft()
	case "api-auth-cancel":
		d.cancelAuthModal()
	case "api-auth-field":
		d.app.api.authField = a.n
		d.invalidate()
	case "api-auth-pick":
		d.apiAuthPickRef(a.a)
	case "api-coll-toggle":
		d.toggleAPICollection(a.a)
	case "api-diag-link":
		d.apiFlowAction(a.a)
	case "api-details":
		d.app.api.detailsOpen = !d.app.api.detailsOpen
		d.invalidate()
	case "api-coll":
		api := &d.app.api
		if a.n < 0 || a.n >= len(api.collections) {
			return
		}
		// 单击集合仅选中，不展开、不打开请求。
		d.browseAPICollection(a.n)
	case "api-req":
		d.selectAPIRequest(a.a, a.b)
	case "api-coll-more", "api-req-more":
		d.openAPITreeMoreMenu(a.a, a.b)
	case "api-coll-new":
		d.addAPICollection()
	case "api-batch-start":
		d.startAPIBatch("")
	case "api-batch-cancel":
		d.cancelAPIBatch()
	case "api-req-new":
		d.addAPIRequest()
	case "api-req-save":
		d.saveAPIRequest()
	case "api-req-duplicate":
		d.duplicateAPIRequest(a.a, a.b)
	case "api-resp-diff":
		if d.app.module == moduleAPI && !d.app.api.authModal {
			d.openAPIResponseDiff()
		}
	case "api-binary-save":
		if d.app.module == moduleAPI && !d.app.api.authModal {
			d.saveAPIBinaryResponse()
		}
	case "api-response-clear":
		if d.app.module == moduleAPI && !d.app.api.pending && !d.app.api.authModal {
			d.dropAPIResponse(&d.app.api, true)
			d.focusAfterPaint = act("api-details", "", 0)
			d.invalidate()
		}
	case "api-history-pick":
		if d.app.module == moduleAPI && !d.app.api.authModal {
			d.selectAPIHistory(a.n)
		}
	case "api-recent-open":
		if d.app.module == moduleAPI && !d.app.api.authModal {
			d.openAPIHistoryDraft(a.n)
		}
	case "api-curl-copy":
		if d.app.module == moduleAPI && !d.app.api.authModal {
			d.copyAPICurl()
		}
	case "api-resp-find-open":
		if d.app.module == moduleAPI && !d.app.api.authModal {
			if d.app.api.respFindOpen {
				d.apiFindClose()
			} else {
				d.apiFindOpen()
			}
		}
	case "api-resp-find-close":
		if d.app.module == moduleAPI && !d.app.api.authModal {
			d.apiFindClose()
		}
	case "api-resp-find-next":
		if d.app.module == moduleAPI && !d.app.api.authModal {
			d.apiFindMove(true)
		}
	case "api-resp-find-prev":
		if d.app.module == moduleAPI && !d.app.api.authModal {
			d.apiFindMove(false)
		}
	case "api-resp-find-case":
		if d.app.module == moduleAPI && !d.app.api.authModal {
			d.apiFindToggleCase()
		}
	case "ssh-toggle":
		d.toggleSSHSession()
	case "ssh-monitor":
		d.toggleSSHRemoteMonitor()
	case "ssh-record-toggle":
		d.toggleSSHRecording()
	case "ssh-zmodem-cancel":
		sess := d.app.ssh.activeSession()
		if d.app.ssh.splitActive() && a.n >= 0 && a.n < len(d.app.ssh.splitPanes) {
			if pane := d.sshSessionByID(d.app.ssh.splitPanes[a.n]); pane != nil {
				sess = pane
			}
		}
		d.sshZmodemCancel(sess)
	case "ssh-interrupt":
		d.sshTermFocusViewport(d.app.ssh.activeSession())
		d.sshWriteTermBytes([]byte{0x03})
	case "ssh-tab-prev":
		d.app.ssh.tabScroll = max(0, d.app.ssh.tabScroll-1)
		d.invalidate()
	case "ssh-tab-next":
		d.app.ssh.tabScroll = min(max(0, len(d.app.ssh.sessions)-1), d.app.ssh.tabScroll+1)
		d.invalidate()
	case "ssh-tab-all":
		d.app.ssh.tabScroll = 0
		d.invalidate()
	case "ssh-broadcast-toggle":
		d.toggleSSHBroadcast()
	case "ssh-broadcast-send":
		d.sshBroadcastSend(false)
	case "ssh-broadcast-send-enter":
		d.sshBroadcastSend(true)
	case "ssh-broadcast-livekeys":
		d.toggleSSHBroadcastLiveKeys()
	case "ssh-broadcast-targets":
		d.openSSHBroadcastTargets()
	case "ssh-broadcast-targets-panes":
		d.sshBroadcastSelectPanes()
	case "ssh-broadcast-targets-all":
		d.sshBroadcastSelectAllConnected()
	case "ssh-broadcast-targets-clear":
		d.sshBroadcastClearTargets()
	case "ssh-broadcast-compose":
		d.focusSSHBroadcastCompose()
	case "ssh-pane-focus":
		d.sshFocusPane(a.n)
	case "ssh-unsplit":
		d.sshUnsplit()
	case "ssh-reconnect", "ssh-reconnect-card":
		d.reconnectSSH()
	case "ssh-clear":
		d.clearSSHScreen(d.app.ssh.activeSession())
	case "ssh-host":
		// 单击：仅选中高亮；已有会话则切换激活，绝不新建标签（杜绝僵尸标签）。
		d.sshActivateHostSession(a.a)
	case "ssh-group":
		d.sshToggleGroup(a.a)
	case "ssh-host-open":
		d.sshConnectOrActivate(a.a)
	case "ssh-host-more":
		d.sshMenuFromAnchor(a)
	case "ssh-sidebar-tab":
		d.sshSelectSidebar(a.n)
	case "ssh-snippet-new":
		d.openSSHSnippet("")
	case "ssh-snippet":
		d.useSSHSnippet(a.a)
	case "ssh-history":
		d.app.ssh.sidebar.historySel = a.a
		d.invalidate()
	case "ssh-recent":
		d.sshOpenRecent(a.a)
	case "ssh-host-filter":
		d.textTargetKind = "ssh-host-filter"
		d.focusSidebarFilter(sidebarFilterSSH)
		d.invalidate()
	case "api-sidebar-search-clear":
		d.clearSidebarFilter(sidebarFilterAPI)
	case "ssh-host-filter-clear":
		d.clearSidebarFilter(sidebarFilterSSH)
	case "ssh-host-new":
		d.openSSHNewMenu()
	case "ssh-term-focus":
		d.sshFocusTerminalPaneByHit(a.n)
	case "ssh-host-new-empty", "ssh-host-empty-new", "ssh-host-new-top":
		d.openSSHHostForm()
	case "ssh-host-refresh":
		d.refreshSSHHosts()
	case "ssh-config-import":
		d.openSSHConfigImport()
	case "ssh-sess":
		s := &d.app.ssh
		if a.n >= 0 && a.n < len(s.sessions) {
			if s.splitActive() {
				if idx := s.splitPaneIndexOfSession(s.sessions[a.n].id); idx >= 0 {
					d.sshFocusPane(idx)
				} else {
					s.active = a.n
					d.sshUnsplit()
					d.sshTermFocusViewport(s.activeSession())
				}
			} else {
				s.active = a.n
				d.sshTermFocusViewport(s.activeSession())
			}
			d.syncSSHRemoteMonitors()
			d.syncSSHActivePTY()
		}
		d.invalidate()
	case "ssh-sess-close":
		d.closeSSHSession(a.n)
	case "ssh-input-submit":
		d.sshWriteTermBytes([]byte("\r"))
	case "ssh-form-cancel":
		d.closeModal()
		d.sshFormCancel()
	case "sftp-toggle":
		if sess := d.app.ssh.activeSession(); sess != nil {
			if sess.sftpPathEditing {
				sess.sftpPathEditing = false
				d.destroySFTPPathEdit()
			}
			sess.sftpOpen = !sess.sftpOpen
			sess.sftpGen++
			if sess.sftpOpen {
				sess.sftpScroll = 0
				d.refreshSFTPDir(sess)
			} else {
				sess.sftpLoading = false
				sess.clearSFTPSelection()
				if sess.sftpCancel != nil {
					sess.sftpCancel()
					sess.sftpCancel = nil
				}
			}
			if !sess.sftpOpen {
				d.cancelSFTPFollow(sess)
			}
		}
		d.invalidate()
	case "sftp-follow":
		if sess := d.app.ssh.activeSession(); sess != nil {
			sess.sftpFollow = !sess.sftpFollow
			if sess.sftpFollow {
				sess.sftpManual = false
				switch {
				case sess.termCWD == "":
					// Shell 尚未上报目录：开关保持开启等待后续 OSC 7，但如实提示未同步。
					d.setToast("已开启跟随，但当前 Shell 尚未上报目录（需支持 OSC 7）")
				case d.sftpFollowNow(sess):
					d.setToast("已开启跟随终端目录（同步至 " + sess.termCWD + "）")
				default:
					d.setToast("已开启跟随终端目录")
				}
			} else {
				d.cancelSFTPFollow(sess)
				d.setToast("已关闭跟随终端目录")
			}
		}
		d.invalidate()
	case "sftp-file":
		// 单击仅选中；下载走行内图标或右键菜单，双击不静默打开。
		d.sftpSelectEntry(d.app.ssh.activeSession(), a.a)
	case "sftp-upload":
		d.sftpPickAndUpload()
	case "sftp-hidden":
		if sess := d.app.ssh.activeSession(); sess != nil {
			sess.sftpShowHidden = !sess.sftpShowHidden
			sess.clearSFTPSelection()
			sess.sftpScroll = 0
			// 选中项被隐藏过滤掉时取消选中，避免悬空选中态。
			if sess.sftpSelected != sftpParentName && sess.sftpEntryByName(sess.sftpSelected) == nil {
				sess.clearSFTPSelection()
			}
		}
		d.invalidate()
	case "sftp-filter":
		d.beginSFTPInput(d.app.ssh.activeSession(), true)
	case "sftp-sort":
		if s := d.app.ssh.activeSession(); s != nil {
			if s.sftpSortDesc {
				s.sftpSortField = (s.sftpSortField + 1) % 3
			}
			s.sftpSortDesc = !s.sftpSortDesc
			s.sftpScroll = 0
			s.sftpLastSelectIdx = -1
			d.invalidate()
		}
	case "sftp-path":
		if sess := d.app.ssh.activeSession(); sess != nil {
			d.beginSFTPPathEdit(sess)
		}
	case "ssh-find-prev":
		d.sshTermFindMove(-1)
	case "ssh-find-next":
		d.sshTermFindMove(1)
	case "ssh-find-close":
		d.sshTermFindClose()
	case "taskcenter-toggle":
		// G-TC-M2：下载任务中心开合（只读、零拨号）。
		s := &d.app.ssh
		s.downloadsOpen = !s.downloadsOpen
		s.downloadsSel = -1
		s.downloadsScroll = 0
		s.downloadsDetailScroll = 0
		// P2-2：覆盖层打开时暂停远程监控，关闭后按状态恢复。
		d.syncSSHRemoteMonitors()
		d.syncSSHActivePTY()
		d.invalidate()
	case "ssh-more":
		d.openToolPopup("ssh-more", d.sshMoreAnchor)
	case "ssh-tunnel-menu":
		d.openSSHTunnelMenu()
	case "dl-row":
		// G-TC-M2：行点击选中本帧快照中的任务并打开详情。
		s := &d.app.ssh
		if a.n >= 0 && a.n < len(s.downloadsRows) {
			s.downloadsSel = a.n
			s.downloadsDetailScroll = 0
		}
		d.invalidate()
	case "taskcenter-detail-close":
		d.app.ssh.downloadsSel = -1
		d.invalidate()
	case "dl-cancel":
		// G-TC-M3：取消只作用于当前在途尝试（重复点击幂等）。
		d.cancelSelectedTask()
	case "dl-retry":
		// G-TC-M3：显式重试（资产/身份/凭据复核后按冻结 spec 执行）。
		d.retryTaskFromCenter()
	case "dl-reconfirm":
		// G-TC-M3：目标冲突 → 展示实际目标并确认 → ReconfirmOverwrite。
		d.reconfirmTaskFromCenter()
	case "sftp-up":
		if sess := d.app.ssh.activeSession(); sess != nil {
			d.sftpGoParent(sess)
		}
		d.invalidate()
	case "sftp-refresh":
		if sess := d.app.ssh.activeSession(); sess != nil {
			sess.sftpManual = true
			d.cancelSFTPFollow(sess)
			sess.sftpScroll = 0
			sess.sftpGen++
			d.refreshSFTPDir(sess)
		}
		d.setToast("已刷新目录")
		d.invalidate()
	case "sftp-dir", "sftp-parent":
		// 单击仅选中列表行（含「..」）；进入/返回走双击或 Enter（见
		// onSFTPDoubleClick / onKeyDown）。
		d.sftpSelectEntry(d.app.ssh.activeSession(), a.a)
	case "sftp-download":
		d.startDownload(a.a)
	case "sftp-cancel":
		if sess := d.app.ssh.activeSession(); sess != nil && sess.sftpTrans != nil && sess.sftpTrans.pending {
			if cancel := sess.sftpTrans.batchCancel; cancel != nil {
				cancel()
				sess.sftpTrans.canceling = true
			} else if d.sshLive != nil {
				d.sshLive.cancelTransfer(sess.sftpTrans.id)
				sess.sftpTrans.canceling = true
			} else {
				sess.sftpTrans.canceled = true
				sess.sftpTrans.pending = false
			}
		}
		d.invalidate()
	case "sftp-trans-dismiss":
		if sess := d.app.ssh.activeSession(); sess != nil && sess.sftpTrans != nil && !sess.sftpTrans.pending {
			sess.sftpTrans = nil
		}
		d.invalidate()
	case "hostkey-confirm":
		d.confirmHostKey()
	case "hostkey-reject":
		d.rejectHostKey()
	case "popup-ok":
		d.closePopup()
	}
}

// mockDirEntries 返回模拟目录项。
func mockDirEntries(name string) []sftpEntry {
	switch name {
	case "logs":
		return []sftpEntry{{name: "app.log", size: 204800}, {name: "error.log", size: 4096}}
	case "deploy":
		return []sftpEntry{{name: "release-1.2.tar.gz", size: 10485760}, {name: "README.md", size: 1024}}
	}
	return nil
}

func condStr(b bool, x, y string) string {
	if b {
		return x
	}
	return y
}

// ---------- 会话与标签 ----------

func (d *nativeWindow) switchModule(m module) {
	d.hideTooltipPopup()
	d.endExplorerScrollDrag(true)
	d.endHomeScrollbarDrag(true)
	d.closeModal()
	if d.settingsDlg.open {
		d.closeSettings()
	}
	d.dismissSQLCompletion()
	d.cancelInputComposition()
	// 切换模块即离开结果视图：结束进行中的框选与滚动条拖拽。
	d.endGridSelection(true)
	if d.app.module == moduleSQL && m != moduleSQL {
		d.sqlHistory = sqlHistoryState{}
		d.finishSQLFind()
		d.connPicker = connPickerState{}
	}
	d.focusAfterPaint = action{}
	if d.app.module == moduleSSH && m != moduleSSH {
		d.sshTermBlurViewport()
	}
	d.app.module = m
	if m == moduleAudit {
		d.refreshAudit(false)
	}
	if m == moduleHome {
		d.enterHome()
	} else {
		d.home.mon.Stop()
	}
	// 进入追踪模块：切换到新工作台（首次进入启用并载入快照列表）。
	if m == moduleAssets {
		// 进入资产页即按三大类真实数据重建列表与计数（杜绝缓存过期 / 显示 0）。
		d.refreshAssetsFromModules()
	}
	if m == moduleTrace {
		d.enterTracer()
	}
	// 切模块立即隐藏另一模块侧栏的原生筛选框，避免穿透残留。
	d.hideSidebarFilterEdits()
	if m == moduleSSH {
		d.sshTermFocusViewport(d.app.ssh.activeSession())
	}
	if m == moduleAPI {
		// 进入 API 模块：不再强制预开默认标签（杜绝幽灵「请求 1」），
		// 0 标签时由 paintAPIEmpty 呈现空态欢迎页；已有标签仅做索引归位。
		d.textTargetKind = ""
		if n := len(d.app.api.openTabs); n > 0 {
			if d.app.api.activeTabIndex < 0 || d.app.api.activeTabIndex >= n {
				d.app.api.activeTabIndex = 0
			}
		}
	}
	if m == moduleSQL {
		if p, ok := d.panes[d.sessionID()]; ok {
			p.Show()
		}
		d.relayout()
	} else {
		for _, p := range d.panes {
			p.Hide()
		}
	}
	// P2-2：进入/离开 SSH 模块时同步远程监控运行态（离开停止，返回按会话状态恢复）。
	d.syncSSHRemoteMonitors()
	d.syncSSHActivePTY()
	d.invalidate()
}

func (d *nativeWindow) saveSessionView() {
	// Capture the directional selection and viewport for pane recreation.
	if s := d.app.currentSession(); s != nil {
		if pane, ok := d.panes[s.id]; ok {
			s.text = pane.GetText()
			s.docTextHash = sessionTextHash(s.text)
			s.docSynced = true
			s.anchor, s.cursor = pane.SelectionEndpoints()
			s.scrollTop = pane.FirstVisibleLine()
			s.viewSaved = true
		}
	}
}

func (d *nativeWindow) restoreSessionView(s *session) {
	if !s.viewSaved {
		return
	}
	clampPosition := func(pos int) int {
		pos = min(len(s.text), max(0, pos))
		for pos > 0 && pos < len(s.text) && !utf8.RuneStart(s.text[pos]) {
			pos--
		}
		return pos
	}
	pane := d.panes[s.id]
	if pane == nil {
		return
	}
	pane.SetSelection(clampPosition(s.anchor), clampPosition(s.cursor))
	// SetSelection scrolls the caret into view, even when the saved viewport starts at line zero.
	pane.SetFirstVisibleLine(max(0, s.scrollTop))
}

func (d *nativeWindow) newSession() {
	id := d.app.nextID
	d.app.nextID++
	assetID, browseID := "orders-prod", "orders-prod"
	queryDatabase := ""
	if d.live != nil {
		assetID, browseID = "", ""
	}
	if s := d.app.currentSession(); s != nil {
		assetID, browseID = s.assetID, s.browse
		queryDatabase = s.queryDatabase
		if d.live != nil {
			if record, ok := d.connections().Get(assetID); ok && record.Database != "" {
				queryDatabase = record.Database
			}
		}
	}
	s := &session{
		id: id, name: d.nextQueryTabTitle() + ".sql",
		text: d.initialQueryFor(assetID), assetID: assetID, browse: browseID,
		queryDatabase: queryDatabase, view: defaultView(),
	}
	s.savedHash = sessionTextHash(s.text)
	d.app.sessions = append(d.app.sessions, s)
	d.activateSession(len(d.app.sessions) - 1)
}

func (d *nativeWindow) openSessionFor(assetID string) {
	// 若已有该目标的会话则切换，否则新建。
	for i, s := range d.app.sessions {
		if s.assetID == assetID {
			d.activateSession(i)
			return
		}
	}
	id := d.app.nextID
	d.app.nextID++
	s := &session{id: id, name: fmt.Sprintf("查询 %s.sql", assetID), text: d.initialQueryFor(assetID), assetID: assetID, browse: assetID, view: defaultView()}
	s.savedHash = sessionTextHash(s.text)
	d.app.sessions = append(d.app.sessions, s)
	d.activateSession(len(d.app.sessions) - 1)
}

func (d *nativeWindow) initialQueryFor(assetID string) string {
	if d.live != nil {
		return ""
	}
	switch assetID {
	case "orders-prod":
		return orderQuery
	case "inventory-staging":
		return inventoryQuery
	}
	return "-- 输入只读查询\nSELECT 1;\n"
}

func (d *nativeWindow) closeSession(index int) {
	d.closeQuerySession(index, func() bool {
		return d.confirmAction("关闭查询标签", "是否取消正在执行的查询并关闭标签？", "取消查询并关闭")
	})
}

func (d *nativeWindow) closeQuerySession(index int, confirm func() bool) {
	if index >= 0 && index < len(d.app.sessions) {
		if s := d.app.sessions[index]; s != nil && s.editTable != nil &&
			!d.editTableConfirmDiscard(s, "关闭该标签页") {
			return
		}
	}
	d.finishGridCellInput(true)
	if index < 0 || index >= len(d.app.sessions) {
		return
	}
	s := d.app.sessions[index]
	if s.closeAfterRun || d.queryClosePrompt {
		return
	}
	if d.gridInput != nil && d.gridInput.session == s {
		d.finishGridCellInput(true)
	}
	if edit := s.gridEdit; edit != nil {
		if edit.committing {
			d.setToast("正在提交修改，请等待结束")
			return
		}
		if len(edit.changes) > 0 {
			d.showConfirm(1, "关闭查询", "关闭此标签将放弃未保存的脚本及未提交的结果修改。", "关闭", s.id)
			return
		}
	}

	if s.closeAfterRun || d.queryClosePrompt {
		return
	}
	// 关闭标签即安全取消该标签的全量流式导出并清理 .part。
	d.streamExportOnCloseTab(s)
	if d.gridDragBar != nil && d.gridDragSessionID == s.id {
		d.endGridDrag()
	}
	// 关闭标签即结束该会话上发起中的框选手势。
	d.cancelGridSelectionForSession(s.id)
	d.closeContextMenu()
	if runID := s.runID; runID != "" {
		d.queryClosePrompt = true
		confirmed := confirm()
		d.queryClosePrompt = false
		// A native dialog pumps messages. Reacquire the original tab after
		// it closes and never cancel a newer run on the same tab.
		index = slices.Index(d.app.sessions, s)
		if d.closed || !confirmed || index < 0 {
			return
		}
		if s.runID != "" {
			if s.runID == runID {
				s.closeAfterRun = true
				d.cancelRun(s)
			}
			return
		}
	}
	if d.sessionDirty(s) {
		if dirtyCloseHook != nil {
			dirtyCloseHook(d, s)
		} else {
			d.beginDirtyClose(s)
		}
		return
	}
	d.removeQuerySession(index)
}

// abortSessionRun 终止并解绑指定标签的运行任务（关标签/收尾用）。
func (d *nativeWindow) abortSessionRun(s *session) {
	if s == nil {
		return
	}
	if runID := s.runID; runID != "" {
		if d.live != nil && d.live.queries != nil {
			d.live.queries.Cancel(core.RunID(runID))
		} else if svc := d.runService(); svc != nil {
			svc.Cancel(runID)
		}
		s.runID = ""
	}
	s.running = false
	s.closeAfterRun = false
	if d.app != nil && d.app.runningSession == s.id {
		d.app.runningSession = -1
	}
}

// forceRemoveQuerySession 是不弹确认框的强制关闭路径：仅在用户已确认的
// 批量关闭回调（或另一个明确的强制操作）中使用。
func (d *nativeWindow) forceRemoveQuerySession(index int) {
	if d == nil || index < 0 || index >= len(d.app.sessions) {
		return
	}
	s := d.app.sessions[index]
	d.streamExportOnCloseTab(s)
	if d.gridDragBar != nil && d.gridDragSessionID == s.id {
		d.endGridDrag()
	}
	d.cancelGridSelectionForSession(s.id)
	d.closeContextMenu()
	d.abortSessionRun(s)
	if idx := d.sessionIndexByID(s.id); idx >= 0 {
		d.removeQuerySession(idx)
	}
}

// closeQuerySessionsBatch 统一处理「关闭全部 / 关闭其他 / 关闭右侧」。
// targetIDs 是稳定会话 id 的快照，所有后续查找都按 id 重算下标，绝不使用
// 可能被前面的删除操作改变的旧 index。
func (d *nativeWindow) closeQuerySessionsBatch(title string, targetIDs []int) {
	if d == nil || len(targetIDs) == 0 {
		return
	}
	d.finishGridCellInput(true)
	seen := make(map[int]bool, len(targetIDs))
	ids := make([]int, 0, len(targetIDs))
	targets := make([]*session, 0, len(targetIDs))
	for _, id := range targetIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		idx := d.sessionIndexByID(id)
		if idx < 0 {
			continue
		}
		ids = append(ids, id)
		targets = append(targets, d.app.sessions[idx])
	}
	if len(ids) == 0 {
		return
	}
	for _, s := range targets {
		if s.gridEdit != nil && s.gridEdit.committing {
			d.setToast("有标签正在提交修改，请等待结束后再关闭")
			return
		}
	}
	var names []string
	total := 0
	hasDirtyScript, hasGridDraft, hasEditDraft, hasRunning := false, false, false, false
	for _, s := range targets {
		risk := false
		if d.sessionDirty(s) {
			hasDirtyScript = true
			risk = true
		}
		if s.gridEdit != nil && len(s.gridEdit.changes) > 0 {
			hasGridDraft = true
			risk = true
		}
		if s.editTable != nil && editTableDirty(s) > 0 {
			hasEditDraft = true
			risk = true
		}
		if s.runID != "" {
			hasRunning = true
			risk = true
		}
		if risk {
			total++
			if len(names) < 4 {
				names = append(names, s.name)
			}
		}
	}
	closeNow := func() {
		for i := len(ids) - 1; i >= 0; i-- {
			if idx := d.sessionIndexByID(ids[i]); idx >= 0 {
				d.forceRemoveQuerySession(idx)
			}
		}
	}
	if total == 0 {
		closeNow()
		return
	}
	msg := fmt.Sprintf("以下 %d 个标签存在未保存的修改或正在执行的查询：\n%s", total, strings.Join(names, "、"))
	if total > len(names) {
		msg += " 等"
	}
	if hasDirtyScript || hasGridDraft || hasEditDraft {
		msg += "\n确认后将放弃未保存的修改。"
	}
	if hasRunning {
		msg += "\n确认后将取消运行中的查询。"
	}
	d.showConfirmWith(title, msg, "关闭标签", closeNow)
}

func (d *nativeWindow) removeQuerySession(index int) {
	wasActive := d.app.active == index
	if wasActive {
		d.endExplorerScrollDrag(true)
		d.sqlHistory = sqlHistoryState{}
		d.cancelInputComposition()
		d.finishSQLFind()
		d.focusAfterPaint = action{}
		d.connPicker = connPickerState{}
	}
	delete(d.focusMemory, focusView{module: moduleSQL, session: d.app.sessions[index].id})
	removing := d.app.sessions[index]
	// 关闭标签：撤销该标签仍在运行的查询并清空 runID/运行态。
	// 之后任何迟到事件都无法通过 sessionID+runID 归属校验，不会写回或 panic。
	d.abortSessionRun(removing)
	if len(d.app.sessions) == 1 {
		// 关闭最后一个标签：保留左侧树的展开态/选中/健康信息。
		d.emptyExplorer = &session{id: -1, view: defaultView()}
		d.emptyExplorer.explorer = removing.explorer
	}
	d.cancelLiveBrowse(removing)
	d.cancelExplorer(removing)
	d.releasePane(removing.id)
	dropped := sqlDropSize(removing.result)
	releaseResultSetRefs(removing.result)
	removing.result, removing.diagnostic, removing.planText = nil, nil, ""
	d.app.sessions = slices.Delete(d.app.sessions, index, index+1)
	d.memoryDropped(dropped, true)
	if len(d.app.sessions) == 0 && d.sqlPane != nil {
		// 最后一个 SQL 标签：销毁唯一物理 Scintilla 视图及 3 条细滚动条。
		d.destroySQLPane()
		const estimatedSurfaceBytes = uint64(12 << 20)
		d.memoryDropped(estimatedSurfaceBytes, true)
	}
	// 关闭标签（含最后一个进入 0 标签空态）后状态栏立即重算。
	d.refreshConnectionStatusBar()
	next := activeAfterRemove(d.app.active, index, len(d.app.sessions))
	if wasActive && d.app.module == moduleSQL && next >= 0 {
		d.app.active = -1
		d.activateSession(next)
		return
	}
	d.app.active = next
	if wasActive && d.app.module == moduleSQL {
		d.relayout()
	}
	d.invalidate()
}

// ---------- 浏览与绑定 ----------

func (d *nativeWindow) closeInspector() {
	if s, node := d.inspectedTreeNode(); d.app.module == moduleSQL && node != nil {
		d.focusAfterPaint = d.explorerHit(s, "explorer-node", node.id)
		if node.id == explorerRootID(node.asset) {
			d.focusAfterPaint = act("browse", node.asset, 0)
			if d.hasSQLExplorer() || s == d.emptyExplorer {
				d.focusAfterPaint = d.explorerHit(s, "explorer-select-conn", node.asset)
			}
		}
		d.keyboardFocus = true
	} else if s := d.app.currentSession(); d.app.module == moduleSQL && !d.inspectorSelection.result && s != nil && s.object != "" && s.objectAsset != "" {
		d.focusAfterPaint = act2("object", s.objectAsset, s.object)
		if key := s.explorer.inspected; key != "" {
			d.focusAfterPaint = d.explorerHit(s, "explorer-node", key)
		}
		d.keyboardFocus = true
	}
	d.app.inspector = false
	d.relayout()
	d.invalidate()
}

func (d *nativeWindow) browseAsset(id string) {
	// 只改变浏览上下文，不改变执行目标。
	s := d.app.currentSession()
	if s == nil {
		return
	}
	if d.hasSQLExplorer() {
		d.explorerAsset(s, id)
		return
	}
	if conn := d.app.assetFor(id); d.app.inspector && conn != nil {
		root := explorerRootID(id)
		e := s.explorerState()
		if e.nodes[root] == nil {
			e.nodes[root] = &explorerNode{id: root, asset: id, label: conn.name}
		}
		d.noteExplorerNodeSelected(s, e.nodes[root])
	}
	d.cancelLiveBrowse(s)
	if s.browse == id {
		s.browse = ""
	} else {
		s.browse = id
	}
	s.object = ""
	s.objectAsset = ""
	if d.live != nil && s.browse != "" {
		d.loadLiveCatalog(s, browse.BrowseRequest{Kind: browse.KindDatabases})
	}
	d.invalidate()
}

func (d *nativeWindow) cycleConnection() {
	s := d.app.currentSession()
	if s == nil || s.status == statusRunning || s.status == statusConnecting || s.status == statusCanceling {
		return
	}
	var sqlAssets []*asset
	for i := range d.app.assets {
		if d.app.assets[i].kind == moduleSQL {
			sqlAssets = append(sqlAssets, &d.app.assets[i])
		}
	}
	if len(sqlAssets) == 0 {
		return
	}
	cur := -1
	for i, a := range sqlAssets {
		if a.id == s.assetID {
			cur = i
		}
	}
	next := sqlAssets[(cur+1)%len(sqlAssets)]
	s.assetID = next.id
	s.queryDatabase = ""
	d.memoryDropped(sqlDropSize(s.result), false)
	releaseResultSetRefs(s.result)
	s.result = nil
	s.status = statusIdle
	s.view = defaultView()
	d.setToast("执行目标已切换到 " + next.name)
	d.syncResultPaneLayout(s)
	d.refreshConnectionStatusBar()
	d.invalidate()
}

// onMouseHWheel 处理横向滚轮（触控板双指横滑）。
func (d *nativeWindow) onMouseHWheel(wParam uintptr) {
	if d.app.module == moduleTrace && d.app.tracer.enabled {
		d.scrollTracer(d.windowHover.x, d.windowHover.y, -int(int16(wParam>>16)), true)
		return
	}
	delta := int32(int16(uint16(wParam >> 16)))
	if delta == 0 {
		return
	}
	s := d.visibleExplorerSession()
	if s == nil {
		return
	}
	e := &s.explorer
	if d.windowHover.active && inside(d.layout.results, d.windowHover.x, d.windowHover.y) {
		if sess := d.app.currentSession(); sess != nil && sess.result != nil {
			sess.view.gridScrollX = max(0, min(sess.view.gridScrollLimit, sess.view.gridScrollX+delta*d.px(60)/120))
			invalidateRegion(d.hwnd, &d.layout.results)
		}
		return
	}
	e.scrollX = max(0, min(e.maxScrollX, e.scrollX+delta*d.px(60)/120))
	invalidateRegion(d.hwnd, &d.layout.sidebar)
}

// openDependencyTarget 点击依赖项：优先对象详情，其次按名称查找节点打开定义。
func (d *nativeWindow) openDependencyTarget(name string, keyword ...string) {
	s := d.app.currentSession()
	if s == nil || name == "" {
		return
	}
	d.pendingFind, d.pendingFindNode = "", ""
	find := ""
	if len(keyword) > 0 {
		find = strings.TrimSpace(keyword[0])
	}
	base := name
	if idx := strings.LastIndex(base, "."); idx >= 0 {
		base = base[idx+1:]
	}
	for _, node := range s.explorer.nodes {
		if node.entry.Name != base {
			continue
		}
		if node.entry.Kind == browse.ExplorerTable || node.entry.Kind == browse.ExplorerView {
			d.explorerSelectedNode = tabContext{ConnID: node.asset, Database: node.entry.Database, Schema: node.entry.Schema}
			d.relayout()
			d.explorerCommand(s, node, "details")
			return
		}
		if node.entry.Kind != "" {
			if find != "" {
				d.pendingFind, d.pendingFindNode = find, node.id
			}
			d.explorerCommand(s, node, "source")
			return
		}
	}
	d.setToast("对象不在当前已加载的树中：" + name)
}

// revealPendingFind 在刚打开的源码草稿中选中搜索关键字，完成“命中行”定位。
func (d *nativeWindow) revealPendingFind(nodeID string) {
	if d.pendingFind == "" || d.pendingFindNode != nodeID {
		return
	}
	query := d.pendingFind
	d.pendingFind, d.pendingFindNode = "", ""
	pane := d.panes[d.sessionID()]
	if pane == nil {
		return
	}
	for _, match := range findMatches(pane.GetText(), query) {
		pane.SetSelection(match[0], match[1])
		return
	}
}
