package result

import (
	"testing"

	"opstool/internal/core"
)

// C3711: NULL 个数逐列统计，空串不计数为 NULL。
func TestC3711NullCount(t *testing.T) {
	snap := snapFor([][]string{{"\x00NULL"}, {""}, {"x"}, {"\x00NULL"}}, []string{"text"})
	cs := columnStat(BuildOverview(snap), "c1")
	if cs.Nulls != 2 || cs.Empty != 1 || cs.Rows != 4 {
		t.Fatalf("stats=%+v", cs)
	}
}

// C3712: 空串单独计数且不计入文本长度。
func TestC3712EmptyString(t *testing.T) {
	snap := snapFor([][]string{{""}, {"ab"}}, []string{"text"})
	cs := columnStat(BuildOverview(snap), "c1")
	if cs.Empty != 1 || cs.MaxTextLen != 2 {
		t.Fatalf("stats=%+v", cs)
	}
}

// C3713: 文本长度按字符数统计（CJK 与非 ASCII 不按字节）。
func TestC3713TextLength(t *testing.T) {
	snap := snapFor([][]string{{"订单甲"}, {"abcdefgh"}}, []string{"text"})
	cs := columnStat(BuildOverview(snap), "c1")
	if cs.MaxTextLen != 8 {
		t.Fatalf("maxlen=%d want 8", cs.MaxTextLen)
	}
}

// C3714: 可解析数值与声明数值类型下的坏值分别计数。
func TestC3714NumericParse(t *testing.T) {
	snap := snapFor([][]string{{"12"}, {"-3.5"}, {"abc"}}, []string{"numeric"})
	cs := columnStat(BuildOverview(snap), "c1")
	if cs.Numeric != 2 || cs.NumericBad != 1 {
		t.Fatalf("stats=%+v", cs)
	}
}

// C3715: 日期类型按可解析日期计数。
func TestC3715DateType(t *testing.T) {
	snap := snapFor([][]string{{"2026-11-26T08:00:00+08:00"}, {"2026-11-26"}, {"not-a-date"}}, []string{"timestamp"})
	cs := columnStat(BuildOverview(snap), "c1")
	if cs.Dated != 2 {
		t.Fatalf("dated=%d want 2 (ISO 日期与带时区时间戳都识别)", cs.Dated)
	}
}

// C3716: Decimal 原值与精度不被改写。
func TestC3716DecimalPreserved(t *testing.T) {
	const dec = "12345678901234567890.123456789"
	snap := snapFor([][]string{{dec}}, []string{"numeric"})
	ov := BuildOverview(snap)
	cs := columnStat(ov, "c1")
	if cs.Sample != dec || cs.Numeric != 1 {
		t.Fatalf("stats=%+v", cs)
	}
	if snap.Rows[0][0].Text != dec {
		t.Fatalf("snapshot text mutated: %q", snap.Rows[0][0].Text)
	}
}

// C3717: 超大整数按原值统计。
func TestC3717BigIntegerPreserved(t *testing.T) {
	const big = "123456789012345678901234567890"
	snap := snapFor([][]string{{big}}, []string{"numeric"})
	cs := columnStat(BuildOverview(snap), "c1")
	if cs.Sample != big || cs.Numeric != 1 {
		t.Fatalf("stats=%+v", cs)
	}
}

// C3718: 时区文本保持原样。
func TestC3718TimezonePreserved(t *testing.T) {
	const ts = "2026-11-26T08:00:00+08:00"
	snap := snapFor([][]string{{ts}}, []string{"timestamptz"})
	cs := columnStat(BuildOverview(snap), "c1")
	if cs.Sample != ts {
		t.Fatalf("sample=%q", cs.Sample)
	}
}

// C3719: 无效数值不 panic，计入 NumericBad。
func TestC3719InvalidNumeric(t *testing.T) {
	snap := snapFor([][]string{{"NaN-ish"}, {"1e"}, {"1e3"}}, []string{"numeric"})
	cs := columnStat(BuildOverview(snap), "c1")
	if cs.Rows != 3 || cs.NumericBad < 1 {
		t.Fatalf("stats=%+v", cs)
	}
}

// C3720: JSON 字符串可识别且原值不变。
func TestC3720JSONString(t *testing.T) {
	const js = `{"a":1,"b":[true,null]}`
	snap := snapFor([][]string{{js}, {`not json`}}, []string{"jsonb"})
	cs := columnStat(BuildOverview(snap), "c1")
	if cs.JSONValid != 1 {
		t.Fatalf("jsonValid=%d", cs.JSONValid)
	}
	if snap.Rows[0][0].Text != js {
		t.Fatalf("json text mutated")
	}
}

// C3721: 按当前可见：筛选后概览只统计可见行。
func TestC3721VisibleOnly(t *testing.T) {
	snap := snapFor([][]string{{"a"}, {"b"}, {"a"}}, []string{"text"})
	view := New(snap)
	if err := view.Filter([]Filter{{Column: 0, Op: OpEq, Value: "a"}}); err != nil {
		t.Fatal(err)
	}
	if ov := view.VisibleOverview(); ov.LoadedRows != 2 {
		t.Fatalf("visible rows=%d", ov.LoadedRows)
	}
}

// C3722: 按整份预览：未筛选时概览统计全部已取回行。
func TestC3722FullPreview(t *testing.T) {
	snap := snapFor([][]string{{"a"}, {"b"}}, []string{"text"})
	view := New(snap)
	if ov := view.VisibleOverview(); ov.LoadedRows != 2 {
		t.Fatalf("full rows=%d", ov.LoadedRows)
	}
}

// C3723: 隐藏列不在概览中（通过列投影构造新快照）。
func TestC3723Projection(t *testing.T) {
	snap := snapFor([][]string{{"a", "b"}}, []string{"text", "text"})
	projected := &core.ResultSnapshot{RunID: snap.RunID, Columns: snap.Columns[:1]}
	for _, row := range snap.Rows {
		projected.Rows = append(projected.Rows, row[:1])
	}
	ov := BuildOverview(projected)
	if ov.Columns != 1 || ov.ColumnStats[0].Name != "c1" {
		t.Fatalf("projection=%+v", ov)
	}
}

// C3724: 重复列名各自独立统计且身份唯一。
func TestC3724DuplicateColumn(t *testing.T) {
	snap := &core.ResultSnapshot{RunID: "r", Columns: []core.Column{{Name: "v", TypeName: "text"}, {Name: "v", TypeName: "text"}}}
	snap.Rows = []core.Row{{{Value: "x", Text: "x"}, {Value: nil, Text: ""}}}
	ov := BuildOverview(snap)
	if len(ov.ColumnStats) != 2 {
		t.Fatalf("stats=%d", len(ov.ColumnStats))
	}
	if ov.ColumnStats[0].Key == ov.ColumnStats[1].Key {
		t.Fatalf("duplicate keys: %+v", ov.ColumnStats)
	}
	if ov.ColumnStats[0].Empty != 0 || ov.ColumnStats[1].Nulls != 1 {
		t.Fatalf("crossed stats: %+v", ov.ColumnStats)
	}
}

// C3725: 排序与筛选混合后概览与页一致。
func TestC3725SortFilterMix(t *testing.T) {
	snap := snapFor([][]string{{"b"}, {"a"}, {"c"}}, []string{"text"})
	view := New(snap)
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	if err := view.Filter([]Filter{{Column: 0, Op: OpGt, Value: "a"}}); err != nil {
		t.Fatal(err)
	}
	page := view.Page(0, 10)
	if ov := view.VisibleOverview(); ov.LoadedRows != len(page) {
		t.Fatalf("visible=%d page=%d", ov.LoadedRows, len(page))
	}
	if len(page) != 2 {
		t.Fatalf("page rows=%d", len(page))
	}
}



