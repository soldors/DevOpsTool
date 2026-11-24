package main

// ui_v28_sql_perf_windows_test.go · day-v28 D23: 宽表绘制与内存开销（分配/耗时记录）。
//
// 相同宽表下记录热点纯函数分配：visibleRowOrder(排序)、cellText/rowOriginal(绘制/复制)、buildExportSnapshot。
// 仅记录基线测量；稳定复现的热点才优化界面层（本轮仅测量，未发现需优化的持续热点则不改）。

import (
	"strconv"
	"testing"
)

func d23Wide(cols, rows int) *resultSnapshot {
	res := &resultSnapshot{status: statusDone, runID: "perf"}
	for i := 0; i < cols; i++ {
		res.columns = append(res.columns, column{key: "c" + strconv.Itoa(i), label: "C" + strconv.Itoa(i), typ: colText})
	}
	res.rows = make([]cellRow, rows)
	res.nulls = make([]map[string]bool, rows)
	for r := 0; r < rows; r++ {
		row := cellRow{}
		for i := 0; i < cols; i++ {
			row["c"+strconv.Itoa(i)] = strconv.Itoa((r*7 + i) % 97)
		}
		res.rows[r] = row
		res.nulls[r] = map[string]bool{}
	}
	return res
}

func TestD23WideAllocs(t *testing.T) {
	res := d23Wide(20, 2000)
	v := defaultView()
	v.sortKey = "c3"
	v.sortAsc = true

	visAllocs := testing.AllocsPerRun(50, func() { _ = visibleRowOrder(res, v) })
	copyAllocs := testing.AllocsPerRun(200, func() { _ = rowOriginal(res, 7, res.columns) })
	cellAllocs := testing.AllocsPerRun(200, func() { _ = cellText(res, 7, "c3") })
	expAllocs := testing.AllocsPerRun(20, func() { _ = buildExportSnapshot(res, v) })

	t.Logf("wide 20x2000 allocs/op: visibleRowOrder=%.0f rowOriginal=%.0f cellText=%.0f buildExportSnapshot=%.0f",
		visAllocs, copyAllocs, cellAllocs, expAllocs)
	// 单次绘制行不会随总行数爆炸：cellText 近乎 0 分配（纯读）；rowOriginal 线性于列数。
	if cellAllocs > 2 {
		t.Fatalf("cellText allocates %v/op (expected ~0)", cellAllocs)
	}
	// 记录基线；不设硬阈值（性能记录项），仅保证无异常爆炸(< 总行数级)。
	if visAllocs > float64(2000) {
		t.Fatalf("visibleRowOrder allocations %v exceed row count", visAllocs)
	}
}
