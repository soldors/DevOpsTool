package main

// V807 · 实验性原生 UIA provider 可枚举模型回归。

import "testing"

func TestV807EnumerateRootAndChildren(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	root := d.enumerateA11y()
	// 根 runtimeID = [42]。
	if len(root.RuntimeID) != 1 || root.RuntimeID[0] != 42 {
		t.Fatalf("root runtimeID=%v want [42]", root.RuntimeID)
	}
	// 有子节点（导航组/查询操作等）。
	if root.count() < 8 {
		t.Fatalf("enum count=%d too small", root.count())
	}
	// 导航子节点存在且 runtimeID 前缀为 [42,i]。
	nav, ok := root.find("模块导航")
	if !ok {
		t.Fatal("nav group missing")
	}
	if len(nav.RuntimeID) < 2 || nav.RuntimeID[0] != 42 {
		t.Fatalf("nav runtimeID=%v", nav.RuntimeID)
	}
	// SQL 选中项存在。
	if sql, ok := root.find("SQL 工作台"); !ok || !sql.Selected {
		t.Fatalf("SQL tab: %+v", sql)
	}
}

func TestV807ProviderDefaultOff(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	if d.a11yProviderEnabled() {
		t.Fatal("provider must default off (GDI)")
	}
	d.setUIAExperimental(true)
	if !d.a11yProviderEnabled() {
		t.Fatal("toggle on failed")
	}
	d.setUIAExperimental(false)
	if d.a11yProviderEnabled() {
		t.Fatal("toggle off failed")
	}
}

func TestV807EnabledFocusedAligned(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	// 运行态：执行禁用、停止启用（与可见状态一致）。
	s := d.app.currentSession()
	s.status = statusRunning
	d.app.runningSession = s.id
	root := d.enumerateA11y()
	run, ok := root.find("运行中（执行查询）")
	if !ok || run.Enabled {
		t.Fatalf("run should be disabled while running: %+v", run)
	}
	stop, ok := root.find("停止")
	if !ok || !stop.Enabled {
		t.Fatalf("stop should be enabled while running: %+v", stop)
	}
}

func TestV807SanitizeSensitive(t *testing.T) {
	// 敏感/连接串名被替换为「已隐藏」。
	for _, bad := range []string{"password", "secret", "postgres://db", "sslmode=require"} {
		if got := sanitizeA11yName(bad); got != "（已隐藏）" {
			t.Fatalf("sanitize(%q)=%q", bad, got)
		}
	}
	// 普通可见标签保留。
	if got := sanitizeA11yName("模块导航"); got != "模块导航" {
		t.Fatalf("normal name changed: %q", got)
	}
}

func TestV807NoBodyLeak(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	root := d.enumerateA11y()
	// 遍历节点名，确认不含 SQL 正文/敏感哨兵（"selected" 状态后缀不算）。
	var check func(n a11yNode)
	check = func(n a11yNode) {
		for _, bad := range []string{"SELECT ", "FROM ", "password", "token", "postgres://"} {
			if containsFold(n.Name, bad) {
				t.Fatalf("node name %q leaked %q", n.Name, bad)
			}
		}
		for _, ch := range n.Children {
			check(ch)
		}
	}
	check(root)
}
