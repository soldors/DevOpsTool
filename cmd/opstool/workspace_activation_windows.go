package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

type workspaceActivationState struct {
	mu    sync.Mutex
	event windows.Handle
	stop  chan struct{}
	done  chan struct{}
}

func normalizedWorkspaceDir(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return strings.ToLower(filepath.Clean(dir))
}

// workspaceActivationEventName 把工作区目录稳定映射为当前会话命名空间内的
// 命名事件；主实例监听它，二次启动只需 SetEvent 唤醒已有窗口。
func workspaceActivationEventName(dir string) string {
	sum := sha256.Sum256([]byte(normalizedWorkspaceDir(dir)))
	return fmt.Sprintf(`Local\OpsTool.Activate.%x`, sum[:8])
}

func startWorkspaceActivationEvent(dir string) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(workspaceActivationEventName(dir))
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateEvent(nil, 0, 0, name)
	if err != nil {
		return 0, err
	}
	if h == 0 || h == windows.InvalidHandle {
		return 0, errors.New("CreateEvent returned invalid handle")
	}
	return h, nil
}

// startWorkspaceActivationListener 在主实例创建窗口后开始监听唤醒事件。
// 监听 goroutine 只持有 Engine 自己的状态，通过 postToUI 回到 UI 线程。
func (d *nativeWindow) startWorkspaceActivationListener(dir string) error {
	if d == nil {
		return errors.New("invalid window for activation listener")
	}
	d.stopWorkspaceActivationListener()
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	h, err := startWorkspaceActivationEvent(abs)
	if err != nil {
		return err
	}
	stop, done := make(chan struct{}), make(chan struct{})
	d.activation.mu.Lock()
	d.activation.event, d.activation.stop, d.activation.done = h, stop, done
	d.workspaceDir = abs
	d.activation.mu.Unlock()
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			ev, err := windows.WaitForSingleObject(h, 100)
			if err != nil {
				return
			}
			if ev == 0 { // WAIT_OBJECT_0; auto-reset event resets immediately
				d.postToUI(func() { d.activateFromExternalLaunch() })
			}
		}
	}()
	return nil
}

func (d *nativeWindow) stopWorkspaceActivationListener() {
	if d == nil {
		return
	}
	d.activation.mu.Lock()
	stop, done, h := d.activation.stop, d.activation.done, d.activation.event
	d.activation.event, d.activation.stop, d.activation.done = 0, nil, nil
	d.activation.mu.Unlock()
	if stop != nil {
		close(stop)
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
		}
	}
	if h != 0 && h != windows.InvalidHandle {
		_ = windows.CloseHandle(h)
	}
}

// wakeExistingWorkspaceInstance 尝试唤醒已有主实例。旧版本没有命名事件，
// OpenEvent 会失败，调用方随后仍显示原有的“工作区已在使用”提示。
func wakeExistingWorkspaceInstance(dir string) bool {
	name, err := windows.UTF16PtrFromString(workspaceActivationEventName(dir))
	if err != nil {
		return false
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for {
		h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
		if err == nil {
			setErr := windows.SetEvent(h)
			_ = windows.CloseHandle(h)
			return setErr == nil
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(25 * time.Millisecond)
	}
}
