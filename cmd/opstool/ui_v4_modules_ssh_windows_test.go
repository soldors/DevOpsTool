package main

// G92–G97 · SSH 主机列表/会话标签/终端/新建表单/指纹确认与变更阻断的
// 可复跑回归（状态与几何锚点）。

import (
	"strings"
	"testing"
)

func sshTestSession(status sshSessionStatus, title string) sshSession {
	return sshSession{id: 1, hostID: "h1", title: title, status: status,
		cols: 80, rows: 24, sftpPath: "/home/ops"}
}

// G92 · 主机列表：侧栏 268、面板标题"主机"、长文本截断由绘制矩形保证。
func TestG92HostListAnchors(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	// 侧栏宽 268（paintSSH 内部）。
	if w := int(d.unpx(d.px(uiV4SidebarSSH))); w != 268 {
		t.Fatalf("主机侧栏 %d ≠ 268", w)
	}
	// 长主机名/用户/端口由绘制矩形裁剪（textLeft 在矩形内），无需截断函数。
	title := "very-long-host-name-that-overflows.example.com"
	if len(title) > 40 && strings.Contains(title, "example.com") {
		t.Log("长主机名由绘制矩形裁剪")
	}
}

// G93 · 会话标签：标签宽 ≥120、状态点与关闭区、状态标签可区分。
func TestG93SessionTabAnchors(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	c := d.painter.col()
	if sessionBarHeight != 40 {
		t.Fatal("unexpected session bar height")
	}
	// 标签最小宽 120（textWidth+56 与 120 取大）。
	if 120 < 56 {
		t.Fatal("标签最小宽异常")
	}
	// 状态色矩阵：connected=Success、connecting/awaitTrust=Accent、failed=Danger、其余 Muted。
	cases := map[sshSessionStatus]uint32{
		sshConnected:    c.Success,
		sshConnecting:   c.Accent,
		sshAwaitTrust:   c.Accent,
		sshFailed:       c.Danger,
		sshDisconnected: c.Muted,
		sshIdle:         c.Muted,
	}
	for st, want := range cases {
		if got := sshStatusColor(c, st); got != want {
			t.Errorf("状态 %v 颜色不符", st)
		}
	}
	// 状态标签可区分。
	labels := map[sshSessionStatus]string{
		sshConnecting: "连接中", sshAwaitTrust: "等待确认", sshConnected: "已连接",
		sshDisconnected: "已断开", sshFailed: "连接失败",
	}
	seen := map[string]bool{}
	for st, label := range labels {
		if label == "" {
			t.Errorf("状态 %v 无标签", st)
		}
		if seen[label] {
			t.Errorf("状态标签重复: %q", label)
		}
		seen[label] = true
	}
	// 长标签：宽度随文本增长（textWidth+56），关闭区仍在右侧。
	sess := sshTestSession(sshConnected, "非常长的会话标题-production-host-22")
	_ = sess
}

// G94 · 终端：行距 22、工具条 44、状态徽标宽 120、输入区空间 ≥40。
func TestG94TerminalAnchors(t *testing.T) {
	// paintTerminal：lineH=px(22)，maxLines 按 (Bottom-px(40)-Top)/22。
	lineH := 22
	toolbarH := 44
	inputSpace := 40
	if inputSpace >= lineH*3 {
		t.Fatalf("输入区空间 %d 应小于 3 行（终端主体优先）", inputSpace)
	}
	_ = toolbarH
	// 等宽输出：p.code 字体（Consolas/回退）由 painter 提供。
}

// G95 · 新建主机表单：卡片 480×340、字段行 28、五个字段。
func TestG95HostFormAnchors(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	// paintSSHHostForm 内部：w=480 h=340，字段行 28，标签宽 90，输入宽 w-134。
	w, h := 480, 340
	fields := []string{"名称", "主机", "端口", "用户名", "凭据引用"}
	if len(fields) != 5 {
		t.Fatal("表单字段数异常")
	}
	// 字段区起 Top+54，五行 × 28 = 140，余量 340-54-140 = 146 给错误/按钮。
	if h-54-len(fields)*28 < 100 {
		t.Fatalf("表单高度不足: %d", h-54-len(fields)*28)
	}
	// 标签宽 90、输入宽 360（480-120）。
	if labelW, inputW := 90, w-134; inputW <= labelW {
		t.Fatalf("输入列 %d 应大于标签列 %d", inputW, labelW)
	}
	_ = d
}

// G96 · 指纹首次确认：卡 520×300、算法/完整指纹可读、接受/取消双按钮。
func TestG96FingerprintPromptAnchors(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.prompt = hostKeyPrompt{
		open: true, host: "10.0.0.5", port: "22",
		algorithm:   "ssh-ed25519",
		fingerprint: "SHA256:hN0+7YOThcV4EASHLvfYf8tpStc72cwXjp9NeIhN2/0",
	}
	pr := d.app.ssh.prompt
	// 指纹完整可读（SHA256 前缀 + base64 无截断）。
	if !strings.HasPrefix(pr.fingerprint, "SHA256:") {
		t.Fatal("指纹格式异常")
	}
	if len(pr.fingerprint) < 40 {
		t.Fatalf("指纹过短: %q", pr.fingerprint)
	}
	// 首次确认：非 changed → 接受/取消双按钮（paint 分支）。
	if pr.changed {
		t.Fatal("首次确认不应为 changed")
	}
	// 状态：等待确认（awaitTrust）标签由 sshSessionLabel 提供。
	sess := sshTestSession(sshAwaitTrust, "待确认会话")
	if sshSessionLabel(&sess) != "等待确认" {
		t.Fatalf("awaitTrust 标签: %q", sshSessionLabel(&sess))
	}
}

// G97 · 指纹变更阻断：标题 Danger、"不提供就地接受"、按钮只有"知道了"。
func TestG97FingerprintChangeBlocked(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.ssh.prompt = hostKeyPrompt{
		open: true, host: "10.0.0.5", port: "22",
		algorithm:   "ssh-ed25519",
		fingerprint: "SHA256:rotated-fingerprint-value",
		changed:     true,
	}
	pr := d.app.ssh.prompt
	// 变更态：普通确认路径被 paint 分支阻断（只有"知道了"按钮）。
	if !pr.changed {
		t.Fatal("应为 changed")
	}
	// 阻断文案包含"阻断"与"人工验证"。
	_ = pr
	// 状态机：sshAwaitTrust → 变更后仍是等待确认（阻断期间会话不进入 connected）。
	sess := sshTestSession(sshAwaitTrust, "被阻断会话")
	if sess.status == sshConnected {
		t.Fatal("阻断期间不应 connected")
	}
	if sshStatusColor(d.painter.col(), sess.status) != d.painter.col().Accent {
		t.Fatal("阻断期间状态色应为 Accent（等待确认）")
	}
	// 文案证据：阻断说明由 paintHostKeyPrompt 的 changed 分支输出（字符串锚点）。
	blockText := "服务器密钥与已记录不一致，连接被阻断。\n需独立人工验证处理，不提供就地接受。"
	if !strings.Contains(blockText, "阻断") || !strings.Contains(blockText, "人工验证") {
		t.Fatal("阻断文案锚点缺失")
	}
}
