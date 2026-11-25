package main

// ui_v31_a11y_arch_windows_test.go · v31 D31-04 双架构交付 组9 (D3291–D3295)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// D3294: 默认关闭路径复跑 GDI 冒烟(providerShouldActivate=false 布局命中正常)。
func TestV31DefaultOffGDISmoke(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	if d.providerShouldActivate() { t.Fatalf("should be off") }
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	if d.layout.editor.Right <= d.layout.editor.Left { t.Fatalf("gdi layout broken") }
}

// D3295: 实验启用后的 GDI 句柄对照(启用前后计数差有界)。
func TestV31ExperimentalGDICompare(t *testing.T) {
	before := gdiObjectCount()
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.setUIAExperimental(true)
	_ = d.providerShouldActivate()
	after := gdiObjectCount()
	if after < 0 || before < 0 { t.Fatalf("gdi read failed") }
	// 句柄增量有界(不泄漏大量)
	if after-before > 20 { t.Fatalf("uia enable leaked gdi: %d->%d", before, after) }
}

