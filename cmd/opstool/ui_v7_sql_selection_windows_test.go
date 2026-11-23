package main

// V703 · 结果导航稳定身份与导出快照契约回归。

import "testing"

func selRes() *resultSnapshot {
	return &resultSnapshot{
		columns: []column{{"c0", "编号", colText}, {"c1", "值", colNumber}},
		rows: []cellRow{
			{"c0": "A", "c1": "3"},
			{"c0": "B", "c1": "1"},
			{"c0": "C", "c1": "2"},
			{"c0": "D", "c1": "4"},
		},
		nulls:  []map[string]bool{{}, {}, {}, {}},
		runID:  "run-42",
		status: statusDone,
	}
}

func TestV703AbsVisibleMapping(t *testing.T) {
	order := []int{2, 0, 3, 1}
	if absRowAt(order, 0) != 2 || absRowAt(order, 3) != 1 {
		t.Fatal("absRowAt")
	}
	if absRowAt(order, -1) != -1 || absRowAt(order, 9) != -1 {
		t.Fatal("absRowAt bounds")
	}
	if visibleIndexOfAbs(order, 3) != 2 || visibleIndexOfAbs(order, 5) != -1 {
		t.Fatal("visibleIndexOfAbs")
	}
}

// TestV703SelectionStableAcrossSort 排序改变可见顺序后，稳定身份定位到同一原始记录。
func TestV703SelectionStableAcrossSort(t *testing.T) {
	res := selRes()
	// 无排序：可见顺序=原始顺序，选中可见0 → 原始行 A(abs0)。
	v := viewState{}
	order := visibleRowOrder(res, v)
	abs := absRowAt(order, 0)
	if abs != 0 {
		t.Fatalf("abs=%d", abs)
	}
	// 按 c1 升序 → 顺序 B(1),C(2),A(3),D(4) 的原始行 = {1,2,0,3}。
	v.sortKey, v.sortAsc = "c1", true
	order2 := visibleRowOrder(res, v)
	// 稳定身份 abs0（A）在新顺序中的可见下标应为 2。
	if idx := visibleIndexOfAbs(order2, abs); idx != 2 {
		t.Fatalf("A visible after sort=%d want 2 (order=%v)", idx, order2)
	}
	if got := relocateSelection(order2, abs, 0); got != 2 {
		t.Fatalf("relocate=%d want 2", got)
	}
}

// TestV703FilteredOutFallsBack 选中行被过滤掉时收敛到合法下标。
func TestV703FilteredOutFallsBack(t *testing.T) {
	res := selRes()
	v := viewState{filter: "C"} // 仅 C(原始2) 命中
	order := visibleRowOrder(res, v)
	// 稳定身份 abs0（A）已不在可见集。
	if visibleIndexOfAbs(order, 0) != -1 {
		t.Fatal("A should be filtered out")
	}
	got := relocateSelection(order, 0, 0)
	if got < 0 || got >= len(order) {
		t.Fatalf("fallback=%d out of range (len=%d)", got, len(order))
	}
	// 无行时返回 -1。
	if relocateSelection(nil, 0, 0) != -1 {
		t.Fatal("empty -> -1")
	}
}

// TestV703ExportSnapshotFrozen 导出快照按当前顺序冻结行与原值，不重跑（runID 不变）。
func TestV703ExportSnapshotFrozen(t *testing.T) {
	res := selRes()
	v := viewState{sortKey: "c1", sortAsc: true} // 升序：B,C,A,D
	snap := buildExportSnapshot(res, v)
	if snap.RunID != "run-42" || snap.Total != 4 {
		t.Fatalf("snapshot meta %+v", snap)
	}
	if len(snap.Rows) != 4 || len(snap.Order) != 4 {
		t.Fatalf("rows/order len %d/%d", len(snap.Rows), len(snap.Order))
	}
	// 第一行应为 B（c1=1 最小）。
	if snap.Rows[0]["c0"] != "B" || snap.Order[0] != 1 {
		t.Fatalf("first=%v order0=%d want B/1", snap.Rows[0]["c0"], snap.Order[0])
	}
	// 原始结果不被修改（导出只读快照）。
	if res.rows[0]["c0"] != "A" {
		t.Fatal("export mutated original rows")
	}
}

// TestV703ExportSnapshotNoRerun 构建快照不改变 runningSession（不触发新查询）。
func TestV703ExportSnapshotNoRerun(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	s.result = selRes()
	before := d.app.runningSession
	_ = buildExportSnapshot(s.result, viewState{})
	if d.app.runningSession != before {
		t.Fatal("export snapshot triggered a run")
	}
}
