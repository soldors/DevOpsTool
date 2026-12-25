package main

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/sqlstore"
)

func detailModalWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d, _ := polishModalWindow(t)
	d.app.module = moduleSQL
	return d
}

// TestGlobalLeftSidebarToggleWorksAcrossAllSixModules 是顶栏全局左侧栏开关的
// 回归：6 个有左栏的模块统一受 d.explorerCollapsed 控制，首页禁用。
func TestGlobalLeftSidebarToggleWorksAcrossAllSixModules(t *testing.T) {
	d, _ := v4TestSession()
	d.painter = newNativePainter(96, newTheme(false))
	defer d.painter.release()
	area := wapi.RECT{Right: d.px(1280), Bottom: d.px(800)}
	geom := func(m module) (sideW, mainW int32) {
		d.app.module = m
		switch m {
		case moduleSQL:
			l := d.computeLayout(area)
			return l.sidebar.Right - l.sidebar.Left, l.editor.Right - l.editor.Left
		case moduleAPI:
			side, work := d.apiFrameRects(area)
			return side.Right - side.Left, work.Right - work.Left
		case moduleSSH:
			side, main := d.sshCards(area)
			return side.Right - side.Left, main.Right - main.Left
		case moduleTrace:
			side, main := d.tracerFrame(area)
			return side.Right - side.Left, main.Right - main.Left
		case moduleAudit:
			side, main := d.auditFrame(area)
			return side.Right - side.Left, main.Right - main.Left
		case moduleAssets:
			side, main := d.assetsFrame(area)
			return side.Right - side.Left, main.Right - main.Left
		}
		return 0, 0
	}
	for _, m := range []module{moduleSQL, moduleAPI, moduleSSH, moduleTrace, moduleAudit, moduleAssets} {
		d.explorerCollapsed = false
		if !d.leftSidebarAvailable() {
			t.Fatalf("module %v: left sidebar should be available", m)
		}
		openW, _ := geom(m)
		if openW <= 0 {
			t.Fatalf("module %v: open sidebar width=%d", m, openW)
		}
		d.explorerCollapsed = true
		closedW, mainW := geom(m)
		wantMain := area.Right - area.Left
		if m == moduleAssets {
			wantMain -= 2 * d.px(16) // 卡片网格固定内边距
		}
		if closedW != 0 || mainW != wantMain {
			t.Fatalf("module %v: collapsed sidebar=%d main=%d want 0/%d", m, closedW, mainW, area.Right-area.Left)
		}
		d.explorerCollapsed = false
		if gotW, _ := geom(m); gotW != openW {
			t.Fatalf("module %v: restore sidebar width=%d want %d", m, gotW, openW)
		}
	}
	// 首页无左侧栏：按钮禁用态，点击不改变 explorerCollapsed。
	d.app.module = moduleHome
	d.explorerCollapsed = false
	if d.leftSidebarAvailable() {
		t.Fatal("moduleHome must not expose left sidebar")
	}
	d.dispatch(act("toggle-sidebar", "", 0))
	if d.explorerCollapsed {
		t.Fatal("moduleHome click must not toggle explorerCollapsed")
	}

	// 原生侧栏筛选 EDIT：三个新接通模块收起后必须隐藏，恢复后重新显示。
	wd, _ := polishModalWindow(t)
	defer wd.painter.release()
	defer wd.closeModal()
	wapi.ShowWindow(wd.hwnd, 4) // 父隐藏时 IsWindowVisible 恒 false，无法验证 EDIT 显隐
	for _, tc := range []struct {
		m     module
		kind  string
		setup func()
	}{
		{moduleAPI, sidebarFilterAPI, func() { wd.app.api.sidebarSearchRect = box(0, 0, 120, 30) }},
		{moduleTrace, traceTargetEdit, func() {
			wd.app.tracer.enabled = true
			wd.sidebarFilter.target.field = box(0, 0, 120, 30)
		}},
		{moduleAssets, sidebarFilterAssets, func() { wd.sidebarFilter.assetField = box(0, 0, 120, 30) }},
	} {
		wd.app.module = tc.m
		wd.explorerCollapsed = false
		tc.setup()
		h := wd.ensureSidebarFilterEdit(tc.kind)
		wd.syncSidebarFilterEdits()
		if h == 0 || !wapi.IsWindowVisible(h) {
			t.Fatalf("%v: sidebar filter EDIT visible before collapse", tc.m)
		}
		wd.explorerCollapsed = true
		wd.syncSidebarFilterEdits()
		if wapi.IsWindowVisible(h) {
			t.Fatalf("%v: sidebar filter EDIT stayed visible after collapse", tc.m)
		}
		wd.explorerCollapsed = false
		wd.syncSidebarFilterEdits()
		if !wapi.IsWindowVisible(h) {
			t.Fatalf("%v: sidebar filter EDIT did not restore", tc.m)
		}
	}

	// SQL 有/无标签都不再切分右侧栏；资产详情抽屉仍保留。
	d.app.inspector = true
	if l := d.computeLayout(area); l.inspectorOn {
		t.Fatal("SQL with tabs must not split a right inspector")
	}
	d.app.sessions = nil
	d.app.active = -1
	if l := d.computeLayout(area); l.inspectorOn {
		t.Fatal("SQL empty with tabs must not split a right inspector")
	}
	d.app.module = moduleAssets
	d.app.inventory.detailsOpen = true
	if len(d.app.assets) == 0 {
		d.app.assets = []asset{{id: "a1", name: "资产", driver: "PostgreSQL"}}
	}
	d.app.assetSelection = d.app.assets[0].id
	if l := d.computeLayout(area); !l.inspectorOn || l.inspector.Right <= l.inspector.Left {
		t.Fatal("moduleAssets details inspector must remain available")
	}
	// API 详情独立保留（apiBodyRect 扣掉 details）。
	d.app.module = moduleAPI
	d.app.api.detailsOpen = true
	if d.apiBodyRect(area).Right >= area.Right {
		t.Fatal("API detailsOpen should still reserve detail space")
	}
}

func TestDepsModalOpensRefreshesCopiesAndClosesCleanly(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.painter.release()
	defer d.closeModal()
	oldClip := clipboardWriter
	defer func() { clipboardWriter = oldClip }()
	clip := ""
	clipboardWriter = func(_ uintptr, text string) bool { clip = text; return true }

	rows := make([]dependencyRow, 0, 24)
	for i := 0; i < 24; i++ {
		rows = append(rows, dependencyRow{Name: fmt.Sprintf("sales.order_%02d", i), Type: "VIEW"})
	}
	for _, fk := range []bool{false, true} {
		d.deps = dependencyState{Active: true, Object: "sales.orders", ForeignKeys: fk,
			ReferencedBy: rows, DependsOn: rows[:3], Message: "目录可见"}
		if !d.openDepsModal() || !d.modal.open || d.modal.kind != modalDeps {
			t.Fatalf("modalDeps did not open (fk=%v)", fk)
		}
		if want := condStr(fk, "外键关系 · sales.orders", "依赖关系 · sales.orders"); d.depsModalTitle() != want {
			t.Fatalf("deps title=%q want %q", d.depsModalTitle(), want)
		}
		buf := testOffscreenSurface(t, 1400)
		d.paintDepsModal(buf.dc, box(0, 0, d.modal.width, d.modal.height))
		st := d.modal.depsModal
		if st == nil || st.copyR.Right <= st.copyR.Left || st.refreshR.Right <= st.refreshR.Left {
			t.Fatal("deps header actions missing")
		}
		if !d.depsModalClick((st.copyR.Left+st.copyR.Right)/2, (st.copyR.Top+st.copyR.Bottom)/2) {
			t.Fatal("deps copy click not handled")
		}
		if !strings.Contains(clip, "sales.orders") || !strings.Contains(clip, "Depends On") {
			t.Fatalf("deps markdown bad: %q", clip)
		}
		if !d.depsModalClick((st.refreshR.Left+st.refreshR.Right)/2, (st.refreshR.Top+st.refreshR.Bottom)/2) {
			t.Fatal("deps refresh click not handled")
		}
		if st.maxScroll <= 0 {
			t.Fatalf("deps content should scroll: max=%d", st.maxScroll)
		}
		before := st.scroll
		d.depsModalWheel(-120)
		if st.scroll <= before {
			t.Fatal("deps wheel did not scroll")
		}
		d.closeModal()
		if d.deps.Active || d.modal.open {
			t.Fatal("deps close did not reset Active/open")
		}
	}
	runtime.GC()
	before := gdiHandleCount()
	for i := 0; i < 3; i++ {
		d.deps = dependencyState{Active: true, Object: "sales.orders", ReferencedBy: rows, DependsOn: rows[:3]}
		d.openDepsModal()
		buf := testOffscreenSurface(t, 1400)
		d.paintDepsModal(buf.dc, box(0, 0, d.modal.width, d.modal.height))
		d.closeModal()
		buf.release()
	}
	runtime.GC()
	after := gdiHandleCount()
	if after > before {
		t.Fatalf("deps modal GDI grew: before=%d after=%d", before, after)
	}
	t.Logf("deps modal GDI before=%d after=%d", before, after)
}

func wideDetailSnapshot() *resultSnapshot {
	cols := make([]column, 60)
	row := cellRow{}
	for i := range cols {
		key := fmt.Sprintf("c%02d", i)
		cols[i] = column{key: key, label: fmt.Sprintf("字段%02d", i), typ: colText}
		row[key] = fmt.Sprintf("值%02d", i)
	}
	row["c01"] = nullMarker
	row["c02"] = ""
	row["c03"] = "多行\n中文"
	nulls := []map[string]bool{{"c01": true}}
	cols[59].label = "特殊列"
	row["c59"] = "特殊值"
	return &resultSnapshot{status: statusDone, columns: cols, rows: []cellRow{row}, nulls: nulls}
}

func TestRowDetailModalFiltersWideTableCopiesCellAndJSON(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.painter.release()
	defer d.closeModal()
	oldClip := clipboardWriter
	defer func() { clipboardWriter = oldClip }()
	clip := ""
	clipboardWriter = func(_ uintptr, text string) bool { clip = text; return true }
	snapshot := wideDetailSnapshot()
	if !d.openRowDetailModal(snapshot, 0) || !d.modal.open || d.modal.kind != modalRowDetail {
		t.Fatal("modalRowDetail did not open")
	}
	st := d.modal.rowDetail
	if st == nil || st.filterEdit == 0 {
		t.Fatal("row detail native filter EDT missing")
	}
	if got := len(d.rowDetailVisibleColumnIndexes()); got != 60 {
		t.Fatalf("visible columns=%d want 60", got)
	}
	buf := testOffscreenSurface(t, 1400)
	d.paintRowDetailModal(buf.dc, box(0, 0, d.modal.width, d.modal.height))
	setNativeEditText(st.filterEdit, "特殊")
	if got := len(d.rowDetailVisibleColumnIndexes()); got != 1 {
		t.Fatalf("filter visible columns=%d want 1", got)
	}
	d.paintRowDetailModal(buf.dc, box(0, 0, d.modal.width, d.modal.height))
	if len(st.fieldRects) != 1 || len(st.fieldKeys) != 1 || st.fieldKeys[0] != "c59" {
		t.Fatalf("filtered field rects=%d keys=%v", len(st.fieldRects), st.fieldKeys)
	}
	d.rowDetailCopyCell("c03")
	if clip != "多行\n中文" {
		t.Fatalf("single cell copy=%q", clip)
	}
	setNativeEditText(st.filterEdit, "")
	d.paintRowDetailModal(buf.dc, box(0, 0, d.modal.width, d.modal.height))
	if !strings.Contains(d.rowDetailTSV(), "\t") || !strings.Contains(d.rowDetailTSV(), "多行\n中文") {
		t.Fatalf("TSV missing columns: %q", d.rowDetailTSV())
	}
	js := d.rowDetailJSON()
	if !strings.Contains(js, `"字段03":"多行\n中文"`) || !strings.Contains(js, `"字段01":null`) || !strings.Contains(js, `"字段02":""`) {
		t.Fatalf("JSON bad: %s", js)
	}
	l := d.rowDetailModalLayout()
	d.rowDetailModalClick((l.copyTSVR.Left+l.copyTSVR.Right)/2, (l.copyTSVR.Top+l.copyTSVR.Bottom)/2)
	if !strings.Contains(clip, "\t") {
		t.Fatalf("TSV button did not copy: %q", clip)
	}
	d.rowDetailModalClick((l.copyJSONR.Left+l.copyJSONR.Right)/2, (l.copyJSONR.Top+l.copyJSONR.Bottom)/2)
	if !strings.HasPrefix(clip, "{") || !strings.Contains(clip, "null") {
		t.Fatalf("JSON button did not copy: %q", clip)
	}
	d.closeModal()
	if wapi.IsWindow(st.filterEdit) {
		t.Fatal("row detail filter EDIT leaked after close")
	}
	runtime.GC()
	before := gdiHandleCount()
	for i := 0; i < 5; i++ {
		if !d.openRowDetailModal(snapshot, 0) {
			t.Fatal("row detail reopen failed")
		}
		d.paintRowDetailModal(buf.dc, box(0, 0, d.modal.width, d.modal.height))
		edit := d.modal.rowDetail.filterEdit
		d.closeModal()
		if wapi.IsWindow(edit) {
			t.Fatal("row detail EDIT leaked in cycle")
		}
	}
	runtime.GC()
	after := gdiHandleCount()
	if after > before {
		t.Fatalf("row detail modal GDI grew: before=%d after=%d", before, after)
	}
	t.Logf("row detail modal GDI before=%d after=%d", before, after)
}

func TestRowDetailModalEnterInFilterDoesNotClose(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.painter.release()
	defer d.closeModal()
	snapshot := wideDetailSnapshot()
	if !d.openRowDetailModal(snapshot, 0) || !d.modal.open || d.modal.kind != modalRowDetail {
		t.Fatal("modalRowDetail did not open")
	}
	st := d.modal.rowDetail
	if st == nil || st.filterEdit == 0 {
		t.Fatal("row detail filter EDIT missing")
	}
	wapi.SendMessageW(st.filterEdit, wapi.WM_KEYDOWN, vkReturn, 0)
	if !d.modal.open || d.modal.kind != modalRowDetail {
		t.Fatal("Enter in row detail filter closed the modal")
	}
	// Direct modalAccept must also stay open for row detail.
	d.modalAccept()
	if !d.modal.open || d.modal.kind != modalRowDetail {
		t.Fatal("modalAccept closed row detail modal")
	}
	// Esc still closes it.
	wapi.SendMessageW(st.filterEdit, wapi.WM_KEYDOWN, vkEscape, 0)
	if d.modal.open {
		t.Fatal("Esc did not close row detail modal")
	}
	// Also verify the modal window closes through the visual × / bottom close path.
	if !d.openRowDetailModal(snapshot, 0) {
		t.Fatal("row detail reopen failed")
	}
	d.closeModal()
	if d.modal.open {
		t.Fatal("closeModal left row detail modal open")
	}
}

func TestRowDetailFallbackToSelectedRowOnNonCellAction(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.painter.release()
	defer d.closeModal()
	s := d.app.currentSession()
	s.result = &resultSnapshot{
		columns: []column{{"c0", "编号", colText}, {"c1", "名称", colText}},
		rows: []cellRow{
			{"c0": "A", "c1": "3"},
			{"c0": "B", "c1": "1"},
			{"c0": "C", "c1": "2"},
		},
		nulls:  []map[string]bool{{}, {}, {}},
		status: statusDone,
	}
	s.view = defaultView()
	s.view.sortKey = "c1"
	s.view.sortAsc = true // visible order: B(1), C(2), A(3)
	s.view.resultPaneCollapsed = false
	s.view.selMode = selCell
	s.view.selRow, s.view.selCol = 1, 0
	s.view.selAnchorRow, s.view.selAnchorCol = 1, 0
	s.view.selected = 1
	// openRowDetailFromAction with an empty action (non-cell hit) falls back to the selected row.
	if !d.openRowDetailFromAction(action{}) {
		t.Fatal("openRowDetailFromAction(action{}) did not fall back to selected row")
	}
	if !d.modal.open || d.modal.kind != modalRowDetail || d.modal.rowDetail == nil {
		t.Fatal("row detail modal did not open via fallback")
	}
	if got := d.modal.rowDetail.sourceIndex; got != 2 {
		t.Fatalf("sourceIndex=%d want order[1]=2", got)
	}
	d.closeModal()
	// No selection mode; only view.selected is valid -> falls back to that row too.
	s.view.selMode = 0
	s.view.selected = 0
	if !d.openRowDetailFromAction(action{}) {
		t.Fatal("fallback with only selected index failed")
	}
	if got := d.modal.rowDetail.sourceIndex; got != 1 {
		t.Fatalf("sourceIndex=%d want order[0]=1", got)
	}
}

func TestHistoryDetailModalOpensCopiesAndOpensInNewTab(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, s := v4TestSession()
	d.painter = newNativePainter(96, newTheme(false))
	parent := v22CreateParent(t)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	defer d.painter.release()
	defer d.closeModal()
	oldClip := clipboardWriter
	defer func() { clipboardWriter = oldClip }()
	clip := ""
	clipboardWriter = func(_ uintptr, text string) bool { clip = text; return true }
	h := explorerHistoryEntry{id: "h1", label: "q", sql: "SELECT 1;\nSELECT 2;", at: time.Now(),
		status: sqlstore.HistorySuccess, durationMs: 12, rows: 3, connName: "orders", database: "orders",
		errorMsg: "boom detail"}
	s.explorer.hist = []explorerHistoryEntry{h}
	d.showExplorerHistoryDetail(s, 0)
	if !d.modal.open || d.modal.kind != modalHistoryDetail || d.modal.historyDetail == nil {
		t.Fatal("modalHistoryDetail did not open")
	}
	st := d.modal.historyDetail
	if !strings.Contains(st.h.sql, "SELECT 2") || st.h.errorMsg != "boom detail" {
		t.Fatalf("history detail state wrong: %+v", st)
	}
	buf := testOffscreenSurface(t, 1400)
	d.paintHistoryDetailModal(buf.dc, box(0, 0, d.modal.width, d.modal.height))
	l := d.historyDetailModalLayout()
	d.historyDetailModalClick((l.copyR.Left+l.copyR.Right)/2, (l.copyR.Top+l.copyR.Bottom)/2)
	if clip != h.sql {
		t.Fatalf("copy SQL=%q want %q", clip, h.sql)
	}
	beforeN := len(d.app.sessions)
	d.historyDetailModalClick((l.openR.Left+l.openR.Right)/2, (l.openR.Top+l.openR.Bottom)/2)
	if len(d.app.sessions) != beforeN+1 || d.app.currentSession().text != h.sql {
		t.Fatalf("new tab not opened: n=%d text=%q", len(d.app.sessions), d.app.currentSession().text)
	}
	runtime.GC()
	before := gdiHandleCount()
	for i := 0; i < 3; i++ {
		d.showExplorerHistoryDetail(s, 0)
		if !d.modal.open || d.modal.kind != modalHistoryDetail {
			t.Fatal("history detail modal cycle did not open")
		}
		d.paintHistoryDetailModal(buf.dc, box(0, 0, d.modal.width, d.modal.height))
		d.closeModal()
	}
	runtime.GC()
	after := gdiHandleCount()
	if after > before {
		t.Fatalf("history detail modal GDI grew: before=%d after=%d", before, after)
	}
	t.Logf("history detail modal GDI before=%d after=%d", before, after)
}
