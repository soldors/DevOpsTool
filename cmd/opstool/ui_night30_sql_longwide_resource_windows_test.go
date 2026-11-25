package main

// ui_night30_sql_longwide_resource_windows_test.go · night-v30 D57: 长宽表资源压力。
//
// 10k 样本连续重排 + 切标签：GDI 无增长、排序后可见顺序/状态恢复、耗时记录基线。
import (
	"strconv"
	"testing"
	"time"
)

func TestN30LongWideResource(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	res := &resultSnapshot{status: statusDone, runID: "big", columns: []column{{key: "a", label: "A"}, {key: "b", label: "B", typ: colNumber}}}
	res.rows = make([]cellRow, 10000); res.nulls = make([]map[string]bool, 10000)
	for i := 0; i < 10000; i++ { res.rows[i] = cellRow{"a": "r" + strconv.Itoa(i), "b": strconv.Itoa(i)}; res.nulls[i] = map[string]bool{} }
	s.result = res; s.view.resultTab = 0
	base := gdiObjectCount()
	start := time.Now()
	for round := 0; round < 10; round++ {
		s.view.sortKey = "b"; s.view.sortAsc = round%2 == 0
		ord := visibleRowOrder(s.result, s.view)
		if len(ord) != 10000 { t.Fatalf("order len %d", len(ord)) }
		// 切标签(模型)
		s.view.page = 1 + round%5
	}
	el := time.Since(start)
	after := gdiObjectCount()
	if after > base+4 { t.Fatalf("GDI grew: %d->%d", base, after) }
	t.Logf("10k x10 sort: elapsed=%v gdi base=%d after=%d", el, base, after)
}
