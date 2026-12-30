package main

import (
	"github.com/twgh/xcgui/wapi"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func TestIMECommitEchoAndCancel(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.find.open = true
	d.focusAfterPaint = act("sql-find-input", "", 0)
	const value = "中文🚀"
	if !d.handleIME(wmImeStartComposition, 0, 0) || !d.applyIMECommit(value) {
		t.Fatal("commit rejected")
	}
	d.handleIME(wmImeEndComposition, 0, 0)
	for _, u := range utf16.Encode([]rune(value)) {
		d.handleIME(wmImeChar, uintptr(u), 0)
		d.onChar(uintptr(u))
	}
	if d.find.query != value {
		t.Fatalf("duplicate: %q", d.find.query)
	}
	d.handleIME(wmImeStartComposition, 0, 0)
	if !d.onKeyDown(vkEscape) || !d.find.open || d.ime.active {
		t.Fatal("Esc closed find bar")
	}
	d.handleIME(wmImeChar, '迟', 0)
	d.imeKeyBoundary()
	d.onChar('中')
	if d.find.query != value+"中" {
		t.Fatal(d.find.query)
	}
}

func TestIMEFallbackAndViewSwitch(t *testing.T) {
	d := v8API()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.api.body = ""
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 100, 30), act("api-body", "", 0), "正文")
	d.focusIndex = 0
	d.handleIME(wmImeStartComposition, 0, 0)
	for _, u := range utf16.Encode([]rune("你😀")) {
		d.handleIME(wmImeChar, uintptr(u), 0)
		d.onChar(uintptr(u))
	}
	d.handleIME(wmImeStartComposition, 0, 0)
	d.app.api.viewID++
	d.handleIME(wmImeChar, '错', 0)
	if d.app.api.body != "你😀" {
		t.Fatalf("body %q", d.app.api.body)
	}
}

func TestClipboardBackoff(t *testing.T) {
	for _, success := range []int{1, 4, 7} {
		n := 0
		delay := time.Duration(0)
		ok := retryClipboard(func() bool { n++; return n == success }, func(dt time.Duration) {
			if dt != 8*time.Millisecond<<(n-1) {
				t.Fatalf("delay %v", dt)
			}
			delay += dt
		})
		if ok != (success <= 6) || n != min(success, 6) || delay > 248*time.Millisecond {
			t.Fatal(ok, n, delay)
		}
	}
}

func TestClipboardIsolatedScintilla(t *testing.T) {
	if isolatedClipboard == nil {
		t.Skip("requires the default in-memory clipboard")
	}
	const want = "测试 SQL"
	d, _, pane := completionTestWindow(t)
	pane.SetText(want + " text")
	pane.SetSelection(0, len(want))
	pane.Copy()
	if got := getClipboardText(d.hwnd); got != want {
		t.Fatalf("copy got %q", got)
	}
	pane.Cut()
	if got := pane.GetText(); got != " text" {
		t.Fatalf("cut got %q", got)
	}
	pane.Paste()
	if got := pane.GetText(); got != want+" text" {
		t.Fatalf("paste got %q", got)
	}
	const marker = "retained"
	if !setClipboardText(0, marker) {
		t.Fatal("set clipboard")
	}
	for _, dark := range []bool{true, false} {
		pane.ApplyTheme(dark, 144)
	}
	if got := getClipboardText(0); got != marker {
		t.Fatalf("theme change replaced clipboard with %q", got)
	}
}

func TestClipboardBusyWorkerDoesNotBlockUI(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	owner := createTestWindow("clipboard-test", false, nil)
	if owner == 0 {
		t.Fatal("no test window")
	}
	defer procDestroyWindow.Call(owner)
	if !openTextClipboard(owner) {
		t.Fatal("clipboard already occupied")
	}
	defer closeTextClipboard()
	d := &nativeWindow{app: newAppState()}
	d.clipboardJob(func() bool { return true }, func() { t.Error("worker opened occupied clipboard") })
	if !d.clipPending {
		t.Fatal("missing pending state")
	}
	deadline := time.Now().Add(3 * time.Second)
	for d.clipPending && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		d.drainPending()
	}
	if d.clipPending || !strings.Contains(d.app.toast, "占用") {
		t.Fatalf("pending=%v toast=%q", d.clipPending, d.app.toast)
	}
}

func TestClipboardFailedSSHPreservesSelection(t *testing.T) {
	d, s := sshSelWindow(t)
	d.sshTermFocusViewport(s)
	sshTermFeed(s, "hello")
	d.app.ssh.termSel = sshTermSelection{active: true, anchor: sshTermSelPos{}, caret: sshTermSelPos{row: 0, col: 4}}
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	clipboardWriter = func(uintptr, string) bool { return false }
	if !d.sshHandleTermKey('C', true, false, false) || d.sshTermSelectedText() == "" || !strings.Contains(d.app.toast, "失败") {
		t.Fatal(d.app.toast)
	}
}

func TestIMESFTPFilterEnterEscape(t *testing.T) {
	parent := v22CreateParent(t)
	d, s := sshSelWindow(t)
	d.hwnd = parent
	d.layout.workArea = box(0, 0, 1200, 800)
	s.sftpOpen = true
	s.sftpFilter = "中文"
	d.beginSFTPInput(s, true)
	defer d.destroySFTPPathEdit()
	h := d.app.ssh.sftpPathHwnd
	if h == 0 {
		t.Fatal("missing native EDIT")
	}
	send := func(msg, key uintptr) { wapi.SendMessageW(h, uint32(msg), key, 0) }
	send(wmImeStartComposition, 0)
	send(0x100, vkReturn)
	if !s.sftpPathEditing || !d.sftpComposing {
		t.Fatal("candidate selection closed filter")
	}
	send(0x100, vkEscape)
	if !s.sftpPathEditing || d.sftpComposing || s.sftpFilter != "中文" {
		t.Fatal("Esc cleared filter")
	}
	send(0x100, vkEscape)
	if s.sftpPathEditing || s.sftpFilter != "" {
		t.Fatal("second Esc did not close filter")
	}
}

func TestIMESSHSingleSendAndReconnect(t *testing.T) {
	d, s := sshSelWindow(t)
	d.sshTermFocusViewport(s)
	old := sshTestWriteSessionHook
	defer func() { sshTestWriteSessionHook = old }()
	var writes []string
	sshTestWriteSessionHook = func(id int, b []byte) bool { writes = append(writes, string(b)); return true }
	d.handleIME(wmImeStartComposition, 0, 0)
	d.onKeyDown(vkReturn)
	d.onChar(vkReturn)
	d.applyIMECommit("中文")
	for _, u := range utf16.Encode([]rune("中文")) {
		d.handleIME(wmImeChar, uintptr(u), 0)
		d.onChar(uintptr(u))
	}
	d.handleIME(wmImeStartComposition, 0, 0)
	s.gen++
	d.handleIME(wmImeChar, '迟', 0)
	if len(writes) != 1 || writes[0] != "中文" || d.ime.active {
		t.Fatal(writes)
	}
}

func TestClipboardAPICutFailureRetainsURL(t *testing.T) {
	d := v8API()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 32), act("api-url", "", 0), "URL")
	d.focusIndex = 0
	const url = "https://example.org/中文"
	d.app.api.url = url
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	clipboardWriter = func(uintptr, string) bool { return false }
	d.apiFieldControl(1)
	d.apiFieldControl(24)
	if d.app.api.url != url || !strings.Contains(d.app.toast, "失败") {
		t.Fatal(d.app.toast)
	}
}
