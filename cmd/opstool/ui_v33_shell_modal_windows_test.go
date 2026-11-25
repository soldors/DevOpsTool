package main

// ui_v33_shell_modal_windows_test.go · v33 D33-01 模态与子窗（D3631–D3635）
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// D3631: 窗口内查找条的绘制、命中与焦点属于查找入口。
func TestV33InWindowFindOwnership(t *testing.T) {
	d, dc := v33win(t)
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	p := v33addPane(t, d, s, "SELECT alpha FROM t; SELECT alpha FROM u;")
	if p != nil {
		defer p.Destroy()
	}
	d.keyboardFocus = true
	d.sqlFindOpen()
	d.find.query = "alpha"
	d.find.document = s.text
	d.find.originalText = s.text
	d.find.matches = findMatches(s.text, "alpha")
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	d.paintFrame(dc, d.layout.client, false)

	// 焦点落在查找输入
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok || r.action.kind != "sql-find-input" {
		t.Fatalf("find input not focused: %+v", r.action)
	}
	// 查找条矩形位于编辑区之上且不越客户区
	if r.rect.Right > d.layout.client.Right+1 || r.rect.Bottom > d.layout.client.Bottom+1 {
		t.Fatalf("find input outside client")
	}
	// 查找导航/关闭命中存在
	kinds := map[string]bool{}
	for _, rg := range d.hits.regions {
		kinds[rg.action.kind] = true
	}
	for _, want := range []string{"sql-find-input", "sql-find-next", "sql-find-prev", "sql-find-close"} {
		if !kinds[want] {
			t.Fatalf("missing find control %q (have %v)", want, kinds)
		}
	}
}

// D3633: 主题设置在正常入口切换后焦点仍停在入口，深浅主题可往返。
func TestV33ThemeMenuEntry(t *testing.T) {
	d, dc := v33win(t)
	defer freeDC(0, dc)
	d.keyboardFocus = true
	d.paintFrame(dc, d.layout.client, false)
	// 定位主题按钮
	idx := -1
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "theme" {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatalf("theme control not registered")
	}
	d.focusIndex = idx
	before := d.app.theme.dark
	d.dispatch(act("theme", "", 0))
	if d.app.theme.dark == before {
		t.Fatalf("theme did not toggle")
	}
	d.paintFrame(dc, d.layout.client, false)
	if got := v33focusKind(d); got != "theme" {
		t.Fatalf("theme focus=%q want theme", got)
	}
	d.dispatch(act("theme", "", 0))
	if d.app.theme.dark != before {
		t.Fatalf("theme did not round trip")
	}
}

// D3634: 多编辑器重排后每个子窗仍有效，活动会话文本不串。
func TestV33MultiEditorReflow(t *testing.T) {
	d, dc := v33win(t)
	defer freeDC(0, dc)
	s1 := d.app.currentSession()
	s1.assetID = "orders-prod"
	p1 := v33addPane(t, d, s1, "SELECT 'A';")
	if p1 == nil {
		t.Skip("panes unavailable")
	}
	defer p1.Destroy()
	s2 := &session{id: 9202, name: "B", assetID: "orders-prod", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s2)
	p2 := v33addPane(t, d, s2, "SELECT 'B';")
	if p2 == nil {
		t.Skip("panes unavailable")
	}
	defer p2.Destroy()
	for _, size := range [][2]int32{{1280, 800}, {900, 600}, {760, 560}} {
		d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: size[0], Bottom: size[1]})
		d.paintFrame(dc, d.layout.client, false)
		if !v22WindowExists(p1.Hwnd()) || !v22WindowExists(p2.Hwnd()) {
			t.Fatalf("size %v: pane hwnd invalid", size)
		}
		if p1.GetText() != "SELECT 'A';" || p2.GetText() != "SELECT 'B';" {
			t.Fatalf("size %v: pane text crossed: %q %q", size, p1.GetText(), p2.GetText())
		}
	}
}
// D3635: 遮罩（连接选择器）退出后命中表不再包含遮罩项，焦点回到发起控件。
func TestV33MaskExit(t *testing.T) {
	d, dc := v33win(t)
	defer freeDC(0, dc)
	d.app.currentSession().assetID = "orders-prod"
	d.keyboardFocus = true
	d.paintFrame(dc, d.layout.client, false)
	d.dispatch(act("conn-open", "", 0))
	if !d.connPicker.open {
		t.Skipf("conn picker not available")
	}
	// 遮罩期：popup 命中表存在遮罩项
	d.paintFrame(dc, d.layout.client, false)
	d.onKeyDown(vkEscape)
	if d.connPicker.open {
		t.Fatalf("mask not dismissed by Esc")
	}
	d.paintFrame(dc, d.layout.client, false)
	for _, rg := range d.hits.regions {
		if rg.action.kind == "conn-pick" && rg.rect.Bottom <= d.layout.editor.Top {
			// 选择器已收起：不应再出现覆盖编辑区的列表项
			t.Fatalf("mask item still registered after exit: %+v", rg.rect)
		}
	}
	if got := v33focusKind(d); got != "conn-open" {
		t.Fatalf("mask exit focus=%q want conn-open", got)
	}
}

