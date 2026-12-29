package main

import (
	"fmt"
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

const total = 1_000_000

func (g *gallery) RowKey(i int) uint64 {
	if g.reverse {
		return uint64(total - i)
	}
	return uint64(i + 1)
}

func (g *gallery) CellText(i int, col uint64) string {
	k := g.RowKey(i)
	switch col {
	case 1:
		return fmt.Sprintf("%07d", k)
	case 2:
		if text, ok := g.cityEdits[k]; ok {
			return text
		}
		return [...]string{"北京", "成都", "上海", "深圳"}[(k-1)%4]
	default:
		return fmt.Sprintf("%d%%", k*13%101)
	}
}

func (g *gallery) beginCell(pt gfx.Point) {
	row, col := g.table.CellAt(pt)
	if row == 0 || col != 2 {
		return
	}
	index := int(row) - 1
	if g.reverse {
		index = total - int(row)
	}
	g.editing = row
	g.cell = host.Edit{Value: g.CellText(index, 2), Submit: applyCell, Cancel: cancelCell}
	g.cell.RequestFocus()
}

func (g *gallery) finishCell(save bool) {
	if save && g.editing != 0 {
		if text := strings.TrimSpace(g.cell.Value); text != "" {
			if g.cityEdits == nil {
				g.cityEdits = make(map[uint64]string)
			}
			g.cityEdits[g.editing] = text
		} else {
			delete(g.cityEdits, g.editing)
		}
	}
	g.editing = 0
}

func (g *gallery) drawTable(f *host.Frame, b gfx.Rect) {
	px := f.Px
	track := box(b.Right-px(14), b.Top+px(32), b.Right, b.Bottom-px(39))
	g.table.Draw(f, f.ID(1), rows, box(b.Left, b.Top, track.Left, track.Bottom), g.cols, total, g)
	if g.editing != 0 {
		if cell, ok := g.table.CellRect(g.editing, 2); ok {
			_, g.editErr = widget.TextField(f, f.ID(4), &g.cell, cell)
		} else {
			g.editing = 0
		}
	}
	g.bar.Draw(f, f.ID(2), scroll, track, total, g.table.Visible, g.table.Offset)
	var style widget.Style
	count := g.table.Selection.Count()
	if count == 0 {
		style = widget.Disabled
	}
	widget.Button(f, f.ID(3), copyRows, box(b.Right-px(108), b.Bottom-px(31), b.Right, b.Bottom), "复制所选", style)
	g.pager.Total = total
	g.pager.Page = g.table.Offset/g.pager.PageSize + 1
	g.pager.Loading = false
	g.pager.Draw(f, f.ID(4), pagerPrev, pagerNext, box(b.Left, b.Bottom-px(31), b.Right-px(115), b.Bottom))
}

func (g *gallery) Wheel(pt gfx.Point, delta int) {
	if g.page == table {
		g.wheel += delta
		g.table.Offset = max(0, min(total-g.table.Visible, g.table.Offset-3*(g.wheel/120)))
		g.wheel %= 120
	}
	if g.page == form {
		g.formScroll.Wheel(pt, delta, 0)
	}
	if g.page == textViews {
		if g.currentText == showLog {
			g.log.Wheel(pt, delta)
		} else {
			g.diff.Wheel(pt, delta)
		}
	}
}
func (g *gallery) Drag(id host.WidgetID, cmd host.CommandID, p gfx.Point, start bool) bool {
	if g.page == textViews {
		switch cmd {
		case logRow:
			return g.log.IsScrollBar(id) && g.log.Drag(p.Y, start)
		case diffRow:
			return g.diff.IsScrollBar(id) && g.diff.Drag(p.Y, start)
		}
	}
	if cmd == opacitySliderCmd {
		if g.opacitySlider.Drag(p.X, start) && g.window != nil && !g.window.SetOpacity(uint8(g.opacitySlider.Value)) {
			g.opacitySlider.Value = float64(g.window.Opacity())
			g.toast.Toast(g.window, "当前环境无法调整窗口透明度", true)
		}
		return true
	}
	if cmd == scrollForm {
		g.formScroll.Drag(p.Y, start)
		return true
	}
	if cmd == scroll {
		g.table.Offset = g.bar.Drag(p.Y, start)
		return true
	}
	return cmd == rows && g.table.Resize(g.cols, id, p.X, start)
}
func (g *gallery) Copy(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	if g.page == textViews {
		var text string
		switch cmd {
		case logRow:
			text = g.log.SelectedText(previewLog{})
		case diffRow:
			text = g.diff.SelectedText()
		}
		if text != "" {
			g.copy(w, text)
		}
	}
	if g.page == table && cmd == rows && g.table.Selection.Count() > 0 {
		g.copy(w, g.table.TSV(g, total, g.cols, true))
	}
}
