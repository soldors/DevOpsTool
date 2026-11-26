package main

// ui_v34_sql_timeline4_windows_test.go · v34 D34-02 中文输入模型 / 性能与可达（D3936–D3944）
import (
	"strings"
	"testing"

)

// D3936: 组合后执行：未提交组合先落字，再按当前草稿提交。
func TestV34IMEComposeThenRun(t *testing.T) {
	d, s, dc := v34tlAt(t, 1280, 800)
	defer freeDC(0, dc)
	p := v33addPane(t, d, s, "SELECT '甲';")
	if p == nil {
		t.Skip("editor unavailable")
	}
	defer p.Destroy()
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act("sql-obj-search", "", 0), "搜索")
	d.focusIndex = 0
	if !d.beginInputComposition() {
		t.Fatalf("composition not started")
	}
	if !d.applyIMECommit("乙") {
		t.Fatalf("commit rejected")
	}
	if d.app.sidebarFilter != "乙" {
		t.Fatalf("commit not applied: %q", d.app.sidebarFilter)
	}
	d.compositionText("sql-obj-search")
	s.text = p.GetText()
	d.runCurrent()
	if d.app.runningSession != s.id {
		t.Fatalf("run not started after composition")
	}
	v34waitRun(t, d, s)
}

// D3937: 候选未提交时取消，不改变原输入。
func TestV34IMECancelKeepsDraft(t *testing.T) {
	d, s, dc := v34tlAt(t, 1280, 800)
	defer freeDC(0, dc)
	_ = s
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act("sql-obj-search", "", 0), "搜索")
	d.focusIndex = 0
	d.app.sidebarFilter = "原"
	d.beginInputComposition()
	d.ime.comp = "候选"
	d.cancelInputComposition()
	if d.app.sidebarFilter != "原" {
		t.Fatalf("cancel changed draft: %q", d.app.sidebarFilter)
	}
	if d.ime.active || d.ime.comp != "" {
		t.Fatalf("composition state left behind")
	}
}

// D3941: 长消息在状态条按摘要压缩，不撑破单行。
func TestV34LongMessageCompact(t *testing.T) {
	_, s, dc := v34tlAt(t, 1280, 800)
	defer freeDC(0, dc)
	s.status = statusFailed
	s.result = &resultSnapshot{status: statusFailed, message: strings.Repeat("执行失败：权限不足。", 40)}
	summary, hint := v34ErrorSummary(s)
	if len([]rune(summary)) > 90 {
		t.Fatalf("summary too long: %d", len([]rune(summary)))
	}
	if hint == "" {
		t.Fatalf("missing hint")
	}
}

// D3942: 高频进度事件不重复推进阶段。
func TestV34HighFrequencyEvents(t *testing.T) {
	d, s, dc := v34tlAt(t, 1280, 800)
	defer freeDC(0, dc)
	s.status = statusRunning
	s.result = nil
	s.runID = "R1"
	for i := 0; i < 50; i++ {
		d.onRunEvent(runEvent{sessionID: s.id, runID: "R1", kind: evtStatus, status: statusRunning, message: "progress"})
	}
	if s.status != statusRunning {
		t.Fatalf("status changed by progress bursts: %v", s.status)
	}
	_, done, active := v34stageLabels(s)
	if done != 2 || active != 1 {
		t.Fatalf("stage drift under progress bursts: done=%d active=%d", done, active)
	}
}

// D3943: 不可用按钮（运行中的再次执行）不注册命中。
func TestV34DisabledButtonNotHittable(t *testing.T) {
	d, s, dc := v34tlAt(t, 1280, 800)
	defer freeDC(0, dc)
	s.status = statusRunning
	s.result = nil
	d.paintFrame(dc, d.layout.client, false)
	for _, rg := range d.hits.regions {
		if rg.action.kind != "run" {
			continue
		}
		// 只校验状态条内的“再次执行”在运行中被禁用；工具栏按钮由既有逻辑守卫。
		if inside(d.layout.results, rg.rect.Left, rg.rect.Top) {
			t.Fatalf("strip rerun hit registered while running: %+v", rg.rect)
		}
	}
}

// D3944: 重复终态事件幂等。
func TestV34DuplicateTerminalEvents(t *testing.T) {
	d, s, dc := v34tlAt(t, 1280, 800)
	defer freeDC(0, dc)
	s.status = statusDone
	s.result = &resultSnapshot{status: statusDone, runID: "R1", eivedRows: 3}
	for i := 0; i < 5; i++ {
		d.onRunEvent(runEvent{sessionID: s.id, runID: "R1", kind: evtResult, status: statusDone})
	}
	if s.result.eivedRows != 3 {
		t.Fatalf("duplicate terminal changed rows: %d", s.result.eivedRows)
	}
	if s.status != statusDone {
		t.Fatalf("status changed: %v", s.status)
	}
}




