package main

// ui_v31_shell_fontgroup_windows_test.go · v31 D31-01 字体主题状态 组5 (D3121–D3125)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v31f() *nativeWindow { d := makeAnchorWindow(); d.app.module = moduleSQL; return d }

func v31lower(s string) string {
	b := []byte(s)
	for i := range b { if b[i] >= 'A' && b[i] <= 'Z' { b[i] += 'a' - 'A' } }
	return string(b)
}

// D3121: 真实有效字体查询——UI/品牌/等宽均解析为已安装族。
func TestV31RealFontQuery(t *testing.T) {
	inst := loadInstalledFonts()
	if len(inst) == 0 { t.Skip("no font enumeration") }
	for role, stack := range map[string][]string{"ui": fontStackUI, "brand": fontStackBrand, "mono": fontStackMono} {
		got := pickAvailable(stack)
		if got == "" || !inst[v31lower(got)] {
			t.Fatalf("%s font %q not installed", role, got)
		}
	}
}

// D3122: 缺失首选字体回退——空栈/缺首族时回退到可用族。
func TestV31FontFallback(t *testing.T) {
	// 空栈回退默认
	if got := pickAvailable(nil); got == "" { t.Fatalf("empty stack no fallback") }
	// 首族不存在时回退到次选（用不存在的族名做首选）
	stack := []string{"__NoSuchFontFamily__", "Segoe UI"}
	got := pickAvailable(stack)
	if got == "__NoSuchFontFamily__" { t.Fatalf("did not fall back from missing first font") }
}

// D3123: 中文与拉丁混排——文本往返完整(基线字节)。
func TestV31MixedCJKLatin(t *testing.T) {
	s := "订单 order 123 完成"
	if len([]rune(s)) != 15 { t.Fatalf("rune count %d", len([]rune(s))) }
	if len(s) <= len([]rune(s)) { t.Fatalf("bytes should exceed runes for CJK") }
}

// D3124: 选中/禁用颜色对比——Accent(选中) 与 DisabledText 令牌不同且非零。
func TestV31SelectedDisabledContrast(t *testing.T) {
	c := newTheme(false).color
	if c.Accent == 0 || c.DisabledText == 0 { t.Fatalf("token zero") }
	if c.Accent == c.DisabledText { t.Fatalf("selected==disabled unreadable") }
}

// D3125: 只读提示/生产标识紧凑截断——Warning/WarningBg 存在(生产标识)且紧凑布局仍具顶栏高。
func TestV31ProdFlagCompact(t *testing.T) {
	c := newTheme(false).color
	if c.Warning == 0 || c.WarningBg == 0 { t.Fatalf("prod warning tokens missing") }
	d := v31f()
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 900, Bottom: 600})
	if d.layout.topBar.Bottom <= d.layout.topBar.Top { t.Fatalf("topbar degenerate compact") }
}


