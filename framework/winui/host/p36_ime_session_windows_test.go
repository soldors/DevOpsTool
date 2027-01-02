package host

import (
	"fmt"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
)

const (
	p36IMEEditMain WidgetID = 9301
	p36IMEEditRO   WidgetID = 9302
	p36IMEBtn      WidgetID = 9303

	p36IMECmdSubmit CommandID = 9401
	p36IMECmdCancel CommandID = 9402
	p36IMECmdBtn    CommandID = 9403
	p36IMECmdShort  CommandID = 9404
)

type p36IMEView struct {
	eMain    Edit
	eRO      Edit
	showMain bool

	submits    int
	submitVals []string
	cancels    int
	btnCalls   int
	shortCalls int
}

func newP36IMEView() *p36IMEView {
	return &p36IMEView{
		eMain:    Edit{Value: "", Placeholder: "输入中文", Submit: p36IMECmdSubmit, Cancel: p36IMECmdCancel},
		eRO:      Edit{Value: "只读基准文本", ReadOnly: true, Submit: p36IMECmdSubmit},
		showMain: true,
	}
}

func (v *p36IMEView) Draw(f *Frame) {
	b := f.Bounds
	f.Fill(b, f.Theme.PageCanvas)
	rMain := gfx.Rect{Left: f.Px(20), Top: f.Px(60), Right: f.Px(280), Bottom: f.Px(92)}
	rRO := gfx.Rect{Left: f.Px(20), Top: f.Px(110), Right: f.Px(280), Bottom: f.Px(142)}
	if v.showMain {
		_, _ = f.Edit(p36IMEEditMain, &v.eMain, rMain, b)
	}
	_, _ = f.Edit(p36IMEEditRO, &v.eRO, rRO, b)
	rBtn := gfx.Rect{Left: f.Px(20), Top: f.Px(160), Right: f.Px(140), Bottom: f.Px(196)}
	f.Hit(p36IMEBtn, p36IMECmdBtn, rBtn)
}

func (v *p36IMEView) Activate(_ *Window, _ WidgetID, c CommandID) {
	switch c {
	case p36IMECmdSubmit:
		v.submits++
		v.submitVals = append(v.submitVals, v.eMain.Value)
	case p36IMECmdCancel:
		v.cancels++
	case p36IMECmdBtn:
		v.btnCalls++
	case p36IMECmdShort:
		v.shortCalls++
	}
}

func p36CommitComposition(h uintptr, preedit, result string) {
	win32.Send(h, 0x10d, 0, 0) // WM_IME_STARTCOMPOSITION
	win32.SetText(h, preedit)
	win32.Send(h, 0x10f, 0, 0x800) // WM_IME_COMPOSITION GCS_RESULTSTR
	win32.SetText(h, result)
	win32.Send(h, 0x10e, 0, 0) // WM_IME_ENDCOMPOSITION
}

func TestP36IMESessionRecovery(t *testing.T) {
	v := newP36IMEView()
	peerV := &testView{cmd: 1}
	var candSamples []string
	var keys [256]byte
	defer p36SetThreadKeys(&keys)

	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "P36 IME 会话恢复主窗", Width: 480, Height: 320, Theme: gfx.DefaultTheme(false)}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		wPeer, err := a.Open(Options{Title: "P36 IME 邻窗", Width: 300, Height: 200}, peerV)
		if err != nil {
			return err
		}
		defer wPeer.Close()
		w.changeDPI(96)
		p20DrawNow(w)
		p20DrawNow(wPeer)

		win32.Activate(w.hwnd)
		win32.SetFocus(w.hwnd)
		p20DrawNow(w)

		// ReadOnly native HWND must carry ES_READONLY (0x800).
		hRO := w.children[p36IMEEditRO].hwnd
		if hRO == 0 {
			return errP36Test("RO edit HWND missing")
		}
		gwlProc := windows.NewLazySystemDLL("user32.dll").NewProc("GetWindowLongW")
		roStyle, _, _ := gwlProc.Call(hRO, ^uintptr(15)) // GWL_STYLE = -16 -> uint32(0xfffffff0)
		roStyle = uintptr(uint32(roStyle))
		if roStyle&0x800 == 0 {
			return errP36Test("ReadOnly EDIT missing ES_READONLY style: style=%x", roStyle)
		}

		h := w.children[p36IMEEditMain].hwnd
		win32.SetFocus(h)
		w.input.focus = target{id: p36IMEEditMain}
		if win32.Focus() != h {
			return errP36Test("initial focus on main edit failed: focus=%x want %x", win32.Focus(), h)
		}
		if w.IMECandidateBounds(120, 40).Available {
			return errP36Test("candidate anchor available outside composition")
		}

		// 1. Preedit does not touch model; composition Enter does not submit; Esc cancels without firing Cancel command.
		win32.Send(h, 0x10d, 0, 0)
		win32.SetText(h, "zhong")
		if !w.children[p36IMEEditMain].composing {
			return errP36Test("WM_IME_STARTCOMPOSITION did not enter composing state")
		}
		if v.eMain.Value != "" {
			return errP36Test("preedit polluted model value: %q", v.eMain.Value)
		}
		win32.Send(h, wmKeyDown, 13, 0) // composition Enter forwarded to default IME/edit handling
		if v.submits != 0 {
			return errP36Test("composition Enter fired Submit command (%d times)", v.submits)
		}
		win32.Send(h, wmKeyDown, 27, 0) // composition Esc cancels IME
		if w.children[p36IMEEditMain].composing || v.eMain.Value != "" || v.cancels != 0 || win32.ControlText(h) != "" {
			return errP36Test("composition Esc mismatch: composing=%v model=%q cancels=%d native=%q",
				w.children[p36IMEEditMain].composing, v.eMain.Value, v.cancels, win32.ControlText(h))
		}
		if w.IMECandidateBounds(120, 40).Available {
			return errP36Test("candidate anchor still available after composition Esc")
		}

		// 2. Commit GCS_RESULTSTR once + Enter submits once (no double replay of WM_CHAR).
		p36CommitComposition(h, "zhongwen", "中文")
		if v.eMain.Value != "中文" || win32.ControlText(h) != "中文" || w.children[p36IMEEditMain].composing {
			return errP36Test("result commit mismatch: model=%q native=%q", v.eMain.Value, win32.ControlText(h))
		}
		p20EnterOn(h) // WM_KEYDOWN Enter + WM_CHAR Enter pair
		if v.submits != 1 || v.submitVals[0] != "中文" || v.eMain.Value != "中文" {
			return errP36Test("single Enter after commit not exact-once: submits=%d vals=%v val=%q", v.submits, v.submitVals, v.eMain.Value)
		}
		// Standalone WM_CHAR 13 again would be an explicit second Enter from user, not sent here.

		// 3. Candidate bounds across 96/144/192/96 DPI stay inside monitor WorkArea and aligned to caret.
		win32.Send(h, 0x10d, 0, 0)
		win32.SetText(h, "候选锚点")
		for _, dpi := range []int32{96, 144, 192, 96} {
			w.changeDPI(dpi)
			p20DrawNow(w)
			h = w.children[p36IMEEditMain].hwnd
			if win32.Focus() != h {
				win32.SetFocus(h)
			}
			if !w.children[p36IMEEditMain].composing {
				// Re-establish if native composition flag was reset by HWND state transition.
				win32.Send(h, 0x10d, 0, 0)
			}
			got := w.IMECandidateBounds(140, 44)
			_, work := win32.WorkArea(h)
			if !got.Available || got.Width <= 0 || got.Height <= 0 ||
				got.X < int64(work.Left) || got.Y < int64(work.Top) ||
				got.X+got.Width > int64(work.Right) || got.Y+got.Height > int64(work.Bottom) {
				return errP36Test("candidate anchor out of work area at dpi=%d: %+v work=%+v", dpi, got, work)
			}
			candSamples = append(candSamples, fmt.Sprintf("dpi%d=(%d,%d %dx%d)", dpi, got.X, got.Y, got.Width, got.Height))
			if v.eMain.Value != "中文" {
				return errP36Test("DPI change committed composition preedit: %q", v.eMain.Value)
			}
		}
		// Cancel composition cleanly.
		win32.Send(h, wmKeyDown, 27, 0)
		if v.eMain.Value != "中文" || w.children[p36IMEEditMain].composing {
			return errP36Test("post-DPI composition Esc mismatch: %q", v.eMain.Value)
		}

		// 4. Focus transfer while composing: ends composition on source, commits to source model once, never writes ReadOnly target.
		win32.Send(h, 0x10d, 0, 0)
		win32.SetText(h, "焦点转移字")
		roBefore := v.eRO.Value
		roNativeBefore := win32.ControlText(hRO)
		win32.SetFocus(hRO)
		w.input.focus = target{id: p36IMEEditRO}
		if w.children[p36IMEEditMain].composing {
			return errP36Test("focus transfer did not end source composition")
		}
		if v.eMain.Value != "焦点转移字" || v.submits != 1 {
			return errP36Test("focus transfer commit mismatch: val=%q submits=%d", v.eMain.Value, v.submits)
		}
		win32.Send(hRO, 0x102, 'x', 0) // WM_CHAR on ES_READONLY must not insert text
		win32.Send(hRO, wmKeyDown, 27, 0)
		if v.eRO.Value != roBefore || win32.ControlText(hRO) != roNativeBefore {
			return errP36Test("ReadOnly edit content modified by input: model=%q native=%q", v.eRO.Value, win32.ControlText(hRO))
		}
		_ = hRO

		// 5. Session lock via WM_WTSSESSION_CHANGE(7): freeze preedit, keep committed model, swallow keys & shortcuts, block MoveFocus.
		if err := w.RegisterShortcut(ShortcutBinding{Scope: ShortcutScopeWindow, Combo: ShortcutCombo{Key: 'J', Ctrl: true}, Target: p36IMEBtn, Command: p36IMECmdShort}); err != nil {
			return err
		}
		win32.Activate(w.hwnd)
		win32.SetFocus(h)
		w.input.focus = target{id: p36IMEEditMain}
		p20DrawNow(w)
		h = w.children[p36IMEEditMain].hwnd
		win32.SetFocus(h)
		// An unclaimed shortcut in a focused EDIT must reach its window,
		// but never during composition or after session suspension.
		p36SetThreadKeys(&keys, 0x11)
		win32.Send(h, wmKeyDown, 'J', 0)
		win32.Send(h, wmKeyDown, 'J', 1<<30)
		p36SetThreadKeys(&keys)
		if v.shortCalls != 1 {
			return errP36Test("focused edit shortcut count=%d", v.shortCalls)
		}
		v.shortCalls = 0
		committedBeforeLock := v.eMain.Value
		win32.Send(h, 0x10d, 0, 0)
		win32.SetText(h, "锁屏预编辑草稿")
		p36SetThreadKeys(&keys, 0x11)
		win32.Send(h, wmKeyDown, 'J', 0)
		p36SetThreadKeys(&keys)
		if v.shortCalls != 0 {
			return errP36Test("shortcut fired during composition")
		}
		if v.eMain.Value != committedBeforeLock {
			return errP36Test("lock pre-setup preedit already in model")
		}
		win32.Send(w.hwnd, 0x2b1, 7, 0) // WM_WTSSESSION_CHANGE WTS_SESSION_LOCK
		if !w.SessionSuspended() || !w.HandleSessionEvent(SessionEventLock) {
			return errP36Test("session lock event not recognized/suspended")
		}
		if w.children[p36IMEEditMain].composing {
			return errP36Test("lock did not freeze composition flag")
		}
		if v.eMain.Value != committedBeforeLock || win32.ControlText(h) != committedBeforeLock {
			return errP36Test("lock preedit rollback mismatch: model=%q native=%q want %q", v.eMain.Value, win32.ControlText(h), committedBeforeLock)
		}
		win32.Send(w.hwnd, wmKeyDown, 13, 0)
		win32.Send(w.hwnd, wmKeyDown, 13, 0)
		p36SetThreadKeys(&keys, 0x11)
		win32.Send(w.hwnd, wmKeyDown, 'J', 0)
		p36SetThreadKeys(&keys)
		if v.submits != 1 || v.shortCalls != 0 {
			return errP36Test("locked session dispatched command: submits=%d shortCalls=%d", v.submits, v.shortCalls)
		}
		if w.MoveFocus(FocusNext) {
			return errP36Test("MoveFocus succeeded while session suspended")
		}

		win32.Send(h, wmKeyDown, 13, 0)
		win32.Send(h, 0x102, 'Z', 0)
		if v.submits != 1 || v.eMain.Value != committedBeforeLock {
			return errP36Test("suspended EDIT accepted input")
		}
		win32.Send(w.hwnd, 0x2b1, 4, 0)
		win32.Send(w.hwnd, 0x2b1, 3, 0)
		if !w.SessionSuspended() {
			return errP36Test("reconnect released a locked session")
		}
		// Unlock via WM_WTSSESSION_CHANGE(8): clears suspension and restores focus when window already active.
		wasActive := win32.Active() == w.hwnd
		win32.Send(w.hwnd, 0x2b1, 8, 0)
		if w.SessionSuspended() {
			return errP36Test("unlock did not clear suspension")
		}
		if wasActive && win32.Focus() != h {
			return errP36Test("unlock on active window did not restore focus to edit: focus=%x want %x", win32.Focus(), h)
		}
		// IME works again after unlock (no swallowed post-unlock input, no duplicate commit).
		win32.SetFocus(h)
		p36CommitComposition(h, "jiesuo", "解锁恢复成功")
		if v.eMain.Value != "解锁恢复成功" {
			return errP36Test("post-unlock IME commit failed: %q", v.eMain.Value)
		}

		// 6. RDP disconnect (4) freezes preedit; remote reconnect (3) clears suspension but never steals focus when another window is active.
		win32.Send(h, 0x10d, 0, 0)
		win32.SetText(h, "rdp断连草稿")
		win32.Send(w.hwnd, 0x2b1, 4, 0) // WTS_REMOTE_DISCONNECT
		if !w.SessionSuspended() || v.eMain.Value != "解锁恢复成功" {
			return errP36Test("RDP disconnect handling wrong: suspended=%v val=%q", w.SessionSuspended(), v.eMain.Value)
		}
		// Activate peer window so w is NOT active.
		win32.Activate(wPeer.hwnd)
		win32.SetFocus(wPeer.hwnd)
		win32.Send(w.hwnd, 0x2b1, 3, 0) // WTS_REMOTE_CONNECT
		if w.SessionSuspended() {
			return errP36Test("RDP connect did not clear suspension")
		}
		if win32.Focus() == h || win32.Focus() != wPeer.hwnd {
			t.Logf("P36 reconnect focus observation: focus=%x wPeer.hwnd=%x w.hwnd=%x (no-steal=%v)", win32.Focus(), wPeer.hwnd, w.hwnd, win32.Focus() != h)
			if win32.Focus() == h {
				return errP36Test("reconnect stole focus into inactive window")
			}
		}

		// 7. Unmount/remount Edit: model value retained, candidate unavailable until new composition, final commit + Enter once.
		win32.Activate(w.hwnd)
		win32.SetFocus(w.hwnd)
		v.showMain = false
		p20DrawNow(w)
		if cs := w.children[p36IMEEditMain]; cs != nil && cs.visible && !cs.parked && cs.mounted {
			return errP36Test("Edit stayed visibly mounted after removal from Draw")
		}
		if v.eMain.Value != "解锁恢复成功" {
			return errP36Test("unmount lost model value: %q", v.eMain.Value)
		}
		v.showMain = true
		p20DrawNow(w)
		hNew := w.children[p36IMEEditMain].hwnd
		if hNew == 0 || win32.ControlText(hNew) != "解锁恢复成功" || w.children[p36IMEEditMain].composing {
			return errP36Test("remount did not restore committed value cleanly: native=%q", win32.ControlText(hNew))
		}
		win32.SetFocus(hNew)
		w.input.focus = target{id: p36IMEEditMain}
		if w.IMECandidateBounds(100, 40).Available {
			return errP36Test("remount candidate available outside composition")
		}
		p36CommitComposition(hNew, "zuihouyici", "最终一次")
		if v.eMain.Value != "最终一次" {
			return errP36Test("final pre-commit model wrong: %q", v.eMain.Value)
		}
		beforeSub := v.submits
		p20EnterOn(hNew)
		if v.submits != beforeSub+1 || v.eMain.Value != "最终一次" || v.submitVals[len(v.submitVals)-1] != "最终一次" {
			return errP36Test("final Enter did not submit exactly once: before=%d after=%d vals=%v", beforeSub, v.submits, v.submitVals)
		}

		t.Logf("P36IMESessionRecovery verified (synthetic WM_IME_* messages on real isolated-desktop native EDIT HWNDs): submits=%d vals=%v cancels=%d, candidate bounds %v", v.submits, v.submitVals, v.cancels, candSamples)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
