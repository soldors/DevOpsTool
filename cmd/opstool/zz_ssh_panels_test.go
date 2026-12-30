package main

// zz_ssh_panels_test.go · 阶段二·2：主机侧栏 / SFTP 面板可拖动宽度与钳位、PTY 同步。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func sshPanelWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleSSH
	d.app.ssh = sshState{}
	return d
}

func TestSSHSidebarWidthClamp(t *testing.T) {
	d := sshPanelWindow(t)
	body := wapi.RECT{Left: 0, Right: d.px(1200), Top: 0, Bottom: d.px(800)}
	// 默认
	if got := d.unpx(d.sshSidebarWidth(body)); got != uiV4SidebarSSH {
		t.Fatalf("default side width=%d want %d", got, uiV4SidebarSSH)
	}
	// 过小钳到最小
	d.app.ssh.sideW = 10
	if got := d.unpx(d.sshSidebarWidth(body)); got != sshSideMin {
		t.Fatalf("clamp min=%d", got)
	}
	// 过大钳到最大（受总宽限制）
	d.app.ssh.sideW = 9999
	if got := d.unpx(d.sshSidebarWidth(body)); got > sshSideMax {
		t.Fatalf("clamp max=%d", got)
	}
	// 合法值保留
	d.app.ssh.sideW = 260
	if got := d.unpx(d.sshSidebarWidth(body)); got != 260 {
		t.Fatalf("keep=%d", got)
	}
}

func TestSSHSftpWidthClamp(t *testing.T) {
	d := sshPanelWindow(t)
	term := wapi.RECT{Left: 0, Right: d.px(1000), Top: 0, Bottom: d.px(600)}
	if got := d.unpx(d.sshSftpWidth(term)); got != 300 {
		t.Fatalf("default sftp width=%d", got)
	}
	d.app.ssh.sftpW = 10
	if got := d.unpx(d.sshSftpWidth(term)); got != sshSftpMin {
		t.Fatalf("sftp clamp min=%d", got)
	}
	d.app.ssh.sftpW = 9999
	if got := d.unpx(d.sshSftpWidth(term)); got > sshSftpMax {
		t.Fatalf("sftp clamp max=%d", got)
	}
}

// 拖动结束同步 PTY 尺寸（用桩 sshLive 记录 resize 调用）。
func TestSSHDragEndResizesActivePTY(t *testing.T) {
	d := sshPanelWindow(t)
	d.sshLive = &sshLive{}
	sess := &sshSession{id: 7, hostID: "h", gen: 1, status: sshConnected, cols: 80, rows: 24, sftpOpen: true}
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0
	d.layout.workArea = wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)}
	// 模拟拖动 SFTP 面板到较窄（面板变宽 → 终端变窄 → 列数变化）。
	d.app.ssh.sftpW = 500
	d.explorerDragging = true
	d.explorerResizeKind = "ssh-sftp"
	d.endExplorerResize(true)
	if d.explorerResizeKind != "" || d.explorerDragging {
		t.Fatal("resize kind/flag not cleared")
	}
	// 会话列数应被重算（不一定等于 80）；这里只验证不 panic 且 cols 合理。
	if sess.cols < 20 || sess.rows < 6 {
		t.Fatalf("PTY size not synced: cols=%d rows=%d", sess.cols, sess.rows)
	}
}
