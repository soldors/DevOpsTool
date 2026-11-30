//go:build windows

package audit

// G107 · 多层目录联接别名不能绕过导出保护的常规套件回归
// （与 review-2d49e92f overlay 等价并扩展：活动文件与 .1 归档经嵌套
// 联接导出均被拒；联接循环返回分类错误；普通目标保持可用）。

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"opstool/internal/core"
)

func g107Junction(t *testing.T, alias, target string) {
	t.Helper()
	if out, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", alias, target).CombinedOutput(); err != nil {
		t.Fatalf("create temp fixture junction: %v %s", err, out)
	}
}

// TestAuditG107NestedJunctionProtectsStorePaths：两层目录联接（外层
// 联接的目标路径内部还有一层联接）指向审计目录时，经外层联接向活动
// 文件与 .1 归档导出均被拒；源 SHA256 不变、原记录可读；联接循环无法
// 确认归属 → 分类错误；联接目录无关目标仍可用。
func TestAuditG107NestedJunctionProtectsStorePaths(t *testing.T) {
	root := t.TempDir()
	physical := filepath.Join(root, "physical")
	dir := filepath.Join(physical, "store")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	intermediate := filepath.Join(root, "intermediate")
	g107Junction(t, intermediate, physical)
	outer := filepath.Join(root, "outer")
	g107Junction(t, outer, filepath.Join(intermediate, "store"))
	path := filepath.Join(dir, "history.jsonl")
	store, err := OpenWithOptions(path, Options{MaxBytes: 1, MaxArchives: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for i := 0; i < 2; i++ {
		if err := store.Append(recordLine(i)); err != nil {
			t.Fatal(err)
		}
	}
	snap := store.TakeSnapshot()
	ctx := context.Background()
	archive := store.archiveName(1)
	before := map[string]string{
		"活动文件": g104SHA(t, path),
		"数字归档": g104SHA(t, archive),
	}
	// 经嵌套联接向活动文件与 .1 归档导出：全部拒绝、源逐项不变。
	for name, real := range map[string]string{
		"活动文件": path,
		"数字归档": archive,
	} {
		dest := filepath.Join(outer, filepath.Base(real))
		sourceInfo, err := os.Stat(real)
		if err != nil {
			t.Fatal(err)
		}
		aliasInfo, err := os.Stat(dest)
		if err != nil || !os.SameFile(sourceInfo, aliasInfo) {
			t.Fatalf("联接夹具无效: %v", err)
		}
		if _, err := store.ExportAudit(ctx, snap, Filter{},
			ExportOptions{Format: ExportCSV, Dest: dest, Overwrite: true}); !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("嵌套联接导出 %s 应返回分类错误: %v", name, err)
		}
		if got := g104SHA(t, real); got != before[name] {
			t.Fatalf("受保护目标经嵌套联接被改动: %s", name)
		}
	}
	// 原审计记录仍可读。
	if rows, _, err := store.ReadAll(); err != nil || len(rows) != 2 || rows[0].RefID != "run-000" {
		t.Fatalf("导出被拒后审计记录应可读: %+v err=%v", rows, err)
	}
	// 联接循环：解析无法完成 → 分类错误（不得在归属不明时覆盖）。
	c1 := filepath.Join(root, "c1")
	c2 := filepath.Join(root, "c2")
	g107Junction(t, c1, c2)
	g107Junction(t, c2, c1)
	if _, err := store.ExportAudit(ctx, snap, Filter{},
		ExportOptions{Format: ExportCSV, Dest: filepath.Join(c1, "x.jsonl"), Overwrite: true}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("联接循环应返回分类错误: %v", err)
	}
	// 普通目标（联接目录下无关文件）仍可用。
	normal := filepath.Join(outer, "unrelated-g107.jsonl")
	if _, err := store.ExportAudit(ctx, snap, Filter{},
		ExportOptions{Format: ExportJSONL, Dest: normal}); err != nil {
		t.Fatalf("联接目录无关目标应可导出: %v", err)
	}
	if _, err := os.Stat(normal); err != nil {
		t.Fatalf("无关目标应已产出: %v", err)
	}
}
