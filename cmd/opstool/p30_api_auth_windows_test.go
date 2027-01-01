package main

// p30_api_auth_windows_test.go：P30 API 认证弹窗迁移专项回归。
// 覆盖真实 owned HWND 下的组合期 Enter/Esc 守卫、双向 Tab、保存失败保留
// 草稿与错误焦点、96→144→192→96 DPI 往返与双主题下的草稿/焦点/底部按钮。

import (
	"runtime"
	"sort"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/twgh/xcgui/wapi"
)

// p30EditsByClientY 返回弹窗原生 EDIT，按客户区 Y 升序（视觉行序）。
func p30EditsByClientY(t *testing.T, d *nativeWindow) []uintptr {
	t.Helper()
	h := snapshotOwnedModal(t, d)
	edits := p19OwnedModalEdits(t, d)
	type row struct {
		h   uintptr
		y   int32
		seq int
	}
	rows := make([]row, 0, len(edits))
	for i, e := range edits {
		_, y, _, hh := p19ControlRect(e, h)
		rows = append(rows, row{h: e, y: y + hh/2, seq: i})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].y != rows[j].y {
			return rows[i].y < rows[j].y
		}
		return rows[i].seq < rows[j].seq
	})
	out := make([]uintptr, len(rows))
	for i, r := range rows {
		out[i] = r.h
	}
	return out
}

func TestP30ApiAuthIMECompositionGuardsEnterEscAndTab(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d)
	defer d.closeModal()
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleAPI
	d.authProv = newMockAuthProvider()
	a := &d.app.api

	apiAuthOpenReal(t, d, "none", "")
	d.apiAuthSetDraftStyle("basic")
	st := apiAuthDrawFrame(t, d)
	edits := p30EditsByClientY(t, d)
	if len(edits) != 3 {
		t.Fatalf("basic edits=%d want 3 (ref,user,secret)", len(edits))
	}
	ref, user, secret := edits[0], edits[1], edits[2]

	// 双向 Tab：引用 → 用户名 → 秘密；Shift+Tab 反向。
	wapi.SetFocus(ref)
	p19SendKey(ref, 0x09, 0)
	if p19FocusWindow() != user {
		t.Fatalf("Tab from ref landed on %#x want user %#x", p19FocusWindow(), user)
	}
	p19SetShiftState(true)
	p19SendKey(user, 0x09, 1)
	p19SetShiftState(false)
	if p19FocusWindow() != ref {
		t.Fatalf("Shift+Tab from user landed on %#x want ref %#x", p19FocusWindow(), ref)
	}
	p19SendKey(ref, 0x09, 0)
	p19SendKey(user, 0x09, 0)
	if p19FocusWindow() != secret {
		t.Fatalf("Tab from user landed on %#x want secret %#x", p19FocusWindow(), secret)
	}

	// 组合期：Enter 不提交、首个 Esc 只取消组合不关窗。
	wapi.SetFocus(secret)
	p19SetEditText(ref, "ime-gateway")
	p19SetEditText(user, "ime-ops")
	apiAuthDrawFrame(t, d)
	wapi.SendMessageW(secret, 0x10d, 0, 0) // WM_IME_STARTCOMPOSITION
	wapi.SendMessageW(secret, 0x10f, 0, 8) // GCS_COMPSTR
	p19SetEditText(secret, "pin")
	apiAuthDrawFrame(t, d)
	if a.authDraftKey != "" || a.authDraftRef != "ime-gateway" {
		t.Fatalf("pre-edit text leaked into draft: key=%q ref=%q", a.authDraftKey, a.authDraftRef)
	}
	p19SendKey(secret, vkReturn, 1)
	if !d.modal.open {
		t.Fatal("composition Enter must not submit")
	}
	if a.credRef == "cred://api/ime-gateway" {
		t.Fatal("composition Enter committed the draft")
	}
	p19SendKey(secret, 27, 0) // 组合中的首个 Esc：取消组合
	apiAuthDrawFrame(t, d)
	if !d.modal.open {
		t.Fatal("composition Esc must not close the modal")
	}
	if a.authDraftKey != "" {
		t.Fatalf("cancelled composition leaked into draft: %q", a.authDraftKey)
	}

	// 组合正常完成：结果发布为已提交文本；随后 Enter 才提交。
	wapi.SendMessageW(secret, 0x10d, 0, 0)
	wapi.SendMessageW(secret, 0x10f, 0, 8)
	p19SetEditText(secret, "tok")
	wapi.SendMessageW(secret, 0x10f, 0, 0x800)
	p19SetEditText(secret, "令牌")
	wapi.SendMessageW(secret, 0x10e, 0, 0) // WM_IME_ENDCOMPOSITION
	apiAuthDrawFrame(t, d)
	if a.authDraftKey != "令牌" {
		t.Fatalf("composition result not published: %q", a.authDraftKey)
	}
	st = apiAuthDrawFrame(t, d)
	clickOwnedModal(t, d, st.saveRect)
	if d.modal.open || a.credRef != "cred://api/ime-gateway" {
		t.Fatalf("commit after composition failed: open=%v credRef=%q err=%q", d.modal.open, a.credRef, a.authErr)
	}
}

func TestP30ApiAuthSaveFailureKeepsDraftAndErrorFocus(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d)
	defer d.closeModal()
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleAPI
	prov := newMockAuthProvider()
	prov.failPut = true
	d.authProv = prov
	a := &d.app.api

	st := apiAuthOpenReal(t, d, "none", "")
	d.apiAuthSetDraftStyle("bearer")
	st = apiAuthDrawFrame(t, d)
	edits := p19OwnedModalEdits(t, d)
	if len(edits) != 2 {
		t.Fatalf("bearer edits=%d want 2", len(edits))
	}
	p19SetEditText(edits[0], "fail-gateway")
	p19SetEditText(edits[1], "tok-secret")
	st = apiAuthDrawFrame(t, d)
	clickOwnedModal(t, d, st.saveRect)
	st = apiAuthDrawFrame(t, d)
	if !d.modal.open {
		t.Fatal("failed save must keep the modal open")
	}
	if a.authErr == "" {
		t.Fatal("failed save must surface an inline error")
	}
	if a.authDraftRef != "fail-gateway" || a.authDraftKey != "tok-secret" {
		t.Fatalf("failed save did not keep the raw draft: ref=%q key=%q", a.authDraftRef, a.authDraftKey)
	}
	if a.credRef != "" {
		t.Fatalf("failed save changed the binding: %q", a.credRef)
	}
	if st.errRect.Right <= st.errRect.Left {
		t.Fatal("error bar not laid out after failed save")
	}
	if got := p19OwnedModalEdits(t, d); len(got) != 2 {
		t.Fatalf("edits unmounted after failed save: %d", len(got))
	}
	// 修复存储后再次保存：草稿仍在，成功提交并关闭。
	prov.failPut = false
	clickOwnedModal(t, d, st.saveRect)
	if d.modal.open || a.credRef != "cred://api/fail-gateway" {
		t.Fatalf("retry after storage recovery failed: open=%v credRef=%q err=%q", d.modal.open, a.credRef, a.authErr)
	}
}

func TestP30ApiAuthDPITripDraftFocusButtonsAndThemes(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d)
	defer d.closeModal()
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleAPI
	d.authProv = newMockAuthProvider()
	a := &d.app.api

	trip := func(dark bool) {
		t.Helper()
		d.app.theme.dark = dark
		a.authStyle, a.credRef = "bearer", ""
		apiAuthOpenReal(t, d, "bearer", "")
		st := apiAuthDrawFrame(t, d)
		edits := p19OwnedModalEdits(t, d)
		if len(edits) != 2 {
			t.Fatalf("dark=%v bearer edits=%d want 2", dark, len(edits))
		}
		p19SetEditText(edits[0], "dpi-keep")
		p19SetEditText(edits[1], "tok-dpi")
		apiAuthDrawFrame(t, d)
		h := snapshotOwnedModal(t, d)
		for _, dpi := range []int32{96, 144, 192, 96} {
			wapi.SendMessageW(h, 0x02E0, uintptr(dpi), 0) // 合成 WM_DPICHANGED
			st = apiAuthDrawFrame(t, d)
			b := gfx.Rect{Right: st.saveRect.Right, Bottom: st.saveRect.Bottom}
			if st.saveRect.Right <= st.saveRect.Left || st.saveRect.Bottom <= st.saveRect.Top {
				t.Fatalf("dark=%v dpi=%d save button missing: %+v", dark, dpi, st.saveRect)
			}
			if st.cancelRect.Right <= st.cancelRect.Left {
				t.Fatalf("dark=%v dpi=%d cancel button missing", dark, dpi)
			}
			if st.refShell.Right <= st.refShell.Left || st.secretShell.Right <= st.secretShell.Left {
				t.Fatalf("dark=%v dpi=%d field shells missing", dark, dpi)
			}
			if st.refShell.Bottom > st.secretShell.Top {
				t.Fatalf("dark=%v dpi=%d rows overlap at bounds %+v", dark, dpi, b)
			}
			if a.authDraftRef != "dpi-keep" || a.authDraftKey != "tok-dpi" {
				t.Fatalf("dark=%v dpi=%d draft lost: ref=%q key=%q", dark, dpi, a.authDraftRef, a.authDraftKey)
			}
			if len(p19OwnedModalEdits(t, d)) != 2 {
				t.Fatalf("dark=%v dpi=%d native edits unmounted", dark, dpi)
			}
		}
		// 焦点仍在秘密框：DPI 往返后 Enter 直接提交。
		st = apiAuthDrawFrame(t, d)
		edits = p30EditsByClientY(t, d)
		if len(edits) != 2 {
			t.Fatalf("dark=%v edits=%d want 2 after DPI trip", dark, len(edits))
		}
		wapi.SetFocus(edits[1])
		p19SendKey(edits[1], vkReturn, 1)
		if d.modal.open || a.credRef != "cred://api/dpi-keep" {
			t.Fatalf("dark=%v Enter after DPI trip failed: open=%v credRef=%q err=%q", dark, d.modal.open, a.credRef, a.authErr)
		}
	}
	trip(false)
	d.closeModal()
	trip(true)
	d.closeModal()
}

func TestP30AuthRejectsChangedOrRemovedTarget(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := uiGateWindow(96, false)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleAPI
	defer p17ReleaseWindowGDI(d)
	defer d.closeModal()
	prov := newMockAuthProvider()
	d.authProv = prov
	a := &d.app.api
	for _, removed := range []bool{false, true} {
		st := apiAuthOpenReal(t, d, "bearer", "")
		st.ref.Value = "local-fixture"
		st.secret.Value = "synthetic"
		if removed {
			a.collections = nil
			a.viewID++
		} else {
			a.viewID++
			a.authStyle = "basic"
			a.credRef = "cred://api/other"
		}
		style, ref := a.authStyle, a.credRef
		if d.commitAuthDraft() || len(prov.entries) != 0 {
			t.Error("stale draft was committed")
		}
		d.closeModal()
		if a.authStyle != style || a.credRef != ref {
			t.Error("close changed current request binding")
		}
		if st.secret.Value != "" || st.user.Value != "" || a.authDraftKey != "" {
			t.Error("closed dialog retained draft")
		}
	}
}
