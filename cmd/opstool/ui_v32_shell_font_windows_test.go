package main

// ui_v32_shell_font_windows_test.go · v32 D32-01 字体选择与排版 (D3371–D3375)
import (
	"testing"
	"unicode/utf8"

	"github.com/twgh/xcgui/wapi"
)

func v32lower(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

// D3371: 查询实际 UI/品牌/等宽字体，记录请求栈与实际生效族。
func TestV32ActualFontFamilies(t *testing.T) {
	inst := loadInstalledFonts()
	if len(inst) == 0 {
		t.Skip("no font enumeration")
	}
	for role, stack := range map[string][]string{"ui": fontStackUI, "brand": fontStackBrand, "mono": fontStackMono} {
		got := pickAvailable(stack)
		if got == "" {
			t.Fatalf("%s resolved empty", role)
		}
		if !inst[v32lower(got)] {
			t.Fatalf("%s resolved to non-installed %q", role, got)
		}
		t.Logf("role=%s requested=%v effective=%q", role, stack, got)
	}
}

// D3372: 缺失首选 / 空栈 / 全缺失 三种兜底。
func TestV32FontFallbackMatrix(t *testing.T) {
	// 缺失首选 → 次选(Segoe UI)可用
	first := "__NoSuchFirstFamily__"
	got := pickAvailable([]string{first, "Segoe UI"})
	if got == first || got == "" {
		t.Fatalf("missing-first fallback wrong: %q", got)
	}
	// 空栈 → 默认族(修后不再 panic)
	if got := pickAvailable(nil); got == "" {
		t.Fatalf("empty stack no default")
	}
	// 全缺失 → 末位返回(不 panic)
	if got := pickAvailable([]string{"__NoSuchA__", "__NoSuchB__"}); got == "" {
		t.Fatalf("all-missing returned empty")
	}
}

// D3373: 内存 GDI 绘制 CJK/拉丁/补充平面并测量文本宽度(基线)。
func TestV32TextMeasurement(t *testing.T) {
	d := makeAnchorWindow()
	dc, _, _ := createCompatibleDC.Call(0)
	if dc == 0 {
		t.Skip("no dc")
	}
	defer deleteDC.Call(dc)
	// 选择 UI 字体
	font := d.painter.text
	if font == 0 {
		t.Skip("no ui font")
	}
	cases := []struct{ name, s string }{
		{"latin", "SELECT 1"},
		{"cjk", "订单甲"},
		{"supplementary", "𝕏😀"},
		{"mixed", "订单 order 𝕏"},
	}
	for _, c := range cases {
		w := textWidth(dc, font, c.s)
		if w <= 0 {
			t.Fatalf("%s width=%d (empty glyph?)", c.name, w)
		}
		if c.name != "latin" && !utf8.ValidString(c.s) {
			t.Fatalf("%s invalid utf8", c.name)
		}
		t.Logf("%s %q width=%d", c.name, c.s, w)
	}
	// CJK 宽度应显著大于等长拉丁(全角)
	if textWidth(dc, font, "订单甲") <= textWidth(dc, font, "abc") {
		t.Fatalf("CJK width not wider than latin")
	}
}

// D3374: 紧凑页消息区与徽标区域长名称省略边界(可用宽度>0 且小于全长需求)。
func TestV32CompactBadgeEllipsis(t *testing.T) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 900, Bottom: 600})
	if !d.layout.compact {
		t.Fatalf("900px not compact")
	}
	dc, _, _ := createCompatibleDC.Call(0)
	if dc == 0 {
		t.Skip("no dc")
	}
	defer deleteDC.Call(dc)
	longName := "生产订单数据库-华东集群-主实例-超长中文名称用于省略验证"
	avail := d.layout.sidebar.Right - d.layout.sidebar.Left - d.px(24)
	need := textWidth(dc, d.painter.text, longName)
	if avail <= 0 {
		t.Fatalf("badge area width<=0")
	}
	if need <= avail {
		t.Fatalf("long name unexpectedly fits (%d<=%d) - ellipsis boundary not exercised", need, avail)
	}
	t.Logf("compact badge avail=%d need=%d => ellipsis required", avail, need)
}

// D3375: 96/120/144/192 逻辑换算后布局与文字测量单调。
func TestV32ScaledLayoutAndText(t *testing.T) {
	prevText := int32(-1)
	for _, dpi := range []int32{96, 120, 144, 192} {
		d := makeAnchorWindow()
		d.app.module = moduleSQL
		d.dpi = dpi
		d.painter = newNativePainter(dpi, newTheme(false))
		l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
		sideW := l.sidebar.Right - l.sidebar.Left
		if sideW <= 0 {
			t.Fatalf("dpi=%d sidebar width<=0", dpi)
		}
		// 侧栏宽 = px(compact?sidebarCompact:sidebarDefault)；固定物理窗口下高 DPI 会切紧凑档，
		// 因此断言实际档位而非跨档单调。
		want := d.px(sidebarDefault)
		if l.compact {
			want = d.px(sidebarCompact)
		}
		if sideW != want {
			t.Fatalf("dpi=%d sidebar width=%d want %d (compact=%v)", dpi, sideW, want, l.compact)
		}
		dc, _, _ := createCompatibleDC.Call(0)
		if dc != 0 {
			w := textWidth(dc, d.painter.text, "订单")
			deleteDC.Call(dc)
			if w > 0 {
				if prevText > 0 && w < prevText {
					t.Fatalf("dpi=%d text width not monotonic", dpi)
				}
				prevText = w
			}
		}
	}
}



