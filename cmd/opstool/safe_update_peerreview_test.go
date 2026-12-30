package main

// safe_update_peerreview_test.go · 联审 S1/S2 复现与回归。
//
// S1：预检防篡改失效（哈希未纳入 database/schema、执行前未同步编辑框、
// safeCanExec 未校验 busy、异步预检回包不校验哈希）与 safeEditSubclass
// 把 WM_CUT(0x0300) 当成 WM_CHAR 处理。
// S2：safe_update_live_windows.go 每次临时 New() 适配器导致连接池泄露。

import (
	"testing"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

// uintptrOfUTF16 把 Go 字符串转成 WM_SETTEXT 需要的 UTF-16 指针。
func uintptrOfUTF16(s string) uintptr {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return 0
	}
	return uintptr(unsafe.Pointer(p))
}

func safeUpdateFixtureState() *safeUpdateState {
	return &safeUpdateState{
		dialect: "postgres", database: "demo", schema: "public", table: "users",
		sets:   []safeSetRow{{Column: "name", Value: "x"}},
		where:  "id = 1",
		policy: PolicyWritable,
	}
}

func safeUpdateFixtureWindow(t *testing.T, st *safeUpdateState) *nativeWindow {
	t.Helper()
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.dpi = 96
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	d.modal = modalDialog{open: true, kind: modalSafeUpdate, safeUpdate: st, hwnd: d.hwnd}
	return d
}

// 预检通过后只改 header 之外的 database/schema（跨库同名表）必须让预检失效。
func TestSafeUpdatePrecheckHashCoversDatabaseAndSchema(t *testing.T) {
	st := safeUpdateFixtureState()
	d := safeUpdateFixtureWindow(t, st)
	// 模拟一次针对 (demo/public/users, id=1) 的预检。
	st.prechecked = true
	st.precheckCount = 1
	st.precheckHash = safeUpdateWhereHash(st.database, st.schema, st.table, st.where)
	if !d.safeCanExec() {
		t.Fatal("precheck with matching hash should allow exec")
	}
	// 切到另一个 schema 的同名表：哈希必须变化，预检作废。
	st.schema = "archive"
	if d.safeCanExec() {
		t.Fatal("schema change must invalidate precheck (hash must include schema)")
	}
	st.schema = "public"
	st.database = "demo2"
	if d.safeCanExec() {
		t.Fatal("database change must invalidate precheck (hash must include database)")
	}
}

// 执行入口必须校验 busy/precheckBusy，重复触发被拦截。
func TestSafeUpdateCanExecRejectsBusy(t *testing.T) {
	st := safeUpdateFixtureState()
	d := safeUpdateFixtureWindow(t, st)
	st.prechecked = true
	st.precheckCount = 1
	st.precheckHash = safeUpdateWhereHash(st.database, st.schema, st.table, st.where)

	st.busy = true
	if d.safeCanExec() {
		t.Fatal("busy state must not be exec-able")
	}
	st.busy = false
	st.precheckBusy = true
	if d.safeCanExec() {
		t.Fatal("precheckBusy state must not be exec-able")
	}
	st.precheckBusy = false
	if !d.safeCanExec() {
		t.Fatal("idle + prechecked should be exec-able")
	}
}

// 编辑框中改了 WHERE（未重新预检）必须拦截执行：safeRunExecute 先提交编辑再校验。
func TestSafeRunExecuteCommitsEditsBeforeGate(t *testing.T) {
	st := safeUpdateFixtureState()
	d := safeUpdateFixtureWindow(t, st)
	d.safeBuildEdits()
	defer d.safeDestroyEdits()
	st.prechecked = true
	st.precheckCount = 1
	st.precheckHash = safeUpdateWhereHash(st.database, st.schema, st.table, st.where)

	// 用户在 WHERE 框里改成命中更多行（未点预检）。
	for _, r := range safeEditsByModal[d.modal.hwnd] {
		if r.setIdx < 0 {
			wapi.SendMessageW(r.edit, 0x000C, 0, uintptrOfUTF16("1=1"))
		}
	}
	d.clearToast()
	d.safeRunExecute()
	if st.busy {
		t.Fatal("exec must be blocked after WHERE edit without re-precheck")
	}
	if st.where != "1=1" {
		t.Fatalf("safeRunExecute must commit edit text first, where=%q", st.where)
	}
	if st.prechecked {
		t.Fatal("precheck must be invalidated by the committed WHERE change")
	}
	if d.app.toast == "" {
		t.Fatal("blocked exec should toast a clear reason")
	}
}

// 预检飞行期间改动 WHERE，旧回包不得把 prechecked 置真。
func TestSafePrecheckStaleResponseDropped(t *testing.T) {
	st := safeUpdateFixtureState()
	_ = safeUpdateFixtureWindow(t, st)
	st.precheckBusy = true
	inflightHash := safeUpdateWhereHash(st.database, st.schema, st.table, st.where)
	// 飞行期间用户改了 WHERE 并触发了失效。
	st.where = "id = 2"
	st.prechecked = false
	st.precheckHash = ""
	// 旧回包到达：模拟回调内的哈希校验。
	if safePrecheckResponseFresh(st, inflightHash) {
		t.Fatal("stale precheck response must be rejected")
	}
	// 未改动时必须接受。
	st.where = "id = 1"
	if !safePrecheckResponseFresh(st, inflightHash) {
		t.Fatal("fresh precheck response should be accepted")
	}
}

// safeEditSubclass 必须把 WM_CUT 当"剪切"而不是 WM_CHAR；文本变更需刷新预览。
func TestSafeEditSubclassHandlesRealEditMessages(t *testing.T) {
	if safeEditMessageChangesText(0x0300) != true {
		t.Fatal("WM_CUT(0x0300) must be treated as a text-mutating message")
	}
	if safeEditMessageChangesText(0x0302) != true {
		t.Fatal("WM_PASTE(0x0302) must be treated as a text-mutating message")
	}
	if safeEditMessageChangesText(0x0303) != true {
		t.Fatal("WM_CLEAR(0x0303) must be treated as a text-mutating message")
	}
	if safeEditMessageChangesText(0x0102) != true {
		t.Fatal("WM_CHAR(0x0102) must be treated as a text-mutating message")
	}
	// 非文本类消息不应触发刷新（避免每帧无效重绘）。
	for _, msg := range []uintptr{0x000F /*WM_PAINT*/, 0x0113 /*WM_TIMER*/, 0x0100 /*WM_KEYDOWN*/} {
		if safeEditMessageChangesText(msg) {
			t.Fatalf("message 0x%04X should not trigger preview refresh", msg)
		}
	}
}
