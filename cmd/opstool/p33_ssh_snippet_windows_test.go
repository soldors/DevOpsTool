package main

import (
	"errors"
	"golang.org/x/sys/windows"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/twgh/xcgui/wapi"
)

func p33SnippetFieldHandles(t *testing.T, d *nativeWindow, st *winuiSSHSnippetView) (nameH, groupH, cmdH uintptr) {
	t.Helper()
	_ = snapshotOwnedModal(t, d)
	nameH, groupH, cmdH = st.nativeEditHandles()
	if nameH == 0 || groupH == 0 || cmdH == 0 || nameH == groupH || groupH == cmdH || nameH == cmdH {
		t.Fatalf("expected 3 distinct native EDIT handles: name=%x group=%x cmd=%x", nameH, groupH, cmdH)
	}
	return
}

func p33SnippetSendCharText(h uintptr, s string) {
	for _, ch := range s {
		wapi.SendMessageW(h, wapi.WM_CHAR, uintptr(ch), 1)
	}
}

func p33SnippetHookTerminalWrites(t *testing.T) *([]string) {
	t.Helper()
	var writes []string
	old1, old2 := sshTestWriteHook, sshTestWriteSessionHook
	sshTestWriteHook = func(b []byte) bool { writes = append(writes, string(b)); return true }
	sshTestWriteSessionHook = func(id int, b []byte) bool { writes = append(writes, string(b)); return true }
	t.Cleanup(func() {
		sshTestWriteHook, sshTestWriteSessionHook = old1, old2
	})
	return &writes
}

func p33AssertSnippetLayout(t *testing.T, d *nativeWindow, st *winuiSSHSnippetView) {
	t.Helper()
	mh := snapshotOwnedModal(t, d)
	var client wapi.RECT
	if !wapi.GetClientRect(mh, &client) {
		t.Fatal("GetClientRect failed for snippet modal")
	}
	rects := map[string]gfx.Rect{
		"name": st.nameShell, "group": st.groupShell, "cmd": st.cmdShell,
		"auto": st.autoR, "hint": st.hintR, "err": st.errR,
		"cancel": st.cancelR, "ok": st.okR,
	}
	for name, r := range rects {
		if r.Right <= r.Left || r.Bottom <= r.Top || r.Left < client.Left || r.Top < client.Top || r.Right > client.Right || r.Bottom > client.Bottom {
			t.Fatalf("snippet rect %s invalid/outside client: %+v client=%+v", name, r, client)
		}
	}
	// 关键输入框/自动回车/底栏按钮之间不得重叠。
	stack := []gfx.Rect{st.nameShell, st.groupShell, st.cmdShell, st.autoR, st.hintR, st.errR, st.cancelR, st.okR}
	for i := 0; i < len(stack); i++ {
		for j := i + 1; j < len(stack); j++ {
			// hint 与 err 是相邻独立条带，均参与严格不重叠校验。
			a, b := stack[i], stack[j]
			if a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom {
				t.Fatalf("snippet layout overlap i=%d j=%d: %+v vs %+v", i, j, a, b)
			}
		}
	}
	nameH, groupH, cmdH := st.nativeEditHandles()
	if nameH == 0 || groupH == 0 || cmdH == 0 {
		t.Fatalf("native edits missing after layout/DPI: %x %x %x", nameH, groupH, cmdH)
	}
	_ = st
}

func TestP33SSHSnippetWinUIHostSmoke(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.closeModal()
	d.app.module = moduleSSH
	d.liveDataDir = t.TempDir()
	d.openSSHSnippetModal("")
	if !d.modal.open || d.modal.kind != modalSSHSnippet || d.modal.winuiWin == nil || d.modal.sshSnippetUI == nil {
		t.Fatalf("expected owned WinUI modal for SSH snippet edit, got open=%v winuiWin=%v", d.modal.open, d.modal.winuiWin != nil)
	}
	if d.modal.title != "新建命令片段" || d.modal.width != d.px(sshSnippetModalW) || d.modal.height != d.px(sshSnippetModalH) {
		t.Fatalf("SSH snippet title/size changed: %q %d x %d", d.modal.title, d.modal.width, d.modal.height)
	}
}

func TestP33SSHSnippetNewInputTabNewlineAutoEnterAndPersistence(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	writes := p33SnippetHookTerminalWrites(t)
	d := detailModalWindow(t)
	defer d.closeModal()
	d.app.module = moduleSSH
	d.liveDataDir = t.TempDir()
	// 预置一个无关片段，验证新建是追加而不是覆盖。
	if !d.saveSSHSnippetFull("", "Keep", "echo keep", "g0", false) {
		t.Fatal("seed snippet save failed")
	}

	p19ActivateOwner(d.hwnd)
	d.openSSHSnippetModal("")
	if !d.modal.open || d.modal.sshSnippetUI == nil || d.modal.winuiWin == nil {
		t.Fatal("new snippet WinUI modal failed to open")
	}
	st := d.modal.sshSnippetUI
	w := d.modal.winuiWin
	nameH, groupH, cmdH := p33SnippetFieldHandles(t, d, st)
	_ = w.Snapshot()
	nameH, groupH, cmdH = p33SnippetFieldHandles(t, d, st)
	if p19FocusWindow() != nameH {
		t.Fatalf("initial focus=%x want name edit %x", p19FocusWindow(), nameH)
	}
	if st.nameEdit.Multiline || st.groupEdit.Multiline || !st.cmdEdit.Multiline || st.cmdEdit.Submit != 0 || !st.cmdEdit.Monospace {
		t.Fatalf("edit modes wrong: name=%+v group=%+v cmd=%+v", st.nameEdit, st.groupEdit, st.cmdEdit)
	}

	// Tab: 名称 → 分组 → 命令；Shift+Tab: 命令 → 分组 → 名称。
	p19SendKey(nameH, vkTabKey, 0)
	_ = w.Snapshot()
	if p19FocusWindow() != groupH {
		t.Fatalf("Tab from name focus=%x want group %x", p19FocusWindow(), groupH)
	}
	p19SendKey(groupH, vkTabKey, 0)
	_ = w.Snapshot()
	if p19FocusWindow() != cmdH {
		t.Fatalf("Tab from group focus=%x want cmd %x", p19FocusWindow(), cmdH)
	}
	p19SetShiftState(true)
	p19SendKey(cmdH, vkTabKey, 0)
	_ = w.Snapshot()
	p19SetShiftState(false)
	if p19FocusWindow() != groupH {
		t.Fatalf("Shift+Tab from cmd focus=%x want group %x", p19FocusWindow(), groupH)
	}
	p19SetShiftState(true)
	p19SendKey(groupH, vkTabKey, 0)
	_ = w.Snapshot()
	p19SetShiftState(false)
	if p19FocusWindow() != nameH {
		t.Fatalf("Shift+Tab from group focus=%x want name %x", p19FocusWindow(), nameH)
	}

	// 真实键盘/字符消息输入名称、分组；命令区 Enter 换行并保留空白/Unicode/模板占位。
	p33SnippetSendCharText(nameH, "磁盘 用法")
	p33SnippetSendCharText(groupH, "运维/常用")
	wapi.SetFocus(cmdH)
	_ = w.Snapshot()
	p33SnippetSendCharText(cmdH, "  echo 你好 {{who:世界}}")
	p19SendKey(cmdH, vkReturn, 0)
	wapi.SendMessageW(cmdH, wapi.WM_CHAR, 13, 1)
	p33SnippetSendCharText(cmdH, "ls -la  ")
	wapi.UpdateWindow(snapshotOwnedModalHWNDForP33(d))

	// AutoEnter 通过真实鼠标点击勾选。
	clickOwnedModal(t, d, st.autoR)
	if !st.autoEnter {
		t.Fatal("autoEnter checkbox click did not toggle on")
	}
	// 输入过程尚未落盘。
	if len(d.app.ssh.sidebar.Snippets) != 1 {
		t.Fatal("typing wrote snippets before save")
	}
	wantCmd := "  echo 你好 {{who:世界}}\nls -la  "
	clickOwnedModal(t, d, st.okR)
	if d.modal.open || d.modal.winuiWin != nil || d.modal.sshSnippetUI != nil || !st.closed {
		t.Fatalf("save click did not close modal cleanly: open=%v closed=%v", d.modal.open, st.closed)
	}
	snips := d.app.ssh.sidebar.Snippets
	if len(snips) != 2 {
		t.Fatalf("expected appended snippet (2 total), got %d", len(snips))
	}
	item := snips[1]
	if item.Name != "磁盘 用法" || item.Group != "运维/常用" || item.Command != wantCmd || !item.AutoEnter {
		t.Fatalf("saved snippet mismatch: got %+v want name=%q group=%q cmd=%q auto=true", item, "磁盘 用法", "运维/常用", wantCmd)
	}
	if *writes != nil && len(*writes) != 0 {
		t.Fatalf("save sent bytes to terminal: %q", *writes)
	}

	// 从磁盘恢复（loadSSHSnippetFull/loadSSHSidebar）验证真实持久化与回显。
	d.app.ssh.sidebar.Snippets = nil
	d.loadSSHSidebar()
	if len(d.app.ssh.sidebar.Snippets) != 2 || d.app.ssh.sidebar.Snippets[1].Command != wantCmd || !d.app.ssh.sidebar.Snippets[1].AutoEnter {
		t.Fatalf("persisted snippets not restored correctly: %+v", d.app.ssh.sidebar.Snippets)
	}

	// 编辑入口回显与 LF/CRLF 归一语义。
	p19ActivateOwner(d.hwnd)
	d.openSSHSnippetModal(item.ID)
	stE := d.modal.sshSnippetUI
	if d.modal.title != "编辑命令片段" || stE == nil || stE.editID != item.ID || !stE.autoEnter {
		t.Fatalf("edit modal title/id/autoEnter echo wrong: title=%q st=%+v", d.modal.title, stE)
	}
	_, _, cmdEH := p33SnippetFieldHandles(t, d, stE)
	// WM_GETTEXT 返回 CRLF，归一为 LF 后必须与原始保存内容一致。
	if got := strings.ReplaceAll(nativeEditText(cmdEH), "\r\n", "\n"); got != wantCmd {
		t.Fatalf("edit reopen command round-trip mismatch: got %q want %q", got, wantCmd)
	}
	// 取消不修改原片段。
	p19SetEditText(cmdEH, "changed draft should not persist")
	clickOwnedModal(t, d, stE.cancelR)
	if d.modal.open || d.app.ssh.sidebar.Snippets[1].Command != wantCmd {
		t.Fatalf("cancel persisted draft: open=%v cmd=%q", d.modal.open, d.app.ssh.sidebar.Snippets[1].Command)
	}
}

func TestP33SSHSnippetIMECompositionGuardsEnterEscAndSubmitModes(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	writes := p33SnippetHookTerminalWrites(t)
	d := detailModalWindow(t)
	defer d.closeModal()
	d.app.module = moduleSSH
	d.liveDataDir = t.TempDir()
	d.saveSSHSnippetFull("", "Orig", "echo orig", "g", false)
	id := d.app.ssh.sidebar.Snippets[0].ID

	p19ActivateOwner(d.hwnd)
	d.openSSHSnippetModal(id)
	st := d.modal.sshSnippetUI
	nameH, _, cmdH := p33SnippetFieldHandles(t, d, st)
	_ = d.modal.winuiWin.Snapshot()
	p19SetEditText(nameH, "Renamed")
	_ = d.modal.winuiWin.Snapshot()

	// 组合期 Enter 不保存，组合期第一次 Esc 只取消组合、不关闭弹窗、不丢已提交草稿。
	wapi.SendMessageW(nameH, 0x010D, 0, 0) // WM_IME_STARTCOMPOSITION
	p19SendKey(nameH, vkReturn, 0)
	if !d.modal.open || d.app.ssh.sidebar.Snippets[0].Name != "Orig" {
		t.Fatal("composing Enter submitted snippet")
	}
	p19SendKey(nameH, vkEscape, 0)
	if !d.modal.open || nativeEditText(nameH) != "Renamed" {
		t.Fatalf("first composing Esc closed modal or lost committed draft: open=%v text=%q", d.modal.open, nativeEditText(nameH))
	}
	wapi.SendMessageW(nameH, 0x010E, 0, 0) // WM_IME_ENDCOMPOSITION

	// 命令区 Enter（非组合）插入换行而不触发保存。
	p19SendKey(cmdH, vkReturn, 0)
	wapi.SendMessageW(cmdH, wapi.WM_CHAR, 13, 1)
	if !d.modal.open || d.app.ssh.sidebar.Snippets[0].Command != "echo orig" {
		t.Fatal("multiline Enter triggered save instead of newline")
	}

	// 非组合期第二次 Esc 关闭且不保存草稿。
	wapi.SetFocus(nameH)
	p19SendKey(nameH, vkEscape, 0)
	_ = d.modal.winuiWin.Snapshot()
	if d.modal.open {
		// 若 WM_KEYDOWN 焦点仍在窗口分派链外，走真实窗口 Esc 消息确认关闭。
		p19SendKey(snapshotOwnedModalHWNDForP33(d), vkEscape, 0)
	}
	if d.modal.open || d.modal.sshSnippetUI != nil {
		t.Fatal("non-composing Esc did not close snippet modal")
	}
	if d.app.ssh.sidebar.Snippets[0].Name != "Orig" || d.app.ssh.sidebar.Snippets[0].Command != "echo orig" {
		t.Fatalf("Esc close persisted draft: %+v", d.app.ssh.sidebar.Snippets[0])
	}

	// 单行名称编辑内 Enter（Submit）保存当前修改并关闭；AutoEnter 不额外发字节。
	p19ActivateOwner(d.hwnd)
	d.openSSHSnippetModal(id)
	st2 := d.modal.sshSnippetUI
	name2, _, _ := p33SnippetFieldHandles(t, d, st2)
	p19SetEditText(name2, "EnterSaved")
	wapi.UpdateWindow(snapshotOwnedModalHWNDForP33(d))
	p19SendKey(name2, vkReturn, 0)
	if d.modal.open || d.app.ssh.sidebar.Snippets[0].Name != "EnterSaved" {
		t.Fatalf("single-line Enter did not save/close: open=%v name=%q", d.modal.open, d.app.ssh.sidebar.Snippets[0].Name)
	}
	if len(*writes) != 0 {
		t.Fatalf("snippet save sent terminal bytes: %q", *writes)
	}
}

func TestP33SSHSnippetSaveIgnoresPreeditAndUnavailableFields(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.closeModal()
	d.app.module = moduleSSH
	d.liveDataDir = t.TempDir()
	for _, preedit := range []bool{true, false} {
		d.openSSHSnippetModal("")
		st := d.modal.sshSnippetUI
		name, _, command := p33SnippetFieldHandles(t, d, st)
		p19SetEditText(command, "echo draft")
		if preedit {
			wapi.SendMessageW(name, 0x10d, 0, 0) // WM_IME_STARTCOMPOSITION
			p19SetEditText(name, "未确认")
			if st.nameEdit.Value != "" || nativeEditText(name) == "" {
				t.Fatal("IME fixture did not isolate native draft")
			}
		} else {
			p19SetEditText(name, "valid")
			st.nameEdit.Multiline = true // incompatible with Submit, forces TextField to return an error
			d.modal.winuiWin.Invalidate()
			_ = snapshotOwnedModal(t, d)
		}
		n := len(d.app.ssh.sidebar.Snippets)
		st.saveDraft(d.modal.winuiWin)
		if !d.modal.open || len(d.app.ssh.sidebar.Snippets) != n {
			t.Errorf("saved invalid draft (preedit=%v)", preedit)
		}
		d.closeModal()
	}
}

func TestP33SSHSnippetValidationStorageFailureStaleAndSingleWrite(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := detailModalWindow(t)
	defer d.closeModal()
	d.app.module = moduleSSH
	d.liveDataDir = t.TempDir()

	// 1. 名称为空白 → 校验失败：保持弹窗、草稿原样、错误可见、焦点回名称、无写入。
	d.openSSHSnippetModal("")
	st := d.modal.sshSnippetUI
	nameH, groupH, cmdH := p33SnippetFieldHandles(t, d, st)
	p19SetEditText(nameH, "   ")
	p19SetEditText(groupH, "grp")
	p19SetEditText(cmdH, "echo keep")
	wapi.UpdateWindow(snapshotOwnedModalHWNDForP33(d))
	clickOwnedModal(t, d, st.okR)
	wapi.UpdateWindow(snapshotOwnedModalHWNDForP33(d))
	if !d.modal.open || st.errMsg != "请输入片段名称和 Shell 命令" {
		t.Fatalf("blank name validation failed to block save: open=%v err=%q", d.modal.open, st.errMsg)
	}
	if nativeEditText(nameH) != "   " || nativeEditText(cmdH) != "echo keep" || len(d.app.ssh.sidebar.Snippets) != 0 {
		t.Fatalf("validation failure lost draft or wrote data: name=%q cmd=%q n=%d", nativeEditText(nameH), nativeEditText(cmdH), len(d.app.ssh.sidebar.Snippets))
	}
	if p19FocusWindow() != nameH {
		t.Fatalf("validation failure did not restore name focus: focus=%x want %x", p19FocusWindow(), nameH)
	}

	// 2. 命令为空白 → 焦点回到命令输入框，名称草稿保持。
	p19SetEditText(nameH, "ValidName")
	p19SetEditText(cmdH, "   ")
	wapi.UpdateWindow(snapshotOwnedModalHWNDForP33(d))
	clickOwnedModal(t, d, st.okR)
	wapi.UpdateWindow(snapshotOwnedModalHWNDForP33(d))
	if !d.modal.open || st.errMsg != "请输入片段名称和 Shell 命令" || p19FocusWindow() != cmdH {
		t.Fatalf("blank command validation: open=%v err=%q focus=%x want cmd=%x", d.modal.open, st.errMsg, p19FocusWindow(), cmdH)
	}

	// 3. 存储失败：完整草稿保留、错误可见、不写内存/磁盘；清除故障后重试成功一次。
	d.app.ssh.sidebar.err = errors.New("simulated disk failure")
	p19SetEditText(cmdH, "echo durable\nline2")
	wapi.UpdateWindow(snapshotOwnedModalHWNDForP33(d))
	clickOwnedModal(t, d, st.okR)
	wapi.UpdateWindow(snapshotOwnedModalHWNDForP33(d))
	if !d.modal.open || st.errMsg != "保存失败，请检查工作区存储" || len(d.app.ssh.sidebar.Snippets) != 0 {
		t.Fatalf("storage failure not surfaced: open=%v err=%q n=%d", d.modal.open, st.errMsg, len(d.app.ssh.sidebar.Snippets))
	}
	if nativeEditText(cmdH) != "echo durable\r\nline2" && strings.ReplaceAll(nativeEditText(cmdH), "\r\n", "\n") != "echo durable\nline2" {
		t.Fatalf("storage failure lost command draft: %q", nativeEditText(cmdH))
	}
	d.app.ssh.sidebar.err = nil
	// 连按保存（连续三次同步触发）最多成功写入一次。
	st.saveDraft(d.modal.winuiWin)
	st.saveDraft(d.modal.winuiWin)
	st.saveDraft(d.modal.winuiWin)
	if d.modal.open || len(d.app.ssh.sidebar.Snippets) != 1 {
		t.Fatalf("triple rapid save wrote more than once or stayed open: open=%v n=%d", d.modal.open, len(d.app.ssh.sidebar.Snippets))
	}
	savedID := d.app.ssh.sidebar.Snippets[0].ID

	// 4. 编辑期间原片段被外部替换 → 拒绝覆盖并提示，草稿保留。
	d.openSSHSnippetModal(savedID)
	stE := d.modal.sshSnippetUI
	enH, _, ecH := p33SnippetFieldHandles(t, d, stE)
	p19SetEditText(enH, "MyDraft")
	p19SetEditText(ecH, "echo my draft")
	if !d.saveSSHSnippetFull(savedID, "ExternalReplace", "echo external", "g2", true) {
		t.Fatal("external replace failed")
	}
	clickOwnedModal(t, d, stE.okR)
	wapi.UpdateWindow(snapshotOwnedModalHWNDForP33(d))
	if !d.modal.open || !strings.Contains(stE.errMsg, "已被删除或修改") {
		t.Fatalf("replaced snippet was not rejected: open=%v err=%q", d.modal.open, stE.errMsg)
	}
	cur := d.sshSnippetByID(savedID)
	if cur == nil || cur.Name != "ExternalReplace" || cur.Command != "echo external" {
		t.Fatalf("rejected save overwrote external edit: %+v", cur)
	}
	if nativeEditText(enH) != "MyDraft" {
		t.Fatalf("stale rejection lost user draft: %q", nativeEditText(enH))
	}
	d.closeModal()

	// 5. 编辑期间原片段被删除 → 同样拒绝覆盖/复活。
	d.openSSHSnippetModal(savedID)
	stD := d.modal.sshSnippetUI
	_, _, dcH := p33SnippetFieldHandles(t, d, stD)
	p19SetEditText(dcH, "echo still draft")
	d.removeSSHSnippet(savedID)
	clickOwnedModal(t, d, stD.okR)
	wapi.UpdateWindow(snapshotOwnedModalHWNDForP33(d))
	if !d.modal.open || !strings.Contains(stD.errMsg, "已被删除或修改") || d.sshSnippetByID(savedID) != nil {
		t.Fatalf("deleted snippet guard failed: open=%v err=%q exists=%v", d.modal.open, stD.errMsg, d.sshSnippetByID(savedID) != nil)
	}
	d.closeModal()

	// 6. 不存在的编辑 ID 直接返回不打开。
	d.openSSHSnippetModal("missing-snippet-id")
	if d.modal.open {
		t.Fatal("openSSHSnippetModal opened missing id")
	}
}

func TestP33SSHSnippetCloseModesFocusRestoreAndDestroyedGuards(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, sess := sshViewportNativeWindow(t)
	defer func() {
		d.closeModal()
		if d.toastTimer != nil {
			d.toastTimer.Stop()
		}
	}()
	d.app.module = moduleSSH
	d.liveDataDir = t.TempDir()
	d.active = true
	d.saveSSHSnippetFull("", "FocusSnippet", "echo hi", "", true)
	id := d.app.ssh.sidebar.Snippets[0].ID
	sess.status = sshConnected
	d.app.ssh.active = 0
	d.app.ssh.termFocus = 0

	// 三种非保存关闭方式（Esc/标题栏 WM_CLOSE/取消按钮）均恢复仍有效 SSH 会话焦点且不写片段。
	for _, mode := range []string{"cancel", "wmClose", "esc-window"} {
		d.app.ssh.termFocus = 0
		p19ActivateOwner(d.hwnd)
		d.openSSHSnippetModal(id)
		if !d.modal.open || d.modal.sshSnippetUI == nil {
			t.Fatalf("%s: open failed", mode)
		}
		st := d.modal.sshSnippetUI
		mh := snapshotOwnedModal(t, d)
		switch mode {
		case "cancel":
			clickOwnedModal(t, d, st.cancelR)
		case "wmClose":
			wapi.SendMessageW(mh, wmClose, 0, 0)
		case "esc-window":
			p19SendKey(mh, vkEscape, 0)
		}
		if d.modal.open || d.modal.winuiWin != nil || d.modal.sshSnippetUI != nil || !st.closed {
			t.Fatalf("%s did not close cleanly: open=%v winui=%v ref=%v closed=%v", mode, d.modal.open, d.modal.winuiWin != nil, d.modal.sshSnippetUI != nil, st.closed)
		}
		if !isWindowEnabledTest(d.hwnd) {
			t.Fatalf("%s left owner disabled", mode)
		}
		if d.app.ssh.termFocus != sess.id {
			t.Fatalf("%s did not restore connected SSH terminal focus: termFocus=%d want %d", mode, d.app.ssh.termFocus, sess.id)
		}
	}

	// 同一会话重连后不可把关闭事件转交给新一代终端。
	d.app.ssh.termFocus = 0
	p19ActivateOwner(d.hwnd)
	d.openSSHSnippetModal(id)
	sess.gen++
	d.closeModal()
	if d.app.ssh.termFocus != 0 {
		t.Error("old snippet modal restored focus to a reconnected session")
	}

	// 会话已断开/不再连接时关窗：禁止误还焦给该会话、不发送字节。
	d.app.ssh.termFocus = 0
	p19ActivateOwner(d.hwnd)
	d.openSSHSnippetModal(id)
	stDisc := d.modal.sshSnippetUI
	sess.status = sshDisconnected
	clickOwnedModal(t, d, stDisc.okR) // 保存也不向会话发字节；焦点也不应恢复到已断开会话
	if d.modal.open || d.app.ssh.termFocus == sess.id {
		t.Fatalf("disconnected session focus restored or modal stayed open: open=%v termFocus=%d", d.modal.open, d.app.ssh.termFocus)
	}
	sess.status = sshConnected

	// 重复关闭幂等。
	d.closeModal()
	d.closeModal()
	if d.modal.open || d.modal.sshSnippetUI != nil {
		t.Fatal("repeated close left state")
	}

	// 宿主先销毁（DestroyWindow owner）：同步回收子窗/视图状态，不留悬挂引用。
	p19ActivateOwner(d.hwnd)
	d.openSSHSnippetModal(id)
	stOwner := d.modal.sshSnippetUI
	wapi.DestroyWindow(d.hwnd)
	if d.modal.open || d.modal.winuiWin != nil || d.modal.sshSnippetUI != nil || !stOwner.closed {
		t.Fatalf("owner destroy left snippet state: open=%v winui=%v ref=%v closed=%v", d.modal.open, d.modal.winuiWin != nil, d.modal.sshSnippetUI != nil, stOwner.closed)
	}
	d.closeModal() // 销毁后重复关闭安全
}

func TestP33SSHSnippetThemesDPINarrowDynamicSwitchAndThirtyRounds(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	oldG := gDPI
	t.Cleanup(func() { gDPI = oldG })
	d := detailModalWindow(t)
	defer d.closeModal()
	d.app.module = moduleSSH
	d.app.settings.UIScale = 100
	d.liveDataDir = t.TempDir()
	d.saveSSHSnippetFull("", "DPIName", "echo one\necho two\necho {{v:默认}}", "DPI分组", true)
	id := d.app.ssh.sidebar.Snippets[0].ID

	for _, dark := range []bool{false, true} {
		for _, dpi := range []int32{96, 144, 192} {
			p19ActivateOwner(d.hwnd)
			if d.openSSHSnippetModal(id); !d.modal.open {
				t.Fatalf("open dark=%v dpi=%d failed", dark, dpi)
			}
			w := d.modal.winuiWin
			mh := snapshotOwnedModal(t, d)
			d.app.theme = newTheme(dark)
			w.SetTheme(modalTheme(d.app.theme))
			d.onDpiChanged(uintptr(dpi), 0)
			wapi.SendMessageW(mh, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			p19ResizeModal(t, d, mh, sshSnippetModalW, sshSnippetModalH)
			w.Invalidate()
			wapi.UpdateWindow(mh)
			if w.Snapshot() == nil || w.DPI() != dpi {
				t.Fatalf("dark=%v dpi=%d snapshot/DPI failed", dark, dpi)
			}
			st := d.modal.sshSnippetUI
			p33AssertSnippetLayout(t, d, st)
			// 窄宽窗口（380 DIP）：输入框与底栏按钮均不重叠不出界，原生 HWND 跟随外壳。
			p19ResizeModal(t, d, mh, 380, sshSnippetModalH)
			p33AssertSnippetLayout(t, d, st)
			nameH, groupH, cmdH := st.nativeEditHandles()
			l1, t1, _, _ := p19ControlRect(nameH, mh)
			l2, _, _, _ := p19ControlRect(groupH, mh)
			l3, tc, _, _ := p19ControlRect(cmdH, mh)
			if l1 < st.nameShell.Left-2 || l2 < st.groupShell.Left-2 || l3 < st.cmdShell.Left-2 ||
				t1 < st.nameShell.Top || tc > st.cmdShell.Bottom+2 {
				t.Fatalf("native edit positions out of shells: name=(%d,%d) groupL=%d cmd=(%d,%d) shells=%+v/%+v/%+v",
					l1, t1, l2, l3, tc, st.nameShell, st.groupShell, st.cmdShell)
			}
			d.closeModal()
			if d.modal.open || d.modal.sshSnippetUI != nil {
				t.Fatal("matrix round close failed")
			}
		}
	}
	d.app.theme = newTheme(false)
	d.dpi = 96
	d.onDpiChanged(96, 0)

	// 同一实例 144→192→96 动态切换：原生草稿文本与焦点编辑框稳定不重建/不丢字。
	p19ActivateOwner(d.hwnd)
	d.openSSHSnippetModal(id)
	mh := snapshotOwnedModal(t, d)
	w := d.modal.winuiWin
	st := d.modal.sshSnippetUI
	nameH, _, _ := p33SnippetFieldHandles(t, d, st)
	draftName := "跨 DPI 草稿名"
	p19SetEditText(nameH, draftName)
	wapi.SetFocus(nameH)
	_ = w.Snapshot()
	for round := 0; round < 3; round++ {
		for _, dpi := range []int32{144, 192, 96} {
			d.onDpiChanged(uintptr(dpi), 0)
			wapi.SendMessageW(mh, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			p19ResizeModal(t, d, mh, sshSnippetModalW, sshSnippetModalH)
			w.Invalidate()
			wapi.UpdateWindow(mh)
			if w.DPI() != dpi || w.Snapshot() == nil {
				t.Fatalf("dynamic switch dpi=%d not applied", dpi)
			}
			p33AssertSnippetLayout(t, d, st)
			curNameH, _, _ := st.nativeEditHandles()
			if curNameH != nameH || nativeEditText(nameH) != draftName {
				t.Fatalf("DPI switch remounted or lost edit text: handle %x->%x text=%q", nameH, curNameH, nativeEditText(nameH))
			}
		}
	}
	d.closeModal()

	// 预热后同状态连续 30 轮打开、原生输入/勾选/快照绘制、交替关闭方式：GDI/USER 净增 <= 0。
	runRound := func(i int) {
		p19ActivateOwner(d.hwnd)
		d.openSSHSnippetModal(id)
		if !d.modal.open {
			t.Fatalf("round %d open failed", i)
		}
		win := d.modal.winuiWin
		mhw := snapshotOwnedModal(t, d)
		stR := d.modal.sshSnippetUI
		nameRH, _, cmdRH := p33SnippetFieldHandles(t, d, stR)
		p19SetEditText(nameRH, "固定轮次名称")
		p19SetEditText(cmdRH, "echo stable\r\nline2")
		win.Invalidate()
		wapi.UpdateWindow(mhw)
		_ = win.Snapshot()
		switch i % 3 {
		case 0:
			clickOwnedModal(t, d, stR.cancelR)
		case 1:
			wapi.SendMessageW(mhw, wmClose, 0, 0)
		default:
			d.closeModal()
		}
		if d.modal.open || d.modal.sshSnippetUI != nil || d.modal.winuiWin != nil || !stR.closed {
			t.Fatalf("round %d did not close cleanly", i)
		}
	}
	for i := 0; i < 5; i++ {
		runRound(i)
	}
	runtime.GC()
	g0, u0 := gdiHandleCount(), userHandleCount()
	peakG, peakU := g0, u0
	start := time.Now()
	for i := 0; i < 30; i++ {
		runRound(100 + i)
		g, u := gdiHandleCount(), userHandleCount()
		if g > peakG {
			peakG = g
		}
		if u > peakU {
			peakU = u
		}
	}
	g1, u1 := gdiHandleCount(), userHandleCount()
	t.Logf("P33 SSH snippet 30 rounds GDI %d -> %d (peak %d) USER %d -> %d (peak %d) elapsed=%s",
		g0, g1, peakG, u0, u1, peakU, time.Since(start).Round(time.Millisecond))
	if g0 <= 0 || u0 <= 0 || g1 > g0 || u1 > u0 {
		t.Fatalf("SSH snippet 30-round handle growth: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
	}
}

// 仅测试通过几何位置定位 EDIT，用于发送原生消息。
func (st *winuiSSHSnippetView) nativeEditHandles() (nameH, groupH, cmdH uintptr) {
	if st == nil || st.d == nil || st.d.hwnd == 0 || st.closed {
		return 0, 0, 0
	}
	mh, _, _ := getWindow.Call(st.d.hwnd, 6) // GW_ENABLEDPOPUP
	if mh == 0 || mh == st.d.hwnd {
		return 0, 0, 0
	}
	cls, _ := windows.UTF16PtrFromString("EDIT")
	findProc := user32.NewProc("FindWindowExW")
	var prev uintptr
	for i := 0; i < 64; i++ {
		h, _, _ := findProc.Call(mh, prev, uintptr(unsafe.Pointer(cls)), 0)
		if h == 0 {
			break
		}
		prev = h
		var r wapi.RECT
		if !wapi.GetWindowRect(h, &r) {
			continue
		}
		pt := wapi.POINT{X: (r.Left + r.Right) / 2, Y: (r.Top + r.Bottom) / 2}
		procScreenToClient.Call(mh, uintptr(unsafe.Pointer(&pt)))
		p := gfx.Point{X: pt.X, Y: pt.Y}
		inRect := func(b gfx.Rect) bool {
			return p.X >= b.Left && p.X < b.Right && p.Y >= b.Top && p.Y < b.Bottom
		}
		switch {
		case nameH == 0 && inRect(st.nameShell):
			nameH = h
		case groupH == 0 && inRect(st.groupShell):
			groupH = h
		case cmdH == 0 && inRect(st.cmdShell):
			cmdH = h
		}
	}
	return nameH, groupH, cmdH
}
