package main

// V707 · 原生无障碍最小验证回归（实验开关、探针、Invoke 映射、覆盖清单、语义树）。

import "testing"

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

}
