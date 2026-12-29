package widget

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/uitest"
)

// selGrid is a deterministic virtual source keyed by stable row keys.
type selGrid struct {
	keys                []uint64
	text                map[uint64]map[uint64]string
	rowCalls, cellCalls int
	rowMin, rowMax      int
	cellMin, cellMax    int
}

func (g *selGrid) resetCalls() {
	g.rowCalls, g.cellCalls = 0, 0
	g.rowMin, g.rowMax = 0, -1
	g.cellMin, g.cellMax = 0, -1
}

func trackIndex(i int, minIdx, maxIdx *int) {
	if *maxIdx < *minIdx || i < *minIdx {
		*minIdx = i
	}
	if *maxIdx < *minIdx || i > *maxIdx {
		*maxIdx = i
	}
}

func (g *selGrid) RowKey(i int) uint64 {
	g.rowCalls++
	trackIndex(i, &g.rowMin, &g.rowMax)
	if i < 0 || i >= len(g.keys) {
		return 0
	}
	return g.keys[i]
}

func (g *selGrid) CellText(i int, col uint64) string {
	g.cellCalls++
	trackIndex(i, &g.cellMin, &g.cellMax)
	if i < 0 || i >= len(g.keys) {
		return ""
	}
	return g.text[g.keys[i]][col]
}

func newSelGrid() *selGrid {
	return &selGrid{
		keys: []uint64{101, 102, 103, 104, 105},
		text: map[uint64]map[uint64]string{
			101: {1: "甲", 2: "正常", 3: "S1", 4: "10"},
			102: {1: "乙,含逗号", 2: "含\t制表符", 3: "S2", 4: ""},
			103: {1: "丙\"引号", 2: "第一行\r\n第二行\n单行\r尾", 3: "S3", 4: "30"},
			104: {1: "乙,含逗号", 2: "", 3: "S4", 4: "40"},
			105: {1: "尾行", 2: "last", 3: "S5", 4: "50"},
		},
	}
}

func selCols() []Column {
	return []Column{
		{Key: 1, Label: "名称", Width: 100},
		{Key: 2, Label: "备注", Width: 120},
		{Key: 3, Label: "隐藏", Width: 80, Hidden: true},
		{Key: 4, Label: "数量", Width: 90},
	}
}

func exportString(t *testing.T, s *CellSelection, src TableRows, total int, cols []Column, format ExportFormat, header bool) string {
	t.Helper()
	var buf bytes.Buffer
	if err := s.Write(&buf, src, total, cols, format, header); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func cellPointForKeys(t *testing.T, tb *Table, rowKey, colKey uint64) gfx.Point {
	t.Helper()
	for _, c := range tb.columns {
		if c.key != colKey {
			continue
		}
		for _, r := range tb.rows {
			if r.key == rowKey {
				return gfx.Point{X: (c.box.Left + c.box.Right) / 2, Y: r.top + tb.line/2}
			}
		}
	}
	t.Fatalf("no visible cell row=%d col=%d", rowKey, colKey)
	return gfx.Point{}
}

func TestCellSelectionZeroValueAndDirections(t *testing.T) {
	src := newSelGrid()
	var s CellSelection
	if s.Active() {
		t.Fatal("zero selection active")
	}
	ar, ac := s.Anchor()
	er, ec := s.Endpoint()
	rows, ncols := s.Size(selCols())
	if ar != 0 || ac != 0 || er != 0 || ec != 0 || rows != 0 || ncols != 0 {
		t.Fatal("zero selection queries")
	}
	if s.Revalidate(src, len(src.keys), selCols()) {
		t.Fatal("inactive revalidate")
	}
	var nilSel *CellSelection
	nilSel.Clear()
	if nilSel.Active() || nilSel.Revalidate(src, len(src.keys), selCols()) {
		t.Fatal("nil receiver")
	}
	if err := nilSel.Write(nil, src, len(src.keys), selCols(), ExportTSV, true); err != nil {
		t.Fatal("no selection must not touch writer")
	}

	// Physical layout: visible column keys 1, 2, 4 (hidden key 3 skipped) and rows 101..105.
	layoutCols := []Column{
		{Key: 1, Label: "名称"},
		{Key: 3, Label: "隐藏", Hidden: true},
		{Key: 2, Label: "备注"},
		{Key: 4, Label: "数量"},
	}
	tb := Table{CellSelection: &s, line: 28, rows: make(map[host.WidgetID]visibleRow)}
	tb.body = rect(0, 32, 300, 32+5*28)
	for j, ck := range []uint64{1, 2, 4} {
		tb.columns = append(tb.columns, visibleColumn{
			box: rect(int32(j*100), 32, int32(j*100+100), 172), key: ck, colPos: j, index: j,
		})
	}
	for i, k := range src.keys {
		tb.rows[host.WidgetID(k)] = visibleRow{key: k, index: i, top: int32(32 + i*28)}
	}

	// Forward drag down-right from (102, col 2) to (104, col 4).
	if !tb.dragCells(src, 5, cellPointForKeys(t, &tb, 102, 2), true, false) ||
		!tb.dragCells(src, 5, cellPointForKeys(t, &tb, 104, 4), false, false) {
		t.Fatal("forward drag")
	}
	if a0, a1 := s.Anchor(); a0 != 102 || a1 != 2 {
		t.Fatalf("forward anchor %d %d", a0, a1)
	}
	if e0, e1 := s.Endpoint(); e0 != 104 || e1 != 4 {
		t.Fatalf("forward endpoint %d %d", e0, e1)
	}
	rows, ncols = s.Size(layoutCols)
	if rows != 3 || ncols != 2 {
		t.Fatalf("forward size %d %d", rows, ncols)
	}
	wantForward := "备注\t数量\r\n\"含\t制表符\"\t\r\n\"第一行\r\n第二行\n单行\r尾\"\t30\r\n\t40\r\n"
	if got := exportString(t, &s, src, 5, selCols(), ExportTSV, true); got != wantForward {
		t.Fatalf("forward TSV:\n%q\nwant:\n%q", got, wantForward)
	}

	// Shift+click extends from anchor (102, 2) to (103, 1): visible cols between 1 and 2 are keys 1 and 2.
	if !tb.SelectCellAt(src, 5, cellPointForKeys(t, &tb, 103, 1), true) {
		t.Fatal("shift click")
	}
	if a0, a1 := s.Anchor(); a0 != 102 || a1 != 2 {
		t.Fatalf("shift changed anchor %d %d", a0, a1)
	}
	if e0, e1 := s.Endpoint(); e0 != 103 || e1 != 1 {
		t.Fatalf("shift endpoint %d %d", e0, e1)
	}
	wantReverse := "名称\t备注\r\n乙,含逗号\t\"含\t制表符\"\r\n\"丙\"\"引号\"\t\"第一行\r\n第二行\n单行\r尾\"\r\n"
	if got := exportString(t, &s, src, 5, selCols(), ExportTSV, true); got != wantReverse {
		t.Fatalf("reverse TSV:\n%q\nwant:\n%q", got, wantReverse)
	}

	// Backward drag up-left from (104, 4) to (101, 2): visible cols 2..4 = keys 2, 4, rows 101..104.
	tb.dragCells(src, 5, cellPointForKeys(t, &tb, 104, 4), true, false)
	tb.dragCells(src, 5, cellPointForKeys(t, &tb, 101, 2), false, false)
	wantBack := "备注\t数量\r\n正常\t10\r\n\"含\t制表符\"\t\r\n\"第一行\r\n第二行\n单行\r尾\"\t30\r\n\t40\r\n"
	if got := exportString(t, &s, src, 5, selCols(), ExportTSV, true); got != wantBack {
		t.Fatalf("backward TSV:\n%q\nwant:\n%q", got, wantBack)
	}

	// Remaining two diagonal directions (up-right, down-left) still yield one rectangle.
	tb.dragCells(src, 5, cellPointForKeys(t, &tb, 104, 1), true, false)
	tb.dragCells(src, 5, cellPointForKeys(t, &tb, 102, 4), false, false)
	if a0, a1 := s.Anchor(); a0 != 104 || a1 != 1 {
		t.Fatal("up-right anchor")
	}
	if e0, e1 := s.Endpoint(); e0 != 102 || e1 != 4 {
		t.Fatal("up-right endpoint")
	}
	tb.dragCells(src, 5, cellPointForKeys(t, &tb, 101, 4), true, false)
	tb.dragCells(src, 5, cellPointForKeys(t, &tb, 103, 1), false, false)
	if a0, a1 := s.Anchor(); a0 != 101 || a1 != 4 {
		t.Fatal("down-left anchor")
	}
	if e0, e1 := s.Endpoint(); e0 != 103 || e1 != 1 {
		t.Fatal("down-left endpoint")
	}

	s.Clear()
	if s.Active() || exportString(t, &s, src, 5, selCols(), ExportTSV, true) != "" {
		t.Fatal("clear")
	}
}

func TestCellSelectionShiftDragAndStaleHighlight(t *testing.T) {
	src := newSelGrid()
	cols := selCols()
	var nilTable *Table
	if nilTable.SelectCellAt(src, 5, gfx.Point{X: 5, Y: 40}, false) || nilTable.DragCells(src, 5, gfx.Point{X: 5, Y: 40}, true) {
		t.Fatal("nil table accepted selection")
	}
	tb := Table{line: 28, rows: make(map[host.WidgetID]visibleRow)}
	var s CellSelection
	tb.CellSelection = &s
	tb.body = rect(0, 32, 300, 32+5*28)
	for j, ck := range []uint64{1, 2, 4} {
		tb.columns = append(tb.columns, visibleColumn{box: rect(int32(j*100), 32, int32(j*100+100), 172), key: ck, colPos: j})
	}
	for i, k := range src.keys {
		tb.rows[host.WidgetID(i+1)] = visibleRow{key: k, index: i, top: int32(32 + i*28)}
	}
	// Unclaimed move without start returns false.
	if tb.dragCells(src, 5, gfx.Point{X: 10, Y: 40}, false, false) {
		t.Fatal("move without press claimed")
	}
	if !tb.dragCells(src, 5, cellPointForKeys(t, &tb, 101, 1), true, false) {
		t.Fatal("press")
	}
	// Shift+press drag extends from existing anchor (101,1) to (103,2).
	if !tb.dragCells(src, 5, cellPointForKeys(t, &tb, 103, 2), true, true) {
		t.Fatal("shift press")
	}
	tb.dragCells(src, 5, cellPointForKeys(t, &tb, 103, 2), false, true)
	if a0, a1 := s.Anchor(); a0 != 101 || a1 != 1 {
		t.Fatal("shift drag moved anchor")
	}
	if loR, loC, hiR, hiC, ok := s.highlightBounds(src, 5, cols); !ok || loR != 0 || hiR != 2 || loC != 0 || hiC != 1 {
		t.Fatalf("highlight bounds %d %d %d %d %v", loR, loC, hiR, hiC, ok)
	}
	// Permuting source order without Revalidate invalidates hints: no stale highlight.
	src.keys = []uint64{105, 104, 103, 102, 101}
	if _, _, _, _, ok := s.highlightBounds(src, 5, cols); ok {
		t.Fatal("stale hints highlighted after sort")
	}
	if !s.Revalidate(src, 5, cols) {
		t.Fatal("revalidate after sort")
	}
	if loR, _, hiR, _, ok := s.highlightBounds(src, 5, cols); !ok || loR != 2 || hiR != 4 {
		t.Fatalf("revalidated highlight bounds %d %d", loR, hiR)
	}
	// Revalidate with nil source on an active selection clears safely.
	if s.Revalidate(nil, 5, cols) || s.Active() {
		t.Fatal("nil source revalidate should clear")
	}
}

func TestCellSelectionTSVAndCSV(t *testing.T) {
	src := newSelGrid()
	cols := selCols()
	var s CellSelection
	s.setCell(102, 1, 1)
	s.extendCell(103, 2, 2)
	wantTSV := "名称\t备注\r\n乙,含逗号\t\"含\t制表符\"\r\n\"丙\"\"引号\"\t\"第一行\r\n第二行\n单行\r尾\"\r\n"
	wantCSV := "名称,备注\r\n\"乙,含逗号\",含\t制表符\r\n\"丙\"\"引号\",\"第一行\r\n第二行\n单行\r尾\"\r\n"
	if got := exportString(t, &s, src, 5, cols, ExportTSV, true); got != wantTSV {
		t.Fatalf("TSV:\n%q\nwant:\n%q", got, wantTSV)
	}
	if got := exportString(t, &s, src, 5, cols, 0, true); got != wantTSV {
		t.Fatal("zero format must be TSV")
	}
	if got := exportString(t, &s, src, 5, cols, ExportCSV, true); got != wantCSV {
		t.Fatalf("CSV:\n%q\nwant:\n%q", got, wantCSV)
	}
	// Round-trip CSV through the standard library parser.
	records, err := csv.NewReader(strings.NewReader(wantCSV)).ReadAll()
	if err != nil || len(records) != 3 {
		t.Fatalf("csv parse: %v %d", err, len(records))
	}
	if records[0][0] != "名称" || records[1][0] != "乙,含逗号" || records[1][1] != "含\t制表符" || records[2][1] != "第一行\n第二行\n单行\r尾" {
		t.Fatalf("csv roundtrip values: %#v", records)
	}
	// Optional header off: exact records only, no trailing extra blank line.
	if got := exportString(t, &s, src, 5, cols, ExportCSV, false); got != strings.TrimPrefix(wantCSV, "名称,备注\r\n") {
		t.Fatalf("no header CSV: %q", got)
	}

	// Duplicate label on rows 102 and 104, distinct keys and distinct col-4 values.
	s.setCell(104, 1, 3)
	if got := exportString(t, &s, src, 5, cols, ExportTSV, false); got != "乙,含逗号\r\n" {
		t.Fatalf("single cell 104: %q", got)
	}
	s.setCell(104, 4, 3)
	if got := exportString(t, &s, src, 5, cols, ExportTSV, false); got != "40\r\n" {
		t.Fatalf("col 4 only: %q", got)
	}

	s.setCell(104, 2, 3)
	empty, err := csv.NewReader(strings.NewReader(exportString(t, &s, src, 5, cols, ExportCSV, false))).ReadAll()
	if err != nil || len(empty) != 1 || len(empty[0]) != 1 || empty[0][0] != "" {
		t.Fatalf("single empty field lost its record: %q, %v", empty, err)
	}

	// No selection never writes even with header=true, regardless of source size.
	for _, tc := range []struct {
		src   TableRows
		total int
	}{
		{src, 5}, {nil, 5}, {src, 0}, {src, -3},
	} {
		s.Clear()
		if got := exportString(t, &s, tc.src, tc.total, cols, ExportTSV, true); got != "" {
			t.Fatal("empty selection wrote", got)
		}
	}
	// Active selection with nil/empty/negative-total source also writes nothing.
	for _, tc := range []struct {
		src   TableRows
		total int
	}{
		{nil, 5}, {src, 0}, {src, -3},
	} {
		s.setCell(101, 1, 0)
		if got := exportString(t, &s, tc.src, tc.total, cols, ExportCSV, true); got != "" {
			t.Fatal("empty source wrote", got)
		}
		if s.Active() {
			t.Fatal("export kept a stale selection after the data source disappeared")
		}
	}

	// Writer failures propagate, nil writer and invalid format are errors.
	s.setCell(102, 1, 1)
	s.extendCell(105, 2, 4)
	failErr := errors.New("disk full")
	fullLen := len(exportString(t, &s, src, 5, cols, ExportCSV, true))
	if fullLen < 30 {
		t.Fatal("unexpected tiny fixture output")
	}
	for _, failAfter := range []int{0, 10, fullLen / 2, fullLen - 1} {
		fw := &failWriter{limit: failAfter, err: failErr}
		if err := s.Write(fw, src, 5, cols, ExportCSV, true); !errors.Is(err, failErr) {
			t.Fatalf("writer failure after %d: %v", failAfter, err)
		}
	}
	// Small TSV output fits inside the 4 KiB buffer, so limit 0 fails at final Flush.
	s.setCell(103, 1, 2)
	s.extendCell(103, 2, 2)
	if err := s.Write(&failWriter{limit: 0, err: failErr}, src, 5, cols, ExportTSV, true); !errors.Is(err, failErr) {
		t.Fatal("Flush error not returned:", err)
	}
	if err := s.Write(nil, src, 5, cols, ExportTSV, false); err == nil {
		t.Fatal("nil writer accepted")
	}
	if err := s.Write(io.Discard, src, 5, cols, ExportFormat(9), false); err == nil {
		t.Fatal("invalid format accepted")
	}
	s.setCell(101, 0, 0)
	if s.Active() {
		t.Fatal("zero column key active")
	}
}

type failWriter struct {
	limit int
	n     int
	err   error
}

func (w *failWriter) Write(p []byte) (int, error) {
	if w.n >= w.limit {
		return 0, w.err
	}
	remain := w.limit - w.n
	if len(p) <= remain {
		w.n += len(p)
		return len(p), nil
	}
	w.n += remain
	return remain, w.err
}

func TestCellSelectionSortFilterAndRevalidate(t *testing.T) {
	cols := selCols()
	src := newSelGrid()
	var s CellSelection
	s.setCell(102, 1, 1)
	s.extendCell(104, 2, 3)
	// New order puts old hint indices [1..3] on rows 105, 104, 101 instead of the endpoints.
	src.keys = []uint64{102, 105, 104, 101, 103}
	wantUnordered := "名称\t备注\r\n" +
		"乙,含逗号\t\"含\t制表符\"\r\n" +
		"尾行\tlast\r\n" +
		"乙,含逗号\t\r\n"
	if got := exportString(t, &s, src, 5, cols, ExportTSV, true); got != wantUnordered {
		t.Fatalf("auto-revalidate export:\n%q\nwant:\n%q", got, wantUnordered)
	}
	src.keys = []uint64{105, 104, 103, 102, 101}
	if !s.Revalidate(src, 5, cols) || s.anchorIndex != 3 || s.activeIndex != 1 {
		t.Fatalf("revalidate indices %d %d", s.anchorIndex, s.activeIndex)
	}
	wantSorted := "名称\t备注\r\n" +
		"乙,含逗号\t\r\n" +
		"\"丙\"\"引号\"\t\"第一行\r\n第二行\n单行\r尾\"\r\n" +
		"乙,含逗号\t\"含\t制表符\"\r\n"
	if got := exportString(t, &s, src, 5, cols, ExportTSV, true); got != wantSorted {
		t.Fatalf("sorted export:\n%q\nwant:\n%q", got, wantSorted)
	}
	if a0, _ := s.Anchor(); a0 != 102 {
		t.Fatal("sort moved anchor key")
	}

	// Missing anchor endpoint via Revalidate.
	src.keys = []uint64{105, 104, 101, 103} // row 102 removed
	if s.Revalidate(src, 4, cols) || s.Active() {
		t.Fatal("missing anchor must clear")
	}
	// Missing active endpoint via Write directly (caller skipped Revalidate).
	src = newSelGrid()
	src.keys = []uint64{101, 102, 103, 105} // 104 filtered out
	s.setCell(101, 1, 0)
	s.extendCell(104, 4, 3)
	var cw bytes.Buffer
	if err := s.Write(&cw, src, 4, cols, ExportTSV, true); err != nil || cw.Len() != 0 || s.Active() {
		t.Fatal("missing active endpoint not safely cleared", err, cw.String())
	}
	// Filtered row key missing from src also never matched by duplicate label: keys differ.

	// Non-endpoint row filtered out: endpoints relocate and view-order range stays contiguous.
	src = newSelGrid()
	src.keys = []uint64{101, 102, 104, 105} // 103 removed between 102 and 105
	s.setCell(105, 2, 4)
	s.extendCell(102, 2, 1)
	if !s.Revalidate(src, 4, cols) || s.anchorIndex != 3 || s.activeIndex != 1 {
		t.Fatal("relocate non-endpoint filter")
	}
	wantFiltered := "备注\r\n\"含\t制表符\"\r\n\r\nlast\r\n"
	if got := exportString(t, &s, src, 4, cols, ExportTSV, true); got != wantFiltered {
		t.Fatalf("filtered view order:\n%q\nwant:\n%q", got, wantFiltered)
	}
	if s.Revalidate(src, 0, cols) || s.Active() {
		t.Fatal("zero total should clear")
	}

	// Paging changes view indices: endpoints relocate by key within the page; off-page key clears.
	src = newSelGrid()
	src.keys = []uint64{104, 103} // page holding only rows 104 and 103
	s.setCell(103, 1, 2)
	s.extendCell(104, 1, 3)
	if !s.Revalidate(src, 2, cols) || s.anchorIndex != 1 || s.activeIndex != 0 {
		t.Fatal("page relocate")
	}
	// Current view order in src.keys [104, 103] is row 104 then row 103.
	if got := exportString(t, &s, src, 2, cols, ExportTSV, false); got != "乙,含逗号\r\n\"丙\"\"引号\"\r\n" {
		t.Fatalf("page export order: %q", got)
	}
}

func TestCellSelectionColumnsHiddenMovedAndReordered(t *testing.T) {
	src := newSelGrid()
	cols := selCols() // visible order: 1 (pos0), 2 (pos1), 4 (pos2); 3 hidden
	var s CellSelection
	s.setCell(101, 1, 0)
	s.extendCell(102, 4, 1)
	wantAll := "名称\t备注\t数量\r\n甲\t正常\t10\r\n乙,含逗号\t\"含\t制表符\"\t\r\n"
	if got := exportString(t, &s, src, 5, cols, ExportTSV, true); got != wantAll {
		t.Fatalf("hidden col skipped:\n%q\nwant:\n%q", got, wantAll)
	}
	rows, ncols := s.Size(cols)
	if rows != 2 || ncols != 3 {
		t.Fatalf("size %d %d", rows, ncols)
	}

	if !MoveColumn(cols, 4, 0) {
		t.Fatal("MoveColumn failed")
	}
	wantMovedTSV := "数量\t名称\r\n10\t甲\r\n\t乙,含逗号\r\n"
	wantMovedCSV := "数量,名称\r\n10,甲\r\n,\"乙,含逗号\"\r\n"
	if !s.Revalidate(src, 5, cols) {
		t.Fatal("revalidate after MoveColumn")
	}
	if got := exportString(t, &s, src, 5, cols, ExportTSV, true); got != wantMovedTSV {
		t.Fatalf("TSV after column move:\n%q\nwant:\n%q", got, wantMovedTSV)
	}
	if got := exportString(t, &s, src, 5, cols, ExportCSV, true); got != wantMovedCSV {
		t.Fatalf("CSV after column move:\n%q\nwant:\n%q", got, wantMovedCSV)
	}

	// Hiding an endpoint column is an endpoint miss and safely clears.
	cols[1].Hidden = true // after move, index 1 is key 1 (an endpoint)
	if cols[1].Key != 1 {
		t.Fatal("unexpected column order after move")
	}
	if s.Revalidate(src, 5, cols) || s.Active() {
		t.Fatal("hidden endpoint column should clear")
	}

	// Hiding only a non-endpoint middle column keeps range and skips it.
	cols = selCols() // visible keys 1, 2, 4 (3 already hidden)
	s.setCell(101, 1, 0)
	s.extendCell(101, 4, 0)
	cols[1].Hidden = true // hide key 2, leaving visible keys 1 and 4
	if !s.Revalidate(src, 5, cols) {
		t.Fatal("hiding middle column must not clear endpoints")
	}
	if got := exportString(t, &s, src, 5, cols, ExportTSV, true); got != "名称\t数量\r\n甲\t10\r\n" {
		t.Fatalf("middle hidden skipped: %q", got)
	}
	// SaveColumns/RestoreColumns roundtrip also preserves column-order based export.
	st := SaveColumns(cols)
	cols2 := selCols()
	if !RestoreColumns(cols2, st) {
		t.Fatal("RestoreColumns failed")
	}
	if got := exportString(t, &s, src, 5, cols2, ExportTSV, true); got != "名称\t数量\r\n甲\t10\r\n" {
		t.Fatalf("restored columns export: %q", got)
	}
}

// --- Real-window geometry, input, highlight and virtualization tests ---

type cellPage struct {
	t           Table
	src         TableRows
	cols        []Column
	cmd         host.CommandID
	total       int
	box         gfx.Rect
	clip        gfx.Rect
	barBox      gfx.Rect
	visibleCell []TableCell
	headerHits  int
	rowClicks   int
	actCount    int
	scrollDrags int
	lastActID   host.WidgetID
	lastActCmd  host.CommandID
}

func (p *cellPage) Draw(f *host.Frame) {
	p.visibleCell = p.visibleCell[:0]
	b := p.box
	if b == (gfx.Rect{}) {
		b = rect(f.Bounds.Left+f.Px(10), f.Bounds.Top+f.Px(8), f.Bounds.Right-f.Px(40), f.Bounds.Bottom-f.Px(10))
	}
	p.barBox = rect(b.Right+4, b.Top, b.Right+20, b.Bottom)
	f.Hit(f.ID(2), p.cmd+1, p.barBox)
	prev := p.t.PaintCell
	p.t.PaintCell = func(f *host.Frame, c TableCell) bool {
		p.visibleCell = append(p.visibleCell, c)
		if prev != nil {
			return prev(f, c)
		}
		return false
	}
	draw := func() { p.t.Draw(f, f.ID(1), p.cmd, b, p.cols, p.total, p.src) }
	if p.clip == (gfx.Rect{}) {
		draw()
	} else {
		f.WithClip(p.clip, draw)
	}
	p.t.PaintCell = prev
}

func (p *cellPage) Drag(id host.WidgetID, c host.CommandID, pt gfx.Point, start bool) bool {
	if c == p.cmd+1 {
		p.scrollDrags++
		return true
	}
	if c != p.cmd {
		return false
	}
	if p.t.Resize(p.cols, id, pt.X, start) {
		return true
	}
	return p.t.DragCells(p.src, p.total, pt, start)
}

func (p *cellPage) Activate(w *host.Window, id host.WidgetID, c host.CommandID) {
	p.actCount++
	p.lastActID, p.lastActCmd = id, c
	if c != p.cmd {
		return
	}
	if hk := p.t.Header(id); hk != 0 {
		p.headerHits++
		if g, ok := p.src.(*selGrid); ok {
			slices.Reverse(g.keys)
		}
		if p.t.CellSelection != nil {
			p.t.CellSelection.Revalidate(p.src, p.total, p.cols)
		}
		return
	}
	if p.t.Row(id) != 0 {
		p.rowClicks++
		p.t.SelectRow(id, p.src, p.total, w.Activation().Ctrl, w.Activation().Shift)
	}
}

func lparamPt(pt gfx.Point) uintptr {
	return uintptr(uint16(int32(pt.X))) | uintptr(uint16(int32(pt.Y)))<<16
}

func mouseClick(h uintptr, pt gfx.Point, upFlags uintptr) {
	win32.Send(h, 0x201, 1, lparamPt(pt))
	win32.Send(h, 0x202, upFlags, lparamPt(pt))
}

func mouseDrag(h uintptr, from, to gfx.Point) {
	win32.Send(h, 0x201, 1, lparamPt(from))
	mid := gfx.Point{X: (from.X + to.X) / 2, Y: (from.Y + to.Y) / 2}
	win32.Send(h, 0x200, 1, lparamPt(mid))
	win32.Send(h, 0x200, 1, lparamPt(to))
	win32.Send(h, 0x202, 0, lparamPt(to))
}

func TestTableCellParentClip(t *testing.T) {
	p := &cellPage{cols: selCols(), cmd: 70, src: newSelGrid(), total: 5}
	p.t.CellSelection = new(CellSelection)
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 640, Height: 360}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		w.Snapshot()
		first := cellPointForKeys(t, &p.t, 101, 1)
		last := cellPointForKeys(t, &p.t, 103, 2)
		p.clip = rect(first.X-1, first.Y-1, last.X+1, last.Y+1)
		w.Invalidate()
		w.Snapshot()
		out := cellPointForKeys(t, &p.t, 104, 2)
		if p.t.SelectCellAt(p.src, p.total, out, false) || p.t.DragCells(p.src, p.total, out, true) {
			t.Fatal("clipped cells accepted a press")
		}
		if !p.t.DragCells(p.src, p.total, first, true) || !p.t.DragCells(p.src, p.total, out, false) {
			t.Fatal("visible drag not handled")
		}
		if row, col := p.t.CellSelection.Endpoint(); row != 103 || col != 2 {
			t.Fatalf("drag left parent viewport: %d/%d", row, col)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTableCellWindowSelectionAndChrome(t *testing.T) {
	p := &cellPage{cols: selCols(), cmd: 70, src: newSelGrid(), total: 5}
	rowSel := &RowSelection{}
	p.t.Selection = rowSel
	p.t.Selected = 101
	var sel CellSelection
	p.t.CellSelection = &sel

	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 640, Height: 360}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		draw := func() { w.Invalidate(); win32.Update(h) }
		draw()

		// Plain click selects one cell inside DragCells, does not fire Activate or touch row selection.
		p1 := cellPointForKeys(t, &p.t, 102, 2)
		mouseClick(h, p1, 0)
		draw()
		if a0, a1 := sel.Anchor(); a0 != 102 || a1 != 2 {
			t.Fatalf("plain click cell anchor %d %d", a0, a1)
		}
		if e0, e1 := sel.Endpoint(); e0 != 102 || e1 != 2 {
			t.Fatalf("plain click endpoint %d %d", e0, e1)
		}
		if p.actCount != 0 || p.rowClicks != 0 || rowSel.Count() != 0 || p.t.Selected != 101 {
			t.Fatal("body click leaked into Activate or RowSelection", p.actCount, rowSel.Count())
		}

		// Mouse drag to bottom-right and then reverse drag to top-left.
		p2 := cellPointForKeys(t, &p.t, 105, 4)
		mouseDrag(h, p1, p2)
		draw()
		if e0, e1 := sel.Endpoint(); e0 != 105 || e1 != 4 {
			t.Fatalf("window drag endpoint %d %d", e0, e1)
		}
		p0 := cellPointForKeys(t, &p.t, 101, 1)
		mouseDrag(h, p2, p0)
		draw()
		if a0, _ := sel.Anchor(); a0 != 105 {
			t.Fatal("reverse drag anchor")
		}
		if e0, e1 := sel.Endpoint(); e0 != 101 || e1 != 1 {
			t.Fatal("reverse drag endpoint")
		}
		if rowSel.Count() != 0 || len(rowSel.keys) != 0 {
			t.Fatal("cell selection reused RowSelection.keys")
		}

		// Header click still activates sort and caller's Revalidate relocates endpoints.
		c0 := p.t.columns[0]
		headerPt := gfx.Point{X: c0.box.Left + (c0.box.Right-c0.box.Left)/4, Y: c0.box.Top + (c0.box.Bottom-c0.box.Top)/2}
		if p.t.DragCells(p.src, p.total, headerPt, true) {
			t.Fatal("DragCells claimed header")
		}
		mouseClick(h, headerPt, 0)
		draw()
		if p.headerHits != 1 {
			t.Fatalf("header sort click not delivered: headerHits=%d actCount=%d lastID=%x lastCmd=%d wantHdrID=%x hdrBox=%+v pt=%+v",
				p.headerHits, p.actCount, p.lastActID, p.lastActCmd, c0.header, c0.box, headerPt)
		}
		if a0, _ := sel.Anchor(); a0 != 105 {
			t.Fatal("sort lost stable anchor key")
		}
		if e0, _ := sel.Endpoint(); e0 != 101 {
			t.Fatal("sort lost stable endpoint key")
		}
		// Rows are now reversed in source: 105, 104, 103, 102, 101; range spans all 5 rows,
		// visible columns in cols order are keys 1, 2, 4.
		wantAfterSort := "尾行\tlast\t50\r\n" +
			"乙,含逗号\t\t40\r\n" +
			"\"丙\"\"引号\"\t\"第一行\r\n第二行\n单行\r尾\"\t30\r\n" +
			"乙,含逗号\t\"含\t制表符\"\t\r\n" +
			"甲\t正常\t10\r\n"
		if got := exportString(t, &sel, p.src, p.total, p.cols, ExportTSV, false); got != wantAfterSort {
			t.Fatalf("sorted export mismatch:\n%q\nwant:\n%q", got, wantAfterSort)
		}

		// Grip resize still claims its own drag and never becomes a cell selection.
		w0 := p.cols[c0.index].Width
		gripPt := gfx.Point{X: c0.box.Right - 3, Y: headerPt.Y}
		if p.t.DragCells(p.src, p.total, gripPt, true) {
			t.Fatal("DragCells claimed header grip")
		}
		mouseDrag(h, gripPt, gfx.Point{X: gripPt.X + 40, Y: gripPt.Y})
		draw()
		if p.cols[c0.index].Width <= w0 {
			t.Fatal("grip resize broken in cell mode", p.cols[c0.index].Width, w0)
		}
		if p.headerHits != 1 {
			t.Fatal("grip drag triggered header sort")
		}
		if a0, _ := sel.Anchor(); a0 != 105 {
			t.Fatal("grip resize clobbered cell selection")
		}

		// Separate scrollbar command keeps its own drag handling.
		barPt := gfx.Point{X: (p.barBox.Left + p.barBox.Right) / 2, Y: (p.barBox.Top + p.barBox.Bottom) / 2}
		mouseDrag(h, barPt, gfx.Point{X: barPt.X, Y: barPt.Y + 30})
		if p.scrollDrags == 0 {
			t.Fatal("scrollbar drag stolen")
		}

		// Disabling cell mode restores row click, RowSelection and TSV semantics immediately.
		sel.Clear()
		p.t.CellSelection = nil
		draw()
		mouseClick(h, cellPointForKeys(t, &p.t, 102, 1), 0)
		draw()
		if !rowSel.Contains(102) || p.rowClicks != 1 {
			t.Fatal("row mode click after disabling cell mode", rowSel.Count(), p.rowClicks)
		}
		p.t.CellSelection = &sel
		sel.Clear()
		p.t.Selection = nil
		draw()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTableCellRowModeCompatibility(t *testing.T) {
	p := &cellPage{cols: selCols(), cmd: 71, src: newSelGrid(), total: 5}
	p.t.Selection = &RowSelection{}
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 520, Height: 300}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		w.Invalidate()
		win32.Update(h)

		// CellSelection == nil: DragCells and SelectCellAt never claim row clicks.
		pt1 := cellPointForKeys(t, &p.t, 101, 1)
		pt3 := cellPointForKeys(t, &p.t, 103, 2)
		pt5 := cellPointForKeys(t, &p.t, 105, 4)
		if p.t.DragCells(p.src, p.total, pt1, true) || p.t.SelectCellAt(p.src, p.total, pt1, false) {
			t.Fatal("nil CellSelection claimed point")
		}
		mouseClick(h, pt1, 0) // click row 101 -> anchor 101
		mouseClick(h, pt3, 4) // Shift+click row 103 (upFlags 4 = MK_SHIFT) -> rows 101..103
		mouseClick(h, pt5, 8) // Ctrl+click row 105 (upFlags 8 = MK_CONTROL) -> add row 105
		if !p.t.Selection.Contains(101) || !p.t.Selection.Contains(102) || !p.t.Selection.Contains(103) ||
			!p.t.Selection.Contains(105) || p.t.Selection.Contains(104) || p.t.Selection.Count() != 4 {
			t.Fatal("row Ctrl/Shift selection broken", p.t.Selection.Count())
		}
		wantTSV := "名称\t备注\t数量\r\n" +
			"甲\t正常\t10\r\n" +
			"乙,含逗号\t\"含\t制表符\"\t\r\n" +
			"\"丙\"\"引号\"\t\"第一行\r\n第二行\n单行\r尾\"\t30\r\n" +
			"尾行\tlast\t50\r\n"
		if got := p.t.TSV(p.src, p.total, p.cols, true); got != wantTSV {
			t.Fatalf("row TSV changed:\n%q\nwant:\n%q", got, wantTSV)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTableCellFrozenScrollAndLastVisible(t *testing.T) {
	g := &selGrid{keys: make([]uint64, 100), text: map[uint64]map[uint64]string{}}
	for i := range g.keys {
		k := uint64(1001 + i)
		g.keys[i] = k
		g.text[k] = map[uint64]string{1: fmt.Sprintf("r%d", i+1), 2: "b", 3: "c", 5: "e", 6: "f"}
	}
	cols := []Column{
		{Key: 1, Label: "C1", Width: 90},
		{Key: 2, Label: "C2", Width: 95},
		{Key: 3, Label: "C3", Width: 100},
		{Key: 4, Label: "C4", Width: 105, Hidden: true},
		{Key: 5, Label: "C5", Width: 110},
		{Key: 6, Label: "C6", Width: 120},
	}
	p := &cellPage{cols: cols, cmd: 72, src: g, total: len(g.keys)}
	p.t.Horizontal = true
	p.t.Frozen = 2
	var sel CellSelection
	p.t.CellSelection = &sel

	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 480, Height: 260}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		draw := func() { w.Invalidate(); win32.Update(h) }
		draw()

		frozenRects := map[uint64]int32{}
		for _, c := range p.t.columns {
			if c.key == 1 || c.key == 2 {
				frozenRects[c.key] = c.box.Left
			}
		}
		p.t.ScrollX = math.MaxInt32
		draw()
		if p.t.MaxScrollX <= 0 || p.t.ScrollX <= 0 {
			t.Fatal("horizontal scroll not engaged", p.t.MaxScrollX, p.t.ScrollX)
		}
		if len(p.t.columns) < 2 {
			t.Fatal("frozen columns missing")
		}
		for _, c := range p.t.columns {
			if (c.key == 1 || c.key == 2) && c.box.Left != frozenRects[c.key] {
				t.Fatal("frozen column moved on ScrollX", c.key, c.box.Left)
			}
		}
		// cellAtPoint agrees with CellAt on every visible cell sample (frozen + clipped).
		for _, c := range p.t.columns {
			for _, r := range p.t.rows {
				pt := gfx.Point{X: (c.box.Left + c.box.Right) / 2, Y: r.top + p.t.line/2}
				// Skip points inside frozen overlap region where t.columns may overlap:
				// layoutColumns clips non-frozen boxes at cut so boxes never overlap.
				_, ck, ok := p.t.cellAtPoint(pt)
				cr, cc := p.t.CellAt(pt)
				if !ok || ck != c.key || cr != r.key || cc != c.key {
					t.Fatalf("cellAtPoint/CellAt mismatch got (%d,%d,%v) CellAt (%d,%d) want (%d,%d)", r.key, ck, ok, cr, cc, r.key, c.key)
				}
			}
		}

		// Select frozen column 1 and drag far past bottom-right: clamps to last visible cell.
		var lastRow visibleRow
		firstRow := lastRow
		for _, r := range p.t.rows {
			if r.top > lastRow.top {
				lastRow = r
			}
		}
		firstTop := int32(math.MaxInt32)
		for _, r := range p.t.rows {
			if r.top < firstTop {
				firstTop = r.top
				firstRow = r
			}
		}
		lastColKey := p.t.columns[len(p.t.columns)-1].key
		if lastColKey != 6 {
			t.Fatal("expected last visible column key 6", lastColKey)
		}
		p1 := cellPointForKeys(t, &p.t, 1005, 1)
		if !p.t.dragCells(g, len(g.keys), p1, true, false) {
			t.Fatal("frozen anchor not claimed")
		}
		p.t.dragCells(g, len(g.keys), gfx.Point{X: p.t.body.Right + 500, Y: p.t.body.Bottom + 500}, false, false)
		if er, ec := sel.Endpoint(); er != lastRow.key || ec != lastColKey {
			t.Fatalf("bottom-right clamp endpoint (%d,%d) want (%d,%d)", er, ec, lastRow.key, lastColKey)
		}
		// CellRect of last visible cell ends at body bottom and header matches columns up to lastColKey.
		lr, ok := p.t.CellRect(lastRow.key, lastColKey)
		if !ok || lr.Bottom != p.t.body.Bottom {
			t.Fatalf("last visible cell rect %+v body %+v", lr, p.t.body)
		}
		// Drag far negative clamps to top-left visible cell (first drawn row, frozen col 1).
		p.t.dragCells(g, len(g.keys), gfx.Point{X: -10000, Y: -10000}, false, false)
		if er, ec := sel.Endpoint(); er != firstRow.key || ec != 1 {
			t.Fatalf("top-left clamp endpoint (%d,%d) want (%d,%d)", er, ec, firstRow.key, 1)
		}
		// Also drag vertically in all four directions from frozen boundary to row above and below.
		p.t.dragCells(g, len(g.keys), cellPointForKeys(t, &p.t, lastRow.key, 2), true, false)
		p.t.dragCells(g, len(g.keys), gfx.Point{X: 0, Y: -500}, false, false)
		if er, ec := sel.Endpoint(); er != firstRow.key || ec != 1 {
			t.Fatalf("left-edge clamp endpoint (%d,%d)", er, ec)
		}

		// Empty source and all-hidden columns never select or panic.
		emptyPt := gfx.Point{X: p.t.columns[0].box.Left + 5, Y: p.t.body.Top + 5}
		p.total = 0
		draw()
		if p.t.SelectCellAt(g, 0, emptyPt, false) || p.t.DragCells(g, 0, emptyPt, true) {
			t.Fatal("selected on empty table")
		}
		p.total = len(g.keys)
		for i := range p.cols {
			p.cols[i].Hidden = true
		}
		sel.Clear()
		draw()
		if len(p.t.columns) != 0 || p.t.DragCells(g, len(g.keys), emptyPt, true) {
			t.Fatal("all-hidden columns laid out or claimed")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// millionRows never allocates a row slice; keys are arithmetic stable IDs.
type millionRows struct {
	vals                []string
	rowCalls, cellCalls int
	rowMin, rowMax      int
	cellMin, cellMax    int
}

func (m *millionRows) resetCalls() {
	m.rowCalls, m.cellCalls = 0, 0
	m.rowMin, m.rowMax = 0, -1
	m.cellMin, m.cellMax = 0, -1
}

func (m *millionRows) RowKey(i int) uint64 {
	m.rowCalls++
	trackIndex(i, &m.rowMin, &m.rowMax)
	return uint64(i+1)*3 + 1
}

func (m *millionRows) CellText(i int, col uint64) string {
	m.cellCalls++
	trackIndex(i, &m.cellMin, &m.cellMax)
	return m.vals[(i+int(col))%len(m.vals)]
}

func TestTableCellMillionRowVirtualization(t *testing.T) {
	m := &millionRows{vals: []string{"中文甲", "b", "c,含逗号", "d", "e", "f", "g", "h"}}
	cols := []Column{
		{Key: 1, Label: "一", Width: 80},
		{Key: 2, Label: "二", Width: 80},
		{Key: 3, Label: "隐", Width: 80, Hidden: true},
		{Key: 4, Label: "四", Width: 80},
		{Key: 5, Label: "五", Width: 80},
		{Key: 6, Label: "六", Width: 80},
	}
	p := &cellPage{src: m, cols: cols, cmd: 73, total: 1_000_000}
	p.t.Offset = 700_000
	var s CellSelection
	p.t.CellSelection = &s

	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 640, Height: 400}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		m.resetCalls()
		w.Invalidate()
		win32.Update(h)
		loIdx, hiIdx := math.MaxInt, -1
		lastRowKey := uint64(0)
		for _, r := range p.t.rows {
			loIdx = min(loIdx, r.index)
			if r.index > hiIdx {
				hiIdx, lastRowKey = r.index, r.key
			}
		}
		first, end := loIdx, hiIdx+1
		visCols := 0
		for _, c := range cols {
			if !c.Hidden {
				visCols++
			}
		}
		if m.cellMin < first || m.cellMax >= end || m.cellCalls != (end-first)*visCols {
			t.Fatalf("CellText outside viewport: [%d..%d] calls=%d want rows [%d..%d) cols=%d", m.cellMin, m.cellMax, m.cellCalls, first, end, visCols)
		}
		if m.rowCalls > (end - first) {
			t.Fatalf("RowKey calls %d exceed viewport rows %d", m.rowCalls, end-first)
		}

		// Select visible anchor and extend to last visible cell; draw again: CellText still viewport-only.
		firstRowKey := uint64(0)
		for _, r := range p.t.rows {
			if r.index == first {
				firstRowKey = r.key
			}
		}
		m.resetCalls()
		p1 := cellPointForKeys(t, &p.t, firstRowKey, 1)
		if !p.t.SelectCellAt(m, p.total, p1, false) {
			t.Fatal("select million row anchor")
		}
		if !p.t.SelectCellAt(m, p.total, cellPointForKeys(t, &p.t, lastRowKey, 6), true) {
			t.Fatal("select million row endpoint")
		}
		m.resetCalls()
		w.Invalidate()
		win32.Update(h)
		if m.cellMin < first || m.cellMax >= end || m.cellCalls != (end-first)*visCols || m.rowCalls > (end-first)+2 {
			t.Fatalf("selected frame fetched out of viewport: cellMin=%d max=%d calls=%d want [%d,%d) cells %d; rowCalls=%d",
				m.cellMin, m.cellMax, m.cellCalls, first, end, (end-first)*visCols, m.rowCalls)
		}

		// Every drag move performs only O(1) hint lookups and zero CellText calls.
		pts := []gfx.Point{
			cellPointForKeys(t, &p.t, lastRowKey, 6),
			cellPointForKeys(t, &p.t, firstRowKey, 1),
			cellPointForKeys(t, &p.t, firstRowKey, 4),
		}
		if !p.t.dragCells(m, p.total, pts[0], true, false) {
			t.Fatal("million drag start")
		}
		for _, pt := range pts {
			m.resetCalls()
			if !p.t.dragCells(m, p.total, pt, false, false) {
				t.Fatal("million drag move dropped")
			}
			if m.rowCalls > 2 || m.cellCalls != 0 {
				t.Fatalf("drag move scanned source: rowCalls=%d cellCalls=%d", m.rowCalls, m.cellCalls)
			}
		}
		m.resetCalls()
		if !s.Revalidate(m, p.total, cols) || m.rowCalls != 2 || m.cellCalls != 0 {
			t.Fatal("hint-valid Revalidate not O(1)", m.rowCalls, m.cellCalls)
		}

		// Last visible row on last page (clamped offset).
		p.t.Offset = math.MaxInt
		w.Invalidate()
		win32.Update(h)
		lastRowIdx := -1
		var maxKey uint64
		for _, r := range p.t.rows {
			if r.index > lastRowIdx {
				lastRowIdx = r.index
				maxKey = r.key
			}
		}
		if maxKey != uint64(p.total)*3+1 {
			t.Fatalf("last row key %d want %d", maxKey, uint64(p.total)*3+1)
		}
		// Select last row cell and export it as TSV.
		if !p.t.SelectCellAt(m, p.total, cellPointForKeys(t, &p.t, maxKey, 1), false) {
			t.Fatal("select last row cell")
		}
		got := exportString(t, &s, m, p.total, cols, ExportTSV, false)
		wantLast := m.CellText(lastRowIdx, 1) + "\r\n"
		if got != wantLast {
			t.Fatalf("last row export %q want %q", got, wantLast)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTableCellThemesDPIAndHandles(t *testing.T) {
	texts := map[uint64]map[uint64]string{}
	rows := []uint64{201, 202, 203, 204, 205, 206}
	vals := [][4]string{
		{"壹一", "贰一", "叁一", "肆一"},
		{"壹二", "贰二", "叁二", "肆二"},
		{"壹三", "贰三", "叁三", "肆三"},
		{"壹四", "贰四", "叁四", "肆四"},
		{"壹五", "贰五", "叁五", "肆五"},
		{"壹六", "贰六", "叁六", "肆六"},
	}
	for i, k := range rows {
		texts[k] = map[uint64]string{1: vals[i][0], 2: vals[i][1], 3: vals[i][2], 4: vals[i][3]}
	}
	g := &selGrid{keys: rows, text: texts}
	cols := []Column{
		{Key: 1, Label: "列一", Width: 110, MinWidth: 50},
		{Key: 2, Label: "列二", Width: 110, MinWidth: 50},
		{Key: 3, Label: "列三", Width: 110, MinWidth: 50},
		{Key: 4, Label: "列四", Width: 110, MinWidth: 50},
	}
	p := &cellPage{src: g, cols: cols, cmd: 74, total: len(rows)}
	var s CellSelection
	p.t.CellSelection = &s
	wantTSV := "列二\t列三\t列四\r\n贰二\t叁二\t肆二\r\n贰三\t叁三\t肆三\r\n贰四\t叁四\t肆四\r\n"

	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 1100, Height: 700}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		draw := func() { w.Invalidate(); win32.Update(h) }
		draw()
		if !p.t.SelectCellAt(g, len(rows), cellPointForKeys(t, &p.t, 202, 2), false) ||
			!p.t.SelectCellAt(g, len(rows), cellPointForKeys(t, &p.t, 204, 4), true) {
			t.Fatal("initial cell selection failed")
		}

		for _, dpi := range []int32{96, 144, 192} {
			win32.Send(h, 0x2e0, uintptr(dpi)|uintptr(dpi)<<16, 0) // WM_DPICHANGED
			for _, dark := range []bool{false, true} {
				theme := gfx.DefaultTheme(dark)
				w.SetTheme(theme)
				draw()
				if w.DPI() != dpi {
					t.Fatalf("DPI not applied: got %d want %d", w.DPI(), dpi)
				}
				if len(p.visibleCell) == 0 || len(p.t.rows) < 4 || len(p.t.columns) != 4 {
					t.Fatalf("layout at dpi=%d: cells=%d rows=%d cols=%d", dpi, len(p.visibleCell), len(p.t.rows), len(p.t.columns))
				}
				img := w.Snapshot()
				for _, vc := range p.visibleCell {
					wantSel := vc.Row >= 202 && vc.Row <= 204 && vc.Column >= 2 && vc.Column <= 4
					if vc.Selected != wantSel {
						t.Fatalf("dpi=%d dark=%v cell (%d,%d) Selected=%v want %v", dpi, dark, vc.Row, vc.Column, vc.Selected, wantSel)
					}
					sx := int(vc.Rect.Left) + 2
					sy := int((vc.Rect.Top + vc.Rect.Bottom) / 2)
					px := img.RGBAAt(sx, sy)
					gotColor := gfx.RGB(px.R, px.G, px.B)
					if wantSel && gotColor != theme.AccentSoft {
						t.Fatalf("dpi=%d dark=%v selected cell (%d,%d) pixel %x want AccentSoft %x", dpi, dark, vc.Row, vc.Column, gotColor, theme.AccentSoft)
					}
					if !wantSel && gotColor == theme.AccentSoft {
						t.Fatalf("dpi=%d dark=%v unselected cell (%d,%d) painted AccentSoft", dpi, dark, vc.Row, vc.Column)
					}
					// Physical hit resolution matches drawn/highlighted cell rect and CellAt.
					pt := gfx.Point{X: (vc.Rect.Left + vc.Rect.Right) / 2, Y: (vc.Rect.Top + vc.Rect.Bottom) / 2}
					hr, hc, ok := p.t.cellAtPoint(pt)
					cr, cc := p.t.CellAt(pt)
					if !ok || hr.key != vc.Row || hc != vc.Column || cr != vc.Row || cc != vc.Column {
						t.Fatalf("dpi=%d hit mismatch cellAtPoint=(%d,%d,%v) CellAt=(%d,%d) want (%d,%d)", dpi, hr.key, hc, ok, cr, cc, vc.Row, vc.Column)
					}
				}
				// Exported range is identical across DPIs and themes.
				if got := exportString(t, &s, g, len(rows), cols, ExportTSV, true); got != wantTSV {
					t.Fatalf("dpi=%d dark=%v export changed:\n%q\nwant:\n%q", dpi, dark, got, wantTSV)
				}
			}
		}

		// Handle gate after warm-up at fixed DPI: GDI and USER counts must not grow.
		win32.Send(h, 0x2e0, 96|96<<16, 0)
		w.SetTheme(gfx.DefaultTheme(false))
		for range 3 {
			draw()
		}
		g0, u0, err := uitest.StableHandleBaseline(scrollHandleCounts)
		if err != nil {
			return err
		}
		pts := []gfx.Point{
			cellPointForKeys(t, &p.t, 202, 1),
			cellPointForKeys(t, &p.t, 205, 4),
			cellPointForKeys(t, &p.t, 201, 2),
			cellPointForKeys(t, &p.t, 206, 3),
		}
		for i := range 80 {
			if !p.t.dragCells(g, len(rows), pts[i%len(pts)], true, false) {
				return fmt.Errorf("handle loop drag start failed")
			}
			p.t.dragCells(g, len(rows), pts[(i+1)%len(pts)], false, false)
			s.Revalidate(g, len(rows), cols)
			if err := s.Write(io.Discard, g, len(rows), cols, ExportTSV, i%2 == 0); err != nil {
				return err
			}
			if err := s.Write(io.Discard, g, len(rows), cols, ExportCSV, i%2 == 1); err != nil {
				return err
			}
			draw()
		}
		g1, u1 := scrollHandleCounts()
		t.Logf("handle gate: GDI %d -> %d, USER %d -> %d (80 selection/draw/export cycles)", g0, g1, u0, u1)
		if g1 > g0 || u1 > u0 {
			t.Fatalf("handles grew: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// benchRows returns prebuilt strings so B/op isolates selection/export overhead.
type benchRows struct{ vals []string }

func (b *benchRows) RowKey(i int) uint64 { return uint64(i) + 1 }

func (b *benchRows) CellText(i int, col uint64) string {
	return b.vals[(i*3+int(col))%len(b.vals)]
}

func benchExport(b *testing.B, s *CellSelection, src TableRows, total int, cols []Column, format ExportFormat) {
	b.Helper()
	var count countingWriter
	if err := s.Write(&count, src, total, cols, format, true); err != nil {
		b.Fatal(err)
	}
	nbytes := count.n
	b.ReportAllocs()
	b.SetBytes(int64(nbytes))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := s.Write(io.Discard, src, total, cols, format, true); err != nil {
			b.Fatal(err)
		}
	}
}

type countingWriter struct{ n int64 }

func (w *countingWriter) Write(p []byte) (int, error) {
	w.n += int64(len(p))
	return len(p), nil
}

func BenchmarkCellSelectionSmall(b *testing.B) {
	src := &benchRows{vals: []string{"普通文本", "中文列值", "含,逗号与\"引号\"", "含\t制表符", "第一行\n第二行"}}
	cols := []Column{{Key: 1, Label: "名称"}, {Key: 2, Label: "备注"}, {Key: 3, Label: "状态"}, {Key: 4, Label: "数量"}, {Key: 5, Label: "标签"}}
	for _, tc := range []struct {
		name   string
		format ExportFormat
	}{{"tsv", ExportTSV}, {"csv", ExportCSV}} {
		b.Run(tc.name, func(b *testing.B) {
			var s CellSelection
			s.setCell(1000, 1, 999)
			s.extendCell(1002, 2, 1001) // 3 rows x 2 columns
			benchExport(b, &s, src, 1_000_000, cols, tc.format)
		})
	}
}

func BenchmarkCellSelectionLarge(b *testing.B) {
	src := &benchRows{vals: []string{"普通文本", "中文列值", "含,逗号与\"引号\"", "含\t制表符", "第一行\n第二行"}}
	cols := []Column{{Key: 1, Label: "名称"}, {Key: 2, Label: "备注"}, {Key: 3, Label: "状态"}, {Key: 4, Label: "数量"}, {Key: 5, Label: "标签"}}
	for _, tc := range []struct {
		name   string
		format ExportFormat
	}{{"tsv", ExportTSV}, {"csv", ExportCSV}} {
		b.Run(tc.name, func(b *testing.B) {
			var s CellSelection
			s.setCell(100000, 1, 99999)
			s.extendCell(109999, 5, 109998) // 10,000 rows x 5 columns on a 1M-row source
			benchExport(b, &s, src, 1_000_000, cols, tc.format)
		})
	}
}

func BenchmarkTableCellSelectionMillion(b *testing.B) {
	src := &benchRows{vals: []string{"普通文本", "中文列值"}}
	cols := []Column{{Key: 1, Label: "名称"}, {Key: 2, Label: "备注"}}
	tb := Table{line: 28, rows: make(map[host.WidgetID]visibleRow), body: rect(0, 32, 200, 32+20*28)}
	for j, c := range cols {
		tb.columns = append(tb.columns, visibleColumn{box: rect(int32(j*100), 32, int32(j*100+100), 32+20*28), key: c.Key, colPos: j})
	}
	for i := range 20 {
		tb.rows[host.WidgetID(i+1)] = visibleRow{key: uint64(700000 + i + 1), index: 700000 + i, top: int32(32 + i*28)}
	}
	var s CellSelection
	tb.CellSelection = &s
	b.Run("SelectCellAt", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if !tb.SelectCellAt(src, 1_000_000, gfx.Point{X: 20, Y: 50}, i&1 == 1) {
				b.Fatal("select failed")
			}
		}
	})
	b.Run("RevalidateHintHit", func(b *testing.B) {
		s.setCell(700001, 1, 700000)
		s.extendCell(700002, 2, 700001)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if !s.Revalidate(src, 1_000_000, cols) {
				b.Fatal("revalidate failed")
			}
		}
	})
}
