package main

// V903 · SQL 会话/只读执行可靠性可测判定回归。

import "testing"

func TestV903ActiveAfterRemove(t *testing.T) {
	// 删除非活动（前）标签：活动左移一。
	if got := activeAfterRemove(2, 0, 2); got != 1 {
		t.Fatalf("remove before active: %d want 1", got)
	}
	// 删除非活动（后）标签：活动不变。
	if got := activeAfterRemove(0, 2, 2); got != 0 {
		t.Fatalf("remove after active: %d want 0", got)
	}
	// 删除当前活动（中间）：落在原位置（下一个邻居）。
	if got := activeAfterRemove(1, 1, 2); got != 1 {
		t.Fatalf("remove active mid: %d want 1", got)
	}
	// 删除最后一个：夹到新末位。
	if got := activeAfterRemove(2, 2, 2); got != 1 {
		t.Fatalf("remove last: %d want 1", got)
	}
	// 删空。
	if got := activeAfterRemove(0, 0, 0); got != -1 {
		t.Fatalf("empty: %d want -1", got)
	}
}

func TestV903DecideCloseRunning(t *testing.T) {
	// 未运行：立即移除。
	if decideCloseRunning(false, false) != closeImmediate {
		t.Fatal("idle should close immediate")
	}
	// 运行中且确认：延迟关闭。
	if decideCloseRunning(true, true) != closeAfterConfirm {
		t.Fatal("running+confirm should defer close")
	}
	// 运行中未确认：放弃。
	if decideCloseRunning(true, false) != closeCanceled {
		t.Fatal("running+no-confirm should cancel")
	}
}

func TestV903LateEventOwnership(t *testing.T) {
	// 同会话同 runID：属于。
	if !lateEventBelongsTo(3, "run-a", 3, "run-a") {
		t.Fatal("matching session+run should belong")
	}
	// 会话不匹配：不属于（避免误关其他标签）。
	if lateEventBelongsTo(4, "run-a", 3, "run-a") {
		t.Fatal("different session should not belong")
	}
	// runID 不匹配（旧任务迟到）：不属于。
	if lateEventBelongsTo(3, "run-old", 3, "run-new") {
		t.Fatal("stale runID should not belong")
	}
}
