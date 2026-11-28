//go:build windows

package audit

// G102 · Windows 真实共享锁等价回归：撤销移位被外部句柄（无
// FILE_SHARE_DELETE 的真实打开句柄）阻止时，Open 返回分类错误并保留
// 全部恢复材料；解锁后重开恢复完成，逐代 SHA256 一致。

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
	"opstool/internal/core"
)

func TestAuditG102RecoveryBlockedByRealSharedLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	opts := Options{MaxBytes: 1, MaxArchives: 2}
	store, err := OpenWithOptions(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := store.Append(recordLine(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	sha := func(p string) string {
		sum, err := fileSHA256Hex(p)
		if err != nil {
			t.Fatal(err)
		}
		return sum
	}
	expected := map[string]string{
		"current": sha(path),
		".1":      sha(path + ".1"),
		".2":      sha(path + ".2"),
	}
	// 重建"轮转 .1→.2 移位后中断"的现场。
	for _, move := range [][2]string{
		{path, path + ".pending"},
		{path + ".2", path + ".retiring"},
		{path + ".1", path + ".2"},
	} {
		if err := os.Rename(move[0], move[1]); err != nil {
			t.Fatal(err)
		}
	}
	// 真实 Windows 共享锁：无 FILE_SHARE_DELETE 的打开句柄阻止对 .2
	// 的改名（撤销移位）。
	name, err := windows.UTF16PtrFromString(path + ".2")
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	blocked, blockedErr := OpenWithOptions(path, opts)
	if blocked != nil {
		if err := blocked.Close(); err != nil {
			t.Error(err)
		}
	}
	if err := windows.CloseHandle(handle); err != nil {
		t.Fatal(err)
	}
	if !core.IsKind(blockedErr, core.ErrStorage) {
		t.Fatalf("真实共享锁阻止撤销移位时 Open 应返回 ErrStorage: %v", blockedErr)
	}
	// 解锁重开：恢复完成，逐代 SHA256 与中断前一致。
	reopened, err := OpenWithOptions(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	rows, total, err := reopened.QuerySnapshot(context.Background(), reopened.TakeSnapshot(), Filter{}, QueryPage{Limit: 10})
	if err != nil || total != 3 || len(rows) != 3 ||
		rows[0].RefID != "run-000" || rows[1].RefID != "run-001" || rows[2].RefID != "run-002" {
		t.Fatalf("解锁恢复后应按原顺序返回 3 条: %v total=%d err=%v", rows, total, err)
	}
	for name, want := range expected {
		p := path
		if name != "current" {
			p = path + name
		}
		if got := sha(p); got != want {
			t.Fatalf("恢复后 %s 代内容不一致: %s != %s", name, got, want)
		}
	}
}
