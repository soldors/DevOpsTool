package main

// ui_v14_sql_savefocus_windows_test.go · night-v14 D1: SQL 原生保存与焦点恢复的
// 可复验边界（导出管道 + 文件语义），并记录关闭/取消后焦点与状态。
//
// 说明：真实 Win32 另存为模态对话框（GetSaveFileName）需要独占授权前台，前台实际点击
// Esc/覆盖拒绝/覆盖同意在本机共享桌面下不作为 PASS 断言（D1 RESULT.md 记 PARTIAL）。
// 本测试通过既有可注入入口 exportDialogTarget 驱动导出管道（不改共享 ops_windows.go），
// 用真实临时文件证明：取消（返回空串）→ 目标字节不变、无临时残留、phase=exportCanceled、
// 焦点未被他处抢占（焦点索引不变）；同意覆盖 → 目标字节变化（SHA 改变），phase=exportDone。

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func d1SHA(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func d1Window(t *testing.T) *nativeWindow {
	t.Helper()
	d := &nativeWindow{app: newAppState(), mock: newMockService(), hwnd: 1}
	s := d.app.currentSession()
	s.result = &resultSnapshot{
		status: statusDone, runID: "d1-result",
		columns: []column{{key: "name", label: "名称"}, {key: "amount", label: "金额"}},
		rows:    []cellRow{{"name": "中文,值", "amount": "42"}, {"name": "a\"b", "amount": ""}},
	}
	return d
}

// 取消：对话框返回空串 → 不写文件、旧目标(不存在)保持不存在、phase=取消、无临时残留。
func TestD1SaveCancelKeepsTargetAndFocus(t *testing.T) {
	d := d1Window(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "查询结果.csv")
	focusBefore := d.focusIndex
	d.exportDialogTarget = func(_, _ string) string { return "" } // simulate Esc / cancel
	d.dispatch(act("export", "", 0))
	// Dialog-cancel returns synchronously (no async writer, no done channel); phase is set inline.
	if d.exportUI.phase != exportCanceled {
		t.Fatalf("cancel phase=%d want exportCanceled", d.exportUI.phase)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("cancel must not create target: stat err=%v", err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatalf("cancel leaked %d temp files", len(files))
	}
	if d.focusIndex != focusBefore {
		t.Fatalf("focus moved on cancel: %d->%d", focusBefore, d.focusIndex)
	}
}

// 覆盖同意：既有目标在校验前 SHA 与写后 SHA 不同（被当前快照覆盖）。
func TestD1SaveOverwriteChangesSha(t *testing.T) {
	d := d1Window(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "查询结果.csv")
	if err := os.WriteFile(target, []byte("OLD,BYTES\n1,2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := d1SHA(t, target)
	d.exportDialogTarget = func(_, _ string) string { return target } // simulate "agree overwrite"
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	after := d1SHA(t, target)
	if before == after {
		t.Fatalf("overwrite must change target SHA: %s", before)
	}
	if d.exportUI.phase != exportDone {
		t.Fatalf("overwrite phase=%d want exportDone", d.exportUI.phase)
	}
	got, _ := os.ReadFile(target)
	if len(got) < 3 || got[0] != 0xEF || got[1] != 0xBB || got[2] != 0xBF {
		t.Fatalf("written CSV must start with UTF-8 BOM")
	}
}
