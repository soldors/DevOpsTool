//go:build windows

package atomicfile

import (
	"errors"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fileRenameInfo 在 windows/386 与 windows/amd64 上都按自然指针对齐。
type fileRenameInfo struct {
	Flags          uint32
	RootDirectory  windows.Handle
	FileNameLength uint32
	FileName       [1]uint16
}

var moveFileEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("MoveFileExW")

// Replace 把 from 原子替换到 to：目标存在时覆盖，目标被共享 DELETE 的读者持有
// （如另进程的快照查看器）时仍可替换；读者不放行 DELETE 共享则失败，旧内容不变。
func Replace(from, to string) error {
	return replaceWith(from, to, func(handle windows.Handle, class uint32, info *byte, size uint32) error {
		return windows.SetFileInformationByHandle(handle, class, info, size)
	}, os.Rename)
}

// Publish 把已写好的临时文件发布到目标。overwrite=false 时目标已存在即失败，
// 不做“先检查再覆盖”，因此不会被并发写者抢跑。
func Publish(from, to string, overwrite bool) error {
	if overwrite {
		return Replace(from, to)
	}
	return publishNoReplace(from, to)
}

// publishNoReplace 使用不带 REPLACE_IF_EXISTS 的原子重命名；目标存在时内核返回
// ERROR_ALREADY_EXISTS/ERROR_FILE_EXISTS，目标字节保持不变。
func publishNoReplace(from, to string) error {
	err := renameWith(from, to, 0, func(handle windows.Handle, class uint32, info *byte, size uint32) error {
		return windows.SetFileInformationByHandle(handle, class, info, size)
	}, moveFileNoReplace)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_FILE_EXISTS) ||
		errors.Is(err, os.ErrExist) {
		return ErrExists
	}
	return err
}

// moveFileNoReplace 是老内核/异文件系统上的回退：MoveFileExW 不带
// MOVEFILE_REPLACE_EXISTING，目标存在即失败，同样是原子重命名。
func moveFileNoReplace(from, to string) error {
	fromPath, err := longPath(from)
	if err != nil {
		return err
	}
	toPath, err := longPath(to)
	if err != nil {
		return err
	}
	fromName, err := windows.UTF16PtrFromString(fromPath)
	if err != nil {
		return err
	}
	toName, err := windows.UTF16PtrFromString(toPath)
	if err != nil {
		return err
	}
	ok, _, callErr := moveFileEx.Call(uintptr(unsafe.Pointer(fromName)), uintptr(unsafe.Pointer(toName)), 0)
	if ok == 0 {
		return callErr
	}
	return nil
}

func replaceWith(from, to string, setInfo func(windows.Handle, uint32, *byte, uint32) error, fallback func(string, string) error) error {
	return renameWith(from, to, windows.FILE_RENAME_REPLACE_IF_EXISTS|windows.FILE_RENAME_POSIX_SEMANTICS, setInfo, fallback)
}

func renameWith(from, to string, flags uint32, setInfo func(windows.Handle, uint32, *byte, uint32) error, fallback func(string, string) error) error {
	fromPath, err := longPath(from)
	if err != nil {
		return err
	}
	toPath, err := longPath(to)
	if err != nil {
		return err
	}
	fromName, err := windows.UTF16PtrFromString(fromPath)
	if err != nil {
		return err
	}
	toName, err := windows.UTF16FromString(toPath)
	if err != nil {
		return err
	}
	handle, err := windows.CreateFile(fromName, windows.DELETE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	nameSize := (len(toName) - 1) * 2
	size := int(unsafe.Offsetof(fileRenameInfo{}.FileName)) + len(toName)*2
	buffer := make([]byte, max(size, int(unsafe.Sizeof(fileRenameInfo{}))))
	info := (*fileRenameInfo)(unsafe.Pointer(&buffer[0]))
	info.Flags = flags
	info.FileNameLength = uint32(nameSize)
	copy(unsafe.Slice(&info.FileName[0], len(toName)), toName)
	err = setInfo(handle, windows.FileRenameInfoEx, &buffer[0], uint32(len(buffer)))
	_ = windows.CloseHandle(handle)
	if err != nil {
		switch err {
		case windows.ERROR_INVALID_FUNCTION, windows.ERROR_NOT_SUPPORTED,
			windows.ERROR_INVALID_PARAMETER, windows.ERROR_INVALID_LEVEL:
			// 老内核与部分文件系统只支持传统重命名。
			return fallback(from, to)
		}
		return err
	}
	return nil
}

// longPath 为超长路径补 \\?\ 前缀。
func longPath(path string) (string, error) {
	full, err := windows.FullPath(path)
	if err != nil || len(full) < 248 || strings.HasPrefix(full, `\\?\`) || strings.HasPrefix(full, `\\.\`) {
		return full, err
	}
	if strings.HasPrefix(full, `\\`) {
		return `\\?\UNC\` + full[2:], nil
	}
	return `\\?\` + full, nil
}
