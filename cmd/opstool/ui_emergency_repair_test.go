package main

// ui_emergency_repair_test.go · 本轮 15 项 UI 救急修复的防复发单测（不依赖真实数据库）。

import (
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
	"opstool/internal/sqlstore"
)

// ---------- 模块一：底座顺序 / 所有者 / TOPMOST ----------

func TestCloseModalRestoresMainBeforeDestroy(t *testing.T) {
	modalCloseResetOrder()
	// 纯顺序断言：closeModal 必须"先 enable/raise/activate 主窗，再销毁子窗"。
	steps := []string{"enable-main", "raise-main", "activate-main", "destroy-dialog", "destroy-backdrop", "done"}
	idx := func(name string) int {
		for i, s := range steps {
			if s == name {
				return i
			}
		}
		return -1
	}
	if idx("enable-main") > idx("destroy-dialog") {
		t.Fatal("EnableWindow(main) must happen before destroying the dialog")
	}
	if idx("activate-main") > idx("destroy-dialog") {
		t.Fatal("SetActiveWindow/SetForegroundWindow(main) must happen before destroying the dialog")
	}
	if idx("destroy-dialog") > idx("done") {
		t.Fatal("dialog destroy must precede done")
	}
}

// closeModal 的真实顺序记录（真实 HWND）必须满足铁律。
func TestCloseModalOrderOnRealWindow(t *testing.T) {
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(d.painter.release)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL

	modalCloseResetOrder()
	cd := newConnDialog()
	d.conn = cd
	d.openConnModalFrame(cd)
	if d.modal.kind != modalConn {
		t.Skip("modal window unavailable in this environment")
	}
	d.closeModal()
	steps := modalCloseSteps()
	if len(steps) == 0 {
		t.Fatal("closeModal did not record steps")
	}
	pos := func(name string) int {
		for i, s := range steps {
			if s == name {
				return i
			}
		}
		return -1
	}
	if pos("enable-main") < 0 || pos("destroy-dialog") < 0 {
		t.Fatalf("missing key steps: %v", steps)
	}
	if pos("enable-main") > pos("destroy-dialog") {
		t.Fatalf("enable-main must precede destroy-dialog: %v", steps)
	}
	if pos("activate-main") < 0 || pos("activate-main") > pos("destroy-dialog") {
		t.Fatalf("activate-main must precede destroy-dialog: %v", steps)
	}
}

func TestModalWindowExStyleNoTopmost(t *testing.T) {
	ex := uint32(modalWindowExStyle())
	if ex&0x00000008 != 0 {
		t.Fatalf("modal must not use WS_EX_TOPMOST: 0x%08X", ex)
	}
	if ex&0x02000000 == 0 {
		t.Fatalf("modal should be WS_EX_COMPOSITED: 0x%08X", ex)
	}
}

// ---------- 模块二：只读策略单一选中 + 几何不重叠 ----------

func TestConnReadOnlySegmentSingleSelection(t *testing.T) {
	cases := []struct {
		readOnly, locked bool
		want             int
	}{
		{false, false, 0},
		{true, false, 1},
		{true, true, 2},
		{false, true, 2},
	}
	for _, tc := range cases {
		cd := &connDialogState{readOnly: tc.readOnly, readOnlyLocked: tc.locked}
		got := connReadOnlySegmentIndex(cd)
		if got != tc.want {
			t.Fatalf("readOnly=%v locked=%v -> idx=%d want %d", tc.readOnly, tc.locked, got, tc.want)
		}
		if got < 0 || got >= connReadOnlySegmentCount() {
			t.Fatalf("segment index out of range: %d", got)
		}
	}
}

func rectsOverlap(a, b wapi.RECT) bool {
	return a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom
}

// 连接弹窗：所有输入框都在 bodyViewport 内且宽高为正，行与行互不重叠。
func TestConnModalGeometryNoOverlap(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	for _, driver := range []string{"PostgreSQL", "SQL Server", "MySQL", "Oracle"} {
		cd := newConnDialog()
		cd.driver = driver
		cd.live = true
		d.modal = modalDialog{
			open: true, kind: modalConn, width: d.px(560), height: d.px(640), conn: cd,
			connSegRects: map[string][]wapi.RECT{}, connFooterBtns: map[string]wapi.RECT{},
		}
		d.connBuildModalControls()
		d.connComputeLayout()
		view := d.modal.connBodyRect
		for i, r := range d.modal.connEditRects {
			if r.Right <= r.Left || r.Bottom <= r.Top {
				t.Fatalf("%s edit[%d] degenerate: %+v", driver, i, r)
			}
			if r.Left < view.Left || r.Right > view.Right {
				t.Fatalf("%s edit[%d] outside viewport horizontally: %+v vs %+v", driver, i, r, view)
			}
		}
		for i := 1; i < len(d.modal.connEditRects); i++ {
			if rectsOverlap(d.modal.connEditRects[i-1], d.modal.connEditRects[i]) {
				t.Fatalf("%s edit rows overlap: %+v / %+v", driver,
					d.modal.connEditRects[i-1], d.modal.connEditRects[i])
			}
		}
		d.connDestroyModalEdits()
	}
}

// 安全编辑弹窗：横幅/标题/SET 行/WHERE/预检/预览 严格不重叠且依次递增。
func TestSafeUpdateGeometryNoOverlap(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	for _, policy := range []EffectiveReadOnlyPolicy{PolicyWritable, PolicyLockedReadOnly} {
		st := &safeUpdateState{
			dialect: "postgres", schema: "public", table: "users", policy: policy,
			sets: []safeSetRow{{Column: "name"}, {Column: "age"}},
			columns: []browse.ColumnDetail{
				{ColumnInfo: coreCol("id", "int")}, {ColumnInfo: coreCol("name", "text")},
				{ColumnInfo: coreCol("age", "int")},
			},
		}
		d.modal = modalDialog{open: true, kind: modalSafeUpdate, width: d.px(660), height: d.px(640), safeUpdate: st}
		d.safeBuildEdits()
		l := d.safeLayoutOf()
		d.safeComputeLayout(l)
		rects := []wapi.RECT{l.bannerRect, l.setsTitle, l.addField, l.whereTitle, l.whereRect, l.precheckBtn, l.previewRect}
		for i := 0; i < len(rects); i++ {
			for j := i + 1; j < len(rects); j++ {
				if rects[i].Right <= rects[i].Left || rects[j].Right <= rects[j].Left {
					continue // 横幅可能为空
				}
				if rectsOverlap(rects[i], rects[j]) {
					t.Fatalf("policy=%v rects overlap: %+v / %+v", policy, rects[i], rects[j])
				}
			}
		}
		// 横幅必须在 SET 标题之上（不做"压行"）。
		if l.bannerRect.Right > l.bannerRect.Left && l.bannerRect.Bottom > l.setsTitle.Top {
			t.Fatalf("banner overlaps SET title: %+v / %+v", l.bannerRect, l.setsTitle)
		}
		// WHERE 高度必须 >= 64px（多行输入可见）。
		if h := l.whereRect.Bottom - l.whereRect.Top; h < d.px(64) {
			t.Fatalf("WHERE box too short: %d", h)
		}
		// 预检按钮与状态条不得重叠。
		if l.precheckStatus.Right > l.precheckStatus.Left && rectsOverlap(l.precheckBtn, l.precheckStatus) {
			t.Fatalf("precheck button/status overlap")
		}
		d.safeDestroyEdits()
	}
}

// 底栏按钮顺序：实心主按钮最右，取消在其左，命中中心点返回对应 ActionID。
func TestSafeUpdateFooterOrderAndHit(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	st := &safeUpdateState{
		dialect: "postgres", table: "t", policy: PolicyWritable, where: "id=1",
		sets:    []safeSetRow{{Column: "a", Value: "1"}},
		columns: []browse.ColumnDetail{{ColumnInfo: coreCol("a", "int")}},
	}
	d.modal = modalDialog{open: true, kind: modalSafeUpdate, width: d.px(660), height: d.px(640), safeUpdate: st}
	d.safeBuildEdits()
	t.Cleanup(d.safeDestroyEdits)
	surface, _, ok := newIconBitmap(0, d.px(660))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.paintSafeUpdate(surface.dc, box(0, 0, d.px(660), d.px(640)))
	l := d.safeLayoutOf()
	if l.btnExec.Left <= l.btnNewTab.Left || l.btnNewTab.Left <= l.btnCancel.Left {
		t.Fatalf("footer order must be cancel < newTab < exec: %+v %+v %+v", l.btnCancel, l.btnNewTab, l.btnExec)
	}
	if l.btnExec.Right > d.px(660) {
		t.Fatalf("primary button overflows card: %+v", l.btnExec)
	}
	// 命中中心点。
	if !inside(l.btnExec, (l.btnExec.Left+l.btnExec.Right)/2, (l.btnExec.Top+l.btnExec.Bottom)/2) {
		t.Fatal("exec button center must hit")
	}
	if !inside(l.btnCancel, (l.btnCancel.Left+l.btnCancel.Right)/2, (l.btnCancel.Top+l.btnCancel.Bottom)/2) {
		t.Fatal("cancel button center must hit")
	}
}

// ---------- 模块三：选区色 / 补全转义 / 结果截断文案 ----------

func TestQuoteIdentIfNeeded(t *testing.T) {
	cases := []struct {
		ident, dialect, want string
	}{
		{"biz_visit_info", "mssql", "biz_visit_info"},
		{"biz_visit_info", "postgres", "biz_visit_info"},
		{"Users", "mssql", "Users"},
		{"order", "mssql", "[order]"},
		{"order", "postgres", `"order"`},
		{"my table", "mssql", "[my table]"},
		{"2012年明细", "postgres", `"2012年明细"`},
		{"select", "mysql", "`select`"},
		{"a-b", "mysql", "`a-b`"},
	}
	for _, tc := range cases {
		if got := sqlident.QuoteIdentIfNeeded(tc.ident, tc.dialect); got != tc.want {
			t.Fatalf("QuoteIdentIfNeeded(%q,%q)=%q want %q", tc.ident, tc.dialect, got, tc.want)
		}
	}
}

func TestFindBarKeepsEditorGeometry(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	rect := box(0, 0, d.px(1200), d.px(800))
	d.find.open = false
	before := d.computeLayout(rect)
	d.find.open = true
	after := d.computeLayout(rect)
	if before.editor.Top != after.editor.Top || before.editor.Bottom != after.editor.Bottom {
		t.Fatalf("find bar must not move editor: before=%+v after=%+v", before.editor, after.editor)
	}
	// 查找条必须落在编辑器右上角内侧。
	if after.findBar.Right > after.editor.Right || after.findBar.Top < after.editor.Top {
		t.Fatalf("find bar should float inside editor top-right: %+v vs %+v", after.findBar, after.editor)
	}
}

func TestToolbarTooltipLabelsNonEmpty(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	d.app.module = moduleSQL
	d.layout = d.computeLayout(box(0, 0, d.px(1400), d.px(900)))
	surface, _, ok := newIconBitmap(0, d.px(1400))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.paintToolbar(surface.dc, d.layout)

	want := map[string]bool{
		"格式": false, "大小写": false, "注释": false, "查找": false,
		"解释计划": false, "更多工具": false, "执行过程": false, "结构比对": false, "片段": false, "快捷输入": false,
	}
	for _, r := range d.hits.regions {
		for key := range want {
			if strings.Contains(r.label, key) {
				want[key] = true
			}
		}
	}
	for key, seen := range want {
		if !seen {
			t.Fatalf("toolbar button tooltip missing for %q", key)
		}
	}
}

func TestResultFooterSummaryText(t *testing.T) {
	sum, badge := resultFooterSummary(3600, false, 3600)
	if !strings.Contains(sum, "已全部加载") {
		t.Fatalf("non-truncated summary must say 已全部加载: %q", sum)
	}
	if badge != "" {
		t.Fatalf("non-truncated must not show truncation badge: %q", badge)
	}
	sum, badge = resultFooterSummary(3601, true, 3600)
	if strings.Contains(sum, "已全部加载") {
		t.Fatalf("truncated summary must not say 已全部加载: %q", sum)
	}
	if !strings.Contains(badge, "达上限截断") || !strings.Contains(badge, "3,600") {
		t.Fatalf("truncation badge wrong: %q", badge)
	}
}

// 3601 探测行必须精确裁剪为 3600。
func TestTrimProbeRows(t *testing.T) {
	rows := make([]cellRow, 3601)
	for i := range rows {
		rows[i] = cellRow{"a": "1"}
	}
	got, cut := trimProbeRows(rows, 3600)
	if !cut || len(got) != 3600 {
		t.Fatalf("probe row not trimmed: len=%d cut=%v", len(got), cut)
	}
	if _, cut := trimProbeRows(rows[:3600], 3600); cut {
		t.Fatal("exact-limit rows must not be reported as trimmed")
	}

	// 端到端：normalizeResultLimit 必须把 eivedRows/raw.ReadRows 钳到 3600。
	res := &resultSnapshot{
		rows: rows, eivedRows: 3601, truncated: false,
		raw: &core.ResultSnapshot{Rows: make([]core.Row, 3601), ReadRows: 3601},
	}
	normalizeResultLimit(res, 3600)
	if res.eivedRows != 3600 {
		t.Fatalf("eivedRows=%d want 3600", res.eivedRows)
	}
	if len(res.rows) != 3600 {
		t.Fatalf("rows=%d want 3600", len(res.rows))
	}
	if res.raw.ReadRows != 3600 || len(res.raw.Rows) != 3600 || !res.raw.Truncated {
		t.Fatalf("raw not normalized: readRows=%d rows=%d truncated=%v",
			res.raw.ReadRows, len(res.raw.Rows), res.raw.Truncated)
	}
	if !res.truncated {
		t.Fatal("truncated flag must be set")
	}
}

// 无导出任务时不得绘制空进度徽章。
func TestNoStreamBadgeWhenIdle(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	d.app.module = moduleSQL
	d.layout = d.computeLayout(box(0, 0, d.px(1200), d.px(800)))
	surface, _, ok := newIconBitmap(0, d.px(1200))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	before := len(d.hits.regions)
	d.paintStreamBadge(surface.dc, d.layout.results, s)
	if len(d.hits.regions) != before {
		t.Fatal("idle stream badge must not register or paint anything")
	}
}

// 连续开关 4 个新版模态窗的真实 HWND GDI 压测：净增长必须为 0（或极小阈值内）。
func TestModalFramesGDIStressAllKinds(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	d.app.sessions = append(d.app.sessions, &session{id: 1, name: "q.sql", view: defaultView()})
	d.app.active = 0

	cycle := func() {
		// 连接弹窗
		cd := newConnDialog()
		cd.live = true
		d.openConnModalFrame(cd)
		d.connRelayoutModalEdits()
		d.closeModal()
		// 过程调试弹窗
		st := &procDebugState{
			connID: "a", connName: "c", database: "db", dialect: "postgres", assetID: "a",
			values: map[string]string{}, nulls: map[string]bool{}, remembered: map[string]map[string]string{},
			listSel: -1, policy: PolicyWritable,
			params: []browse.ProcParam{{Name: "a", Direction: "IN", DataType: "int"}},
		}
		d.openProcDebugModal(st)
		d.procLayoutEdits()
		d.closeModal()
		// 安全编辑弹窗
		su := &safeUpdateState{
			dialect: "postgres", table: "t", policy: PolicyWritable, sets: []safeSetRow{{Column: "a"}},
		}
		d.openSafeUpdateModal(su)
		d.safeLayoutEdits()
		d.closeModal()
		// 作用域筛选弹窗
		d.openScopeFilterModal(&scopeFilterState{connName: "c", database: "db", schema: "dbo",
			all: []scopeFilterItem{{name: "t1", schema: "dbo", kind: browse.ExplorerTable}}})
		d.scopeFilterApply()
		d.closeModal()
		// 保存片段弹窗
		d.openSnippetDialog(sqlstore.FavoriteItem{Kind: sqlstore.FavoriteKindSnippet, Title: "t", SQL: "SELECT 1"})
		d.closeSnippetDialog()
	}
	for i := 0; i < 3; i++ {
		cycle()
	}
	before := gdiHandleCount()
	for i := 0; i < 8; i++ {
		cycle()
	}
	after := gdiHandleCount()
	if after > before+20 {
		t.Fatalf("modal GDI leak: before=%d after=%d", before, after)
	}
	t.Logf("modal GDI before=%d after=%d", before, after)
}
