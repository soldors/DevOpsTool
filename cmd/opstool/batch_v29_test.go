package main

import (
	"strings"
	"testing"
)

func TestV29BatchStopOnError(t *testing.T) {
	d, s := v4TestSession()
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
