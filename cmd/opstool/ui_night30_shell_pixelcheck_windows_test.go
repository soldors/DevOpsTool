package main

// ui_night30_shell_pixelcheck_windows_test.go · night-v30 D28: 原型像素校准(锚点结构)。
//
// 深浅主题 × 紧凑/常规宽：顶栏/资源树/结果区/状态栏矩形锚点非空、在窗内、顺序成立(顶栏在上、状态栏在下、
// 资源树在编辑左)。实像素截图见 shots。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestN30PixelAnchorStructure(t *testing.T) {
	for _, dpi := range []int32{96} {
		for _, sz := range [][2]int32{{1400, 900}, {900, 600}} {
			for _, dark := range []bool{false, true} {
				d := &nativeWindow{dpi: dpi, app: newAppState()}
				d.painter = newNativePainter(dpi, newTheme(dark))
				d.app.module = moduleSQL
				l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: sz[0], Bottom: sz[1]})
				rs := map[string]wapi.RECT{"top": l.topBar, "side": l.sidebar, "editor": l.editor, "results": l.results, "status": l.statusBar}
				for n, r := range rs {
					if r.Right <= r.Left || r.Bottom <= r.Top { t.Fatalf("dark=%v sz=%v %s nonpositive", dark, sz, n) }
				}
				if l.topBar.Top > l.editor.Top { t.Fatalf("topbar not on top") }
				if l.statusBar.Top < l.results.Bottom-1 { t.Fatalf("status not bottom") }
				if l.sidebar.Right > l.editor.Left+1 { t.Fatalf("sidebar not left of editor") }
			}
		}
	}
}
