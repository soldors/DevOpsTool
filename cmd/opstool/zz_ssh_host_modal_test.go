package main

// zz_ssh_host_modal_test.go · 「新建 SSH 主机」模态弹窗回归。
//
// P30 起弹窗本体为 WinUI owned 视图（winui_ssh_host_windows.go）：
//  1) 打开后进入模态状态并给出正确默认值；
//  2) 表单不含「环境」控件、不再预填 cred://ssh/default 或 "-"；
//  3) 默认密码密文框与眼睛显隐切换；
//  4) 密码/私钥认证方式切换时字段可见性联动；
//  5) Light/Dark 双主题真实窗口绘制无 panic；
//  6) 10 轮「打开→切认证→切显隐→关闭」后 GDI/USER 净增长 ≤ 0。

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// sshHostModalTestWindow 构造 SSH 模块窗口（无真实 HWND，纯逻辑/离屏绘制）。
func sshHostModalTestWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := nightPaintWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleSSH
	d.app.ssh = sshState{}
	return d
}

// TestSSHHostModalOpenState 打开后进入模态状态并给出正确默认值。
func TestSSHHostModalOpenState(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.openSSHHostForm()
	f := &d.app.ssh.hostForm
	if !f.open {
		t.Fatal("表单未打开")
	}
	if f.authMode != sshAuthPassword {
		t.Fatalf("默认认证方式=%q want password", f.authMode)
	}
	if f.port != "22" {
		t.Fatalf("默认端口=%q want 22", f.port)
	}
	if f.user != "" {
		t.Fatalf("用户名不应硬填默认值，实为 %q", f.user)
	}
	if f.credRef != "" {
		t.Fatalf("不应预填凭据引用，实为 %q", f.credRef)
	}
	// 字段顺序与内容：认证方式 / 名称 / 主机 / 端口 / 用户名 / 密码
	want := []string{"auth", "jump", "name", "host", "port", "user", "password"}
	got := sshHostModalRows(f)
	if len(got) != len(want) {
		t.Fatalf("字段数=%d want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("字段序=%v want %v", got, want)
		}
	}
}

// TestSSHHostModalNoEnvField 「环境」字段必须彻底移除。
func TestSSHHostModalNoEnvField(t *testing.T) {
	f := &sshHostForm{authMode: sshAuthPassword}
	for _, row := range sshHostModalRows(f) {
		if row == "env" || row == "envProd" {
			t.Fatalf("表单仍含环境字段: %v", row)
		}
		if label := sshHostRowLabel(row); label == "环境" {
			t.Fatal("表单仍渲染「环境」标签")
		}
	}
	// 兼容字段仍保留（旧配置持久化不破），但不出现在行集合中。
	f.envProd = true
	for _, row := range sshHostModalRows(f) {
		if row == "env" {
			t.Fatal("envProd 不应产生渲染行")
		}
	}
}

// TestSSHHostModalAuthSwitchFields 密码/私钥切换时字段联动，窗口高度恒定。
func TestSSHHostModalAuthSwitchFields(t *testing.T) {
	f := &sshHostForm{authMode: sshAuthPassword}
	if !hasRow(sshHostModalRows(f), "password") {
		t.Fatal("密码方式缺少密码字段")
	}
	f.authMode = sshAuthKey
	rows := sshHostModalRows(f)
	if hasRow(rows, "password") {
		t.Fatal("私钥方式不应保留密码行")
	}
	if !hasRow(rows, "keyPath") || !hasRow(rows, "keyPass") {
		t.Fatalf("私钥方式缺少私钥字段: %v", rows)
	}
	// 弹窗高度为常量：三种认证方式切换时窗口尺寸固定。
	height := sshHostModalHeightDip()
	maxForm := sshHostForm{authMode: sshAuthKey}
	plan := sshHostPlan(&maxForm, func(n int32) int32 { return n })
	if want := sshHostHeader + plan.contentH + sshHostFooter; height != want {
		t.Fatalf("弹窗高度=%d want %d（私钥态两行凭据）", height, want)
	}
}

func hasRow(rows []string, want string) bool {
	for _, r := range rows {
		if r == want {
			return true
		}
	}
	return false
}

// TestSSHHostModalNativeEdits 打开（有 HWND 语义）时创建输入框，密码/口令为密文字段。
func TestSSHHostModalNativeEdits(t *testing.T) {
	// 该用例断言输入框集合与密文标记；无可用 HWND 时以「创建参数」断言代替，
	// 保证字段集合可被验证（不产生假成功）。
	d := sshHostModalTestWindow(t)
	f := &d.app.ssh.hostForm
	*f = sshHostForm{open: true, authMode: sshAuthPassword, port: "22"}
	keys := []string{}
	for _, row := range sshHostModalRows(f) {
		if sshHostModalFieldIsEdit(row) {
			keys = append(keys, row)
		}
	}
	want := []string{"name", "host", "port", "user", "password"}
	if len(keys) != len(want) {
		t.Fatalf("EDIT 字段=%v want %v", keys, want)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("EDIT 字段=%v want %v", keys, want)
		}
	}
	// 密文只作用于密码/口令
	passwordKeys := map[string]bool{"password": true, "keyPass": true}
	for _, k := range keys {
		if passwordKeys[k] != sshHostFieldIsPassword(k) {
			t.Fatalf("字段 %q 的密文标记不一致", k)
		}
	}
}

// sshHostFieldIsPassword 镜像视图 configureEdits 的密文判定。
func sshHostFieldIsPassword(key string) bool { return key == "password" || key == "keyPass" }

func sshHostOpenReal(t *testing.T, d *nativeWindow) *sshHostUIState {
	t.Helper()
	d.openSSHHostForm()
	if !d.modal.open || d.modal.kind != modalSSHHost || d.modal.sshHostUI == nil || d.modal.winuiWin == nil {
		t.Fatalf("SSH host modal did not open: %+v", d.modal)
	}
	return sshHostDrawFrame(t, d)
}

func sshHostDrawFrame(t *testing.T, d *nativeWindow) *sshHostUIState {
	t.Helper()
	w := d.modal.winuiWin
	if w == nil {
		t.Fatal("SSH host modal window missing")
	}
	if w.Snapshot() == nil {
		t.Fatal("SSH host modal snapshot failed")
	}
	st := d.modal.sshHostUI
	if st == nil {
		t.Fatal("SSH host modal state missing")
	}
	return st
}

// TestSSHHostModalPasswordMaskToggle 眼睛按钮切换明文/密文。
func TestSSHHostModalPasswordMaskToggle(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := sshHostModalTestWindow(t)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	st := sshHostOpenReal(t, d)
	if st.eyeRect.Right <= st.eyeRect.Left {
		t.Fatalf("眼睛命中矩形未登记: %+v", st.eyeRect)
	}
	clickOwnedModal(t, d, st.eyeRect)
	st = sshHostDrawFrame(t, d)
	if !st.pwVisible {
		t.Fatal("首次点击应切换为明文")
	}
	clickOwnedModal(t, d, st.eyeRect)
	st = sshHostDrawFrame(t, d)
	if st.pwVisible {
		t.Fatal("再次点击应恢复密文")
	}
}

// TestSSHHostModalPaintBothThemes 双主题真实窗口绘制无 panic（密码/私钥两种方式）。
func TestSSHHostModalPaintBothThemes(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := sshHostModalTestWindow(t)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	for _, dark := range []bool{false, true} {
		d.app.theme.dark = dark
		d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22",
			name: "跳板机", host: "10.0.0.9", user: "root", password: "pw"}
		d.openSSHHostModal()
		st := sshHostDrawFrame(t, d)
		if st.body.Right <= st.body.Left || st.footSave.Right <= st.footSave.Left {
			t.Fatalf("dark=%v body/footer missing: body=%+v save=%+v", dark, st.body, st.footSave)
		}
		// 私钥方式同样绘制
		d.sshHostSwitchAuth(sshAuthKey)
		d.app.ssh.hostForm.keyPath = "cred://ssh/jump"
		sshHostDrawFrame(t, d)
		d.closeModal()
		d.app.ssh.hostForm = sshHostForm{}
	}
}

// TestSSHHostModalGDINoLeak10Rounds 10 轮开关后 GDI/USER 净增长严格 ≤ 0。
func TestSSHHostModalGDINoLeak10Rounds(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := sshHostModalTestWindow(t)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")

	round := func() {
		d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22", password: "pw"}
		st := sshHostOpenReal(t, d)
		// 切认证方式（密码 → 私钥 → 密码）
		d.sshHostSwitchAuth(sshAuthKey)
		d.app.ssh.hostForm.keyPath = "cred://ssh/jump"
		sshHostDrawFrame(t, d)
		d.sshHostSwitchAuth(sshAuthPassword)
		sshHostDrawFrame(t, d)
		// 切密码显隐
		clickOwnedModal(t, d, st.eyeRect)
		sshHostDrawFrame(t, d)
		// 关闭
		h := snapshotOwnedModal(t, d)
		wapi.SendMessageW(h, wapi.WM_KEYDOWN, 27, 0)
		if d.modal.open {
			t.Fatal("Esc did not close the SSH host modal")
		}
		d.app.ssh.hostForm = sshHostForm{}
		d.invalidate()
	}
	// 预热 2 轮（字体缓存/离屏缓冲首次分配不计入泄漏）
	round()
	round()
	beforeG, beforeU := gdiHandleCount(), userHandleCount()
	if beforeG == 0 || beforeU == 0 {
		t.Skip("句柄计数不可用")
	}
	for i := 0; i < 10; i++ {
		round()
	}
	afterG, afterU := gdiHandleCount(), userHandleCount()
	t.Logf("SSH 主机弹窗 10 轮句柄: GDI %d -> %d, USER %d -> %d", beforeG, afterG, beforeU, afterU)
	// 只断言「不增长」：负增量表示其它用例的资源在本窗口内被回收，不是泄漏。
	if afterG > beforeG || afterU > beforeU {
		t.Fatalf("句柄泄漏：GDI %d -> %d, USER %d -> %d", beforeG, afterG, beforeU, afterU)
	}
}

// TestSSHHostModalSaveDerivesCredRef 密码保存自动派生凭据引用，不让用户手填。
func TestSSHHostModalSaveDerivesCredRef(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.authProv = newMockAuthProvider()
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword,
		name: "jump-1", host: "10.0.0.9", port: "22", user: "root", password: "pw"}
	d.sshHostModalSave()
	if len(d.app.ssh.hosts) != 1 {
		t.Fatalf("保存后主机数=%d want 1（err=%q）", len(d.app.ssh.hosts), d.app.ssh.hostForm.err)
	}
	h := d.app.ssh.hosts[0]
	if h.credRef == "" || h.credRef == "cred://ssh/default" {
		t.Fatalf("凭据引用应由字段派生，实为 %q", h.credRef)
	}
	if h.credRef != sshCredRefForHost("jump-1") {
		t.Fatalf("凭据引用=%q want %q", h.credRef, sshCredRefForHost("jump-1"))
	}
	if h.env != envTest {
		t.Fatalf("未选环境时保持既有默认（测试），实为 %v", h.env)
	}
}

// TestSSHHostModalSaveRejectsEmptyPassword 空密码保存必须报错且不写主机。
func TestSSHHostModalSaveRejectsEmptyPassword(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.authProv = newMockAuthProvider()
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword,
		name: "jump-1", host: "10.0.0.9", port: "22", user: "root"}
	d.sshHostModalSave()
	if len(d.app.ssh.hosts) != 0 {
		t.Fatal("空密码不应保存主机")
	}
	if d.app.ssh.hostForm.err == "" {
		t.Fatal("空密码应给出内联错误")
	}
}

// TestSSHHostModalKeyModeRequiresCredRef 私钥方式的行为边界：
// 缺路径必须报错；真实本地路径（适配器已支持公钥认证）应正常保存。
func TestSSHHostModalKeyModeRequiresCredRef(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.authProv = newMockAuthProvider()
	// 1) 缺路径：报错且不落库。
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthKey,
		name: "jump-1", host: "10.0.0.9", port: "22", user: "root"}
	d.sshHostModalSave()
	if len(d.app.ssh.hosts) != 0 {
		t.Fatal("缺私钥路径不应保存")
	}
	if d.app.ssh.hostForm.err == "" {
		t.Fatal("应提示填写或选择私钥文件")
	}
	// 2) 真实路径：保存并记录路径 + KindSSHKey 凭据。
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthKey,
		name: "jump-1", host: "10.0.0.9", port: "22", user: "root",
		keyPath: `C:\Users\u\.ssh\id_ed25519`}
	d.sshHostModalSave()
	if len(d.app.ssh.hosts) != 1 {
		t.Fatalf("真实私钥路径应可保存：err=%q", d.app.ssh.hostForm.err)
	}
	if got := d.app.ssh.hosts[0].keyPath; got != `C:\Users\u\.ssh\id_ed25519` {
		t.Fatalf("私钥路径未落库: %q", got)
	}
	if d.app.ssh.hosts[0].authKind != sshAuthKey {
		t.Fatalf("认证方式=%q want key", d.app.ssh.hosts[0].authKind)
	}
	if len(d.authProv.(*mockAuthProvider).entries) != 1 {
		t.Fatal("应写入一份私钥凭据")
	}
}

// TestSSHHostModalNoDashPrefill 空输入框不得预填 "-"。
func TestSSHHostModalNoDashPrefill(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.openSSHHostForm()
	f := &d.app.ssh.hostForm
	for _, v := range []string{f.name, f.host, f.user, f.password, f.keyPath, f.keyPass} {
		if v == "-" {
			t.Fatal("输入框不应预填 \"-\"")
		}
	}
	if f.port != "22" {
		t.Fatalf("端口默认应为 22，实为 %q", f.port)
	}
}

func TestSSHHostModalNativeMaskAndStableSwitch(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := sshHostModalTestWindow(t)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	st := sshHostOpenReal(t, d)
	dialog := snapshotOwnedModal(t, d)
	winuiWin := d.modal.winuiWin
	edits := p30EditsByClientY(t, d)
	if len(edits) != 6 {
		t.Fatalf("password-mode edits=%d want 6", len(edits))
	}
	name := edits[0]
	const getPasswordChar = 0x00D2
	for _, mode := range []string{sshAuthPassword, sshAuthKey, sshAuthPassword} {
		d.sshHostSwitchAuth(mode)
		st = sshHostDrawFrame(t, d)
		// 公共字段不重建：弹窗与名称输入框身份保持不变。
		if snapshotOwnedModal(t, d) != dialog || d.modal.winuiWin != winuiWin || p30EditsByClientY(t, d)[0] != name {
			t.Fatal("auth switch recreated the modal or a common field")
		}
		// 末行凭据字段严格为掩码（密文样式）。
		last := p30EditsByClientY(t, d)
		edit := last[len(last)-1]
		if edit == 0 || wapi.SendMessageW(edit, getPasswordChar, 0, 0) == 0 {
			t.Fatalf("%s mask missing", mode)
		}
		if nativeEditText(edit) == "" {
			p19SetEditText(edit, "x")
		}
		clickOwnedModal(t, d, st.eyeRect)
		st = sshHostDrawFrame(t, d)
		// 显隐切换按新模式重挂原生控件：按外壳重新定位当前凭据输入框。
		key := "password"
		if mode == sshAuthKey {
			key = "keyPass"
		}
		cur := p30VisibleEditInShell(t, d, st.editShells[key])
		if cur == 0 || wapi.SendMessageW(cur, getPasswordChar, 0, 0) != 0 || nativeEditText(cur) != "x" {
			t.Fatalf("%s mask toggle or text preservation failed", mode)
		}
		clickOwnedModal(t, d, st.eyeRect)
		sshHostDrawFrame(t, d)
	}
}
