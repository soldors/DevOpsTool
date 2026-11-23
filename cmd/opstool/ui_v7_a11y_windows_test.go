package main

// V707 · 原生无障碍最小验证回归（实验开关、探针、Invoke 映射、覆盖清单、语义树）。

import "testing"

func TestV707ExperimentalDefaultOff(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	if d.uiaExperimentalEnabled() {
		t.Fatal("experimental should default off (GDI path)")
	}
	d.setUIAExperimental(true)
	if !d.uiaExperimentalEnabled() {
		t.Fatal("toggle on failed")
	}
	d.setUIAExperimental(false)
	if d.uiaExperimentalEnabled() {
		t.Fatal("toggle off failed")
	}
}

func TestV707ProbeUIAutomationCore(t *testing.T) {
	// 仅验证探针可调用且不 panic；返回布尔（本机通常可用或不可用均安全）。
	avail, loaded := probeUIAutomationCore()
	_ = loaded
	_ = avail
	// 结果类型为 bool；不再断言具体值（依机器）。
}

func TestV707InvokeMapping(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	// 模块标签 → module 动作。
	if a, ok := d.a11yInvokeAction("SQL 工作台"); !ok || a.kind != "module" {
		t.Fatalf("nav invoke: %+v ok=%v", a, ok)
	}
	// 执行 / 停止 → run / stop。
	if a, ok := d.a11yInvokeAction("执行查询"); !ok || a.kind != "run" {
		t.Fatalf("run invoke: %+v", a)
	}
	if a, ok := d.a11yInvokeAction("停止"); !ok || a.kind != "stop" {
		t.Fatalf("stop invoke: %+v", a)
	}
	// 未映射元素（如结果单元格）→ 不允许。
	if _, ok := d.a11yInvokeAction("随便一个单元格"); ok {
		t.Fatal("unknown element should not map")
	}
	if d.a11yInvokeAllowed("随便一个单元格") {
		t.Fatal("unknown should not be allowed")
	}
}

func TestV707CoverageLists(t *testing.T) {
	sup, unsup := a11yCoverage()
	if len(sup) < 4 || len(unsup) < 3 {
		t.Fatalf("coverage too small: sup=%d unsup=%d", len(sup), len(unsup))
	}
	// 必须明确把 Scintilla 正文列为 unsupported（不重复暴露）。
	found := false
	for _, u := range unsup {
		if containsFold(u, "Scintilla") && containsFold(u, "正文") {
			found = true
		}
	}
	if !found {
		t.Fatal("coverage must list Scintilla body as unsupported")
	}
}

func TestV707TreeSnapshotMatchesNavigation(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	tree := d.buildAccessibleTree()
	// 每个模块标签都在树中，且 SQL 选中。
	if _, ok := tree.find("模块导航"); !ok {
		t.Fatal("nav group missing")
	}
	if sql, ok := tree.find("SQL 工作台"); !ok || !sql.Selected {
		t.Fatalf("SQL tab: %+v", sql)
	}
	// 语义树元素都应能按 Invoke 规则判断（导航可映射）。
	for _, m := range moduleOrder {
		if !d.a11yInvokeAllowed(m.label()) {
			t.Fatalf("nav %q should be invocable", m.label())
		}
	}
}
