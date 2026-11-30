//go:build windows

package ssh

// G-SFTP-M1 · 任务存储单写者锁（Windows）：持有者以"零共享"模式独占
// 打开锁文件并保持句柄；其他进程打开即冲突 → ErrState；持有者进程死
// 亡时操作系统自动释放句柄 → 锁立即可接管（崩溃安全，与 PID 无关）。
// 复用仓库既有句柄锁语义（workspace/audit 同款）。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"

	"opstool/internal/core"
)

type storeLockHandle struct {
	path string
	h    windows.Handle
}

func (l *storeLockHandle) release() {
	if l.h != 0 {
		_ = windows.CloseHandle(l.h)
		l.h = 0
	}
	_ = os.Remove(l.path)
}

func acquireTaskStoreLock(dir string) (*taskStoreLock, error) {
	path := filepath.Join(dir, taskStoreLockName)
	path16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, core.NewError(core.ErrInvalid, "sftp.taskstore", "锁路径非法", err)
	}
	handle := &storeLockHandle{path: path}
	h, err := windows.CreateFile(path16,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		0, // 不共享：持有期间他人打开即冲突
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		// 不存在 → 创建（CREATE_NEW 保证并发创建只有一个成功）。
		h2, err2 := windows.CreateFile(path16,
			windows.GENERIC_READ|windows.GENERIC_WRITE,
			0, nil, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if err2 != nil {
			return nil, core.NewError(core.ErrState, "sftp.taskstore",
				"已有活跃写者（单写者前提），请确认无其他实例后重试", err2)
		}
		handle.h = h2
	} else {
		handle.h = h
	}
	// 写入诊断信息（不参与锁语义）。
	payload, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "startedAt": time.Now().Unix()})
	var written uint32
	_ = windows.WriteFile(handle.h, payload, &written, nil)
	return &taskStoreLock{impl: handle}, nil
}
