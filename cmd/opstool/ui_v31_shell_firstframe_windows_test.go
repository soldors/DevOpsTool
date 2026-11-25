package main

// ui_v31_shell_firstframe_windows_test.go · v31 D31-01 客户区与首帧 (D3101–D3105)
//
// D3101 SQL 首屏顶栏/侧栏锚点；D3102 96DPI 1440×900 初始位置；D3103 1000×720 紧凑主操作可达；
// D3104 760 宽最小工作区可达；D3105 冷启动带详情首次布局(临时数据)。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v31Win(dpi int32) *nativeWindow {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	return d
}

// D3101: SQL 首屏顶栏在顶部、侧栏在左、编辑区在侧栏右，均为正矩形。
func TestV31SQLFirstScreenAnchors(t *testing.T) {
	d := v31Win(96)
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1440, Bottom: 900})
	l := d.layout
	if l.topBar.Top != 0 || l.topBar.Bottom <= l.topBar.Top {
		t.Fatalf("topbar anchor wrong: %+v", l.topBar)
	}
	if l.sidebar.Left != 0 || l.sidebar.Right <= l.sidebar.Left {
		t.Fatalf("sidebar anchor wrong: %+v", l.sidebar)
	}
	if l.editor.Left < l.sidebar.Right-1 || l.editor.Right <= l.editor.Left {
		t.Fatalf("editor not right of sidebar: editor=%+v sidebar=%+v", l.editor, l.sidebar)
	}
}

// D3102: 96 DPI 1440×900 初始位置居中且在工作区内。
func TestV31InitialPosition96(t *testing.T) {
	d := v31Win(96)
	area := wapi.RECT{Left: 0, Top: 0, Right: 1920, Bottom: 1040}
	win := d.initialWindowRect(area)
	if win.Left < area.Left || win.Top < area.Top || win.Right > area.Right || win.Bottom > area.Bottom {
		t.Fatalf("initial window escapes: %+v", win)
	}
	cx, acx := (win.Left+win.Right)/2, (area.Left+area.Right)/2
	if cx < acx-2 || cx > acx+2 {
		t.Fatalf("not centered: %d vs %d", cx, acx)
	}
}

// D3103: 1000×720 紧凑布局主操作(编辑区/结果区/分栏)非空在窗内。
func TestV31CompactMainOps(t *testing.T) {
	d := v31Win(96)
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1000, Bottom: 720})
	l := d.layout
	for name, r := range map[string]wapi.RECT{"editor": l.editor, "results": l.results, "split": l.splitter} {
		if r.Right <= r.Left || r.Bottom <= r.Top || r.Left < 0 || r.Right > 1000 || r.Bottom > 720 {
			t.Fatalf("compact %s invalid: %+v", name, r)
		}
	}
}

// D3104: 760 宽最小工作区：编辑区/结果区仍正、分栏在两者间(可达)。
func TestV31MinWidthReachable(t *testing.T) {
	d := v31Win(96)
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 760, Bottom: 560})
	l := d.layout
	if l.editor.Right <= l.editor.Left || l.results.Bottom <= l.results.Top {
		t.Fatalf("760 width degenerate")
	}
	if l.splitter.Top < l.editor.Bottom-1 || l.splitter.Bottom > l.results.Top+1 {
		t.Fatalf("splitter not between at 760")
	}
}

// D3105: 冷启动带详情(inspector 打开)首次布局：主区收窄、inspector 在右侧非空。
func TestV31ColdStartWithDetail(t *testing.T) {
	d := v31Win(96)
	s := d.app.currentSession()
	s.object, s.objectAsset = "sales.orders", "orders-prod"
	d.app.inspector = true
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	l := d.layout
	if !l.inspectorOn || l.inspector.Right <= l.inspector.Left {
		t.Fatalf("inspector not laid out on cold-start-with-detail")
	}
	if l.editor.Right > l.inspector.Left+1 {
		t.Fatalf("main overlaps inspector")
	}
}
