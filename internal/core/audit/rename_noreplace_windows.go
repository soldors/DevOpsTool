//go:build windows

package audit

// G100 · 原子拒绝覆盖（Windows）：MoveFileEx 不带 REPLACE_EXISTING
// 标志 = 目标已存在时失败。
import "golang.org/x/sys/windows"

func renameNoReplace(from, to string) error {
	from16, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	to16, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from16, to16, 0)
}
