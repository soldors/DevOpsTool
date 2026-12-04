package editor

// colorref_test.go · 验证 internal/editor 脱离 xcgui/xc 后的配色转换与原值完全一致。
//
// 改造前所有配色都走 xc.RGB(r,g,b)，其语义为 Win32 COLORREF：
//
//	value = uint32(r) | uint32(g)<<8 | uint32(b)<<16   // 0x00BBGGRR
//
// 现在由本地 rgb() 以纯位运算实现，本文件锁定"逐位相同"这一契约。

import (
	"os"
	"strings"
	"testing"
)

// TestColorRefPackingMatchesXcRGB 逐值比对历史 xc.RGB 的输出。
func TestColorRefPackingMatchesXcRGB(t *testing.T) {
	cases := []struct{ r, g, b byte }{
		{0x00, 0x00, 0x00},
		{0xFF, 0xFF, 0xFF},
		{0x9A, 0xA3, 0xB2}, // 浅色失焦选区底
		{0x3A, 0x46, 0x5C}, // 深色失焦选区底
		{0xD4, 0x45, 0x38}, // 括号不匹配红
		{0x1E, 0x3A, 0x5F},
		{0xDB, 0xEA, 0xFE},
		{0x12, 0x34, 0x56},
	}
	for _, c := range cases {
		// 历史实现（xcgui v1.4.3 xc.RGB）的等价表达式。
		want := uint32(c.r) | uint32(c.g)<<8 | uint32(c.b)<<16
		if got := rgb(c.r, c.g, c.b); got != want {
			t.Fatalf("rgb(%#x,%#x,%#x)=%#08x want %#08x", c.r, c.g, c.b, got, want)
		}
		// Win32 语义自检：R 在最低字节、B 在最高字节。
		if got := rgb(0x11, 0x22, 0x33); got != 0x00332211 {
			t.Fatalf("colorref byte order broken: %#08x", got)
		}
	}
}

// TestToColorRefDropsAlpha 保证 0xAARRGGBB 输入被剥掉 Alpha 且 RGB 位序正确。
func TestToColorRefDropsAlpha(t *testing.T) {
	cases := []struct {
		in   uint32
		want uintptr
	}{
		{0xFF1E3A5F, 0x005F3A1E}, // 深色选区底
		{0xFFDBEAFE, 0x00FEEADB}, // 浅色选区底
		{0x00123456, 0x00563412}, // 无 Alpha
		{0x80FFFFFF, 0x00FFFFFF}, // 半透明白 → 纯白
		{0x00000000, 0x00000000},
	}
	for _, c := range cases {
		if got := toColorRef(c.in); got != c.want {
			t.Fatalf("toColorRef(%#08x)=%#x want %#x", c.in, got, c.want)
		}
	}
	// 与 rgb() 组合必须自洽。
	if toColorRef(0xFF9AA3B2) != uintptr(rgb(0x9A, 0xA3, 0xB2)) {
		t.Fatal("toColorRef/rgb disagree on the same colour")
	}
}

// TestEditorPackageHasNoXcDependency 锁定"不再依赖 xcgui/xc"这一架构约束。
func TestEditorPackageHasNoXcDependency(t *testing.T) {
	raw, err := os.ReadFile("editor_windows.go")
	if err != nil {
		t.Skipf("source not readable: %v", err)
	}
	src := string(raw)
	if strings.Contains(src, `"github.com/twgh/xcgui/xc"`) {
		t.Fatal("internal/editor must not import github.com/twgh/xcgui/xc")
	}
	if strings.Contains(src, "xc.RGB(") {
		t.Fatal("internal/editor must not call xc.RGB; use the local rgb() helper")
	}
	if !strings.Contains(src, "func rgb(r, g, b byte) uint32") {
		t.Fatal("local rgb() helper is missing")
	}
	// Win32 绑定仍保留（任务要求：不替换生产路径的 wapi 绑定）。
	if !strings.Contains(src, `"github.com/twgh/xcgui/wapi"`) {
		t.Fatal("wapi binding must stay in place")
	}
}
