//go:build windows

package audit

// G110 · 冷启动与轮转恢复入口按条目判定恢复材料的常规套件回归
// （与 review-5fa259e3 overlay 等价）：无 WAL、active WAL 与 aborted
// WAL 三条冷启动路径下，悬空的恢复材料条目均保留现场——Open 返回
// ErrStorage、不创建新活动文件、条目原样。

import (
	"os"
	"path/filepath"
	"testing"

	"opstool/internal/core"
)

// TestAuditG110ColdOpenPreservesDanglingRecoveryEntry：悬空的恢复材料
// 条目（联接目标已删）→ 冷启动 ErrStorage、活动文件不被创建、条目
// 原样。
func TestAuditG110ColdOpenPreservesDanglingRecoveryEntry(t *testing.T) {
	for _, suffix := range []string{".pending", ".retiring", ".rotate"} {
		t.Run(suffix, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "history.jsonl")
			link := path + suffix
			target := filepath.Join(dir, "removed-target")
			if err := os.Mkdir(target, 0o700); err != nil {
				t.Fatal(err)
			}
			g107Junction(t, link, target)
			if err := os.Remove(target); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(link); err != nil {
				t.Fatalf("junction entry absent: %v", err)
			}
			if _, err := os.Stat(link); !os.IsNotExist(err) {
				t.Fatalf("junction target should be missing: %v", err)
			}
			opened, openErr := OpenWithOptions(path, Options{MaxBytes: 1, MaxArchives: 2})
			if opened != nil {
				opened.Close()
			}
			_, activeErr := os.Lstat(path)
			if !core.IsKind(openErr, core.ErrStorage) || !os.IsNotExist(activeErr) {
				t.Fatalf("cold open must preserve ambiguous recovery scene: opened=%t openErr=%v activeStatErr=%v",
					opened != nil, openErr, activeErr)
			}
			if _, err := os.Lstat(link); err != nil {
				t.Fatalf("recovery entry changed: %v", err)
			}
		})
	}
}
