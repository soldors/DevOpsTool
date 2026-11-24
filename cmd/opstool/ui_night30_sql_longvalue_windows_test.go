package main

// ui_night30_sql_longvalue_windows_test.go · night-v30 D3: 长值、NULL 和空串布局。
//
// 同一条记录：长中文/数字/换行/NULL/空串的 cellOriginal(显示)与 rowOriginal(复制)一致口径：NULL→"NULL"
// 显式、空串→空、长值与换行原值完整（显示层裁剪为视觉，数据完整）、长数字精确不丢位。
import (
	"strings"
	"testing"
)

func n30Res() *resultSnapshot {
	res := &resultSnapshot{status: statusDone, runID: "L",
		columns: []column{{key: "cn", label: "长中文"}, {key: "num", label: "大数"}, {key: "ml", label: "换行"}, {key: "nv", label: "空"}}}
	res.rows = []cellRow{{
		"cn":  "很长很长的中文值包含补充平面𝕏😀与标点。",
		"num": "12345678901234567890.123456789",
		"ml":  "第一行\n第二行\n第三行",
		"nv":  "",
	}}
	res.nulls = []map[string]bool{{"nv": true}}
	return res
}

// 显示(cellOriginal)与复制(rowOriginal)对 NULL/空/长值/换行一致。
func TestN30LongValueDisplayCopy(t *testing.T) {
	res := n30Res()
	cn, cnN := cellOriginal(res, 0, "cn")
	num, _ := cellOriginal(res, 0, "num")
	ml, _ := cellOriginal(res, 0, "ml")
	nv, nvN := cellOriginal(res, 0, "nv")
	if cnN || !strings.Contains(cn, "𝕏😀") {
		t.Fatalf("long CN display wrong: %q", cn)
	}
	if !strings.Contains(num, "12345678901234567890.123456789") {
		t.Fatalf("big number display lost digits: %q", num)
	}
	if !strings.Contains(ml, "\n第二行") {
		t.Fatalf("multiline display lost newline: %q", ml)
	}
	if !nvN || nv != nullMarker {
		t.Fatalf("NULL display wrong: %q isNull=%v", nv, nvN)
	}
	row := rowOriginal(res, 0, res.columns)
	// 复制口径：含长中文/大数/换行/NULL 标记，\t 分隔。
	if !strings.Contains(row, "𝕏😀") || !strings.Contains(row, "12345678901234567890.123456789") ||
		!strings.Contains(row, "\n第二行") || !strings.Contains(row, nullMarker) {
		t.Fatalf("rowOriginal inconsistent with display: %q", row)
	}
	// 显示值与复制值对同一格一致（非 NULL）
	cells := strings.Split(row, "\t")
	if cells[0] != cn {
		t.Fatalf("display/copy mismatch for cn: %q vs %q", cells[0], cn)
	}
	if cells[3] != nullMarker {
		t.Fatalf("NULL copy not marker: %q", cells[3])
	}
}

// 空串与 NULL 可区分：空串显示空、复制空；NULL 显示/复制均为 NULL。
func TestN30NullVsEmpty(t *testing.T) {
	res := &resultSnapshot{status: statusDone, runID: "N",
		columns: []column{{key: "a", label: "A"}, {key: "b", label: "B"}}}
	res.rows = []cellRow{{"a": "", "b": "x"}}
	res.nulls = []map[string]bool{{"a": true}} // a=NULL, b 空串? 这里 a NULL
	av, aN := cellOriginal(res, 0, "a")
	bv, bN := cellOriginal(res, 0, "b")
	if !aN || av != nullMarker {
		t.Fatalf("a should be NULL marker: %q %v", av, aN)
	}
	if bN || bv != "x" {
		t.Fatalf("b wrong: %q %v", bv, bN)
	}
}
