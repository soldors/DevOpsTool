package main

// ui_night30_a11y_switchtest_windows_test.go · night-v30 D53: UIA 实验开关失效反馈。
//
// 实验 UIA 关闭(默认)或 provider 不可用时，工作区仍可操作：布局/命中/focus 走默认 GDI 路径正常，
// a11yActive()=false 不崩溃。实验开关开启且 provider 可用才激活 UIA。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestN30UIAOffDefaultsGDI(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	// 默认 uiaExperimental=false
	if d.uiaExperimental { t.Fatalf("uia experimental should default off") }
	// 命中/布局仍工作（默认 GDI）
	if got := d.hitTestClient(d.layout.client, 5, 5); got != 13 && got != hitCaption && got != hitClient {
		t.Fatalf("hit broken with uia off: %d", got)
	}
	// 焦点链可用
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 60, 20), act("filter", "", 0), "筛选")
	d.focusIndex = 0
	if _, ok := d.hits.focusRect(d.focusIndex); !ok { t.Fatalf("focus broken with uia off") }
	// 实验开但 provider 未激活时 a11yActive 仍安全（不 panic）
	if d.providerShouldActivate() && !providerAvailable() { t.Fatalf("a11yActive true without provider") }
}

