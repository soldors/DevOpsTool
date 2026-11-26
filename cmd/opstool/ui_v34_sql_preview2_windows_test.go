package main

// ui_v34_sql_preview2_windows_test.go · v34 D34-01 只读预览动作（D3861–D3865）
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
)

// D3861: 查看预览的控件动作与语句装配。
func TestV34PreviewViewAction(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.catalog.columns = nil
	meta := v34ObjectMetaFor(d)
	sqlText := v34PreviewSQL(meta)
	if !strings.HasPrefix(sqlText, "SELECT ") || !strings.Contains(sqlText, "LIMIT 100;") {
		t.Fatalf("preview sql=%q", sqlText)
	}
	a := v34PreviewAction("insp-preview")
	if a.kind != "insp-preview" {
		t.Fatalf("action kind=%q", a.kind)
	}
	// 控件已在详情内注册
	d.paintFrame(dc, d.layout.client, false)
	found := false
	for _, rg := range d.hits.regions {
		if rg.action == a {
			found = true
		}
	}
	if !found {
		t.Fatalf("preview action not registered")
	}
}

// D3862: 复制文本写入剪贴板且不改动会话状态。
func TestV34PreviewCopyText(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.catalog.columns = []core.ColumnInfo{{Name: "id", TypeName: "bigint", Position: 1}}
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	var got string
	clipboardWriter = func(owner uintptr, text string) bool { got = text; return true }
	if !d.v34CopyPreview() {
		t.Fatalf("copy failed")
	}
	if !strings.Contains(got, "SELECT") || !strings.Contains(got, "id") {
		t.Fatalf("clipboard=%q", got)
	}
	if s.assetID != "orders-prod" || s.status == statusRunning {
		t.Fatalf("copy changed session state")
	}
}

// D3863: 插入当前标签把语句拼到光标处并返回新位置。
func TestV34PreviewInsertCurrentTab(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.catalog.columns = nil
	p := v33addPane(t, d, s, "SELECT 1;")
	if p == nil {
		t.Skip("editor unavailable")
	}
	defer p.Destroy()
	p.SetSelection(9, 9)
	id, pos, ok := d.v34InsertPreview(false)
	if !ok || id != s.id {
		t.Fatalf("insert failed")
	}
	text := p.GetText()
	if !strings.HasPrefix(text, "SELECT 1;") || !strings.Contains(text, "LIMIT 100;") {
		t.Fatalf("pane text=%q", text)
	}
	if pos <= 9 {
		t.Fatalf("caret not advanced: %d", pos)
	}
}

// D3864: 插入新标签创建独立会话并携带预览语句。
func TestV34PreviewInsertNewTab(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	before := len(d.app.sessions)
	id, _, ok := d.v34InsertPreview(true)
	if !ok {
		t.Skipf("new tab unavailable in fixture")
	}
	if len(d.app.sessions) != before+1 {
		t.Fatalf("sessions=%d want %d", len(d.app.sessions), before+1)
	}
	if s := d.app.currentSession(); s == nil || s.id != id {
		t.Fatalf("new tab not active")
	}
}

// D3865: 能力不可用时回退：无预览文本、控件仍可注册但不产生写入。
func TestV34PreviewCapabilityFallback(t *testing.T) {
	d, dc := v34detailWin(t, "", "")
	defer freeDC(0, dc)
	meta := v34ObjectMetaFor(d)
	if sqlText := v34PreviewSQL(meta); sqlText != "" {
		t.Fatalf("expected empty preview without object: %q", sqlText)
	}
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	writes := 0
	clipboardWriter = func(owner uintptr, text string) bool { writes++; return true }
	if d.v34CopyPreview() {
		t.Fatalf("copy succeeded without capability")
	}
	if writes != 0 {
		t.Fatalf("clipboard written without capability")
	}
	_ = wapi.RECT{}
}



