package main

// zz_ssh_bugfix_batch_test.go · 真机复核 8 项缺陷的回归断言。
//
// 覆盖：
//  1) 空态主按钮「+ 新建主机」命中与分发一致（能打开新建弹窗）；
//  2) 密码框默认掩码态、掩码字符可见、眼睛在输入框外、切换明文/密文；
//  3) 密码认证主机徽标为 SSH（非 KEY），私钥主机为 KEY；
//  4) 终端 ANSI/CSI（含 Bracketed Paste）与 OSC 跨包解析不残留控制码；
//  5) 「测试连接」反馈带与所有输入框零重叠；
//  6) 指纹确认走统一模态、侧栏 EDIT 隐藏、指纹完整不截断、状态栏文案正确；
//  7) 底部提示符随会话动态生成；
//  8) SSH 侧栏 Placeholder 与左右空态文案分层；
//  9) 10 轮开窗/切显隐/反馈/指纹窗 GDI 净增长为 0。

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/twgh/xcgui/wapi"
)

// ---------- 1) 空态主按钮 ----------

func TestSSHBugEmptyPrimaryButtonOpensForm(t *testing.T) {
	d := sshHostModalTestWindow(t)
	d.app.ssh.hosts = nil
	area := v5WorkArea(1200, 800)
	d.hits.reset()
	d.paintSSH(0, area)

	var btn wapi.RECT
	for _, h := range d.hits.regions {
		if h.action.kind == "ssh-host-empty-new" {
			btn = h.rect
			break
		}
	}
	if btn.Right <= btn.Left {
		t.Fatal("主区空态未登记「+ 新建主机」命中")
	}
	// 点击必须真的打开新建主机弹窗（此前绘制用 ssh-host-empty-new、
	// 分发只认 ssh-host-new-empty，导致点击无反应）。
	d.dispatch(act("ssh-host-empty-new", "", 0))
	if !d.app.ssh.hostForm.open {
		t.Fatal("点击空态主按钮未打开新建主机弹窗")
	}
	if d.app.ssh.hostForm.authMode != sshAuthPassword {
		t.Fatalf("新建弹窗默认认证=%q want password", d.app.ssh.hostForm.authMode)
	}
}

// ---------- 2) 密码框掩码与内嵌眼睛 ----------

func TestSSHBugPasswordMaskedByDefaultAndEyeEmbedded(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := sshHostModalTestWindow(t)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.openSSHHostForm()
	if !d.modal.open || d.modal.sshHostUI == nil || d.modal.winuiWin.Snapshot() == nil {
		t.Fatal("SSH host modal did not open")
	}
	st := d.modal.sshHostUI
	if st.pwVisible {
		t.Fatal("弹窗打开默认必须是密文态（不得明文）")
	}
	// 掩码字符必须是可见字形，不能用 ES_PASSWORD 常量 0x0080（控制字符→空白）。
	if editPasswordMaskChar < 0x21 || editPasswordMaskChar == 0x0080 {
		t.Fatalf("掩码字符非法: %#x", editPasswordMaskChar)
	}
	// 眼睛内嵌在密码输入框外壳右侧内部。
	shell, ok := st.editShells["password"]
	eye := st.eyeRect
	if !ok || shell.Right <= shell.Left || eye.Right <= eye.Left {
		t.Fatalf("密码框/眼睛矩形无效 shell=%+v eye=%+v", shell, eye)
	}
	if eye.Left < shell.Left || eye.Right > shell.Right || eye.Top < shell.Top || eye.Bottom > shell.Bottom {
		t.Fatalf("眼睛未内嵌：eye=%+v shell=%+v", eye, shell)
	}
	// 眼睛不得越出卡片右缘。
	if eye.Right > st.width {
		t.Fatalf("眼睛越出卡片：eye.Right=%d width=%d", eye.Right, st.width)
	}
	// 点眼睛切明文，再点回密文。
	clickOwnedModal(t, d, eye)
	st = sshHostDrawFrame(t, d)
	if !st.pwVisible {
		t.Fatal("点眼睛后应切到明文态")
	}
	clickOwnedModal(t, d, eye)
	st = sshHostDrawFrame(t, d)
	if st.pwVisible {
		t.Fatal("再次点眼睛应回到密文态")
	}
}

// TestSSHBugMaskedPaintNotBlank 掩码态真实窗口绘制密码区非全白（不得整框空白）。
func TestSSHBugMaskedPaintNotBlank(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := sshHostModalTestWindow(t)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22", password: "secret-password"}
	d.openSSHHostModal()
	if !d.modal.open || d.modal.sshHostUI == nil {
		t.Fatal("SSH host modal did not open")
	}
	d.app.theme.dark = false
	st := sshHostDrawFrame(t, d)
	snap := d.modal.winuiWin.Snapshot()
	if snap == nil {
		t.Fatal("snapshot failed")
	}
	// 密码行外壳内应有描边等非纯白像素（掩码态不是整块留白）。
	shell := st.editShells["password"]
	nonWhite := 0
	w := snap.Bounds().Dx()
	for y := int(shell.Top); y < int(shell.Bottom) && y < snap.Bounds().Dy(); y++ {
		for x := int(shell.Left); x < int(shell.Right) && x < w; x++ {
			c := snap.RGBAAt(x, y)
			if c.R != 0xFF || c.G != 0xFF || c.B != 0xFF {
				nonWhite++
			}
		}
	}
	if nonWhite == 0 {
		t.Fatal("密码区绘制为整块空白（掩码态不可见）")
	}
	d.closeModal()
}

// ---------- 3) 徽标联动（走真实绘制路径） ----------

func TestSSHBugBadgeUsesAuthKindInPaint(t *testing.T) {
	// 密码认证主机即使有 credRef（保存时必然有）也必须显示 SSH。
	pw := sshHost{id: "a", name: "a", user: "root", host: "10.0.0.1", port: "22",
		credRef: "cred://ssh/a", authKind: sshAuthPassword}
	key := sshHost{id: "b", name: "b", user: "root", host: "10.0.0.2", port: "22",
		credRef: "cred://ssh/b", authKind: sshAuthKey}
	if got := sshHostBadgeText(pw); got != "SSH" {
		t.Fatalf("密码主机徽标=%q want SSH", got)
	}
	if got := sshHostBadgeText(key); got != "KEY" {
		t.Fatalf("私钥主机徽标=%q want KEY", got)
	}
	// 绘制路径必须使用该真源（防止再次回退到 credRef 判断）。
	src, err := os.ReadFile("paint_ssh_sidebar_windows.go")
	if err != nil {
		t.Skip("无法读取源文件")
	}
	body := string(src)
	if !strings.Contains(body, "sshHostBadgeText(host)") {
		t.Fatal("徽标绘制未使用 sshHostBadgeText")
	}
	if strings.Contains(body, `if h.credRef != "" {`) {
		t.Fatal("徽标绘制仍按 credRef 判断（会误标 KEY）")
	}
}

// ---------- 4) ANSI/CSI/OSC 解析 ----------

func TestSSHBugAnsiBracketedPaste(t *testing.T) {
	cases := []struct{ in, want string }{
		{"\x1b[?2004hroot@host:~# \x1b[?2004l", "root@host:~# "},
		{"\x1b[31mred\x1b[0m text", "red text"},
		{"\x1b]0;window title\x07hello", "hello"},
		{"\x1b]0;title\x1b\\ok", "ok"},
		{"a\x1b[1;32mb\x1b[?25lc", "abc"},
	}
	for _, c := range cases {
		got := sanitizeTerminalOutput(c.in)
		if got != c.want {
			t.Fatalf("解析 %q = %q want %q", c.in, got, c.want)
		}
		if strings.Contains(got, "[?2004") {
			t.Fatalf("残留私有模式码: %q", got)
		}
	}
}

func TestSSHBugAnsiSplitAcrossPackets(t *testing.T) {
	var p sshTermParser
	if got := p.feed("\x1b["); got != "" {
		t.Fatalf("CSI 起始不应输出: %q", got)
	}
	if got := p.feed("?2004h"); got != "" {
		t.Fatalf("CSI 参数不完整不应输出: %q", got)
	}
	if got := p.feed("root@host:~# "); got != "root@host:~# " {
		t.Fatalf("提示符输出异常: %q", got)
	}
	// 反向切分：ESC 与 [ 分两帧。
	var q sshTermParser
	q.feed("\x1b")
	if got := q.feed("[?2004l"); got != "" {
		t.Fatalf("跨包 CSI 不应输出: %q", got)
	}
	// OSC 跨包（BEL 终结）。
	var r sshTermParser
	r.feed("\x1b]0;ti")
	if got := r.feed("tle\x07text"); got != "text" {
		t.Fatalf("跨包 OSC 输出异常: %q", got)
	}
}

// ---------- 5) 反馈带不与输入框重叠 ----------

func TestSSHBugFeedbackBandNoOverlap(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := sshHostModalTestWindow(t)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.openSSHHostForm()
	if !d.modal.open || d.modal.sshHostUI == nil || d.modal.winuiWin.Snapshot() == nil {
		t.Fatal("SSH host modal did not open")
	}
	d.app.ssh.hostForm.tested = "10.0.0.9：服务可达，认证通过"
	d.app.ssh.hostForm.err = ""
	st := sshHostDrawFrame(t, d)
	band := st.feedbackRect
	if band.Right <= band.Left || band.Bottom <= band.Top {
		t.Fatalf("反馈带矩形无效: %+v", band)
	}
	testBtn, cancelBtn := st.footTest, st.footCancel
	if band.Left != testBtn.Left || band.Right < cancelBtn.Right || band.Top < st.body.Bottom || band.Bottom > testBtn.Top {
		t.Fatalf("feedback must sit above footer buttons: test=%+v feedback=%+v cancel=%+v body=%+v", testBtn, band, cancelBtn, st.body)
	}
	// 与任意输入框外壳交集面积为 0。
	for _, key := range sshHostModalRows(&d.app.ssh.hostForm) {
		if !sshHostModalFieldIsEdit(key) {
			continue
		}
		shell, ok := st.editShells[key]
		if !ok {
			t.Fatalf("输入框 %q 外壳缺失", key)
		}
		if area := gfxRectOverlapArea(band, shell); area != 0 {
			t.Fatalf("反馈带与 %q 输入框重叠 %d", key, area)
		}
	}
	d.closeModal()
}

// gfxRectOverlapArea 返回两矩形交集面积。
func gfxRectOverlapArea(a, b gfx.Rect) int64 {
	left := max(a.Left, b.Left)
	top := max(a.Top, b.Top)
	right := min(a.Right, b.Right)
	bottom := min(a.Bottom, b.Bottom)
	if right <= left || bottom <= top {
		return 0
	}
	return int64(right-left) * int64(bottom-top)
}

// rectOverlapArea 返回两 wapi 矩形交集面积。
func rectOverlapArea(a, b wapi.RECT) int64 {
	left := max(a.Left, b.Left)
	top := max(a.Top, b.Top)
	right := min(a.Right, b.Right)
	bottom := min(a.Bottom, b.Bottom)
	if right <= left || bottom <= top {
		return 0
	}
	return int64(right-left) * int64(bottom-top)
}

// ---------- 6) 指纹确认统一模态 ----------

func TestSSHBugHostKeyModalUnified(t *testing.T) {
	d := sshHostModalTestWindow(t)
	fp := "SHA256:abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ+long"
	d.app.ssh.prompt = hostKeyPrompt{
		open: true, hostID: "h1", session: 1, host: "10.0.0.5", port: "22",
		algorithm: "ssh-ed25519", fingerprint: fp,
	}
	if d.openHostKeyModal() {
		t.Fatal("无窗口环境下不应真的创建模态")
	}
	// 逻辑层：标题/文案与模态 kind 常量存在。
	if modalHostKey == 0 {
		t.Fatal("modalHostKey 未定义")
	}
	// 指纹完整显示（换行而非省略号截断）。
	lines := wrapFingerprint(fp, d.px(200), func(s string) int32 { return int32(len([]rune(s)) * 8) })
	if len(lines) < 2 {
		t.Fatalf("超宽指纹应换行: %v", lines)
	}
	if joined := strings.Join(lines, ""); joined != fp {
		t.Fatalf("换行后指纹内容不完整:\n got=%q\nwant=%q", joined, fp)
	}
	// 状态栏文案：待确认期间为「待确认主机指纹」，不含旧文案。
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", status: sshAwaitTrust}}
	d.app.ssh.active = 0
	if text, _ := d.sshStatusBarSummary(); text != "待确认主机指纹" {
		t.Fatalf("状态栏文案=%q want 待确认主机指纹", text)
	}
	if strings.Contains(d.sshStatusBarSummary2(), "预设确认") {
		t.Fatal("状态栏仍含旧文案「预设确认」")
	}
	// 打开指纹模态前必须隐藏侧栏 EDIT（消除左上幽灵残框）——由 openHostKeyModal 调用。
	src, err := os.ReadFile("ssh_hostkey_modal_windows.go")
	bridge, bridgeErr := os.ReadFile("winui_modal_windows.go")
	if err != nil || bridgeErr != nil || !strings.Contains(string(src), "d.openWinUIModal(modalHostKey,") || !strings.Contains(string(bridge), "d.hideSidebarFilterEdits()") {
		t.Fatal("指纹模态未隐藏侧栏原生 EDIT")
	}
}

// sshStatusBarSummary2 返回状态栏文案（忽略状态位），便于断言旧文案是否残留。
func (d *nativeWindow) sshStatusBarSummary2() string {
	text, _ := d.sshStatusBarSummary()
	return text
}

// ---------- 7) 动态提示符 ----------

func TestSSHBugDynamicPrompt(t *testing.T) {
	root := &sshHost{user: "root", host: "127.0.0.1"}
	if got := sshTerminalPrompt(root); got != "root@127.0.0.1:~# " {
		t.Fatalf("root 提示符=%q", got)
	}
	ops := &sshHost{user: "ops", host: "10.0.0.9"}
	if got := sshTerminalPrompt(ops); got != "ops@10.0.0.9:~$ " {
		t.Fatalf("普通用户提示符=%q", got)
	}
	if got := sshTerminalPrompt(nil); got != "$ " {
		t.Fatalf("无会话提示符=%q", got)
	}
	src, err := os.ReadFile("paint_ssh_windows.go")
	if err == nil {
		if strings.Contains(string(src), `"ops@host:~$"`) {
			t.Fatal("终端提示符仍硬编码 ops@host:~$")
		}
	}
}

// ---------- 8) 侧栏 Placeholder 与空态分层 ----------

func TestSSHBugSearchPlaceholderAndEmptyCopy(t *testing.T) {
	d := sshHostModalTestWindow(t)
	if got := d.sidebarFilterCue(sidebarFilterSSH); got != "筛选主机名 / 地址 / 端口" {
		t.Fatalf("SSH 搜索框占位词=%q", got)
	}
	// 左右空态文案不得完全重复（旧版两处都是「暂无主机 / >_」）。
	leftTitle, _ := sshHostsEmptyCopy(false)
	rightTitle, rightSub := sshMainEmptyCopy(false)
	if leftTitle == "" || rightTitle == "" || rightSub == "" {
		t.Fatal("空态文案为空")
	}
	if leftTitle == rightTitle {
		t.Fatalf("左右空态标题重复: %q", leftTitle)
	}
}

// ---------- 9) GDI 零泄漏压测 ----------

func TestSSHBugGDINoLeak10Rounds(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := sshHostModalTestWindow(t)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22", password: "pw"}

	owner, _ := polishModalWindow(t)
	defer owner.closeModal()
	round := func() {
		d.openSSHHostModal()
		if !d.modal.open || d.modal.sshHostUI == nil {
			t.Fatal("SSH host modal did not open")
		}
		st := sshHostDrawFrame(t, d)
		clickOwnedModal(t, d, st.eyeRect) // 切换密码显隐
		sshHostDrawFrame(t, d)
		d.app.ssh.hostForm.tested = "10.0.0.9：服务可达" // 触发反馈条
		sshHostDrawFrame(t, d)
		d.app.ssh.hostForm.tested = ""
		owner.app.ssh.prompt = hostKeyPrompt{open: true, host: "10.0.0.5", port: "22", algorithm: "ssh-ed25519", fingerprint: "SHA256:abc"}
		if !owner.openHostKeyModal() {
			t.Fatal("open host key")
		}
		snapshotOwnedModal(t, owner)
		owner.closeModal()
		d.closeModal()
		d.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22", password: "pw"}
	}
	round() // 预热：建字体/画笔缓存
	round() // 预热：覆盖「明文/密文 × 反馈条」另一分支（两者都会首次创建缓存画刷）
	flushIconGDI.Call()
	before := gdiHandleCount()
	if before == 0 {
		t.Skip("GR_GDIOBJECTS 不可用")
	}
	for i := 0; i < 10; i++ {
		round()
	}
	flushIconGDI.Call()
	after := gdiHandleCount()
	t.Logf("SSH 缺陷批 10 轮 GDI: before=%d after=%d delta=%d", before, after, after-before)
	if after-before != 0 {
		t.Fatalf("GDI 句柄泄漏：delta=%d", after-before)
	}
}

// Mirror the WinUI button layout into the headless action harness.
func (d *nativeWindow) paintHostKeyPromptForTest() {
	d.modal = modalDialog{kind: modalHostKey, open: true, width: d.px(560), height: d.px(356), hover: -1, pressed: -1}
	for _, btn := range hostKeyButtons(d.app.ssh.prompt.changed, d.modal.width, d.modal.height, d.px) {
		action := "hostkey-reject"
		if btn.cmd == hostKeyAccept {
			action = "hostkey-confirm"
		}
		r := btn.rect
		d.hits.addFocus(box(r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top), act(action, "", 0), btn.label)
	}
}
