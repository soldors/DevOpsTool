package main

// safe_update_windows_test.go · 安全编辑弹窗的底座/状态机/GDI 验收断言。

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestSafeUpdateNoTopmostBase(t *testing.T) {
	ex := uint32(modalWindowExStyle())
	if ex&0x00000008 != 0 {
		t.Fatalf("must not use WS_EX_TOPMOST: 0x%08X", ex)
	}
	if ex&0x02000000 == 0 {
		t.Fatalf("should be WS_EX_COMPOSITED: 0x%08X", ex)
	}
}

// WHERE 改动触发预检哈希失效。
func TestSafeUpdatePrecheckInvalidation(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	st := &safeUpdateState{
		dialect: "postgres", schema: "public", table: "users",
		sets:   []safeSetRow{{Column: "name", Value: "x"}},
		where:  "id = 1",
		policy: PolicyWritable,
	}
	d.modal = modalDialog{open: true, kind: modalSafeUpdate, safeUpdate: st, hwnd: 1}
	// 模拟一次成功的预检。
	st.prechecked = true
	st.precheckCount = 3
	st.precheckHash = safeUpdateWhereHash(st.database, st.schema, st.table, st.where)
	if !d.safeCanExec() {
		t.Fatal("should be exec-able after precheck")
	}
	// 改动 WHERE -> 失效。
	st.where = "id = 2"
	d.safeRefreshPreview()
	if st.prechecked {
		t.Fatal("precheck should be invalidated after WHERE change")
	}
	if d.safeCanExec() {
		t.Fatal("must not be exec-able after WHERE change until re-precheck")
	}
}

// 只读策略禁直连执行。
func TestSafeUpdateReadOnlyBlocksExec(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	for _, policy := range []EffectiveReadOnlyPolicy{PolicyLockedReadOnly, PolicyDefaultReadOnly} {
		st := &safeUpdateState{
			dialect: "postgres", table: "t", where: "id=1", policy: policy,
			sets:       []safeSetRow{{Column: "a", Value: "1"}},
			prechecked: true, precheckCount: 1, precheckHash: safeUpdateWhereHash("", "", "t", "id=1"),
		}
		d.modal = modalDialog{open: true, kind: modalSafeUpdate, safeUpdate: st, hwnd: 1}
		if st.safePolicyBlocked() == false {
			t.Fatalf("policy %v should be blocked", policy)
		}
		if d.safeCanExec() {
			t.Fatalf("policy %v must not allow direct exec", policy)
		}
	}
}

// 真实 HWND GDI 压测：打开→增删 SET 行并滚动→关闭 ×20，净增长极小。
func TestSafeUpdateRealWindowGDIStress(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL

	cycle := func() {
		st := &safeUpdateState{
			connID: "pg1", connName: "orders-prod", database: "orders", schema: "public",
			table: "users", dialect: "postgres", assetID: "pg1", policy: PolicyWritable,
			sets: []safeSetRow{{Column: "name"}, {Column: "age"}},
			columns: []browse.ColumnDetail{
				{ColumnInfo: coreCol("id", "int")}, {ColumnInfo: coreCol("name", "text")},
				{ColumnInfo: coreCol("age", "int")}, {ColumnInfo: coreCol("note", "text")},
			},
		}
		d.openSafeUpdateModal(st)
		if d.modal.kind != modalSafeUpdate {
			t.Fatal("safe update modal not opened")
		}
		// 增删 SET 行并滚动。
		st.sets = append(st.sets, safeSetRow{Column: "note"})
		d.safeRebuildEdits()
		st.scrollY = 40
		d.safeLayoutEdits()
		d.safeRefreshPreview()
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
		t.Fatalf("safe update GDI leak: before=%d after=%d", before, after)
	}
	t.Logf("safe update GDI before=%d after=%d", before, after)
}

type coreColumnInfo = core.ColumnInfo

func coreCol(name, typ string) core.ColumnInfo {
	return core.ColumnInfo{Name: name, TypeName: typ}
}
