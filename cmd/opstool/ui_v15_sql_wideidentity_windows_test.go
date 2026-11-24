package main

// ui_v15_sql_wideidentity_windows_test.go · night-v15 D4: 宽表排序/筛选与行身份。
//
// 参考 DevTools R03：datagrid_filter.go VisibleDataIndices（原始行与可见行分离）、
// result_nav.go shiftResultSet。驱动纯行身份入口 visibleRowOrder / absRowAt / visibleIndexOfAbs
// （updateResultOrder 即由它们组合，改为直接断言其契约，避免依赖窗口绘制度量）：
//   选中行以“绝对原始行号”为稳定身份，在排序翻转/稳定排序下映射回同一源行；
//   被筛选隐藏时 visibleIndexOfAbs 返回 -1（选中应失效）；清筛后恢复；NULL 与空串按原值区分。

import (
	"testing"
)

func d4Result() *resultSnapshot {
	cols := []column{{key: "k", label: "键", typ: colText}, {key: "v", label: "值", typ: colText}}
	rows := []cellRow{
		{"k": "B", "v": "1"}, // abs 0
		{"k": "A", "v": ""},  // abs 1 空串
		{"k": "A", "v": ""},  // abs 2 空串(同键同值)
		{"k": "C", "v": "3"}, // abs 3
		{"k": "A", "v": "n"}, // abs 4
	}
	return &resultSnapshot{runID: "d4", columns: cols, rows: rows,
		nulls: []map[string]bool{{}, {}, {}, {}, {}}}
}

// 选中行以绝对行号为稳定身份：排序翻转、稳定排序下映射回同一源行。
func TestD4SelectionTracksAbsRowAcrossSort(t *testing.T) {
	res := d4Result()
	selAbs := 2 // 第二个 "A"/"" 同键同值
	// 初始（未排序）可见下标=2，absRowAt 回 2。
	base := visibleRowOrder(res, viewState{})
	if absRowAt(base, 2) != selAbs {
		t.Fatalf("initial abs at visible 2 = %d want %d", absRowAt(base, 2), selAbs)
	}
	// 升序：可见顺序变化，但用 visibleIndexOfAbs 可再次定位到同一绝对行。
	asc := visibleRowOrder(res, viewState{sortKey: "k", sortAsc: true})
	visIdx := visibleIndexOfAbs(asc, selAbs)
	if visIdx < 0 || absRowAt(asc, visIdx) != selAbs {
		t.Fatalf("asc: selected abs %d not stable, visIdx=%d", selAbs, visIdx)
	}
	// 降序：仍稳定。
	desc := visibleRowOrder(res, viewState{sortKey: "k", sortAsc: false})
	visIdx = visibleIndexOfAbs(desc, selAbs)
	if visIdx < 0 || absRowAt(desc, visIdx) != selAbs {
		t.Fatalf("desc: selected abs %d not stable, visIdx=%d", selAbs, visIdx)
	}
}

// 筛选隐藏选中行 → visibleIndexOfAbs=-1（选中应失效）；清筛恢复可定位。
func TestD4FilterHidesSelectedInvalidates(t *testing.T) {
	res := d4Result()
	selAbs := 0 // "B"
	filtered := visibleRowOrder(res, viewState{filter: "A"})
	if visibleIndexOfAbs(filtered, selAbs) != -1 {
		t.Fatalf("filtered-out abs 0 should be invisible")
	}
	// 清筛后恢复可见、可定位。
	cleared := visibleRowOrder(res, viewState{})
	if visibleIndexOfAbs(cleared, selAbs) != 0 {
		t.Fatalf("clear filter should restore abs 0 visible at 0")
	}
}

// 同排序键稳定排序：相等键保持原始相对次序（SliceStable）。
func TestD4StableSortEqualKeys(t *testing.T) {
	res := d4Result()
	order := visibleRowOrder(res, viewState{sortKey: "k", sortAsc: true})
	var aIdx []int
	for _, idx := range order {
		if res.rows[idx]["k"] == "A" {
			aIdx = append(aIdx, idx)
		}
	}
	if len(aIdx) != 3 || aIdx[0] != 1 || aIdx[1] != 2 || aIdx[2] != 4 {
		t.Fatalf("equal-key order not stable: %v", aIdx)
	}
}

// NULL 与空串按原值区分：导出快照按原值行复制，空串保持空串（NULL 由 nulls 标记单独承载）。
func TestD4NullVsEmptyPreserved(t *testing.T) {
	res := d4Result()
	res.rows[1]["v"] = ""
	res.nulls[1] = map[string]bool{"v": true} // abs 1 的 v 标记为 NULL
	snap := buildExportSnapshot(res, viewState{sortKey: "k", sortAsc: true})
	if len(snap.Rows) != len(res.rows) {
		t.Fatalf("snapshot rows=%d want %d", len(snap.Rows), len(res.rows))
	}
	if snap.Rows[0]["k"] != "A" {
		t.Fatalf("export order head wrong: %v", snap.Rows[0]["k"])
	}
	foundEmpty := false
	for _, r := range snap.Rows {
		if r["k"] == "A" && r["v"] == "" {
			foundEmpty = true
		}
	}
	if !foundEmpty {
		t.Fatalf("empty-string cell not preserved as empty")
	}
}
