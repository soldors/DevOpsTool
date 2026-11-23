package main

// V905 · 导出进度/取消/终态 UI 判定回归。

import "testing"

func TestV905ProgressLabel(t *testing.T) {
	// 已知进度显示百分比。
	p := exportProgress{phase: exportRunning, rowsTotal: 100, rowsWritten: 40}
	if exportProgressLabel(p) != "正在导出 40%" {
		t.Fatalf("known=%q", exportProgressLabel(p))
	}
	// 未知进度（rowsTotal<0）。
	p = exportProgress{phase: exportRunning, rowsTotal: -1}
	if exportProgressLabel(p) != "正在导出…" {
		t.Fatalf("unknown=%q", exportProgressLabel(p))
	}
	// 停止中。
	if exportProgressLabel(exportProgress{phase: exportCanceling}) != "正在取消导出…" {
		t.Fatal("canceling label")
	}
	// 终态。
	if exportProgressLabel(exportProgress{phase: exportDone}) != "已导出" ||
		exportProgressLabel(exportProgress{phase: exportFailed}) != "导出失败" ||
		exportProgressLabel(exportProgress{phase: exportCanceled}) != "已取消导出" {
		t.Fatal("terminal labels")
	}
}

func TestV905AcceptProgress(t *testing.T) {
	cur := exportProgress{phase: exportRunning, runID: "run-1"}
	// 同 runID 的进行中事件接受。
	if !exportAcceptProgress(cur, "run-1", 10) {
		t.Fatal("should accept matching running progress")
	}
	// 不同 runID 拒绝。
	if exportAcceptProgress(cur, "run-2", 10) {
		t.Fatal("must reject different runID")
	}
	// 终态后拒绝进度（防覆盖）。
	done := exportProgress{phase: exportDone, runID: "run-1"}
	if exportAcceptProgress(done, "run-1", 99) {
		t.Fatal("must reject progress after terminal")
	}
}

func TestV905CancelScopeAndReclick(t *testing.T) {
	// 空闲时取消请求忽略。
	if !exportCanIgnoreCancel(exportProgress{phase: exportIdle}) {
		t.Fatal("idle cancel should be ignored")
	}
	// 进行中可取消。
	if exportCanIgnoreCancel(exportProgress{phase: exportRunning}) {
		t.Fatal("running cancel should apply")
	}
	// 未完成再次点击=取消本次，不重启/不新建。
	c, s := exportReclickAction(exportProgress{phase: exportRunning})
	if !c || s {
		t.Fatalf("running reclick cancel=%v startNew=%v", c, s)
	}
	// 终态再次点击=可开始新导出。
	c, s = exportReclickAction(exportProgress{phase: exportDone})
	if c || !s {
		t.Fatalf("done reclick cancel=%v startNew=%v", c, s)
	}
}
