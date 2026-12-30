package main

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/editor"
)

func d24EditorWindow(t *testing.T) *nativeWindow {
	t.Helper()
	parent := v22CreateParent(t)
	lib, err := editor.Load()
	if err != nil {
		t.Fatal(err)
	}
	d := &nativeWindow{hwnd: parent, dpi: 96, app: newAppState(), editorLib: lib, panes: map[int]*editor.Pane{}}
	t.Cleanup(d.releaseAllPanes)
	return d
}

func TestD24FindClosePreservesEditorView(t *testing.T) {
	const first = "SELECT '中文😀';\n"
	text := first + strings.Repeat("SELECT 1;\n", 48) + "SELECT 'needle';\n" + strings.Repeat("SELECT 2;\n", 45)
	start := strings.Index(first, "中")
	end := start + len("中文😀")
	tests := []struct {
		name          string
		anchor, caret int
		change        func(d *nativeWindow, p *editor.Pane) (anchor, caret, top int)
	}{
		{name: "reverse selection and top", anchor: end, caret: start},
		{name: "caret with no selection", anchor: start, caret: start},
		{name: "query becomes unmatched", anchor: end, caret: start, change: func(d *nativeWindow, p *editor.Pane) (int, int, int) {
			d.sqlFindAppend("-absent")
			return end, start, 0
		}},
		{name: "explicit reverse selection on the same hit", anchor: end, caret: start, change: func(d *nativeWindow, p *editor.Pane) (int, int, int) {
			a, c := p.SelectionEndpoints()
			p.SetSelection(c, a)
			return c, a, p.FirstVisibleLine()
		}},
		{name: "document changed with the same hit offsets", anchor: end, caret: start, change: func(d *nativeWindow, p *editor.Pane) (int, int, int) {
			a, c := p.SelectionEndpoints()
			p.SetText(text + "SELECT 3;")
			p.SetSelection(a, c)
			return a, c, p.FirstVisibleLine()
		}},
		{name: "user scroll", anchor: end, caret: start, change: func(d *nativeWindow, p *editor.Pane) (int, int, int) {
			p.SetFirstVisibleLine(20)
			return end, start, p.FirstVisibleLine()
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := d24EditorWindow(t)
			s := d.app.currentSession()
			s.text = text
			d.activateSession(0)
			pane := d.panes[s.id]
			if pane == nil {
				t.Fatal("missing editor")
			}
			pane.SetSelection(tt.anchor, tt.caret)
			pane.SetFirstVisibleLine(0)
			d.sqlFindOpen()
			d.sqlFindAppend("needle")
			if d.sqlFindStatus() != "1/1" || pane.FirstVisibleLine() == 0 {
				t.Fatal("search did not navigate to the distant match")
			}
			anchor, caret, top := tt.anchor, tt.caret, 0
			if tt.change != nil {
				anchor, caret, top = tt.change(d, pane)
			}
			if !d.onKeyDown(vkEscape) || d.find.open {
				t.Fatal("Esc did not close the find bar")
			}
			if a, c := pane.SelectionEndpoints(); a != anchor || c != caret {
				t.Errorf("selection anchor/caret = %d/%d, want %d/%d", a, c, anchor, caret)
			}
			if got := pane.FirstVisibleLine(); got != top {
				t.Errorf("first visible line = %d, want %d", got, top)
			}
		})
	}
}

func TestD24ObjectInspectorReturnsFocusToPaintedTree(t *testing.T) {
	t.Skip("旧 SQL 右侧属性抽屉已移除；其焦点回归不再适用")
	tests := []struct {
		name                string
		live, hidden, enter bool
		want                action
	}{
		{name: "demo object via Esc", want: act2("object", "orders-prod", "sales.orders")},
		{name: "filtered object via Enter", hidden: true, enter: true, want: act("sql-obj-search", "", 0)},
		{name: "live relation by stable identity", live: true, want: action{kind: "catalog-item", a: "orders-prod", b: "sales.orders", n: 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := makeAnchorWindow()
			t.Cleanup(func() { p17ReleaseWindowGDI(d) })
			d.paintHover = &d.windowHover
			d.app.inspector = true
			s := d.app.currentSession()
			s.browse, s.objectAsset, s.object = "orders-prod", "orders-prod", "sales.orders"
			s.assetID, s.runID = "inventory-staging", "keep-current-run"
			if tt.live {
				d.live = &liveWorkbench{}
				s.catalog.req.Kind = browse.KindRelations
				s.catalog.result = &browse.BrowseResult{Kind: browse.KindRelations,
					Relations: []core.RelationInfo{{Name: "other"}, {Name: s.object}}}
			}
			if tt.hidden {
				d.app.sidebarFilter = "nonexistent"
			}
			frame := wapi.RECT{Right: 1280, Bottom: 800}
			d.paintFrame(0, frame, false)
			key := uintptr(vkEscape)
			if tt.enter {
				key = vkReturn
				for i := 0; i < d.hits.focusCount(); i++ {
					r, _ := d.hits.focusRect(i)
					if r.action.kind == "inspector" {
						d.focusIndex = i
						break
					}
				}
			}
			if !d.onKeyDown(key) || d.app.inspector {
				t.Fatal("inspector close was not handled")
			}
			d.paintFrame(0, frame, false)
			if tt.live {
				tt.want.catalog = s.catalogRowScope()
			}
			if focus, ok := d.hits.focusRect(d.focusIndex); !ok || focus.action != tt.want {
				t.Fatalf("painted focus = %+v, want %+v", focus.action, tt.want)
			}
			if s.assetID != "inventory-staging" || s.runID != "keep-current-run" {
				t.Fatalf("closing the inspector changed execution state: %s %s", s.assetID, s.runID)
			}
		})
	}
}
