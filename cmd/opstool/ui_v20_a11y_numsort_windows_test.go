package main

// ui_v20_a11y_numsort_windows_test.go · day-v20 D9: 高精度数值排序与结果显示对照。
//
// 用受控合成值对照：网格显示（本线 formatNumber，精确）vs 排序比较（共有 result 服务
// coreview.CompareCells → parseNumeric=ParseFloat64，精度受限）。对大整数(>2^53)、高精度小数、
// 极小负数，若共有比较把不同值判为相等/逆序，则**仅提最小复现**给 Codex，不在本线改共有逻辑。
// 显示值/原值/各排序为真实输出或可复跑断言。

import (
	"testing"

	coreview "opstool/internal/core/result"
	"opstool/internal/core"
)

func cell(txt string) core.Cell { return core.Cell{Text: txt, Value: txt} }

func TestD20NumberDisplayExact(t *testing.T) {
	// 本线显示：精确（不丢精度、不强制两位）。
	cases := map[string]string{
		"0.123456":                    "0.123456",
		"9223372036854775807":         "9,223,372,036,854,775,807",
		"9999999999999999999.5":       "9,999,999,999,999,999,999.5",
		"-0.001":                      "-0.001",
		"123456789012345678":          "123,456,789,012,345,678",
	}
	for in, want := range cases {
		if got := formatNumber(in); got != want {
			t.Fatalf("display %q => %q want %q", in, got, want)
		}
	}
}

// 共有比较（Codex result 服务）对大整数精度：证明最小复现（两不同大整数被判相等/逆序）。
func TestD20SharedCompareBigIntPrecisionRepro(t *testing.T) {
	// 2^53 以上的相邻整数在 float64 下不可区分。
	a := cell("9007199254740993") // 2^53+1
	b := cell("9007199254740992") // 2^53
	cmp := coreview.CompareCells(a, b, "int8")
	// 期望 a>b(+1)；若 float64 精度丢失则为 0（相等）→ 复现。
	t.Logf("bigint compare(2^53+1, 2^53) = %d (want +1, 0 indicates float64 precision loss)", cmp)
	if cmp == 0 {
		t.Logf("REPRO(min->Codex): shared result CompareCells loses bigint precision (ParseFloat64)")
	}
	// 高精度小数：0.10000000000000001 vs 0.1 → float64 相等。
	d1 := cell("0.10000000000000001")
	d2 := cell("0.1")
	cd := coreview.CompareCells(d1, d2, "numeric")
	t.Logf("decimal compare(0.10000000000000001, 0.1) = %d (0 indicates precision loss)", cd)
	if cd == 0 {
		t.Logf("REPRO(min->Codex): shared result CompareCells loses high-precision decimal")
	}
}

// 极小负数/常规值：float64 尚可区分时应正确排序（确认不是全错，问题限大数/高精度）。
func TestD20SharedCompareNormalOk(t *testing.T) {
	if c := coreview.CompareCells(cell("-0.001"), cell("0"), "numeric"); c >= 0 {
		t.Fatalf("-0.001 should be < 0, got %d", c)
	}
	if c := coreview.CompareCells(cell("2"), cell("10"), "int4"); c >= 0 {
		t.Fatalf("2 should be < 10, got %d", c)
	}
}
