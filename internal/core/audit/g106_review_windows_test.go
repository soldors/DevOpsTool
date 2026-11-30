//go:build windows

package audit

// G106 · Windows 目录联接别名不能绕过导出保护的常规套件回归
// （与 review-bf14c0ec overlay 等价并扩展：活动文件、WAL、.retiring
// 经联接导出均被拒；联接目录下的无关目标仍可用）。

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"opstool/internal/core"
)

func createJunction(t *testing.T, alias, target string) {
	t.Helper()
	if out, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", alias, target).CombinedOutput(); err != nil {
		t.Fatalf("create local temp fixture junction: %v %s", err, out)
	}
}

func TestAuditG106JunctionAliasProtectsStorePaths(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "store")
	alias := filepath.Join(root, "alias")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	createJunction(t, alias, dir)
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
	targets := map[string]string{
		"活动文件": path,
		"数字归档": archive,
		"WAL":  store.rotateJournalPath(),
	}
	before := map[string]string{}
	for name, p := range targets {
		before[name] = g104SHA(t, p)
	}
	// 经联接别名导出到受保护目标：全部拒绝、源文件逐项不变。
	for name, real := range targets {
		dest := filepath.Join(alias, filepath.Base(real))
		if _, err := store.ExportAudit(ctx, snap, Filter{},
			ExportOptions{Format: ExportCSV, Dest: dest, Overwrite: true}); !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("联接别名导出 %s 应返回分类错误: %v", name, err)
		}
		if got := g104SHA(t, real); got != before[name] {
			t.Fatalf("受保护目标经联接被改动: %s", name)
		}
	}
	// .retiring 恢复材料（经联接，文件不存在亦拒绝）。
	if _, err := store.ExportAudit(ctx, snap, Filter{},
		ExportOptions{Format: ExportCSV, Dest: filepath.Join(alias, filepath.Base(store.rotateRetiringPath())), Overwrite: true}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("联接别名导出恢复材料应拒绝: %v", err)
	}
	// 正例：联接目录下的无关目标仍可用（不误伤普通用户）。
	normal := filepath.Join(alias, "unrelated-export.jsonl")
	if _, err := store.ExportAudit(ctx, snap, Filter{},
		ExportOptions{Format: ExportJSONL, Dest: normal}); err != nil {
		t.Fatalf("联接目录无关目标应可导出: %v", err)
	}
	if _, err := os.Stat(normal); err != nil {
		t.Fatalf("无关目标应已产出: %v", err)
	}
	// 原审计记录仍可读。
	rows, _, err := store.ReadAll()
	if err != nil || len(rows) != 2 || rows[0].RefID != "run-000" {
		t.Fatalf("导出被拒后审计记录应可读: %+v err=%v", rows, err)
	}
}
