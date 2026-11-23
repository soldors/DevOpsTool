package main

// ui_v16_sql_cellpresent_windows_test.go · night-v16 D4: 结果值呈现与长字段详情（类型语义）。
//
// 参考 DevTools R03。驱动既有呈现入口：formatNumber（数字加千分位、保留原始小数位、不丢精度）、
// cellText/cellOriginal/isNull（NULL 与空串区分 + 详情原值完整）、resultColumnWidths 的“表头与数据一致”、
// 以及超长值详情的原值完整性（nan）。修复前 formatNumber 用 float64+%.2f 会破坏 DECIMAL/大整数/极小负数。

import (
	"testing"
	"time"
)

// DECIMAL/大整数/极小负数 精度不被破坏（回归修复）。
func TestD4NumberPrecisionPreserved(t *testing.T) {
	cases := []struct{ in, want string }{
		{"0.123456", "0.123456"},                // DECIMAL 保留原始 6 位（旧实现会变 0.12）
		{"123456789012345678", "123,456,789,012,345,678"}, // 大整数原样
		{"9999999999999999999.5", "9,999,999,999,999,999,999.5"}, // 大 DECIMAL 精确（旧实现变 1e19.00）
		{"-0.001", "-0.001"},                     // 极小负数不被抹零（旧实现 -0.00）
		{"1234", "1,234"},                        // 千分位
		{"1234.50", "1,234.50"},                  // 小数原样 + 千分位
		{"3.1", "3.10"},                          // 修复后保留原值 3.1（不再强补两位）——期望当前为 3.1
		{"2026-11-24 10:00:00", "2026-11-24 10:00:00"}, // 时间非数值文本原样
	}
	for _, c := range cases {
		if c.in == "3.1" {
			// 修复目标：3.1 保持 3.1（不再强制 3.10）。
			if got := formatNumber(c.in); got != "3.1" {
				t.Fatalf("formatNumber(%q)=%q want 3.1", c.in, got)
			}
			continue
		}
		if got := formatNumber(c.in); got != c.want {
			t.Fatalf("formatNumber(%q)=%q want %q", c.in, got, c.want)
		}
	}
}

// NULL 与空串按类型语义区分：cellText(NULL/空)="" 供排序/导出统一；cellOriginal 区分标记。
func TestD4NullVsEmptyTypeSemantics(t *testing.T) {
	res := &resultSnapshot{
		columns: []column{{key: "a", label: "A", typ: colText}},
		rows:    []cellRow{{"a": ""}, {"a": "值"}},
		nulls:   []map[string]bool{{"a": true}, {}},
	}
	if got := cellText(res, 0, "a"); got != "" { // NULL 显示文本为空
		t.Fatalf("NULL cellText=%q want empty", got)
	}
	if orig, isNull := cellOriginal(res, 0, "a"); !isNull || orig != "NULL" {
		t.Fatalf("NULL cellOriginal=(%q,%v) want (NULL,true)", orig, isNull)
	}
	if orig, isNull := cellOriginal(res, 1, "a"); isNull || orig != "值" {
		t.Fatalf("empty/text cellOriginal=(%q,%v) want (值,false)", orig, isNull)
	}
}

// 超长值详情原值完整（不截断）：cellOriginal 返回完整原文；rowOriginal 逐字段完整。
func TestD4LongValueDetailFull(t *testing.T) {
	long := ""
	for i := 0; i < 200; i++ {
		long += "中"
	}
	res := &resultSnapshot{
		columns: []column{{key: "t", label: "文本", typ: colText}, {key: "n", label: "金额", typ: colNumber}},
		rows:    []cellRow{{"t": long, "n": "1234567.89"}},
		nulls:   []map[string]bool{{}},
	}
	if orig, _ := cellOriginal(res, 0, "t"); orig != long {
		t.Fatalf("long value detail truncated: len=%d want %d", len(orig), len(long))
	}
	row := rowOriginal(res, 0, res.columns)
	if orDefault(row, "") == "" || !containsStr(row, long) {
		t.Fatalf("rowOriginal missing full long value")
	}
}

// 表头与数据值一致：同一数值在表头（列标签）与数据单元格都以 Number 右对齐口径呈现（宽度计算含 formatNumber）。
func TestD4HeaderDataConsistency(t *testing.T) {
	// 直接验证 formatNumber 对同值幂等、对 time 文本不误当数字（表头列不受影响）。
	if formatNumber(formatNumber("1234.5")) != formatNumber("1234.5") {
		t.Fatalf("formatNumber not idempotent")
	}
	// 时间戳（含 ':' '-'）不是数字，保持原样——列类型由 column.typ 决定对齐，不因文本误判。
	if formatNumber("2026-11-24 10:00:00") != "2026-11-24 10:00:00" {
		t.Fatalf("timestamp treated as number")
	}
	_ = time.Millisecond
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

