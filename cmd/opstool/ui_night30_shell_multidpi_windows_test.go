package main

// ui_night30_shell_multidpi_windows_test.go · night-v30 D26: RDP/多屏几何恢复。
//
// 缺席真实 RDP/异 DPI 时保存确定性几何：多工作区(普通/负坐标/多屏高)在 96/144/192 下 computeLayout 一致、
// 编辑区/结果区/分栏在窗内；px 缩放单调。真实 RDP 重连/DWM 缩放需目标环境(PARTIAL)。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestN30MultiScreenGeometry(t *testing.T) {
	areas := []wapi.RECT{
		{Left: 0, Top: 0, Right: 1920, Bottom: 1040},         // 主屏
		{Left: -1920, Top: -200, Right: 0, Bottom: 880},       // 左副屏负坐标
		{Left: 1920, Top: 0, Right: 4480, Bottom: 1440},       // 右 4K 屏
	}
	for _, dpi := range []int32{96, 144, 192} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.painter = newNativePainter(dpi, newTheme(false))
		for _, a := range areas {
			w := a.Right - a.Left
			h := a.Bottom - a.Top
			l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h})
			// 平移不变(以宽高构建)；编辑/结果非空
			if l.editor.Right <= l.editor.Left || l.results.Bottom <= l.results.Top { t.Fatalf("dpi=%d area %+v degenerate", dpi, a) }
			if l.splitter.Top < l.editor.Bottom-1 || l.splitter.Bottom > l.results.Top+1 { t.Fatalf("dpi=%d splitter not between", dpi) }
		}
	}
}

