package main

// ui_v17_sql_hscrollhit_windows_test.go · night-v17 D4: 横向滚动后的表头和网格命中。
//
// 参考 DevTools R03。用内存 DC（CreateCompatibleDC + CreateCompatibleBitmap(dc)）在紧凑窗绘制
// 20 列宽表，把横向滚动推到右端后：验证 (1) gridScrollLimit>0 且 scrollX 夹到上限；
// (2) 右端滚入的高序号列(c10+)标题登记 sort 命中、rect 在可见区；(3) 鼠标 hits.at(中心) 命中该列
// sort 动作；(4) 用该列排序后 visibleRowOrder 顺序与列值一致（排序标记/表头/网格对齐）。

import (
	"strconv"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func d4WideResult(cols, rows int) *resultSnapshot {
	res := &resultSnapshot{}
	for i := 0; i < cols; i++ {
		res.columns = append(res.columns, column{key: "c" + strconv.Itoa(i), label: "列" + strconv.Itoa(i), typ: colText})
	}
	for r := 0; r < rows; r++ {
		row := cellRow{}
		for i := 0; i < cols; i++ {
			row["c"+strconv.Itoa(i)] = strconv.Itoa((r*7 + i*3) % 11)
		}
		res.rows = append(res.rows, row)
	}
	res.nulls = make([]map[string]bool, rows)
	for i := range res.nulls {
		res.nulls[i] = map[string]bool{}
	}
	res.status = statusDone
	// res.raw 保持 nil：让 visibleRowOrder 走文本比较（避免空 raw 越界）。
	return res
}

func TestD4HScrollHeaderHit(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1000, Bottom: 720})
	s := d.app.currentSession()
	s.result = d4WideResult(20, 30)
	s.status = statusDone
	body := resultBodyRect(d.layout.results, d.px)

	// 内存 DC（与内存 DC 兼容的位图，可在无屏幕会话下测文字）。
	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc == 0 {
		t.Skip("no GDI DC")
	}
	defer procDeleteDC.Call(dc)
	bmp, _, _ := createCompatibleBitmap.Call(dc, 1200, 800)
	if bmp == 0 {
		t.Skip("no compatible bitmap")
	}
	defer procDeleteObject.Call(bmp) // runs after restoring the previous selection
	prev, _, _ := procSelectObject.Call(dc, bmp)
	if prev != 0 && prev != ^uintptr(0) {
		defer procSelectObject.Call(dc, prev)
	}

	// 首帧：宽表可横滚（limit>0）。
	d.hits.reset()
	d.paintGrid(dc, body, s)
	if s.view.gridScrollLimit <= 0 {
		t.Fatalf("expected horizontal scroll for 20-col wide table, limit=%d", s.view.gridScrollLimit)
	}

	// 推到右端再绘：收集 sort 命中。
	s.view.gridScrollX = s.view.gridScrollLimit
	d.hits.reset()
	d.paintGrid(dc, body, s)

	var sorts []hitRegion
	for _, r := range d.hits.regions {
		if r.action.kind == "grid-col" {
			sorts = append(sorts, r)
		}
	}
	if len(sorts) == 0 {
		t.Fatalf("no sort hit at right-scroll end")
	}
	hasHigh, mouseOK := false, false
	for _, r := range sorts {
		idxStr := r.action.a[1:] // 去 'c'
		idx, _ := strconv.Atoi(idxStr)
		if idx >= 10 {
			hasHigh = true
			if r.rect.Left < body.Left-1 || r.rect.Right > body.Right+1 {
				t.Fatalf("high-index sort rect out of grid: %+v", r.rect)
			}
			cx, cy := (r.rect.Left+r.rect.Right)/2, (r.rect.Top+r.rect.Bottom)/2
			hit, ok := d.hits.at(cx, cy)
			if ok && hit.action.kind == "grid-col" && hit.action.a == r.action.a {
				mouseOK = true
			}
		}
	}
	if !hasHigh {
		t.Fatalf("no high-index (c10+) column exposed at right scroll end; sorts=%d", len(sorts))
	}
	if !mouseOK {
		t.Fatalf("mouse center of high col header did not hit its sort action")
	}

	// 用该高序号列排序，visibleRowOrder 与列值一致。
	key := "c15"
	asc := visibleRowOrder(s.result, viewState{sortKey: key, sortAsc: true})
	prevV := ""
	for i, idx := range asc {
		v := s.result.rows[idx][key]
		if i > 0 && v < prevV {
			t.Fatalf("sort by %s not ascending at %d", key, i)
		}
		prevV = v
	}
}
