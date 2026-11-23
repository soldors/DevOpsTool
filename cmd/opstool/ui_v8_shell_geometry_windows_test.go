package main

// V801 · 窗口外壳与跨 DPI 绘制几何回归（居中/负坐标/超尺寸夹紧/单次换算）。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func rect(l, t, r, b int32) wapi.RECT { return wapi.RECT{Left: l, Top: t, Right: r, Bottom: b} }

func TestV801CenterInNormalArea(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	area := rect(0, 0, 1920, 1040) // 底部任务栏占用后工作区
	win := d.initialWindowRect(area)
	// 居中：左右/上下边距相等（允许 1px 取整）。
	if (win.Left-area.Left)-(area.Right-win.Right) > 1 || (area.Right-win.Right)-(win.Left-area.Left) > 1 {
		t.Fatalf("not centered horizontally: %+v in %+v", win, area)
	}
	// 完全落在工作区内。
	if win.Left < area.Left || win.Top < area.Top || win.Right > area.Right || win.Bottom > area.Bottom {
		t.Fatalf("window escapes work area: %+v in %+v", win, area)
	}
}

func TestV801CenterInNegativeCoordArea(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	// 左侧副屏：负坐标工作区。
	area := rect(-1920, -200, 0, 880)
	win := d.initialWindowRect(area)
	if win.Left < area.Left || win.Right > area.Right || win.Top < area.Top || win.Bottom > area.Bottom {
		t.Fatalf("window escapes negative work area: %+v in %+v", win, area)
	}
	// 中心点落在工作区中心附近。
	cx := (win.Left + win.Right) / 2
	acx := (area.Left + area.Right) / 2
	if diff := cx - acx; diff < -2 || diff > 2 {
		t.Fatalf("center x %d != area center %d", cx, acx)
	}
}

func TestV801OversizeClampedVisible(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	// 小工作区 + 请求超大尺寸：窗口必须整体可见（被夹到工作区内）。
	d.startSize = "3000x2000"
	area := rect(0, 0, 1024, 700)
	win := d.initialWindowRect(area)
	if win.Right > area.Right || win.Bottom > area.Bottom || win.Left < area.Left || win.Top < area.Top {
		t.Fatalf("oversize window not clamped: %+v in %+v", win, area)
	}
}

func TestV801SingleDpiConversion(t *testing.T) {
	// 同一逻辑尺寸按 round(logical*DPI/96) 换算，受物理上限（1700×1000）夹紧，且不越界。
	for _, dpi := range []int32{96, 120, 144} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		area := rect(0, 0, int32(3840*dpi/96), int32(2200*dpi/96))
		win := d.initialWindowRect(area)
		wantW := d.px(1280)
		if maxW := min(1700, 3840*dpi/96-d.px(16)); int32(wantW) > maxW {
			wantW = maxW
		}
		if win.Right-win.Left != int32(wantW) {
			t.Fatalf("dpi=%d width=%d want %d", dpi, win.Right-win.Left, wantW)
		}
		// 不越界。
		if win.Left < area.Left || win.Top < area.Top || win.Right > area.Right || win.Bottom > area.Bottom {
			t.Fatalf("dpi=%d escapes area", dpi)
		}
	}
}
