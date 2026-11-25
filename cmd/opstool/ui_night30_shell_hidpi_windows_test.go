package main

// ui_night30_shell_hidpi_windows_test.go · night-v30 D51: 高缩放窗口封顶。
//
// 150%/200%(DPI 144/192) 小工作区：initialWindowRect 整体在工作区内(封顶可见)、非退化；拖动边界由工作区夹取。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestN30HighZoomClamp(t *testing.T) {
	for _, dpi := range []int32{144, 192} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.painter = newNativePainter(dpi, newTheme(false))
		area := wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 720} // 1080p@150/200% 逻辑工作区
		win := d.initialWindowRect(area)
		if win.Left < area.Left || win.Top < area.Top || win.Right > area.Right || win.Bottom > area.Bottom {
			t.Fatalf("dpi=%d high-zoom window escapes work area: %+v", dpi, win)
		}
		if win.Right <= win.Left || win.Bottom <= win.Top { t.Fatalf("dpi=%d degenerate", dpi) }
		// 布局在窗内
		l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: win.Right - win.Left, Bottom: win.Bottom - win.Top})
		if l.editor.Right <= l.editor.Left { t.Fatalf("dpi=%d editor degenerate in clamped window", dpi) }
	}
}
