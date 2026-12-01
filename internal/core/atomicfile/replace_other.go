//go:build !windows

package atomicfile

import (
	"errors"
	"io/fs"
	"os"
)

// Replace 在 POSIX 上一向是原子重命名。
func Replace(from, to string) error { return os.Rename(from, to) }

// Publish 把已写好的临时文件发布到目标。overwrite=false 时用硬链接原子地
// “只在目标不存在时创建”，随后删除临时文件；目标已存在返回 ErrExists 且不改动。
// 临时文件与目标须在同一文件系统（默认 TempDir 就在目标目录）。
func Publish(from, to string, overwrite bool) error {
	if overwrite {
		return os.Rename(from, to)
	}
	if err := os.Link(from, to); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return ErrExists
		}
		return err
	}
	return os.Remove(from)
}
