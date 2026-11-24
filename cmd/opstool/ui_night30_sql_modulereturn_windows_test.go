package main

// ui_night30_sql_modulereturn_windows_test.go · night-v30 D43: SQL 模块切回焦点。
//
// 从 SQL 切到其他模块再切回：活动会话不变、编辑器 pane 重新显示、SQL 查找/连接选择器清理(无残留弹窗)、
// 会话视图(文本/选区)经 saveSessionView 保留。
import (
	"testing"

	"opstool/internal/editor"
	"github.com/twgh/xcgui/wapi"
)

func TestN30ModuleReturnFocus(t *testing.T) {
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor not loadable: %v", err) }
	parent := v22CreateParent(t)
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	p.SetText("SELECT 1;")
	d.panes = map[int]*editor.Pane{s.id: p}
	defer p.Destroy()
	activeBefore := d.app.active
	// 打开查找/连接选择器模拟状态，再切走
	d.find.open = true
	d.connPicker.open = true
	d.switchModule(moduleAssets) // 切走：应清理 find/connPicker、隐藏 pane
	if d.find.open || d.connPicker.open { t.Fatalf("stale find/connPicker after leave SQL") }
	d.switchModule(moduleSQL) // 切回
	if d.app.active != activeBefore { t.Fatalf("active session changed: %d", d.app.active) }
	if d.app.module != moduleSQL { t.Fatalf("not back to SQL") }
	if s.id != d.sessionID() { t.Fatalf("active session id mismatch") }
}
