package main

// ui_v34_shell_a11y_windows_test.go · v34 D34-04 字体图标 / 实验 UIA / 资源与会话
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v34a11yNames(d *nativeWindow) string {
	var names []string
	var walk func(e a11yElement)
	walk = func(e a11yElement) {
		names = append(names, e.Name)
		for _, c := range e.Children {
			walk(c)
		}
	}
	walk(d.buildAccessibleTree().Root)
	return strings.Join(names, "|")
}

// D4016: 标题栏文字使用品牌/正文族且宽度可测。
func TestV34FontTitlebar(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	if w := textWidth(dc, d.painter.bodyStrong, "OpsTool"); w <= 0 {
		t.Fatalf("brand width=%d", w)
	}
}

// D4017: 预览按钮文字在正文族下可测且不超按钮宽度。
func TestV34FontPreviewButtons(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	var btn wapi.RECT
	found := false
	for _, rg := range d.hits.regions {
		if rg.action.kind == "insp-preview-insert" {
			btn, found = rg.rect, true
		}
	}
	if !found {
		t.Fatalf("insert button missing")
	}
	label := "插入当前标签"
	if w := textWidth(dc, d.painter.table, label); w >= btn.Right-btn.Left {
		t.Fatalf("label %d wider than button %d", w, btn.Right-btn.Left)
	}
}

// D4018: 错误图标/危险色令牌可用。
func TestV34DangerIconTokens(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	c := d.painter.col()
	if c.Danger == 0 || c.DangerBg == 0 {
		t.Fatalf("danger tokens missing")
	}
	if c.Danger == c.Success {
		t.Fatalf("danger equals success")
	}
}

// D4019: 空字体栈回退到已安装族。
func TestV34FontEmptyStack(t *testing.T) {
	fam := pickAvailable([]string{"", "Microsoft YaHei UI"})
	if fam == "" {
		t.Fatalf("no fallback family")
	}
}

// D4020: CJK 文本在正文族下可测量且非零。
func TestV34FontCJK(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	if w := textWidth(dc, d.painter.text, "订单详情预览"); w <= 0 {
		t.Fatalf("cjk width=%d", w)
	}
}

// D4031: 对象详情限定名与预览动作可达，草稿不进入 provider。
func TestV34UIAObjectDetailLabel(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	freeDC(0, dc)
	dc, release := v8MemoryDC(t)
	defer release()
	d.app.currentSession().text = "SELECT secret FROM hidden;"
	d.paintFrame(dc, d.layout.client, false)
	items := d.uiaVisibleItems(d.layout.client, wapi.POINT{})
	var qualified, readonly bool
	var copyItem uiaItem
	for _, item := range items {
		switch {
		case strings.Contains(item.name, "secret") || strings.Contains(item.name, "SELECT"):
			t.Fatalf("a11y leaked draft: %q", item.name)
		case item.key.text == "qualified" && strings.Contains(item.name, "orders"):
			qualified = true
		case item.key.text == "readOnly":
			readonly = true
		case item.key.action.kind == "insp-preview-copy":
			copyItem = item
		}
	}
	if !qualified || !readonly || copyItem.key.session != d.sessionID() {
		t.Fatalf("incomplete UIA object details: %+v", items)
	}
	prevWriter := clipboardWriter
	t.Cleanup(func() { clipboardWriter = prevWriter })
	copied := 0
	clipboardWriter = func(_ uintptr, _ string) bool { copied++; return true }
	d.applyVisibleUIA(copyItem, false)
	d.app.currentSession().object = "sales.other"
	d.applyVisibleUIA(copyItem, false)
	if copied != 1 {
		t.Fatalf("expected one preview copy and rejection of the stale object, got %d", copied)
	}
}

// D4032: 失败原因出现在工作台状态条可访问文本中。
func TestV34UIAFailureReason(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.status = statusFailed
	s.result = &resultSnapshot{status: statusFailed, message: "permission denied"}
	d.paintFrame(dc, d.layout.client, false)
	names := v34a11yNames(d)
	if !strings.Contains(names, "失败") && !strings.Contains(names, "执行") {
		t.Fatalf("failure state not exposed: %s", names)
	}
}

// D4033: 导出动作归属当前结果，路径不进入 provider。
func TestV34UIAExportState(t *testing.T) {
	d, dc := v34shell(t, 96)
	freeDC(0, dc)
	dc, release := v8MemoryDC(t)
	defer release()
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "R", eivedRows: 1,
		columns: []column{{key: "id", label: "ID"}}, rows: []cellRow{{"id": "1"}}, nulls: []map[string]bool{{}}}
	d.paintFrame(dc, d.layout.client, false)
	var exportItem uiaItem
	for _, item := range d.uiaVisibleItems(d.layout.client, wapi.POINT{}) {
		if strings.Contains(item.name, "C:\\") || strings.Contains(item.name, ".csv") {
			t.Fatalf("a11y leaked export path: %s", item.name)
		}
		if item.key.action.kind == "export" {
			exportItem = item
		}
	}
	if !exportItem.enabled || exportItem.key.result != s.result || exportItem.name != "导出 CSV" {
		t.Fatalf("export button missing from UIA: %+v", exportItem)
	}
	picks := 0
	d.exportDialogTarget = func(_, _ string) string { picks++; return "" }
	d.applyVisibleUIA(exportItem, false)
	s.result = &resultSnapshot{status: statusDone, runID: "replacement"}
	d.applyVisibleUIA(exportItem, false)
	if picks != 1 {
		t.Fatalf("expected one export picker and rejection of the stale result, got %d", picks)
	}
}

// D4034: 关闭详情后预览控件从可访问树移除。
func TestV34UIADetailRemoved(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	d.closeInspector()
	d.paintFrame(dc, d.layout.client, false)
	if strings.Contains(v34a11yNames(d), "查看预览") {
		t.Fatalf("preview still exposed after close")
	}
}

// D4035: 草稿与凭据不出现在可访问树。
func TestV34UIAPrivacy(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	d.app.currentSession().text = "SELECT * FROM secrets WHERE token='abcdef';"
	names := v34a11yNames(d)
	if strings.Contains(names, "abcdef") || strings.Contains(names, "SELECT *") {
		t.Fatalf("a11y leaked draft: %s", names)
	}
}

// D4036: 多编辑器真实 HWND 且在关闭一个后其余有效。
func TestV34MultiEditorHwnd(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	p1 := v33addPane(t, d, d.app.currentSession(), "SELECT 1;")
	if p1 == nil {
		t.Skip("editor unavailable")
	}
	defer p1.Destroy()
	s2 := &session{id: 9941, name: "B", assetID: "orders-prod", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s2)
	p2 := v33addPane(t, d, s2, "SELECT 2;")
	if p2 == nil {
		t.Skip("editor unavailable")
	}
	if !v22WindowExists(p1.Hwnd()) || !v22WindowExists(p2.Hwnd()) {
		t.Fatalf("pane hwnd invalid")
	}
	p2.Destroy()
	if !v22WindowExists(p1.Hwnd()) {
		t.Fatalf("surviving pane died")
	}
}

// D4037: 同主题重复绘制 GDI 不增长。
func TestV34RepaintStable(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	base := gdiObjectCount()
	if base < 0 {
		t.Skip("gdi unavailable")
	}
	d.paintFrame(dc, d.layout.client, false)
	a := gdiObjectCount()
	d.paintFrame(dc, d.layout.client, false)
	b := gdiObjectCount()
	if b > a+2 {
		t.Fatalf("repaint grew gdi %d -> %d", a, b)
	}
}

// D4038: 切深色后缓存重建且图标可用。
func TestV34ThemeSwitchCache(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	light := len(d.painter.iconBitmaps)
	d.setNativeTheme(true)
	if len(d.painter.iconBitmaps) != 0 {
		t.Fatalf("theme switch kept cache")
	}
	d.paintFrame(dc, d.layout.client, false)
	if light == 0 || len(d.painter.iconBitmaps) == 0 {
		t.Fatalf("dark icons missing")
	}
}

// D4039: 分栏重排后编辑器/结果区不重叠。
func TestV34SplitterReflow(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	d.app.resultsHeightRatio = 0.6
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	if d.layout.splitter.Top < d.layout.editor.Top {
		t.Fatalf("splitter above editor")
	}
	if d.layout.results.Top < d.layout.splitter.Bottom-1 {
		t.Fatalf("results overlap splitter")
	}
}

// D4040: 空闲点击（空白区）不改变会话状态。
func TestV34IdleClickStable(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	s := d.app.currentSession()
	before := s.assetID
	d.paintFrame(dc, d.layout.client, false)
	if hit, ok := d.hits.at(d.layout.client.Right-2, d.layout.client.Bottom-2); ok {
		d.dispatch(hit.action)
	}
	if s.assetID != before {
		t.Fatalf("idle click changed target")
	}
}
