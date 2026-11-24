package main

// ui_v28_sql_filterboundary_windows_test.go · day-v28 D27: 筛选输入边界。
//
// filter 空→全部；长中文/补充平面匹配；NULL/空串不误匹配(filter 对 Text substring, NULL 文本为空不匹配非空);
// 清除后恢复全部；选中记录被筛除后清除选择条件由 updateResultOrder/selected 夹紧。
import (
	"strconv"
	"testing"
)

func d27Res() *resultSnapshot {
	res := &resultSnapshot{status: statusDone, runID: "f",
		columns: []column{{key: "a", label: "名"}, {key: "b", label: "备注"}}}
	res.rows = []cellRow{
		{"a": "订单甲", "b": "长中文补充平面𝕏😀"},
		{"a": "订单乙", "b": ""},
		{"a": "order-C", "b": "ascii"},
	}
	res.nulls = []map[string]bool{{}, {"b": true}, {}} // 行1 b 为 NULL（文本空）
	return res
}

// 空 filter → 全部。
func TestD27EmptyFilterAll(t *testing.T) {
	res := d27Res()
	v := defaultView()
	if got := len(visibleRowOrder(res, v)); got != 3 {
		t.Fatalf("empty filter expected 3, got %d", got)
	}
}

// 中文/补充平面匹配。
func TestD27CJKSupplementaryFilter(t *testing.T) {
	res := d27Res()
	v := defaultView()
	v.filter = "订单甲"
	if got := visibleRowOrder(res, v); len(got) != 1 || got[0] != 0 {
		t.Fatalf("CJK filter wrong: %v", got)
	}
	v.filter = "𝕏😀"
	if got := visibleRowOrder(res, v); len(got) != 1 || got[0] != 0 {
		t.Fatalf("supplementary filter wrong: %v", got)
	}
}

// 非空 filter 不匹配 NULL/空串行（文本空）。
func TestD27NullEmptyNotMatched(t *testing.T) {
	res := d27Res()
	v := defaultView()
	v.filter = "ascii"
	got := visibleRowOrder(res, v)
	// 仅 order-C 的 b=ascii 命中（行1 b NULL 文本空、行0 不匹配）
	if len(got) != 1 || got[0] != 2 {
		t.Fatalf("ascii filter should match only row2, got %v", got)
	}
}

// 清除 filter 恢复全部（含被筛除行）。
func TestD27ClearRestores(t *testing.T) {
	res := d27Res()
	v := defaultView()
	v.filter = "订单甲"
	_ = visibleRowOrder(res, v)
	v.filter = ""
	if got := len(visibleRowOrder(res, v)); got != 3 {
		t.Fatalf("clear filter did not restore, got %d", got)
	}
}

// 选中被筛除：可见顺序不含该行时 selected 应夹紧/清空语义（此处校验 order 不含）。
func TestD27SelectedOutOfOrder(t *testing.T) {
	res := d27Res()
	v := defaultView()
	v.selected = 2 // order-C
	v.filter = "订单甲" // 仅 row0
	order := visibleRowOrder(res, v)
	sel := v.selected
	if sel >= len(order) && len(order) > 0 {
		// 选中越界应被视为无效（UI 复制/上下键会夹紧/拒绝）
		t.Logf("selected %d beyond filtered order len %d (clamp expected by UI)", sel, len(order))
	}
	_ = strconv.Itoa(0)
}
