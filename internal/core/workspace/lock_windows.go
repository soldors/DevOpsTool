//go:build windows

package workspace

// G88 · 单写者锁（Windows）：持有者以"零共享"模式独占打开锁文件并
// 保持句柄；其他进程打开即共享冲突 → "工作区忙"；持有者进程死亡
// 时句柄由操作系统自动关闭 → 锁自动可接管（崩溃安全，与 PID 无关）。

import (
	"encoding/json"
	"os"
	"path/filepath"

	"opstool/internal/core"
	"golang.org/x/sys/windows"
)

// writeFileHandle 通过句柄写入诊断信息（失败不影响锁语义）。
func writeFileHandle(h windows.Handle, data []byte) error {
	var written uint32
	return windows.WriteFile(h, data, &written, nil)
}

type lockHandle struct {
	path string
	h    windows.Handle
}

func (l *lockHandle) release() {
	if l.h != 0 {
		_ = windows.CloseHandle(l.h)
		l.h = 0
	}
	_ = os.Remove(l.path)
}

// acquireImportLock 获取单写者锁：独占打开（存在）或创建（不存在）。
// 共享冲突 → 工作区忙；进程死亡 → 操作系统释放句柄 → 可接管。
func acquireImportLock(targetDir string) (*lockHandle, error) {
	path := filepath.Join(targetDir, lockName)
	path16, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, core.NewError(core.ErrInvalid, "workspace.lock", "锁路径非法", err)
	}
	handle := &lockHandle{path: path}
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
			return nil, core.NewError(core.ErrState, "workspace.apply",
				"已有导入或写者进行中（单写者前提），请稍后重试或确认离线维护", err2)
		}
		handle.h = h2
	} else {
		handle.h = h
	}
	// 写入诊断信息（不参与活性判断）。
	payload, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "startedAt": nowUTC()})
	_ = writeFileHandle(handle.h, payload)
	return handle, nil
}
