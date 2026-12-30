package main

// ssh_sftp_p1_ui_test.go · P1-3 SFTP 抽屉菜单/跟随同步/远端编辑器生命周期回归。

import (
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

func TestP1SFTPMenuItemSets(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	sess := sshTestSession(sshConnected, "host")
	sess.sftpOpen = true
	sess.sftpPath = "/home/ops"
	sess.sftpEntries = []sftpEntry{{name: "logs", isDir: true}, {name: "a.txt", size: 10}}
	d.app.ssh.sessions = []*sshSession{&sess}
	d.app.ssh.active = 0

	labels := func(items []explorerMenuEntry) map[string]string {
		out := map[string]string{}
		for _, it := range items {
			if !it.sep && !it.section {
				out[it.kind] = it.label
			}
		}
		return out
	}
	file := labels(d.sftpFileMenuItems("a.txt"))
	for _, kind := range []string{"download", "edit", "rename", "chmod", "copy-path", "delete"} {
		if _, ok := file[kind]; !ok {
			t.Fatalf("file menu missing %q: %+v", kind, file)
		}
	}
	dir := labels(d.sftpDirMenuItems("logs"))
	for _, kind := range []string{"open", "mkdir", "rename", "chmod", "copy-path", "delete"} {
		if _, ok := dir[kind]; !ok {
			t.Fatalf("dir menu missing %q: %+v", kind, dir)
		}
	}
	if !strings.Contains(dir["delete"], "递归") {
		t.Fatalf("dir delete label must be recursive: %q", dir["delete"])
	}
	blank := labels(d.sftpBlankMenuItems())
	for _, kind := range []string{"refresh", "upload", "mkdir", "toggle-hidden"} {
		if _, ok := blank[kind]; !ok {
			t.Fatalf("blank menu missing %q: %+v", kind, blank)
		}
	}
	// 隐藏文件开关带勾选状态。
	sess.sftpShowHidden = true
	found := false
	for _, it := range d.sftpBlankMenuItems() {
		if it.kind == "toggle-hidden" {
			found = it.checked
		}
	}
	if !found {
		t.Fatal("toggle-hidden should reflect sftpShowHidden")
	}
	// 隐藏文件过滤：关闭时跳过 dot 文件。
	sess.sftpShowHidden = false
	sess.sftpEntries = append(sess.sftpEntries, sftpEntry{name: ".secret"})
	if sftpVisibleEntryCount(&sess) != 2 {
		t.Fatalf("default should hide dot files: %d", sftpVisibleEntryCount(&sess))
	}
	// 宽/窄行元数据显隐。
	if !d.sftpMetaVisible(d.px(400)) || d.sftpMetaVisible(d.px(200)) {
		t.Fatal("mode/modtime must hide on narrow row widths")
	}
}

func drainSFTPPending(d *nativeWindow) {
	d.eventMu.Lock()
	fns := d.pending
	d.pending = nil
	d.eventMu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

func TestP1SFTPFollowDebounceAndStaleRejection(t *testing.T) {
	old := sftpFollowDelay
	sftpFollowDelay = 20 * time.Millisecond
	defer func() { sftpFollowDelay = old }()

	d := &nativeWindow{dpi: 96, app: newAppState()}
	sess := &sshSession{
		id: 1, hostID: "h1", gen: 1, status: sshConnected, sftpOpen: true,
		sftpFollow: true, sftpPath: "/one", termCWD: "/two",
		sftpEntries: []sftpEntry{{name: "keep"}},
	}
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0

	// 防抖窗口内不得刷新，计时器触发后切到 OSC 7 目录。
	d.scheduleSFTPFollow(sess)
	drainSFTPPending(d)
	if sess.sftpPath != "/one" {
		t.Fatalf("follow fired without debounce: %q", sess.sftpPath)
	}
	time.Sleep(60 * time.Millisecond)
	drainSFTPPending(d)
	if sess.sftpPath != "/two" {
		t.Fatalf("follow did not sync after debounce: %q", sess.sftpPath)
	}

	// 连续变化只保留最后一次目标。
	sess.termCWD = "/three"
	d.scheduleSFTPFollow(sess)
	sess.termCWD = "/four"
	d.scheduleSFTPFollow(sess)
	time.Sleep(60 * time.Millisecond)
	drainSFTPPending(d)
	if sess.sftpPath != "/four" {
		t.Fatalf("debounce kept wrong target: %q", sess.sftpPath)
	}

	// 旧代次回调不得覆盖手动导航结果。
	sess.termCWD = "/stale"
	d.scheduleSFTPFollow(sess)
	sess.sftpPath = "/manual"
	sess.sftpGen++
	sess.sftpManual = true
	time.Sleep(60 * time.Millisecond)
	drainSFTPPending(d)
	if sess.sftpPath != "/manual" {
		t.Fatalf("stale follow overwrote manual path: %q", sess.sftpPath)
	}

	// 路径编辑中暂停跟随；关闭后下一次变化恢复。
	sess.sftpManual = false
	sess.sftpPathEditing = true
	sess.termCWD = "/editing"
	d.scheduleSFTPFollow(sess)
	time.Sleep(60 * time.Millisecond)
	drainSFTPPending(d)
	if sess.sftpPath == "/editing" {
		t.Fatal("follow must pause while path is being edited")
	}
	sess.sftpPathEditing = false
	// 关闭抽屉时取消计时器。
	sess.termCWD = "/closed"
	d.scheduleSFTPFollow(sess)
	sess.sftpOpen = false
	d.cancelSFTPFollow(sess)
	time.Sleep(60 * time.Millisecond)
	drainSFTPPending(d)
	if sess.sftpPath == "/closed" {
		t.Fatal("closed drawer still followed")
	}
}

// newSFTPEditorTestWindow 建立真实父窗与远端编辑器必要资源。
func newSFTPEditorTestWindow(t *testing.T) (*nativeWindow, uintptr) {
	t.Helper()
	parent := v22CreateParent(t)
	lib, err := editor.Load()
	if err != nil {
		t.Fatal(err)
	}
	app := newAppState()
	d := &nativeWindow{
		hwnd: parent, instance: wapi.GetModuleHandleW(""), dpi: 96, app: app,
		painter: newNativePainter(96, app.theme), editorLib: lib,
	}
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	return d, parent
}

func TestP1SFTPEditorOpenSaveClose(t *testing.T) {
	d, _ := newSFTPEditorTestWindow(t)
	mod := time.Now()
	if !d.openSFTPEditorWindow(1, "h1", "worker", "/home/ops/a.txt", []byte("hello"), mod, 0o640) {
		t.Fatal("open remote editor failed")
	}
	ed := d.sftpEditor
	if ed == nil || ed.hwnd == 0 || ed.pane == nil || !v22WindowExists(ed.hwnd) || !v22WindowExists(ed.pane.Hwnd()) {
		t.Fatalf("editor window/pane not created: %+v", ed)
	}
	if ed.remotePath != "/home/ops/a.txt" || ed.hostName != "worker" || ed.pane.GetText() != "hello" {
		t.Fatalf("editor content mismatch: %+v", ed)
	}
	ed.pane.SetText("changed")
	ed.refreshMeta()
	if !ed.dirty {
		t.Fatal("editor should be dirty after edit")
	}
	d.sftpEditorSave()
	if ed.dirty || ed.saveStatus != "已保存" || ed.saving {
		t.Fatalf("demo save did not settle: dirty=%v status=%q saving=%v", ed.dirty, ed.saveStatus, ed.saving)
	}
	paneHwnd, hwnd := ed.pane.Hwnd(), ed.hwnd
	d.sftpEditorRequestClose()
	if d.sftpEditor != nil {
		t.Fatal("editor not closed")
	}
	if v22WindowExists(hwnd) || v22WindowExists(paneHwnd) {
		t.Fatal("editor window/pane handle leaked after close")
	}
}

func TestP1SFTPEditorGDIAndHWNDLeak(t *testing.T) {
	d, _ := newSFTPEditorTestWindow(t)
	openClose := func() {
		if !d.openSFTPEditorWindow(1, "h1", "worker", "/tmp/x.txt", []byte("x"), time.Time{}, 0o644) {
			t.Fatal("open failed")
		}
		ed := d.sftpEditor
		hwnd, pane := ed.hwnd, ed.pane.Hwnd()
		d.closeSFTPEditor()
		if d.sftpEditor != nil || v22WindowExists(hwnd) || v22WindowExists(pane) {
			t.Fatal("window/pane handle not released")
		}
	}
	for i := 0; i < 3; i++ {
		openClose()
	}
	before := gdiHandleCount()
	for i := 0; i < 20; i++ {
		openClose()
	}
	after := gdiHandleCount()
	if after > before+40 {
		t.Fatalf("remote editor GDI leak: before=%d after=%d", before, after)
	}
	t.Logf("remote editor GDI handles before=%d after=%d", before, after)
}

// TestP1SFTPFollowToastIsHonest：开启跟随的提示与实际状态一致——Shell 尚未上报
// 目录时如实说明未同步（开关保持开启等待后续 OSC 7）；终端目录与抽屉不同时
// 立即跳转并带出目标；已在同一目录时不重复刷新、不谎报同步。
func TestP1SFTPFollowToastIsHonest(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	sess := sshTestSession(sshConnected, "host")
	sess.sftpOpen = true
	sess.sftpPath = "/one"
	d.app.ssh.sessions = []*sshSession{&sess}
	d.app.ssh.active = 0

	// Shell 未上报目录：不跳转，如实提示尚未同步。
	d.dispatch(act("sftp-follow", "", 0))
	if !sess.sftpFollow || sess.sftpPath != "/one" {
		t.Fatalf("开关/路径不符: follow=%v path=%q", sess.sftpFollow, sess.sftpPath)
	}
	if d.app.toast != "已开启跟随，但当前 Shell 尚未上报目录（需支持 OSC 7）" {
		t.Fatalf("未上报目录时的提示不诚实: %q", d.app.toast)
	}
	d.dispatch(act("sftp-follow", "", 0))
	if sess.sftpFollow || d.app.toast != "已关闭跟随终端目录" {
		t.Fatalf("关闭跟随失败: follow=%v toast=%q", sess.sftpFollow, d.app.toast)
	}

	// 终端目录与抽屉不同：立即跳转并带出目标。
	sess.termCWD = "/two"
	d.dispatch(act("sftp-follow", "", 0))
	if !sess.sftpFollow || sess.sftpManual || sess.sftpPath != "/two" {
		t.Fatalf("开启跟随后未同步到终端目录: path=%q manual=%v", sess.sftpPath, sess.sftpManual)
	}
	if d.app.toast != "已开启跟随终端目录（同步至 /two）" {
		t.Fatalf("同步提示缺少目标: %q", d.app.toast)
	}

	// 已在同一目录：不重复刷新，提示不谎报同步。
	d.app.toast = ""
	sess.sftpFollow = false
	gen := sess.sftpGen
	d.dispatch(act("sftp-follow", "", 0))
	if !sess.sftpFollow || sess.sftpPath != "/two" || sess.sftpGen != gen {
		t.Fatalf("同目录开启跟随不应跳转: path=%q gen %d → %d", sess.sftpPath, gen, sess.sftpGen)
	}
	if d.app.toast != "已开启跟随终端目录" {
		t.Fatalf("同目录提示不应带同步目标: %q", d.app.toast)
	}
}
