package result

import (
	"fmt"
	"testing"
	"time"

	"opstool/internal/core"
)

func buildSnapshot(rows [][]string, cols ...core.Column) *core.ResultSnapshot {
	out := make([]core.Row, len(rows))
	for i, r := range rows {
		row := make(core.Row, len(r))
		for j, v := range r {
			if v == "␀" {
				row[j] = core.Cell{Value: nil, Text: ""}
			} else {
				row[j] = core.Cell{Value: v, Text: v}
			}
		}
		out[i] = row
	}
	return &core.ResultSnapshot{
		RunID:   core.NewRunID(),
		Columns: cols,
		Rows:    out,
	}
}

func col(name, typeName string) core.Column {
	return core.Column{Name: name, TypeName: typeName}
}

func TestNumericSortWithNulls(t *testing.T) {
	snap := buildSnapshot([][]string{
		{"5"}, {"␀"}, {"2"}, {"10"}, {"␀"},
	}, col("n", "int4"))
	v := New(snap)
	if err := v.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	got := v.Page(0, 10)
	want := []string{"␀", "␀", "2", "5", "10"} // NULL 恒最小，其后数值序
	if len(got) != len(want) {
		t.Fatalf("行数不符: %d", len(got))
	}
	for i, w := range want {
		g := got[i].Cells[0].Text
		if w == "␀" {
			if g != "" {
				t.Fatalf("位置 %d 应为 NULL: %s", i, g)
			}
		} else if g != w {
			t.Fatalf("位置 %d 应为 %s: %s", i, w, g)
		}
	}
	// 降序：NULL 最后。
	if err := v.Sort([]SortKey{{Column: 0, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	desc := v.Page(0, 10)
	if desc[len(desc)-1].Cells[0].Value != nil {
		t.Fatal("降序时 NULL 应最后")
	}
	if desc[0].Cells[0].Text != "10" {
		t.Fatalf("降序首行应为 10: %s", desc[0].Cells[0].Text)
	}
}

func TestStableSameValueOrder(t *testing.T) {
	snap := buildSnapshot([][]string{
		{"1", "甲"}, {"2", "乙"}, {"1", "丙"}, {"1", "丁"},
	}, col("n", "int4"), col("s", "text"))
	v := New(snap)
	if err := v.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	rows := v.Page(0, 10)
	// 数值同为 1 的三行保持快照原序：甲、丙、丁。
	labels := []string{rows[0].Cells[1].Text, rows[1].Cells[1].Text, rows[2].Cells[1].Text}
	if labels[0] != "甲" || labels[1] != "丙" || labels[2] != "丁" {
		t.Fatalf("同值顺序应稳定: %v", labels)
	}
}

func TestTextSortChinese(t *testing.T) {
	snap := buildSnapshot([][]string{
		{"服务器"}, {"数据库"}, {"备份"}, {"网络"},
	}, col("name", "text"))
	v := New(snap)
	if err := v.Sort([]SortKey{{Column: 0, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	rows := v.Page(0, 10)
	// UTF-8 字节序降序：网络 > 服务器 > 数据库 > 备份。
	want := []string{"网络", "服务器", "数据库", "备份"}
	for i, w := range want {
		if rows[i].Cells[0].Text != w {
			t.Fatalf("位置 %d 应为 %s: %s", i, w, rows[i].Cells[0].Text)
		}
	}
}

func TestTimeSort(t *testing.T) {
	snap := buildSnapshot([][]string{
		{"2026-01-02 10:00:00"}, {"2025-12-31 23:59:59"}, {"2026-01-02 09:00:00"},
	}, col("ts", "timestamp"))
	v := New(snap)
	if err := v.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	rows := v.Page(0, 10)
	if rows[0].Cells[0].Text != "2025-12-31 23:59:59" {
		t.Fatalf("时间升序首行错误: %s", rows[0].Cells[0].Text)
	}
	if rows[2].Cells[0].Text != "2026-01-02 10:00:00" {
		t.Fatalf("时间升序末行错误: %s", rows[2].Cells[0].Text)
	}
}

func TestMixedTimeOrderingAndRangeFilter(t *testing.T) {
	const earlier = "2024-01-01T00:30:00+01:00"
	const later = "2024-01-01T00:00:00Z"
	const malformed = "2024-01-01T00:15:00Z-invalid"
	const malformedLater = "invalid"
	const typeName = "timestamptz"
	asCell := func(text string) core.Cell { return core.Cell{Value: text, Text: text} }

	ordered := []string{earlier, later, malformed, malformedLater}
	for i, a := range ordered {
		for _, b := range ordered[i+1:] {
			if CompareCells(asCell(a), asCell(b), typeName) >= 0 || CompareCells(asCell(b), asCell(a), typeName) <= 0 {
				t.Errorf("time order expected %q before %q", a, b)
			}
			if !MatchCell(asCell(a), typeName, Filter{Op: OpLt, Value: b}) ||
				!MatchCell(asCell(b), typeName, Filter{Op: OpGt, Value: a}) {
				t.Errorf("time range filter disagrees with expected sort order for %q and %q", a, b)
			}
		}
	}
	const sameInstant = "2023-12-31T23:30:00Z"
	view := New(buildSnapshot([][]string{{malformed}, {later}, {earlier}, {sameInstant}, {"␀"}}, col("ts", typeName)))
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	want := []string{"", earlier, sameInstant, later, malformed}
	rows := view.Page(0, len(want))
	if len(rows) != len(want) {
		t.Fatalf("sorted time rows = %d, want %d", len(rows), len(want))
	}
	for i, row := range rows {
		if row.Cells[0].Text != want[i] {
			t.Errorf("time row %d = %q, want %q", i, row.Cells[0].Text, want[i])
		}
	}
}

func TestNumericFallbackToText(t *testing.T) {
	snap := buildSnapshot([][]string{
		{"abc"}, {"12"}, {"AB"}, {"3"},
	}, col("mixed", "int4"))
	v := New(snap)
	if err := v.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	rows := v.Page(0, 10)
	// 可解析数值在不可解析文本之前，组内分别按数值和文本排序。
	want := []string{"3", "12", "AB", "abc"}
	for i, w := range want {
		if rows[i].Cells[0].Text != w {
			t.Fatalf("位置 %d 应为 %s: %s", i, w, rows[i].Cells[0].Text)
		}
	}
}

func TestFilterOps(t *testing.T) {
	snap := buildSnapshot([][]string{
		{"alpha", "1"}, {"Beta", "20"}, {"␀", "3"}, {"alphabet", "4"}, {"", "5"},
	}, col("s", "text"), col("n", "int4"))

	cases := []struct {
		f    Filter
		want []int // 期望保留的原始行号
	}{
		{Filter{Column: 0, Op: OpContains, Value: "ALPH"}, []int{0, 3}}, // 大小写不敏感
		{Filter{Column: 0, Op: OpPrefix, Value: "beta"}, []int{1}},
		{Filter{Column: 0, Op: OpEq, Value: "BETA"}, []int{1}},
		{Filter{Column: 0, Op: OpNe, Value: "beta"}, []int{0, 3, 4}}, // SQL 语义：NULL 与值比较不匹配
		{Filter{Column: 0, Op: OpIsNull}, []int{2}},
		{Filter{Column: 0, Op: OpIsNotNull}, []int{0, 1, 3, 4}},
		{Filter{Column: 0, Op: OpEq, Value: ""}, []int{4}}, // 空串匹配空串，不匹配 NULL
		{Filter{Column: 1, Op: OpGt, Value: "2"}, []int{1, 2, 3, 4}},
		{Filter{Column: 1, Op: OpLe, Value: "3"}, []int{0, 2}},
	}
	for i, c := range cases {
		v := New(snap)
		if err := v.Filter([]Filter{c.f}); err != nil {
			t.Fatalf("用例 %d 筛选失败: %v", i, err)
		}
		got := []int{}
		for _, r := range v.Page(0, 100) {
			got = append(got, r.Index)
		}
		if len(got) != len(c.want) {
			t.Fatalf("用例 %d 行数不符: got %v want %v", i, got, c.want)
		}
		for j := range got {
			if got[j] != c.want[j] {
				t.Fatalf("用例 %d 顺序不符: got %v want %v", i, got, c.want)
			}
		}
	}
}

func TestFilterSortChainAndReset(t *testing.T) {
	snap := buildSnapshot([][]string{
		{"a", "30"}, {"b", "10"}, {"c", "20"}, {"d", "40"},
	}, col("s", "text"), col("n", "int4"))
	v := New(snap)
	if err := v.Filter([]Filter{{Column: 1, Op: OpGe, Value: "20"}}); err != nil {
		t.Fatal(err)
	}
	if err := v.Sort([]SortKey{{Column: 1}}); err != nil {
		t.Fatal(err)
	}
	rows := v.Page(0, 10)
	if len(rows) != 3 || rows[0].Cells[0].Text != "c" || rows[1].Cells[0].Text != "a" || rows[2].Cells[0].Text != "d" {
		t.Fatalf("筛选+排序链错误: %+v", rows)
	}
	v.Reset()
	if v.Total() != 4 {
		t.Fatalf("Reset 后应恢复全部: %d", v.Total())
	}
}

func TestPaginationBoundaries(t *testing.T) {
	rowsData := [][]string{}
	for i := 0; i < 25; i++ {
		rowsData = append(rowsData, []string{fmt.Sprintf("%02d", i)})
	}
	snap := buildSnapshot(rowsData, col("v", "text"))
	v := New(snap)

	if p := v.Page(0, 10); len(p) != 10 || p[0].Index != 0 || p[9].Index != 9 {
		t.Fatal("首页错误")
	}
	if p := v.Page(20, 10); len(p) != 5 || p[0].Index != 20 || p[4].Index != 24 {
		t.Fatal("尾页应部分返回")
	}
	if p := v.Page(30, 10); len(p) != 0 {
		t.Fatalf("越界应返回空: %d", len(p))
	}
	if p := v.Page(-5, 10); len(p) != 10 || p[0].Index != 0 {
		t.Fatal("负偏移应归零")
	}
	if p := v.Page(5, 0); len(p) != 0 {
		t.Fatal("limit<=0 应返回空")
	}
}

func TestRowIDStability(t *testing.T) {
	snap := buildSnapshot([][]string{
		{"a", "1"}, {"b", "2"}, {"c", "3"},
	}, col("s", "text"), col("n", "int4"))
	v := New(snap)
	// 排序前 r0 对应 "a"。
	if p := v.Page(0, 3); p[0].RowID != "r0" || p[0].Cells[0].Text != "a" {
		t.Fatalf("初始 RowID 错误: %+v", p[0])
	}
	if err := v.Sort([]SortKey{{Column: 1, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	p := v.Page(0, 3)
	// 降序后首页是 r2，但 RowID 仍指向原行。
	if p[0].RowID != "r2" || p[0].Cells[0].Text != "c" {
		t.Fatalf("排序后 RowID 不稳定: %+v", p[0])
	}
	if pos, ok := v.RowIndexOf("r0"); !ok || pos != 2 || p[pos].Cells[0].Text != "a" {
		t.Fatalf("RowIndexOf 错误: %d", pos)
	}
	// 筛选后 RowID 仍稳定。
	if err := v.Filter([]Filter{{Column: 1, Op: OpGe, Value: "2"}}); err != nil {
		t.Fatal(err)
	}
	p = v.Page(0, 10)
	if len(p) != 2 || p[0].RowID != "r2" || p[1].RowID != "r1" {
		t.Fatalf("筛选后 RowID 错误: %+v", p)
	}
}

func TestSnapshotImmutable(t *testing.T) {
	snap := buildSnapshot([][]string{
		{"3"}, {"1"}, {"2"},
	}, col("n", "int4"))
	original := []string{"3", "1", "2"}
	v := New(snap)
	if err := v.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	for i, want := range original {
		if snap.Rows[i][0].Text != want {
			t.Fatalf("快照被改动: 位置 %d 应为 %s", i, want)
		}
	}
	if err := v.Filter([]Filter{{Column: 0, Op: OpEq, Value: "1"}}); err != nil {
		t.Fatal(err)
	}
	if len(snap.Rows) != 3 {
		t.Fatal("筛选不应删除快照行")
	}
}

func TestInvalidColumnsRejected(t *testing.T) {
	snap := buildSnapshot([][]string{{"1"}}, col("n", "int4"))
	v := New(snap)
	if err := v.Sort([]SortKey{{Column: 5}}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("越界排序列应拒绝: %v", err)
	}
	if err := v.Filter([]Filter{{Column: -1, Op: OpEq, Value: "x"}}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("负列号应拒绝: %v", err)
	}
}

func TestWideTablePerformance(t *testing.T) {
	// 10,000 行 × 20 列：排序、筛选、分页应在秒级内完成且不复制单元数据。
	const rows, cols = 10_000, 20
	columns := make([]core.Column, cols)
	for c := range columns {
		columns[c] = col(fmt.Sprintf("c%d", c), "int4")
	}
	snapRows := make([]core.Row, rows)
	for r := range snapRows {
		row := make(core.Row, cols)
		for c := range row {
			n := (r*31 + c*7) % 1000
			text := fmt.Sprintf("%d", n)
			row[c] = core.Cell{Value: text, Text: text}
		}
		snapRows[r] = row
	}
	snap := &core.ResultSnapshot{Columns: columns, Rows: snapRows}

	started := time.Now()
	v := New(snap)
	if err := v.Sort([]SortKey{{Column: 0}, {Column: 1, Desc: true}}); err != nil {
		t.Fatal(err)
	}
	if err := v.Filter([]Filter{{Column: 5, Op: OpLt, Value: "500"}}); err != nil {
		t.Fatal(err)
	}
	page := v.Page(0, 50)
	elapsed := time.Since(started)
	if len(page) != 50 {
		t.Fatalf("分页错误: %d", len(page))
	}
	if elapsed > 3*time.Second {
		t.Fatalf("宽表操作过慢: %v", elapsed)
	}
	// 校验排序正确性（首行是最小组合）。
	minVal := ""
	for r := range snapRows {
		if minVal == "" || snapRows[r][0].Text < minVal {
			minVal = snapRows[r][0].Text
		}
	}
	if page[0].Cells[0].Text != minVal {
		t.Fatalf("排序首行错误: %s vs %s", page[0].Cells[0].Text, minVal)
	}
}

func TestDriverTypeNamesAreCaseInsensitive(t *testing.T) {
	snap := buildSnapshot([][]string{{"2"}, {"10"}}, col("n", "BIGINT"))
	view := New(snap)
	if err := view.Sort([]SortKey{{Column: 0}}); err != nil {
		t.Fatal(err)
	}
	if got := view.Page(0, 2); got[0].Cells[0].Text != "2" || got[1].Cells[0].Text != "10" {
		t.Fatalf("uppercase numeric type used text ordering: %+v", got)
	}
	if err := view.Filter([]Filter{{Column: 0, Op: OpGe, Value: "10"}}); err != nil {
		t.Fatal(err)
	}
	if got := view.Rows(); len(got) != 1 || got[0].Cells[0].Text != "10" {
		t.Fatalf("uppercase numeric type used text filtering: %+v", got)
	}
	left := core.Cell{Value: time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC), Text: "2026-01-01T01:00:00Z"}
	right := core.Cell{Value: time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC), Text: "2026-01-01T02:00:00Z"}
	if MatchCell(left, "TIMESTAMPTZ", Filter{Column: 0, Op: OpLt, Value: right.Text}) != true {
		t.Fatal("uppercase time type used text comparison")
	}
	binary := core.Cell{Value: []byte{0x01}, Text: "0x01"}
	for _, typeName := range []string{"TIMESTAMP", "timestamp", "ROWVERSION", "rowversion"} {
		if isTimeTypeCell(typeName, binary) {
			t.Fatalf("MSSQL binary version type %s was treated as time", typeName)
		}
	}
	for _, typeName := range []string{"timestamp", "TIMESTAMP"} {
		if !isTimeTypeCell(typeName, left) {
			t.Fatalf("PostgreSQL time type %s was not recognized", typeName)
		}
	}
	for _, typeName := range []string{"DATETIME2", "DATETIMEOFFSET", "SMALLDATETIME"} {
		if !isTimeTypeCell(typeName, left) {
			t.Fatalf("MSSQL time type %s was not recognized", typeName)
		}
	}
}
