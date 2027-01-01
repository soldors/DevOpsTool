package main

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/uitest"
	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/apicfg"
)

func p19APINetworkWindow(t *testing.T) (*nativeWindow, *apiState) {
	t.Helper()
	d, _ := polishModalWindow(t)
	d.app.module = moduleAPI
	d.app.settings.UIScale = 100
	d.app.api = newAPIState()
	return d, &d.app.api
}

func p19APISpec() apiRequestSpec {
	return apiRequestSpec{
		id: "r1", name: "RequestOne", method: "GET", url: "https://saved.example.com/api",
		body: "saved-body", headers: []apiHeader{{key: "Accept", value: "application/json"}},
		proxyURL: "http://old.example:8080",
	}
}

func p19APISegment(st *apiNetworkModalState, idx int) gfx.Rect {
	n := int32(len(apiNetModeOrder))
	w := (st.seg.Right - st.seg.Left) / n
	return gfx.Rect{Left: st.seg.Left + w*int32(idx), Top: st.seg.Top, Right: st.seg.Left + w*int32(idx+1), Bottom: st.seg.Bottom}
}

func p19APISizeAndShot(t *testing.T, d *nativeWindow, wDip, hDip int32) (*apiNetworkModalState, uintptr) {
	t.Helper()
	h := snapshotOwnedModal(t, d)
	p19ResizeModal(t, d, h, wDip, hDip)
	st := d.modal.networkUI
	if st == nil {
		t.Fatal("API network modal state missing")
	}
	return st, h
}

func TestP19APINetworkSaveOrderPersistenceFailureAndRetry(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, a := p19APINetworkWindow(t)
	defer d.closeModal()
	defer func() {
		if d.toastTimer != nil {
			d.toastTimer.Stop()
		}
	}()
	store, err := apicfg.Open(filepath.Join(t.TempDir(), "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveCollection(apicfg.Collection{ID: "c1", Name: "C"}); err != nil {
		t.Fatal(err)
	}
	spec := p19APISpec()
	a.collections = []apiCollection{{id: "c1", name: "C", reqs: []apiRequestSpec{spec}}}
	a.activeColl, a.activeReq = 0, 0
	a.liveMode = true
	d.live = &liveWorkbench{api: &apiLive{store: store}}
	if err := store.SaveRequest(apiConfigFromSpec("c1", spec)); err != nil {
		t.Fatal(err)
	}
	a.proxyURL, a.url, a.body = "http://old.example:8080", "https://unsaved-draft.example/other", "unsaved-body"
	a.headers = []apiHeader{{key: "X-Unsaved", value: "1"}}
	beforeSaved, _ := store.GetRequest("r1")

	p19ActivateOwner(d.hwnd)
	d.openAPINetworkModal()
	if !d.modal.open || d.modal.kind != modalAPINetwork || d.modal.networkUI == nil {
		t.Fatal("network modal did not open")
	}
	st, _ := p19APISizeAndShot(t, d, 560, 740)
	proxyEdit := p19VisibleEditInRect(t, d, st.proxyShell)
	if p19FocusWindow() != proxyEdit {
		t.Fatalf("proxy mode initial focus=%x want proxy edit=%x", p19FocusWindow(), proxyEdit)
	}
	p19SetEditText(proxyEdit, "socks5://127.0.0.1:1080")
	_ = d.modal.winuiWin.Snapshot()
	clickOwnedModal(t, d, st.insecureRect)
	_ = d.modal.winuiWin.Snapshot()
	clickOwnedModal(t, d, st.noFollowRect)
	_ = d.modal.winuiWin.Snapshot()
	if st.draft.proxyURL != "socks5://127.0.0.1:1080" || !st.draft.insecureTLS || !st.draft.noFollowRedirects {
		t.Fatalf("draft not edited: %+v", st.draft)
	}
	// Persistence failure happens before any runtime/spec mutation.
	store.SetReplaceFileForTest(func(from, to string) error { return errors.New("disk full") })
	clickOwnedModal(t, d, st.saveRect)
	_ = d.modal.winuiWin.Snapshot()
	if !d.modal.open || d.modal.winuiWin == nil || st.draft.err == "" || !strings.Contains(st.draft.err, "落盘失败") || !strings.Contains(st.draft.err, "旧文件未改动") {
		t.Fatalf("persistence failure not kept open/reported: open=%v err=%q", d.modal.open, st.draft.err)
	}
	if st.draft.proxyURL != "socks5://127.0.0.1:1080" || !st.draft.insecureTLS || !st.draft.noFollowRedirects {
		t.Fatalf("persistence failure lost draft: %+v", st.draft)
	}
	if nativeEditText(p19VisibleEditInRect(t, d, st.proxyShell)) != "socks5://127.0.0.1:1080" {
		t.Fatal("persistence failure lost native input text")
	}
	if p19FocusWindow() != proxyEdit {
		t.Fatalf("persistence failure lost focus: focus=%x want=%x", p19FocusWindow(), proxyEdit)
	}
	if a.proxyURL != "http://old.example:8080" || a.insecureTLS || a.noFollowRedirects {
		t.Fatalf("runtime network partially applied on failure: proxy=%q tls=%v redirect=%v", a.proxyURL, a.insecureTLS, a.noFollowRedirects)
	}
	if specNow := a.collections[0].reqs[0]; specNow.proxyURL != "http://old.example:8080" || specNow.insecureTLS || specNow.noFollowRedirects {
		t.Fatalf("spec partially applied on failure: %+v", specNow)
	}
	afterFailed, _ := store.GetRequest("r1")
	if afterFailed.ProxyURL != beforeSaved.ProxyURL || afterFailed.InsecureTLS != beforeSaved.InsecureTLS ||
		afterFailed.NoFollowRedirects != beforeSaved.NoFollowRedirects || afterFailed.URL != beforeSaved.URL {
		t.Fatalf("store mutated on failure: before=%+v after=%+v", beforeSaved, afterFailed)
	}
	if a.url != "https://unsaved-draft.example/other" || a.body != "unsaved-body" {
		t.Fatalf("runtime unsaved URL/body overwritten: url=%q body=%q", a.url, a.body)
	}
	// Retry after restoring the store succeeds atomically.
	store.SetReplaceFileForTest(nil)
	snapshotOwnedModal(t, d)
	clickOwnedModal(t, d, st.saveRect)
	if d.modal.open || !isWindowEnabledTest(d.hwnd) {
		t.Fatalf("retry save did not close/restore: open=%v err=%q", d.modal.open, st.draft.err)
	}
	persisted, ok := store.GetRequest("r1")
	if !ok || persisted.ProxyURL != "socks5://127.0.0.1:1080" || !persisted.InsecureTLS || !persisted.NoFollowRedirects {
		t.Fatalf("retry persisted network wrong: ok=%v %+v", ok, persisted)
	}
	if persisted.URL != "https://saved.example.com/api" || persisted.Body != "saved-body" || persisted.Name != "RequestOne" || len(persisted.Headers) != 1 {
		t.Fatalf("persist overwrote other saved fields: %+v", persisted)
	}
	specNow := a.collections[0].reqs[0]
	if specNow.proxyURL != "socks5://127.0.0.1:1080" || !specNow.insecureTLS || !specNow.noFollowRedirects ||
		specNow.url != "https://saved.example.com/api" || specNow.body != "saved-body" {
		t.Fatalf("target spec wrong after success: %+v", specNow)
	}
	if a.proxyURL != "socks5://127.0.0.1:1080" || !a.insecureTLS || !a.noFollowRedirects {
		t.Fatalf("runtime target not updated: %+v", a)
	}
	if a.url != "https://unsaved-draft.example/other" || a.body != "unsaved-body" || len(a.headers) != 1 || a.headers[0].key != "X-Unsaved" {
		t.Fatalf("runtime unsaved URL/body/headers overwritten on success: url=%q body=%q headers=%+v", a.url, a.body, a.headers)
	}
	if !strings.Contains(d.app.toast, "已更新请求网络设置") || !strings.Contains(d.app.toast, "跳过") {
		t.Fatalf("success toast=%q", d.app.toast)
	}
}

func TestP19APINetworkTargetFixedSwitchAndDeleted(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, a := p19APINetworkWindow(t)
	defer d.closeModal()
	store, err := apicfg.Open(filepath.Join(t.TempDir(), "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveCollection(apicfg.Collection{ID: "c1", Name: "C"}); err != nil {
		t.Fatal(err)
	}
	r1 := p19APISpec()
	r1.proxyURL = ""
	r2 := apiRequestSpec{id: "r2", name: "RequestTwo", method: "POST", url: "https://r2.example/api", body: "r2-body", proxyURL: "http://r2-old:8080"}
	a.collections = []apiCollection{{id: "c1", name: "C", reqs: []apiRequestSpec{r1, r2}}}
	a.activeColl, a.activeReq = 0, 0
	a.liveMode = true
	d.live = &liveWorkbench{api: &apiLive{store: store}}
	for _, spec := range []apiRequestSpec{r1, r2} {
		if err := store.SaveRequest(apiConfigFromSpec("c1", spec)); err != nil {
			t.Fatal(err)
		}
	}
	a.proxyURL, a.url = "", "https://draft-r1.example"
	p19ActivateOwner(d.hwnd)
	d.openAPINetworkModal()
	st, _ := p19APISizeAndShot(t, d, 560, 720)
	clickOwnedModal(t, d, p19APISegment(st, 1)) // switch to proxy
	_ = d.modal.winuiWin.Snapshot()
	proxyEdit := p19VisibleEditInRect(t, d, st.proxyShell)
	p19SetEditText(proxyEdit, "http://127.0.0.1:9999")
	_ = d.modal.winuiWin.Snapshot()
	// Switch active request while the modal is open: the fixed target r1 must
	// be saved, and r2's runtime editor must not receive r1's network fields.
	a.activeColl, a.activeReq = 0, 1
	a.url = "https://current-r2-editor.example"
	a.proxyURL, a.insecureTLS = "http://r2-old:8080", false
	a.body = "r2-unsaved-editor-body"
	clickOwnedModal(t, d, st.saveRect)
	if d.modal.open {
		t.Fatalf("save fixed target failed to close: %q", st.draft.err)
	}
	p1, _ := store.GetRequest("r1")
	p2, _ := store.GetRequest("r2")
	if p1.ProxyURL != "http://127.0.0.1:9999" || p1.URL != "https://saved.example.com/api" || p1.Body != "saved-body" {
		t.Fatalf("r1 persistence wrong: %+v", p1)
	}
	if p2.ProxyURL != "http://r2-old:8080" || p2.URL != "https://r2.example/api" || p2.Body != "r2-body" {
		t.Fatalf("r2 persistence was changed: %+v", p2)
	}
	if a.collections[0].reqs[0].proxyURL != "http://127.0.0.1:9999" || a.collections[0].reqs[1].proxyURL != "http://r2-old:8080" {
		t.Fatalf("in-memory specs wrong: r1=%+v r2=%+v", a.collections[0].reqs[0], a.collections[0].reqs[1])
	}
	if a.proxyURL != "http://r2-old:8080" || a.url != "https://current-r2-editor.example" || a.body != "r2-unsaved-editor-body" || a.insecureTLS {
		t.Fatalf("current r2 runtime editor polluted: proxy=%q url=%q body=%q tls=%v", a.proxyURL, a.url, a.body, a.insecureTLS)
	}

	// Reopen on r1, then delete the target during the modal: saving must keep
	// the modal open with an error and never fall back to another request.
	a.activeColl, a.activeReq = 0, 0
	a.proxyURL, a.url, a.body, a.insecureTLS = "http://127.0.0.1:9999", "https://draft-r1.example", "r1-unsaved", false
	p19ActivateOwner(d.hwnd)
	d.openAPINetworkModal()
	st, _ = p19APISizeAndShot(t, d, 560, 720)
	proxyEdit = p19VisibleEditInRect(t, d, st.proxyShell)
	p19SetEditText(proxyEdit, "http://127.0.0.1:8888")
	_ = d.modal.winuiWin.Snapshot()
	a.collections[0].reqs = []apiRequestSpec{r2}
	a.activeColl, a.activeReq = 0, 0
	a.proxyURL, a.url = "http://r2-old:8080", "https://current-r2-editor.example"
	clickOwnedModal(t, d, st.saveRect)
	_ = d.modal.winuiWin.Snapshot()
	if !d.modal.open || st.draft.err == "" || !strings.Contains(st.draft.err, "原目标请求已不存在") {
		t.Fatalf("deleted target save state wrong: open=%v err=%q", d.modal.open, st.draft.err)
	}
	if st.draft.proxyURL != "http://127.0.0.1:8888" || nativeEditText(p19VisibleEditInRect(t, d, st.proxyShell)) != "http://127.0.0.1:8888" {
		t.Fatal("deleted-target failure lost draft")
	}
	p2, _ = store.GetRequest("r2")
	if p2.ProxyURL != "http://r2-old:8080" || a.proxyURL != "http://r2-old:8080" || a.url != "https://current-r2-editor.example" {
		t.Fatalf("deleted target write leaked to r2: store=%+v runtime proxy=%q url=%q", p2, a.proxyURL, a.url)
	}
	if p1, _ = store.GetRequest("r1"); p1.ProxyURL != "http://127.0.0.1:9999" {
		t.Fatalf("deleted target wrote to old r1: %+v", p1)
	}
}

func TestP19APINetworkModesHiddenFieldsDraftAndValidation(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, a := p19APINetworkWindow(t)
	defer d.closeModal()
	a.collections = []apiCollection{{id: "c1", name: "C", reqs: []apiRequestSpec{{id: "r1", name: "R1", method: "GET", url: "https://example.test"}}}}
	a.activeColl, a.activeReq = 0, 0
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "ssh-1", host: "10.0.0.1", port: "22", user: "ops"}, {id: "h2", name: "ssh-2", host: "10.0.0.2", port: "22", user: "ops"}}
	p19ActivateOwner(d.hwnd)
	d.openAPINetworkModal()
	if d.modal.title != "网络与 TLS" || d.modal.width != d.px(apiNetModalWidth) || d.modal.winuiWin == nil {
		t.Fatalf("API network modal title/width changed: %q %d", d.modal.title, d.modal.width)
	}
	st, _ := p19APISizeAndShot(t, d, 560, 760)
	if st.draft.mode != "direct" {
		t.Fatalf("initial mode=%q want direct", st.draft.mode)
	}
	// Direct/SSH modes mount only cert/key/pass; proxy child is absent and does
	// not take initial focus.
	if edits := p19OwnedModalEdits(t, d); len(edits) != 3 {
		t.Fatalf("direct native edits=%d want 3", len(edits))
	}
	for _, e := range p19OwnedModalEdits(t, d) {
		if p19FocusWindow() == e {
			t.Fatalf("direct mode focused hidden/aux field %x before user Tab", e)
		}
	}
	certEdit := p19VisibleEditInRect(t, d, st.certShell)
	keyEdit := p19VisibleEditInRect(t, d, st.keyShell)
	passEdit := p19VisibleEditInRect(t, d, st.passShell)
	p19SetEditText(certEdit, `C:\draft.crt`)
	p19SetEditText(keyEdit, `C:\draft.key`)
	p19SetEditText(passEdit, "cred://draft-pass")
	_ = d.modal.winuiWin.Snapshot()
	// Switch to proxy via the visible segmented control.
	clickOwnedModal(t, d, p19APISegment(st, 1))
	_ = d.modal.winuiWin.Snapshot()
	if st.draft.mode != "proxy" || len(p19OwnedModalEdits(t, d)) != 4 {
		t.Fatalf("proxy mode mount wrong: mode=%q edits=%d", st.draft.mode, len(p19OwnedModalEdits(t, d)))
	}
	proxyEdit := p19VisibleEditInRect(t, d, st.proxyShell)
	p19SetEditText(proxyEdit, "http://127.0.0.1:7890")
	_ = d.modal.winuiWin.Snapshot()
	clickOwnedModal(t, d, st.insecureRect)
	_ = d.modal.winuiWin.Snapshot()
	clickOwnedModal(t, d, st.noFollowRect)
	_ = d.modal.winuiWin.Snapshot()
	if !st.draft.insecureTLS || !st.draft.noFollowRedirects {
		t.Fatalf("toggles not set: %+v", st.draft)
	}
	oldProxyRect := st.proxyShell
	// Direct clears/mounts nothing for proxy; all draft values stay.
	clickOwnedModal(t, d, p19APISegment(st, 0))
	_ = d.modal.winuiWin.Snapshot()
	if st.draft.mode != "direct" || len(p19OwnedModalEdits(t, d)) != 3 || st.proxy.Value != "http://127.0.0.1:7890" {
		t.Fatalf("direct switch wrong: mode=%q edits=%d proxy=%q", st.draft.mode, len(p19OwnedModalEdits(t, d)), st.proxy.Value)
	}
	if nativeEditText(p19VisibleEditInRect(t, d, st.certShell)) != `C:\draft.crt` ||
		nativeEditText(p19VisibleEditInRect(t, d, st.keyShell)) != `C:\draft.key` ||
		nativeEditText(p19VisibleEditInRect(t, d, st.passShell)) != "cred://draft-pass" ||
		!st.draft.insecureTLS || !st.draft.noFollowRedirects {
		t.Fatalf("mode switch lost other draft fields: %+v", st.draft)
	}
	// Clicking where the hidden proxy field used to be must do nothing.
	clickOwnedModal(t, d, oldProxyRect)
	_ = d.modal.winuiWin.Snapshot()
	if st.draft.mode != "direct" || st.proxy.Value != "http://127.0.0.1:7890" || !d.modal.open {
		t.Fatal("hidden proxy rect hijacked click or changed draft")
	}
	// SSH defaults to first host and keeps the proxy draft for switching back.
	clickOwnedModal(t, d, p19APISegment(st, 2))
	_ = d.modal.winuiWin.Snapshot()
	if st.draft.mode != "ssh" || st.draft.sshRoute != "h1" || len(p19OwnedModalEdits(t, d)) != 3 {
		t.Fatalf("SSH switch wrong: mode=%q route=%q edits=%d", st.draft.mode, st.draft.sshRoute, len(p19OwnedModalEdits(t, d)))
	}
	clickOwnedModal(t, d, p19APISegment(st, 1))
	_ = d.modal.winuiWin.Snapshot()
	if st.draft.mode != "proxy" || nativeEditText(p19VisibleEditInRect(t, d, st.proxyShell)) != "http://127.0.0.1:7890" {
		t.Fatalf("switching back to proxy lost draft: mode=%q text=%q", st.draft.mode, nativeEditText(p19VisibleEditInRect(t, d, st.proxyShell)))
	}
	// Validation: certificate/key must be paired, then reject control chars;
	// invalid saves keep modal, inputs and focus and never write runtime/spec.
	clickOwnedModal(t, d, p19APISegment(st, 0))
	_ = d.modal.winuiWin.Snapshot()
	clearAt := st.clearCertRect
	// In direct mode with 760-logical height mTLS fields are visible; clear.
	clickOwnedModal(t, d, clearAt)
	_ = d.modal.winuiWin.Snapshot()
	certEdit = p19VisibleEditInRect(t, d, st.certShell)
	keyEdit = p19VisibleEditInRect(t, d, st.keyShell)
	p19SetEditText(certEdit, `C:\only.crt`)
	_ = d.modal.winuiWin.Snapshot()
	clickOwnedModal(t, d, st.saveRect)
	_ = d.modal.winuiWin.Snapshot()
	if !d.modal.open || !strings.Contains(st.draft.err, "成对") || a.clientCertPath != "" || a.collections[0].reqs[0].clientCertPath != "" {
		t.Fatalf("pair validation failed: open=%v err=%q runtime=%q", d.modal.open, st.draft.err, a.clientCertPath)
	}
	if nativeEditText(certEdit) != `C:\only.crt` || st.draft.clientCertPath != `C:\only.crt` {
		t.Fatal("pair validation lost cert draft")
	}
	p19SetEditText(certEdit, "C:\\bad\x01.crt")
	p19SetEditText(keyEdit, `C:\ok.key`)
	_ = d.modal.winuiWin.Snapshot()
	clickOwnedModal(t, d, st.saveRect)
	_ = d.modal.winuiWin.Snapshot()
	if !d.modal.open || !strings.Contains(st.draft.err, "控制字符") || a.clientCertPath != "" || a.clientKeyPath != "" {
		t.Fatalf("control-char validation failed: open=%v err=%q runtime cert=%q", d.modal.open, st.draft.err, a.clientCertPath)
	}
	// Valid direct settings with cert/key persist once and close.
	p19SetEditText(p19VisibleEditInRect(t, d, st.certShell), `C:\ok.crt`)
	p19SetEditText(p19VisibleEditInRect(t, d, st.keyShell), `C:\ok.key`)
	p19SetEditText(p19VisibleEditInRect(t, d, st.passShell), "cred://pass")
	_ = d.modal.winuiWin.Snapshot()
	clickOwnedModal(t, d, st.saveRect)
	if d.modal.open || a.clientCertPath != `C:\ok.crt` || a.clientKeyPath != `C:\ok.key` || a.clientKeyPassRef != "cred://pass" {
		t.Fatalf("valid direct save failed: open=%v cert=%q key=%q pass=%q err=%q", d.modal.open, a.clientCertPath, a.clientKeyPath, a.clientKeyPassRef, st.draft.err)
	}
	if a.proxyURL != "" || a.sshRoute != "" || !a.insecureTLS || !a.noFollowRedirects {
		t.Fatalf("direct save wrong mode flags: proxy=%q ssh=%q tls=%v noFollow=%v", a.proxyURL, a.sshRoute, a.insecureTLS, a.noFollowRedirects)
	}
}

func TestP19APINetworkShortWindowScrollBrowseCancelFocus(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, a := p19APINetworkWindow(t)
	defer d.closeModal()
	a.collections = []apiCollection{{id: "c1", name: "C", reqs: []apiRequestSpec{{id: "r1", name: "R1", method: "GET", url: "https://example.test"}}}}
	a.activeColl, a.activeReq = 0, 0
	a.proxyURL = "http://127.0.0.1:7890"
	a.clientCertPath, a.clientKeyPath, a.clientKeyPassRef = `C:\init.crt`, `C:\init.key`, "cred://init"
	origPick := apiNetworkPickFile
	defer func() { apiNetworkPickFile = origPick }()
	var picks int
	var pickedOwner uintptr
	var pickedTitles []string
	cancelNext := false
	apiNetworkPickFile = func(owner uintptr, title string) (string, bool) {
		picks++
		pickedOwner = owner
		pickedTitles = append(pickedTitles, title)
		if cancelNext {
			cancelNext = false
			return "", false
		}
		if title == "选择客户端证书文件" {
			return `C:\picked.crt`, true
		}
		return `C:\picked.key`, true
	}
	p19ActivateOwner(d.hwnd)
	d.openAPINetworkModal()
	st, h := p19APISizeAndShot(t, d, 560, 460)
	if st.scroll.Offset != 0 || st.passShell.Top < st.body.Bottom {
		t.Fatalf("short window premise wrong: offset=%d body=%+v pass=%+v", st.scroll.Offset, st.body, st.passShell)
	}
	// Hidden mTLS fields at scroll 0 must not be visible/hit-able, and clicks at
	// their out-of-viewport rectangles must not clear or open a picker.
	for _, e := range p19OwnedModalEdits(t, d) {
		if !wapi.IsWindowVisible(e) {
			continue
		}
		x, y, w, hh := p19ControlRect(e, h)
		cx, cy := x+w/2, y+hh/2
		if cx >= st.passShell.Left && cx < st.passShell.Right && cy >= st.passShell.Top && cy < st.passShell.Bottom {
			t.Fatalf("pass edit visible at scroll 0: %d,%d %dx%d shell=%+v", x, y, w, hh, st.passShell)
		}
	}
	// With the warning collapsed, the hidden certificate browse button
	// partly overlaps Apply. Probe only the non-interactive footer strip.
	outsideBrowse := st.certBrowse
	outsideBrowse.Top = max(outsideBrowse.Top, st.footerTop)
	outsideBrowse.Bottom = min(outsideBrowse.Bottom, st.saveRect.Top)
	if outsideBrowse.Bottom <= outsideBrowse.Top {
		t.Fatalf("missing clipped browse area: browse=%+v save=%+v", st.certBrowse, st.saveRect)
	}
	clickOwnedModal(t, d, st.clearCertRect)
	clickOwnedModal(t, d, outsideBrowse)
	if !d.modal.open || st.draft.clientCertPath != `C:\init.crt` || picks != 0 {
		t.Fatalf("out-of-viewport clicks acted: open=%v cert=%q picks=%d", d.modal.open, st.draft.clientCertPath, picks)
	}
	// Scroll to the bottom through real wheel messages; pass edit becomes visible.
	for range 20 {
		p19Wheel(h, -120)
	}
	_ = d.modal.winuiWin.Snapshot()
	if st.scroll.Offset <= 0 || st.passShell.Bottom > st.footerTop || st.passShell.Top < st.body.Top {
		t.Fatalf("bottom scroll geometry wrong: offset=%d body=%+v footer=%d pass=%+v", st.scroll.Offset, st.body, st.footerTop, st.passShell)
	}
	passEdit := p19VisibleEditInRect(t, d, st.passShell)
	x, y, w, hh := p19ControlRect(passEdit, h)
	if int32(y) < st.body.Top || int32(y)+hh > st.footerTop {
		t.Fatalf("pass edit clipped outside viewport at bottom: %d,%d %dx%d body=%+v", x, y, w, hh, st.body)
	}
	clickOwnedModal(t, d, st.clearCertRect)
	_ = d.modal.winuiWin.Snapshot()
	if !d.modal.open || st.draft.clientCertPath != "" || st.draft.clientKeyPath != "" || st.draft.clientKeyPassRef != "" {
		t.Fatalf("clear cert at bottom failed: open=%v draft=%+v", d.modal.open, st.draft)
	}
	// Browse uses the owned modal as owner, syncs the native edit and focus,
	// while cancel keeps path and returns focus to the previous edit.
	clickOwnedModal(t, d, st.certBrowse)
	_ = d.modal.winuiWin.Snapshot()
	if picks != 1 || pickedOwner == 0 || pickedOwner != h || pickedTitles[0] != "选择客户端证书文件" {
		t.Fatalf("cert browse owner/title wrong: picks=%d owner=%#x want=%#x titles=%q", picks, pickedOwner, h, pickedTitles)
	}
	certEdit := p19VisibleEditInRect(t, d, st.certShell)
	if st.draft.clientCertPath != `C:\picked.crt` || nativeEditText(certEdit) != `C:\picked.crt` || p19FocusWindow() != certEdit {
		t.Fatalf("cert browse sync/focus wrong: draft=%q text=%q focus=%x want=%x", st.draft.clientCertPath, nativeEditText(certEdit), p19FocusWindow(), certEdit)
	}
	cancelNext = true
	clickOwnedModal(t, d, st.keyBrowse)
	_ = d.modal.winuiWin.Snapshot()
	if picks != 2 || pickedTitles[1] != "选择客户端私钥文件" || st.draft.clientKeyPath != "" ||
		nativeEditText(p19VisibleEditInRect(t, d, st.keyShell)) != "" || p19FocusWindow() != certEdit {
		t.Fatalf("browse cancel changed path/focus: picks=%d draftKey=%q focus=%x want cert=%x", picks, st.draft.clientKeyPath, p19FocusWindow(), certEdit)
	}
	beforeUp := st.scroll.Offset
	p19Wheel(h, 120)
	_ = d.modal.winuiWin.Snapshot()
	if st.scroll.Offset >= beforeUp || !d.modal.open {
		t.Fatalf("wheel up did not scroll or closed modal: before=%d after=%d open=%v", beforeUp, st.scroll.Offset, d.modal.open)
	}
}

func TestP19APINetworkIMEKeyboardEscAndClosePaths(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, a := p19APINetworkWindow(t)
	defer d.closeModal()
	defer func() {
		if d.toastTimer != nil {
			d.toastTimer.Stop()
		}
	}()
	a.collections = []apiCollection{{id: "c1", name: "C", reqs: []apiRequestSpec{{id: "r1", name: "R1", method: "GET", url: "https://example.test"}}}}
	a.activeColl, a.activeReq = 0, 0
	a.proxyURL = "http://127.0.0.1:7890"
	p19ActivateOwner(d.hwnd)
	d.openAPINetworkModal()
	st, h := p19APISizeAndShot(t, d, 560, 720)
	proxyEdit := p19VisibleEditInRect(t, d, st.proxyShell)
	if p19FocusWindow() != proxyEdit {
		t.Fatalf("proxy initial focus=%x want=%x", p19FocusWindow(), proxyEdit)
	}
	// Tab leaves the edit, Shift+Tab returns.
	p19SendKey(proxyEdit, vkTabKey, 0)
	_ = d.modal.winuiWin.Snapshot()
	if p19FocusWindow() == proxyEdit {
		t.Fatal("Tab did not leave proxy edit")
	}
	p19SetShiftState(true)
	p19SendKey(h, vkTabKey, 0)
	p19SetShiftState(false)
	_ = d.modal.winuiWin.Snapshot()
	if p19FocusWindow() != proxyEdit {
		t.Fatalf("Shift+Tab did not return to proxy edit: focus=%x want=%x", p19FocusWindow(), proxyEdit)
	}
	// Composing Enter/Esc are consumed by IME; non-composing Enter saves.
	p19SetEditText(proxyEdit, "socks5://127.0.0.1:1080")
	_ = d.modal.winuiWin.Snapshot()
	wapi.SendMessageW(proxyEdit, 0x010D, 0, 0)
	p19SendKey(proxyEdit, vkReturn, 0)
	p19SendKey(proxyEdit, vkEscape, 0)
	_ = d.modal.winuiWin.Snapshot()
	if !d.modal.open || a.proxyURL != "http://127.0.0.1:7890" || nativeEditText(proxyEdit) != "socks5://127.0.0.1:1080" ||
		st.draft.proxyURL != "socks5://127.0.0.1:1080" {
		t.Fatalf("composing keys leaked: open=%v runtime=%q text=%q draft=%q", d.modal.open, a.proxyURL, nativeEditText(proxyEdit), st.draft.proxyURL)
	}
	wapi.SendMessageW(proxyEdit, 0x010E, 0, 0)
	p19SendKey(proxyEdit, vkReturn, 0)
	if d.modal.open || a.proxyURL != "socks5://127.0.0.1:1080" || a.collections[0].reqs[0].proxyURL != "socks5://127.0.0.1:1080" {
		t.Fatalf("non-composing Enter save failed: open=%v runtime=%q spec=%q", d.modal.open, a.proxyURL, a.collections[0].reqs[0].proxyURL)
	}
	if p19FocusWindow() != d.hwnd || !isWindowEnabledTest(d.hwnd) {
		t.Fatalf("Enter save focus/owner restore wrong: focus=%x enabled=%v", p19FocusWindow(), isWindowEnabledTest(d.hwnd))
	}
	// Non-composing Esc on the edit and WM_CLOSE/SC_CLOSE/cancel close without saving.
	for _, mode := range []string{"esc", "wmClose", "scClose", "cancel"} {
		p19ActivateOwner(d.hwnd)
		d.openAPINetworkModal()
		st, h = p19APISizeAndShot(t, d, 560, 720)
		proxyEdit = p19VisibleEditInRect(t, d, st.proxyShell)
		p19SetEditText(proxyEdit, "http://127.0.0.1:7777")
		_ = d.modal.winuiWin.Snapshot()
		switch mode {
		case "esc":
			p19SendKey(proxyEdit, vkEscape, 0)
		case "wmClose":
			wapi.SendMessageW(h, wmClose, 0, 0)
		case "scClose":
			wapi.SendMessageW(h, 0x0112, 0xF060, 0)
		case "cancel":
			clickOwnedModal(t, d, st.cancelRect)
		}
		if d.modal.open || d.modal.winuiWin != nil || !isWindowEnabledTest(d.hwnd) || p19FocusWindow() != d.hwnd {
			t.Fatalf("%s close state wrong: open=%v enabled=%v focus=%x", mode, d.modal.open, isWindowEnabledTest(d.hwnd), p19FocusWindow())
		}
		if a.proxyURL != "socks5://127.0.0.1:1080" || a.collections[0].reqs[0].proxyURL != "socks5://127.0.0.1:1080" {
			t.Fatalf("%s close saved draft: runtime=%q spec=%q", mode, a.proxyURL, a.collections[0].reqs[0].proxyURL)
		}
	}
}

func TestP19APINetworkOwnerCloseResetsState(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := polishModalWindow(t)
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	d.openAPINetworkModal()
	if !d.modal.open || d.modal.networkUI == nil {
		t.Fatal("owner-close API fixture did not open")
	}
	snapshotOwnedModal(t, d)
	wapi.DestroyWindow(d.hwnd)
	if d.modal.open || d.modal.winuiWin != nil || d.modal.networkUI != nil || d.modal.network != nil {
		t.Fatalf("owner destruction left API network modal state: open=%v", d.modal.open)
	}
}

func TestP19APINetworkThemesDPIAndHandles(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, a := p19APINetworkWindow(t)
	defer d.closeModal()
	oldDPI := gDPI
	defer func() { gDPI = oldDPI }()
	corner := map[bool][4]uint8{}
	for _, dark := range []bool{false, true} {
		d.app.theme = newTheme(dark)
		a.collections = []apiCollection{{id: "c1", name: "C", reqs: []apiRequestSpec{{id: "r1", name: "R1", method: "GET", url: "https://example.test"}}}}
		a.activeColl, a.activeReq = 0, 0
		a.proxyURL, a.insecureTLS, a.sshRoute = "http://127.0.0.1:7890", true, ""
		a.clientCertPath, a.clientKeyPath, a.clientKeyPassRef = `C:\init.crt`, `C:\init.key`, "cred://init"
		p19ActivateOwner(d.hwnd)
		d.openAPINetworkModal()
		st, h := p19APISizeAndShot(t, d, 560, 740)
		w := d.modal.winuiWin
		shot := w.Snapshot()
		if shot == nil {
			t.Fatalf("dark=%v: snapshot nil", dark)
		}
		if corner[dark] == [4]uint8{} {
			r, g, b, _ := shot.RGBAAt(2, 2).RGBA()
			corner[dark] = [4]uint8{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), 0}
		}
		proxyEdit := p19VisibleEditInRect(t, d, st.proxyShell)
		p19SetEditText(proxyEdit, "socks5://127.0.0.1:1080")
		_ = w.Snapshot()
		if st.draft.proxyURL != "socks5://127.0.0.1:1080" {
			t.Fatalf("dark=%v: draft text=%q", dark, st.draft.proxyURL)
		}
		for _, dpi := range []int32{144, 192, 96} {
			d.onDpiChanged(uintptr(dpi), 0)
			wapi.MoveWindow(h, 0, 0, d.px(560), d.px(740), false)
			wapi.SendMessageW(h, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			if w.Snapshot() == nil || w.DPI() != dpi || d.dpi != dpi {
				t.Fatalf("dark=%v dpi=%d: host/owner rescale mismatch: host=%d owner=%d", dark, dpi, w.DPI(), d.dpi)
			}
			proxyEdit = p19VisibleEditInRect(t, d, st.proxyShell)
			if nativeEditText(proxyEdit) != "socks5://127.0.0.1:1080" || st.proxy.Value != "socks5://127.0.0.1:1080" || flatEditBoundFont(proxyEdit) == 0 {
				t.Fatalf("dark=%v dpi=%d: proxy draft/font lost: text=%q font=%x", dark, dpi, nativeEditText(proxyEdit), flatEditBoundFont(proxyEdit))
			}
			if st.proxyShell.Left != d.px(24) {
				t.Fatalf("dark=%v dpi=%d: stale proxy shell=%+v", dark, dpi, st.proxyShell)
			}
			x, y, cw, ch := p19ControlRect(proxyEdit, h)
			r := st.proxyShell
			if int32(x) < r.Left || int32(y) < r.Top || int32(x)+int32(cw) > r.Right || int32(y)+int32(ch) > r.Bottom || cw <= 0 || ch <= 0 {
				t.Fatalf("dark=%v dpi=%d: proxy edit %d,%d %dx%d outside shell %+v", dark, dpi, x, y, cw, ch, r)
			}
			if p19FocusWindow() != proxyEdit {
				t.Fatalf("dark=%v dpi=%d: focus lost from proxy edit: focus=%x want=%x", dark, dpi, p19FocusWindow(), proxyEdit)
			}
		}
		d.closeModal()
	}
	if corner[false] == corner[true] {
		t.Fatalf("API network light/dark snapshots identical: %v", corner)
	}

	cycle := func(i int) {
		t.Helper()
		dark := i%2 == 1
		d.app.theme = newTheme(dark)
		d.app.api = newAPIState()
		cur := &d.app.api
		cur.proxyURL, cur.insecureTLS = "http://127.0.0.1:7890", true
		cur.clientCertPath, cur.clientKeyPath = `C:\init.crt`, `C:\init.key`
		p19ActivateOwner(d.hwnd)
		d.openAPINetworkModal()
		st, h := p19APISizeAndShot(t, d, 560, 720)
		w := d.modal.winuiWin
		for _, dpi := range []int32{144, 192, 96} {
			d.onDpiChanged(uintptr(dpi), 0)
			wapi.MoveWindow(h, 0, 0, d.px(560), d.px(720), false)
			wapi.SendMessageW(h, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			if w.Snapshot() == nil {
				t.Fatalf("cycle %d dpi %d: snapshot nil", i, dpi)
			}
		}
		for range 8 {
			p19Wheel(h, -120)
		}
		_ = w.Snapshot()
		clickOwnedModal(t, d, st.cancelRect)
		if d.modal.open || !isWindowEnabledTest(d.hwnd) {
			t.Fatalf("cycle %d: cancel close failed", i)
		}
	}
	for i := range 4 {
		cycle(i)
	}
	flushIconGDI.Call()
	beforeG, beforeU, err := uitest.StableHandleBaseline(func() (int, int) { return gdiHandleCount(), userHandleCount() })
	if err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		cycle(i)
	}
	flushIconGDI.Call()
	afterG, afterU := gdiHandleCount(), userHandleCount()
	t.Logf("P19 API network 10 cycles: GDI %d -> %d, USER %d -> %d", beforeG, afterG, beforeU, afterU)
	if beforeG <= 0 || beforeU <= 0 || afterG > beforeG || afterU > beforeU {
		t.Fatalf("P19 API network handle growth: GDI %d -> %d USER %d -> %d", beforeG, afterG, beforeU, afterU)
	}
}
