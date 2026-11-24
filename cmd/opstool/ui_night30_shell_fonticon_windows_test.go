package main

// ui_night30_shell_fonticon_windows_test.go · night-v30 D12: 字体回退与关键图标。
//
// UI 字体栈中文优先(YaHei)、brand(Segoe/YaHei)、mono(Consolas) 且 pickAvailable 只选已安装族；图标等价
// 居中正方形在 24 网格边界内(96/120/144)。实像素裁剪对照见 shots 96/120/144。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func n30lower(s string) string {
	b := []byte(s)
	for i := range b { if b[i] >= 'A' && b[i] <= 'Z' { b[i] += 'a' - 'A' } }
	return string(b)
}

func TestN30FontStacks(t *testing.T) {
	inst := loadInstalledFonts()
	if len(inst) == 0 { t.Skip("no font enumeration") }
	for role, stack := range map[string][]string{"ui": fontStackUI, "brand": fontStackBrand, "mono": fontStackMono} {
		got := pickAvailable(stack)
		if got == "" || !inst[n30lower(got)] {
			t.Fatalf("%s font %q not installed", role, got)
		}
	}
	// UI 栈含 CJK
	has := false
	for _, n := range fontStackUI { if byteIdxN30(n, "YaHei") >= 0 { has = true } }
	if !has { t.Fatalf("UI stack lacks CJK YaHei") }
}

func TestN30IconBounds(t *testing.T) {
	old := gDPI
	defer func() { gDPI = old }()
	for _, dpi := range []int32{96, 120, 144} {
		gDPI = dpi
		for _, r := range []wapi.RECT{{Left: 10, Top: 10, Right: 34, Bottom: 34}, {Left: 0, Top: 0, Right: 40, Bottom: 24}} {
			var p nativePainter
			ic := newIcon(p, r)
			if ic.x(0) < r.Left-1 || ic.y(0) < r.Top-1 || ic.x(24) > r.Right+1 || ic.y(24) > r.Bottom+1 {
				t.Fatalf("dpi=%d icon grid out of rect %+v", dpi, r)
			}
		}
	}
}
