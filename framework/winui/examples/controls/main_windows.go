// Command controls is an offline work queue with a million virtual records.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

const (
	table host.CommandID = iota + 1
	groups
	scroll
	theme
	choose
	copyRow
	locate
	pending
	asc
	desc
	source
	small
	large
	splitPanels
	backTab
	nextTab
	queue
	openItem
	more
	reset
	editNote
	opacityDemo
	rowMode
	cellMode
	copyCells
	copyCellsCSV
	cellSubmit
	cellCancel
	cellTab
	exportCells
	exportCellsCSV
	applyFilters
	clearFilters
	filterCaseCmd
	pasteCells
	fillCells
	undoCells
	redoCells
	saveLayout
	restoreLayout
)

// maxCopyCells bounds clipboard copies so a million-row selection never builds a huge string.
const maxCopyCells = 4096

// maxCopyBytes bounds the complete UTF-8 clipboard text (including header and
// escaping). Larger selections must use the streaming file export.
const maxCopyBytes = 4 << 20

var errCopyLimit = errors.New("copy text exceeds 4 MiB")

type limitedBuilder struct {
	b     strings.Builder
	limit int
}

func (w *limitedBuilder) Write(p []byte) (int, error) {
	if len(p) > w.limit-w.b.Len() {
		return 0, errCopyLimit
	}
	return w.b.Write(p)
}

type cellKey struct {
	Row, Column uint64
}

type desk struct {
	notes                               map[uint64]string
	tabs                                widget.TabBar
	tools                               widget.Toolbar
	panes                               widget.Split
	boxes                               []gfx.Rect
	list                                widget.Table
	tree                                widget.Tree
	cols                                []widget.Column
	bar                                 widget.ScrollBar
	feedback                            widget.Feedback
	cells                               widget.CellSelection
	cellEdit                            widget.CellEditor
	cellExport                          widget.CellExport
	edits                               map[cellKey]string
	teamFilter, taskFilter              host.Edit
	filterCase                          bool
	filters                             widget.ColumnFilterSet
	view                                widget.TableView
	version, requestGen                 uint64
	history                             widget.TableHistory
	batch                               widget.TableBatchEditor
	savedLayout                         string
	layoutSaved                         bool
	cellMode                            bool
	dark, onlyPending, reverse, compact bool
	translucent                         bool
	wheel                               int
	info                                string
}

func newDesk() *desk {
	d := &desk{info: "双击工单编辑备注，右键复制编号，拖动表头调整列宽"}
	d.tabs.Pages = []widget.PageTab{{Command: queue, Label: "工单列表"}}
	d.tabs.Active = queue
	d.panes = widget.Split{Fraction: 0.18, MinFirst: 136, MinSecond: 428}
	d.cols = []widget.Column{{Key: 1, Label: "工单编号", Width: 145, Sort: 1}, {Key: 2, Label: "所属团队", Width: 120}, {Key: 3, Label: "状态", Width: 112}, {Key: 4, Label: "任务名称", MinWidth: 120}}
	nodes := []widget.TreeNode{{Key: 1, Label: "全部团队", Expanded: true}}
	for i, label := range teams {
		nodes = append(nodes, widget.TreeNode{Key: uint64(i + 2), Label: label, Depth: 1})
	}
	if err := d.tree.Reset(nodes); err != nil {
		panic(err)
	}
	d.tree.Selected = 1
	d.cellEdit.Editable = func(_ uint64, col uint64) bool { return col >= 2 && col <= 4 }
	d.cellEdit.Apply = d.applyCellEdit
	d.cellEdit.Submit = cellSubmit
	d.cellEdit.Cancel = cellCancel
	d.cellEdit.Tab = cellTab
	d.list.Editor = &d.cellEdit
	d.teamFilter = host.Edit{Placeholder: "团队（精确）", Submit: applyFilters}
	d.taskFilter = host.Edit{Placeholder: "任务（包含）", Submit: applyFilters}
	d.version, d.requestGen = 1, 1
	d.history = widget.TableHistory{MaxSteps: 32, MaxBytes: 256 << 10}
	d.batch = widget.TableBatchEditor{History: &d.history}
	d.rebuildView()
	return d
}

var teams = []string{"设计组", "研发组", "测试组", "交付组"}

func (d *desk) choices() []widget.MenuItem {
	return []widget.MenuItem{{Command: large, Label: "100 万条", Checked: !d.compact}, {Command: small, Label: "1 千条", Checked: d.compact}}
}

// Group and status form a periodic sequence. No row slice or sort is needed.
func (d *desk) sequence() (base, step, total int) {
	base, step, total = 1, 1, 1000000
	if d.compact {
		total = 1000
	}
	if d.tree.Selected > 1 {
		base = int(d.tree.Selected) - 1
		step = 4
		total /= 4
	}
	if d.onlyPending {
		step = 8
		total /= 2
	}
	return
}

func (d *desk) total() int { _, _, n := d.sequence(); return n }
func (d *desk) RowKey(i int) uint64 {
	base, step, n := d.sequence()
	if d.reverse {
		i = n - i - 1
	}
	if d.onlyPending && d.tree.Selected == 1 {
		return uint64(1 + i/4*8 + i%4)
	}
	return uint64(base + step*i)
}
func (d *desk) CellText(i int, col uint64) string {
	k := d.RowKey(i)
	return d.cellValue(k, col)
}
func (d *desk) cellValue(k, col uint64) string {
	if d.edits != nil {
		if v, ok := d.edits[cellKey{Row: k, Column: col}]; ok {
			return v
		}
	}
	return record(k, col)
}
func (d *desk) applyCellEdit(target widget.CellTarget, text string) error {
	if err := d.validateCellEditValue(target.Column, text); err != nil {
		return err
	}
	if d.edits == nil {
		d.edits = make(map[cellKey]string)
	}
	key := cellKey{Row: target.Row, Column: target.Column}
	text = strings.Clone(text)
	if text == record(target.Row, target.Column) {
		delete(d.edits, key)
	} else {
		d.edits[key] = text
	}
	d.version++
	d.requestGen++
	d.history.ClearRedo()
	return nil
}
func record(k, col uint64) string {
	switch col {
	case 1:
		return fmt.Sprintf("#%07d", k)
	case 2:
		return teams[(k-1)%4]
	case 3:
		if (k-1)%8 < 4 {
			return "待处理"
		}
		return "已完成"
	default:
		return []string{"校对设计稿", "更新服务配置", "运行回归测试", "准备交付清单"}[(k-1)%4]
	}
}
func box(l, t, r, b int32) gfx.Rect { return gfx.Rect{Left: l, Top: t, Right: r, Bottom: b} }
func (d *desk) Draw(f *host.Frame) {
	b, px, c := f.Bounds, f.Px, f.Theme
	f.Fill(b, c.WorkspaceSurface)
	x, y, r, z := b.Left+px(16), b.Top+px(14), b.Right-px(16), b.Bottom-px(12)
	d.boxes = widget.Layout(d.boxes, f, box(x, y, r, y+px(32)), widget.Horizontal, 12, widget.Track{Min: 142}, widget.Track{Min: 85}, widget.Track{Grow: 1})
	f.Text(d.boxes[0], gfx.FontModalTitle, c.Text, "工单浏览器", gfx.AlignLeft)
	widget.Switch(f, f.ID(9), theme, d.boxes[1], "深色", d.dark, false)
	style := widget.Style(0)
	if d.selected() == 0 {
		style = widget.Disabled
	}
	cellStyle := widget.Style(0)
	if d.tabs.Active != queue || !d.cellMode || !d.cells.Active() {
		cellStyle = widget.Disabled
	}
	alphaLabel := "整窗 88%"
	if d.translucent {
		alphaLabel = "整窗 100%"
	}
	tools := []widget.Tool{
		{Command: openItem, Label: "查看详情", Style: style | widget.Primary},
		{Command: copyRow, Label: "复制编号", Style: style},
		{Command: copyCells, Label: "复制选区", Style: cellStyle},
		{Command: locate, Label: "粘贴并定位"}, {Command: choose, Label: "选择文件"}, {Command: reset, Label: "重置视图"},
		{Command: opacityDemo, Label: alphaLabel},
	}
	d.tools.Draw(f, f.ID(10), d.boxes[2], more, append(tools, d.p29Tools()...))
	y += px(46)
	d.tabs.Draw(f, f.ID(11), box(x, y, r, y+px(32)), backTab, nextTab)
	y += px(46)
	if d.tabs.Active != queue {
		d.drawDetail(f, box(x, y, r, z))
		d.feedback.Draw(f)
		return
	}
	widget.Select(f, f.ID(12), source, box(x, y, x+px(128), y+px(32)), d.choices(), "数据量", false)
	widget.CheckBox(f, f.ID(13), pending, box(x+px(148), y, x+px(267), y+px(32)), "仅待处理", d.onlyPending, false)
	widget.Radio(f, f.ID(14), asc, box(x+px(277), y, x+px(365), y+px(32)), "升序", !d.reverse, false)
	widget.Radio(f, f.ID(15), desc, box(x+px(370), y, x+px(459), y+px(32)), "降序", d.reverse, false)
	widget.Radio(f, f.ID(17), rowMode, box(x+px(470), y, x+px(556), y+px(32)), "行模式", !d.cellMode, false)
	widget.Radio(f, f.ID(18), cellMode, box(x+px(560), y, x+px(646), y+px(32)), "单元格", d.cellMode, false)
	d.feedback.Tooltip(f, f.ID(12), box(x, y, x+px(128), y+px(32)), "切换模拟工单数量，按需绘制可见行")
	d.feedback.Tooltip(f, f.ID(18), box(x+px(560), y, x+px(646), y+px(32)), "单元格模式：拖拽或 Shift 框选，最多复制 4096 格")
	y += px(46)
	d.filterRow(f, box(x, y, r, y+px(32)))
	y += px(42)
	side, main := d.panes.Draw(f, f.ID(16), splitPanels, box(x, y, r, z-px(42)), widget.Horizontal)
	left := main.Left
	widget.Panel(f, side, px(8), c.Border, c.CardSurface)
	d.tree.Draw(f, f.ID(3), groups, box(x+px(5), y+px(8), side.Right-px(5), z-px(48)))
	if side.Bottom-side.Top >= px(200) {
		card := box(side.Left+px(10), side.Bottom-px(58), side.Right-px(10), side.Bottom-px(10))
		widget.PanelAlpha(f, card, px(8), c.Accent, c.AccentSoft, 168)
		f.Text(box(card.Left+px(8), card.Top+px(6), card.Right-px(8), card.Top+px(24)), gfx.FontSub, c.AccentText, "半透明卡片 168", gfx.AlignCenter)
		f.Text(box(card.Left+px(8), card.Top+px(24), card.Right-px(8), card.Bottom-px(4)), gfx.FontSub, c.AccentText, "PanelAlpha", gfx.AlignCenter)
	}
	rows := d.rows()
	total := d.rowCount()
	d.list.Draw(f, f.ID(4), table, box(left, y, r-px(14), z-px(42)), d.cols, total, rows)
	d.bar.Draw(f, f.ID(5), scroll, box(r-px(14), y+px(32), r, z-px(42)), total, d.list.Visible, d.list.Offset)
	end := min(total, d.list.Offset+d.list.Visible)
	ratio := 0.0
	if total > 0 {
		ratio = float64(end) / float64(total)
	}
	widget.Progress(f, box(left, z-px(39), r, z-px(35)), ratio)
	info := d.info
	if err := d.list.EditError(); err != nil {
		info = "编辑校验失败: " + err.Error()
	}
	f.Text(box(x, z-px(27), r-px(205), z), gfx.FontSub, c.Muted, info, gfx.AlignLeft)
	rangeText := fmt.Sprintf("%d – %d / %d", d.list.Offset+1, end, total)
	if total == 0 {
		rangeText = "0 / 0"
	}
	f.Text(box(r-px(203), z-px(27), r, z), gfx.FontSub, c.Text, rangeText, gfx.AlignRight)
	d.feedback.Draw(f)
}
func (d *desk) Drag(id host.WidgetID, c host.CommandID, p gfx.Point, start bool) bool {
	if c == splitPanels {
		return d.panes.Drag(p, start)
	}
	if c == scroll {
		d.list.Offset = d.bar.Drag(p.Y, start)
		return true
	}
	if c != table {
		return false
	}
	if d.list.Resize(d.cols, id, p.X, start) {
		return true
	}
	return d.list.DragCells(d.rows(), d.rowCount(), p, start)
}
func (d *desk) DragPress(w *host.Window, id host.WidgetID, c host.CommandID, p gfx.Point, start bool) bool {
	if c == splitPanels {
		return d.panes.Drag(p, start)
	}
	if c == scroll {
		d.list.Offset = d.bar.Drag(p.Y, start)
		return true
	}
	if c != table {
		return false
	}
	if d.list.Resize(d.cols, id, p.X, start) {
		return true
	}
	if d.cellMode && d.list.CellSelection != nil && d.list.Editor != nil {
		return d.list.DragCellsWithPress(d.rows(), d.rowCount(), p, start, w.PressInfo())
	}
	return d.list.DragCells(d.rows(), d.rowCount(), p, start)
}
func (d *desk) Key(w *host.Window, ev host.KeyEvent) bool {
	if d.tabs.Active != queue {
		return false
	}
	if d.cellMode && d.list.CellSelection != nil && ev.Ctrl && !ev.Alt && (ev.Key == 'Z' || ev.Key == 'z' || ev.Key == 'Y' || ev.Key == 'y') {
		if d.list.Editing() {
			return false
		}
		if ev.Repeat {
			return true
		}
		if ev.Key == 'Z' || ev.Key == 'z' {
			d.undoLastBatch(w)
		} else {
			d.redoLastBatch(w)
		}
		return true
	}
	if !d.cellMode || d.list.CellSelection == nil {
		return false
	}
	return d.list.Key(d.rows(), d.rowCount(), d.cols, ev)
}
func (d *desk) Wheel(_ gfx.Point, delta int) {
	if d.tabs.Active != queue {
		return
	}
	d.wheel += delta
	d.list.Offset = max(0, min(d.list.Offset-3*(d.wheel/120), d.rowCount()-d.list.Visible))
	d.wheel %= 120
}
func (d *desk) Context(w *host.Window, id host.WidgetID, c host.CommandID, p gfx.Point) {
	if d.cellMode && c == table {
		if k := d.list.Row(id); k != 0 {
			if !d.cells.Active() && !d.list.SelectCellAt(d.rows(), d.rowCount(), p, false) {
				return
			}
			items := []widget.MenuItem{
				{Command: copyCells, Label: "复制选区 TSV"},
				{Command: copyCellsCSV, Label: "复制选区 CSV"},
				{Command: exportCells, Label: "导出选区 TSV…"},
				{Command: exportCellsCSV, Label: "导出选区 CSV…"},
			}
			items = append(items, d.contextP29(w)...)
			widget.OpenContextMenu(w, id, p, items)
		}
		return
	}
	if k := d.list.Row(id); c == table && k != 0 {
		d.list.Selected = k
		items := []widget.MenuItem{{Command: openItem, Label: "查看详情"}, {Command: copyRow, Label: "复制编号"}, {Command: locate, Label: "粘贴并定位"}}
		items = append(items, d.contextP29(w)...)
		widget.OpenContextMenu(w, id, p, items)
	}
}
func (d *desk) find(s string) bool {
	k, e := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(s), "#"), 10, 32)
	if e != nil || k == 0 {
		return false
	}
	if !d.filters.Empty() {
		for i := 0; i < d.view.Len(); i++ {
			if d.view.RowKey(i) == k {
				d.list.Offset = i
				d.list.Selected = k
				return true
			}
		}
		return false
	}
	lo, hi := 0, d.total()
	for lo < hi {
		mid := (lo + hi) / 2
		v := d.RowKey(mid)
		if v == k {
			d.list.Offset = mid
			d.list.Selected = k
			return true
		}
		if (v < k) != d.reverse {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return false
}
func (d *desk) Activate(w *host.Window, id host.WidgetID, c host.CommandID) {
	report := func(e error) {
		if e != nil {
			d.feedback.Toast(w, e.Error(), true)
		}
	}
	if d.tabs.Handle(c) {
		return
	}
	if d.activateP29(w, c) {
		return
	}
	switch c {
	case splitPanels:
		d.panes.Fraction = 0.18
		return
	case more:
		d.tools.OpenMore(w)
		return
	case editNote:
		_, err := d.openNote(w)
		report(err)
		return
	case openItem:
		d.detail()
		return
	case reset:
		d.tabs.Active = queue
		d.tree.Selected = 1
		d.reverse = false
		d.onlyPending = false
		d.filterCase = false
		d.teamFilter.Value = ""
		d.taskFilter.Value = ""
		d.filters.Clear()
		d.panes.Fraction = 0.18
		d.cols[0].Width = 145
		d.cols[1].Width = 120
		d.cols[2].Width = 112
	case table:
		if d.cellMode {
			if a := w.Activation(); a.Double {
				row, col := d.list.CellAt(a.Point)
				if row != 0 && col != 0 {
					if !d.list.BeginEdit(d.rows(), d.rowCount(), d.cols, row, col) {
						d.feedback.Toast(w, "该单元格不可编辑", true)
					}
					return
				}
			}
			if d.list.Header(id) != 1 {
				return
			}
			d.reverse = !d.reverse
		} else {
			if key := d.list.Row(id); key != 0 {
				d.list.Selected = key
				if w.Activation().Double {
					_, err := d.openNote(w)
					report(err)
				}
				return
			}
			if d.list.Header(id) != 1 {
				return
			}
			d.reverse = !d.reverse
		}
	case rowMode, cellMode:
		d.list.CancelEdit()
		d.cellMode = c == cellMode
		d.cells.Clear()
		d.requestGen++
		if d.cellMode {
			d.list.CellSelection = &d.cells
			d.info = "单元格模式：拖拽或 Shift 框选，双击/F2 编辑，Ctrl+C 复制（≤4096 格/4 MiB），右键流式导出"
		} else {
			d.list.CellSelection = nil
			d.info = "行模式：单击选择行，双击编辑备注，右键复制编号"
		}
		return
	case cellSubmit:
		if !d.list.SubmitEdit(d.rows(), d.rowCount(), d.cols) {
			if err := d.list.EditError(); err != nil {
				d.feedback.Toast(w, err.Error(), true)
			}
		} else if !d.filters.Empty() {
			d.rebuildView()
			d.list.RevalidateCells(d.rows(), d.rowCount(), d.cols)
		}
		return
	case cellCancel:
		d.list.CancelEdit()
		return
	case cellTab:
		if !d.list.TabEdit(w, d.rows(), d.rowCount(), d.cols, w.Activation().Shift) {
			if err := d.list.EditError(); err != nil {
				d.feedback.Toast(w, err.Error(), true)
			}
		} else if !d.filters.Empty() {
			d.rebuildView()
			d.list.RevalidateCells(d.rows(), d.rowCount(), d.cols)
		}
		return
	case copyCells, copyCellsCSV:
		format := widget.ExportTSV
		if c == copyCellsCSV {
			format = widget.ExportCSV
		}
		d.copyCells(w, format)
		return
	case exportCells, exportCellsCSV:
		format := widget.ExportTSV
		if c == exportCellsCSV {
			format = widget.ExportCSV
		}
		d.exportCells(w, format)
		return
	case groups:
		if k := d.tree.Node(id); k != 0 {
			d.tree.Selected = k
			if k == 1 {
				d.tree.Toggle(k)
			}
		}
	case source:
		widget.OpenMenu(w, id, d.choices())
		return
	case small, large:
		if d.compact != (c == small) {
			d.clearHistory()
		}
		d.compact = c == small
	case pending:
		d.onlyPending = !d.onlyPending
	case asc, desc:
		d.reverse = c == desc
	case theme:
		d.dark = !d.dark
		w.SetTheme(gfx.DefaultTheme(d.dark))
		return
	case opacityDemo:
		if d.translucent {
			if w.SetOpacity(255) {
				d.translucent = false
			}
		} else if w.SetOpacity(224) {
			d.translucent = true
		}
		return
	case choose:
		path, ok, err := w.ChooseFile(host.FileDialog{
			Title: "选择文件以预览文件名",
			Filters: []host.FileFilter{
				{Name: "所有文件", Pattern: "*.*"},
				{Name: "文本与脚本", Pattern: "*.txt;*.sql"},
			},
		})
		if ok {
			d.info = "已选择 " + filepath.Base(path) + " · 未读取文件内容"
		}
		report(err)
		return
	case copyRow:
		if d.selected() != 0 {
			report(w.CopyText(fmt.Sprintf("#%07d", d.selected()), func(e error) {
				if e == nil {
					d.feedback.Toast(w, "已复制编号", false)
				} else {
					report(e)
				}
			}))
		}
		return
	case locate:
		report(w.ReadText(func(s string, e error) {
			if e != nil {
				report(e)
			} else if !d.find(s) {
				d.feedback.Toast(w, "当前范围内未找到该编号", true)
			} else {
				d.tabs.Active = queue
				w.Invalidate()
			}
		}))
		return
	default:
		return
	}
	d.list.Offset, d.list.Selected = 0, 0
	for i := range d.cols {
		d.cols[i].Sort = 0
		if d.cols[i].Key == 1 {
			d.cols[i].Sort = 1
			if d.reverse {
				d.cols[i].Sort = -1
			}
		}
	}
	d.touchSource()
	d.rebuildView()
	if d.cellMode {
		// Sort, filter, group, source-size and reset changes pass through here.
		d.list.RevalidateCells(d.rows(), d.rowCount(), d.cols)
	}
}

// Copy implements host.CopyView for Ctrl+C in cell mode.
func (d *desk) Copy(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	if cmd == table && d.cellMode {
		d.copyCells(w, widget.ExportTSV)
	}
}

func (d *desk) cellCopyText(format widget.ExportFormat) (string, int, int, error) {
	s := d.list.CellSelection
	if s == nil || !s.Active() {
		return "", 0, 0, fmt.Errorf("请先框选单元格")
	}
	if !s.Revalidate(d.rows(), d.rowCount(), d.cols) {
		return "", 0, 0, fmt.Errorf("选区端点已不在当前数据或可见列中")
	}
	rows, ncols := s.Size(d.cols)
	if rows <= 0 || ncols <= 0 || int64(rows) > maxCopyCells || int64(ncols) > maxCopyCells ||
		int64(rows)*int64(ncols) > maxCopyCells {
		return "", rows, ncols, fmt.Errorf("选区过大（%d×%d），请缩小到 %d 格以内再复制", rows, ncols, maxCopyCells)
	}
	var b limitedBuilder
	b.limit = maxCopyBytes
	if err := s.Write(&b, d.rows(), d.rowCount(), d.cols, format, true); err != nil {
		if errors.Is(err, errCopyLimit) {
			return "", rows, ncols, fmt.Errorf("选区过大（%d×%d）：文本超过 4 MiB，请使用“导出选区 TSV/CSV…”流式导出", rows, ncols)
		}
		return "", rows, ncols, fmt.Errorf("生成选区文本失败: %w", err)
	}
	return b.b.String(), rows, ncols, nil
}

func (d *desk) copyCells(w *host.Window, format widget.ExportFormat) {
	text, rows, ncols, err := d.cellCopyText(format)
	if err != nil {
		d.feedback.Toast(w, err.Error(), true)
		return
	}
	report := func(e error) {
		if e != nil {
			d.feedback.Toast(w, "复制选区失败: "+e.Error(), true)
		} else {
			d.feedback.Toast(w, fmt.Sprintf("已复制 %d×%d 选区", rows, ncols), false)
		}
	}
	if err := w.CopyText(text, report); err != nil {
		report(err)
	}
}

type exportRows struct {
	keys              []uint64
	base, step, total int
	reverse           bool
	pendingFirst      bool
	edits             map[cellKey]string
}

func (d *desk) exportSnapshot() *exportRows {
	base, step, total := d.sequence()
	edits := make(map[cellKey]string, len(d.edits))
	for k, v := range d.edits {
		edits[k] = v
	}
	// The export runs off-thread. Freeze the filtered row order, keeping the
	// constant-space sequence for unfiltered million-row views.
	var keys []uint64
	if !d.filters.Empty() {
		total = d.rowCount()
		keys = make([]uint64, total)
		for i := range keys {
			keys[i] = d.view.RowKey(i)
		}
	}
	return &exportRows{
		keys: keys, base: base, step: step, total: total, reverse: d.reverse,
		pendingFirst: d.onlyPending && d.tree.Selected == 1, edits: edits,
	}
}

func (s *exportRows) RowKey(i int) uint64 {
	if i < 0 || i >= s.total {
		return 0
	}
	if s.keys != nil {
		return s.keys[i]
	}
	if s.reverse {
		i = s.total - i - 1
	}
	if s.pendingFirst {
		return uint64(1 + i/4*8 + i%4)
	}
	return uint64(s.base + s.step*i)
}

func (s *exportRows) CellText(i int, col uint64) string {
	k := s.RowKey(i)
	if k == 0 {
		return ""
	}
	if v, ok := s.edits[cellKey{Row: k, Column: col}]; ok {
		return v
	}
	return record(k, col)
}

func (d *desk) startCellExport(w *host.Window, path string, format widget.ExportFormat) error {
	if d.list.CellSelection == nil || !d.list.CellSelection.Active() {
		return errors.New("请先框选单元格")
	}
	src := d.exportSnapshot()
	opts := widget.CellExportOptions{
		Format: format, Header: true, Path: path,
		Progress: func(p widget.ExportProgress) {
			d.info = fmt.Sprintf("正在导出 %d/%d 行…", p.Rows, p.Total)
			w.Invalidate()
		},
		Done: func(r widget.CellExportResult) {
			switch {
			case r.Err != nil:
				d.info = "导出失败: " + r.Err.Error()
				if !r.Canceled {
					d.feedback.Toast(w, d.info, true)
				}
			case r.Path != "":
				d.info = fmt.Sprintf("已导出 %d 行到 %s", r.Rows, r.Path)
				d.feedback.Toast(w, "导出完成", false)
			}
			w.Invalidate()
		},
	}
	if err := d.cellExport.Start(w, d.list.CellSelection, src, src.total, d.cols, opts); err != nil {
		if errors.Is(err, widget.ErrNoCellSelection) {
			return errors.New("请先框选单元格")
		}
		return err
	}
	d.info = "正在导出…"
	return nil
}

func (d *desk) exportCells(w *host.Window, format widget.ExportFormat) {
	if d.list.CellSelection == nil || !d.list.CellSelection.Active() {
		d.feedback.Toast(w, "请先框选单元格", true)
		return
	}
	ext, name := ".tsv", "TSV 文本"
	if format == widget.ExportCSV {
		ext, name = ".csv", "CSV 文本"
	}
	path, ok, err := w.ChooseFile(host.FileDialog{
		Title: "导出单元格选区（流式）", DefaultExt: ext, Name: "cells" + ext, Save: true,
		NoOverwritePrompt: false,
		Filters:           []host.FileFilter{{Name: name, Pattern: "*" + ext}, {Name: "所有文件", Pattern: "*.*"}},
	})
	if err != nil {
		d.feedback.Toast(w, err.Error(), true)
		return
	}
	if !ok {
		return
	}
	if err := d.startCellExport(w, path, format); err != nil {
		d.feedback.Toast(w, err.Error(), true)
	}
}
func (d *desk) selected() uint64 {
	if d.tabs.Active >= 100 {
		return uint64((d.tabs.Active - 100) / 2)
	}
	return d.list.Selected
}
func (d *desk) detail() {
	k := d.selected()
	if k == 0 {
		return
	}
	c := host.CommandID(100 + 2*k)
	if !d.tabs.Handle(c) {
		d.tabs.Pages = append(d.tabs.Pages, widget.PageTab{Command: c, Close: c + 1, Label: fmt.Sprintf("#%07d", k)})
		d.tabs.Active = c
	}
}
func (d *desk) drawDetail(f *host.Frame, b gfx.Rect) {
	px, c := f.Px, f.Theme
	k := d.selected()
	widget.Panel(f, b, px(9), c.Border, c.CardSurface)
	d.boxes = widget.Layout(d.boxes, f, box(b.Left+px(24), b.Top+px(12), b.Right-px(24), b.Bottom-px(12)), widget.Vertical, 6, widget.Track{Min: 50}, widget.Track{Min: 36}, widget.Track{Min: 36}, widget.Track{Min: 36})
	f.Text(d.boxes[0], gfx.FontModalTitle, c.Text, fmt.Sprintf("工单 #%07d", k), gfx.AlignLeft)
	action := d.boxes[0]
	action.Left = action.Right - px(116)
	action.Top += px(9)
	action.Bottom = action.Top + px(32)
	widget.Button(f, f.ID(70), editNote, action, "编辑备注", widget.Primary)
	for i, label := range []string{"任务名称", "所属团队", "工单状态"} {
		row := d.boxes[i+1]
		f.Text(row, gfx.FontBody, c.Muted, label, gfx.AlignLeft)
		row.Left += px(106)
		f.Text(row, gfx.FontBodyBold, c.AccentText, d.cellValue(k, []uint64{4, 2, 3}[i]), gfx.AlignLeft)
	}
	row := d.boxes[3]
	row.Top = row.Bottom + px(6)
	row.Bottom = row.Top + px(36)
	if row.Bottom <= b.Bottom {
		f.Text(row, gfx.FontBody, c.Muted, "本地备注", gfx.AlignLeft)
		row.Left += px(106)
		text := d.notes[k]
		if text == "" {
			text = "暂无备注"
		}
		f.Text(row, gfx.FontBody, c.Text, text, gfx.AlignLeft)
	}
}
func run(smoke bool) error {
	d := newDesk()
	defer d.clearHistory()
	return host.Run(func(a *host.App) error {
		w, e := a.Open(host.Options{Title: "WinUI  ·  离线示例", Width: 920, Height: 594, MinWidth: 740, MinHeight: 400, Theme: gfx.DefaultTheme(false)}, d)
		if e != nil {
			return e
		}
		if smoke {
			defer w.Close()
			if w.Snapshot() == nil || d.list.Visible < 1 || !d.find("#0999999") {
				return fmt.Errorf("initial layout or lookup failed")
			}
			d.Activate(w, 0, theme)
			if w.Snapshot() == nil || d.list.Offset+d.list.Visible != d.total() {
				return fmt.Errorf("tail layout failed")
			}
			d.Activate(w, 0, opacityDemo)
			if w.Opacity() != 224 || w.Snapshot() == nil {
				return fmt.Errorf("window opacity demo failed")
			}
			d.Activate(w, 0, opacityDemo)
			if w.Opacity() != 255 {
				return fmt.Errorf("window opacity reset failed")
			}
			d.detail()
			w.Invalidate()
			if w.Snapshot() == nil || d.selected() != 999999 {
				return fmt.Errorf("open detail failed")
			}
			modal, err := d.openNote(w)
			if err != nil {
				return err
			}
			if modal.Snapshot() == nil {
				return fmt.Errorf("note editor unavailable")
			}
			modal.Close()
		}
		return nil
	})
}
func main() {
	smoke := flag.Bool("smoke", false, "check the view on a private desktop")
	flag.Parse()
	start := func() int {
		if e := run(*smoke); e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		return 0
	}
	if *smoke {
		os.Exit(host.RunChecks(20*time.Second, start))
	}
	os.Exit(start())
}
