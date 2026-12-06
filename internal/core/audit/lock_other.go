//go:build !windows

package audit

// G92/G95 · 单写者锁（非 Windows）：flock 独占，进程死亡自动释放。

import (
	"encoding/json"
	"errors"
	"os"
	"syscall"
	"time"
)

type writerLock struct {
	path string
	f    *os.File
}

func (l *writerLock) release() {
	if l.f != nil {
		_ = syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
		_ = l.f.Close()
		l.f = nil
	}
	_ = os.Remove(l.path)
}

// newWriterLock 创建/获取 flock 独占写者锁。
func newWriterLock(path string) (*writerLock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.Join(ErrWriterBusy, err)
		}
		return nil, err
	}
	lock := &writerLock{path: path, f: f}
	data, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "startedAt": time.Now().UTC()})
	_, _ = f.WriteAt(data, 0)
	return lock, nil
}
