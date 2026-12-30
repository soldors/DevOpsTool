package main

import (
	"strings"
	"testing"
)

func TestV29BatchStopOnError(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	s.batchRun = &scriptBatchState{batches: []string{"a", "b", "c"}, idx: 1, stopOnError: true}
	s.result = &resultSnapshot{status: statusFailed, message: "syntax error"}
	d.advanceScriptBatch(s.id, statusFailed, "syntax error")
	if s.batchRun != nil {
		t.Fatal("遇错应立即停止后续批次")
	}
	joined := ""
	for _, line := range s.batchLog {
		joined += line + "\n"
	}
	if !strings.Contains(joined, "失败") || !strings.Contains(joined, "[中止]") {
		t.Fatalf("批次日志不符: %q", joined)
	}
}

func TestV29BatchUserStopClearsChain(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	s.batchRun = &scriptBatchState{batches: []string{"a", "b", "c"}, idx: 1}
	d.stopScriptBatch(s, "用户停止")
	if s.batchRun != nil {
		t.Fatal("user stop must clear the remaining batches")
	}
	if log := strings.Join(s.batchLog, "\n"); !strings.Contains(log, "[中止]") || !strings.Contains(log, "后续批次未执行") {
		t.Fatalf("batch log missing stop marker: %q", log)
	}
	d.advanceScriptBatch(s.id, statusFailed, "canceled")
	if len(s.batchLog) != 1 {
		t.Fatalf("late batch event must not append: %q", s.batchLog)
	}
}
