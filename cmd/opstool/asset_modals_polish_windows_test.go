package main

import (
	"errors"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

func polishModalWindow(t *testing.T) (*nativeWindow, uintptr) {
	t.Helper()
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState(), hwnd: parent}
	d.painter = newNativePainter(96, d.app.theme)
	// DPI changes replace the painter. Release the live one after child cleanup.
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.instance = wapi.GetModuleHandleW("")
	return d, parent
}

func setNativeEditText(edit uintptr, text string) {
	if edit == 0 {
		return
	}
	wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(text))))
}

func TestAssetsNewAPICollectionModalUpdatesAssetsList(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, parent := polishModalWindow(t)
	d.app.module = moduleAssets
	d.app.inventory.kind = "api"
	d.app.assets = nil
	d.app.api.collections = nil
	d.app.api.liveMode = false
	wapi.SetWindowPos(parent, 0, 0, 0, 1200, 800, 0x0002|0x0004)
	t.Cleanup(d.closeModal)

	d.dispatch(act("asset-new", "", 0))
	if !d.modal.open || d.modal.kind != modalInput || d.modal.title != "新建 API 集合" {
		t.Fatalf("asset-new on api category must open naming modal: open=%v kind=%v title=%q", d.modal.open, d.modal.kind, d.modal.title)
	}
	if len(d.app.api.collections) != 0 {
		t.Fatalf("collection created before submit: %+v", d.app.api.collections)
	}
	if d.modal.edit == 0 {
		t.Fatal("API collection modal missing native input")
	}
	setNativeEditText(d.modal.edit, "订单接口")
	d.modalAccept()
	if d.modal.open {
		t.Fatal("valid API collection name did not close modal")
	}
	if len(d.app.api.collections) != 1 {
		t.Fatalf("collections=%d want 1", len(d.app.api.collections))
	}
	coll := d.app.api.collections[0]
	if coll.name != "订单接口" || len(coll.reqs) != 0 {
		t.Fatalf("new collection should be clean and named: %+v", coll)
	}
	wantID := "api:" + coll.id
	found := false
	for _, a := range d.app.assets {
		if a.id == wantID && a.name == "订单接口" && a.kind == moduleAPI {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("assets list missing new collection card %q: %+v", wantID, d.app.assets)
	}
	if d.app.assetSelection != wantID {
		t.Fatalf("assetSelection=%q want %q", d.app.assetSelection, wantID)
	}
	if !strings.Contains(d.app.toast, "已新建 API 集合「订单接口」") {
		t.Fatalf("toast=%q", d.app.toast)
	}

	// 重名校验：弹窗保持打开且不重复创建。
	d.dispatch(act("asset-new", "", 0))
	if !d.modal.open || d.modal.edit == 0 {
		t.Fatal("second create modal did not open")
	}
	setNativeEditText(d.modal.edit, "订单接口")
	d.modalAccept()
	if !d.modal.open || d.modal.inlineErr == "" {
		t.Fatalf("duplicate top-level name must be rejected inline: open=%v err=%q", d.modal.open, d.modal.inlineErr)
	}
	if len(d.app.api.collections) != 1 {
		t.Fatalf("duplicate submit created collection: %d", len(d.app.api.collections))
	}
	d.closeModal()
}

func TestModalDropdownClosesOnScrollAndModalClose(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, parent := polishModalWindow(t)
	d.app.module = moduleSQL
	wapi.SetWindowPos(parent, 0, 0, 0, 1200, 760, 0x0002|0x0004)
	t.Cleanup(func() {
		d.closeMenuPopup()
		d.closeModal()
	})
	cd := newConnDialog()
	cd.live = true
	cd.driver = "PostgreSQL"
	d.conn = cd
	d.openConnModalFrame(cd)
	if !d.modal.open || d.modal.kind != modalConn || d.modal.hwnd == 0 {
		t.Fatal("connection modal did not open")
	}
	surface := testOffscreenSurface(t, d.modal.width)
	d.paintConnModal(surface.dc, box(0, 0, d.modal.width, d.modal.height))
	rects := d.modal.connSegRects["sshRoute"]
	if len(rects) == 0 {
		t.Fatal("SSH tunnel dropdown hit rect missing")
	}
	route := rects[0]
	openMenu := func() {
		t.Helper()
		if !d.connModalClick((route.Left+route.Right)/2, (route.Top+route.Bottom)/2) {
			t.Fatal("SSH tunnel click did not open menu")
		}
		if !d.explorerMenu.open || d.explorerMenuHwnd == 0 {
			t.Fatal("SSH tunnel menu not open")
		}
	}
	openMenu()
	var origin wapi.POINT
	if !wapi.ClientToScreen(d.modal.hwnd, &origin) {
		t.Fatal("ClientToScreen failed")
	}
	anchor := box(route.Left+origin.X, route.Top+origin.Y, route.Right-route.Left, route.Bottom-route.Top)
	menu := box(d.explorerMenu.x, d.explorerMenu.y, d.explorerMenu.rect.Right, d.explorerMenu.rect.Bottom)
	footerTop := origin.Y + d.modal.height - d.modal.connFooterH
	if menu.Bottom > anchor.Top || menu.Bottom > footerTop {
		t.Fatalf("menu must flip above control and clear footer: menu=%+v anchor=%+v footerTop=%d", menu, anchor, footerTop)
	}
	if menu.Left != anchor.Left || menu.Right-menu.Left < anchor.Right-anchor.Left {
		t.Fatalf("menu must align to control edge: menu=%+v anchor=%+v", menu, anchor)
	}
	if !d.explorerMenu.anchorSet || d.explorerMenu.anchor != anchor {
		t.Fatalf("menu anchor not recorded: set=%v anchor=%+v want=%+v", d.explorerMenu.anchorSet, d.explorerMenu.anchor, anchor)
	}

	// 滚轮：先关闭菜单，再由模态处理滚动。
	wapi.SendMessageW(d.modal.hwnd, 0x020A, uintptr(120<<16), 0)
	if d.explorerMenu.open || d.explorerMenuHwnd != 0 {
		t.Fatalf("menu stayed open after wheel: open=%v hwnd=%#x", d.explorerMenu.open, d.explorerMenuHwnd)
	}

	// 再次展开，模态内点击/关闭弹窗也必须联动关闭菜单。
	d.paintConnModal(surface.dc, box(0, 0, d.modal.width, d.modal.height))
	openMenu()
	wapi.SendMessageW(d.modal.hwnd, 0x0201, 0, uintptr(uint16(30))|uintptr(uint16(30))<<16)
	if d.explorerMenu.open || d.explorerMenuHwnd != 0 {
		t.Fatalf("menu stayed open after modal click: open=%v", d.explorerMenu.open)
	}
	d.paintConnModal(surface.dc, box(0, 0, d.modal.width, d.modal.height))
	openMenu()
	d.closeModal()
	if d.explorerMenu.open || d.explorerMenuHwnd != 0 {
		t.Fatalf("menu stayed open after modal close: open=%v hwnd=%#x", d.explorerMenu.open, d.explorerMenuHwnd)
	}
	if d.modal.open || d.modal.hwnd != 0 {
		t.Fatal("connection modal did not close")
	}
}

func TestSSHHostModalValidationBeforeCredentialWriteAndMask(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := uiGateWindow(96, false)
	t.Cleanup(d.painter.release)
	d.app.module = moduleSSH
	d.app.ssh.hosts = nil
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	wapi.SetWindowPos(d.hwnd, 0, 0, 0, 1000, 700, 0x0002|0x0004)
	d.authProv = newMockAuthProvider()
	t.Cleanup(func() {
		d.closeMenuPopup()
		d.closeModal()
	})
	d.openSSHHostForm()
	if !d.modal.open || d.modal.kind != modalSSHHost || len(d.modal.sshEdits) == 0 {
		t.Fatal("SSH host modal did not open")
	}
	editByKey := func(key string) uintptr {
		for i, k := range d.modal.sshFieldKeys {
			if k == key && i < len(d.modal.sshEdits) {
				return d.modal.sshEdits[i]
			}
		}
		return 0
	}
	const emGetPasswordChar = 0x00D2
	pw := editByKey("password")
	if pw == 0 || wapi.SendMessageW(pw, emGetPasswordChar, 0, 0) != editPasswordMaskChar {
		t.Fatalf("initial password mask=%#x want %#x", wapi.SendMessageW(pw, emGetPasswordChar, 0, 0), editPasswordMaskChar)
	}
	setNativeEditText(editByKey("name"), "jump-invalid")
	setNativeEditText(pw, "secret")
	if got := wapi.SendMessageW(pw, emGetPasswordChar, 0, 0); got != editPasswordMaskChar {
		t.Fatalf("WM_SETTEXT cleared password mask: %#x", got)
	}
	// 留空主机与用户名仅填密码点保存：必须在写入凭据前被拦截。
	d.sshHostModalSave()
	f := &d.app.ssh.hostForm
	if f.err == "" {
		t.Fatal("blank host/user must produce inline error")
	}
	if len(d.app.ssh.hosts) != 0 {
		t.Fatalf("invalid form created host: %+v", d.app.ssh.hosts)
	}
	mp := d.authProv.(*mockAuthProvider)
	if len(mp.entries) != 0 || len(mp.secrets) != 0 {
		t.Fatalf("credential written before validation: entries=%+v secrets=%+v", mp.entries, mp.secrets)
	}

	// 切换认证方式后密码/口令框仍严格为圆点掩码。
	d.sshHostSwitchAuth(sshAuthKey)
	var keyPass uintptr
	for i, k := range d.modal.sshFieldKeys {
		if k == "keyPass" && i < len(d.modal.sshEdits) {
			keyPass = d.modal.sshEdits[i]
		}
	}
	if keyPass == 0 || wapi.SendMessageW(keyPass, emGetPasswordChar, 0, 0) != editPasswordMaskChar {
		t.Fatalf("keyPass mask after auth switch=%#x", wapi.SendMessageW(keyPass, emGetPasswordChar, 0, 0))
	}
	setNativeEditText(keyPass, "passphrase")
	if got := wapi.SendMessageW(keyPass, emGetPasswordChar, 0, 0); got != editPasswordMaskChar {
		t.Fatalf("keyPass mask lost after WM_SETTEXT: %#x", got)
	}
	d.sshHostSwitchAuth(sshAuthPassword)
	pw = editByKey("password")
	if pw == 0 || wapi.SendMessageW(pw, emGetPasswordChar, 0, 0) != editPasswordMaskChar {
		t.Fatalf("password mask after switching back=%#x", wapi.SendMessageW(pw, emGetPasswordChar, 0, 0))
	}

	// 凭据写入后落盘失败：必须回滚，不留下孤儿凭据。
	d2 := sshHostModalTestWindow(t)
	d2.authProv = newMockAuthProvider()
	d2.app.ssh.hosts = []sshHost{{
		id: "jump-1", name: "jump-1", host: "10.0.0.9", port: "22", user: "root",
		credRef: "cred://ssh/jump-1", authKind: sshAuthPassword, live: true,
	}}
	if !d2.openSSHHostEditForm("jump-1") {
		t.Fatal("edit form did not open for rollback check")
	}
	d2.app.ssh.hostForm.password = "new-pass"
	d2.sshHostsErr = errors.New("disk full")
	d2.sshHostModalSave()
	if d2.app.ssh.hostForm.err == "" {
		t.Fatal("persistence failure should surface inline error")
	}
	if entries := d2.authProv.(*mockAuthProvider).entries; len(entries) != 0 {
		t.Fatalf("orphan credential left after persistence failure: %+v", entries)
	}
}

func TestModalPasswordEyeEmbeddedAndNoDoubleSubtract(t *testing.T) {
	// 数据库连接弹框
	d := uiGateWindow(96, false)
	t.Cleanup(d.painter.release)
	cd := newConnDialog()
	cd.driver = "PostgreSQL"
	cd.live = true
	d.conn = cd
	d.modal = modalDialog{
		open: true, kind: modalConn, width: d.connModalWidth(), height: d.connModalDesiredHeightFor(cd),
		conn: cd, pressed: -1, hover: -1,
		connSegRects: map[string][]wapi.RECT{}, connFooterBtns: map[string]wapi.RECT{},
	}
	l := d.connLayout()
	pwShell, okPw := l.fieldMap["password"]
	normalShell, okNormal := l.fieldMap["name"]
	if !okPw || !okNormal {
		t.Fatal("connection password/name shell missing")
	}
	if pwShell.Left != normalShell.Left || pwShell.Right != normalShell.Right {
		t.Fatalf("password shell double-inset: pw=%+v normal=%+v", pwShell, normalShell)
	}
	innerPw := d.flatSingleLineRect(pwShell, flatEditUI, d.px(connEyeTrailing))
	innerNormal := d.flatSingleLineRect(normalShell, flatEditUI, 0)
	if innerNormal.Right-innerPw.Right != d.px(connEyeTrailing) {
		t.Fatalf("connection password trailing subtract=%d want %d", innerNormal.Right-innerPw.Right, d.px(connEyeTrailing))
	}
	d.modal.connFieldKeys = d.modal.connFieldKeys[:0]
	d.modal.connEditRects = d.modal.connEditRects[:0]
	for _, field := range l.fields {
		d.modal.connFieldKeys = append(d.modal.connFieldKeys, field.key)
		d.modal.connEditRects = append(d.modal.connEditRects, field.shell)
	}
	surface := testOffscreenSurface(t, d.modal.width)
	d.paintConnModal(surface.dc, box(0, 0, d.modal.width, d.modal.height))
	eye := d.modal.connEyeRect
	if eye.Right <= eye.Left || eye.Left < pwShell.Left || eye.Right > pwShell.Right || eye.Top < pwShell.Top || eye.Bottom > pwShell.Bottom {
		t.Fatalf("connection eye not embedded inside password shell: eye=%+v shell=%+v", eye, pwShell)
	}
	// 滚动到眼睛行完全移出 body 视口：绘制受 body 裁剪，不越界到 Header/Footer。
	d.modal.height = d.px(260)
	d.modal.connScrollY = d.px(500)
	d.paintConnModal(surface.dc, box(0, 0, d.modal.width, d.modal.height))
	if rectIntersectionArea(d.modal.connEyeRect, d.modal.connBodyRect) != 0 {
		t.Fatalf("scrolled-out eye should be outside body: eye=%+v body=%+v", d.modal.connEyeRect, d.modal.connBodyRect)
	}

	// SSH 主机弹框
	d2 := uiGateWindow(96, false)
	t.Cleanup(d2.painter.release)
	d2.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22"}
	d2.modal = modalDialog{
		kind: modalSSHHost, open: true, width: d2.sshHostModalWidth(), height: d2.sshHostModalDesiredHeight(),
		pressed: -1, hover: -1,
		connSegRects: map[string][]wapi.RECT{}, sshFooterBtns: map[string]wapi.RECT{},
	}
	sshPw := d2.sshHostFieldShell("password")
	sshNormal := d2.sshHostFieldShell("user")
	if sshPw.Left != sshNormal.Left || sshPw.Right != sshNormal.Right {
		t.Fatalf("SSH password shell double-inset: pw=%+v normal=%+v", sshPw, sshNormal)
	}
	sshEye := d2.sshHostEyeRect()
	if sshEye.Right <= sshEye.Left || sshEye.Left < sshPw.Left || sshEye.Right > sshPw.Right || sshEye.Top < sshPw.Top || sshEye.Bottom > sshPw.Bottom {
		t.Fatalf("SSH eye not embedded inside password shell: eye=%+v shell=%+v", sshEye, sshPw)
	}
	sshInnerPw := d2.flatSingleLineRect(sshPw, flatEditUI, d2.px(sshHostEyeTrailing))
	sshInnerNormal := d2.flatSingleLineRect(sshNormal, flatEditUI, 0)
	if sshInnerNormal.Right-sshInnerPw.Right != d2.px(sshHostEyeTrailing) {
		t.Fatalf("SSH password trailing subtract=%d want %d", sshInnerNormal.Right-sshInnerPw.Right, d2.px(sshHostEyeTrailing))
	}
	surface2 := testOffscreenSurface(t, d2.px(640))
	d2.paintSSHHostModal(surface2.dc, box(0, 0, d2.modal.width, d2.modal.height))
	paintedEye := d2.modal.sshEyeRect
	if paintedEye != sshEye || paintedEye.Left < sshPw.Left || paintedEye.Right > sshPw.Right {
		t.Fatalf("SSH painted eye mismatch: painted=%+v want=%+v", paintedEye, sshEye)
	}
}

func TestAssetsAddMenuAnchorsUpwardToButton(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, parent := polishModalWindow(t)
	d.app.module = moduleAssets
	d.app.inventory.kind = "all"
	d.app.inventory.addBtnRect = wapi.RECT{}
	wapi.SetWindowPos(parent, 0, 0, 0, 1200, 800, 0x0002|0x0004)
	t.Cleanup(d.closeMenuPopup)
	surface := testOffscreenSurface(t, d.px(800))
	side := box(0, 0, d.px(SidebarDefaultWidth), d.px(800))
	d.paintAssetsSidebar(surface.dc, side)
	btn := d.app.inventory.addBtnRect
	if btn.Right <= btn.Left || btn.Bottom <= btn.Top || btn.Right > side.Right || btn.Bottom > side.Bottom {
		t.Fatalf("paintAssetsSidebar did not record addBtnRect: btn=%+v side=%+v", btn, side)
	}
	d.assetsNewForKind()
	if !d.explorerMenu.open || d.explorerMenuHwnd == 0 {
		t.Fatal("new asset menu did not open")
	}
	var origin wapi.POINT
	if !wapi.ClientToScreen(parent, &origin) {
		t.Fatal("ClientToScreen failed")
	}
	anchor := box(btn.Left+origin.X, btn.Top+origin.Y, btn.Right-btn.Left, btn.Bottom-btn.Top)
	menu := box(d.explorerMenu.x, d.explorerMenu.y, d.explorerMenu.rect.Right, d.explorerMenu.rect.Bottom)
	if menu.Bottom > anchor.Top || menu.Bottom < anchor.Top-d.px(4) {
		t.Fatalf("menu must open tightly upward from button: menu=%+v anchor=%+v", menu, anchor)
	}
	if menu.Left != anchor.Left {
		t.Fatalf("menu must left-align with button: menu=%+v anchor=%+v", menu, anchor)
	}
	if !d.explorerMenu.anchorSet || d.explorerMenu.anchor != anchor || !d.explorerMenu.anchorUp || !d.explorerMenu.anchorAlignLeft {
		t.Fatalf("menu anchor metadata mismatch: set=%v anchor=%+v up=%v left=%v", d.explorerMenu.anchorSet, d.explorerMenu.anchor, d.explorerMenu.anchorUp, d.explorerMenu.anchorAlignLeft)
	}
	d.closeMenuPopup()
}
