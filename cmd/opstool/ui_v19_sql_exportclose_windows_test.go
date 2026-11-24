package main

// ui_v19_sql_exportclose_windows_test.go · day-v19 D7: SQL 导出选择文件期间关闭。
//
// 通过既有注入入口 exportDialogTarget 让保存选择"停留"期间触发关闭：模拟选择期间窗口关闭(d.closed)
// 与关闭当前会话；核对不产生孤儿文件、临时文件 0，随后对新结果导出写入正确、RunID 更新。
// 不改共享 ops_windows.go。

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func d7sha(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func d7win(runID string) *nativeWindow {
	d := &nativeWindow{app: newAppState(), mock: newMockService(), hwnd: 1}
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.result = &resultSnapshot{status: statusDone, runID: runID,
		columns: []column{{key: "a", label: "名称"}}, rows: []cellRow{{"a": "新结果"}}}
	return d
}

// 选择期间窗口关闭：导出不产生孤儿文件、临时 0。
func TestD7CloseDuringChoosingNoOrphan(t *testing.T) {
	d := d7win("run-1")
	dir := t.TempDir()
	target := filepath.Join(dir, "查询结果.csv")
	// 对话框回调期间置 closed=true（模拟窗口在选择时被关闭）。
	d.exportDialogTarget = func(_, _ string) string { d.closed = true; return target }
	d.dispatch(act("export", "", 0))
	if d.exportUI.done != nil {
		<-d.exportUI.done
		t.Fatal("closing during the chooser started an export")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("closed-during-choosing must not create target, stat err=%v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("unexpected entries after close: %v, error=%v", files, err)
	}
}

// After cancellation, exporting a different result writes only the new target.
func TestD7CancelThenNewExportCorrect(t *testing.T) {
	d := d7win("run-1")
	dir := t.TempDir()
	old := filepath.Join(dir, "查询结果.csv")
	if err := os.WriteFile(old, []byte("OLD\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldSha := d7sha(t, old)
	// 首次：选择期间取消（返回空串）。
	d.exportDialogTarget = func(_, _ string) string { return "" }
	d.dispatch(act("export", "", 0))
	if d.exportUI.phase != exportCanceled {
		t.Fatalf("first export should be canceled")
	}
	if d7sha(t, old) != oldSha {
		t.Fatalf("cancel altered old file")
	}
	// 新结果 + 新目标：导出写入正确、runID 更新。
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "run-2", columns: []column{{key: "a", label: "名称"}}, rows: []cellRow{{"a": "FETCH2"}}}
	newTarget := filepath.Join(dir, "结果2.csv")
	d.exportDialogTarget = func(_, _ string) string { return newTarget }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	if d.exportUI.phase != exportDone {
		t.Fatalf("second export not done")
	}
	got, err := os.ReadFile(newTarget)
	if err != nil || !strings.Contains(string(got), "FETCH2") {
		t.Fatalf("new export content wrong: %q, error=%v", got, err)
	}
	if d7sha(t, old) != oldSha {
		t.Fatalf("old file changed by unrelated new export")
	}
	// 临时文件 0（除两个目标文件外）。
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range ents {
		if e.Name() != "查询结果.csv" && e.Name() != "结果2.csv" {
			n++
		}
	}
	if n != 0 {
		t.Fatalf("temp/extra files left: %d", n)
	}
}
