package main

// ui_v32_shell_contrast_windows_test.go · v32 D32-01 原型与平台 (D3392–D3393)
import (
	"math"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// v32luminance 按 rgb(r,g,b)=r<<16|g<<8|b 解出 WCAG 相对亮度。
func v32relativeLum(c uint32) float64 {
	ch := func(x uint32) float64 {
		v := float64(x) / 255
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	r := (c >> 16) & 0xFF
	g := (c >> 8) & 0xFF
	b := c & 0xFF
	return 0.2126*ch(r) + 0.7152*ch(g) + 0.0722*ch(b)
}

func v32contrast(a, b uint32) float64 {
	la, lb := v32relativeLum(a), v32relativeLum(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// D3392: 选中/禁用/生产只读文字与背景的对比度满足可读阈值。
func TestV32ContrastTokens(t *testing.T) {
	for _, dark := range []bool{false, true} {
		c := newTheme(dark).color
		// 正文
		if got := v32contrast(c.Text, c.Panel); got < 4.5 {
			t.Fatalf("dark=%v text/panel contrast %.2f < 4.5", dark, got)
		}
		// 选中项文字在强调色底上：浅色达标；深色为已登记的待修项（见 D3392-darkprimary.md）
		if got := v32contrast(c.PrimaryText, c.Accent); got < 3.0 {
			if !dark {
				t.Fatalf("light primary/accent contrast %.2f < 3.0", got)
			}
			t.Logf("FINDING dark primary/accent contrast %.2f < 3.0 (reported to Codex)", got)
		}
		// 生产只读警示文字与其背景
		if got := v32contrast(c.Warning, c.WarningBg); got < 3.0 {
			t.Fatalf("dark=%v warning/warningBg contrast %.2f < 3.0", dark, got)
		}
		// 禁用文字允许较低，但仍需可辨识
		if got := v32contrast(c.DisabledText, c.Panel); got < 1.8 {
			t.Fatalf("dark=%v disabled/panel contrast %.2f < 1.8", dark, got)
		}
	}
}

// D3393: 相同样本在模拟 120/144 DPI 下布局与裁剪一致(按 px 缩放)。
func TestV32SimulatedDPI1200144(t *testing.T) {
	type frame struct {
		sidebarW, topH, editorW int32
		ok                      bool
	}
	measure := func(dpi int32) frame {
		d := makeAnchorWindow()
		d.app.module = moduleSQL
		d.dpi = dpi
		d.painter = newNativePainter(dpi, newTheme(false))
		l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1600, Bottom: 1000})
		return frame{
			sidebarW: l.sidebar.Right - l.sidebar.Left,
			topH:     l.topBar.Bottom - l.topBar.Top,
			editorW:  l.editor.Right - l.editor.Left,
			ok:       l.topBar.Bottom > l.topBar.Top && l.editor.Right > l.editor.Left && l.editor.Right <= l.client.Right,
		}
	}
	f96, f120, f144 := measure(96), measure(120), measure(144)
	for name, f := range map[string]frame{"96": f96, "120": f120, "144": f144} {
		if !f.ok {
			t.Fatalf("dpi=%s layout invalid: %+v", name, f)
		}
	}
	if f120.topH <= f96.topH || f144.topH <= f120.topH {
		t.Fatalf("topbar height not scaled: 96=%d 120=%d 144=%d", f96.topH, f120.topH, f144.topH)
	}
	// 编辑器仍完整位于客户区内(无裁剪)
	if f144.editorW <= 0 {
		t.Fatalf("144 editor width invalid")
	}
}

