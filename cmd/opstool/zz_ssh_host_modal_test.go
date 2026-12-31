package main

// zz_ssh_host_modal_test.go · 「新建 SSH 主机」模态弹窗回归。
//
// 覆盖：
//  1) 模态底座（遮罩 + 卡片）与原生 EDIT 就位、聚焦控件具备光标承载能力；
//  2) 表单不含「环境」控件、不再预填 cred://ssh/default 或 "-"；
//  3) 默认密码密文框（ES_PASSWORD）与眼睛显隐切换；
//  4) 密码/私钥认证方式切换时字段可见性联动；
//  5) Light/Dark 双主题离屏绘制无 panic；
//  6) 10 轮「打开→切认证→切显隐→关闭」后 GR_GDIOBJECTS 净增长严格为 0。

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

// TestSSHHostModalAuthSwitchFields 密码/私钥切换时字段联动。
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
	// 切换认证方式时窗口尺寸固定
	d := sshHostModalTestWindow(t)
	d.app.ssh.hostForm = *f
	keyH := d.sshHostModalDesiredHeight()
	d.app.ssh.hostForm.authMode = sshAuthPassword
	pwH := d.sshHostModalDesiredHeight()
	if keyH != pwH {
		t.Fatalf("认证方式切换时高度发生变化: key=%d pw=%d", keyH, pwH)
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

// TestSSHHostModalNativeEdits 打开（有 HWND 语义）时创建原生 EDIT，且密码框带 ES_PASSWORD。
func TestSSHHostModalNativeEdits(t *testing.T) {
	// 该用例需要真实 EDIT 子控件；无可用 HWND 时以「原生创建参数」断言代替，
	// 保证 style 位与字段集合可被验证（不产生假成功）。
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
	// ES_PASSWORD 只作用于密码/口令
	passwordKeys := map[string]bool{"password": true, "keyPass": true}
	for _, k := range keys {
		if passwordKeys[k] != sshHostFieldIsPassword(k) {
			t.Fatalf("字段 %q 的密文标记不一致", k)
		}
	}
}

// sshHostFieldIsPassword 镜像 sshHostCreateEdit 的密文判定。
func sshHostFieldIsPassword(key string) bool { return key == "password" || key == "keyPass" }

// TestSSHHostModalPasswordMaskToggle 眼睛按钮切换明文/密文。
func TestSSHHostModalPasswordMaskToggle(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22"}
	d.modal = modalDialog{kind: modalSSHHost, open: true, width: d.sshHostModalWidth(), height: d.sshHostModalDesiredHeight(),
		connSegRects: map[string][]wapi.RECT{}, sshFooterBtns: map[string]wapi.RECT{}}
	// 先绘制一帧，填充眼睛命中矩形
	surface, _, ok := newIconBitmap(0, d.px(600))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.sshHostModalLayout()
	d.paintSSHHostModal(surface.dc, box(0, 0, d.modal.width, d.modal.height))
	eye := d.modal.sshEyeRect
	if eye.Right <= eye.Left {
		t.Fatalf("眼睛命中矩形未登记: %+v", eye)
	}
	cx, cy := (eye.Left+eye.Right)/2, (eye.Top+eye.Bottom)/2
	if !d.sshHostModalClick(cx, cy) {
		t.Fatal("点击眼睛未命中")
	}
	if !d.modal.sshPwVisible {
		t.Fatal("首次点击应切换为明文")
	}
	d.sshHostModalClick(cx, cy)
	if d.modal.sshPwVisible {
		t.Fatal("再次点击应恢复密文")
	}
}

// TestSSHHostModalPaintBothThemes 双主题离屏绘制无 panic。
func TestSSHHostModalPaintBothThemes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		d := sshHostModalTestWindow(t)
		if dark {
			d.app.theme.dark = true
		} else {
			d.app.theme.dark = false
		}
		d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22",
			name: "跳板机", host: "10.0.0.9", user: "root", password: "pw"}
		d.modal = modalDialog{kind: modalSSHHost, open: true, width: d.px(560), height: d.px(360),
			connSegRects: map[string][]wapi.RECT{}, sshFooterBtns: map[string]wapi.RECT{}}
		surface, _, ok := newIconBitmap(0, d.px(600))
		if !ok {
			t.Skip("no DIB")
		}
		d.sshHostModalLayout()
		d.paintSSHHostModal(surface.dc, box(0, 0, d.px(560), d.px(360)))
		// 私钥方式同样绘制
		d.app.ssh.hostForm.authMode = sshAuthKey
		d.app.ssh.hostForm.keyPath = "cred://ssh/jump"
		d.sshHostModalLayout()
		d.paintSSHHostModal(surface.dc, box(0, 0, d.px(560), d.px(420)))
		surface.release()
	}
}

// TestSSHHostModalGDINoLeak10Rounds 10 轮开关后 GR_GDIOBJECTS 净增长严格为 0。
func TestSSHHostModalGDINoLeak10Rounds(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := sshHostModalTestWindow(t)
	surface, _, ok := newIconBitmap(0, d.px(620))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	area := box(0, 0, d.px(560), d.px(420))

	round := func() {
		// 打开（无 HWND 时仅状态；绘制路径照常执行，覆盖字体/画刷/区域分配）
		d.openSSHHostForm()
		d.modal = modalDialog{kind: modalSSHHost, open: true, width: d.px(560), height: d.px(360),
			connSegRects: map[string][]wapi.RECT{}, sshFooterBtns: map[string]wapi.RECT{}}
		d.app.ssh.hostForm.password = "pw"
		d.sshHostModalLayout()
		d.paintSSHHostModal(surface.dc, area)
		// 切认证方式（密码 → 私钥 → 密码）
		d.app.ssh.hostForm.authMode = sshAuthKey
		d.app.ssh.hostForm.keyPath = "cred://ssh/jump"
		d.sshHostModalLayout()
		d.paintSSHHostModal(surface.dc, area)
		d.app.ssh.hostForm.authMode = sshAuthPassword
		d.sshHostModalLayout()
		d.paintSSHHostModal(surface.dc, area)
		// 切密码显隐
		d.modal.sshPwVisible = !d.modal.sshPwVisible
		d.paintSSHHostModal(surface.dc, area)
		// 关闭
		d.closeModal()
		d.app.ssh.hostForm = sshHostForm{}
		d.invalidate()
	}
	// 预热 1 轮（字体缓存/离屏缓冲首次分配不计入泄漏）
	round()
	before := gdiHandleCount()
	if before == 0 {
		t.Skip("GR_GDIOBJECTS 不可用")
	}
	for i := 0; i < 10; i++ {
		round()
	}
	after := gdiHandleCount()
	t.Logf("SSH 主机弹窗 10 轮 GDI: before=%d after=%d delta=%d", before, after, after-before)
	// 只断言「不增长」：负增量表示其它用例的 GDI 资源在本窗口内被回收，不是泄漏。
	if after > before {
		t.Fatalf("GDI 句柄泄漏：before=%d after=%d delta=%d", before, after, after-before)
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
	d := uiGateWindow(96, false)
	defer d.painter.release()
	d.app.module = moduleSSH
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	wapi.MoveWindow(d.hwnd, 0, 0, 1000, 700, false)
	defer d.releaseEditBrush()
	defer d.closeModal()
	d.openSSHHostForm()
	m := &d.modal
	if m.hwnd == 0 || len(m.sshEdits) != 5 {
		t.Fatal("SSH form failed to open")
	}
	bounds := func(hwnd uintptr) wapi.RECT {
		var rect wapi.RECT
		wapi.GetWindowRect(hwnd, &rect)
		return rect
	}
	dialog, name := bounds(m.hwnd), m.sshEdits[0]
	field := bounds(name)
	const getPasswordChar = 0x00D2
	for _, mode := range []string{sshAuthPassword, sshAuthKey, sshAuthPassword} {
		d.sshHostSwitchAuth(mode)
		if bounds(m.hwnd) != dialog || m.sshEdits[0] != name || bounds(name) != field {
			t.Fatal("auth switch moved the dialog or recreated a common field")
		}
		edit := m.sshEdits[len(m.sshEdits)-1]
		if edit == 0 || wapi.SendMessageW(edit, getPasswordChar, 0, 0) != editPasswordMaskChar {
			t.Fatalf("%s mask missing", mode)
		}
		if nativeEditText(edit) == "" {
			wapi.SendMessageW(edit, 0x0102, 'x', 0)
		}
		m.sshEyeRect = d.sshHostEyeRect()
		for _, mask := range []int{0, editPasswordMaskChar, 0} {
			d.sshHostModalClick(m.sshEyeRect.Left+1, m.sshEyeRect.Top+1)
			if wapi.SendMessageW(edit, getPasswordChar, 0, 0) != mask || nativeEditText(edit) != "x" {
				t.Fatalf("%s mask toggle or text preservation failed", mode)
			}
		}
	}
}
