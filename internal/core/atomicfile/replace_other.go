//go:build !windows

package atomicfile

import "os"

// Replace 在 POSIX 上一向是原子重命名。
func Replace(from, to string) error { return os.Rename(from, to) }
