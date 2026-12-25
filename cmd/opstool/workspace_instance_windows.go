package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"

	"opstool/internal/core/audit"
	"opstool/internal/core/workspace"
)

type workspaceInUseError struct{ dir string }

func (e *workspaceInUseError) Error() string {
	return "OpsTool 工作区正在使用：" + e.dir
}

// The first byte serializes the admission check. Every admitted instance keeps
// a shared lock on the second byte until shutdown, including isolated instances.
func claimWorkspaceGroup(dir string, allowMultiple bool) (*os.File, error) {
	f, err := openWorkspaceGroup(dir, os.O_CREATE)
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
	d.workspaceDir = dir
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
		if rep, rerr := workspace.RecoverPending(target); rerr == nil && rep != nil && rep.HadPendingImport {
			d.workspaceRecoveryNotice = true
		}
		err := d.initLive(target)
		if err == nil {
			d.workspaceInstance = instance
			if d.workspaceRecoveryNotice {
				d.setToast("已自动恢复上次中断的工作区导入")
			}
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

func openWorkspaceGroup(dir string, flags int) (*os.File, error) {
	return os.OpenFile(filepath.Join(dir, ".opstool-instances"), flags|os.O_RDWR, 0600)
}

// Check the actual path without acquiring an existing instance's lock or
// touching its records. Exercise live startup and locking in a fresh child.
func checkWorkspaceStartup(dir string) (err error) {
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, openErr := openWorkspaceGroup(dir, 0)
	if openErr == nil {
		if err = f.Close(); err != nil {
			return err
		}
	} else if !os.IsNotExist(openErr) {
		return openErr
	}
	probe, err := os.MkdirTemp(dir, ".startup-check-")
	if err != nil {
		return err
	}
	defer func() {
		if cleanupErr := os.RemoveAll(probe); err == nil {
			err = cleanupErr
		}
	}()
	d := &nativeWindow{}
	lease, err := d.initStartupWorkspace(probe, false)
	if err != nil {
		return err
	}
	defer lease.Close()
	defer d.live.close()
	if d.sshLive != nil {
		defer d.sshLive.close()
	}
	return nil
}
