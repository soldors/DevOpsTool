package main

// V907 · UIA provider 导航/坐标/可见性 纯逻辑回归。

import "testing"

func v907Tree() a11yNode {
	return a11yNode{
		RuntimeID: []int{42}, Name: "OpsTool 工作台", Role: roleGroup, Enabled: true, W: 1440, H: 900,
		Children: []a11yNode{
			{RuntimeID: []int{42, 0}, Name: "模块导航", Role: roleGroup, Enabled: true, W: 600, H: 46,
				Children: []a11yNode{
					{RuntimeID: []int{42, 0, 0}, Name: "SQL 工作台", Role: roleTab, Enabled: true, Selected: true, W: 78, H: 46},
					{RuntimeID: []int{42, 0, 1}, Name: "API 调试", Role: roleTab, Enabled: true, W: 74, H: 46},
				}},
			{RuntimeID: []int{42, 1}, Name: "隐藏占位", Role: roleText, Enabled: true, W: 0, H: 0},
		},
	}
}

func TestV907Parent(t *testing.T) {
	root := v907Tree()
	// SQL tab 的父 = 模块导航。
	p, ok := a11yParent(root, []int{42, 0, 0})
	if !ok || p.Name != "模块导航" {
		t.Fatalf("parent=%+v ok=%v", p.Name, ok)
	}
	// 根无父。
	if _, ok := a11yParent(root, []int{42}); ok {
		t.Fatal("root should have no parent")
	}
}

func TestV907Children(t *testing.T) {
	root := v907Tree()
	nav, _ := a11yFindByRuntimeID(root, []int{42, 0})
	if a11yChildCount(nav) != 2 {
		t.Fatalf("nav children=%d", a11yChildCount(nav))
	}
	c0, ok := a11yChildAt(nav, 0)
	if !ok || c0.Name != "SQL 工作台" {
		t.Fatalf("child0=%+v", c0.Name)
	}
	if _, ok := a11yChildAt(nav, 9); ok {
		t.Fatal("out of range child should be false")
	}
}

func TestV907ScreenBounds(t *testing.T) {
	n := a11yNode{X: 10, Y: 20, W: 100, H: 30}
	sb := a11yScreenBounds(n, 200, 100)
	if sb.X != 210 || sb.Y != 120 || sb.W != 100 || sb.H != 30 {
		t.Fatalf("screen bounds=%+v", sb)
	}
}

func TestV907VisibleTreeRemovesZeroRect(t *testing.T) {
	root := v907Tree()
	vis, _ := a11yVisibleTree(root)
	// 隐藏占位(42,1) 应被移除；模块导航保留。
	if _, ok := a11yFindByRuntimeID(vis, []int{42, 1}); ok {
		t.Fatal("zero-rect node should be removed from visible tree")
	}
	if _, ok := a11yFindByRuntimeID(vis, []int{42, 0}); !ok {
		t.Fatal("nav should remain")
	}
}

func TestV907ScaleRect(t *testing.T) {
	n := a11yNode{X: 10, Y: 10, W: 100, H: 30}
	// 144 DPI → ×1.5。
	s := a11yScaleRect(n, 144)
	if s.W != 150 || s.H != 45 || s.X != 15 || s.Y != 15 {
		t.Fatalf("scaled=%+v", s)
	}
}

func TestV907ProviderDefaultOffAndProbe(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	if d.a11yProviderEnabled() {
		t.Fatal("provider default off")
	}
	d.setUIAExperimental(true)
	if !d.a11yProviderEnabled() {
		t.Fatal("toggle on")
	}
	d.setUIAExperimental(false)
	// probeUIAutomationCore 可调用（本机 true）。
	_ = probeUIAutomationCore()
}
