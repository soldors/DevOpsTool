//go:build windows

package atomicfile

import (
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

// Replace 把 from 原子替换到 to：目标存在时覆盖，目标被共享 DELETE 的读者持有
// （如另进程的快照查看器）时仍可替换；读者不放行 DELETE 共享则失败，旧内容不变。
func Replace(from, to string) error {
	return replaceWith(from, to, func(handle windows.Handle, class uint32, info *byte, size uint32) error {
		return windows.SetFileInformationByHandle(handle, class, info, size)
	}, os.Rename)
}

func replaceWith(from, to string, setInfo func(windows.Handle, uint32, *byte, uint32) error, fallback func(string, string) error) error {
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
	info.Flags = windows.FILE_RENAME_REPLACE_IF_EXISTS | windows.FILE_RENAME_POSIX_SEMANTICS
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
