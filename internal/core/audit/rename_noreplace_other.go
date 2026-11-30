//go:build !windows

package audit

// G100 · 原子拒绝覆盖（非 Windows）：os.Link 创建硬链接（目标已存在
// 时失败）+ os.Remove 删除源文件 = 原子重命名。
import "os"

func renameNoReplace(from, to string) error {
	if err := os.Link(from, to); err != nil {
		return err
	}
	return os.Remove(from)
}
