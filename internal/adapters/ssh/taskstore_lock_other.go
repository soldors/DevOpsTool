//go:build !windows

package ssh

// G-SFTP-M1 · 任务存储单写者锁（非 Windows）：flock 独占（非阻塞），
// 持有者进程退出后由操作系统释放 → 可接管。复用仓库既有语义。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"opstool/internal/core"
)

type storeLockHandle struct {
	path string
	f    *os.File
}

func (l *storeLockHandle) release() {
	if l.f != nil {
		_ = syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
		_ = l.f.Close()
		l.f = nil
	}
	_ = os.Remove(l.path)
}

func acquireTaskStoreLock(dir string) (*taskStoreLock, error) {
	path := filepath.Join(dir, taskStoreLockName)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, core.NewError(core.ErrStorage, "sftp.taskstore", "无法创建锁文件", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, core.NewError(core.ErrState, "sftp.taskstore",
			"已有活跃写者（单写者前提），请确认无其他实例后重试", err)
	}
	payload, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "startedAt": time.Now().Unix()})
	_, _ = f.WriteAt(payload, 0)
	return &taskStoreLock{impl: &storeLockHandle{path: path, f: f}}, nil
}
