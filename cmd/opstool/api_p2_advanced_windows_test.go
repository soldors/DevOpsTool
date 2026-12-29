package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/apicfg"
)

func TestAPIEnvBulkEditPreservesSecretVars(t *testing.T) {
	d := apiUXWindow(t)
	a := &d.app.api
	a.environments = []apiEnvironment{{id: "env1", name: "测试环境", vars: []apiVar{
		{key: "base", value: "http://old"},
		{key: "obsolete", value: "old"},
		{key: "token", value: "", secret: true, credRef: "cred-token-1"},
	}}}
	a.activeEnv = 0
	orig := append([]apiVar(nil), a.environments[0].vars...)

	vars, err := parseBulkEnvText("# 注释\nbase=https://new\nkeep=a=b=c\n\n")
	if err != nil || len(vars) != 2 || vars[1].Value != "a=b=c" {
		t.Fatalf("parseBulkEnvText valid: %+v %v", vars, err)
	}
	if _, err := parseBulkEnvText("1BAD=x"); err == nil || !strings.Contains(err.Error(), "第 1 行") {
		t.Fatalf("invalid key error=%v", err)
	}
	if _, err := parseBulkEnvText("a=1\na=2"); err == nil || !strings.Contains(err.Error(), "第 2 行") {
		t.Fatalf("duplicate key error=%v", err)
	}
	if err := d.applyBulkEnvText("env1", "broken\nother=1"); err == nil {
		t.Fatal("invalid bulk text was accepted")
	}
	if a.environments[0].vars[0].value != orig[0].value || len(a.environments[0].vars) != len(orig) {
		t.Fatal("invalid bulk text changed state")
	}
	if err := d.applyBulkEnvText("env1", "base=https://new\nadded=yes\n"); err != nil {
		t.Fatal(err)
	}
	got := a.environments[0].vars
	var token *apiVar
	for i := range got {
		if got[i].key == "token" {
			token = &got[i]
		}
	}
	if token == nil || !token.secret || token.credRef != "cred-token-1" || token.value != "" {
		t.Fatalf("secret variable not preserved: %+v, all=%+v", token, got)
	}
	keys := map[string]string{}
	for _, v := range got {
		keys[v.key] = v.value
	}
	if keys["base"] != "https://new" || keys["added"] != "yes" {
		t.Fatalf("ordinary vars not updated: %v", keys)
	}
	if _, found := keys["obsolete"]; found {
		t.Fatal("obsolete ordinary variable was not removed")
	}
	if err := d.applyBulkEnvText("env1", "token=steal"); err == nil {
		t.Fatal("bulk edit allowed overriding protected key")
	}

	// Persisted store path retains CredentialRef as well.
	store, err := apicfg.Open(filepath.Join(t.TempDir(), "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveEnvironment(apicfg.Environment{ID: "env2", Name: "store-env", Variables: []apicfg.Variable{
		{Key: "x", Value: "1"}, {Key: "sec", Secret: true, CredentialRef: "cred-sec-9"},
	}}); err != nil {
		t.Fatal(err)
	}
	e, _ := store.GetEnvironment("env2")
	d.app.api.environments = []apiEnvironment{environmentView(e)}
	d.app.api.activeEnv = 0
	d.app.api.liveMode = true
	d.live = &liveWorkbench{api: &apiLive{store: store}}
	if err := d.applyBulkEnvText("env2", "x=2\ny=3"); err != nil {
		t.Fatal(err)
	}
	saved, _ := store.GetEnvironment("env2")
	hasSecret := false
	for _, v := range saved.Variables {
		if v.Key == "sec" && v.Secret && v.CredentialRef == "cred-sec-9" {
			hasSecret = true
		}
	}
	if !hasSecret {
		t.Fatalf("stored protected variable lost CredentialRef: %+v", saved.Variables)
	}
}

func TestAPIBinaryResponseCardAndSaveAs(t *testing.T) {
	d := apiUXWindow(t)
	a := &d.app.api
	a.sent = true
	raw := []byte("%PDF-1.7\nfake pdf bytes\x00\x01\x02")
	a.response = &apiResponse{status: "200 OK", code: 200, body: "二进制响应 · application/pdf", isBinary: true,
		contentType: "application/pdf", suggestedFilename: "report.pdf", size: len(raw), raw: raw}
	d.hits.reset()
	area := box(0, 0, d.px(1200), d.px(760))
	surface := testOffscreenSurface(t, d.px(1200))
	d.paintAPIResponse(surface.dc, area)
	found := false
	for _, h := range d.hits.regions {
		if h.action.kind == "api-binary-save" && h.label == "另存为…" {
			found = true
		}
	}
	if !found {
		t.Fatal("binary response card has no 另存为… hit")
	}
	target := filepath.Join(t.TempDir(), "saved.pdf")
	d.exportDialogTarget = func(_, _ string) string { return target }
	if !d.saveAPIBinaryResponse() {
		t.Fatal("saveAPIBinaryResponse failed")
	}
	got, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("saved file differs: err=%v len=%d", err, len(got))
	}
	held := a.response
	d.dropAPIResponse(a, true)
	if a.response != nil || held.raw != nil {
		t.Fatal("binary raw buffer not cleared after response release")
	}
	// Truncated binary: card is warning-only and save refuses.
	a.response = &apiResponse{isBinary: true, contentType: "application/pdf", truncate: true, size: 999, body: "二进制响应"}
	d.hits.reset()
	d.paintAPIResponse(surface.dc, area)
	for _, h := range d.hits.regions {
		if h.action.kind == "api-binary-save" {
			t.Fatal("truncated binary card must not expose save button")
		}
	}
	surface.release()
}

func TestAPIBatchReportMarkdownEscaping(t *testing.T) {
	r := apiRunReport{label: "Orders | 集\n合", start: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), end: time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC), rows: []apiRunRow{
		{name: "GET /a|b\nname", status: "成功", code: 200, passed: 2, checks: 3, elapsed: 100 * time.Millisecond},
		{name: "POST /fail", status: "失败", code: 500, passed: 0, checks: 1, elapsed: 300 * time.Millisecond, reason: "失败|原因\n第二行"},
		{name: "SKIP", status: "跳过"},
	}}
	md := r.markdown()
	for _, want := range []string{"# API 批量运行报告", "执行时间", "通过 1", "失败 1", "跳过 1", "P95", "| 请求名 | 状态 | HTTP 状态码 | 断言通过数 | 耗时 | 失败原因 |", "<br>", "\\|"} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q: %s", want, md)
		}
	}
	if strings.Contains(md, "a|b") && !strings.Contains(md, "a\\|b") {
		t.Fatal("pipe not escaped")
	}
	for _, secret := range []string{"Authorization", "Bearer ", "password"} {
		if strings.Contains(md, secret) {
			t.Fatal("report unexpectedly contains credential field")
		}
	}
}

func TestAPINetworkModalMTLSAndRedirectGDINoLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := polishModalWindow(t)
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	d.app.api.noFollowRedirects = true
	d.app.api.clientCertPath = `C:\certs\client.crt`
	d.app.api.clientKeyPath = `C:\certs\client.key`
	d.app.api.clientKeyPassRef = "cred://api/keypass"
	d.openAPINetworkModal()
	if d.modal.kind != modalAPINetwork || !d.modal.open {
		t.Fatal("mTLS-aware network modal did not open")
	}
	if d.modal.network == nil || !d.modal.network.noFollowRedirects || d.modal.network.clientCertPath != d.app.api.clientCertPath {
		t.Fatalf("modal draft missing mTLS/no-follow: %+v", d.modal.network)
	}
	if d.modal.networkUI.certEdit == 0 || d.modal.networkUI.keyEdit == 0 || d.modal.networkUI.passEdit == 0 {
		t.Fatal("mTLS native edit fields missing")
	}
	d.closeModal()
	for i := 0; i < 2; i++ {
		d.openAPINetworkModal()
		d.closeModal()
	}
	before, _ := stableModalHandleCounts(t)
	for i := 0; i < 3; i++ {
		d.openAPINetworkModal()
		if d.modal.kind != modalAPINetwork || !d.modal.open || d.modal.networkUI.certEdit == 0 {
			t.Fatalf("cycle %d mTLS modal missing", i)
		}
		d.closeModal()
	}
	runtime.GC()
	after := gdiHandleCount()
	if after > before {
		t.Fatalf("API network mTLS modal GDI grew: before=%d after=%d", before, after)
	}
	t.Logf("API network mTLS modal 3 cycles GDI before=%d after=%d", before, after)
}

func TestAPINetworkModalShortHeightScrollClipsEdits(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := polishModalWindow(t)
	defer d.closeModal()
	defer func() {
		if d.toastTimer != nil {
			d.toastTimer.Stop()
		}
	}()
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	d.app.api.proxyURL = "http://127.0.0.1:7890"
	d.app.api.clientCertPath = `C:\certs\client.crt`
	d.app.api.clientKeyPath = `C:\certs\client.key`
	d.app.api.clientKeyPassRef = "cred://api/keypass"
	d.openAPINetworkModal()
	if d.modal.kind != modalAPINetwork || !d.modal.open || d.modal.networkUI == nil {
		t.Fatal("network modal did not open")
	}
	ui := d.modal.networkUI
	shortW, shortH := d.modal.width, d.px(520)
	wapi.MoveWindow(d.modal.hwnd, 0, 0, shortW, shortH, false)
	d.modal.width, d.modal.height = shortW, shortH
	surf := testOffscreenSurface(t, max(shortW, shortH))

	ctrlRect := func(hwnd uintptr) wapi.RECT {
		var r wapi.RECT
		wapi.GetWindowRect(hwnd, &r)
		pt := wapi.POINT{X: r.Left, Y: r.Top}
		procScreenToClient.Call(d.modal.hwnd, uintptr(unsafe.Pointer(&pt)))
		return box(pt.X, pt.Y, r.Right-r.Left, r.Bottom-r.Top)
	}

	// 1. 未滚动（scrollY=0）时，底部私钥口令框低于 bodyViewport，原生 EDIT 必须隐藏，点击其原位置不得触发清空。
	l0 := d.apiNetworkModalLayout()
	if l0.bodyViewport.Top != d.px(apiNetHeaderH) || l0.footerTop != shortH-d.px(apiNetFooterH) {
		t.Fatalf("unexpected bodyViewport/footerTop: %+v footerTop=%d", l0.bodyViewport, l0.footerTop)
	}
	d.paintAPINetworkModal(surf.dc, box(0, 0, shortW, shortH))
	d.apiNetworkRelayoutEdits(0)
	if wapi.IsWindowVisible(ui.passEdit) {
		t.Fatalf("passEdit escaped bodyViewport at scroll 0: rect=%+v viewport=%+v", ctrlRect(ui.passEdit), l0.bodyViewport)
	}
	cx0, cy0 := (l0.clearCertRect.Left+l0.clearCertRect.Right)/2, (l0.clearCertRect.Top+l0.clearCertRect.Bottom)/2
	if d.apiNetworkModalClick(cx0, cy0) || d.modal.network.clientCertPath == "" {
		t.Fatal("scrolled-out clearCertRect position hijacked click outside bodyViewport")
	}

	// 2. 通过真实 WM_MOUSEWHEEL 路径向下滚动一格，再继续滚到底，验证底栏不遮挡且控件完全落入视口。
	wheelWParam := func(delta int32) uintptr {
		v := int16(delta)
		return uintptr(uint16(v)) << 16
	}
	modalProc(d.modal.hwnd, 0x020A, wheelWParam(-120), 0)
	if d.modal.networkScrollY != d.px(28) {
		t.Fatalf("WM_MOUSEWHEEL did not route to apiNetworkModalWheel: scrollY=%d want %d", d.modal.networkScrollY, d.px(28))
	}
	flushIconGDI.Call()
	gdiBefore, _ := stableModalHandleCounts(t)
	for i := 0; i < 20; i++ {
		d.apiNetworkModalWheel(-120)
		d.paintAPINetworkModal(surf.dc, box(0, 0, shortW, shortH))
	}
	flushIconGDI.Call()
	gdiAfter := gdiHandleCount()
	if gdiAfter > gdiBefore {
		t.Fatalf("network modal scroll/paint GDI leak: before=%d after=%d", gdiBefore, gdiAfter)
	}

	lEnd := d.apiNetworkModalLayout()
	if lEnd.clearCertRect.Bottom > lEnd.footerTop || lEnd.passShell.Bottom > lEnd.footerTop {
		t.Fatalf("scrolled clearCert/passShell crossed footerTop: clear=%+v pass=%+v footerTop=%d", lEnd.clearCertRect, lEnd.passShell, lEnd.footerTop)
	}
	if ui.clearCertRect.Bottom > lEnd.footerTop || ui.passShell.Bottom > lEnd.footerTop {
		t.Fatalf("painted ui rect crossed footerTop: clear=%+v pass=%+v", ui.clearCertRect, ui.passShell)
	}
	passR := ctrlRect(ui.passEdit)
	if !wapi.IsWindowVisible(ui.passEdit) || passR.Top < lEnd.bodyViewport.Top || passR.Bottom > lEnd.footerTop {
		t.Fatalf("passEdit native rect outside bodyViewport after scroll: visible=%v rect=%+v view=%+v", wapi.IsWindowVisible(ui.passEdit), passR, lEnd.bodyViewport)
	}

	// 3. 滚到底后点击「清空证书」真实生效且不关闭弹窗；向上滚轮可回滚。
	d.modal.network.clientCertPath, d.modal.network.clientKeyPath = `C:\c.crt`, `C:\k.key`
	ccx, ccy := (ui.clearCertRect.Left+ui.clearCertRect.Right)/2, (ui.clearCertRect.Top+ui.clearCertRect.Bottom)/2
	if !d.apiNetworkModalClick(ccx, ccy) || d.modal.network.clientCertPath != "" || d.modal.network.clientKeyPath != "" {
		t.Fatalf("scrolled clearCert click failed: cert=%q key=%q", d.modal.network.clientCertPath, d.modal.network.clientKeyPath)
	}
	if !d.modal.open {
		t.Fatal("clearCert unexpectedly closed modal")
	}
	beforeUp := d.modal.networkScrollY
	modalProc(d.modal.hwnd, 0x020A, wheelWParam(120), 0)
	if d.modal.networkScrollY >= beforeUp {
		t.Fatalf("upward wheel did not decrease scrollY: before=%d after=%d", beforeUp, d.modal.networkScrollY)
	}
	t.Logf("network modal 150%%/short-height scroll GDI before=%d after=%d", gdiBefore, gdiAfter)
}

func TestAPINetworkModalBrowseSyncsEditsAndPersistsOnSave(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := polishModalWindow(t)
	defer d.closeModal()
	defer func() {
		if d.toastTimer != nil {
			d.toastTimer.Stop()
		}
	}()
	d.app.module = moduleAPI
	d.app.api = newAPIState()

	certPath, keyPath := `C:\tmp\client.pem`, `C:\tmp\client.key`
	origPick := apiNetworkPickFile
	defer func() { apiNetworkPickFile = origPick }()
	apiNetworkPickFile = func(_ uintptr, title string) (string, bool) {
		if title == "选择客户端证书文件" {
			return certPath, true
		}
		return keyPath, true
	}

	wapi.SetWindowPos(d.hwnd, 0, 0, 0, 1200, 900, 0x0002|0x0004)
	d.openAPINetworkModal()
	if d.modal.kind != modalAPINetwork || !d.modal.open || d.modal.networkUI == nil {
		t.Fatal("network modal did not open")
	}
	ui := d.modal.networkUI
	l := d.apiNetworkModalLayout()

	// 预热一次离屏绘制，避免首绘惰性资源影响 GDI 净增长读数。
	surf := testOffscreenSurface(t, max(l.certBrowse.Right, l.keyBrowse.Bottom+d.px(80)))
	d.paintAPINetworkModal(surf.dc, box(0, 0, l.certBrowse.Right+d.px(80), l.keyBrowse.Bottom+d.px(80)))
	flushIconGDI.Call()
	gdiBefore, _ := stableModalHandleCounts(t)

	clickBrowse := func(get func() wapi.RECT, name string) {
		for i := 0; i < 20; i++ {
			r := get()
			if inside(l.bodyViewport, (r.Left+r.Right)/2, (r.Top+r.Bottom)/2) {
				if !d.apiNetworkModalClick((r.Left+r.Right)/2, (r.Top+r.Bottom)/2) {
					t.Fatalf("%s click not handled at %+v (viewport=%+v)", name, r, l.bodyViewport)
				}
				return
			}
			d.apiNetworkModalWheel(-120)
			l = d.apiNetworkModalLayout()
		}
		t.Fatalf("%s never scrolled into bodyViewport: %+v view=%+v", name, get(), l.bodyViewport)
	}
	// 分别点击证书与私钥「浏览…」按钮选中文件。
	clickBrowse(func() wapi.RECT { return l.certBrowse }, "certBrowse")
	clickBrowse(func() wapi.RECT { return l.keyBrowse }, "keyBrowse")
	if got := nativeEditText(ui.certEdit); got != certPath {
		t.Fatalf("certEdit not synced after browse: got %q want %q", got, certPath)
	}
	if got := nativeEditText(ui.keyEdit); got != keyPath {
		t.Fatalf("keyEdit not synced after browse: got %q want %q", got, keyPath)
	}

	// 点击应用（内部先 apiNetworkSyncDraftFromEdits）：路径不得被空输入框覆盖。
	d.apiNetworkModalSave()
	if d.modal.open {
		t.Fatalf("network modal failed to save/close: err=%q", d.modal.network.err)
	}
	if d.app.api.clientCertPath != certPath || d.app.api.clientKeyPath != keyPath {
		t.Fatalf("saved paths lost after sync: cert=%q key=%q", d.app.api.clientCertPath, d.app.api.clientKeyPath)
	}
	flushIconGDI.Call()
	gdiAfter := gdiHandleCount()
	if gdiAfter > gdiBefore {
		t.Fatalf("network browse/save GDI leak: before=%d after=%d", gdiBefore, gdiAfter)
	}
	t.Logf("network browse/save GDI before=%d after=%d", gdiBefore, gdiAfter)
}

func TestAPIEnvBulkEditorUnavailableCannotSave(t *testing.T) {
	d := apiUXWindow(t)
	a := &d.app.api
	a.environments = []apiEnvironment{{id: "env", name: "测试", vars: []apiVar{{key: "BASE_URL", value: "preserve"}}}}
	a.activeEnv = 0
	st := &apiEnvBulkModalState{d: d, envID: "env"}
	d.modal.apiEnvBulk = st
	st.Activate(nil, 0, apiEnvBulkSave)
	if len(a.environments[0].vars) != 1 || a.environments[0].vars[0].value != "preserve" {
		t.Fatal("unavailable editor erased variables")
	}
}

func TestAPIEnvBulkModalEnterGuardAndCue(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := polishModalWindow(t)
	defer d.closeModal()
	defer func() {
		if d.toastTimer != nil {
			d.toastTimer.Stop()
		}
	}()
	d.app.module = moduleAPI
	a := &d.app.api
	a.environments = []apiEnvironment{{id: "env-bulk", name: "批量环境", vars: []apiVar{
		{key: "BASE_URL", value: "https://old.example.com"},
	}}}
	a.activeEnv = 0
	if !d.openAPIEnvBulkEditor() {
		t.Fatal("openAPIEnvBulkEditor failed")
	}
	h := snapshotOwnedModal(t, d)
	st := d.modal.apiEnvBulk
	edit := ownedModalEdit(t, d)
	if d.modal.kind != modalAPIEnvBulk || !d.modal.open || st == nil || !st.ready || edit == 0 {
		t.Fatal("bulk env modal/edit not ready")
	}
	wantCue := "每行一个变量，例如：\nBASE_URL=https://api.example.com"
	if st.editor.Placeholder != wantCue || st.font == 0 || flatEditBoundFont(edit) != st.font {
		t.Fatalf("bulk edit cue/font not installed: cue=%q font=%x bound=%x", st.editor.Placeholder, st.font, flatEditBoundFont(edit))
	}
	if got := nativeEditText(edit); got != "BASE_URL=https://old.example.com" {
		t.Fatalf("bulk edit initial text=%q", got)
	}
	if got, _, _ := user32.NewProc("GetFocus").Call(); got != edit {
		t.Fatalf("bulk editor first focus=%x want edit=%x", got, edit)
	}

	// The native edit must share the shell background and reuse its brush.
	surf := testOffscreenSurface(t, d.px(32))
	brush := wapi.SendMessageW(h, 0x0133, surf.dc, edit)
	bg, _, _ := gdi32.NewProc("GetBkColor").Call(surf.dc)
	if brush == 0 || wapi.SendMessageW(h, 0x0133, surf.dc, edit) != brush || uint32(bg) != uint32(modalTheme(d.app.theme).Search.ColorRef()) {
		t.Fatalf("WM_CTLCOLOREDIT brush=%x background=%x", brush, bg)
	}

	// 编辑区内 Enter 只换行，不提交、不关闭。
	before := nativeEditText(edit)
	wapi.SendMessageW(edit, wapi.WM_KEYDOWN, vkReturn, 0)
	wapi.SendMessageW(edit, 0x0102, '\r', 0)
	if after := nativeEditText(edit); after == before || !strings.Contains(after, "\r\n") {
		t.Fatalf("Enter in bulk editor did not insert newline: %q", after)
	}
	// 窗口空白区按 Enter 也不得隐式保存/关闭。
	wapi.SendMessageW(h, wapi.WM_KEYDOWN, vkReturn, 0)
	if !d.modal.open || d.modal.kind != modalAPIEnvBulk {
		t.Fatal("WM_KEYDOWN VK_RETURN closed modalAPIEnvBulk silently")
	}

	// 保存失败：原文保留、内联错误显示、焦点回到编辑区，弹窗不关闭。
	setNativeEditText(edit, "broken\nother=1")
	clickOwnedModal(t, d, st.saveR)
	pumpMessages()
	if !d.modal.open || st.err == "" || !strings.Contains(st.err, "第 1 行") ||
		!strings.Contains(nativeEditText(edit), "broken") {
		t.Fatalf("invalid save state: open=%v err=%q text=%q", d.modal.open, st.err, nativeEditText(edit))
	}
	if got, _, _ := user32.NewProc("GetFocus").Call(); got != edit {
		t.Fatalf("invalid save lost edit focus: %x want %x", got, edit)
	}
	if a.environments[0].vars[0].value != "https://old.example.com" || len(a.environments[0].vars) != 1 {
		t.Fatalf("invalid save mutated state: %+v", a.environments[0].vars)
	}

	// 取消不写入。
	clickOwnedModal(t, d, st.cancelR)
	if d.modal.open {
		t.Fatal("cancel did not close modalAPIEnvBulk")
	}
	if a.environments[0].vars[0].value != "https://old.example.com" || len(a.environments[0].vars) != 1 {
		t.Fatalf("cancel mutated state: %+v", a.environments[0].vars)
	}

	// 保存成功才应用并关闭；受保护变量继续保留。
	a.environments[0].vars = append(a.environments[0].vars, apiVar{key: "token", value: "", secret: true, credRef: "cred-token-1"})
	if !d.openAPIEnvBulkEditor() {
		t.Fatal("reopen bulk editor failed")
	}
	snapshotOwnedModal(t, d)
	st = d.modal.apiEnvBulk
	edit = ownedModalEdit(t, d)
	setNativeEditText(edit, "BASE_URL=https://new.example.com")
	clickOwnedModal(t, d, st.saveR)
	got := a.environments[0].vars
	if d.modal.open || len(got) != 2 || got[0].key != "BASE_URL" || got[0].value != "https://new.example.com" ||
		!got[1].secret || got[1].credRef != "cred-token-1" {
		t.Fatalf("valid save did not apply and close: open=%v vars=%+v", d.modal.open, got)
	}

	// 重新打开：IME 组合中第一次 Esc 只取消候选，第二次 Esc 关闭。
	if !d.openAPIEnvBulkEditor() {
		t.Fatal("reopen bulk editor for IME failed")
	}
	snapshotOwnedModal(t, d)
	st = d.modal.apiEnvBulk
	edit = ownedModalEdit(t, d)
	wapi.SendMessageW(edit, 0x010D, 0, 0) // WM_IME_STARTCOMPOSITION
	before = st.editor.Value
	setNativeEditText(edit, "pin")
	if st.editor.Value != before {
		t.Fatal("IME composition changed the committed draft")
	}
	wapi.SendMessageW(edit, wapi.WM_KEYDOWN, vkEscape, 0)
	if !d.modal.open || st.editor.Value != before || nativeEditText(edit) != before {
		t.Fatal("first Esc during IME closed or kept composing")
	}
	wapi.SendMessageW(edit, wapi.WM_KEYDOWN, vkEscape, 0)
	if d.modal.open {
		t.Fatal("Esc after IME did not close bulk editor")
	}

	// 重新打开后通过 WM_CLOSE（右上角 × 的系统关闭路径）关闭并清状态。
	if !d.openAPIEnvBulkEditor() {
		t.Fatal("reopen bulk editor for close failed")
	}
	h = snapshotOwnedModal(t, d)
	wapi.SendMessageW(h, wmClose, 0, 0)
	if d.modal.open || d.modal.apiEnvBulk != nil {
		t.Fatal("WM_CLOSE did not clear bulk editor state")
	}
}
