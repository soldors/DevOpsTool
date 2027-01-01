package main

// api_auth_modal_windows_test.go：API 认证设置弹窗回归。
// P30 起弹窗本体为 WinUI owned 视图（winui_api_auth_windows.go）：
// 布局断言走 apiAuthLayoutFor 真源，交互断言走真实 owned HWND
// （snapshotOwnedModal / clickOwnedModal / p19 辅助），验收意图与否定断言不变。

import (
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

func TestAPIAuthDraftSwitchAllowsTypingAndPaste(t *testing.T) {
	d := apiBugfixWindow(t)
	a := &d.app.api
	a.authStyle = "none"
	a.authDraftStyle = ""
	d.openAuthModal()
	if a.authDraftStyle != "none" {
		t.Fatalf("open draft style=%q want none", a.authDraftStyle)
	}
	d.apiAuthSetDraftStyle("bearer")
	if a.authDraftStyle != "bearer" || a.authStyle != "none" {
		t.Fatalf("switch draft=%q saved=%q want bearer/none", a.authDraftStyle, a.authStyle)
	}
	a.authField = 1
	a.authDraftKey = ""
	d.appendAuthDraft("tok")
	if a.authDraftKey != "tok" {
		t.Fatalf("appendAuthDraft after none→bearer dropped input: %q", a.authDraftKey)
	}
	old := clipboardTextReader
	defer func() { clipboardTextReader = old }()
	clipboardTextReader = func(uintptr) string { return "pasted-token" }
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 10, 10), act("api-auth-field", "", 1), "秘密值")
	d.focusIndex = 0
	if !d.onChar(0x16) {
		t.Fatal("clipboard paste after none→bearer was not consumed")
	}
	if a.authDraftKey != "tokpasted-token" {
		t.Fatalf("paste draft key=%q want tokpasted-token", a.authDraftKey)
	}
}

func TestAPIAuthFailedSaveKeepsRequestBinding(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState(), authProv: newMockAuthProvider()}
	a := &d.app.api
	a.authStyle, a.credRef = "bearer", "cred://api/original"
	d.openAuthModal()
	d.apiAuthSetDraftStyle("basic")
	a.authDraftRef, a.authDraftKey, a.authDraftUser = "new", "test", "invalid:name"
	if d.commitAuthDraft() || a.authErr == "" || a.authStyle != "bearer" || a.credRef != "cred://api/original" || a.authDraftStyle != "basic" {
		t.Fatal("failed save must retain the draft and leave the request binding unchanged")
	}
}

func TestAPIAuthShortNameNormalizedToAPIScope(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState(), authProv: newMockAuthProvider()}
	a := &d.app.api
	a.authStyle = "none"
	d.openAuthModal()
	d.apiAuthSetDraftStyle("bearer")
	a.authDraftRef = "his-gateway"
	a.authDraftKey = "tok-1"
	if got := authDraftStateKind(a); got != "new" {
		t.Fatalf("draft state before save=%q want new", got)
	}
	if !d.commitAuthDraft() {
		t.Fatalf("commit short-name credential failed: %s", a.authErr)
	}
	if a.credRef != "cred://api/his-gateway" {
		t.Fatalf("credRef=%q want cred://api/his-gateway", a.credRef)
	}
	found := false
	for _, r := range a.authRefs {
		if r.ref == "cred://api/his-gateway" {
			found = true
		}
	}
	if !found {
		t.Fatal("normalized API credential missing from refreshAuthRefs list")
	}
	if authStateKind(a) != "referenced" {
		t.Fatalf("authStateKind=%q want referenced", authStateKind(a))
	}
	if got := authDraftStateKind(a); got != "referenced" {
		t.Fatalf("authDraftStateKind after save=%q want referenced", got)
	}

	d.openAuthModal()
	a.authDraftRef = "cred://ssh/x"
	a.authDraftKey = "tok-2"
	if d.commitAuthDraft() {
		t.Fatal("cred://ssh/x must be rejected")
	}
	if !strings.Contains(a.authErr, "cred://api/") {
		t.Fatalf("cross-namespace error=%q must mention cred://api/", a.authErr)
	}
	if a.credRef != "cred://api/his-gateway" {
		t.Fatalf("failed cross-namespace commit changed binding: %q", a.credRef)
	}
}

func gfxRectInside(outer, r gfx.Rect) bool {
	return r.Left >= outer.Left && r.Right <= outer.Right && r.Top >= outer.Top && r.Bottom <= outer.Bottom
}

func gfxRectOverlap(a, b gfx.Rect) gfx.Rect {
	r := gfx.Rect{Left: max(a.Left, b.Left), Top: max(a.Top, b.Top), Right: min(a.Right, b.Right), Bottom: min(a.Bottom, b.Bottom)}
	if r.Right > r.Left && r.Bottom > r.Top {
		return r
	}
	return gfx.Rect{}
}

func TestAPIAuthBasicFieldsNeverOverlap(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		d := uiGateWindow(dpi, false)
		b := dialogBox(0, 0, d.px(apiAuthModalWidth), d.px(apiAuthModalHeight))
		for _, style := range []string{"none", "bearer", "apikey", "basic"} {
			l := apiAuthLayoutFor(b, d.px, style)
			if l.seg.Right <= l.seg.Left || l.hint.Right <= l.hint.Left ||
				l.saveRect.Right <= l.saveRect.Left || l.cancelRect.Right <= l.cancelRect.Left ||
				l.body.Right <= l.body.Left || l.body.Bottom <= l.body.Top {
				t.Fatalf("dpi %d style %s core layout missing: %+v", dpi, style, l)
			}
			for _, r := range []gfx.Rect{l.seg, l.hint, l.saveRect, l.cancelRect} {
				if !gfxRectInside(b, r) {
					t.Fatalf("dpi %d style %s rect outside window: %+v", dpi, style, r)
				}
			}
			if l.saveRect.Left < l.cancelRect.Right {
				t.Fatalf("dpi %d style %s save/cancel overlap", dpi, style)
			}
			if !isProtectedAuthStyle(style) {
				if l.emptyCard.Right <= l.emptyCard.Left || !gfxRectInside(l.body, l.emptyCard) {
					t.Fatalf("dpi %d style %s empty card outside body: %+v", dpi, style, l.emptyCard)
				}
				continue
			}
			shells := []gfx.Rect{l.refShell, l.secretShell}
			if style == "basic" {
				shells = []gfx.Rect{l.refShell, l.userShell, l.secretShell}
			}
			for i := range shells {
				s := shells[i]
				if s.Right <= s.Left || s.Bottom <= s.Top {
					t.Fatalf("dpi %d style %s shell %d missing: %+v", dpi, style, i, s)
				}
				if !gfxRectInside(l.body, s) {
					t.Fatalf("dpi %d style %s shell %d outside body: %+v body=%+v", dpi, style, i, s, l.body)
				}
				for j := i + 1; j < len(shells); j++ {
					if r := gfxRectOverlap(s, shells[j]); r.Right > r.Left {
						t.Fatalf("dpi %d style %s shells %d/%d overlap: %+v", dpi, style, i, j, r)
					}
				}
			}
			if !(shells[0].Bottom <= shells[len(shells)-1].Top) {
				t.Fatalf("dpi %d style %s rows not vertically ordered", dpi, style)
			}
			if l.eye.Right <= l.eye.Left || !gfxRectInside(l.secretShell, l.eye) {
				t.Fatalf("dpi %d style %s eye outside secret shell: %+v", dpi, style, l.eye)
			}
			if l.listArea.Bottom <= l.listArea.Top || !gfxRectInside(l.body, l.listArea) {
				t.Fatalf("dpi %d style %s list area outside body: %+v", dpi, style, l.listArea)
			}
		}
		d.painter.release()
	}
}

func countNativeEditsUnder(parent uintptr) int {
	proc := windows.NewLazySystemDLL("user32.dll").NewProc("FindWindowExW")
	cls, _ := windows.UTF16PtrFromString("EDIT")
	n, after := 0, uintptr(0)
	for {
		h, _, _ := proc.Call(parent, after, uintptr(unsafe.Pointer(cls)), 0)
		if h == 0 {
			break
		}
		n++
		after = h
	}
	return n
}

func apiAuthDrawFrame(t *testing.T, d *nativeWindow) *apiAuthModalState {
	t.Helper()
	w := d.modal.winuiWin
	if w == nil {
		t.Fatal("auth modal window missing")
	}
	if w.Snapshot() == nil {
		t.Fatal("auth modal snapshot failed")
	}
	st := d.modal.apiAuth
	if st == nil {
		t.Fatal("auth modal state missing")
	}
	return st
}

// p30ModalPx 以弹窗自身 DPI 换算逻辑像素（owned WinUI 弹窗随系统 DPI 缩放，
// 与夹具窗口的 d.px 逻辑 DPI 无关）。
func p30ModalPx(d *nativeWindow) func(int32) int32 {
	dpi := d.modal.winuiWin.DPI()
	return func(n int32) int32 { return (n*dpi + 48) / 96 }
}

func apiAuthOpenReal(t *testing.T, d *nativeWindow, style, credRef string) *apiAuthModalState {
	t.Helper()
	a := &d.app.api
	a.authStyle, a.credRef = style, credRef
	d.openAuthModal()
	if !d.modal.open || d.modal.kind != modalAPIAuth || d.modal.apiAuth == nil || d.modal.winuiWin == nil {
		t.Fatalf("modalAPIAuth did not open: %+v", d.modal)
	}
	return apiAuthDrawFrame(t, d)
}

func TestAPIAuthRealWindowLifecycleAndGDINoLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := uiGateWindow(96, false)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleAPI
	d.authProv = newMockAuthProvider()
	_ = d.authProv.Put("cred://api/existing", "apiKey", map[string]string{"apiKey": "stored"})
	defer p17ReleaseWindowGDI(d)
	defer d.closeModal()

	allEdits := map[uintptr]bool{}
	cycle := func() {
		st := apiAuthOpenReal(t, d, "bearer", "cred://api/existing")
		a := &d.app.api
		draw := func() *apiAuthModalState { return apiAuthDrawFrame(t, d) }
		if st.seg.Right <= st.seg.Left || st.body.Right <= st.body.Left {
			t.Fatalf("auth layout missing: seg=%+v body=%+v", st.seg, st.body)
		}
		// bearer：引用 + 秘密两个输入框；控件文本单向同步回草稿。
		first := p19OwnedModalEdits(t, d)
		if len(first) != 2 {
			t.Fatalf("bearer edits=%d want 2", len(first))
		}
		for _, e := range first {
			allEdits[e] = true
		}
		p19SetEditText(first[0], "cred://api/typed")
		draw()
		if a.authDraftRef != "cred://api/typed" {
			t.Fatalf("native EDIT -> draft sync missed: %q", a.authDraftRef)
		}
		for _, style := range []string{"none", "bearer", "basic", "apikey"} {
			d.apiAuthSetDraftStyle(style)
			st = draw()
			edits := p19OwnedModalEdits(t, d)
			for _, e := range edits {
				allEdits[e] = true
			}
			switch style {
			case "none":
				if len(edits) != 0 {
					t.Fatal("none mode must not create native edits")
				}
			case "bearer", "apikey":
				if len(edits) != 2 {
					t.Fatalf("%s edits=%d want ref+secret", style, len(edits))
				}
			case "basic":
				if len(edits) != 3 {
					t.Fatalf("basic edits=%d want ref+user+secret", len(edits))
				}
			}
		}
		// apikey 当前生效：秘密框严格遮蔽；点眼睛切换显隐且文本保留。
		st = draw()
		edits := p19OwnedModalEdits(t, d)
		const emGetPasswordChar = 0x00D2
		var secret uintptr
		for _, e := range edits {
			if wapi.SendMessageW(e, emGetPasswordChar, 0, 0) != 0 {
				secret = e
				break
			}
		}
		if secret == 0 {
			t.Fatal("masked secret edit missing")
		}
		clickOwnedModal(t, d, st.eye)
		draw()
		if !st.pwVisible || wapi.SendMessageW(secret, emGetPasswordChar, 0, 0) != 0 {
			t.Fatal("eye click did not reveal password")
		}
		clickOwnedModal(t, d, st.eye)
		draw()
		if st.pwVisible || wapi.SendMessageW(secret, emGetPasswordChar, 0, 0) != 0 {
			t.Fatal("eye click did not re-mask password")
		}
		d.apiAuthSetDraftStyle("none")
		draw()
		// Esc 关闭：销毁回调回滚草稿并还原请求绑定。
		h := snapshotOwnedModal(t, d)
		wapi.SendMessageW(h, wapi.WM_KEYDOWN, 27, 0)
		if d.modal.open || d.modal.winuiWin != nil || d.app.api.authModal {
			t.Fatal("auth modal did not close cleanly")
		}
		if d.app.api.authStyle != "bearer" || d.app.api.credRef != "cred://api/existing" ||
			d.app.api.authDraftRef != "cred://api/existing" || d.app.api.authDraftStyle != "bearer" || d.app.api.authField != 0 {
			t.Fatalf("cancel did not fully roll back draft: style=%q ref=%q draftRef=%q draftStyle=%q field=%d",
				d.app.api.authStyle, d.app.api.credRef, d.app.api.authDraftRef, d.app.api.authDraftStyle, d.app.api.authField)
		}
	}

	warmAPIEditCycles(cycle)
	runtime.GC()
	before := gdiHandleCount()
	for i := 0; i < 5; i++ {
		cycle()
	}
	runtime.GC()
	after := gdiHandleCount()
	if after > before {
		t.Fatalf("API auth modal GDI leak: before=%d after=%d", before, after)
	}
	if n := countNativeEditsUnder(parent); n != 0 {
		t.Fatalf("native EDIT children left after close: %d", n)
	}
	for h := range allEdits {
		if wapi.IsWindow(h) {
			t.Fatalf("native EDIT %#x still alive after close", h)
		}
	}
	t.Logf("API auth modal 5 rounds: GDI before=%d after=%d, edits=%d", before, after, len(allEdits))
}

func TestAPIAuthModalSyncsBeforeEnterAndSaveClick(t *testing.T) {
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

	// 保存按钮点击：未失焦也要先吸取控件真值再提交。
	st := apiAuthOpenReal(t, d, "none", "")
	d.apiAuthSetDraftStyle("bearer")
	st = apiAuthDrawFrame(t, d)
	edits := p19OwnedModalEdits(t, d)
	if len(edits) != 2 {
		t.Fatal("bearer modal edits missing")
	}
	p19SetEditText(edits[0], "his-gateway")
	p19SetEditText(edits[1], "tok-save")
	st = apiAuthDrawFrame(t, d)
	clickOwnedModal(t, d, st.saveRect)
	if a.credRef != "cred://api/his-gateway" || a.authStyle != "bearer" || d.modal.open {
		t.Fatalf("save click without blur did not bind: ref=%q style=%q modal=%v", a.credRef, a.authStyle, d.modal.open)
	}

	// Enter 提交：秘密框聚焦时 Enter 走 Submit 命令。
	a.authStyle, a.credRef = "none", ""
	st = apiAuthOpenReal(t, d, "none", "")
	d.apiAuthSetDraftStyle("bearer")
	st = apiAuthDrawFrame(t, d)
	edits = p19OwnedModalEdits(t, d)
	if len(edits) != 2 {
		t.Fatal("second bearer modal edits missing")
	}
	p19SetEditText(edits[0], "enter-ref")
	p19SetEditText(edits[1], "tok-enter")
	st = apiAuthDrawFrame(t, d)
	p19SendKey(edits[1], vkReturn, 1)
	if a.credRef != "cred://api/enter-ref" || a.authStyle != "bearer" || d.modal.open {
		t.Fatalf("Enter without blur did not bind: ref=%q style=%q modal=%v err=%q", a.credRef, a.authStyle, d.modal.open, a.authErr)
	}
}

func TestAPIAuthDeleteRefRequiresTwoStepConfirmAndCountsUsage(t *testing.T) {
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
	const ref = "cred://api/shared"
	if err := d.authProv.Put(ref, "apikey", map[string]string{"apiKey": "secret"}); err != nil {
		t.Fatal(err)
	}
	a.authStyle, a.credRef, a.authDraftStyle = "bearer", ref, "bearer"
	a.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{{id: "r1", name: "请求", credRef: ref}}}}
	a.environments = []apiEnvironment{{id: "e1", name: "环境", vars: []apiVar{{key: "token", secret: true, credRef: ref}}}}
	st := apiAuthOpenReal(t, d, "bearer", ref)
	if len(st.deleteRects) == 0 || len(st.deleteRefs) == 0 || st.deleteRefs[0] != ref {
		t.Fatalf("delete hit not laid out: rects=%d refs=%v", len(st.deleteRects), st.deleteRefs)
	}
	if got := st.deleteRects[0].Right - st.deleteRects[0].Left; got != p30ModalPx(d)(20) {
		t.Fatalf("initial delete hit width=%d want %d", got, p30ModalPx(d)(20))
	}
	if got := d.apiAuthRefUsageCount(ref); got != 2 {
		t.Fatalf("apiAuthRefUsageCount=%d want 2 (one request + one env var)", got)
	}
	clickOwnedModal(t, d, st.deleteRects[0])
	if st.confirmDeleteRef != ref {
		t.Fatalf("first click confirmDeleteRef=%q want %q", st.confirmDeleteRef, ref)
	}
	if !strings.Contains(d.apiAuthDeleteConfirmHint(ref), "2") {
		t.Fatalf("confirm hint missing reference count: %q", d.apiAuthDeleteConfirmHint(ref))
	}
	if d.apiAuthRefUsageCount(ref) != 2 {
		t.Fatal("first click must not delete credential")
	}
	found := false
	for _, r := range d.authProv.List() {
		if string(r.Ref) == ref {
			found = true
		}
	}
	if !found {
		t.Fatal("first click removed the credential from provider")
	}

	// 确认态重绘：热区应拓宽为 56px 胶囊按钮，且不改变确认对象。
	st = apiAuthDrawFrame(t, d)
	if got := st.deleteRects[0].Right - st.deleteRects[0].Left; got != p30ModalPx(d)(56) {
		t.Fatalf("confirm delete hit width=%d want %d", got, p30ModalPx(d)(56))
	}
	clickOwnedModal(t, d, st.deleteRects[0])
	if st.confirmDeleteRef != "" {
		t.Fatalf("confirmDeleteRef not cleared after confirm: %q", st.confirmDeleteRef)
	}
	for _, r := range d.authProv.List() {
		if string(r.Ref) == ref {
			t.Fatal("credential survived confirmed delete")
		}
	}
	if a.credRef != "" {
		t.Fatalf("deleting bound credential left credRef=%q", a.credRef)
	}
}
