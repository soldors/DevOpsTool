package main

// p30_ssh_host_test.go：P30 SSH 主机弹窗迁移专项回归与三窗交替压测。
// 覆盖真实 owned HWND 下的保存失败保留可纠正草稿、滚轮滚动边界与隐藏控件、
// Esc 关闭/再次打开/属主销毁，以及 TestP30 三窗交替开合 30 轮的句柄净增长。

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/twgh/xcgui/wapi"
)

func p30SSHHostSetup(t *testing.T) (*nativeWindow, func()) {
	t.Helper()
	parent := v22CreateParent(t)
	d := sshHostModalTestWindow(t)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.authProv = newMockAuthProvider()
	return d, func() {}
}

func TestP30SSHHostSaveFailureKeepsEditableDraftAndMask(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := p30SSHHostSetup(t)
	prov := newMockAuthProvider()
	prov.failPut = true
	d.authProv = prov
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22"}
	d.openSSHHostModal()
	if !d.modal.open || d.modal.sshHostUI == nil {
		t.Fatal("SSH host modal did not open")
	}
	draw := func() *sshHostUIState { return sshHostDrawFrame(t, d) }
	st := draw()
	edits := p30EditsByClientY(t, d)
	if len(edits) != 6 {
		t.Fatalf("edits=%d want 6 (name,host,port,user,group,password)", len(edits))
	}
	p19SetEditText(edits[0], "p30-gateway")
	p19SetEditText(edits[1], "10.0.0.9")
	p19SetEditText(edits[2], "22")
	p19SetEditText(edits[3], "ops")
	p19SetEditText(edits[5], "pw-secret")
	st = draw()
	clickOwnedModal(t, d, st.footSave)
	st = draw()
	if !d.modal.open {
		t.Fatal("failed save must keep the modal open")
	}
	f := &d.app.ssh.hostForm
	if f.err == "" {
		t.Fatal("failed save must surface an inline error")
	}
	if f.name != "p30-gateway" || f.host != "10.0.0.9" || f.user != "ops" || f.password != "pw-secret" {
		t.Fatalf("failed save dropped the editable draft: %+v", f)
	}
	if len(d.authProv.(*mockAuthProvider).entries) != 0 {
		t.Fatal("failed save wrote a credential")
	}
	// 修复存储后同一草稿可直接保存成功。
	prov.failPut = false
	clickOwnedModal(t, d, st.footSave)
	if d.modal.open {
		t.Fatal("retry save did not close the modal")
	}
	h := d.sshHostByID("p30-gateway")
	if h == nil || h.credRef != sshCredRefForHost("p30-gateway") {
		t.Fatalf("retry save failed: %+v err=%q", h, f.err)
	}
}

func TestP30SSHHostTestConnectionDemoFeedbackAndLateCallbackGuard(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := p30SSHHostSetup(t)
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22",
		name: "p30-demo", host: "10.0.0.9", user: "ops", password: "pw"}
	d.openSSHHostModal()
	if !d.modal.open || d.modal.sshHostUI == nil {
		t.Fatal("SSH host modal did not open")
	}
	draw := func() *sshHostUIState { return sshHostDrawFrame(t, d) }
	st := draw()
	// 无 sshLive：演示模式仅校验表单。
	clickOwnedModal(t, d, st.footTest)
	draw()
	if d.app.ssh.hostForm.tested != "演示模式，仅校验表单" {
		t.Fatalf("demo test feedback=%q", d.app.ssh.hostForm.tested)
	}
	// 关闭弹窗后，迟到的回调写回必须被视图生存期守卫拦截（无 panic、无写入）。
	dialog := d.modal.sshHostUI
	wapi.SendMessageW(snapshotOwnedModal(t, d), wapi.WM_KEYDOWN, 27, 0)
	if d.modal.open || d.modal.sshHostUI != nil {
		t.Fatal("Esc did not close the SSH host modal")
	}
	generation := dialog.testGeneration
	// 再次打开：表单已由关闭清理清空，新视图是全新实例。
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22"}
	d.openSSHHostModal()
	st2 := draw()
	if st2 == dialog {
		t.Fatal("reopened modal must use a fresh view state")
	}
	dialog.finishTest(generation, sshAuthPassword, "", false, "stale")
	if d.app.ssh.hostForm.tested != "" {
		t.Fatalf("stale feedback survived reopen: %q", d.app.ssh.hostForm.tested)
	}
	d.closeModal()
}

func TestP30SSHHostWheelScrollClampsAndHidesEdits(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := p30SSHHostSetup(t)
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthKey, port: "22",
		name: "p30-scroll", host: "10.0.0.9", user: "ops", keyPath: `C:\k\id`, keyPass: "pp"}
	d.openSSHHostModal()
	if !d.modal.open || d.modal.sshHostUI == nil {
		t.Fatal("SSH host modal did not open")
	}
	// 压低窗口高度，强制出现滚动。
	h := snapshotOwnedModal(t, d)
	dpi := d.modal.winuiWin.DPI()
	shortH := (int32(300)*dpi + 48) / 96
	wapi.MoveWindow(h, 0, 0, (int32(560)*dpi+48)/96, shortH, false)
	draw := func() *sshHostUIState { return sshHostDrawFrame(t, d) }
	st := draw()
	if st.contentH <= st.body.Bottom-st.body.Top {
		t.Skip("modal already fits; scroll not exercised")
	}
	nameShell, ok := st.editShells["name"]
	if !ok {
		t.Fatal("name shell missing")
	}
	// 多次向下滚轮：滚动收敛到底部后，顶部名称输入框移出视口（不接收 Tab）。
	for i := 0; i < 20; i++ {
		p19Wheel(h, -120)
		draw()
	}
	maxScroll := st.contentH - (st.body.Bottom - st.body.Top)
	if st.scrollY != maxScroll {
		t.Fatalf("scrollY=%d want max %d", st.scrollY, maxScroll)
	}
	if p30VisibleEditInShell(t, d, nameShell) != 0 {
		t.Fatal("scrolled-out name edit must be hidden (no Tab target)")
	}
	// 向上滚轮恢复，名称输入框回到视口。
	for i := 0; i < 20; i++ {
		p19Wheel(h, 120)
		draw()
	}
	if st.scrollY != 0 {
		t.Fatalf("scrollY=%d want 0", st.scrollY)
	}
	if p30VisibleEditInShell(t, d, nameShell) == 0 {
		t.Fatal("name edit did not return with the scroll")
	}
	d.closeModal()
}

// p30VisibleEditInShell 返回外壳内当前可见的原生输入框；无则返回 0。
func p30VisibleEditInShell(t *testing.T, d *nativeWindow, shell gfx.Rect) uintptr {
	t.Helper()
	h := snapshotOwnedModal(t, d)
	for _, e := range p19OwnedModalEdits(t, d) {
		if !wapi.IsWindowVisible(e) {
			continue
		}
		x, y, w, hh := p19ControlRect(e, h)
		cx, cy := x+w/2, y+hh/2
		if cx >= shell.Left && cx < shell.Right && cy >= shell.Top && cy < shell.Bottom {
			return e
		}
	}
	return 0
}

func TestP30SSHHostOwnerDestroyClosesAndReopen(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := p30SSHHostSetup(t)
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22"}
	d.openSSHHostModal()
	if !d.modal.open || d.modal.sshHostUI == nil {
		t.Fatal("SSH host modal did not open")
	}
	// 销毁属主：弹窗必须同步清理，宿主不残留状态。
	destroy := user32.NewProc("DestroyWindow")
	if destroy.Find() != nil {
		t.Skip("user32 unavailable")
	}
	destroy.Call(d.hwnd)
	pumpMessages()
	if d.modal.open || d.modal.winuiWin != nil || d.modal.sshHostUI != nil {
		t.Fatal("owner destroy left the modal state behind")
	}
	// 重新创建属主并再次打开。
	d.hwnd = v22CreateParent(t)
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22"}
	d.openSSHHostModal()
	if !d.modal.open || d.modal.sshHostUI == nil || d.modal.winuiWin == nil {
		t.Fatal("reopen after owner destroy failed")
	}
	sshHostDrawFrame(t, d)
	d.closeModal()
}

// TestP30ThreeModalsAlternateThirtyRounds 交替开合三窗各 30 轮：同状态下
// GDI/USER 净增长 ≤ 0。每轮内三种弹窗各开合一次，操作路径覆盖各自的
// 分段/开关/输入回填，保证等价状态比较。
func TestP30ThreeModalsAlternateThirtyRounds(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d)
	defer d.closeModal()
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSSH
	d.authProv = newMockAuthProvider()
	d.liveDataDir = t.TempDir()
	t.Setenv("USERPROFILE", filepath.Join(t.TempDir(), "missing"))
	config := p30WriteConfig(t, 1)

	cycle := func(i int) {
		// 1) API 认证：开 → 切方式 → 输入 → Esc。
		a := &d.app.api
		a.authStyle, a.credRef = "bearer", ""
		d.openAuthModal()
		if !d.modal.open || d.modal.apiAuth == nil {
			t.Fatal("auth modal did not open")
		}
		apiAuthDrawFrame(t, d)
		d.apiAuthSetDraftStyle([]string{"none", "bearer", "basic", "apikey"}[i%4])
		apiAuthDrawFrame(t, d)
		wapi.SendMessageW(snapshotOwnedModal(t, d), wapi.WM_KEYDOWN, 27, 0)
		if d.modal.open {
			t.Fatal("auth modal did not close")
		}
		// 2) SSH 配置导入：开 → 解析 → Esc。
		d.app.ssh.configImport = sshConfigImportState{}
		d.openSSHConfigImport()
		if !d.modal.open || d.modal.configUI == nil {
			t.Fatal("import modal did not open")
		}
		edits := p30EditsByClientY(t, d)
		p19SetEditText(edits[0], config)
		ui := p30ImportDraw(t, d)
		clickOwnedModal(t, d, ui.parseR)
		p30ImportDraw(t, d)
		wapi.SendMessageW(snapshotOwnedModal(t, d), wapi.WM_KEYDOWN, 27, 0)
		if d.modal.open {
			t.Fatal("import modal did not close")
		}
		// 3) SSH 主机：开 → 切认证 → 切显隐 → Esc。
		d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22", password: "pw"}
		d.openSSHHostModal()
		if !d.modal.open || d.modal.sshHostUI == nil {
			t.Fatal("host modal did not open")
		}
		hostUI := sshHostDrawFrame(t, d)
		d.sshHostSwitchAuth([]string{sshAuthPassword, sshAuthKey, sshAuthAgent}[i%3])
		sshHostDrawFrame(t, d)
		if i%3 == 0 {
			clickOwnedModal(t, d, hostUI.eyeRect)
			sshHostDrawFrame(t, d)
		}
		wapi.SendMessageW(snapshotOwnedModal(t, d), wapi.WM_KEYDOWN, 27, 0)
		if d.modal.open {
			t.Fatal("host modal did not close")
		}
		d.app.ssh.hostForm = sshHostForm{}
	}
	cycle(0)
	cycle(1)
	flushIconGDI.Call()
	beforeG, beforeU := gdiHandleCount(), userHandleCount()
	if beforeG == 0 || beforeU == 0 {
		t.Skip("handle counters unavailable")
	}
	for i := 0; i < 30; i++ {
		cycle(i)
	}
	flushIconGDI.Call()
	afterG, afterU := gdiHandleCount(), userHandleCount()
	t.Logf("TestP30 30 rounds GDI %d -> %d USER %d -> %d", beforeG, afterG, beforeU, afterU)
	if afterG > beforeG || afterU > beforeU {
		t.Fatalf("handle growth across 30 alternating rounds: GDI %d -> %d USER %d -> %d", beforeG, afterG, beforeU, afterU)
	}
}

func TestP30SSHHostKeepaliveIndependentOfEnvironment(t *testing.T) {
	d := sshHostModalTestWindow(t)
	f := &d.app.ssh.hostForm
	*f = sshHostForm{open: true, editingHostID: "demo", env: envProd, envSet: true, envProd: true}
	st := &sshHostUIState{d: d}
	d.modal.sshHostUI = st
	for i, expected := range []int{0, -1, 15, 30, 60} {
		f.keepaliveSec = 77
		st.Activate(nil, 0, sshHostKeepaliveCmdBase+host.CommandID(i))
		if f.keepaliveSec != expected || f.env != envProd {
			t.Errorf("keepalive choice %d routed to wrong field", i)
		}
	}
}

func TestP30SSHHostRejectsLateTestAndRemovedTarget(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := p30SSHHostSetup(t)
	defer d.closeModal()
	d.app.ssh.hosts = []sshHost{{id: "demo", name: "demo", host: "demo.invalid", port: "22", user: "test", authKind: sshAuthPassword}}
	if !d.openSSHHostEditForm("demo") {
		t.Fatal("open")
	}
	st := sshHostDrawFrame(t, d)
	gen := st.testGeneration
	st.edits["host"].Value = "changed.invalid"
	st.finishTest(gen, sshAuthPassword, "", false, "stale")
	if d.app.ssh.hostForm.tested != "" {
		t.Error("late probe updated changed target")
	}
	st.edits["password"].Value = "synthetic"
	d.app.ssh.hosts = nil
	d.sshHostModalSave()
	if !d.modal.open || d.app.ssh.hostForm.err == "" || len(d.authProv.(*mockAuthProvider).entries) > 0 {
		t.Error("save was not rejected before credential write")
	}
	d.closeModal()
	if st.edits["password"].Value != "" {
		t.Error("closed editor retained secret")
	}
}
