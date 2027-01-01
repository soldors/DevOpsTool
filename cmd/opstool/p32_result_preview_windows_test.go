package main

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core"
)

var p32BenchSink int

func p32ActiveHWND() uintptr {
	h, _, _ := user32.NewProc("GetActiveWindow").Call()
	return h
}

type p32OneDrawView struct {
	draw  func(f *host.Frame)
	done  bool
	postC func()
}

func (v *p32OneDrawView) Draw(f *host.Frame) {
	if v.done {
		return
	}
	v.done = true
	v.draw(f)
	if v.postC != nil {
		v.postC()
	}
}

func (*p32OneDrawView) Activate(*host.Window, host.WidgetID, host.CommandID) {}

// 测试装饰器只统计框架的读取，不让生产路径为基准计数和建表。
type p32CountingRows struct {
	widget.TableRows
	cellReads, keyReads int
}

func (s *p32CountingRows) RowKey(i int) uint64 { s.keyReads++; return s.TableRows.RowKey(i) }
func (s *p32CountingRows) CellText(i int, key uint64) string {
	s.cellReads++
	return s.TableRows.CellText(i, key)
}
func (st *p32PreviewView) counters() *p32CountingRows { return st.baseSrc.(*p32CountingRows) }

func newP32LazyPreviewView(d *nativeWindow, provider *p32RowProvider, labels []string) *p32PreviewView {
	st := newP32PreviewViewCore(provider, labels)
	st.baseSrc = &p32CountingRows{TableRows: st.baseSrc}
	st.d = d
	st.standalone = true
	st.rebuildViewIndex(true)
	st.initialMatched = st.view.Count()
	st.applySortIndicator()
	return st
}

// p32DrawTableOnce 在真实隔离桌面 host 窗口内画一帧 Table.Draw，返回该帧的 CellText 读取增量。
func p32DrawTableOnce(t *testing.T, st *p32PreviewView, box gfx.Rect) int {
	t.Helper()
	before := st.counters().cellReads
	err := host.Run(func(a *host.App) error {
		v := &p32OneDrawView{}
		v.draw = func(f *host.Frame) {
			st.table.Draw(f, host.WidgetID(7001), p32CmdTable, box, st.cols, st.view.Len(), &st.view)
		}
		w, err := a.Open(host.Options{
			Title:  "P32 single table draw",
			Width:  max(int32(640), box.Right-box.Left+80),
			Height: max(int32(480), box.Bottom-box.Top+140),
			Theme:  gfx.DefaultTheme(false),
		}, v)
		if err != nil {
			return err
		}
		w.Close()
		return nil
	})
	if err != nil {
		t.Fatalf("p32DrawTableOnce host.Run: %v", err)
	}
	return int(st.counters().cellReads - before)
}

func p32TSVEscapeOracle(s string) string {
	if strings.ContainsAny(s, "\t\r\n\"") {
		return "\"" + strings.ReplaceAll(s, "\"", "\"\"") + "\""
	}
	return s
}

// p32MappedRichSnapshot 包含中文、多行、引号、Tab、空串、NULL、0、二进制样式文本与重复值。
func p32MappedRichSnapshot() *resultSnapshot {
	cols := []column{
		{key: "c0", label: "名称", typ: colText},
		{key: "c1", label: "数量", typ: colNumber},
		{key: "c2", label: "备注", typ: colText},
		{key: "c3", label: "标志", typ: colText},
	}
	texts := []string{
		"甲\t中文", "乙\"引号\"", "", "甲\n换行", "甲\r\n回车换行", "普通", "甲中文", "乙普通", "", "甲", "0", "中文尾",
	}
	nums := []string{"10", "2", "10.5", "10.50", "-3", "1,000", "0", "2", "10", "", "7", "2"}
	rows := make([]cellRow, len(texts))
	nulls := make([]map[string]bool, len(texts))
	for i := range rows {
		rows[i] = cellRow{"c0": texts[i], "c1": nums[i], "c2": "普通备注", "c3": "普通\t文本"}
		nulls[i] = map[string]bool{}
	}
	rows[0]["c2"], nulls[0]["c2"] = "", false
	rows[1]["c2"] = "多行\n备注\"引号\""
	rows[2]["c2"], nulls[2]["c2"] = "", false
	rows[3]["c2"], nulls[3]["c2"] = "", true // NULL
	rows[5]["c2"], nulls[5]["c2"] = "二进制00FF", false
	rows[6]["c2"] = "" // 又一空串
	rows[4]["c2"] = "含\"引号\"与\t制表"
	nulls[9]["c1"] = true // c1 第 9 行 NULL

	return &resultSnapshot{status: statusDone, columns: cols, rows: rows, nulls: nulls}
}

func p32ViewSourceIndices(st *p32PreviewView) []int {
	n := st.view.Len()
	out := make([]int, n)
	for i := 0; i < n; i++ {
		out[i] = st.view.SourceIndex(i)
	}
	return out
}

func TestP32StableKeysDuplicateLabelsAndValueSemantics(t *testing.T) {
	res := &resultSnapshot{
		status:  statusDone,
		columns: []column{{key: "a", label: "dup", typ: colText}, {key: "b", label: "dup", typ: colText}, {key: "c", label: "bin", typ: colText}},
		rows: []cellRow{
			{"a": "left", "b": "right", "c": "0"},
			{"a": "", "b": "0", "c": "00FF"},
		},
		nulls: []map[string]bool{{}, {"a": true}},
	}
	provider := newP32SnapshotProvider(res)
	base := provider
	if base.CellText(0, 1<<32|1) != "" {
		t.Fatal("invalid column key truncated")
	}
	if base.RowKey(0) != 1 || base.RowKey(1) != 2 || base.RowKey(-1) != 0 || base.RowKey(99) != 0 {
		t.Fatalf("row keys wrong: %d %d %d %d", base.RowKey(0), base.RowKey(1), base.RowKey(-1), base.RowKey(99))
	}
	k0, k1 := p32ColKeyOf(0), p32ColKeyOf(1)
	if k0 != 1 || k1 != 2 || p32ColKeyOf(-1) != 0 {
		t.Fatalf("col keys invalid: %d %d", k0, k1)
	}
	if base.CellText(0, k0) != "left" || base.CellText(0, k1) != "right" {
		t.Fatalf("duplicate label columns mixed: %q %q", base.CellText(0, k0), base.CellText(0, k1))
	}
	if v, isNull := cellOriginal(res, 1, "a"); !isNull || v != nullMarker {
		t.Fatalf("NULL semantics lost: %q null=%v", v, isNull)
	}
	if v, isNull := cellOriginal(res, 1, "b"); isNull || v != "0" {
		t.Fatalf("0 semantics lost: %q null=%v", v, isNull)
	}
	if base.CellText(1, k0) != nullMarker || base.CellText(1, k1) != "0" {
		t.Fatalf("NULL and 0 mixed in TableRows: %q %q", base.CellText(1, k0), base.CellText(1, k1))
	}

	cols := []widget.Column{{Key: k0, Label: "dup"}, {Key: k1, Label: "dup"}}
	if !widget.MoveColumn(cols, k1, 0) {
		t.Fatal("MoveColumn failed")
	}
	if cols[0].Key != k1 || base.CellText(0, cols[0].Key) != "right" || base.CellText(0, cols[1].Key) != "left" {
		t.Fatalf("reordered columns lost stable identity: %+v", cols)
	}

	raw := &core.ResultSnapshot{
		Columns: []core.Column{{Name: "x", TypeName: "text"}, {Name: "x", TypeName: "bytea"}, {Name: "x", TypeName: "int8"}},
		Rows: []core.Row{
			{{Value: nil, Text: "should-not-appear"}, {Value: "", Text: ""}, {Value: []byte{0, 255}, Text: "00FF"}},
			{{Value: int64(0), Text: "0"}, {Value: "abc", Text: "abc"}, {Value: []byte{1, 2, 3}, Text: "010203"}},
		},
	}
	rawSnap := &resultSnapshot{
		status: statusDone, raw: raw,
		columns: []column{{key: "0", label: "x", typ: colText}, {key: "1", label: "x", typ: colText}, {key: "2", label: "x", typ: colText}},
	}
	rb := newP32SnapshotProvider(rawSnap)
	if got := rb.CellText(0, p32ColKeyOf(0)); got != nullMarker {
		t.Fatalf("raw NULL not marker: %q", got)
	}
	if got := rb.CellText(0, p32ColKeyOf(1)); got != "" {
		t.Fatalf("raw empty string got %q", got)
	}
	if got := rb.CellText(0, p32ColKeyOf(2)); got != "00FF" {
		t.Fatalf("raw binary text got %q", got)
	}
	if got := rb.CellText(1, p32ColKeyOf(0)); got != "0" {
		t.Fatalf("raw int zero got %q", got)
	}
	if rawSnap.isNull(0, "1") || !rawSnap.isNull(0, "0") {
		t.Fatal("raw isNull flags wrong")
	}
}

func TestP32FilterMultiColumnANDModesNullAndClear(t *testing.T) {
	res := p32MappedRichSnapshot()
	labels := make([]string, len(res.columns))
	for i, c := range res.columns {
		labels[i] = c.label
	}
	st := newP32LazyPreviewView(nil, newP32SnapshotProvider(res), labels)
	total := res.rowCount()

	if st.view.Len() != total || st.view.SourceIndex(3) != 3 || st.view.RowKey(3) != p32RowKeyOf(3) {
		t.Fatalf("initial identity broken: len=%d", st.view.Len())
	}

	st.slots[0].colKey = p32ColKeyOf(0)
	st.slots[0].mode = widget.FilterContains
	st.slots[0].edit.Value = "甲"
	st.slots[1].colKey = p32ColKeyOf(1)
	st.slots[1].mode = widget.FilterExact
	st.slots[1].edit.Value = "10"
	if st.view.Len() != total {
		t.Fatal("editing draft filter triggered rebuild before apply")
	}
	if err := st.applyFilters(); err != nil {
		t.Fatalf("applyFilters: %v", err)
	}
	var wantAND []int
	for r := 0; r < total; r++ {
		t0, _ := cellOriginal(res, r, res.columns[0].key)
		t1, _ := cellOriginal(res, r, res.columns[1].key)
		if strings.Contains(strings.ToLower(t0), strings.ToLower("甲")) && strings.EqualFold(t1, "10") {
			wantAND = append(wantAND, r)
		}
	}
	if len(wantAND) == 0 || !slices.Equal(p32ViewSourceIndices(st), wantAND) {
		t.Fatalf("2-col AND mismatch got %v want %v", p32ViewSourceIndices(st), wantAND)
	}
	if st.table.Offset != 0 {
		t.Fatalf("filter did not reset to top: Offset=%d", st.table.Offset)
	}

	// 单项清除 slot1：仅保留 slot0 的「包含甲」，空包含条件不残留。
	st.clearFilterSlot(1)
	if !strings.Contains(st.notice, "剩余 1 个条件") {
		t.Errorf("clear used old filter count: %q", st.notice)
	}
	if !st.slots[0].appliedOK || st.slots[1].appliedOK {
		t.Fatalf("clear slot flags wrong: %+v", st.slots)
	}
	var wantOnly0 []int
	for r := 0; r < total; r++ {
		t0, _ := cellOriginal(res, r, res.columns[0].key)
		if strings.Contains(t0, "甲") {
			wantOnly0 = append(wantOnly0, r)
		}
	}
	if !slices.Equal(p32ViewSourceIndices(st), wantOnly0) {
		t.Fatalf("FilterContains empty after clear not unset: %v want %v", p32ViewSourceIndices(st), wantOnly0)
	}

	// 精确空串只匹配空串（不匹配 NULL）；精确 NULL 标记只匹配 NULL。
	st.slots[0].colKey = p32ColKeyOf(2)
	st.slots[0].mode = widget.FilterExact
	st.slots[0].edit.Value = ""
	if err := st.applyFilters(); err != nil {
		t.Fatal(err)
	}
	var wantEmpty []int
	nullCount := 0
	for r := 0; r < total; r++ {
		v, isNull := cellOriginal(res, r, res.columns[2].key)
		if isNull {
			nullCount++
		} else if v == "" {
			wantEmpty = append(wantEmpty, r)
		}
	}
	if len(wantEmpty) == 0 || nullCount == 0 || len(wantEmpty) == nullCount {
		t.Fatalf("fixture must distinguish empty strings (%d) and NULLs (%d)", len(wantEmpty), nullCount)
	}
	if !slices.Equal(p32ViewSourceIndices(st), wantEmpty) {
		t.Fatalf("FilterExact empty matched wrong rows: %v want %v", p32ViewSourceIndices(st), wantEmpty)
	}
	st.slots[0].edit.Value = nullMarker
	if err := st.applyFilters(); err != nil {
		t.Fatal(err)
	}
	var wantNull []int
	for r := 0; r < total; r++ {
		if res.isNull(r, "c2") {
			wantNull = append(wantNull, r)
		}
	}
	if !slices.Equal(p32ViewSourceIndices(st), wantNull) || len(wantNull) != nullCount {
		t.Fatalf("FilterExact NULL marker matched wrong rows: %v want %v", p32ViewSourceIndices(st), wantNull)
	}

	// 单项清除保留另一槽「上次已应用」条件，不受其后未应用草稿修改影响。
	st.slots[1].colKey = p32ColKeyOf(0)
	st.slots[1].mode = widget.FilterContains
	st.slots[1].edit.Value = "乙"
	if err := st.applyFilters(); err != nil {
		t.Fatal(err)
	}
	st.slots[1].edit.Value = "完全不匹配的草稿词" // 未点击应用
	st.clearFilterSlot(0)
	wantSlot1Applied := 0
	for r := 0; r < total; r++ {
		t0, _ := cellOriginal(res, r, res.columns[0].key)
		if strings.Contains(t0, "乙") {
			wantSlot1Applied++
		}
	}
	if wantSlot1Applied == 0 || st.view.Len() != wantSlot1Applied {
		t.Fatalf("single clear lost other applied condition or used unapplied draft: got %d want %d", st.view.Len(), wantSlot1Applied)
	}
	st.clearAllFilters()
	if !st.filters.Empty() || st.view.Len() != total {
		t.Fatalf("clearAllFilters did not restore full view: len=%d total=%d", st.view.Len(), total)
	}

	// 大小写敏感与不敏感分开验证。
	caseRows := []string{"Alpha", "alpha", "ALPHA", "beta"}
	cp := &p32RowProvider{
		rowCount: len(caseRows), colCount: 1,
		readCell: func(r, c int) (string, bool) { return caseRows[r], false },
	}
	cs := newP32LazyPreviewView(nil, cp, []string{"v"})
	cs.slots[0].colKey = p32ColKeyOf(0)
	cs.slots[0].mode = widget.FilterContains
	cs.slots[0].edit.Value = "alpha"
	cs.slots[0].caseSens = false
	_ = cs.applyFilters()
	if cs.view.Len() != 3 {
		t.Fatalf("case-insensitive contains matched %d want 3", cs.view.Len())
	}
	cs.slots[0].caseSens = true
	_ = cs.applyFilters()
	if cs.view.Len() != 1 || cs.view.SourceIndex(0) != 1 {
		t.Fatalf("case-sensitive contains matched wrong rows: %v", p32ViewSourceIndices(cs))
	}

	// 筛选后 Draw 不重建筛选、不扫描全表。
	st.slots[0].colKey = p32ColKeyOf(0)
	st.slots[0].mode = widget.FilterContains
	st.slots[0].edit.Value = "甲"
	_ = st.applyFilters()
	boxRect := gfx.Rect{Left: 0, Top: 0, Right: 640, Bottom: 400}
	_ = p32DrawTableOnce(t, st, boxRect)
	st.table.Offset = 0
	reads := p32DrawTableOnce(t, st, boxRect)
	if reads == 0 || reads > st.table.Visible*len(st.cols)+8 {
		t.Fatalf("filtered Draw read %d cells for viewport visible=%d", reads, st.table.Visible)
	}
}

func TestP32SortStableNumericAndFilteredReorderedExactCopy(t *testing.T) {
	d := detailModalWindow(t)
	defer d.closeModal()
	res := p32MappedRichSnapshot()
	labels := make([]string, len(res.columns))
	for i, c := range res.columns {
		labels[i] = c.label
	}

	// 数值稳定排序独立预言机。
	valOf := func(r int) (float64, bool) {
		if res.isNull(r, "c1") {
			return 0, true
		}
		v, err := strconv.ParseFloat(strings.ReplaceAll(res.rows[r]["c1"], ",", ""), 64)
		if err != nil {
			t.Fatalf("fixture numeric parse row %d: %v", r, err)
		}
		return v, false
	}
	for _, asc := range []bool{true, false} {
		want := make([]int, res.rowCount())
		for i := range want {
			want[i] = i
		}
		sort.SliceStable(want, func(i, j int) bool {
			a, na := valOf(want[i])
			b, nb := valOf(want[j])
			cmp := 0
			if na && nb {
				cmp = 0
			} else if na {
				cmp = -1
			} else if nb {
				cmp = 1
			} else if a < b {
				cmp = -1
			} else if a > b {
				cmp = 1
			}
			if asc {
				return cmp < 0
			}
			return cmp > 0
		})
		st := newP32LazyPreviewView(d, newP32SnapshotProvider(res), labels)
		st.sortByColumnKey(p32ColKeyOf(1)) // 第一次升序
		if !asc {
			st.sortByColumnKey(p32ColKeyOf(1)) // 第二次降序
		}
		if got := p32ViewSourceIndices(st); !slices.Equal(got, want) {
			t.Fatalf("numeric stable sort asc=%v got %v want %v", asc, got, want)
		}
	}

	// 筛选 + 排序 + 列移动 + 隐藏列后精确 TSV 复制与反例。
	st2 := newP32LazyPreviewView(d, newP32SnapshotProvider(res), labels)
	st2.slots[0].colKey = p32ColKeyOf(0)
	st2.slots[0].mode = widget.FilterContains
	st2.slots[0].edit.Value = "甲"
	if err := st2.applyFilters(); err != nil {
		t.Fatal(err)
	}
	if st2.view.Len() < 4 {
		t.Fatalf("fixture filter left too few rows: %d", st2.view.Len())
	}
	st2.sortByColumnKey(p32ColKeyOf(1))
	st2.sortByColumnKey(p32ColKeyOf(1)) // 降序
	kC2, kC3 := p32ColKeyOf(2), p32ColKeyOf(3)
	if !widget.MoveColumn(st2.cols, kC2, 0) {
		t.Fatal("MoveColumn c2->0 failed")
	}
	for i := range st2.cols {
		if st2.cols[i].Key == kC3 {
			st2.cols[i].Hidden = true
		}
	}
	st2.table.Horizontal = true
	st2.table.Offset = 0
	p32DrawTableOnce(t, st2, gfx.Rect{Left: 0, Top: 0, Right: 900, Bottom: 480})

	r0, r1 := 1, min(3, st2.view.Len()-1)
	visKeys := []uint64{}
	for _, c := range st2.cols {
		if !c.Hidden {
			visKeys = append(visKeys, c.Key)
		}
	}
	if len(visKeys) != 3 {
		t.Fatalf("expected 3 non-hidden columns got %v", visKeys)
	}
	cr1, ok1 := st2.table.CellRect(st2.view.RowKey(r0), visKeys[0])
	cr2, ok2 := st2.table.CellRect(st2.view.RowKey(r1), visKeys[len(visKeys)-1])
	if !ok1 || !ok2 {
		t.Fatalf("CellRect missing for endpoints: %v %v", ok1, ok2)
	}
	pt1 := gfx.Point{X: (cr1.Left + cr1.Right) / 2, Y: (cr1.Top + cr1.Bottom) / 2}
	pt2 := gfx.Point{X: (cr2.Left + cr2.Right) / 2, Y: (cr2.Top + cr2.Bottom) / 2}
	if !st2.table.SelectCellAt(&st2.view, st2.view.Len(), pt1, false) ||
		!st2.table.SelectCellAt(&st2.view, st2.view.Len(), pt2, true) {
		t.Fatal("SelectCellAt endpoints failed")
	}
	selR, selC := st2.cells.Size(st2.cols)
	wantRows := r1 - r0 + 1
	if selR != wantRows || selC != 3 {
		t.Fatalf("selection size = (%d,%d) want (%d,3)", selR, selC, wantRows)
	}

	var wantSB strings.Builder
	for i := r0; i <= r1; i++ {
		srcRow := st2.view.SourceIndex(i)
		fields := make([]string, 0, len(visKeys))
		for _, col := range st2.cols {
			if col.Hidden {
				continue
			}
			srcCol := int(col.Key) - 1 // p32ColKeyOf 的逆变换
			val, isNull := cellOriginal(res, srcRow, res.columns[srcCol].key)
			if isNull {
				val = nullMarker
			}
			fields = append(fields, p32TSVEscapeOracle(val))
		}
		wantSB.WriteString(strings.Join(fields, "\t"))
		wantSB.WriteString("\r\n")
	}
	wantTSV := wantSB.String()

	// 反例：未筛选或未按当前视图/列顺序会得到完全不同的文本。
	var wrongSB strings.Builder
	for _, srcRow := range p32AllSourceRows(res) {
		fields := []string{}
		for _, c := range res.columns {
			v, isNull := cellOriginal(res, srcRow, c.key)
			if isNull {
				v = nullMarker
			}
			fields = append(fields, p32TSVEscapeOracle(v))
		}
		wrongSB.WriteString(strings.Join(fields, "\t") + "\r\n")
	}
	if wrongSB.String() == wantTSV {
		t.Fatal("counter-example wrong naive TSV equals expected; fixture too weak")
	}

	prevClip := clipboardWriter
	defer func() { clipboardWriter = prevClip }()
	clip := "sentinel"
	clipboardWriter = func(_ uintptr, text string) bool { clip = text; return true }
	if !st2.copySelection(nil) {
		t.Fatalf("copySelection failed: %s", st2.notice)
	}
	if clip != wantTSV {
		t.Fatalf("TSV mismatch after filter/sort/reorder/hide:\ngot  %q\nwant %q", clip, wantTSV)
	}

	// 用框架 ParseTableTSV 独立往返解析，验证多行/引号/Tab/中文转义正确、行列数精确。
	parsed, err := widget.ParseTableTSV(clip, widget.TableTextLimits{MaxBytes: p32CopyMaxBytes, MaxCells: p32CopyMaxCells})
	if err != nil || len(parsed) != wantRows {
		t.Fatalf("round-trip ParseTableTSV failed err=%v rows=%d want %d", err, len(parsed), wantRows)
	}
	for i := range parsed {
		if len(parsed[i]) != 3 {
			t.Fatalf("parsed row %d width %d want 3", i, len(parsed[i]))
		}
		srcRow := st2.view.SourceIndex(r0 + i)
		colIdx := 0
		for _, col := range st2.cols {
			if col.Hidden {
				continue
			}
			srcCol := int(col.Key) - 1
			val, isNull := cellOriginal(res, srcRow, res.columns[srcCol].key)
			if isNull {
				val = nullMarker
			}
			if parsed[i][colIdx] != val {
				t.Fatalf("round-trip cell mismatch r%d c%d got %q want %q", i, colIdx, parsed[i][colIdx], val)
			}
			colIdx++
		}
	}

	// Ctrl+C 通过 KeyView 与 CopyView 路径均复制同一份选区（不误用原网格未筛选导出）。
	for _, mode := range []string{"key", "copyview"} {
		clip = ""
		if mode == "key" {
			if !st2.Key(nil, host.KeyEvent{Key: 'C', Ctrl: true}) {
				t.Fatal("Ctrl+C Key returned false")
			}
		} else {
			st2.Copy(nil, 1, p32CmdTable)
		}
		if clip != wantTSV {
			t.Fatalf("%s copied different text: %q want %q", mode, clip, wantTSV)
		}
	}
}

func p32AllSourceRows(res *resultSnapshot) []int {
	out := make([]int, res.rowCount())
	for i := range out {
		out[i] = i
	}
	return out
}

func TestP32CopyLimitsCellsBytesAndWriterFailureKeepClipboard(t *testing.T) {
	d := detailModalWindow(t)
	defer d.closeModal()
	prevClip := clipboardWriter
	defer func() { clipboardWriter = prevClip }()

	clip := "initial-clipboard-sentinel"
	writerCalls := 0
	clipboardWriter = func(_ uintptr, text string) bool {
		writerCalls++
		clip = text
		return true
	}

	drawTable := func(st *p32PreviewView) {
		box := gfx.Rect{Left: 0, Top: 0, Right: 1200, Bottom: 2000}
		st.table.Horizontal = true
		p32DrawTableOnce(t, st, box)
	}
	selViewRect := func(st *p32PreviewView, r0, c0Pos, r1, c1Pos int) {
		// 通过可见行/列键定位真实矩形。
		keys := []uint64{}
		for _, col := range st.cols {
			if !col.Hidden {
				keys = append(keys, col.Key)
			}
		}
		cr0, ok0 := st.table.CellRect(st.view.RowKey(r0), keys[c0Pos])
		cr1, ok1 := st.table.CellRect(st.view.RowKey(r1), keys[c1Pos])
		if !ok0 || !ok1 {
			t.Fatalf("CellRect missing for (%d,%d)..(%d,%d): %v %v", r0, c0Pos, r1, c1Pos, ok0, ok1)
		}
		p0 := gfx.Point{X: (cr0.Left + cr0.Right) / 2, Y: (cr0.Top + cr0.Bottom) / 2}
		p1 := gfx.Point{X: (cr1.Left + cr1.Right) / 2, Y: (cr1.Top + cr1.Bottom) / 2}
		if !st.table.SelectCellAt(&st.view, st.view.Len(), p0, false) || !st.table.SelectCellAt(&st.view, st.view.Len(), p1, true) {
			t.Fatal("SelectCellAt failed")
		}
	}

	smallPool := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	// 恰好 4,096 格（1024×4）允许复制。
	s4k := newP32LazyPreviewView(d, lazyStringPoolProvider(1024, 4, smallPool), nil)
	if !s4k.Key(nil, host.KeyEvent{Key: 'A', Ctrl: true}) {
		t.Fatal("Ctrl+A failed on 1024x4")
	}
	rows, colsN := s4k.cells.Size(s4k.cols)
	if rows != 1024 || colsN != 4 {
		t.Fatalf("select-all size (%d,%d) want (1024,4)", rows, colsN)
	}
	txt4k, r4, c4, err := p32BuildSelectionTSV(&s4k.cells, &s4k.view, s4k.view.Len(), s4k.cols)
	if err != nil || r4 != 1024 || c4 != 4 {
		t.Fatalf("exact 4096 cells should succeed: err=%v (%d,%d)", err, r4, c4)
	}
	parsed, perr := widget.ParseTableTSV(txt4k, widget.TableTextLimits{MaxBytes: p32CopyMaxBytes, MaxRows: 2000, MaxCols: 16, MaxCells: 10000})
	if perr != nil || len(parsed) != 1024 || len(parsed[0]) != 4 {
		t.Fatalf("4096 TSV round-trip mismatch: err=%v rows=%d", perr, len(parsed))
	}
	beforeCalls := writerCalls
	if !s4k.copySelection(nil) || writerCalls != beforeCalls+1 {
		t.Fatalf("copySelection did not invoke clipboard writer on valid 4096 cells: %s", s4k.notice)
	}

	// 超 1 行（4100 格）超限：O(1) 预检 0 次 CellText，剪贴板不变。
	sOver := newP32LazyPreviewView(d, lazyStringPoolProvider(1025, 4, smallPool), nil)
	sOver.Key(nil, host.KeyEvent{Key: 'A', Ctrl: true})
	sOver.counters().cellReads = 0
	clipBefore, callsBefore := clip, writerCalls
	if sOver.copySelection(nil) {
		t.Fatal("4100-cell selection unexpectedly copied")
	}
	if _, _, _, err := p32BuildSelectionTSV(&sOver.cells, &sOver.view, sOver.view.Len(), sOver.cols); !errors.Is(err, errP32CopyLimitCells) {
		t.Fatalf("expected ErrP32CopyLimitCells got %v", err)
	}
	if sOver.counters().cellReads != 0 {
		t.Fatalf("cell-limit precheck read %d cells before rejecting", sOver.counters().cellReads)
	}
	if writerCalls != callsBefore || clip != clipBefore || !sOver.noticeErr {
		t.Fatalf("over-cell-limit failure touched clipboard or hid error: calls %d->%d errNotice=%v", callsBefore, writerCalls, sOver.noticeErr)
	}

	// 超列数上限（1 行 × 4200 列）亦由 386 安全算术提前拦截。
	sWide := newP32LazyPreviewView(d, lazyStringPoolProvider(1, 4200, smallPool), nil)
	sWide.Key(nil, host.KeyEvent{Key: 'A', Ctrl: true})
	sWide.counters().cellReads = 0
	if _, _, _, err := p32BuildSelectionTSV(&sWide.cells, &sWide.view, sWide.view.Len(), sWide.cols); !errors.Is(err, errP32CopyLimitCells) {
		t.Fatalf("4200-col selection err=%v want cell limit", err)
	}
	if sWide.counters().cellReads != 0 {
		t.Fatal("wide limit precheck read cells")
	}

	// 字节限额（4 MiB）：恰好不超过的字节可写，下一行超出则完整拒绝且剪贴板保持上一次内容。
	cellStrs := []string{
		strings.Repeat("A", 70*1024), strings.Repeat("B", 70*1024),
		strings.Repeat("C", 70*1024), strings.Repeat("D", 70*1024),
	}
	rowBytes := int64(4*70*1024 + 3 + 2) // 4 格 + 3 个 Tab + CRLF
	fitRows := int(int64(p32CopyMaxBytes) / rowBytes)
	sByte := newP32LazyPreviewView(d, lazyStringPoolProvider(fitRows+2, 4, cellStrs), nil)
	drawTable(sByte)
	selViewRect(sByte, 0, 0, fitRows-1, 3)
	clipBeforeOK, _, _, err := p32BuildSelectionTSV(&sByte.cells, &sByte.view, sByte.view.Len(), sByte.cols)
	if err != nil || len(clipBeforeOK) == 0 || len(clipBeforeOK) > p32CopyMaxBytes {
		t.Fatalf("within-byte-limit selection rejected: err=%v bytes=%d limit=%d", err, len(clipBeforeOK), p32CopyMaxBytes)
	}
	if !sByte.copySelection(nil) {
		t.Fatalf("copySelection within byte limit failed: %s", sByte.notice)
	}
	savedClip := clip
	selViewRect(sByte, 0, 0, fitRows, 3) // 多一行字节数超过 4 MiB
	if sByte.copySelection(nil) {
		t.Fatal("over-byte-limit selection unexpectedly copied")
	}
	if _, _, _, err := p32BuildSelectionTSV(&sByte.cells, &sByte.view, sByte.view.Len(), sByte.cols); !errors.Is(err, errP32CopyLimitBytes) {
		t.Fatalf("over byte limit err=%v want errP32CopyLimitBytes", err)
	}
	if clip != savedClip {
		t.Fatalf("clipboard changed after byte-limit failure (partial write?): before len=%d after len=%d", len(savedClip), len(clip))
	}

	// 剪贴板写入器自身失败（如被占用）：返回 false、提示错误且不产生部分写入。
	clipboardWriter = func(_ uintptr, text string) bool { return false }
	selViewRect(sByte, 0, 0, 0, 1)
	clipSentinel := clip
	if sByte.copySelection(nil) {
		t.Fatal("failing clipboard writer reported success")
	}
	if clip != clipSentinel || !sByte.noticeErr {
		t.Fatalf("clipboard writer failure changed clip or lost error notice: notice=%q", sByte.notice)
	}
}

func lazyStringPoolProvider(n, cols int, pool []string) *p32RowProvider {
	if len(pool) == 0 {
		pool = []string{"x"}
	}
	return &p32RowProvider{
		rowCount: n, colCount: cols,
		readCell: func(r, c int) (string, bool) { return pool[(r*7+c*13)%len(pool)], false },
		compare: func(a, b, col int) int {
			return strings.Compare(pool[(a*7+col*13)%len(pool)], pool[(b*7+col*13)%len(pool)])
		},
	}
}

func TestP32MillionLazySourceViewportAndGuards(t *testing.T) {
	pool := make([]string, 128)
	for i := range pool {
		pool[i] = fmt.Sprintf("fixed-pool-value-%d", i)
	}
	const n = 1_000_000
	reads, minRow, maxRow := 0, 0, 0
	resetReads := func() { reads = 0; minRow = 1 << 30; maxRow = -1 }
	provider := &p32RowProvider{
		rowCount: n, colCount: 4,
		readCell: func(r, c int) (string, bool) {
			reads++
			if r < minRow {
				minRow = r
			}
			if r > maxRow {
				maxRow = r
			}
			return pool[(r+c*13)%len(pool)], false
		},
	}
	labels := []string{"C0", "C1", "C2", "C3"}
	d := detailModalWindow(t)
	defer d.closeModal()
	st := newP32LazyPreviewView(d, provider, labels)
	st.table.Horizontal = true
	if st.view.Len() != n || st.view.SourceIndex(12345) != 12345 || st.view.RowKey(12345) != p32RowKeyOf(12345) {
		t.Fatalf("million identity index not lazy: len=%d", st.view.Len())
	}
	if len(pool) != 128 {
		t.Fatal("fixture pool grew")
	}

	box := gfx.Rect{Left: 0, Top: 0, Right: 720, Bottom: 360}
	resetReads()
	p32DrawTableOnce(t, st, box)
	if st.table.Visible <= 0 || reads <= 0 || reads > st.table.Visible*4+8 || minRow < 0 || maxRow >= st.table.Visible {
		t.Fatalf("first frame on 1M rows not viewport-only: reads=%d range=[%d,%d] visible=%d", reads, minRow, maxRow, st.table.Visible)
	}
	t.Logf("P32 lazy 1M first frame: reads=%d range=[%d,%d] visible=%d", reads, minRow, maxRow, st.table.Visible)

	st.table.Offset = 700_000
	resetReads()
	p32DrawTableOnce(t, st, box)
	if reads > st.table.Visible*4+8 || minRow < 700_000 || maxRow >= 700_000+st.table.Visible+2 {
		t.Fatalf("scrolled draw on 1M rows read outside viewport: reads=%d range=[%d,%d]", reads, minRow, maxRow)
	}

	// Ctrl+A O(1) 全选：0 次单元格文本读取；随后超限复制在预检阶段拒绝且 0 次读取。
	resetReads()
	if !st.Key(nil, host.KeyEvent{Key: 'A', Ctrl: true}) {
		t.Fatal("Ctrl+A on 1M rows failed")
	}
	sr, sc := st.cells.Size(st.cols)
	if sr != n || sc != 4 || reads != 0 {
		t.Fatalf("Ctrl+A 1M not O(1): size=(%d,%d) cellReads=%d", sr, sc, reads)
	}
	prevClip := clipboardWriter
	defer func() { clipboardWriter = prevClip }()
	writerCalls := 0
	clipboardWriter = func(_ uintptr, text string) bool { writerCalls++; return true }
	resetReads()
	if st.copySelection(nil) {
		t.Fatal("1M select-all copy unexpectedly succeeded")
	}
	if reads != 0 || writerCalls != 0 {
		t.Fatalf("over-limit copy after 1M select-all did work: reads=%d writerCalls=%d", reads, writerCalls)
	}
	t.Logf("P32 lazy 1M Ctrl+A and over-limit rejection: cellReads=%d clipboardWrites=%d", reads, writerCalls)

	// 真实窗口内悬停/滚轮重绘也保持视口有界读取。
	realErr := host.Run(func(a *host.App) error {
		stReal := newP32LazyPreviewView(d, provider, labels)
		stReal.table.Horizontal = true
		w, err := a.Open(host.Options{Title: "P32 lazy 1M viewport", Width: 800, Height: 480, Theme: gfx.DefaultTheme(false)}, stReal)
		if err != nil {
			return err
		}
		defer w.Close()
		hwnd := p32ActiveHWND()
		w.Invalidate()
		wapi.UpdateWindow(hwnd)
		if stReal.table.Visible <= 0 {
			return fmt.Errorf("real lazy window drew no visible rows")
		}
		resetReads()
		for i := 0; i < 8; i++ {
			pt := wapi.POINT{X: stReal.rects.tableBox.Left + 40 + int32(i)*20, Y: stReal.rects.tableBox.Top + 60}
			wapi.SendMessageW(hwnd, 0x0200, 0, packPoint16(pt)) // WM_MOUSEMOVE 悬停
			w.Invalidate()
			wapi.UpdateWindow(hwnd)
		}
		hoverReads := reads
		// 滚轮：lp 为屏幕坐标，先 ClientToScreen 转换。
		wpt := wapi.POINT{X: int32(stReal.rects.tableBox.Left + 80), Y: int32(stReal.rects.tableBox.Top + 80)}
		wapi.ClientToScreen(hwnd, &wpt)
		beforeOff := stReal.table.Offset
		wapi.SendMessageW(hwnd, 0x020A, uintptr(65536-120)<<16, packPoint16(wpt))
		wapi.UpdateWindow(hwnd)
		if stReal.table.Offset <= beforeOff {
			return fmt.Errorf("real wheel did not scroll lazy table: offset %d -> %d", beforeOff, stReal.table.Offset)
		}
		t.Logf("P32 lazy 1M real window: 8 hover+draw reads=%d, wheel offset %d->%d", hoverReads, beforeOff, stReal.table.Offset)
		if hoverReads > 8*(stReal.table.Visible*4+16) {
			return fmt.Errorf("hover on 1M rows read too many cells: %d", hoverReads)
		}
		return nil
	})
	if realErr != nil {
		t.Fatalf("host.Run lazy window: %v", realErr)
	}
}

func TestP32MillionConditionalIndexRebuildSeparate(t *testing.T) {
	pool := make([]string, 128)
	for i := range pool {
		pool[i] = fmt.Sprintf("pool-item-%03d", i)
	}
	pool[7] = "TOKEN_HIT"
	const n = 1_000_000
	provider := &p32RowProvider{
		rowCount: n, colCount: 2,
		readCell: func(r, c int) (string, bool) {
			if c == 0 {
				return pool[(r+13)%len(pool)], false
			}
			return pool[(r*5+c)%len(pool)], false
		},
	}
	st := newP32LazyPreviewView(nil, provider, []string{"K", "V"})
	st.table.Horizontal = true
	st.slots[0].colKey = p32ColKeyOf(0)
	st.slots[0].mode = widget.FilterExact
	st.slots[0].edit.Value = "TOKEN_HIT"
	st.slots[0].caseSens = true
	// 目标列 0 命中条件：(row+13)%128 == 7 → row%128 == 122。
	want := 0
	for r := 122; r < n; r += 128 {
		want++
	}
	if want <= 100 {
		t.Fatalf("unexpected target residue math want=%d", want)
	}
	if err := st.applyFilters(); err != nil || st.view.Len() != want {
		t.Fatalf("conditional filter view len=%d want %d err=%v", st.view.Len(), want, err)
	}
	// 带条件索引重建单独测量（不进 Draw 计时）。
	st.counters().cellReads = 0
	start := time.Now()
	st.rebuildViewIndex(true)
	rebuildDur := time.Since(start)
	rebuildReads := st.counters().cellReads
	if rebuildReads != n {
		t.Fatalf("single-condition rebuild cell reads=%d want %d", rebuildReads, n)
	}
	t.Logf("P32 1M conditional index rebuild (separate from draw): duration_ms=%.2f cell_text_reads=%d matched=%d", float64(rebuildDur.Microseconds())/1000.0, rebuildReads, want)

	// 重建后的多次绘制绝不重扫索引或源。
	box := gfx.Rect{Left: 0, Top: 0, Right: 640, Bottom: 360}
	totalDrawReads := 0
	for _, off := range []int{0, want / 2, max(0, want-5)} {
		st.table.Offset = off
		totalDrawReads += p32DrawTableOnce(t, st, box)
	}
	if totalDrawReads == 0 || totalDrawReads > 3*st.table.Visible*2+24 || st.view.Len() != want {
		t.Fatalf("post-filter draws re-scanned source: reads=%d", totalDrawReads)
	}
	t.Logf("P32 1M post-filter 3 viewport draws cell_text_reads=%d (filtered rows=%d)", totalDrawReads, want)
}

func p32BenchProvider(n int) (*p32RowProvider, []string) {
	pool := make([]string, 128)
	for i := range pool {
		if i%4 == 0 {
			pool[i] = fmt.Sprintf("needle pool value %03d", i)
		} else {
			pool[i] = fmt.Sprintf("plain pool value %03d", i)
		}
	}
	// pool[7] 精确目标，列 0 映射 pool[row%128]，目标行满足 row%128 == 7。
	pool[7] = "needle-exact-token"
	provider := &p32RowProvider{
		rowCount: n, colCount: 4,
		readCell: func(r, c int) (string, bool) {
			if c == 0 {
				return pool[r%128], false
			}
			return pool[(r+c*17)%128], false
		},
		compare: func(a, b, col int) int {
			return strings.Compare(pool[(a+col*17)%128], pool[(b+col*17)%128])
		},
	}
	return provider, []string{"编号", "名称", "数量", "状态"}
}

func BenchmarkP32TableDraw(b *testing.B) {
	for _, n := range []int{1000, 1_000_000} {
		name := fmt.Sprintf("rows%d", n)
		b.Run(name, func(b *testing.B) {
			b.StopTimer()
			provider, labels := p32BenchProvider(n)
			st := newP32LazyPreviewView(nil, provider, labels)
			st.table.Offset = 30
			err := host.Run(func(a *host.App) error {
				w, err := a.Open(host.Options{Title: "P32 bench draw", Width: 840, Height: 460, Theme: gfx.DefaultTheme(false)}, st)
				if err != nil {
					return err
				}
				defer w.Close()
				hwnd := p32ActiveHWND()
				w.Invalidate()
				wapi.UpdateWindow(hwnd) // 预热视口与字体缓存
				g0, u0 := gdiHandleCount(), userHandleCount()
				c0 := st.counters().cellReads
				b.ReportAllocs()
				b.StartTimer()
				for i := 0; i < b.N; i++ {
					w.Invalidate()
					wapi.UpdateWindow(hwnd)
				}
				b.StopTimer()
				avgCells := float64(st.counters().cellReads-c0) / float64(b.N)
				b.ReportMetric(avgCells, "cell_text_calls")
				b.ReportMetric(float64(st.table.Visible), "visible_rows")
				g1, u1 := gdiHandleCount(), userHandleCount()
				if g1 > g0 || u1 > u0 {
					b.Errorf("draw handle growth: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
				}
				if avgCells > float64(st.table.Visible*len(st.cols))+8 {
					b.Errorf("draw CellText calls %.1f not viewport bounded", avgCells)
				}
				return nil
			})
			if err != nil {
				b.Fatal(err)
			}
		})
	}
}

func BenchmarkP32TableNavigate(b *testing.B) {
	keys := []host.KeyEvent{
		{Key: 39}, {Key: 40}, {Key: 37}, {Key: 38}, {Key: 34}, {Key: 33}, // Right Down Left Up PageDown PageUp
	}
	for _, n := range []int{1000, 1_000_000} {
		name := fmt.Sprintf("rows%d", n)
		b.Run(name, func(b *testing.B) {
			b.StopTimer()
			provider, labels := p32BenchProvider(n)
			st := newP32LazyPreviewView(nil, provider, labels)
			st.table.Offset = 50
			err := host.Run(func(a *host.App) error {
				w, err := a.Open(host.Options{Title: "P32 bench navigate", Width: 840, Height: 460, Theme: gfx.DefaultTheme(false)}, st)
				if err != nil {
					return err
				}
				defer w.Close()
				hwnd := p32ActiveHWND()
				w.Invalidate()
				wapi.UpdateWindow(hwnd)
				// 预热选择并确认按键序列确实被消费（不进计时）。
				// CellRect 只定位上一帧已绘制的可见行，故取当前滚动首行 st.table.Offset。
				rowKey := st.view.RowKey(st.table.Offset)
				cr, ok := st.table.CellRect(rowKey, p32ColKeyOf(1))
				if !ok {
					b.Fatal("benchmark setup CellRect missing")
				}
				pt := gfx.Point{X: (cr.Left + cr.Right) / 2, Y: (cr.Top + cr.Bottom) / 2}
				if !st.table.SelectCellAt(&st.view, st.view.Len(), pt, false) {
					b.Fatal("benchmark setup SelectCellAt failed")
				}
				for _, ev := range keys {
					if !st.Key(w, ev) {
						b.Fatalf("navigation key %d not handled", ev.Key)
					}
				}
				b.ReportAllocs()
				k0, c0 := st.counters().keyReads, st.counters().cellReads
				b.StartTimer()
				for i := 0; i < b.N; i++ {
					st.Key(w, keys[i%len(keys)])
				}
				b.StopTimer()
				b.ReportMetric(float64(st.counters().keyReads-k0)/float64(b.N), "row_key_calls")
				b.ReportMetric(float64(st.counters().cellReads-c0)/float64(b.N), "cell_text_calls")
				return nil
			})
			if err != nil {
				b.Fatal(err)
			}
		})
	}
}

func BenchmarkP32FilteredValueLookup(b *testing.B) {
	// 对照 1k / 1M 行「既有筛选后取值」：筛选索引在计时前一次性建好，计时内只按视口位置取值。
	set, err := widget.CompileColumnFilters([]widget.ColumnFilter{{
		Column: p32ColKeyOf(0), Text: "needle-exact-token", Mode: widget.FilterExact, CaseSensitive: true,
	}})
	if err != nil {
		b.Fatal(err)
	}
	for _, n := range []int{1000, 1_000_000} {
		name := fmt.Sprintf("rows%d", n)
		b.Run(name, func(b *testing.B) {
			provider, labels := p32BenchProvider(n)
			st := newP32LazyPreviewView(nil, provider, labels)
			st.filters = set
			st.rebuildViewIndex(true)
			const lookups = 8
			if st.view.Len() < lookups {
				b.Fatalf("filtered view too short: %d < %d", st.view.Len(), lookups)
			}
			colKey := p32ColKeyOf(1)
			st.counters().cellReads = 0
			sum := 0
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for k := 0; k < lookups; k++ {
					sum += len(st.view.CellText(k, colKey))
				}
			}
			b.StopTimer()
			p32BenchSink = sum
			perOp := float64(st.counters().cellReads) / float64(b.N)
			b.ReportMetric(perOp, "cell_text_calls")
			if perOp > lookups {
				b.Errorf("filtered lookup read %.2f cells/op want <= %d", perOp, lookups)
			}
		})
	}
}

func BenchmarkP32FilterRebuild100k(b *testing.B) {
	const n = 100_000
	b.Run("rows100k", func(b *testing.B) {
		provider, labels := p32BenchProvider(n)
		st := newP32LazyPreviewView(nil, provider, labels)
		// 预编译条件在计时外完成；计时内执行 TableView 索引重建。
		set, err := widget.CompileColumnFilters([]widget.ColumnFilter{{
			Column: p32ColKeyOf(0), Text: "needle", Mode: widget.FilterContains, CaseSensitive: false,
		}})
		if err != nil {
			b.Fatal(err)
		}
		st.filters = set
		st.rebuildViewIndex(true)
		st.rebuildViewIndex(true)
		b.ReportAllocs()
		st.counters().cellReads = 0
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			st.rebuildViewIndex(true)
		}
		b.StopTimer()
		avgReads := float64(st.counters().cellReads) / float64(b.N)
		b.ReportMetric(avgReads, "cell_text_calls")
		b.ReportMetric(float64(st.view.Len()), "matched_rows")
		if avgReads != n {
			b.Errorf("100k filter rebuild scanned %.1f cells want %d", avgReads, n)
		}
	})
}

func TestP32CopyPreservesLongTextDatesAndMemoryClipboard(t *testing.T) {
	d := detailModalWindow(t)
	defer d.closeModal()
	prevWriter := clipboardWriter
	defer func() { clipboardWriter = prevWriter }()

	longText := strings.Repeat("长文本块AB-", 3000)
	dateText := "2027-01-02T23:59:59.123456789+08:00"
	binText := "0xDEADBEEF00FF"
	rows := []cellRow{
		{"a": longText, "b": dateText},
		{"a": "", "b": "0"},
		{"a": "0", "b": binText},
	}
	nulls := []map[string]bool{
		{},
		{"b": true},
		{},
	}
	res := &resultSnapshot{
		status:  statusDone,
		columns: []column{{key: "a", label: "长值"}, {key: "b", label: "日期/标记"}},
		rows:    rows,
		nulls:   nulls,
	}
	labels := []string{"长值", "日期/标记"}
	st := newP32LazyPreviewView(d, newP32SnapshotProvider(res), labels)
	st.Key(nil, host.KeyEvent{Key: 'A', Ctrl: true}) // 3×2 小矩形全选
	text, r, c, err := p32BuildSelectionTSV(&st.cells, &st.view, st.view.Len(), st.cols)
	if err != nil || r != 3 || c != 2 {
		t.Fatalf("small 3x2 copy failed: err=%v (%d,%d)", err, r, c)
	}
	parsed, err := widget.ParseTableTSV(text, widget.TableTextLimits{MaxBytes: p32CopyMaxBytes, MaxRows: 16, MaxCols: 8, MaxCells: 64})
	if err != nil || len(parsed) != 3 {
		t.Fatalf("parse copied long TSV failed: err=%v len=%d", err, len(parsed))
	}
	if parsed[0][0] != longText || parsed[0][1] != dateText {
		t.Fatal("long text or date was altered/truncated in TSV copy")
	}
	if parsed[1][0] != "" || parsed[1][1] != nullMarker {
		t.Fatalf("empty string vs NULL mixed in TSV: %+v", parsed[1])
	}
	if parsed[2][0] != "0" || parsed[2][1] != binText {
		t.Fatalf("zero vs binary text mixed in TSV: %+v", parsed[2])
	}
	if strings.Contains(text, "…") {
		t.Fatal("TSV copy contains ellipsis truncation")
	}

	// clipboardWriter == nil 时走 OpsTool 既有 setClipboardText → 测试内存剪贴板 isolatedClipboard。
	clipboardWriter = nil
	// 选择第一行两列做精确内存剪贴板对照。
	p32DrawTableOnce(t, st, gfx.Rect{Left: 0, Top: 0, Right: 800, Bottom: 400})
	crA, okA := st.table.CellRect(st.view.RowKey(0), p32ColKeyOf(0))
	crB, okB := st.table.CellRect(st.view.RowKey(0), p32ColKeyOf(1))
	if !okA || !okB {
		t.Fatal("memory clipboard cell rect missing")
	}
	st.table.SelectCellAt(&st.view, st.view.Len(), gfx.Point{X: (crA.Left + crA.Right) / 2, Y: (crA.Top + crA.Bottom) / 2}, false)
	st.table.SelectCellAt(&st.view, st.view.Len(), gfx.Point{X: (crB.Left + crB.Right) / 2, Y: (crB.Top + crB.Bottom) / 2}, true)
	if !st.copySelection(nil) {
		t.Fatalf("copy to isolated memory clipboard failed: %s", st.notice)
	}
	gotMem := getClipboardText(0)
	wantMem := longText + "\t" + dateText + "\r\n"
	if gotMem != wantMem {
		t.Fatalf("isolatedClipboard content mismatch (len got %d want %d)", len(gotMem), len(wantMem))
	}
	// 超限拒绝时内存剪贴板保持原内容。
	stOver := newP32LazyPreviewView(d, lazyStringPoolProvider(2000, 4, []string{"x"}), nil)
	stOver.Key(nil, host.KeyEvent{Key: 'A', Ctrl: true})
	if stOver.copySelection(nil) {
		t.Fatal("over-limit memory clipboard copy succeeded")
	}
	if getClipboardText(0) != wantMem {
		t.Fatal("over-limit rejection altered isolated memory clipboard")
	}
}
