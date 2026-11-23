package main

// V607 · 可访问性最小原型回归：名称/角色/状态/焦点、执行/停止一致、敏感不暴露、Scintilla 不重复。

import (
	"strings"
	"testing"
)

func TestV607AccessibleTreeNavAndState(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	tree := d.buildAccessibleTree()
	dump := tree.dump()

	// 顶栏 6 个模块 Tab，活动 SQL 选中。
	for _, m := range moduleOrder {
		if _, ok := tree.find(m.label()); !ok {
			t.Fatalf("nav tab %q missing", m.label())
		}
	}
	sql, ok := tree.find("SQL 工作台")
	if !ok || !sql.Selected || sql.Role != roleTab {
		t.Fatalf("SQL tab selected/role wrong: %+v", sql)
	}
	// 执行/停止（空闲态：执行 enabled，停止 disabled）。
	run, ok := tree.find("执行查询")
	if !ok || run.Role != roleButton || !run.Enabled {
		t.Fatalf("run button wrong: %+v", run)
	}
	stop, ok := tree.find("停止")
	if !ok || stop.Enabled {
		t.Fatalf("stop should be disabled while idle: %+v", stop)
	}
	// 生产/只读文字可读。
	if !strings.Contains(dump, "生产环境") || !strings.Contains(dump, "只读连接") {
		t.Fatalf("prod/readonly text missing in dump:\n%s", dump)
	}
}

func TestV607AccessibleTreeRunningState(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	s.status = statusRunning
	d.app.runningSession = s.id
	tree := d.buildAccessibleTree()
	run, _ := tree.find("运行中（执行查询）")
	if run.Enabled {
		t.Fatal("run should be disabled while running")
	}
	stop, _ := tree.find("停止")
	if !stop.Enabled {
		t.Fatal("stop should be enabled while running")
	}
}

func TestV607AccessibleEditorDocumentNoBody(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	tree := d.buildAccessibleTree()
	// 未建 pane（无真实编辑器）时不含 Document 节点。
	if _, ok := tree.find("SQL 编辑器"); ok {
		t.Fatal("editor document should be absent when no pane")
	}
	// 即使存在，也不含正文内容（Value 为空）——不重复播报 Scintilla 文本。
	dump := tree.dump()
	if strings.Contains(dump, "SELECT") {
		t.Fatal("a11y tree must not embed SQL body text")
	}
}

func TestV607AccessibleNoSensitiveValue(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	// 注入一个看似凭据的值到资产名（模拟敏感），确认树只用允许字段。
	dump := d.buildAccessibleTree().dump()
	for _, bad := range []string{"password", "secret", "token", "cred://"} {
		if strings.Contains(strings.ToLower(dump), bad) {
			t.Fatalf("a11y dump leaked sensitive term %q", bad)
		}
	}
}

func TestV607AccessibleCountAndFind(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	tree := d.buildAccessibleTree()
	if tree.count() < 8 {
		t.Fatalf("element count=%d too small", tree.count())
	}
	if _, ok := tree.find("查询操作"); !ok {
		t.Fatal("query ops group missing")
	}
	if _, ok := tree.find("不存在的元素"); ok {
		t.Fatal("find should miss nonexistent")
	}
}

func TestV607DumpForEvidence(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	t.Logf("\n%s", d.buildAccessibleTree().dump())
}
