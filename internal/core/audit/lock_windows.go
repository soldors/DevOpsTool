//go:build windows

package audit

// G92/G95 · 单写者锁（Windows 句柄独占）：持有者进程保持锁文件句柄
// 打开（零共享），其他进程打开即共享冲突；持有者死亡后操作系统自动
// 关闭句柄 → 锁立即可接管（崩溃安全，与 PID 复用无关）。

import (
	"encoding/json"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

type writerLock struct {
	path string
	h    windows.Handle
}

func (l *writerLock) release() {
	if l.h != 0 {
		_ = windows.CloseHandle(l.h)
		l.h = 0
	}
	_ = os.Remove(l.path)
}

// newWriterLock 创建/获取句柄独占写者锁。
func newWriterLock(path string) (*writerLock, error) {
	p16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p16,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err == nil {
		lock := &writerLock{path: path, h: h}
		writeLockPayload(h, map[string]any{"pid": os.Getpid(), "startedAt": time.Now().UTC()})
		return lock, nil
	}
	h2, err2 := windows.CreateFile(p16,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		0, nil, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err2 != nil {
		return nil, err2 // 共享冲突（活跃写者）或创建竞争失败
	}
	lock := &writerLock{path: path, h: h2}
	writeLockPayload(h2, map[string]any{"pid": os.Getpid(), "startedAt": time.Now().UTC()})
	return lock, nil
}

// writeLockPayload 向锁句柄写入诊断信息（失败不影响锁语义）。
func writeLockPayload(h windows.Handle, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	var written uint32
	_ = windows.WriteFile(h, data, &written, nil)
}
