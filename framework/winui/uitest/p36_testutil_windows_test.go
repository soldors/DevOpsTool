package uitest

// Shared helpers for P36 tests on isolated desktops (TestMain runs host.RunChecks).
// Never touch user desktop, real clipboard, real system settings or external services.

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
)

var p36TitleSeq atomic.Int64

func p36UniqueTitle(prefix string) string {
	return prefix + "-" + fmt.Sprint(p36TitleSeq.Add(1))
}

var (
	p36U32              = windows.NewLazySystemDLL("user32.dll")
	p36GetWindowRect    = p36U32.NewProc("GetWindowRect")
	p36GetWindow        = p36U32.NewProc("GetWindow")
	p36GetWindowTextW   = p36U32.NewProc("GetWindowTextW")
	p36GetClassNameW    = p36U32.NewProc("GetClassNameW")
	p36GetWinThreadPID  = p36U32.NewProc("GetWindowThreadProcessId")
	p36SetKeyboardState = p36U32.NewProc("SetKeyboardState")
)

func p36WindowTitleOf(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var buf [256]uint16
	p36GetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	ln := 0
	for ln < len(buf) && buf[ln] != 0 {
		ln++
	}
	return windows.UTF16ToString(buf[:ln])
}

var (
	p36EnumOnce sync.Once
	p36EnumProc = p36U32.NewProc("EnumWindows")
	p36EnumCB   uintptr
	p36FindCtx  struct {
		pid     uint32
		l, t, w int32
		h       int32
		found   uintptr
	}
)

func p36FindMainHWND(w *host.Window, title string) uintptr {
	_ = title
	p := w.Placement()
	p36EnumOnce.Do(func() {
		p36EnumCB = syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
			var pid uint32
			p36GetWinThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
			if pid != p36FindCtx.pid {
				return 1
			}
			var r struct{ L, T, R, B int32 }
			p36GetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
			if int32(r.L) == p36FindCtx.l && int32(r.T) == p36FindCtx.t &&
				int32(r.R-r.L) == p36FindCtx.w && int32(r.B-r.T) == p36FindCtx.h {
				p36FindCtx.found = hwnd
				return 0
			}
			return 1
		})
	})
	p36FindCtx.pid = uint32(windows.GetCurrentProcessId())
	p36FindCtx.l, p36FindCtx.t, p36FindCtx.w, p36FindCtx.h = p.Left, p.Top, p.Width, p.Height
	p36FindCtx.found = 0
	p36EnumProc.Call(p36EnumCB, 0)
	return p36FindCtx.found
}

func p36ChildWindowsByClass(hwnd uintptr, className string) []uintptr {
	if hwnd == 0 {
		return nil
	}
	out := []uintptr{}
	cur, _, _ := p36GetWindow.Call(hwnd, 5) // GW_CHILD
	for cur != 0 && len(out) < 64 {
		var buf [64]uint16
		p36GetClassNameW.Call(cur, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		ln := 0
		for ln < len(buf) && buf[ln] != 0 {
			ln++
		}
		if windows.UTF16ToString(buf[:ln]) == className {
			out = append(out, cur)
		}
		cur, _, _ = p36GetWindow.Call(cur, 2) // GW_HWNDNEXT
	}
	return out
}

func p36DrawNow(w *host.Window) {
	w.Invalidate()
	_ = w.Snapshot()
}

func p36KeyboardState(keys [256]byte) bool {
	r, _, _ := p36SetKeyboardState.Call(uintptr(unsafe.Pointer(&keys[0])))
	return r != 0
}

func p36SetShiftKeyboard(down bool) {
	var st [256]byte
	if down {
		st[0x10] = 0x80
		st[0xA0] = 0x80
	}
	p36KeyboardState(st)
}

func p36SetCtrlKeyboard(down bool) {
	var st [256]byte
	if down {
		st[0x11] = 0x80
		st[0xA2] = 0x80
	}
	p36KeyboardState(st)
}

// p36UIAClientSession is a persistent locked-OS-thread COM MTA UIA client worker.
// All commands execute sequentially on that single COM thread.
type p36UIAClientSession struct {
	cmds    chan func(auto uintptr)
	closed  chan struct{}
	readyCh chan error
}

func startP36UIAClient(t *testing.T) *p36UIAClientSession {
	t.Helper()
	s := runP36UIAClient(win32.CoCreateUIAAutomation)
	t.Cleanup(func() {
		close(s.cmds)
		select {
		case <-s.closed:
		case <-time.After(10 * time.Second):
			t.Error("P36 UIA client shutdown blocked > 10s")
		}
	})
	select {
	case err := <-s.readyCh:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("P36 UIA client initialization blocked > 10s")
	}
	return s
}

// Always close the completion channel after COM teardown, including when
// CoCreateInstance fails. A stuck native call must fail the test instead of
// hanging all remaining checks until the package timeout.
func runP36UIAClient(create func() (uintptr, int32)) *p36UIAClientSession {
	s := &p36UIAClientSession{
		cmds:    make(chan func(auto uintptr), 16),
		closed:  make(chan struct{}),
		readyCh: make(chan error, 1),
	}
	go func() {
		defer close(s.closed)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		hrCo, uninit := win32.CoInitCOMThread(false)
		if hrCo < 0 {
			s.readyCh <- fmt.Errorf("CoInitializeEx failed hr=0x%x", uint32(hrCo))
			return
		}
		if uninit {
			defer win32.CoUninitCOMThread()
		}
		auto, hrA := create()
		if hrA < 0 || auto == 0 {
			s.readyCh <- fmt.Errorf("CoCreateInstance returned no UIA client hr=0x%x", uint32(hrA))
			return
		}
		defer win32.ComReleaseIUnknown(auto)
		s.readyCh <- nil
		for fn := range s.cmds {
			if fn != nil {
				fn(auto)
			}
		}
	}()
	return s
}

func TestP36ClientInitFailureClosesWorker(t *testing.T) {
	for _, hr := range []int32{win32.HRENotImpl, 0} {
		s := runP36UIAClient(func() (uintptr, int32) { return 0, hr })
		select {
		case <-s.closed:
		case <-time.After(10 * time.Second):
			t.Fatal("UIA worker did not exit on creation failure")
		}
		select {
		case err := <-s.readyCh:
			if err == nil || !strings.Contains(err.Error(), "CoCreateInstance") {
				t.Fatalf("expected creation failure, got %v", err)
			}
		default:
			t.Fatal("UIA worker exited without reporting initialization status")
		}
	}
}

// p36ClientQuery runs work on the COM client thread and delivers result on the UI
// thread via callback without blocking the UI thread. Buffered channel (cap 1)
// guarantees the client thread never blocks even after a timeout.
func p36ClientQuery[T any](s *p36UIAClientSession, w *host.Window, work func(auto uintptr) T, timeout time.Duration, cb func(T, bool)) {
	ch := make(chan T, 1)
	s.cmds <- func(auto uintptr) {
		v := work(auto)
		ch <- v
	}
	deadline := time.Now().Add(timeout)
	var poll func()
	poll = func() {
		select {
		case v := <-ch:
			cb(v, true)
			return
		default:
		}
		if !time.Now().Before(deadline) {
			var zero T
			cb(zero, false)
			return
		}
		time.AfterFunc(10*time.Millisecond, func() {
			_ = w.Post(poll)
		})
	}
	poll()
}

// p36RunSteps runs sequential async steps on UI thread. Each step calls next(err)
// exactly once (later calls ignored). finish runs on UI thread after last step or
// first error. Never leaves polling timers running after finish is called.
func p36RunSteps(w *host.Window, steps []func(next func(error)), finish func(err error)) {
	var runAt func(int)
	runAt = func(i int) {
		if i >= len(steps) {
			finish(nil)
			return
		}
		called := false
		next := func(err error) {
			if called {
				return
			}
			called = true
			if err != nil {
				finish(err)
				return
			}
			// Schedule next step via Post to unwind stack and pump window messages.
			if !w.Post(func() { runAt(i + 1) }) {
				finish(fmt.Errorf("window closed while advancing P36 step %d", i))
			}
		}
		steps[i](next)
	}
	_ = w.Post(func() { runAt(0) })
}

func p36NameOfElem(elem uintptr) (string, error) {
	if elem == 0 {
		return "", fmt.Errorf("nil element")
	}
	s, _, hr := win32.UIAClientPropertyNameString(elem, win32.UIAPropertyName)
	if hr < 0 {
		return "", fmt.Errorf("GetCurrentPropertyValue(Name) hr=0x%x", uint32(hr))
	}
	return s, nil
}

func p36Err(format string, a ...any) error { return fmt.Errorf(format, a...) }

// p36ClientStep wraps p36ClientQuery into a p36RunSteps step with result check on UI thread.
func p36ClientStep[T any](s *p36UIAClientSession, w *host.Window, timeout time.Duration,
	work func(auto uintptr) T, check func(res T, ok bool) error, next func(error)) {
	p36ClientQuery(s, w, work, timeout, func(res T, ok bool) {
		if !ok {
			next(p36Err("P36 client query timed out after %s", timeout))
			return
		}
		next(check(res, true))
	})
}

// Walker child enumeration via real IUIAutomationTreeWalker on client thread.
// Every intermediate element reference is released before returning (never touches globals).
func p36WalkerChildrenNames(walker, parent uintptr) ([]string, error) {
	first, hr := win32.UIAClientWalkerFirstChild(walker, parent)
	if hr < 0 {
		return nil, p36Err("FirstChild hr=0x%x", uint32(hr))
	}
	if first == 0 {
		return []string{}, nil
	}
	out := []string{}
	cur := first
	for i := 0; i < 512; i++ {
		nm, err := p36NameOfElem(cur)
		if err != nil {
			win32.UIAClientRelease(cur)
			return nil, err
		}
		out = append(out, nm)
		next, hrN := win32.UIAClientWalkerNextSibling(walker, cur)
		if hrN < 0 {
			win32.UIAClientRelease(cur)
			return nil, p36Err("NextSibling hr=0x%x", uint32(hrN))
		}
		win32.UIAClientRelease(cur) // release current child before advancing
		if next == 0 {
			return out, nil
		}
		cur = next
	}
	win32.UIAClientRelease(cur)
	return nil, p36Err("walker child loop exceeded 512")
}

// p36WalkerChildByName finds a direct child by Name via real IUIAutomationTreeWalker on
// client thread, releasing all non-matching sibling references. Returns owned ref or nil.
func p36WalkerChildByName(walker, parent uintptr, target string) (uintptr, error) {
	cur, hr := win32.UIAClientWalkerFirstChild(walker, parent)
	if hr < 0 {
		return 0, p36Err("child FirstChild hr=0x%x", uint32(hr))
	}
	for i := 0; cur != 0 && i < 512; i++ {
		nm, err := p36NameOfElem(cur)
		if err != nil {
			win32.UIAClientRelease(cur)
			return 0, err
		}
		if nm == target {
			return cur, nil // caller owns and releases cur
		}
		next, hrN := win32.UIAClientWalkerNextSibling(walker, cur)
		win32.UIAClientRelease(cur)
		if hrN < 0 {
			return 0, p36Err("child NextSibling hr=0x%x", uint32(hrN))
		}
		cur = next
	}
	return 0, p36Err("child named %q not found", target)
}

// Recursive walker enumeration of names and control types (bounded node budget).
// Releases every visited element reference it acquired (root is caller-owned, not released).
func p36WalkerCollectAll(walker, root uintptr, maxNodes int) (names []string, types []int32, err error) {
	if maxNodes <= 0 {
		maxNodes = 1024
	}
	// Enumerate children of node into owned slice (sibling chain released after expanding into stack).
	childrenOf := func(parent uintptr) ([]uintptr, error) {
		first, hr := win32.UIAClientWalkerFirstChild(walker, parent)
		if hr < 0 {
			return nil, p36Err("child FirstChild hr=0x%x", uint32(hr))
		}
		if first == 0 {
			return nil, nil
		}
		kids := []uintptr{first}
		cur := first
		for i := 0; i < 1024; i++ {
			next, hrN := win32.UIAClientWalkerNextSibling(walker, cur)
			if hrN < 0 || next == 0 {
				break
			}
			kids = append(kids, next)
			cur = next
		}
		return kids, nil // each element in kids holds one owned reference
	}

	// DFS using stack of owned elements; release each element after reading and expanding.
	stack := make([]uintptr, 0)
	kids, err := childrenOf(root)
	if err != nil {
		return nil, nil, err
	}
	stack = append(stack, kids...)
	count := 0
	for len(stack) > 0 {
		idx := len(stack) - 1
		e := stack[idx]
		stack = stack[:idx]
		count++
		if count > maxNodes {
			win32.UIAClientRelease(e)
			for _, rest := range stack {
				win32.UIAClientRelease(rest)
			}
			return nil, nil, p36Err("walker enumeration exceeded budget %d", maxNodes)
		}
		nm, nmErr := p36NameOfElem(e)
		vt, ctVal, ctErr := win32.UIAClientProperty(e, win32.UIAPropertyControlType)
		_ = vt
		if nmErr != nil || ctErr < 0 {
			win32.UIAClientRelease(e)
			for _, rest := range stack {
				win32.UIAClientRelease(rest)
			}
			if nmErr != nil {
				return nil, nil, nmErr
			}
			return nil, nil, p36Err("ControlType prop hr=0x%x", uint32(ctErr))
		}
		names = append(names, nm)
		types = append(types, int32(uint32(ctVal)))
		sub, subErr := childrenOf(e)
		win32.UIAClientRelease(e) // release current node after collecting its children
		if subErr != nil {
			for _, rest := range stack {
				win32.UIAClientRelease(rest)
			}
			return nil, nil, subErr
		}
		stack = append(stack, sub...)
	}
	return names, types, nil
}
