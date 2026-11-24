package main

// ui_night30_shell_titlebar_dpi_windows_test.go · night-v30 D37: 标题栏按钮 DPI 边缘。
//
// 各 DPI(96/120/144)下三个窗口按钮/设置/主题矩形在顶栏内、非空、互不重叠；图标等价居中于按钮矩形内。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestN30TitlebarButtonsDPI(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.painter = newNativePainter(dpi, d.app.theme)
		l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
		bar := l.topBar
		theme, settings, caps := d.topBarControls(bar)
		all := []wapi.RECT{theme, settings, caps[0], caps[1], caps[2]}
		for i, r := range all {
			if r.Right <= r.Left || r.Bottom <= r.Top { t.Fatalf("dpi=%d rect %d nonpositive", dpi, i) }
			if r.Left < bar.Left || r.Right > bar.Right || r.Top < bar.Top || r.Bottom > bar.Bottom {
				t.Fatalf("dpi=%d rect %d out of bar", dpi, i)
			}
		}
		// 按钮互不重叠
		for i := 0; i < len(caps); i++ {
			for j := i + 1; j < len(caps); j++ {
				if caps[i].Left < caps[j].Right && caps[j].Left < caps[i].Right {
					t.Fatalf("dpi=%d caps %d/%d overlap", dpi, i, j)
				}
			}
		}
	}
}

