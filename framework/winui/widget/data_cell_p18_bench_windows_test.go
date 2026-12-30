package widget

import (
	"io"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

func p18VisibleTable(total int) (*millionRows, Table, CellSelection, []Column, []visibleRow) {
	src := &millionRows{vals: []string{"甲", "乙", "丙", "丁", "戊"}}
	cols := []Column{{Key: 1, Label: "一", Width: 90}, {Key: 2, Label: "二", Width: 90}, {Key: 3, Label: "三", Width: 90}, {Key: 4, Label: "四", Width: 90}, {Key: 5, Label: "五", Width: 90}}
	base := max(0, total-20)
	tb := Table{line: 28, rows: make(map[host.WidgetID]visibleRow, 20), body: rect(0, 32, 450, 32+20*28), Visible: 20, Offset: base, dpi: 96, view: rect(0, 0, 460, 700)}
	for j, c := range cols {
		tb.columns = append(tb.columns, visibleColumn{box: rect(int32(j*90), 32, int32(j*90+90), 32+20*28), key: c.Key, colPos: j, index: j})
	}
	rows := make([]visibleRow, 0, 20)
	for i := range 20 {
		idx := base + i
		r := visibleRow{key: uint64(idx+1)*3 + 1, index: idx, top: int32(32 + i*28)}
		tb.rows[host.WidgetID(i+1)] = r
		rows = append(rows, r)
	}
	var s CellSelection
	tb.CellSelection = &s
	return src, tb, s, cols, rows
}

func BenchmarkP18Selection(b *testing.B) {
	for _, tc := range []struct {
		name  string
		total int
	}{{"1k", 1000}, {"1m", 1_000_000}} {
		b.Run(tc.name, func(b *testing.B) {
			src, tb, s, _, rows := p18VisibleTable(tc.total)
			tb.CellSelection = &s
			pt := gfx.Point{X: 40, Y: rows[0].top + 10}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if !tb.SelectCellAt(src, tc.total, pt, i&1 == 1) {
					b.Fatal("select failed")
				}
			}
		})
	}
}

func BenchmarkP18Navigation(b *testing.B) {
	for _, tc := range []struct {
		name  string
		total int
	}{{"1k", 1000}, {"1m", 1_000_000}} {
		b.Run(tc.name, func(b *testing.B) {
			src, tb, s, cols, rows := p18VisibleTable(tc.total)
			tb.CellSelection = &s
			s.setCell(rows[0].key, 1, rows[0].index)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				ev := host.KeyEvent{Key: 40}
				if i&1 == 1 {
					ev.Key = 38
				}
				if !tb.Key(src, tc.total, cols, ev) {
					b.Fatal("key failed")
				}
			}
		})
	}
}

func BenchmarkP18BoundedExport(b *testing.B) {
	for _, tc := range []struct {
		name  string
		total int
	}{{"1k", 1000}, {"1m", 1_000_000}} {
		b.Run(tc.name, func(b *testing.B) {
			src := &benchRows{vals: []string{"普通文本", "中文列值", "含,逗号与\"引号\"", "含\t制表符", "第一行\n第二行"}}
			cols := []Column{{Key: 1, Label: "一"}, {Key: 2, Label: "二"}, {Key: 3, Label: "三"}, {Key: 4, Label: "四"}, {Key: 5, Label: "五"}}
			var s CellSelection
			s.setCell(100, 1, 99)
			s.extendCell(199, 5, 198)
			var count countingWriter
			if err := s.Write(&count, src, tc.total, cols, ExportTSV, true); err != nil {
				b.Fatal(err)
			}
			nbytes := count.n
			b.ReportAllocs()
			b.SetBytes(int64(nbytes))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := s.Write(io.Discard, src, tc.total, cols, ExportTSV, true); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
