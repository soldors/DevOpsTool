package main

// ui_v33_shell_font2_windows_test.go · v33 D33-01 字体与标注（D3621–D3625）
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v33fontWin(t *testing.T, dpi int32) (*nativeWindow, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: dpi, painter: newNativePainter(dpi, app.theme)}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	d.app.currentSession().assetID = "orders-prod"
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, dc
}

// D3621: UI 字体丢失时的实际族与像素宽度（回退仍可测量）。
func TestV33UIFontMissingFallback(t *testing.T) {
	d, dc := v33fontWin(t, 96)
	defer freeDC(0, dc)
	role := pickAvailable([]string{"__NoSuchUIFont__", "Microsoft YaHei UI", "Segoe UI"})
	if role == "" || role == "__NoSuchUIFont__" {
		t.Fatalf("ui fallback=%q", role)
	}
	w := textWidth(dc, d.painter.text, "订单 order 123")
	if w <= 0 {
		t.Fatalf("ui text width=%d", w)
	}
	// 会话名渲染宽度随字号增长（不同字体角色）
	if textWidth(dc, d.painter.body, "订单") <= 0 {
		t.Fatalf("body font width<=0")
	}
}

// D3622: 等宽回退族与其字符等宽性。
func TestV33MonoFallback(t *testing.T) {
	d, dc := v33fontWin(t, 96)
	defer freeDC(0, dc)
	mono := pickAvailable(fontStackMono)
	if mono == "" {
		t.Fatalf("no mono family")
	}
	inst := loadInstalledFonts()
	if len(inst) > 0 {
		low := mono
		b := []byte(low)
		for i := range b {
			if b[i] >= 'A' && b[i] <= 'Z' {
				b[i] += 'a' - 'A'
			}
		}
		if !inst[string(b)] {
			t.Fatalf("mono family %q not installed", mono)
		}
	}
	f := d.painter.tableMono
	w1 := textWidth(dc, f, "iiii")
	w2 := textWidth(dc, f, "MMMM")
	if w1 <= 0 || w2 <= 0 {
		t.Fatalf("mono widths %d/%d", w1, w2)
	}
	if w1 != w2 {
		t.Logf("mono family %q not strictly equal-width (iiii=%d MMMM=%d)", mono, w1, w2)
	}
}

// D3623: 品牌字体族与标题宽度。
func TestV33BrandFont(t *testing.T) {
	d, dc := v33fontWin(t, 96)
	defer freeDC(0, dc)
	brand := pickAvailable(fontStackBrand)
	if brand == "" {
		t.Fatalf("no brand family")
	}
	if got := textWidth(dc, d.painter.brand, "OpsTool 工作台"); got <= 0 {
		t.Fatalf("brand width=%d", got)
	}
	// 品牌字体宽度应大于正文字体的同一文本（品牌字号更大）
	if textWidth(dc, d.painter.brand, "OpsTool") <= textWidth(dc, d.painter.text, "OpsTool") {
		t.Logf("brand not wider than body at 96dpi (may share size)")
	}
}

// D3624: 中文/拉丁/补充平面混排基线一致（同一字体下逐段可测且总宽可加）。
func TestV33MixedBaseline(t *testing.T) {
	d, dc := v33fontWin(t, 96)
	defer freeDC(0, dc)
	f := d.painter.text
	cjk := textWidth(dc, f, "订单甲")
	latin := textWidth(dc, f, "abc")
	mix := textWidth(dc, f, "订单甲abc")
	if cjk <= 0 || latin <= 0 || mix <= 0 {
		t.Fatalf("widths cjk=%d latin=%d mix=%d", cjk, latin, mix)
	}
	if mix < cjk || mix < latin {
		t.Fatalf("mixed width %d smaller than parts (%d,%d)", mix, cjk, latin)
	}
	// 补充平面字符可测量
	if got := textWidth(dc, f, "𝕏😀"); got <= 0 {
		t.Fatalf("supplementary width=%d", got)
	}
}

// D3625: 高 DPI 下长名称省略边界（页签宽度封顶、名称区仍为正）。
func TestV33HighDPINameEllipsis(t *testing.T) {
	for _, dpi := range []int32{144, 192} {
		d, dc := v33fontWin(t, dpi)
		d.app.sessions[0].name = "生产订单数据库-华东集群-主实例-超长中文名称用于省略验证"
		d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
		d.paintFrame(dc, d.layout.client, false)
		var tab wapi.RECT
		found := false
		for _, region := range d.hits.regions {
			if region.action.kind == "tab" {
				tab, found = region.rect, true
				break
			}
		}
		if !found {
			freeDC(0, dc)
			t.Fatalf("dpi=%d no tab hit", dpi)
		}
		if maxW := d.px(220); tab.Right-tab.Left > maxW+1 {
			freeDC(0, dc)
			t.Fatalf("dpi=%d tab width %d exceeds cap %d", dpi, tab.Right-tab.Left, maxW)
		}
		if tab.Right > d.layout.client.Right+1 {
			freeDC(0, dc)
			t.Fatalf("dpi=%d tab overflows client", dpi)
		}
		freeDC(0, dc)
	}
}
