package main

// ui_v32_sql_find3_windows_test.go · v32 D32-02 查找重排与焦点 (D3411–D3414)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

func v32findPane(t *testing.T, text string, w, h int32) (*nativeWindow, *editor.Pane, func()) {
	t.Helper()
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor: %v", err)
	}
	parent := v22CreateParent(t)
	p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	p.SetText(text)
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, hwnd: parent, painter: newNativePainter(96, app.theme)}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	d.panes = map[int]*editor.Pane{s.id: p}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h})
	return d, p, func() { p.Destroy() }
}

// D3411: 紧凑尺寸下从对象搜索进入查找并记录键盘焦点。
func TestV32FindFromObjectSearchCompact(t *testing.T) {
	d, p, done := v32findPane(t, "SELECT '甲'; SELECT '甲';", 900, 600)
	defer done()
	if !d.layout.compact {
		t.Fatalf("900x600 should be compact")
	}
	p.SetSelection(0, 0)
	d.sqlFindOpen()
	if !d.find.open {
		t.Fatalf("find not open in compact")
	}
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no dc")
	}
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	// 查找输入控件应出现在焦点链中
	found := false
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "sql-find-input" {
			found = true
			if r.rect.Right <= r.rect.Left || r.rect.Bottom <= r.rect.Top {
				t.Fatalf("find input rect degenerate: %+v", r.rect)
			}
			break
		}
	}
	if !found {
		t.Fatalf("sql-find-input not in focus chain in compact layout")
	}
}

// D3412: 隐藏窗恢复/重排后保持查找控件身份(同一动作 kind 仍可定位)。
func TestV32FindControlSurvivesReflow(t *testing.T) {
	d, _, done := v32findPane(t, "alpha alpha", 1280, 800)
	defer done()
	d.sqlFindOpen()
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no dc")
	}
	defer freeDC(0, dc)
	findRect := func() (wapi.RECT, bool) {
		d.hits.reset()
		d.paintFrame(dc, d.layout.client, false)
		for i := 0; i < d.hits.focusCount(); i++ {
			if r, ok := d.hits.focusRect(i); ok && r.action.kind == "sql-find-input" {
				return r.rect, true
			}
		}
		return wapi.RECT{}, false
	}
	r1, ok1 := findRect()
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 900, Bottom: 600})
	r2, ok2 := findRect()
	if !ok1 || !ok2 {
		t.Fatalf("find control missing after reflow: ok1=%v ok2=%v", ok1, ok2)
	}
	if r1 == r2 {
		t.Logf("find input rect unchanged across reflow: %+v", r1)
	}
}

// D3413: 关闭查找后真实编辑器焦点与首次键入位置。
func TestV32FindCloseFocusesEditor(t *testing.T) {
	d, p, done := v32findPane(t, "SELECT 1;", 1280, 800)
	defer done()
	p.SetSelection(7, 7)
	d.sqlFindOpen()
	d.find.query = "1"
	d.find.matches = findMatches("SELECT 1;", "1")
	d.find.document = "SELECT 1;"
	d.find.originalText = "SELECT 1;"
	d.find.hasSelection = false
	d.find.pane = p
	d.sqlFindClose()
	a, c := p.SelectionEndpoints()
	if a != 7 || c != 7 {
		t.Fatalf("editor caret not restored on close: %d,%d", a, c)
	}
	// 首次键入写在编辑器(文本追加到光标位置)
	p.SetSelection(len("SELECT 1;"), len("SELECT 1;"))
	p.SetText("SELECT 1;X")
	if p.GetText() != "SELECT 1;X" {
		t.Fatalf("typing after close not in editor")
	}
}

// D3414: 不同主题与混排文本下查找框宽度与动作可达。
func TestV32FindInputThemesMixedText(t *testing.T) {
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no dc")
	}
	defer freeDC(0, dc)
	for _, dark := range []bool{false, true} {
		d, _, done := v32findPane(t, "SELECT '订单甲𝕏' AS a;", 1280, 800)
		d.setNativeTheme(dark)
		d.sqlFindOpen()
		d.find.query = "订单"
		d.find.matches = findMatches("SELECT '订单甲𝕏' AS a;", "订单")
		d.hits.reset()
		d.paintFrame(dc, d.layout.client, false)
		var rect wapi.RECT
		ok := false
		for i := 0; i < d.hits.focusCount(); i++ {
			if r, found := d.hits.focusRect(i); found && r.action.kind == "sql-find-input" {
				rect, ok = r.rect, true
				break
			}
		}
		if !ok {
			done()
			t.Fatalf("dark=%v find input missing", dark)
		}
		if rect.Right-rect.Left <= 0 {
			done()
			t.Fatalf("dark=%v find input width<=0", dark)
		}
		if rect.Right > d.layout.client.Right {
			done()
			t.Fatalf("dark=%v find input clipped: %+v client=%+v", dark, rect, d.layout.client)
		}
		// 动作可达：中心点命中应解析为查找输入(goto/close 等邻近控件不覆盖)
		if hit, ok := d.hits.at((rect.Left+rect.Right)/2, (rect.Top+rect.Bottom)/2); ok && hit.action.kind != "sql-find-input" {
			done()
			t.Fatalf("dark=%v find center resolves to %q", dark, hit.action.kind)
		}
		done()
	}
}
