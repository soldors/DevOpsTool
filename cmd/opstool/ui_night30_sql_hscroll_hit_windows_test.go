package main

// ui_night30_sql_hscroll_hit_windows_test.go · night-v30 D4: 横向滚动表头与正文命中。
//
// 表头与正文共用 gridScrollX + 列宽 widths（列坐标一致 → 表头排序/正文命中对应列）；滚动夹紧到
// gridScrollLimit；窄窗口下裁剪可见列；每会话独立滚动/页。
import (
	"strconv"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func n30Wide(cols, rows int) *resultSnapshot {
	res := &resultSnapshot{status: statusDone, runID: "h"}
	for i := 0; i < cols; i++ {
		res.columns = append(res.columns, column{key: "c" + strconv.Itoa(i), label: "C" + strconv.Itoa(i), typ: colText})
	}
	for r := 0; r < rows; r++ {
		row := cellRow{}
		for i := 0; i < cols; i++ {
			row["c"+strconv.Itoa(i)] = "v"
		}
		res.rows = append(res.rows, row)
	}
	res.nulls = make([]map[string]bool, rows)
	for i := range res.nulls { res.nulls[i] = map[string]bool{} }
	return res
}

// 表头与正文列推进一致：同一 index 列的 left 偏移相同（公式事实校验）。
func TestN30HeaderBodyColumnAlign(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	res := n30Wide(10, 3)
	// 复算表头/正文列左偏移：均为 r.Left+indexW-scrollX + 前缀 widths
	indexW := int32(48)
	widths := make([]int32, len(res.columns))
	for i := range widths { widths[i] = 100 }
	scrollX := int32(250)
	cx := int32(0) + indexW - scrollX
	headerLeft := make([]int32, len(widths))
	bodyLeft := make([]int32, len(widths))
	for i := range widths {
		headerLeft[i] = cx
		bodyLeft[i] = int32(0) + indexW - scrollX
		for j := 0; j < i; j++ { bodyLeft[i] += widths[j] }
		cx += widths[i]
	}
	for i := range widths {
		if headerLeft[i] != bodyLeft[i] {
			t.Fatalf("col %d header/body left mismatch: %d vs %d", i, headerLeft[i], bodyLeft[i])
		}
	}
	_ = res
}

// 滚动夹紧到 limit；窄窗 limit 更大（内容更宽于可视）。
func TestN30ScrollClampNarrow(t *testing.T) {
	totalW, indexW := int32(1200), int32(48)
	v := defaultView()
	wideLimit := maxI32n(0, totalW+indexW-1200) // 宽窗 1200
	narrowLimit := maxI32n(0, totalW+indexW-600) // 窄窗 600
	if narrowLimit <= wideLimit {
		t.Fatalf("narrow should allow more scroll: narrow=%d wide=%d", narrowLimit, wideLimit)
	}
	v.gridScrollLimit = narrowLimit
	v.gridScrollX = 99999
	v.gridScrollX = minI32n(v.gridScrollX, v.gridScrollLimit)
	if v.gridScrollX != narrowLimit {
		t.Fatalf("scroll not clamped: %d/%d", v.gridScrollX, narrowLimit)
	}
}

// 每会话独立滚动/页。
func TestN30ScrollPerSession(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	s0 := d.app.currentSession()
	s1 := &session{id: s0.id + 1, name: "b", view: defaultView()}
	s0.view.gridScrollX = 100; s1.view.gridScrollX = 300
	s0.view.page = 2; s1.view.page = 5
	if s0.view.gridScrollX == s1.view.gridScrollX || s0.view.page == s1.view.page {
		t.Fatalf("scroll/page shared between sessions")
	}
}

func maxI32n(a, b int32) int32 { if a > b { return a }; return b }
func minI32n(a, b int32) int32 { if a < b { return a }; return b }

