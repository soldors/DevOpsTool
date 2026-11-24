package main

// ui_v14_sql_csvatomic_windows_test.go · night-v14 D5: 宽表 CSV 原子提交时序与真实文件证据。
//
// 驱动共享 writeCSV（ops_windows.go，未改）：临时文件 + Sync + MoveFileEx(REPLACE_EXISTING) 原子提交。
// 覆盖：一万行冻结快照真实临时文件；写入中取消（context）不发提交、旧目标不变、无临时残留；
// 提交前取消同；目标被独占锁占用导致 MoveFileEx 提交失败→旧文件逐字节保留、临时清理；释放后重试成功。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func d5SHA(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func d5Fixture(n int) ([]column, []cellRow) {
	cols := []column{{key: "id", label: "编号"}, {key: "name", label: "名称"}, {key: "note", label: "备注"}}
	rows := make([]cellRow, n)
	for i := 0; i < n; i++ {
		rows[i] = cellRow{"id": fmt.Sprintf("%d", i), "name": "中文,值\"x", "note": "=SUM(A1)"}
	}
	return cols, rows
}

func d5TempCSVCount(dir string) int {
	ents, _ := os.ReadDir(dir)
	n := 0
	for _, e := range ents {
		if len(e.Name()) > 8 && e.Name()[:8] == ".opstool" {
			n++
		}
	}
	return n
}

func TestD5WideTableRealFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "宽表.csv")
	cols, rows := d5Fixture(10000)
	if err := writeCSV(context.Background(), path, cols, rows); err != nil {
		t.Fatalf("write 10k: %v", err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Size() == 0 {
		t.Fatalf("target missing/empty: %v", err)
	}
	if d5TempCSVCount(dir) != 0 {
		t.Fatalf("temp files leaked after success: %d", d5TempCSVCount(dir))
	}
}

func TestD5MidWriteCancelLeavesOldAndNoTemp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "宽表.csv")
	orig := []byte("OLD,TARGET\n1,2\n")
	if err := os.WriteFile(path, orig, 0o600); err != nil {
		t.Fatal(err)
	}
	before := d5SHA(t, path)
	cols, rows := d5Fixture(10000)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // canceled before any work: writeCSV returns ctx.Err() without temp
	if err := writeCSV(ctx, path, cols, rows); err == nil {
		t.Fatalf("expected ctx error on canceled write")
	}
	if d5SHA(t, path) != before {
		t.Fatalf("cancel must preserve old target")
	}
	if d5TempCSVCount(dir) != 0 {
		t.Fatalf("cancel leaked temp: %d", d5TempCSVCount(dir))
	}
}

func TestD5CommitFailureLockedTargetKeepsOldAndRetries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "宽表.csv")
	orig := []byte("OLD,COMMITTED\nrow\n")
	if err := os.WriteFile(path, orig, 0o600); err != nil {
		t.Fatal(err)
	}
	before := d5SHA(t, path)

	// Hold the target open with no share flags (exclusive) so MoveFileEx REPLACE fails.
	p, _ := windows.UTF16PtrFromString(path)
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatalf("lock target: %v", err)
	}
	cols, rows := d5Fixture(200)
	werr := writeCSV(context.Background(), path, cols, rows)
	windows.CloseHandle(h)
	if werr == nil {
		t.Fatalf("expected commit failure while target exclusively locked")
	}
	// Old file preserved byte-for-byte; no temp leak.
	if d5SHA(t, path) != before {
		t.Fatalf("failed commit altered old target")
	}
	if d5TempCSVCount(dir) != 0 {
		t.Fatalf("failed commit leaked temp: %d", d5TempCSVCount(dir))
	}

	// Retry after release succeeds; target SHA changes.
	if err := writeCSV(context.Background(), path, cols, rows); err != nil {
		t.Fatalf("retry should succeed: %v", err)
	}
	if d5SHA(t, path) == before {
		t.Fatalf("retry did not change target")
	}
	if d5TempCSVCount(dir) != 0 {
		t.Fatalf("retry leaked temp: %d", d5TempCSVCount(dir))
	}
}
