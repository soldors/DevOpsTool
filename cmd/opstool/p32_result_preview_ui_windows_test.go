package main

import (
	"encoding/json"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
	"opstool/internal/core"
)

func p32MenuItemIndex(d *nativeWindow, kind string) int {
	for i, it := range d.explorerMenu.items {
		if it.kind == kind {
			return i
		}
	}
	return -1
}

// p32ModalEditsSorted 返回模态窗口上的原生 EDIT 子 HWND（按屏幕 Top/Left 排序）。
func p32ModalEditsSorted(t *testing.T, d *nativeWindow) []uintptr {
	t.Helper()
	h := snapshotOwnedModal(t, d)
	findProc := user32.NewProc("FindWindowExW")
	getRect := user32.NewProc("GetWindowRect")
	cls, _ := windows.UTF16PtrFromString("EDIT")
	type item struct {
		hwnd      uintptr
		top, left int32
	}
	var list []item
	prev := uintptr(0)
	for len(list) < 16 {
		hwnd, _, _ := findProc.Call(h, prev, uintptr(unsafe.Pointer(cls)), 0)
		if hwnd == 0 {
			break
		}
		var rc wapi.RECT
		getRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		list = append(list, item{hwnd, rc.Top, rc.Left})
		prev = hwnd
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].top != list[j].top {
			return list[i].top < list[j].top
		}
		return list[i].left < list[j].left
	})
	out := make([]uintptr, len(list))
	for i, v := range list {
		out[i] = v.hwnd
	}
	return out
}

func p32AssertViewUnchanged(t *testing.T, got, want viewState) {
	t.Helper()
	if got.resultTab != want.resultTab || got.filter != want.filter || got.sortKey != want.sortKey ||
		got.sortAsc != want.sortAsc || got.page != want.page || got.selected != want.selected ||
		got.gridPageSize != want.gridPageSize || got.gridScrollX != want.gridScrollX || got.gridScrollY != want.gridScrollY ||
		got.selMode != want.selMode || got.selRow != want.selRow || got.selCol != want.selCol ||
		got.selAnchorRow != want.selAnchorRow || got.selAnchorCol != want.selAnchorCol ||
		got.selSnapshot != want.selSnapshot || got.resultPaneCollapsed != want.resultPaneCollapsed {
		t.Fatalf("original result view state changed:\ngot  %+v\nwant %+v", got, want)
	}
}

func p32ClickClientPoint(d *nativeWindow, pt gfx.Point) {
	hwnd := snapshotOwnedModalHWND(d)
	if hwnd == 0 {
		return
	}
	lp := packPoint16(wapi.POINT{X: pt.X, Y: pt.Y})
	wapi.SendMessageW(hwnd, 0x0201, 1, lp)
	wapi.SendMessageW(hwnd, 0x0202, 0, lp)
}

func snapshotOwnedModalHWND(d *nativeWindow) uintptr {
	h, _, _ := user32.NewProc("GetWindow").Call(d.hwnd, 6) // GW_ENABLEDPOPUP
	return h
}

func TestP32ResultContextMenuOffersPreviewEntry(t *testing.T) {
	d := detailModalWindow(t)
	defer d.closeModal()
	defer d.closeContextMenu()
	res := &resultSnapshot{
		status: statusDone,
		columns: []column{
			{key: "c0", label: "A", typ: colText},
			{key: "c1", label: "B", typ: colText},
		},
		rows: []cellRow{{"c0": "1", "c1": "2"}},
	}
	s := d.app.currentSession()
	s.result = res
	s.status = statusDone
	s.view.resultTab = resultTabResults
	d.hits.reset()
	d.hits.addFocus(box(20, 20, 80, 24), act("cell", "c0", 0), "cell")
	d.showResultContextMenu(40, 30)
	if !d.explorerMenu.open {
		t.Fatal("result context menu did not open")
	}
	idx := p32MenuItemIndex(d, "rs-grid-preview")
	if idx <= 0 {
		t.Fatal("result context menu missing rs-grid-preview entry")
	}
	if d.explorerMenu.items[idx].label != "只读表格预览…" {
		t.Fatalf("unexpected label %q", d.explorerMenu.items[idx].label)
	}
	if d.explorerMenu.items[idx].disabled {
		t.Fatal("preview menu item should be enabled on valid result page")
	}
	if d.explorerMenu.items[idx-1].kind != "rs-row-detail" || d.explorerMenu.items[idx-1].label != "查看本行详情" {
		t.Fatalf("preview entry not adjacent to 查看本行详情: prev=%+v", d.explorerMenu.items[idx-1])
	}
}

func TestP32MenuOpenEscCloseReopenAndStagedTruncationProtection(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.closeModal()
	defer d.closeContextMenu()
	prevClip := clipboardWriter
	defer func() { clipboardWriter = prevClip }()
	clip := "keep-clip"
	clipboardWriter = func(_ uintptr, text string) bool { clip = text; return true }

	res := p32MappedRichSnapshot()
	res.truncated = true
	s := d.app.currentSession()
	s.result = res
	s.status = statusDone
	s.view.resultTab = resultTabResults
	s.view.filter = "甲"
	s.view.sortKey = "c1"
	s.view.sortAsc = true
	s.view.page = 3
	s.view.gridScrollX = 14
	s.view.gridScrollY = 56
	s.view.selMode = selRange
	s.view.selRow, s.view.selAnchorRow = 1, 2
	s.view.selCol, s.view.selAnchorCol = 1, 2
	s.view.selected = 1
	s.view.selSnapshot = res
	s.gridEdit = &gridEditState{result: res, changes: map[gridEditCell]gridEditValue{
		{row: 0, column: 0}: {text: "STAGED_EDIT_VALUE", null: false},
	}}
	stagedWant := s.gridEdit.changes[gridEditCell{row: 0, column: 0}]

	order := buildVisibleRowOrder(res, s.view, strings.ToLower(strings.TrimSpace(s.view.filter)))
	if len(order) < 2 || len(order) >= res.rowCount() {
		t.Fatalf("main filter fixture order too small: %v", order)
	}
	beforeView := s.view
	beforeDK, beforeRev := res.dataKey(), res.revision

	// 1) 真实结果右键菜单入口打开，再按 Esc 关闭回主窗。
	d.showResultContextMenuPreserveSelection(100, 100, true)
	mIdx := p32MenuItemIndex(d, "rs-grid-preview")
	if mIdx < 0 || d.explorerMenu.items[mIdx].disabled {
		t.Fatal("preview menu item missing or disabled via real menu")
	}
	d.explorerMenuChoose(mIdx)
	if !d.modal.open || d.modal.kind != modalSQLGridPreview || d.modal.title != "只读表格预览" {
		t.Fatalf("menu choose did not open modalSQLGridPreview: open=%v kind=%v", d.modal.open, d.modal.kind)
	}
	if snapshotOwnedModal(t, d) == 0 || isWindowEnabledTest(d.hwnd) {
		t.Fatal("modal owner enable state wrong")
	}
	edits := p32ModalEditsSorted(t, d)
	if len(edits) != 2 {
		t.Fatalf("expected 2 filter native EDITs and no table editor child, got %d", len(edits))
	}
	mh := snapshotOwnedModalHWND(d)
	wapi.SendMessageW(mh, wapi.WM_KEYDOWN, 27, 0) // Esc
	if d.modal.open || d.modal.winuiWin != nil {
		t.Fatal("Esc did not close preview modal")
	}
	for _, e := range edits {
		if wapi.IsWindow(e) {
			t.Fatal("filter EDIT leaked after Esc close")
		}
	}
	p32AssertViewUnchanged(t, s.view, beforeView)

	// 2) 直接拿到视图句柄验证初始跨页匹配、暂存/截断提示、只读与布局恢复/重置。
	st, err := d.openSQLGridPreview(s, res, resultTabResults)
	if err != nil || st == nil {
		t.Fatalf("openSQLGridPreview direct failed: %v", err)
	}
	if st.view.Len() != len(order) {
		t.Fatalf("initial preview row count %d want main filter matches %d (cross page)", st.view.Len(), len(order))
	}
	for i := 0; i < st.view.Len(); i++ {
		if st.view.RowKey(i) != p32RowKeyOf(order[i]) {
			t.Fatalf("initial preview sort mismatch at %d: got key %d want source %d", i, st.view.RowKey(i), order[i])
		}
	}
	if st.table.Editor != nil || st.table.CellSelection == nil {
		t.Fatal("preview must have no CellEditor and must enable CellSelection")
	}
	if !strings.Contains(st.summaryText(), "原结果已截断") || !strings.Contains(st.summaryText(), "继承原网格筛选") {
		t.Fatalf("summary missing truncation/main filter hint: %q", st.summaryText())
	}
	if nl, _ := st.noticeLine(); !strings.Contains(nl, "不含 1 项") {
		t.Fatalf("notice missing staged edits hint: %q", nl)
	}
	baseVal := st.baseSrc.CellText(0, p32ColKeyOf(0))
	wantBaseVal, _ := cellOriginal(res, 0, "c0")
	if baseVal != wantBaseVal || baseVal == "STAGED_EDIT_VALUE" {
		t.Fatalf("preview leaked staged edit into loaded snapshot view: %q want %q", baseVal, wantBaseVal)
	}

	// 改动预览布局与筛选（含敏感筛选词），验证原网格状态、暂存编辑、revision/dataKey 均不变。
	if !st.sortByColumnKey(p32ColKeyOf(0)) {
		t.Fatal("preview sort failed")
	}
	movedKey := st.cols[1].Key
	if !widget.MoveColumn(st.cols, movedKey, 0) {
		t.Fatal("preview MoveColumn failed")
	}
	for i := range st.cols {
		if st.cols[i].Key == movedKey {
			st.cols[i].Width = 211
		}
	}
	st.slots[0].colKey = p32ColKeyOf(0)
	st.slots[0].mode = widget.FilterContains
	st.slots[0].edit.Value = "机密筛选词XYZ"
	if err := st.applyFilters(); err != nil {
		t.Fatal(err)
	}
	_ = snapshotOwnedModal(t, d) // 重绘刷新 rects
	clickOwnedModal(t, d, st.rects.closeR)
	if d.modal.open || !st.released || st.snapshot != nil || st.cols != nil || st.provider != nil || st.d != nil {
		t.Fatalf("close button release failed: released=%v", st.released)
	}
	p32AssertViewUnchanged(t, s.view, beforeView)
	if len(s.gridEdit.changes) != 1 || s.gridEdit.changes[gridEditCell{row: 0, column: 0}] != stagedWant {
		t.Fatal("staged grid edit map changed by preview")
	}
	if res.revision != beforeRev || res.dataKey() != beforeDK {
		t.Fatal("preview modified result revision or dataKey")
	}

	// 同一结果重开：列顺序/逻辑列宽恢复，筛选词不恢复、原网格筛选仍生效。
	st2, err := d.openSQLGridPreview(s, res, resultTabResults)
	if err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	if st2.cols[0].Key != movedKey {
		t.Fatalf("saved column order not restored: first key=%d want %d", st2.cols[0].Key, movedKey)
	}
	foundW := int32(0)
	for _, c := range st2.cols {
		if c.Key == movedKey {
			foundW = c.Width
		}
	}
	if foundW != 211 {
		t.Fatalf("saved logical width not restored: got %d want 211", foundW)
	}
	if st2.slots[0].edit.Value != "" || !st2.filters.Empty() || st2.view.Len() != len(order) {
		t.Fatal("reopen leaked preview filter keyword or lost initial main filter")
	}
	if jb, err := json.Marshal(res.previewLayout.layout); err != nil || strings.Contains(string(jb), "机密筛选词XYZ") {
		t.Fatalf("saved layout leaked filter keyword: %s err=%v", string(jb), err)
	}

	// 重置布局后重开仍是默认列布局。
	st2.resetLayout()
	for i, c := range st2.cols {
		if c.Key != p32ColKeyOf(i) || c.Width != st2.baseCols[i].Width {
			t.Fatalf("resetLayout did not restore defaults at %d: %+v", i, c)
		}
	}
	clickOwnedModal(t, d, st2.rects.closeR)
	st3, err := d.openSQLGridPreview(s, res, resultTabResults)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range st3.cols {
		if c.Key != p32ColKeyOf(i) || c.Width != st3.baseCols[i].Width {
			t.Fatalf("reopen after resetLayout not default at %d: %+v", i, c)
		}
	}
	d.closeModal()
	if !st3.released {
		t.Fatal("third instance not released")
	}
	if clip != "keep-clip" {
		t.Fatalf("non-copy preview operations unexpectedly wrote clipboard: %q", clip)
	}
	// 清理暂存编辑引用，保持其他用例独立。
	s.gridEdit = nil
}

func TestP32MultiResultOldMenuAndTargetReplacementProtection(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.closeModal()
	defer d.closeContextMenu()
	prevClip := clipboardWriter
	defer func() { clipboardWriter = prevClip }()

	mkSet := func(prefix string) *resultSnapshot {
		rows := make([]cellRow, 8)
		for i := range rows {
			rows[i] = cellRow{"a": prefix + "-r" + string(rune('0'+i)), "b": "10"}
		}
		return &resultSnapshot{
			status:  statusDone,
			columns: []column{{key: "a", label: "列A"}, {key: "b", label: "列B"}},
			rows:    rows,
		}
	}
	set0, set1 := mkSet("第一集"), mkSet("第二集")
	root := &resultSnapshot{status: statusDone, sets: []*resultSnapshot{set0, set1}, activeSet: 0}
	s := d.app.currentSession()
	s.result = root
	s.status = statusDone
	s.view.resultTab = resultTabResults

	st, err := d.openSQLGridPreview(s, root.active(), resultTabResults)
	if err != nil {
		t.Fatalf("open on set0 failed: %v", err)
	}
	_ = snapshotOwnedModal(t, d)
	// 先在 set0 上形成非空矩形选区。
	cr0, _ := st.table.CellRect(st.view.RowKey(0), p32ColKeyOf(0))
	cr1, _ := st.table.CellRect(st.view.RowKey(1), p32ColKeyOf(1))
	st.table.SelectCellAt(&st.view, st.view.Len(), gfx.Point{X: (cr0.Left + cr0.Right) / 2, Y: (cr0.Top + cr0.Bottom) / 2}, false)
	st.table.SelectCellAt(&st.view, st.view.Len(), gfx.Point{X: (cr1.Left + cr1.Right) / 2, Y: (cr1.Top + cr1.Bottom) / 2}, true)
	if !st.cells.Active() {
		t.Fatal("pre-switch selection setup failed")
	}

	clipCalls, clipText := 0, "sentinel-clip"
	clipboardWriter = func(_ uintptr, text string) bool { clipCalls++; clipText = text; return true }

	// 切换到第 2 个结果集：旧选区/旧命令全部失效且绝不复制新结果行。
	s.result.activeSet = 1
	if st.ensureUsable() || !st.stale {
		t.Fatal("active result set switch not detected as stale")
	}
	if st.applyFilters() == nil || st.sortByColumnKey(p32ColKeyOf(0)) || st.copySelection(nil) {
		t.Fatal("stale preview still allowed filter/sort/copy")
	}
	reads, readCell := 0, st.provider.readCell
	st.provider.readCell = func(row, col int) (string, bool) { reads++; return readCell(row, col) }
	d.modal.winuiWin.Invalidate()
	_ = snapshotOwnedModal(t, d)
	if reads != 0 || st.DragPress(d.modal.winuiWin, 0, p32CmdVBar, gfx.Point{}, true) {
		t.Error("stale preview still renders data or accepts scrollbar drags")
	}
	st.Activate(d.modal.winuiWin, 1, p32CmdCopySelection)
	_ = st.Key(d.modal.winuiWin, host.KeyEvent{Key: 'C', Ctrl: true})
	if clipCalls != 0 || clipText != "sentinel-clip" {
		t.Fatalf("stale preview copied to clipboard: calls=%d clip=%q", clipCalls, clipText)
	}
	wapi.SendMessageW(snapshotOwnedModalHWND(d), wapi.WM_KEYDOWN, 27, 0)
	if d.modal.open || !st.released {
		t.Fatal("Esc did not safely close stale preview")
	}

	// 旧菜单在结果替换后触发：现有会话/结果/resultTab 守卫拒绝打开预览。
	s.result = set0
	s.view.resultTab = resultTabResults
	s.view.selMode, s.view.selRow, s.view.selCol, s.view.selected = selCell, 0, 0, 0
	s.view.selSnapshot = set0
	for _, change := range []string{"revision", "cell", "rows"} {
		d.showResultContextMenuPreserveSelection(100, 100, true)
		idx := p32MenuItemIndex(d, "rs-grid-preview")
		if idx < 0 {
			t.Fatal("missing preview action")
		}
		switch change {
		case "revision":
			set0.revision++
		case "cell":
			set0.rows[0]["a"] += " changed"
		case "rows":
			set0.rows = append([]cellRow(nil), set0.rows...)
		}
		d.explorerMenuChoose(idx)
		if d.modal.open {
			t.Errorf("old menu accepted changed snapshot (%s)", change)
			d.closeModal()
		}
	}
	d.showResultContextMenuPreserveSelection(100, 100, true)
	mIdx := p32MenuItemIndex(d, "rs-grid-preview")
	if mIdx < 0 {
		t.Fatal("menu item missing in old-menu test")
	}
	s.result = mkSet("全新结果")
	d.reconcileResultSelection(s)
	if s.view.selMode != selNone || s.view.selSnapshot != nil {
		t.Fatal("old main selection was not invalidated on result replacement")
	}
	d.explorerMenuChoose(mIdx)
	if d.modal.open {
		t.Fatal("old context menu opened preview for replaced result")
	}
	if clipCalls != 0 {
		t.Fatal("old menu copied after result replacement")
	}

	// 非结果页与无可读列入口禁用；空表（0 行、有可读列）允许打开并显示空状态。
	s.result = set0
	s.view.resultTab = resultTabMessages
	d.showResultContextMenuPreserveSelection(100, 100, true)
	mIdx = p32MenuItemIndex(d, "rs-grid-preview")
	if mIdx < 0 || !d.explorerMenu.items[mIdx].disabled {
		t.Fatal("preview menu item must be disabled on non-result tab")
	}
	d.explorerMenuDispatch(mIdx)
	if d.modal.open {
		t.Fatal("disabled menu item opened modal")
	}
	d.closeContextMenu()
	if _, err := d.openSQLGridPreview(s, set0, resultTabMessages); err == nil {
		t.Fatal("openSQLGridPreview allowed non-result tab")
	}
	s.view.resultTab = resultTabResults
	noCols := &resultSnapshot{status: statusDone}
	s.result = noCols
	if _, err := d.openSQLGridPreview(s, noCols, resultTabResults); err == nil {
		t.Fatal("openSQLGridPreview allowed zero-column result")
	}

	emptyRes := &resultSnapshot{
		status:  statusDone,
		columns: []column{{key: "a", label: "空列A"}, {key: "b", label: "空列B"}},
	}
	s.result = emptyRes
	est, err := d.openSQLGridPreview(s, emptyRes, resultTabResults)
	if err != nil {
		t.Fatalf("empty table preview should open: %v", err)
	}
	if est.view.Len() != 0 || est.summaryText() == "" {
		t.Fatalf("empty preview view len=%d summary=%q", est.view.Len(), est.summaryText())
	}
	if snapshotOwnedModal(t, d) == 0 {
		t.Fatal("empty preview did not draw")
	}
	beforeCalls := clipCalls
	if est.copySelection(nil) || clipCalls != beforeCalls {
		t.Fatal("empty preview without selection should not write clipboard")
	}
	d.closeModal()
	if !est.released {
		t.Fatal("empty preview release failed")
	}
}

func p32MouseDragReal(d *nativeWindow, from, to gfx.Point, steps int) {
	hwnd := snapshotOwnedModalHWND(d)
	wapi.SendMessageW(hwnd, 0x0201, 1, packPoint16(wapi.POINT{X: from.X, Y: from.Y}))
	for i := 1; i <= steps; i++ {
		x := from.X + (to.X-from.X)*int32(i)/int32(steps)
		y := from.Y + (to.Y-from.Y)*int32(i)/int32(steps)
		wapi.SendMessageW(hwnd, 0x0200, 1, packPoint16(wapi.POINT{X: x, Y: y}))
	}
	wapi.SendMessageW(hwnd, 0x0202, 0, packPoint16(wapi.POINT{X: to.X, Y: to.Y}))
}

func p32CellCenterForViewRow(t *testing.T, st *p32PreviewView, viewRow int, colKey uint64) gfx.Point {
	t.Helper()
	cr, ok := st.table.CellRect(st.view.RowKey(viewRow), colKey)
	if !ok {
		t.Fatalf("CellRect missing for viewRow=%d colKey=%d offset=%d visible=%d", viewRow, colKey, st.table.Offset, st.table.Visible)
	}
	return gfx.Point{X: (cr.Left + cr.Right) / 2, Y: (cr.Top + cr.Bottom) / 2}
}

func p32WideResultSnapshot(nCols, nRows int) *resultSnapshot {
	cols := make([]column, nCols)
	rows := make([]cellRow, nRows)
	nulls := make([]map[string]bool, nRows)
	for c := 0; c < nCols; c++ {
		cols[c] = column{key: "col" + string(rune('a'+c%26)) + string(rune('0'+c/26)), label: "字段" + string(rune('A'+c%26)), typ: colText}
		if c == 1 {
			cols[c].typ = colNumber
		}
	}
	for r := 0; r < nRows; r++ {
		rows[r] = cellRow{}
		nulls[r] = map[string]bool{}
		for c := 0; c < nCols; c++ {
			if c == 1 {
				rows[r][cols[c].key] = fmt.Sprintf("%d", (r*7)%37)
			} else {
				rows[r][cols[c].key] = fmt.Sprintf("行%d-列%d", r, c)
			}
		}
	}
	return &resultSnapshot{status: statusDone, columns: cols, rows: rows, nulls: nulls}
}

func TestP32RealWindowHitDragKeyboardHeaderScrollAndReorder(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.closeModal()
	defer d.closeContextMenu()
	prevClip := clipboardWriter
	defer func() { clipboardWriter = prevClip }()
	clip := ""
	clipboardWriter = func(_ uintptr, text string) bool { clip = text; return true }

	res := p32WideResultSnapshot(10, 40)
	s := d.app.currentSession()
	s.result = res
	s.status = statusDone
	s.view.resultTab = resultTabResults
	s.view.page = 2
	s.view.gridScrollY = 36
	beforeView := s.view

	st, err := d.openSQLGridPreview(s, res, resultTabResults)
	if err != nil {
		t.Fatalf("open preview failed: %v", err)
	}
	w := d.modal.winuiWin
	updateModal := func() {
		hwnd := snapshotOwnedModalHWND(d)
		w.Invalidate()
		wapi.UpdateWindow(hwnd)
	}
	// 拉宽列使横向滚动条真实溢出（MaxScrollX > 0）。
	for i := range st.cols {
		st.cols[i].Width = 200
	}
	updateModal()
	_ = snapshotOwnedModal(t, d)
	if st.table.MaxScrollX <= 0 || st.table.Visible <= 4 {
		t.Fatalf("horizontal overflow / visible rows setup failed: maxX=%d vis=%d", st.table.MaxScrollX, st.table.Visible)
	}

	// 1) 真实鼠标拖选矩形 (0,0) -> (3,2)。
	k0, k2 := st.cols[0].Key, st.cols[2].Key
	pStart := p32CellCenterForViewRow(t, st, 0, k0)
	pEnd := p32CellCenterForViewRow(t, st, 3, k2)
	p32MouseDragReal(d, pStart, pEnd, 5)
	sr, sc := st.cells.Size(st.cols)
	aR, aC := st.cells.Anchor()
	eR, eC := st.cells.Endpoint()
	if sr != 4 || sc != 3 || aR != st.view.RowKey(0) || aC != k0 || eR != st.view.RowKey(3) || eC != k2 {
		t.Fatalf("real drag selection mismatch: size=(%d,%d) anchor=(%d,%d) endpoint=(%d,%d)", sr, sc, aR, aC, eR, eC)
	}

	// 真实 Shift 点击以已有锚点继续扩展，修饰键来自 WM_LBUTTONDOWN。
	lp := packPoint16(wapi.POINT{X: pEnd.X, Y: pEnd.Y})
	wapi.SendMessageW(snapshotOwnedModalHWND(d), 0x0201, 1|4, lp)
	wapi.SendMessageW(snapshotOwnedModalHWND(d), 0x0202, 4, lp)
	if ar, ac := st.cells.Anchor(); ar != aR || ac != aC {
		t.Errorf("Shift click changed anchor to %d,%d", ar, ac)
		p32MouseDragReal(d, pStart, pEnd, 5)
	}

	// 2) Shift 延伸键盘路径与方向键/翻页/Home/End/Ctrl+A。
	if !st.Key(w, host.KeyEvent{Key: 40, Shift: true}) || !st.Key(w, host.KeyEvent{Key: 39, Shift: true}) {
		t.Fatal("Shift arrow extension failed")
	}
	if rAfter, cAfter := st.cells.Size(st.cols); rAfter != 5 || cAfter != 4 {
		t.Fatalf("Shift extend expected (5,4) got (%d,%d)", rAfter, cAfter)
	}
	// 真实 WM_KEYDOWN 方向键（非 Ctrl/Shift 组合由窗口分发到 KeyView）。
	mh := snapshotOwnedModalHWND(d)
	wapi.SendMessageW(mh, wapi.WM_KEYDOWN, 40, 0) // VK_DOWN
	if !st.table.Key(&st.view, st.view.Len(), st.cols, host.KeyEvent{Key: 33, Ctrl: false}) {
		t.Fatal("PageUp key handling failed")
	}
	if !st.Key(w, host.KeyEvent{Key: 36, Ctrl: true}) || !st.Key(w, host.KeyEvent{Key: 35, Ctrl: true}) {
		t.Fatal("Ctrl+Home / Ctrl+End failed")
	}
	if !st.Key(w, host.KeyEvent{Key: 'A', Ctrl: true}) {
		t.Fatal("Ctrl+A failed")
	}
	if ar, ac := st.cells.Size(st.cols); ar != st.view.Len() || ac != 10 {
		t.Fatalf("Ctrl+A size=(%d,%d) want (%d,10)", ar, ac, st.view.Len())
	}

	// 3) Ctrl+C 复制当前选区（全选 40×10=400 格），解析 TSV 验证行列数。
	if !st.Key(w, host.KeyEvent{Key: 'C', Ctrl: true}) || clip == "" {
		t.Fatal("Ctrl+C on selection did not write clipboard")
	}
	parsed, perr := widget.ParseTableTSV(clip, widget.TableTextLimits{MaxBytes: p32CopyMaxBytes, MaxRows: 4096, MaxCells: 4096})
	if perr != nil || len(parsed) != 40 || len(parsed[0]) != 10 {
		t.Fatalf("Ctrl+C TSV shape wrong: err=%v rows=%d", perr, len(parsed))
	}

	// 恢复 4×3 选区并回到顶部/左侧视口后验证表头点击排序与数据选区互斥。
	st.table.Offset = 0
	st.table.ScrollX = 0
	updateModal()
	pStart = p32CellCenterForViewRow(t, st, 0, k0)
	pEnd = p32CellCenterForViewRow(t, st, 3, k2)
	p32MouseDragReal(d, pStart, pEnd, 4)
	if sr, sc := st.cells.Size(st.cols); sr != 4 || sc != 3 {
		t.Fatalf("selection restore failed: (%d,%d)", sr, sc)
	}
	selAnchorBefore, _ := st.cells.Anchor()
	selEndBefore, _ := st.cells.Endpoint()

	// 表头排序：列 2 表头中心（避开右缘调宽手柄）。
	crC1, okC1 := st.table.CellRect(st.view.RowKey(0), k2)
	if !okC1 {
		t.Fatal("header anchor cell rect missing")
	}
	dpi := w.DPI()
	headerH := int32(32) * dpi / 96
	headerY := st.rects.tableBox.Top + headerH/2
	col2Left := crC1.Left
	// 列宽可能大于 crC1 视口内宽度，使用列中点偏左位置确保在表头命中区。
	headX := col2Left + (crC1.Right-col2Left)/3
	if headX >= crC1.Right-(8*dpi)/96 {
		headX = crC1.Left + (crC1.Right-crC1.Left)/2
	}
	p32ClickClientPoint(d, gfx.Point{X: headX, Y: headerY})
	updateModal()
	if !st.sortActive || st.sortColKey != k2 {
		t.Fatalf("header click did not sort target column: sortActive=%v sortColKey=%d want %d", st.sortActive, st.sortColKey, k2)
	}
	aAfterH, _ := st.cells.Anchor()
	eAfterH, _ := st.cells.Endpoint()
	if aAfterH != selAnchorBefore || eAfterH != selEndBefore {
		t.Fatalf("header sort changed cell selection keys: a=%d->%d e=%d->%d point=(%d,%d) sort=(%v,%d)",
			selAnchorBefore, aAfterH, selEndBefore, eAfterH, headX, headerY, st.sortActive, st.sortColKey)
	}

	// 表头调宽手柄拖动优先于数据拖选。
	beforeW := int32(0)
	for _, c := range st.cols {
		if c.Key == k2 {
			beforeW = c.Width
		}
	}
	sizeRBeforeW, sizeCBeforeW := st.cells.Size(st.cols)
	crForW, okW := st.table.CellRect(st.view.RowKey(0), k2)
	if !okW {
		t.Fatal("resize column not visible")
	}
	gripX := crForW.Right - max(int32(2), (2*dpi)/96)
	gripPt := gfx.Point{X: gripX, Y: headerY}
	gripTo := gfx.Point{X: gripX + (40*dpi)/96, Y: headerY}
	p32MouseDragReal(d, gripPt, gripTo, 5)
	afterW := int32(0)
	for _, c := range st.cols {
		if c.Key == k2 {
			afterW = c.Width
		}
	}
	if afterW <= beforeW+20 || afterW >= beforeW+60 {
		t.Fatalf("grip resize did not change logical width by ~40: %d -> %d", beforeW, afterW)
	}
	if rG, cG := st.cells.Size(st.cols); rG != sizeRBeforeW || cG != sizeCBeforeW {
		t.Fatalf("grip resize altered cell selection: (%d,%d) before (%d,%d)", rG, cG, sizeRBeforeW, sizeCBeforeW)
	}

	// 列重排模式开关 + 表头拖动重排（同结果重开恢复由生命周期用例覆盖）。
	clickOwnedModal(t, d, st.rects.reorderR)
	if !st.reorderMode {
		t.Fatal("reorder toggle button did not enable reorderMode")
	}
	st.table.Offset = 0
	st.table.ScrollX = 0
	updateModal()
	orderBefore := make([]uint64, len(st.cols))
	for i, c := range st.cols {
		orderBefore[i] = c.Key
	}
	kA, kB := st.cols[0].Key, st.cols[1].Key
	ca, _ := st.table.CellRect(st.view.RowKey(0), kA)
	cb, _ := st.table.CellRect(st.view.RowKey(0), kB)
	dragFrom := gfx.Point{X: (ca.Left + ca.Right) / 2, Y: headerY}
	dragTo := gfx.Point{X: (cb.Left+cb.Right)/2 + (cb.Right-cb.Left)/4, Y: headerY}
	p32MouseDragReal(d, dragFrom, dragTo, 4)
	orderChanged := false
	for i, c := range st.cols {
		if c.Key != orderBefore[i] {
			orderChanged = true
		}
	}
	if !orderChanged {
		t.Fatalf("header drag in reorder mode did not reorder columns: before=%v after=%v", orderBefore, st.cols)
	}
	clickOwnedModal(t, d, st.rects.reorderR)
	if st.reorderMode {
		t.Fatal("reorder toggle second click did not disable mode")
	}

	// 滚轮与滚动条优先于数据拖选（选区键保持不变）。
	selA, _ := st.cells.Anchor()
	wpInside := wapi.POINT{X: st.rects.tableBox.Left + 40, Y: st.rects.tableBox.Top + 60}
	wapi.ClientToScreen(mh, &wpInside)
	offBefore := st.table.Offset
	wapi.SendMessageW(mh, 0x020A, uintptr(65536-120)<<16, packPoint16(wpInside)) // 向下滚 120
	updateModal()
	if st.table.Offset <= offBefore {
		t.Fatalf("WM_MOUSEWHEEL did not scroll table: %d -> %d", offBefore, st.table.Offset)
	}
	if aNow, _ := st.cells.Anchor(); aNow != selA {
		t.Fatal("wheel changed cell selection anchor key")
	}
	// 垂直滚动条轨道点击/拖动
	vt := st.rects.vbarTrack
	if vt.Bottom > vt.Top {
		p32MouseDragReal(d, gfx.Point{X: (vt.Left + vt.Right) / 2, Y: vt.Top + (vt.Bottom-vt.Top)/2}, gfx.Point{X: (vt.Left + vt.Right) / 2, Y: vt.Bottom - 2}, 4)
		if aNow, _ := st.cells.Anchor(); aNow != selA {
			t.Fatal("vertical scrollbar drag changed cell selection")
		}
	}
	// 水平滚动条轨道拖动改变 ScrollX。
	ht := st.rects.hbarTrack
	if ht.Right > ht.Left && st.table.MaxScrollX > 0 {
		thumb := st.hbarThumb(st.lastDPI)
		grip := gfx.Point{X: thumb.Right - 1, Y: (thumb.Top + thumb.Bottom) / 2}
		if st.table.ScrollX != 0 {
			grip.X = thumb.Left
		}
		sxBefore := st.table.ScrollX
		p32MouseDragReal(d, grip, grip, 1)
		if st.table.ScrollX != sxBefore {
			t.Errorf("thumb jumped on press: %d -> %d", sxBefore, st.table.ScrollX)
		}
		p32MouseDragReal(d, gfx.Point{X: ht.Left + (ht.Right-ht.Left)/4, Y: (ht.Top + ht.Bottom) / 2}, gfx.Point{X: ht.Left + (ht.Right-ht.Left)/3*2, Y: (ht.Top + ht.Bottom) / 2}, 4)
		if st.table.ScrollX == sxBefore {
			t.Logf("horizontal bar drag stayed at %d (within same thumb pixel), also testing direct Drag path", sxBefore)
		}
		if st.DragPress(w, 0, p32CmdHBar, gfx.Point{X: ht.Right, Y: (ht.Top + ht.Bottom) / 2}, true) {
			if st.table.ScrollX <= 0 {
				t.Fatal("direct HBar drag to right end did not update ScrollX")
			}
		}
	}

	p32AssertViewUnchanged(t, s.view, beforeView)
	d.closeModal()
}

func TestP32NarrowPreviewControls(t *testing.T) {
	st := new(p32PreviewView)
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		for _, width := range []int32{360, 420, 540, 610, 640, 1040} {
			f := &host.Frame{DPI: dpi}
			f.Bounds = gfx.Rect{Top: f.Px(38), Right: f.Px(width), Bottom: f.Px(500)}
			l := st.computeLayout(f)
			for _, rects := range [][]gfx.Rect{
				{l.slotColR[0], l.slotModeR[0], l.slotCaseR[0], l.slotEditR[0], l.slotClearR[0]},
				{l.applyR, l.clearAllR, l.resetLayoutR, l.reorderR, l.copyR, l.closeR},
				{l.footerInfoR, l.footerRangeR},
			} {
				for i, r := range rects {
					if r.Left < 0 || r.Right > f.Bounds.Right || r.Left >= r.Right || (i > 0 && r.Left < rects[i-1].Right && r.Top < rects[i-1].Bottom) {
						t.Errorf("overlap or overflow at width=%d dpi=%d: %v", width, dpi, rects)
						break
					}
				}
			}
		}
	}
}

func TestP32ThemesDPIsHitClipAndThirtyRoundsGDIUser(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.closeModal()
	res := p32WideResultSnapshot(12, 30)
	s := d.app.currentSession()
	s.result = res
	s.status = statusDone
	s.view.resultTab = resultTabResults
	beforeView := s.view

	for _, dark := range []bool{false, true} {
		for _, dpi := range []int32{96, 144, 192} {
			st, err := d.openSQLGridPreview(s, res, resultTabResults)
			if err != nil {
				t.Fatalf("open for theme dark=%v dpi=%d: %v", dark, dpi, err)
			}
			w := d.modal.winuiWin
			hwnd := snapshotOwnedModalHWND(d)
			d.app.theme = newTheme(dark)
			w.SetTheme(modalTheme(d.app.theme))
			wapi.SendMessageW(hwnd, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0) // WM_DPICHANGED
			w.Invalidate()
			wapi.UpdateWindow(hwnd)
			w.Invalidate()
			wapi.UpdateWindow(hwnd)
			if w.DPI() != dpi {
				t.Fatalf("modal DPI=%d want %d", w.DPI(), dpi)
			}
			var client wapi.RECT
			if !wapi.GetClientRect(hwnd, &client) {
				t.Fatal("GetClientRect failed")
			}
			inClient := func(r gfx.Rect) bool {
				return r.Right > r.Left && r.Bottom > r.Top && r.Left >= client.Left && r.Top >= client.Top && r.Right <= client.Right && r.Bottom <= client.Bottom
			}
			for name, r := range map[string]gfx.Rect{
				"apply": st.rects.applyR, "close": st.rects.closeR, "table": st.rects.tableBox,
				"vbar": st.rects.vbarTrack, "hbar": st.rects.hbarTrack, "edit0": st.rects.slotEditR[0],
			} {
				if !inClient(r) {
					t.Fatalf("dark=%v dpi=%d rect %s out of client: %+v client=%+v", dark, dpi, name, r, client)
				}
			}
			// 选一个在视口内的非隐藏列与可见行做真实点击命中验证。
			rowKey := st.view.RowKey(2)
			colKey := st.cols[0].Key
			cr, ok := st.table.CellRect(rowKey, colKey)
			if !ok {
				t.Fatalf("dark=%v dpi=%d visible CellRect missing", dark, dpi)
			}
			if cr.Left < st.rects.tableBox.Left-1 || cr.Right > st.rects.tableBox.Right+1 || cr.Bottom > st.rects.tableBox.Bottom+1 {
				t.Fatalf("dark=%v dpi=%d cell rect not clipped to table box: cell=%+v box=%+v", dark, dpi, cr, st.rects.tableBox)
			}
			p32ClickClientPoint(d, gfx.Point{X: (cr.Left + cr.Right) / 2, Y: (cr.Top + cr.Bottom) / 2})
			aR, aC := st.cells.Anchor()
			if aR != rowKey || aC != colKey {
				t.Fatalf("dark=%v dpi=%d real click hit wrong cell: anchor=(%d,%d) want (%d,%d)", dark, dpi, aR, aC, rowKey, colKey)
			}
			// 水平滚到末端：最右列进入视口且仍在视口剪裁内。
			st.table.ScrollX = st.table.MaxScrollX
			w.Invalidate()
			wapi.UpdateWindow(hwnd)
			lastKey := st.cols[len(st.cols)-1].Key
			lastRect, okLast := st.table.CellRect(st.view.RowKey(0), lastKey)
			if st.table.MaxScrollX > 0 && (!okLast || lastRect.Right > st.rects.tableBox.Right+1 || lastRect.Left < st.rects.tableBox.Left-1) {
				t.Fatalf("dark=%v dpi=%d horizontal scroll to end failed clip check: ok=%v rect=%+v box=%+v", dark, dpi, okLast, lastRect, st.rects.tableBox)
			}
			d.closeModal()
			if !st.released || d.modal.open {
				t.Fatalf("dark=%v dpi=%d modal did not close cleanly", dark, dpi)
			}
		}
	}
	d.app.theme = newTheme(false)
	p32AssertViewUnchanged(t, s.view, beforeView)

	// 预热后同状态连续 30 轮打开、操作、关闭：GDI/USER 净增长均 <= 0。
	runOne := func(i int) *p32PreviewView {
		st, err := d.openSQLGridPreview(s, res, resultTabResults)
		if err != nil {
			t.Fatalf("round %d open failed: %v", i, err)
		}
		w := d.modal.winuiWin
		hwnd := snapshotOwnedModalHWND(d)
		st.slots[0].colKey = p32ColKeyOf(0)
		st.slots[0].mode = widget.FilterContains
		st.slots[0].edit.Value = "行1"
		if err := st.applyFilters(); err != nil {
			t.Fatalf("round %d apply filter failed: %v", i, err)
		}
		st.sortByColumnKey(p32ColKeyOf(1))
		st.table.Offset = min(1, max(0, st.view.Len()-1))
		w.Invalidate()
		wapi.UpdateWindow(hwnd)
		_ = snapshotOwnedModal(t, d)
		if st.view.Len() > 0 {
			p := p32CellCenterForViewRow(t, st, 0, st.cols[0].Key)
			p32ClickClientPoint(d, p)
		}
		w.Invalidate()
		wapi.UpdateWindow(hwnd)
		wapi.SendMessageW(hwnd, wapi.WM_KEYDOWN, 27, 0) // Esc 关闭
		if d.modal.open || !st.released {
			t.Fatalf("round %d Esc close failed", i)
		}
		return st
	}
	for i := 0; i < 5; i++ {
		runOne(i)
	}
	g0, u0 := gdiHandleCount(), userHandleCount()
	for i := 0; i < 30; i++ {
		runOne(100 + i)
	}
	g1, u1 := gdiHandleCount(), userHandleCount()
	t.Logf("P32 preview 30 rounds open/operate/filter/sort/select/Esc-close GDI %d -> %d USER %d -> %d", g0, g1, u0, u1)
	if g0 <= 0 || u0 <= 0 || g1 > g0 || u1 > u0 {
		t.Fatalf("30-round handle net growth: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
	}
	p32AssertViewUnchanged(t, s.view, beforeView)
}

func TestP32FilterButtonsAndNativeInputsEndToEnd(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.closeModal()
	res := p32MappedRichSnapshot()
	s := d.app.currentSession()
	s.result = res
	s.status = statusDone
	s.view.resultTab = resultTabResults

	st, err := d.openSQLGridPreview(s, res, resultTabResults)
	if err != nil {
		t.Fatal(err)
	}
	update := func() {
		w := d.modal.winuiWin
		hwnd := snapshotOwnedModalHWND(d)
		w.Invalidate()
		wapi.UpdateWindow(hwnd)
	}
	update()
	_ = snapshotOwnedModal(t, d)
	edits := p32ModalEditsSorted(t, d)
	if len(edits) != 2 {
		t.Fatalf("want 2 filter edits got %d", len(edits))
	}

	// 通过原生 HWND 输入文本（EN_CHANGE 同步到 host.Edit.Value），slot0 默认选第 0 列包含模式。
	setNativeEditText(edits[0], "甲")
	update()
	if st.slots[0].edit.Value != "甲" {
		t.Fatalf("native edit 0 text did not sync to host.Edit.Value: %q", st.slots[0].edit.Value)
	}
	// 点击 slot1 模式按钮切换为精确（草稿变化不立即筛选）。
	lenBeforeDraft := st.view.Len()
	clickOwnedModal(t, d, st.rects.slotModeR[1])
	update()
	if st.slots[1].mode != widget.FilterExact {
		t.Fatalf("mode button real click did not switch slot1 to FilterExact: %v", st.slots[1].mode)
	}
	if st.view.Len() != lenBeforeDraft {
		t.Fatal("draft mode toggle prematurely rebuilt filter view")
	}
	setNativeEditText(edits[1], "10")
	update()
	if st.slots[1].edit.Value != "10" {
		t.Fatalf("native edit 1 value=%q want 10", st.slots[1].edit.Value)
	}

	// 点击「应用筛选」按钮：多列 AND 生效。
	clickOwnedModal(t, d, st.rects.applyR)
	update()
	var want []int
	for r := 0; r < res.rowCount(); r++ {
		v0, _ := cellOriginal(res, r, res.columns[0].key)
		v1, _ := cellOriginal(res, r, res.columns[1].key)
		if strings.Contains(v0, "甲") && strings.EqualFold(v1, "10") {
			want = append(want, r)
		}
	}
	if len(want) == 0 || !slicesEqualInts(p32ViewSourceIndices(st), want) {
		t.Fatalf("Apply button filter result %v want %v", p32ViewSourceIndices(st), want)
	}

	// 列选择循环按钮真实点击：只改草稿，不改已生效筛选。
	appliedLen := st.view.Len()
	colKeyBefore := st.slots[0].colKey
	clickOwnedModal(t, d, st.rects.slotColR[0])
	update()
	if st.slots[0].colKey == colKeyBefore {
		t.Fatal("column cycle button click did not change draft column")
	}
	if st.view.Len() != appliedLen {
		t.Fatal("column cycle draft change rebuilt filter without Apply")
	}

	// 单项清除按钮：清掉 slot0（含刚切换的草稿），保留 slot1 已应用的精确 "10"。
	clickOwnedModal(t, d, st.rects.slotClearR[0])
	update()
	var wantCol1Only []int
	for r := 0; r < res.rowCount(); r++ {
		v1, _ := cellOriginal(res, r, res.columns[1].key)
		if strings.EqualFold(v1, "10") {
			wantCol1Only = append(wantCol1Only, r)
		}
	}
	if !slicesEqualInts(p32ViewSourceIndices(st), wantCol1Only) {
		t.Fatalf("slot single-clear button wrong view: %v want %v", p32ViewSourceIndices(st), wantCol1Only)
	}

	// 大小写复选框真实点击切换 + 全部清除按钮。
	caseBefore := st.slots[1].caseSens
	clickOwnedModal(t, d, st.rects.slotCaseR[1])
	update()
	if st.slots[1].caseSens == caseBefore {
		t.Fatal("case sensitivity checkbox real click did not toggle draft")
	}
	clickOwnedModal(t, d, st.rects.clearAllR)
	update()
	if !st.filters.Empty() || st.view.Len() != res.rowCount() {
		t.Fatalf("clear-all button did not clear filters: filtersEmpty=%v viewLen=%d", st.filters.Empty(), st.view.Len())
	}
	d.closeModal()
}

func slicesEqualInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestP32FilterEditFocusAndIMEEscPriority(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.closeModal()
	res := p32MappedRichSnapshot()
	s := d.app.currentSession()
	s.result = res
	s.status = statusDone
	s.view.resultTab = resultTabResults

	st, err := d.openSQLGridPreview(s, res, resultTabResults)
	if err != nil {
		t.Fatal(err)
	}
	_ = snapshotOwnedModal(t, d)
	edits := p32ModalEditsSorted(t, d)
	if len(edits) != 2 {
		t.Fatal("expected 2 filter edits")
	}
	// 先在表格中选一个已知单元格，再聚焦原生筛选输入框验证原生优先级。
	cr, ok := st.table.CellRect(st.view.RowKey(0), p32ColKeyOf(0))
	if !ok {
		t.Fatal("table cell rect missing")
	}
	st.table.SelectCellAt(&st.view, st.view.Len(), gfx.Point{X: (cr.Left + cr.Right) / 2, Y: (cr.Top + cr.Bottom) / 2}, false)
	selSizeR, selSizeC := st.cells.Size(st.cols)
	offBefore := st.table.Offset

	wapi.SetFocus(edits[0])
	if got, _, _ := user32.NewProc("GetFocus").Call(); got != edits[0] {
		t.Fatalf("SetFocus to filter edit failed: focus=%x want %x", got, edits[0])
	}
	// 原生字符输入只进入输入框，不移动表格选区/滚动。
	wapi.SendMessageW(edits[0], 0x0102, 'Z', 0) // WM_CHAR
	wapi.UpdateWindow(snapshotOwnedModalHWND(d))
	if !strings.Contains(st.slots[0].edit.Value, "Z") {
		t.Fatalf("WM_CHAR did not enter focused native filter edit: %q", st.slots[0].edit.Value)
	}
	wapi.SendMessageW(edits[0], wapi.WM_KEYDOWN, 39, 0) // VK_RIGHT 到原生 EDIT
	if rNow, cNow := st.cells.Size(st.cols); rNow != selSizeR || cNow != selSizeC || st.table.Offset != offBefore {
		t.Fatalf("native edit arrow key changed table selection/scroll: size=(%d,%d) off=%d", rNow, cNow, st.table.Offset)
	}
	// 只读试点 F2 不启动 CellEditor。
	if st.Key(d.modal.winuiWin, host.KeyEvent{Key: 0x71}) || st.table.Editing() {
		t.Fatal("F2 started cell editing in read-only preview")
	}

	// IME 组合期间 Esc 优先取消组合而不关闭预览。
	wapi.SendMessageW(edits[0], 0x010D, 0, 0) // WM_IME_STARTCOMPOSITION
	wapi.SendMessageW(edits[0], wapi.WM_KEYDOWN, 27, 0)
	if !d.modal.open || st.released {
		t.Fatal("Esc during IME composition closed preview modal instead of cancelling composition")
	}
	// 组合取消后的下一次 Esc（原生 EDIT 非组合态，w.modal() 分支）正常关闭预览回原网格。
	wapi.SendMessageW(edits[0], wapi.WM_KEYDOWN, 27, 0)
	if d.modal.open {
		t.Fatal("second Esc after IME composition cancel did not close preview")
	}
}

func TestP32InvalidLayoutFallbackAndAtomicApply(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.closeModal()
	res := p32WideResultSnapshot(5, 10)
	s := d.app.currentSession()
	s.result = res
	s.status = statusDone
	s.view.resultTab = resultTabResults

	// 先保存一个有效非默认布局作为模板。
	st0, err := d.openSQLGridPreview(s, res, resultTabResults)
	if err != nil {
		t.Fatal(err)
	}
	st0.cols[0].Width = 185
	widget.MoveColumn(st0.cols, st0.cols[0].Key, 2)
	d.closeModal()
	tmpl := res.previewLayout.layout
	if tmpl.Version != widget.TableLayoutVersion || len(tmpl.Columns) != 5 {
		t.Fatalf("template layout not saved correctly: %+v", tmpl)
	}

	cloneLayout := func() widget.TableLayout {
		cp := tmpl
		cp.Columns = append([]widget.ColumnState(nil), tmpl.Columns...)
		return cp
	}
	badCases := []struct {
		name string
		make func() widget.TableLayout
	}{
		{"bad_version", func() widget.TableLayout { l := cloneLayout(); l.Version = 999; return l }},
		{"width_too_large", func() widget.TableLayout { l := cloneLayout(); l.Columns[0].Width = 40000; return l }},
		{"width_negative", func() widget.TableLayout { l := cloneLayout(); l.Columns[0].Width = -5; return l }},
		{"duplicate_keys", func() widget.TableLayout { l := cloneLayout(); l.Columns[1].Key = l.Columns[0].Key; return l }},
		{"frozen_overflow", func() widget.TableLayout { l := cloneLayout(); l.Frozen = 99; return l }},
		{"sort_dir_mismatch", func() widget.TableLayout { l := cloneLayout(); l.SortKey = l.Columns[0].Key; l.SortDir = 5; return l }},
	}
	for _, tc := range badCases {
		res.previewLayout.layout = tc.make()
		st, err := d.openSQLGridPreview(s, res, resultTabResults)
		if err != nil {
			t.Fatalf("corrupt layout %s should still open with default fallback: %v", tc.name, err)
		}
		for i, c := range st.cols {
			if c.Key != st.baseCols[i].Key || c.Width != st.baseCols[i].Width {
				t.Fatalf("%s did not fall back to default columns at %d: %+v vs %+v", tc.name, i, c, st.baseCols[i])
			}
		}
		if !strings.Contains(st.notice, "回退默认布局") {
			t.Fatalf("%s fallback notice missing: %q", tc.name, st.notice)
		}
		// applyLayout 直接原子拒绝测试：当前列状态在失败后完全不变。
		beforeCols := append([]widget.Column(nil), st.cols...)
		beforeOff := st.table.Offset
		if err := st.applyLayout(tc.make()); err == nil {
			t.Fatalf("applyLayout(%s) unexpectedly succeeded", tc.name)
		}
		for i, c := range st.cols {
			if c != beforeCols[i] {
				t.Fatalf("applyLayout(%s) mutated cols non-atomically", tc.name)
			}
		}
		if st.table.Offset != beforeOff {
			t.Fatal("applyLayout failure changed table Offset")
		}
		d.closeModal()
	}
}

func TestP32InitialCrossPageMainFilterSortAndCacheUntouched(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.closeModal()

	const total = 60
	const keepN = 37 // 37 > 原结果单页 resultPageSize(12)，验证跨页显示所有已加载匹配行
	cols := []column{
		{key: "grp", label: "分组", typ: colText},
		{key: "num", label: "数值", typ: colNumber},
	}
	rows := make([]cellRow, total)
	for i := 0; i < total; i++ {
		grp := "DROP"
		if i < keepN {
			grp = "KEEP"
		}
		rows[i] = cellRow{"grp": grp, "num": fmt.Sprintf("%d", (i*29)%101)}
	}
	res := &resultSnapshot{status: statusDone, columns: cols, rows: rows}
	s := d.app.currentSession()
	s.result = res
	s.status = statusDone
	s.view.resultTab = resultTabResults
	s.view.filter = "KEEP"
	s.view.sortKey = "num"
	s.view.sortAsc = false
	s.view.page = 3 // 原网格当前在第 3 页；预览应跨页展示全部匹配行且不改 page
	beforeView := s.view

	cached := visibleRowOrder(res, s.view)
	if len(cached) != keepN {
		t.Fatalf("main visibleRowOrder len=%d want %d", len(cached), keepN)
	}
	cachePtr := unsafe.SliceData(res.orderCache.order)

	st, err := d.openSQLGridPreview(s, res, resultTabResults)
	if err != nil {
		t.Fatal(err)
	}
	if st.view.Len() != keepN || st.view.Count() != keepN {
		t.Fatalf("preview did not show all cross-page matches unpaginated: Len=%d Count=%d want %d", st.view.Len(), st.view.Count(), keepN)
	}
	for i := 0; i < keepN; i++ {
		if st.view.RowKey(i) != p32RowKeyOf(cached[i]) {
			t.Fatalf("initial sorted order mismatch at %d", i)
		}
	}
	if unsafe.SliceData(res.orderCache.order) != cachePtr {
		t.Fatal("preview rewrote original visibleRowOrder cache backing slice")
	}
	p32AssertViewUnchanged(t, s.view, beforeView)

	// editTable 暂存（更新+插入+删除）与 gridEdit 暂存并存时只展示已加载快照并明确提示。
	s.gridEdit = &gridEditState{result: res, changes: map[gridEditCell]gridEditValue{{row: 0, column: 1}: {text: "GRID_STAGED"}}}
	s.editTable = &editTableState{staged: editStagedState{
		updates: map[editCellKey]editCellValue{{row: 0, col: 0}: {Text: "STAGED_NEW"}},
		inserts: []map[int]editCellValue{{0: editCellValue{Text: "INSERTED_ROW"}}},
		deletes: map[int]bool{0: true},
	}}
	d.closeModal()
	st2, err := d.openSQLGridPreview(s, res, resultTabResults)
	if err != nil {
		t.Fatal(err)
	}
	if st2.stagedEdits != 4 {
		t.Fatalf("staged edit count = %d want 4 (1 grid + 1 upd + 1 ins + 1 del)", st2.stagedEdits)
	}
	if nl, _ := st2.noticeLine(); !strings.Contains(nl, "不含 4 项") {
		t.Fatalf("staged banner missing 4-item hint: %q", nl)
	}
	if st2.view.Len() != keepN {
		t.Fatalf("staged inserts/deletes changed preview loaded row count: %d want %d", st2.view.Len(), keepN)
	}
	v, _ := cellOriginal(res, 0, "num")
	if st2.baseSrc.CellText(0, p32ColKeyOf(1)) != v {
		t.Fatal("gridEdit staged value leaked into preview base snapshot")
	}
	d.closeModal()
	s.gridEdit = nil
	s.editTable = nil

	// raw.Truncated 提示也独立生效（snapshot.truncated 为 false 时）。
	raw := &core.ResultSnapshot{
		Columns:   []core.Column{{Name: "c", TypeName: "text"}},
		Rows:      []core.Row{{{Value: "v", Text: "v"}}},
		Truncated: true,
	}
	rawRes := &resultSnapshot{
		status: statusDone, raw: raw, truncated: false,
		columns: []column{{key: "0", label: "c"}},
	}
	s.result = rawRes
	st3, err := d.openSQLGridPreview(s, rawRes, resultTabResults)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(st3.summaryText(), "原结果已截断") {
		t.Fatalf("raw.Truncated hint missing: %q", st3.summaryText())
	}
	d.closeModal()
}

func TestP32OpenFailureKeepsOldModalAndShowsHint(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.closeModal()
	defer d.closeContextMenu()
	resA := p32WideResultSnapshot(3, 5)
	resB := p32WideResultSnapshot(3, 5)
	s := d.app.currentSession()
	s.result = resA
	s.status = statusDone
	s.view.resultTab = resultTabResults

	stA, err := d.openSQLGridPreview(s, resA, resultTabResults)
	if err != nil {
		t.Fatal(err)
	}
	// 在已有预览仍打开时，对无效目标（不匹配当前 active、零列）重开失败：旧预览保留且未释放。
	badSnap := &resultSnapshot{status: statusDone}
	if _, err := d.openSQLGridPreview(s, badSnap, resultTabResults); err == nil || err.Error() == "" {
		t.Fatal("invalid open did not return understandable error message")
	}
	if !d.modal.open || d.modal.kind != modalSQLGridPreview || stA.released {
		t.Fatal("failed re-open destroyed existing preview modal/view")
	}
	// 其他类型弹窗打开时尝试打开预览：不抢占其他弹窗。
	d.closeModal()
	if !stA.released {
		t.Fatal("explicit close did not release preview")
	}
	if !d.openRowDetailModal(resA, 0) {
		t.Fatal("failed to open row detail modal for coexistence guard test")
	}
	if _, err := d.openSQLGridPreview(s, resB, resultTabResults); err == nil {
		t.Fatal("preview should refuse while another modal is open")
	}
	if !d.modal.open || d.modal.kind != modalRowDetail {
		t.Fatal("failed preview open displaced existing row-detail modal")
	}
	d.closeModal()

	// 菜单包装回调失败给出 toast 提示且不打开弹窗。
	s.view.resultTab = resultTabMessages
	d.openSQLGridPreviewMenu(s, resA, resultTabResults)
	if d.modal.open || !d.app.toastVisible(time.Now()) {
		t.Fatalf("openSQLGridPreviewMenu failure did not show toast hint: open=%v toast=%v", d.modal.open, d.app.toastVisible(time.Now()))
	}
}
