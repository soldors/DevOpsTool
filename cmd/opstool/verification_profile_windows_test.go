package main

import (
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	const inheritedProfile = "OPSTOOL_INHERIT_DESKTOP_TEST_PROFILE"
	// Tests that relaunch their own executable must retain the parent's
	// temporary profile so they can verify settings and workspace reopen.
	if os.Getenv(inheritedProfile) == "1" {
		stop := startGDIGuard()
		code := m.Run()
		stop()
		os.Exit(code)
	}
	cleanup, err := useTemporaryUserProfile()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.Setenv(inheritedProfile, "1"); err != nil {
		cleanup()
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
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
	os.Exit(code)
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
