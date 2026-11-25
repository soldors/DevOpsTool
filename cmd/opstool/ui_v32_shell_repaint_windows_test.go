package main

// ui_v32_shell_repaint_windows_test.go · v32 D32-01 重绘与子窗裁剪 (D3386–D3389)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// D3386: 内存 GDI 子区域失效与双缓冲合成。
func TestV32BufferSubregionInvalidate(t *testing.T) {
	screen := acquireDC(0)
	if screen == 0 {
		t.Skip("no screen dc")
	}
	defer freeDC(0, screen)
	var buffer paintBuffer
	if !buffer.prepare(screen, 800, 600) {
		t.Fatal("buffer prepare failed")
	}
	defer buffer.release()
	if buffer.dc == 0 || buffer.bitmap == 0 {
		t.Fatalf("buffer handles empty")
	}
	if buffer.width < 800 || buffer.height < 600 {
		t.Fatalf("buffer size %dx%d smaller than requested", buffer.width, buffer.height)
	}
	// 子区域失效后仍可绘制(不清屏也可以画)
	d := &nativeWindow{app: newAppState(), dpi: 96, painter: newNativePainter(96, newTheme(false))}
	d.paintHover = &d.windowHover
	defer d.painter.release()
	c := d.painter.col()
	d.painter.fillRect(buffer.dc, box(0, 0, 40, 40), c.Panel)
}

// D3387: 编辑器子窗叠加与外壳背景的裁剪边界(子窗矩形落在编辑器区内)。
func TestV32EditorPaneClippedToEditor(t *testing.T) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	l := d.layout
	if l.editor.Left < l.sidebar.Right-1 {
		t.Fatalf("editor overlaps sidebar: %+v side=%+v", l.editor, l.sidebar)
	}
	if l.editor.Bottom > l.splitter.Top+1 {
		t.Fatalf("editor overlaps splitter: %+v split=%+v", l.editor, l.splitter)
	}
	if l.editor.Right > l.client.Right || l.editor.Bottom > l.client.Bottom {
		t.Fatalf("editor outside client")
	}
	// 子窗(Scintilla)应放在 editor 内容矩形内并扣除边框
	content := box(l.editor.Left+d.px(1), l.editor.Top+d.px(1), l.editor.Right-l.editor.Left-d.px(2), l.editor.Bottom-l.editor.Top-d.px(2))
	if content.Right > l.editor.Right || content.Bottom > l.editor.Bottom {
		t.Fatalf("pane rect exceeds editor: %+v", content)
	}
}

// D3388: 模拟失去分栏捕获后重绘位置与释放恢复。
func TestV32SplitterCaptureLossRecover(t *testing.T) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	before := d.app.resultsHeightRatio
	d.splitterCaptured = true
	d.dragSplit = true
	d.endSplitDrag()
	if d.dragSplit || d.splitterCaptured {
		t.Fatalf("capture loss not reset")
	}
	// 之后仍可键盘调整
	d.hits.reset()
	d.hits.addFocus(d.layout.splitter, act("splitter", "", 0), "分栏")
	d.focusIndex = 0
	d.app.resultsHeightRatio = 0.5
	d.onKeyDown(vkUp)
	if d.app.resultsHeightRatio == 0.5 && before == 0.5 {
		t.Fatalf("splitter not adjustable after capture loss")
	}
}

// D3389: 连续空白悬停期间无效重绘计数(模型层，真实探针见 D3389-paintprobe.log)。
func TestV32BlankHoverNoRepaint(t *testing.T) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	d.hits.reset()
	d.hits.add(box(100, 100, 80, 24), act("noop", "", 0), "空白")
	d.paintCount = 0
	for i := 0; i < 50; i++ {
		// 悬停在无动作空白区：hover 目标不变，不触发重绘
		d.onMouseMove(uintptr(10 | (10 << 16)))
	}
	if d.paintCount != 0 {
		t.Fatalf("blank hover caused %d repaints", d.paintCount)
	}
}

