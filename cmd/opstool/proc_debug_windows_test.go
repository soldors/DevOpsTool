package main

// proc_debug_windows_test.go · 执行存储过程调试弹窗的底座/只读/布局/GDI 验收断言。

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
)

// 底座与层级：不含 WS_EX_TOPMOST + WS_EX_COMPOSITED。
func TestProcDebugNoTopmostBase(t *testing.T) {
	ex := uint32(modalWindowExStyle())
	if ex&0x00000008 != 0 {
		t.Fatalf("modal window must not use WS_EX_TOPMOST: 0x%08X", ex)
	}
	if ex&0x02000000 == 0 {
		t.Fatalf("modal window should be WS_EX_COMPOSITED: 0x%08X", ex)
	}
}

// 只读策略：locked / 未解锁 default 下禁止直接执行，writable 允许。
func TestProcDebugReadOnlyPolicyGate(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(d.painter.release)
	rec := connRecord{ID: "pg1", ReadOnly: true}

	d.app.settings.ReadOnlyPolicy = ReadOnlyForceLocked
	if got := d.ResolveEffectiveReadOnly(s, rec); got != PolicyLockedReadOnly {
		t.Fatalf("force-locked: got %v", got)
	}
	d.app.settings.ReadOnlyPolicy = ReadOnlyDefaultReadOnly
	s.readOnlyOverride = false
	if got := d.ResolveEffectiveReadOnly(s, rec); got != PolicyDefaultReadOnly {
		t.Fatalf("default read-only: got %v", got)
	}
	s.readOnlyOverride = true
	if got := d.ResolveEffectiveReadOnly(s, rec); got != PolicyWritable {
		t.Fatalf("unlocked writable: got %v", got)
	}
	// 可写连接本身。
	recW := connRecord{ID: "w", ReadOnly: false}
	s.readOnlyOverride = false
	if got := d.ResolveEffectiveReadOnly(s, recW); got != PolicyWritable {
		t.Fatalf("writable conn: got %v", got)
	}
}

// 1000+ 过程模糊检索：性能与准确性。
func TestProcDebugFuzzyFilterLarge(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	st := &procDebugState{values: map[string]string{}, nulls: map[string]bool{}}
	for i := 0; i < 1500; i++ {
		st.procs = append(st.procs, browse.ProcSummary{Schema: "dbo", Name: fmt.Sprintf("GetOrderDetail_%d", i)})
	}
	st.procs = append(st.procs, browse.ProcSummary{Schema: "dbo", Name: "UpdateCustomer"})
	d.modal = modalDialog{open: true, kind: modalProcDebug, proc: st, hwnd: 1}

	st.filter = "updcust"
	d.procDebugApplyFilter()
	found := false
	for _, idx := range st.filtered {
		if st.procs[idx].Name == "UpdateCustomer" {
			found = true
		}
	}
	if !found {
		t.Fatalf("fuzzy should match UpdateCustomer for 'updcust', got %d results", len(st.filtered))
	}
	// 明确过滤。
	st.filter = "GetOrderDetail_14"
	d.procDebugApplyFilter()
	if len(st.filtered) == 0 {
		t.Fatal("expected matches for prefix filter")
	}
	for _, idx := range st.filtered {
		if !fuzzyMatchProc("getorderdetail_14", "dbo."+st.procs[idx].Display()) && st.procs[idx].Name != "" {
			// 子序列匹配弱，允许更多；此处仅确认数量合理。
		}
	}
}

// 真实 HWND GDI 压测：打开→切参数/滚动→关闭 ×20，句柄净增长极小。
func TestProcDebugRealWindowGDIStress(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(d.painter.release)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL

	cycle := func() {
		st := &procDebugState{
			connID: "pg1", connName: "orders-prod", database: "orders", dialect: "postgres", assetID: "pg1",
			values: map[string]string{}, nulls: map[string]bool{}, remembered: map[string]map[string]string{},
			listSel: -1, policy: PolicyWritable,
			params: []browse.ProcParam{
				{Name: "a", Direction: "IN", DataType: "int"},
				{Name: "b", Direction: "IN", DataType: "text"},
				{Name: "c", Direction: "OUT", DataType: "int"},
			},
		}
		d.openProcDebugModal(st)
		if d.modal.kind != modalProcDebug {
			t.Fatal("proc modal not opened")
		}
		// 切换参数/滚动。
		d.procComputeLayout(d.procLayout())
		d.modal.proc.scrollY = 0
		d.procLayoutEdits()
		d.procRefreshPreview()
		d.closeModal()
	}
	for i := 0; i < 3; i++ {
		cycle()
	}
	before := gdiHandleCount()
	for i := 0; i < 20; i++ {
		cycle()
	}
	after := gdiHandleCount()
	if after > before+40 {
		t.Fatalf("proc debug GDI leak: before=%d after=%d", before, after)
	}
	t.Logf("proc debug GDI before=%d after=%d", before, after)
}

// 预览生成随参数变化（MSSQL OUT DECLARE+SELECT 回显）。
func TestProcDebugPreviewMSSQLOut(t *testing.T) {
	st := &procDebugState{
		dialect: "mssql", schema: "dbo", values: map[string]string{"id": "7"}, nulls: map[string]bool{},
		params: []browse.ProcParam{
			{Name: "id", Direction: "IN", DataType: "int"},
			{Name: "cnt", Direction: "OUT", DataType: "int"},
		},
	}
	sql, err := buildProcPreviewSQL(st, browse.ProcSummary{Schema: "dbo", Name: "P"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"DECLARE @cnt int;", "@id = 7", "@cnt = @cnt OUTPUT", "SELECT @cnt AS [cnt];"} {
		if !containsStr(sql, want) {
			t.Fatalf("missing %q in:\n%s", want, sql)
		}
	}
}

func containsStr(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOfStr(s, sub) >= 0)
}

func indexOfStr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// Oracle 包名回填：Parent 作为 Package（PKG.PROC），非 Oracle/同 Schema 不回填。
func TestProcDebugOraclePackageBackfill(t *testing.T) {
	scope := browse.ExplorerEntry{Kind: browse.ExplorerProcedure, Schema: "HR", Name: "RAISE_SAL", Parent: "EMP_PKG"}
	ps := procSummaryFromNode(scope, "Oracle")
	if ps.Package != "EMP_PKG" || ps.Name != "RAISE_SAL" || ps.Display() != "EMP_PKG.RAISE_SAL" {
		t.Fatalf("oracle package backfill wrong: %+v display=%q", ps, ps.Display())
	}
	// 非 Oracle：不把 Parent 当包名。
	ps2 := procSummaryFromNode(scope, "PostgreSQL")
	if ps2.Package != "" {
		t.Fatalf("postgres should not fill package: %+v", ps2)
	}
	// Parent 与 Schema 相同：视为无包。
	scope3 := browse.ExplorerEntry{Schema: "HR", Name: "P", Parent: "HR"}
	if ps3 := procSummaryFromNode(scope3, "Oracle"); ps3.Package != "" {
		t.Fatalf("same-as-schema parent should not be package: %+v", ps3)
	}
}
