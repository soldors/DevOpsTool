package main

import (
	"runtime"
	"strings"
	"testing"
	"unsafe"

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

func TestAPIAuthBasicFieldsNeverOverlap(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		d := uiGateWindow(dpi, false)
		d.modal = modalDialog{open: true, kind: modalAPIAuth, width: d.px(apiAuthModalWidth), height: d.px(apiAuthModalHeight)}
		d.app.api.authDraftStyle = "basic"
		l := d.apiAuthModalLayout()
		if l.refShell.Right <= l.refShell.Left || l.userShell.Right <= l.userShell.Left || l.secretShell.Right <= l.secretShell.Left {
			t.Fatalf("dpi %d shells missing: %+v %+v %+v", dpi, l.refShell, l.userShell, l.secretShell)
		}
		if l.refEditRect.Right <= l.refEditRect.Left || l.userEditRect.Right <= l.userEditRect.Left || l.secretEditRect.Right <= l.secretEditRect.Left {
			t.Fatalf("dpi %d native edit rects missing: %+v %+v %+v", dpi, l.refEditRect, l.userEditRect, l.secretEditRect)
		}
		shells := []wapi.RECT{l.refShell, l.userShell, l.secretShell}
		edits := []wapi.RECT{l.refEditRect, l.userEditRect, l.secretEditRect}
		for i := range shells {
			if !inside(l.body, shells[i].Left+1, shells[i].Top+1) || shells[i].Right > l.body.Right || shells[i].Bottom > l.body.Bottom {
				t.Fatalf("dpi %d shell %d outside viewport: %+v body=%+v", dpi, i, shells[i], l.body)
			}
			if edits[i].Left < shells[i].Left || edits[i].Right > shells[i].Right || edits[i].Top < shells[i].Top || edits[i].Bottom > shells[i].Bottom {
				t.Fatalf("dpi %d edit %d outside own shell: %+v %+v", dpi, i, edits[i], shells[i])
			}
			for j := i + 1; j < len(shells); j++ {
				if r := intersectRect(shells[i], shells[j]); r.Right > r.Left && r.Bottom > r.Top {
					t.Fatalf("dpi %d shells overlap: %+v %+v -> %+v", dpi, shells[i], shells[j], r)
				}
				if r := intersectRect(edits[i], edits[j]); r.Right > r.Left && r.Bottom > r.Top {
					t.Fatalf("dpi %d native edits overlap: %+v %+v -> %+v", dpi, edits[i], edits[j], r)
				}
				if r := intersectRect(shells[i], edits[j]); r.Right > r.Left && r.Bottom > r.Top {
					t.Fatalf("dpi %d shell %d overlaps native edit %d: %+v", dpi, i, j, r)
				}
				if r := intersectRect(edits[i], shells[j]); r.Right > r.Left && r.Bottom > r.Top {
					t.Fatalf("dpi %d native edit %d overlaps shell %d: %+v", dpi, i, j, r)
				}
			}
		}
		if !(l.refShell.Bottom < l.userShell.Top && l.userShell.Bottom < l.secretShell.Top) {
			t.Fatalf("dpi %d basic rows not vertically ordered: %+v %+v %+v", dpi, l.refShell, l.userShell, l.secretShell)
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
	defer d.painter.release()
	defer d.closeModal()

	allEdits := map[uintptr]bool{}
	cycle := func() {
		a := &d.app.api
		a.authStyle, a.credRef = "bearer", "cred://api/existing"
		d.openAuthModal()
		if !d.modal.open || d.modal.kind != modalAPIAuth || d.modal.apiAuth == nil {
			t.Fatalf("modalAPIAuth did not open: %+v", d.modal)
		}
		if len(d.modal.connSegRects["apiAuthStyle"]) != 4 {
			t.Fatalf("api auth segments=%d want 4", len(d.modal.connSegRects["apiAuthStyle"]))
		}
		seg := d.modal.connSegRects["apiAuthStyle"][2]
		if !d.apiAuthModalClick((seg.Left+seg.Right)/2, (seg.Top+seg.Bottom)/2) || a.authDraftStyle != "basic" {
			t.Fatalf("direct segment click did not select basic: %q", a.authDraftStyle)
		}
		d.apiAuthSetDraftStyle("bearer")
		capture := func() {
			st := d.modal.apiAuth
			for _, h := range []uintptr{st.refEdit, st.userEdit, st.secretEdit} {
				if h != 0 {
					allEdits[h] = true
				}
			}
		}
		capture()
		if d.modal.apiAuth.refEdit == 0 || d.modal.apiAuth.userEdit != 0 || d.modal.apiAuth.secretEdit == 0 {
			t.Fatal("bearer mode should create ref+secret only")
		}
		wapi.SendMessageW(d.modal.apiAuth.refEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16("cred://api/typed"))))
		if a.authDraftRef != "cred://api/typed" {
			t.Fatalf("native EDIT -> draft sync missed: %q", a.authDraftRef)
		}
		for _, style := range []string{"none", "bearer", "basic", "apikey"} {
			d.apiAuthSetDraftStyle(style)
			capture()
			st := d.modal.apiAuth
			switch style {
			case "none":
				if st.refEdit != 0 || st.userEdit != 0 || st.secretEdit != 0 {
					t.Fatal("none mode must not create native edits")
				}
			case "bearer", "apikey":
				if st.refEdit == 0 || st.secretEdit == 0 || st.userEdit != 0 {
					t.Fatalf("%s edits ref=%#x user=%#x secret=%#x", style, st.refEdit, st.userEdit, st.secretEdit)
				}
			case "basic":
				if st.refEdit == 0 || st.userEdit == 0 || st.secretEdit == 0 {
					t.Fatal("basic mode must create ref+user+secret edits")
				}
			}
		}
		wapi.SendMessageW(d.modal.apiAuth.secretEdit, 0x0102, 'x', 1)
		if a.authDraftKey != "x" {
			t.Fatalf("WM_CHAR edit sync missed: %q", a.authDraftKey)
		}
		// apikey 当前生效：点眼睛切换密码显隐。
		d.modal.apiAuth.eyeRect = d.apiAuthModalLayout().eye
		e := d.modal.apiAuth.eyeRect
		if !d.apiAuthModalClick((e.Left+e.Right)/2, (e.Top+e.Bottom)/2) || !d.modal.apiAuth.pwVisible {
			t.Fatal("eye click did not toggle password visibility")
		}
		d.apiAuthSetDraftStyle("none")
		capture()
		d.cancelAuthModal()
		if d.modal.open || d.modal.hwnd != 0 || d.app.api.authModal {
			t.Fatal("auth modal did not close cleanly")
		}
		if d.app.api.authStyle != "bearer" || d.app.api.credRef != "cred://api/existing" ||
			d.app.api.authDraftRef != "cred://api/existing" || d.app.api.authDraftStyle != "bearer" || d.app.api.authField != 0 {
			t.Fatalf("cancel did not fully roll back draft: style=%q ref=%q draftRef=%q draftStyle=%q field=%d",
				d.app.api.authStyle, d.app.api.credRef, d.app.api.authDraftRef, d.app.api.authDraftStyle, d.app.api.authField)
		}
	}

	for i := 0; i < 2; i++ {
		cycle()
	}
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
	defer d.painter.release()
	defer d.closeModal()
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleAPI
	d.authProv = newMockAuthProvider()
	a := &d.app.api

	a.authStyle, a.credRef = "none", ""
	d.openAuthModal()
	d.apiAuthSetDraftStyle("bearer")
	st := d.modal.apiAuth
	if st == nil || st.refEdit == 0 || st.secretEdit == 0 {
		t.Fatal("bearer modal edits missing")
	}
	wapi.SendMessageW(st.refEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16("his-gateway"))))
	wapi.SendMessageW(st.secretEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16("tok-save"))))
	sr := st.saveRect
	if sr.Right <= sr.Left {
		sr = d.apiAuthModalLayout().saveRect
	}
	if !d.apiAuthModalClick((sr.Left+sr.Right)/2, (sr.Top+sr.Bottom)/2) {
		t.Fatal("save click was not handled")
	}
	if a.credRef != "cred://api/his-gateway" || a.authStyle != "bearer" || d.modal.open {
		t.Fatalf("save click without blur did not bind: ref=%q style=%q modal=%v", a.credRef, a.authStyle, d.modal.open)
	}

	a.authStyle, a.credRef = "none", ""
	d.openAuthModal()
	d.apiAuthSetDraftStyle("bearer")
	st = d.modal.apiAuth
	if st == nil || st.refEdit == 0 || st.secretEdit == 0 {
		t.Fatal("second bearer modal edits missing")
	}
	wapi.SendMessageW(st.refEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16("enter-ref"))))
	wapi.SendMessageW(st.secretEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16("tok-enter"))))
	wapi.SendMessageW(st.secretEdit, 0x0100, vkReturn, 1)
	if a.credRef != "cred://api/enter-ref" || a.authStyle != "bearer" || d.modal.open {
		t.Fatalf("Enter without blur did not bind: ref=%q style=%q modal=%v err=%q", a.credRef, a.authStyle, d.modal.open, a.authErr)
	}
}

func TestAPIAuthDeleteRefRequiresTwoStepConfirmAndCountsUsage(t *testing.T) {
	d := uiGateWindow(96, false)
	defer d.painter.release()
	d.authProv = newMockAuthProvider()
	a := &d.app.api
	const ref = "cred://api/shared"
	if err := d.authProv.Put(ref, "apikey", map[string]string{"apiKey": "secret"}); err != nil {
		t.Fatal(err)
	}
	a.authStyle, a.credRef, a.authDraftStyle = "bearer", ref, "bearer"
	a.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{{id: "r1", name: "请求", credRef: ref}}}}
	a.environments = []apiEnvironment{{id: "e1", name: "环境", vars: []apiVar{{key: "token", secret: true, credRef: ref}}}}
	d.refreshAuthRefs()
	d.modal = modalDialog{open: true, kind: modalAPIAuth, width: d.px(apiAuthModalWidth), height: d.px(apiAuthModalHeight), connSegRects: map[string][]wapi.RECT{}}
	d.modal.apiAuth = &apiAuthModalState{}
	buf := testOffscreenSurface(t, 2000)
	d.paintAPIAuthModal(buf.dc, box(0, 0, d.modal.width, d.modal.height))
	st := d.modal.apiAuth
	if len(st.deleteRects) == 0 || len(st.deleteRefs) == 0 || st.deleteRefs[0] != ref {
		t.Fatalf("delete hit not laid out: rects=%d refs=%v", len(st.deleteRects), st.deleteRefs)
	}
	if got := d.apiAuthRefUsageCount(ref); got != 2 {
		t.Fatalf("apiAuthRefUsageCount=%d want 2 (one request + one env var)", got)
	}
	hit := st.deleteRects[0]
	if !d.apiAuthModalClick((hit.Left+hit.Right)/2, (hit.Top+hit.Bottom)/2) {
		t.Fatal("first delete click was not handled")
	}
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
	d.paintAPIAuthModal(buf.dc, box(0, 0, d.modal.width, d.modal.height))
	if got := st.deleteRects[0].Right - st.deleteRects[0].Left; got != d.px(56) {
		t.Fatalf("confirm delete hit width=%d want %d", got, d.px(56))
	}
	hit = st.deleteRects[0]
	if !d.apiAuthModalClick((hit.Left+hit.Right)/2, (hit.Top+hit.Bottom)/2) {
		t.Fatal("second delete click was not handled")
	}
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
