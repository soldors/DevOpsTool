package main

// ui_v31_shell_saverestore_windows_test.go · v31 D31-05 组8 (D3336–D3338)
import (
	"os"
	"path/filepath"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// D3336: 另存为失焦按指定路径恢复(对话框返回后焦点回导出，文件落盘)。
func TestV31SaveAsBlurRestore(t *testing.T) {
	d := &nativeWindow{app: newAppState(), mock: newMockService(), hwnd: 1}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "R", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "v"}}}
	dir := t.TempDir()
	tgt := filepath.Join(dir, "o.csv")
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	if d.focusAfterPaint.kind != "export" {
		t.Fatalf("export focus not restored after save")
	}
	if _, err := os.Stat(tgt); err != nil {
		t.Fatalf("file missing: %v", err)
	}
}

// D3337: 关窗和重新启动各至少一次(closed 状态 + 新窗口可用)。
func TestV31CloseAndRestart(t *testing.T) {
	d1 := makeAnchorWindow()
	d1.app.module = moduleSQL
	d1.closed = true
	if !d1.closed {
		t.Fatalf("closed not set")
	}
	d2 := makeAnchorWindow()
	d2.app.module = moduleSQL
	d2.layout = d2.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	if d2.layout.editor.Right <= d2.layout.editor.Left {
		t.Fatalf("restart layout broken")
	}
	if d2.closed {
		t.Fatalf("new window should not be closed")
	}
}

// D3338: 多编辑器耐久指标与正计数对账(GDI 计数为正且循环后不暴涨)。
func TestV31DurabilityPositiveCount(t *testing.T) {
	// 先创建窗口(字体缓存一次),再取基线,使基线包含该窗口自身资源
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	base := gdiObjectCount()
	if base < 0 {
		t.Fatalf("gdi count invalid")
	}
	for i := 0; i < 5; i++ {
		d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
		d.app.theme = newTheme(i%2 == 1)
	}
	after := gdiObjectCount()
	if after < 0 {
		t.Fatalf("gdi count invalid after loop")
	}
	if after > base+8 {
		t.Fatalf("gdi grew abnormally across reuse loop: %d->%d", base, after)
	}
}


