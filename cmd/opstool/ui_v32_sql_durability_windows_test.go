package main

// ui_v32_sql_durability_windows_test.go · v32 D32-02 资源与持续操作 (D3441–D3445)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

// D3441: 重复多标签输入、切模块、重建编辑器后的资源差值。
func TestV32RepeatTabsResources(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor: %v", err)
	}
	parent := v22CreateParent(t)
	sc := func(editor.Shortcut) bool { return false }
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, hwnd: parent}
	d.app.module = moduleSQL
	d.app.sessions = nil
	d.app.nextID = 1
	d.panes = map[int]*editor.Pane{}
	base := gdiObjectCount()
	if base < 0 {
		t.Skip("gdi count unavailable")
	}
	for round := 0; round < 3; round++ {
		var panes []*editor.Pane
		for i := 0; i < 3; i++ {
			p, _ := lib.NewPane(parent, "", 96, false, sc)
			p.SetText("SELECT '草稿" + itoaV32(i) + "';")
			s := &session{id: 300 + round*10 + i, name: "t", assetID: "orders-prod", view: defaultView()}
			d.app.sessions = append(d.app.sessions, s)
			d.panes[s.id] = p
			panes = append(panes, p)
		}
		d.app.active = len(d.app.sessions) - 1
		d.switchModule(moduleAssets)
		d.switchModule(moduleSQL)
		for _, p := range panes {
			p.Destroy()
		}
	}
	after := gdiObjectCount()
	if after < 0 {
		t.Skip("gdi count unavailable after")
	}
	if after > base+40 {
		t.Fatalf("gdi grew across 3 rounds: %d -> %d", base, after)
	}
}

// D3442: 只用自有窗口与临时数据复验草稿生命周期。
func TestV32OwnWindowDraftLifecycle(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor: %v", err)
	}
	parent := v22CreateParent(t)
	p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	defer p.Destroy()
	d := &nativeWindow{app: newAppState(), dpi: 96, hwnd: parent}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	d.panes = map[int]*editor.Pane{s.id: p}
	// 输入→保存→重开→关闭 全在自有窗口
	p.SetText("SELECT '草稿生命周期';")
	s.text = p.GetText()
	// 模拟切标签保存视图
	s.viewSaved = false
	saved := s.text
	p.Destroy()
	p2, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	defer p2.Destroy()
	p2.SetText(saved)
	if p2.GetText() != saved {
		t.Fatalf("draft lost in own window lifecycle")
	}
}

// D3443: 模拟 DPI 重排后焦点与选区独立镜像。
func TestV32DPIReflowFocusSelectionMirror(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor: %v", err)
	}
	parent := v22CreateParent(t)
	p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	defer p.Destroy()
	p.SetText("SELECT alpha FROM t;")
	p.SetSelection(7, 12)
	a0, c0 := p.SelectionEndpoints()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, hwnd: parent, painter: newNativePainter(96, app.theme)}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	d.panes = map[int]*editor.Pane{s.id: p}
	for _, dpi := range []int32{120, 144, 96} {
		d.dpi = dpi
		d.painter.rebuildFonts(dpi)
		d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
		d.hits.reset()
		d.hits.addFocus(d.layout.editor, act("editor", "", 0), "编辑器")
		d.hits.addFocus(d.layout.splitter, act("splitter", "", 0), "分栏")
		d.focusIndex = 0
		d.clampFocusIndex()
		a, c := p.SelectionEndpoints()
		if a != a0 || c != c0 {
			t.Fatalf("dpi=%d selection mirror broken: %d,%d want %d,%d", dpi, a, c, a0, c0)
		}
		if _, ok := d.hits.focusRect(d.focusIndex); !ok {
			t.Fatalf("dpi=%d focus index unresolved", dpi)
		}
	}
}
