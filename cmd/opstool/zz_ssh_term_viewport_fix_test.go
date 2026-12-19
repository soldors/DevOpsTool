package main

import (
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/fxtest"
)

func sshViewportTestWindow(t *testing.T) (*nativeWindow, *sshSession) {
	t.Helper()
	d := xshellWindow(t)
	t.Cleanup(d.painter.release)
	t.Cleanup(d.releaseSSHPreferenceFont)
	t.Cleanup(d.stopSSHCursorBlink)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	if !d.sshTermFocusViewport(sess) {
		t.Fatal("terminal did not take focus")
	}
	return d, sess
}

func TestSSHTermViewportFixBottomRowAndCursor(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d-dpi-dark-%t", dpi, dark), func(t *testing.T) {
				runtime.LockOSThread()
				defer runtime.UnlockOSThread()
				d, sess := sshViewportTestWindow(t)
				d.dpi = dpi
				d.app.theme = newTheme(dark)
				d.painter.release()
				d.painter = newNativePainter(dpi, d.app.theme)

				width := d.px(1280)
				surface, pixels, ok := newIconBitmap(0, width)
				if !ok {
					t.Fatal("allocate terminal frame DIB")
				}
				defer surface.release()
				d.layout.workArea = v5WorkArea(width, d.px(800))
				paint := func() {
					d.hits.reset()
					d.paintSSH(surface.dc, d.layout.workArea)
					flushIconGDI.Call()
				}
				paint()
				metrics := d.app.ssh.termMetrics
				viewport := d.sshTerminalViewport(d.sshTerminalRectForPanel(), sess)
				if metrics.cols <= 80 || sess.grid.cols != metrics.cols || sess.grid.rows != metrics.rows ||
					metrics.textY+int32(metrics.rows)*metrics.lineH+d.px(10) > viewport.Bottom {
					t.Fatalf("viewport %+v, metrics %+v, grid %dx%d", viewport, metrics, sess.grid.cols, sess.grid.rows)
				}

				for range 52 {
					d.onLiveSSHOutput(sess.id, sess.gen, []byte("line above the prompt\r\n"))
				}
				d.app.ssh.cursorOn = false
				d.onLiveSSHOutput(sess.id, sess.gen, []byte("host$ cd /home/\r\n\x1b]0;home\x07\x1b[?25n\x1b[?2004hhost$ echo hello_bottom"))
				paint()
				if len(sess.scrollback) == 0 || !d.sshCursorVisibleNow() {
					t.Fatal("scrolling and OSC/CSI prompt updates hid the caret")
				}
				caret := d.app.ssh.termCaret
				rows, start := sshTermViewRows(sess, metrics.rows)
				cursorRow := len(sess.scrollback) + sess.grid.curRow - start
				if cursorRow != metrics.rows-1 || rows[cursorRow].row != sess.grid.curRow ||
					!strings.Contains(sess.grid.rowText(sess.grid.curRow), "echo hello_bottom") ||
					caret.Top != metrics.textY+int32(cursorRow)*metrics.lineH || caret.Top < viewport.Top ||
					caret.Top+metrics.lineH > viewport.Bottom {
					t.Fatalf("bottom prompt is not visible: caret=%+v screen row=%d viewport=%+v", caret, cursorRow, viewport)
				}
				sample := int((caret.Top+metrics.lineH/2)*width + caret.Left)
				if got := pixels[sample] & 0xffffff; got != d.painter.col().Accent {
					t.Fatalf("caret pixel = %06x, want %06x", got, d.painter.col().Accent)
				}
				cellBg := pixels[sample+int(d.px(3))] & 0xffffff
				hasInk := false
				for y := caret.Top; y < caret.Bottom && !hasInk; y++ {
					for x := metrics.textX; x < caret.Left; x++ {
						if pixels[int(y*width+x)]&0xffffff != cellBg {
							hasInk = true
							break
						}
					}
				}
				if !hasInk {
					t.Fatal("the bottom command row contains no rendered glyphs")
				}

				// Compare with the blink-off frame so the outline must preserve the cell interior.
				d.app.ssh.cursorOn = false
				paint()
				bg := pixels[sample] & 0xffffff
				d.sshTermBlurViewport()
				paint()
				if d.sshCursorTimer != nil {
					t.Fatal("cursor still blinking after blur")
				}
				for y := caret.Top; y < caret.Bottom; y++ {
					for x := caret.Left; x < caret.Right; x++ {
						want := bg
						if x == caret.Left || x == caret.Right-1 || y == caret.Top || y == caret.Bottom-1 {
							want = d.painter.col().Accent
						}
						if got := pixels[y*width+x] & 0xffffff; got != want {
							t.Fatalf("blurred caret at (%d,%d) = %06x, want %06x", x-caret.Left, y-caret.Top, got, want)
						}
					}
				}
				if !d.sshTermFocusViewport(sess) {
					t.Fatal("could not refocus terminal")
				}
				paint()
				if pixels[sample]&0xffffff != d.painter.col().Accent {
					t.Fatal("cursor missing after refocus")
				}

				d.layout.workArea = v5WorkArea(width, d.px(510))
				paint()
				if sess.grid.rows >= metrics.rows || !strings.Contains(sess.grid.rowText(sess.grid.curRow), "echo hello_bottom") {
					t.Fatal("shrinking the viewport lost the active command line")
				}
			})
		}
	}
}

func TestSSHTermViewportFixPTYTracksViewport(t *testing.T) {
	server := fxtest.NewSSHServer(t, "ops", "secret")
	d, live, _ := newSSHLiveWindow(t, server)
	t.Cleanup(live.close)
	d.hwnd = 0
	d.app.module = moduleSSH
	nightResetSSH(d)
	d.painter = newNativePainter(d.dpi, d.app.theme)
	t.Cleanup(d.painter.release)
	t.Cleanup(d.releaseSSHPreferenceFont)
	d.layout.workArea = v5WorkArea(1280, 800)
	fxtest.ConfirmServer(t, live.trust, server)
	host, port := server.HostPort()
	d.app.ssh.hosts = []sshHost{{id: "pty", name: "pty", host: host, port: itoa(port), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.sshOpenHostSession("pty")
	sess := d.app.ssh.activeSession()
	if !drainUntil(t, d, func() bool { return sess.status == sshConnected }, 5*time.Second) {
		t.Fatalf("SSH did not connect: %v", sess.status)
	}
	cols, rows := server.PTYSize(true)
	if cols <= 80 || cols != sess.grid.cols || rows != sess.grid.rows {
		t.Fatalf("RequestPty %dx%d vs local grid %dx%d", cols, rows, sess.grid.cols, sess.grid.rows)
	}

	sess.sftpOpen = true
	d.syncSSHActivePTY()
	if sess.cols >= cols || sess.grid.cols != sess.cols {
		t.Fatal("opening the SFTP split did not resize the active grid")
	}
	if !drainUntil(t, d, func() bool {
		c, r := server.PTYSize(false)
		return c == sess.grid.cols && r == sess.grid.rows
	}, 2*time.Second) {
		t.Fatal("the remote PTY did not receive the resized geometry")
	}
	sess.sftpOpen = false
	d.layout.workArea = v5WorkArea(1280, 520)
	d.syncSSHActivePTY()
	if sess.rows >= rows || sess.grid.rows != sess.rows {
		t.Fatal("height adjustment did not resize the grid")
	}
	if !drainUntil(t, d, func() bool {
		c, r := server.PTYSize(false)
		return c == sess.grid.cols && r == sess.grid.rows
	}, 2*time.Second) {
		t.Fatal("the remote PTY did not receive the changed row count")
	}
}

var sshViewportTestSubclass = syscall.NewCallback(func(hwnd, msg, wParam, lParam, _, _ uintptr) uintptr {
	switch uint32(msg) {
	case wapi.WM_PAINT, wmUserEvent, 0x0133, 0x0111:
		return nativeWindowProc(hwnd, uint32(msg), wParam, lParam)
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
})

func sshViewportNativeWindow(t *testing.T) (*nativeWindow, *sshSession) {
	t.Helper()
	d, sess := sshViewportTestWindow(t)
	d.hwnd = newFilterHostWindow(t)
	d.ready = true
	previous := nativeUI
	nativeUI = d
	const subclassID = 47
	if ok, _, err := editSubclass.Call(d.hwnd, sshViewportTestSubclass, subclassID, 0); ok == 0 {
		t.Fatalf("install main-window test subclass: %v", err)
	}
	t.Cleanup(func() {
		comctl32.NewProc("RemoveWindowSubclass").Call(d.hwnd, sshViewportTestSubclass, subclassID)
		nativeUI = previous
		for _, kind := range []string{sidebarFilterAPI, sidebarFilterSSH} {
			if edit := d.sidebarFilterEdit(kind); edit != 0 {
				destroyWindowW.Call(edit)
			}
		}
		d.closeUIARoot()
		d.windowBuffer.release()
	})
	invalidate(d.hwnd)
	wapi.UpdateWindow(d.hwnd)
	if d.paintCount == 0 {
		t.Fatal("native fixture did not paint")
	}
	return d, sess
}

func TestSSHTermViewportFixAsyncOutputPaintsWithoutMouse(t *testing.T) {
	d, sess := sshViewportNativeWindow(t)
	before := d.paintCount
	posted := make(chan struct{})
	go func() {
		d.postToUI(func() { d.onLiveSSHOutput(sess.id, sess.gen, []byte("^C\r\nnext prompt")) })
		close(posted)
	}()
	<-posted
	var msg wapi.MSG
	if !wapi.PeekMessage(&msg, d.hwnd, wmUserEvent, wmUserEvent, 1) {
		t.Fatal("the background producer did not post a Win32 wakeup")
	}
	wapi.DispatchMessage(&msg)
	if d.paintCount <= before || !strings.Contains(sess.grid.rowText(sess.grid.curRow), "next prompt") {
		t.Fatal("SSH output did not immediately repaint in the posted message handler")
	}
}

func TestSSHTermViewportFixNativeFilterCue(t *testing.T) {
	d, _ := sshViewportNativeWindow(t)
	edit := d.sidebarFilterEdit(sidebarFilterSSH)
	var r wapi.RECT
	if edit == 0 || !wapi.GetClientRect(edit, &r) || blockedRect(r) {
		t.Fatal("SSH native filter EDIT is missing")
	}
	width := r.Right
	for _, dark := range []bool{false, true} {
		d.ApplyThemeAtomic(ThemeMode(dark))
		surface, pixels, ok := newIconBitmap(0, width)
		if !ok {
			t.Fatal("allocate EDIT DIB")
		}
		defer surface.release()
		paint := func() []uint32 {
			d.painter.fillRect(surface.dc, r, 0xCC8844)
			wapi.SendMessageW(edit, 0x0318, surface.dc, 0xC) // WM_PRINTCLIENT / PRF_CLIENT | PRF_ERASEBKGND
			flushIconGDI.Call()
			return append([]uint32(nil), pixels[:int(width*r.Bottom)]...)
		}
		cuePixels := func(image []uint32) int {
			var count int
			for _, pixel := range image {
				if pixel&0xffffff == d.v4Panel().Text3 {
					count++
				}
			}
			return count
		}
		empty := cuePixels(paint())
		if empty < 40 {
			t.Fatalf("dark=%t: no grey cue ink on the EDIT's client area (%d pixels)", dark, empty)
		}
		wapi.SendMessageW(edit, wapi.WM_CHAR, ' ', 1)
		if wapi.GetWindowTextLengthW(edit) != 1 || cuePixels(paint()) != 0 {
			t.Fatalf("dark=%t: typing did not remove the cue", dark)
		}
		wapi.SendMessageW(edit, wapi.WM_CHAR, vkBack, 1)
		if wapi.GetWindowTextLengthW(edit) != 0 || cuePixels(paint()) != empty {
			t.Fatalf("dark=%t: deleting the last character did not restore the cue", dark)
		}
	}
}

func TestSSHTermViewportFixClearReconnectAndTabs(t *testing.T) {
	d, sess := sshViewportTestWindow(t)
	area := v5WorkArea(1280, 800)
	surface, _, ok := newIconBitmap(0, area.Right)
	if !ok {
		t.Fatal("allocate SSH viewport DIB")
	}
	defer surface.release()
	paint := func() { d.hits.reset(); d.paintSSH(surface.dc, area) }
	paint()
	for range 52 {
		d.onLiveSSHOutput(sess.id, sess.gen, []byte("old terminal line\r\n"))
	}
	d.dispatch(act("ssh-clear", "", 0))
	if len(sess.scrollback) != 0 || sess.scrollBack != 0 || sess.grid.curRow != 0 || sess.grid.curCol != 0 {
		t.Fatal("clear did not reset the active grid and scrollback")
	}
	for r := 0; r < sess.grid.rows; r++ {
		if sess.grid.rowText(r) != "" {
			t.Fatal("clear left old output in the grid")
		}
	}

	d.onLiveSSHOutput(sess.id, sess.gen, []byte("root@host:/home# "))
	d.dispatch(act("ssh-reconnect", "", 0))
	gen := sess.gen
	d.dispatch(act("ssh-reconnect", "", 0))
	paint()
	status, state := d.sshStatusBarSummary()
	if sess.gen != gen || state != sshConnecting || !strings.Contains(status, "正在连接 root@") || strings.Contains(status, "空闲") {
		t.Fatalf("incorrect busy status: %q (%v)", status, state)
	}
	for _, hit := range d.hits.regions {
		if hit.action.kind == "ssh-reconnect" || hit.action.kind == "ssh-interrupt" {
			t.Fatalf("busy toolbar still permits %s", hit.action.kind)
		}
	}
	d.onLiveSSHOutput(sess.id, gen, []byte("Linux host\r\n"))
	if got := sess.grid.rowText(0); got != "Linux host" {
		t.Fatalf("new banner followed the previous prompt: %q", got)
	}

	sess.status = sshConnected
	previousHook := sshTestWriteHook
	var written string
	sshTestWriteHook = func(data []byte) bool { written += string(data); return true }
	t.Cleanup(func() { sshTestWriteHook = previousHook })
	d.dispatch(act("ssh-interrupt", "", 0))
	if written != "\x03" || d.app.toast != "" {
		t.Fatalf("interrupt wrote %q and displayed %q", written, d.app.toast)
	}

	for range 12 {
		d.newSSHSession("h1")
	}
	paint()
	active := d.app.ssh.active
	for _, hit := range d.hits.regions {
		if hit.action.kind != "ssh-sess-close" || hit.action.n != active {
			continue
		}
		x, y := (hit.rect.Left+hit.rect.Right)/2, (hit.rect.Top+hit.rect.Bottom)/2
		a, _ := d.hits.at(x, y)
		if a.action != hit.action {
			t.Fatal("close button lost hit priority to the session tab")
		}
		d.onMouseUp(packPoint16(wapi.POINT{X: x, Y: y}))
		if len(d.app.ssh.sessions) != 12 {
			t.Fatal("clicking the persistent close button did not close the active tab")
		}
		return
	}
	t.Fatal("the active tab close button is missing in an overflowing bar")
}

func TestSSHTermViewportFixGDINoGrowth(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, sess := sshViewportTestWindow(t)
	area := v5WorkArea(1280, 800)
	surface, _, ok := newIconBitmap(0, area.Right)
	if !ok {
		t.Fatal("allocate GDI stress DIB")
	}
	defer surface.release()
	round := func(i int) {
		d.ApplyThemeAtomic(ThemeMode(i%2 == 1))
		sess.status = sshConnected
		d.sshTermFocusViewport(sess)
		for range 44 {
			d.onLiveSSHOutput(sess.id, sess.gen, []byte("sample output\r\n"))
		}
		d.app.ssh.cursorOn = false
		d.hits.reset()
		d.paintSSH(surface.dc, area)
		d.onLiveSSHOutput(sess.id, sess.gen, []byte("next prompt"))
		d.hits.reset()
		d.paintSSH(surface.dc, area)
		d.dispatch(act("ssh-clear", "", 0))
		d.dispatch(act("ssh-reconnect", "", 0))
		d.onLiveSSHOutput(sess.id, sess.gen, []byte("Welcome\r\n"))
		d.painter.releaseIconBitmaps()
		flushIconGDI.Call()
	}
	round(0)
	runtime.GC()
	before := gdiHandleCount()
	if before <= 0 {
		t.Fatal("GetGuiResources failed")
	}
	for i := 1; i <= 10; i++ {
		round(i)
	}
	after := gdiHandleCount()
	t.Logf("GDI before=%d after=%d delta=%d", before, after, after-before)
	if after > before {
		t.Fatalf("GDI handles grew by %d", after-before)
	}
}
