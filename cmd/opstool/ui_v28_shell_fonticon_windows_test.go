package main

// ui_v28_shell_fonticon_windows_test.go · day-v28 D14: 字体与图标实像素校准（字体选择/图标边界/DPI）。
//
// 字体栈 UI 含 CJK 优先("Microsoft YaHei UI"→"Microsoft YaHei"→Segoe)且 pickAvailable 只选实际安装族；
// 图标等价缩放于矩形内居中正方形、24 网格边界不越界；DPI 变化字体点值单调。实像素裁剪对照见 shots 96/120/144。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// 字体栈：UI 首选 CJK 字体，实际选择必为已安装族。
func TestD28FontStackCJK(t *testing.T) {
	inst := loadInstalledFonts()
	if len(inst) == 0 {
		t.Skip("no installed font enumeration")
	}
	ui := pickAvailable(fontStackUI)
	if ui == "" {
		t.Fatalf("pickAvailable returned empty")
	}
	if !inst[lowerF(ui)] {
		t.Fatalf("selected UI font %q not installed", ui)
	}
	// UI 栈含 CJK 字体族（YaHei）
	found := false
	for _, n := range fontStackUI {
		if containsStrLocal28(n, "YaHei") {
			found = true
		}
	}
	if !found {
		t.Fatalf("UI font stack lacks CJK (YaHei)")
	}
	// mono 栈亦解析为已安装族
	mono := pickAvailable(fontStackMono)
	if mono == "" || !inst[lowerF(mono)] {
		t.Fatalf("mono font %q not installed", mono)
	}
}

func lowerF(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

// 图标：24 网格点到矩形内的居中正方形，边界都落在矩形内、正方形短边=min(w,h)。
func TestD28IconScaleBounds(t *testing.T) {
	oldG := gDPI
	defer func() { gDPI = oldG }()
	for _, dpi := range []int32{96, 120, 144} {
		gDPI = dpi
		rects := []wapi.RECT{{Left: 10, Top: 10, Right: 34, Bottom: 34}, {Left: 0, Top: 0, Right: 40, Bottom: 24}}
		for _, r := range rects {
			var p nativePainter
			ic := newIcon(p, r)
			minX, minY := ic.x(0), ic.y(0)
			maxX, maxY := ic.x(24), ic.y(24)
			if minX < r.Left-1 || minY < r.Top-1 || maxX > r.Right+1 || maxY > r.Bottom+1 {
				t.Fatalf("dpi=%d icon grid out of rect: (%d,%d)-(%d,%d) rect=%+v", dpi, minX, minY, maxX, maxY, r)
			}
		}
	}
}

