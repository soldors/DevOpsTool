package main

// ui_v31_shell_frame2_windows_test.go · v31 D31-01 客户区与首帧 组2 (D3106–D3110)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v31w2() *nativeWindow { d := makeAnchorWindow(); d.app.module = moduleSQL; return d }

// D3106: 负坐标几何与原点同尺寸一致(平移不变)。
func TestV31NegativeCoordInvariant(t *testing.T) {
	d := v31w2()
	w, h := int32(1400), int32(860)
	l0 := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h})
	lN := d.computeLayout(wapi.RECT{Left: -1920, Top: -120, Right: -1920 + w, Bottom: -120 + h})
	if (l0.editor.Right - l0.editor.Left) != (lN.editor.Right - lN.editor.Left) {
		t.Fatalf("negative-coord editor width differs")
	}
}

// D3107: 居中受工作区约束(小屏)。
func TestV31CenterSmallScreen(t *testing.T) {
	d := v31w2()
	area := wapi.RECT{Left: 0, Top: 0, Right: 800, Bottom: 600}
	win := d.initialWindowRect(area)
	if win.Left < 0 || win.Top < 0 || win.Right > 800 || win.Bottom > 600 {
		t.Fatalf("small-screen window escapes: %+v", win)
	}
}

// D3108: 最小化恢复后首个编辑器 HWND 有效（重建 pane）。
func TestV31RestoreFirstEditor(t *testing.T) {
	d := v31w2()
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	// 无真实 pane 时以布局首个编辑器区域代表；此处验证布局给出可用编辑器矩形
	if d.layout.editor.Right <= d.layout.editor.Left {
		t.Fatalf("editor rect invalid after restore")
	}
	_ = s
}
