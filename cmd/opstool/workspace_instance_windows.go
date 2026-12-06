package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"

	"opstool/internal/core/audit"
)

type workspaceInUseError struct{ dir string }

func (e *workspaceInUseError) Error() string {
	return "OpsTool 工作区正在使用：" + e.dir
}

// The first byte serializes the admission check. Every admitted instance keeps
// a shared lock on the second byte until shutdown, including isolated instances.
func claimWorkspaceGroup(dir string, allowMultiple bool) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, ".opstool-instances"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	h := windows.Handle(f.Fd())
	var admission windows.Overlapped
	if err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &admission); err != nil {
		f.Close()
		return nil, err
	}
	active := windows.Overlapped{Offset: 1}
	err = lockWorkspacePresence(h, &active, allowMultiple)
	unlockErr := windows.UnlockFileEx(h, 0, 1, 0, &admission)
	if err == nil {
		err = unlockErr
	}
	if err != nil {
		f.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, &workspaceInUseError{dir: dir}
		}
		return nil, err
	}
	return f, nil
}

func lockWorkspacePresence(h windows.Handle, active *windows.Overlapped, allowMultiple bool) error {
	if !allowMultiple {
		if err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, active); err != nil {
			return err
		}
		if err := windows.UnlockFileEx(h, 0, 1, 0, active); err != nil {
			return err
		}
	}
	return windows.LockFileEx(h, 0, 0, 1, 0, active)
}

func (d *nativeWindow) initStartupWorkspace(dir string, allowMultiple bool) (lease *os.File, err error) {
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("无法创建工作区目录：%w", err)
	}
	group, err := claimWorkspaceGroup(dir, allowMultiple)
	if err != nil {
		return nil, err
	}
	defer func() {
		if lease == nil {
			group.Close()
		}
	}()
	for instance := 1; ; instance++ {
		target := dir
		if instance > 1 {
			target = filepath.Join(dir, "instances", fmt.Sprintf("instance-%d", instance))
			if err := os.MkdirAll(target, 0o700); err != nil {
				return nil, fmt.Errorf("无法创建工作区目录：%w", err)
			}
		}
		err := d.initLive(target)
		if err == nil {
			d.workspaceInstance = instance
			return group, nil
		}
		if !errors.Is(err, audit.ErrWriterBusy) {
			return nil, err
		}
		if !allowMultiple {
			return nil, &workspaceInUseError{dir: dir}
		}
	}
}

func (d *nativeWindow) workspaceConfigPath(name string) string {
	if d.workspaceInstance > 1 {
		return filepath.Join(d.liveDataDir, name)
	}
	return sqlStorePath(name)
}

func (d *nativeWindow) workbenchWindowTitle() string {
	if d.workspaceInstance > 1 {
		return fmt.Sprintf("%s · 独立工作区 %d", windowTitle, d.workspaceInstance)
	}
	return windowTitle
}
