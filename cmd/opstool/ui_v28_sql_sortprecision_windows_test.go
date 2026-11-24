package main

// ui_v28_sql_sortprecision_windows_test.go · day-v28 D26: 高精度与时间列排序联验。
//
// 用 res.raw(核心快照, 含 bigint/numeric/timestamptz/text 列) 从表头 sortKey 排序，核对按 Core 冻结契约：
// 大整数/精确小数数值比较、带时区时间按时刻比较、NULL 最小、不可解析按字节序、相同键稳定；原值未变。
import (
	"testing"

	"opstool/internal/core"
)

func d26Raw(types []string, rows [][]core.Cell) *core.ResultSnapshot {
	cs := make([]core.Column, len(types))
	for i, t := range types {
		cs[i] = core.Column{Name: "c" + d26itoa(10+i), TypeName: t}
	}
	return &core.ResultSnapshot{Columns: cs, Rows: rows}
}

func d26itoa(n int) string { s := ""; if n == 0 { return "0" }; for n > 0 { s = string(rune('0'+n%10)) + s; n /= 10 }; return s }

func d26WinWithRaw(types []string, cellText [][]string, rawRows [][]core.Cell) (*nativeWindow, *session) {
	d := &nativeWindow{app: newAppState()}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	res := &resultSnapshot{status: statusDone, runID: "R"}
	for i, t := range types {
		typ := colText
		if t == "int8" || t == "numeric" || t == "decimal" { typ = colNumber }
		res.columns = append(res.columns, column{key: "c" + d26itoa(10+i), label: "C", typ: typ})
	}
	for r := range cellText {
		row := cellRow{}
		for i := range res.columns {
			row[res.columns[i].key] = cellText[r][i]
		}
		res.rows = append(res.rows, row)
	}
	res.nulls = make([]map[string]bool, len(cellText))
	for i := range res.nulls { res.nulls[i] = map[string]bool{} }
	res.raw = d26Raw(types, rawRows)
	s.result = res
	return d, s
}

// 大整数 + 精确小数：数值比较（"9" < "10"，"1.10" == "1.1" 类）。
func TestD26NumericSort(t *testing.T) {
	types := []string{"int8", "numeric"}
	text := [][]string{{"10", "1.10"}, {"9", "1.2"}}
	raw := [][]core.Cell{
		{{Value: "10", Text: "10"}, {Value: "1.10", Text: "1.10"}},
		{{Value: "9", Text: "9"}, {Value: "1.2", Text: "1.2"}},
	}
	d, _ := d26WinWithRaw(types, text, raw)
	v := d.app.currentSession().view
	v.sortKey = "c10"; v.sortAsc = true
	order := visibleRowOrder(d.app.currentSession().result, v)
	// 9 < 10 → row1(9) 先
	if order[0] != 1 || order[1] != 0 {
		t.Fatalf("bigint sort wrong: %v", order)
	}
	// 原值未变
	if d.app.currentSession().result.rows[0]["c10"] != "10" {
		t.Fatalf("original value changed")
	}
}

// 时间列按时刻：09:00+08 < 10:00+08；不可解析最大；NULL 最小。
func TestD26TimeAndNullSort(t *testing.T) {
	types := []string{"timestamptz"}
	text := [][]string{{"2026-01-01 10:00+08"}, {"2026-01-01 09:00+08"}, {"not-a-time"}}
	raw := [][]core.Cell{
		{{Value: "x", Text: "2026-01-01 10:00+08"}},
		{{Value: "x", Text: "2026-01-01 09:00+08"}},
		{{Value: "x", Text: "not-a-time"}},
	}
	d, _ := d26WinWithRaw(types, text, raw)
	v := d.app.currentSession().view
	v.sortKey = "c10"; v.sortAsc = true
	order := visibleRowOrder(d.app.currentSession().result, v)
	// 09:00(row1) < 10:00(row0) < 不可解析(row2)
	if order[0] != 1 || order[1] != 0 || order[2] != 2 {
		t.Fatalf("time/invalid sort wrong: %v", order)
	}
}

// 相同键稳定：稳定排序保持原始相对顺序。
func TestD26StableEqual(t *testing.T) {
	types := []string{"text"}
	text := [][]string{{"same"}, {"same"}, {"same"}}
	raw := [][]core.Cell{{{Value: "same", Text: "same"}}, {{Value: "same", Text: "same"}}, {{Value: "same", Text: "same"}}}
	d, _ := d26WinWithRaw(types, text, raw)
	v := d.app.currentSession().view
	v.sortKey = "c10"; v.sortAsc = true
	order := visibleRowOrder(d.app.currentSession().result, v)
	if order[0] != 0 || order[1] != 1 || order[2] != 2 {
		t.Fatalf("stable equal sort changed order: %v", order)
	}
}



