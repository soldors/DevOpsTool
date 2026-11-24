package main

// ui_v18_sql_savefocus_windows_test.go · day-v18 D1: SQL 真实另存为/覆盖/回焦（导出管道 + 文件语义）。
//
// 真实 Win32 另存为模态对话框（GetSaveFileName）前台实际点 Esc/拒绝/同意需独占授权前台；本机
// 共用桌面，前台实际交互记 PARTIAL（见 RESULT）。本测试通过既有注入入口 exportDialogTarget
// 驱动导出管道（不改共享 ops_windows.go），用真实临时文件证明：取消(返回空串)→旧文件逐字节保留
// 且无临时残留、phase=exportCanceled、焦点索引不变；同意覆盖→目标 SHA 改变、BOM 起始、phase=exportDone。

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func d18sha(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func d18win() *nativeWindow {
	d := &nativeWindow{app: newAppState(), mock: newMockService(), hwnd: 1}
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "d1",
		columns: []column{{key: "a", label: "名称"}, {key: "b", label: "金额"}},
		rows:    []cellRow{{"a": "中文,值", "b": "42"}}}
	return d
}

func TestD18SaveCancelKeepsOldFileAndFocus(t *testing.T) {
	d := d18win()
	dir := t.TempDir()
	target := filepath.Join(dir, "查询结果.csv")
	orig := []byte("OLD,CONTENT\n1,2\n")
	if err := os.WriteFile(target, orig, 0o600); err != nil {
		t.Fatal(err)
	}
	before := d18sha(t, target)
	focusBefore := d.focusIndex
	d.exportDialogTarget = func(_, _ string) string { return "" } // Esc / cancel
	d.dispatch(act("export", "", 0))
	if d.exportUI.phase != exportCanceled {
		t.Fatalf("cancel phase=%d want exportCanceled", d.exportUI.phase)
	}
	if d18sha(t, target) != before {
		t.Fatalf("cancel altered old target")
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Fatalf("cancel leaked temp/extra files: %d", len(files))
	}
	if d.focusIndex != focusBefore {
		t.Fatalf("focus moved on cancel: %d->%d", focusBefore, d.focusIndex)
	}
}

func TestD18SaveOverwriteChangesSha(t *testing.T) {
	d := d18win()
	dir := t.TempDir()
	target := filepath.Join(dir, "查询结果.csv")
	if err := os.WriteFile(target, []byte("OLD,BYTES\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := d18sha(t, target)
	d.exportDialogTarget = func(_, _ string) string { return target } // agree overwrite
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	after := d18sha(t, target)
	if before == after {
		t.Fatalf("overwrite must change SHA: %s", before)
	}
	if d.exportUI.phase != exportDone {
		t.Fatalf("overwrite phase=%d want exportDone", d.exportUI.phase)
	}
	got, _ := os.ReadFile(target)
	if len(got) < 3 || got[0] != 0xEF || got[1] != 0xBB || got[2] != 0xBF {
		t.Fatalf("written CSV must start with UTF-8 BOM")
	}
}

