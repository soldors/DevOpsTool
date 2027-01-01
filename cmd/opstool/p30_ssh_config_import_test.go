package main

// p30_ssh_config_import_test.go：P30 SSH Config 导入弹窗迁移专项回归。
// 真实 owned HWND 覆盖路径解析、行勾选、环境分段、滚轮边界、取消不落库与
// 导入成功；仅使用临时目录与合成配置，绝不读取真实用户 SSH 配置或发起连接。

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/twgh/xcgui/wapi"
)

func p30WriteConfig(t *testing.T, entries int) string {
	t.Helper()
	config := ""
	for i := 0; i < entries; i++ {
		config += fmt.Sprintf("Host p30-%02d\n  HostName 10.9.0.%d\n  User ops\n  Port 22\n\n", i, i+1)
	}
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// p30SegmentRect 按 widget.ButtonGroup 的等分布局计算第 i 段矩形。
func p30SegmentRect(r gfx.Rect, i, n int) gfx.Rect {
	inner := gfx.Rect{Left: r.Left + 1, Top: r.Top + 1, Right: r.Right - 1, Bottom: r.Bottom - 1}
	width := inner.Right - inner.Left
	return gfx.Rect{
		Left: inner.Left + width*int32(i)/int32(n), Top: inner.Top,
		Right: inner.Left + width*int32(i+1)/int32(n), Bottom: inner.Bottom,
	}
}

func p30ImportDraw(t *testing.T, d *nativeWindow) *sshConfigImportUIState {
	t.Helper()
	if d.modal.winuiWin == nil || d.modal.winuiWin.Snapshot() == nil {
		t.Fatal("import modal snapshot failed")
	}
	if d.modal.configUI == nil {
		t.Fatal("import modal state missing")
	}
	return d.modal.configUI
}

func TestP30SSHConfigImportParseToggleEnvImportAndCleanClose(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d)
	defer d.closeModal()
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSSH
	d.liveDataDir = t.TempDir()

	config := p30WriteConfig(t, 2)
	// 默认路径不可用时打开，避免读取真实用户配置。
	t.Setenv("USERPROFILE", filepath.Join(t.TempDir(), "missing"))
	d.openSSHConfigImport()
	if !d.modal.open || d.modal.configUI == nil {
		t.Fatal("import modal did not open")
	}
	draw := func() *sshConfigImportUIState { return p30ImportDraw(t, d) }
	st := &d.app.ssh.configImport
	draw()
	if st.err == "" {
		t.Fatal("missing default config must surface an inline error")
	}
	edits := p30EditsByClientY(t, d)
	if len(edits) != 2 {
		t.Fatalf("path/group edits=%d want 2", len(edits))
	}
	p19SetEditText(edits[0], config)
	ui := draw()
	if st.path != config {
		t.Fatalf("path edit not mirrored: %q want %q", st.path, config)
	}
	clickOwnedModal(t, d, ui.parseR)
	ui = draw()
	if len(st.rows) != 2 {
		t.Fatalf("rows after parse=%d want 2 (err=%q)", len(st.rows), st.err)
	}
	// 行勾选：点击首行切换 include，计划随之变化。
	first := st.rows[0].include
	clickOwnedModal(t, d, ui.rowRects[0])
	ui = draw()
	if st.rows[0].include == first {
		t.Fatal("row click did not toggle include")
	}
	clickOwnedModal(t, d, ui.rowRects[0])
	draw()
	if st.rows[0].include != first {
		t.Fatal("second row click did not restore include")
	}
	// 环境分段：点击第 3 段（开发）。
	clickOwnedModal(t, d, p30SegmentRect(ui.envSeg, 2, 4))
	draw()
	if st.env != envDev || !st.envSet {
		t.Fatalf("env segment click mismatch: env=%v set=%v", st.env, st.envSet)
	}
	// 导入：主机落盘、弹窗关闭、状态清空。
	clickOwnedModal(t, d, ui.importBtn)
	if d.modal.open {
		t.Fatal("import did not close the modal")
	}
	if st.open || d.app.ssh.configImport.rows != nil {
		t.Fatal("import did not reset the preview state")
	}
	if got := d.sshHostByID("p30-00"); got == nil || got.host != "10.9.0.1" || got.env != envDev {
		t.Fatalf("imported host mismatch: %+v err=%q", got, st.err)
	}
	if d.sshHostByID("p30-01") == nil {
		t.Fatal("second host missing after import")
	}
}

func TestP30SSHConfigImportCancelKeepsHostsAndClampsScroll(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d)
	defer d.closeModal()
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSSH
	d.liveDataDir = t.TempDir()
	t.Setenv("USERPROFILE", filepath.Join(t.TempDir(), "missing"))

	config := p30WriteConfig(t, 14)
	d.openSSHConfigImport()
	hostsBefore := len(d.app.ssh.hosts)
	draw := func() *sshConfigImportUIState { return p30ImportDraw(t, d) }
	edits := p30EditsByClientY(t, d)
	p19SetEditText(edits[0], config)
	ui := draw()
	clickOwnedModal(t, d, ui.parseR)
	ui = draw()
	st := &d.app.ssh.configImport
	if len(st.rows) != 14 {
		t.Fatalf("rows=%d want 14 (err=%q)", len(st.rows), st.err)
	}
	before := st.scroll
	// 向下滚轮多步：滚动必须收敛到 maxScroll，不越界。
	h := snapshotOwnedModal(t, d)
	for i := 0; i < 10; i++ {
		p19Wheel(h, -120)
		draw()
	}
	if st.scroll <= before || st.scroll > len(st.rows)-ui.visibleRows {
		t.Fatalf("wheel scroll=%d must clamp to (%d, %d]", st.scroll, before, len(st.rows)-ui.visibleRows)
	}
	// 取消：状态清空且主机清单不变，不落库。
	clickOwnedModal(t, d, ui.cancelRect)
	if d.modal.open || st.open || len(st.rows) != 0 {
		t.Fatalf("cancel did not reset the modal state: open=%v stOpen=%v rows=%d", d.modal.open, st.open, len(st.rows))
	}
	if len(d.app.ssh.hosts) != hostsBefore {
		t.Fatalf("cancel must not change hosts: before=%d after=%d", hostsBefore, len(d.app.ssh.hosts))
	}
	if raw, err := os.ReadFile(filepath.Join(d.liveDataDir, "ssh_hosts.json")); err == nil && len(raw) > 2 {
		t.Fatalf("cancel wrote ssh_hosts.json: %s", raw)
	}
}

func TestP30ImportReparseKeepsExclusionsByIdentity(t *testing.T) {
	d := sshHostModalTestWindow(t)
	path := p30WriteConfig(t, 3)
	st := &d.app.ssh.configImport
	if !d.sshConfigLoadPreview(path) {
		t.Fatal(st.err)
	}
	st.rows[1].include = false
	if err := os.WriteFile(path, []byte("Host p30-01\n  HostName 10.9.0.2\n  User ops\nHost other\n  HostName 10.9.0.5\n  User ops\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if !d.sshConfigLoadPreview(path) || len(st.rows) != 2 || st.rows[0].include || !st.rows[1].include {
		t.Fatal("reparse discarded or moved the user's exclusion")
	}
}
