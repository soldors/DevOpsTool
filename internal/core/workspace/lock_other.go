//go:build !windows

package workspace

// G88 · 单写者锁（非 Windows）：flock 独占，进程死亡自动释放。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"

	"opstool/internal/core"
)

type lockHandle struct {
	path string
	f    *os.File
}

func (l *lockHandle) release() {
	if l.f != nil {
		_ = syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
		_ = l.f.Close()
		l.f = nil
	}
	_ = os.Remove(l.path)
}

// acquireImportLock 获取单写者锁：flock 独占（非阻塞）。
func acquireImportLock(targetDir string) (*lockHandle, error) {
	path := filepath.Join(targetDir, lockName)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, core.NewError(core.ErrStorage, "workspace.apply", "无法创建锁文件", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, core.NewError(core.ErrState, "workspace.apply",
			"已有导入或写者进行中（单写者前提），请稍后重试或确认离线维护", err)
	}
	handle := &lockHandle{path: path, f: f}
	payload, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "startedAt": nowUTC()})
	_, _ = f.WriteAt(payload, 0)
	return handle, nil
}
