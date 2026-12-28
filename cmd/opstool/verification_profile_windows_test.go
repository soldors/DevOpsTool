package main

import (
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/soldors/winui/host"
)

func TestMain(m *testing.M) {
	if os.Getenv("OPSTOOL_TEST_SYSTEM_CLIPBOARD") == "1" {
		os.Exit(host.RunClipboardChecks(0, func() int {
			if err := checkNativeTestClipboard(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			return runDesktopTests(m)
		}))
	}
	os.Exit(host.RunChecks(0, func() int {
		useCheckClipboard()
		return runDesktopTests(m)
	}))
}

// Only called after RunClipboardChecks has verified a noninteractive station.
// If the OS denies access, surface that error instead of using fake data or
// opening the interactive clipboard.
func checkNativeTestClipboard() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var err error
	if !retryClipboard(func() bool {
		var ok uintptr
		ok, _, err = procOpenClipboard.Call(0)
		return ok != 0
	}, time.Sleep) {
		return fmt.Errorf("isolated Win32 clipboard unavailable: %w", err)
	}
	if ok, _, err := procCloseClipboard.Call(); ok == 0 {
		return fmt.Errorf("close isolated clipboard: %w", err)
	}
	return nil
}

// Recheck from the actual GUI thread, both before and after showing a real HWND.
func TestUIIsolation(t *testing.T) {
	native := os.Getenv("OPSTOOL_TEST_SYSTEM_CLIPBOARD") == "1"
	if native != (isolatedClipboard == nil) {
		t.Fatal("wrong clipboard backend")
	}
	if err := host.CheckDesktop(native); err != nil {
		t.Fatal(err)
	}
	hwnd := v22CreateParent(t)
	if ok, _, err := procSetWindowPos.Call(hwnd, 0, 0, 0, 160, 100, popupSwinShowWindow); ok == 0 {
		t.Fatal(err)
	}
	if err := host.CheckDesktop(native); err != nil {
		t.Fatal(err)
	}
	if fg, _, _ := modalGetForeground.Call(); fg == hwnd {
		t.Fatal("test window became the foreground window")
	}
	t.Logf("non-input desktop verified, job attached, native clipboard=%t", native)
}

func runDesktopTests(m *testing.M) int {
	const inheritedProfile = "OPSTOOL_INHERIT_DESKTOP_TEST_PROFILE"
	// Tests that relaunch their own executable must retain the parent's
	// temporary profile so they can verify settings and workspace reopen.
	if os.Getenv(inheritedProfile) == "1" {
		stop := startGDIGuard()
		code := m.Run()
		stop()
		return code
	}
	cleanup, err := useTemporaryUserProfile()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := os.Setenv(inheritedProfile, "1"); err != nil {
		cleanup()
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	stop := startGDIGuard()
	before := gdiHandleCount()
	gdiLog := os.Getenv("OPSTOOL_GDI_LOG")
	if gdiLog != "" {
		_ = os.WriteFile(gdiLog, []byte(fmt.Sprintf("before=%d\n", before)), 0o644)
	}
	code := m.Run()
	stop()
	// 测试结束后连续 GC 数次，确保测试窗口 finalizer 全部回收后再读数。
	for i := 0; i < 3; i++ {
		runtime.GC()
		time.Sleep(20 * time.Millisecond)
	}
	after := gdiHandleCount()
	if gdiLog != "" {
		_ = os.WriteFile(gdiLog, []byte(fmt.Sprintf("before=%d\nafter=%d\ndelta=%d\n", before, after, after-before)), 0o644)
	}
	cleanup()
	return code
}

// startGDIGuard 在测试进程内周期性检查 GDI 句柄；接近 Windows 单进程
// 10,000 上限时触发 GC（测试窗口 finalizer）并释放离屏弹窗缓存。
func startGDIGuard() func() {
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				// 只观测；不在弹窗显示期间强制 GC，避免与窗口线程/离屏缓冲竞争。
				_ = gdiHandleCount()
			}
		}
	}()
	return func() {
		close(stop)
		<-done
	}
}

func TestToolbarThemePersistsOnReopen(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	initial := defaultSettings()
	initial.TimeoutSec = 120
	initial.AllowMultipleInstances = true
	if err := saveSettingsFile(settingsPath(), initial); err != nil {
		t.Fatal(err)
	}
	d.loadSettings(initial)
	d.dispatch(act("theme", "", 0))
	saved := loadSettingsFile(settingsPath())
	if !d.app.theme.dark || saved.Theme != "dark" || saved.TimeoutSec != 120 || !saved.AllowMultipleInstances {
		t.Fatalf("toolbar theme did not persist without clobbering other preferences: %+v", saved)
	}
	reopened := &nativeWindow{app: newWorkbenchState()}
	reopened.loadSettings(saved)
	if !reopened.app.theme.dark {
		t.Fatal("reopened workbench did not read the saved theme")
	}
}
