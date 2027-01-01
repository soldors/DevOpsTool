package main

// P32 · SQL 结果只读表格预览（WinUI 专业表格只读试点）。
// 入口：结果右键菜单「只读表格预览…」（仅结果页、结果仍绑定且存在可读列时可用）。
// 视图自持全部状态（不在 modalDialog 加字段、不加全局可变表），复用 widget.Table、
// TableView、CellSelection、CompileColumnFilters 与版本化列布局。只读：永不挂 CellEditor，
// 不粘贴、不执行 DML/提交、不访问数据库，也不改写原网格选区/筛选/排序/分页/滚动状态。

import (
	"errors"
	"fmt"
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

const (
	p32CmdTable host.CommandID = 2001 + iota
	p32CmdVBar
	p32CmdHBar
	p32CmdApplyFilter
	p32CmdClearAllFilters
	p32CmdResetLayout
	p32CmdToggleReorder
	p32CmdCopySelection
	p32CmdClosePreview
)

const p32SlotCmdBase host.CommandID = 2100

// slot 内偏移：0 选列循环按钮、1 包含/精确切换、2 大小写切换、3 单项清除。
func p32SlotCmd(slot, kind int) host.CommandID {
	return p32SlotCmdBase + host.CommandID(slot*8+kind)
}

const (
	p32TableWidgetID    uint64 = 3101
	p32VBarWidgetID     uint64 = 3102
	p32HBarWidgetID     uint64 = 3103
	p32SlotEditWidgetID uint64 = 3200 // +slot

	p32FilterSlotCount = 2
)

type p32FilterSlot struct {
	edit      host.Edit
	colKey    uint64 // 稳定列键（widget.Column.Key），重排列后仍指向原列
	mode      widget.ColumnFilterMode
	caseSens  bool
	applied   bool
	appliedF  widget.ColumnFilter
	appliedOK bool
}

type p32PreviewRects struct {
	summaryR, noticeR               gfx.Rect
	slotColR, slotModeR             [2]gfx.Rect
	slotCaseR, slotEditR            [2]gfx.Rect
	slotClearR                      [2]gfx.Rect
	applyR, clearAllR, resetLayoutR gfx.Rect
	reorderR, copyR, closeR         gfx.Rect
	tableBox, vbarTrack, hbarTrack  gfx.Rect
	hThumbR                         gfx.Rect
	footerInfoR, footerRangeR       gfx.Rect
}

type p32PreviewView struct {
	d          *nativeWindow
	session    *session
	rootResult *resultSnapshot
	snapshot   *resultSnapshot
	resultTab  int
	dataKey    resultDataKey
	sample     []resultSampleCell
	standalone bool // 仅供百万行惰性源验证直接构造同一视图（非生产菜单路径）

	provider  *p32RowProvider
	baseSrc   widget.TableRows
	cols      []widget.Column
	baseCols  []widget.Column
	colLabels map[uint64]string
	table     widget.Table
	cells     widget.CellSelection
	view      widget.TableView
	vbar      widget.ScrollBar
	filters   widget.ColumnFilterSet
	slots     [p32FilterSlotCount]p32FilterSlot

	mainFilterLower string
	initialMatched  int
	sortColKey      uint64
	sortAsc         bool
	sortActive      bool
	stagedEdits     int

	reorderMode bool
	stale       bool
	released    bool
	notice      string
	noticeErr   bool

	rects                   p32PreviewRects
	fieldIDs                [p32FilterSlotCount]host.WidgetID
	lastDPI                 int32
	wheelRem                int
	dragStartX, dragScrollX int32
}

// p32SessionStagedEdits 只读统计两类暂存/未提交编辑数量（不读取、不修改其内容）。
func p32SessionStagedEdits(s *session) int {
	if s == nil {
		return 0
	}
	n := 0
	if s.gridEdit != nil {
		n += len(s.gridEdit.changes)
	}
	if s.editTable != nil {
		n += len(s.editTable.staged.updates) + len(s.editTable.staged.inserts) + len(s.editTable.staged.deletes)
	}
	return n
}

func p32ColumnReadableCount(res *resultSnapshot) int {
	if res == nil {
		return 0
	}
	return len(res.columns)
}

func p32SQLGridPreviewAllowed(d *nativeWindow, s *session, snapshot *resultSnapshot, resultTab int) bool {
	if d == nil || d.app == nil || d.app.module != moduleSQL || s == nil || s.result == nil || snapshot == nil {
		return false
	}
	if d.app.currentSession() != s || resultTab != resultTabResults || s.view.resultTab != resultTabResults {
		return false
	}
	if s.result.active() != snapshot || d.connPicker.open || d.queryClosePrompt {
		return false
	}
	if snapshot.status != statusDone && s.result.status != statusDone {
		return false
	}
	return p32ColumnReadableCount(snapshot) > 0
}

func (d *nativeWindow) openSQLGridPreviewMenu(s *session, snapshot *resultSnapshot, resultTab int) {
	if _, err := d.openSQLGridPreview(s, snapshot, resultTab); err != nil && d != nil {
		d.setToast(err.Error())
	}
}

// openSQLGridPreview 打开只读预览。前置校验在关闭任何已有弹窗前完成，失败保留旧视图并返回原因。
func (d *nativeWindow) openSQLGridPreview(s *session, snapshot *resultSnapshot, resultTab int) (*p32PreviewView, error) {
	if !p32SQLGridPreviewAllowed(d, s, snapshot, resultTab) {
		return nil, errors.New("无法打开只读表格预览：仅结果页、当前结果集有效且存在可读列时可用")
	}
	if d.modal.open {
		if d.modal.kind != modalSQLGridPreview {
			return nil, errors.New("当前已有其他弹窗打开，请先关闭后再打开只读表格预览")
		}
		// 同一预览重开：先通过校验再同步关闭旧实例，布局由其清理回调写回同一快照。
		d.closeModal()
	}
	st := newP32SQLGridPreviewView(d, s, snapshot, resultTab)
	title := "只读表格预览"
	if !d.openWinUIModal(modalSQLGridPreview, title, 1040, 720, st, func() {
		st.persistLayout()
		st.release()
	}) {
		st.release()
		return nil, errors.New("打开只读表格预览窗口失败，原结果视图未改动")
	}
	return st, nil
}

func newP32SQLGridPreviewView(d *nativeWindow, s *session, snapshot *resultSnapshot, resultTab int) *p32PreviewView {
	provider := newP32SnapshotProvider(snapshot)
	labels := make([]string, len(snapshot.columns))
	for i, c := range snapshot.columns {
		labels[i] = c.label
		if labels[i] == "" {
			labels[i] = c.key
		}
	}
	st := newP32PreviewViewCore(provider, labels)
	st.d = d
	st.session = s
	st.rootResult = s.result
	st.snapshot = snapshot
	st.resultTab = resultTab
	st.dataKey = snapshot.dataKey()
	st.sample = snapshot.sampleCells()
	st.mainFilterLower = strings.ToLower(strings.TrimSpace(s.view.filter))
	if s.view.sortKey != "" {
		for i, col := range snapshot.columns {
			if col.key == s.view.sortKey {
				st.sortColKey = p32ColKeyOf(i)
				st.sortAsc = s.view.sortAsc
				st.sortActive = true
				break
			}
		}
	}
	st.stagedEdits = p32SessionStagedEdits(s)
	st.rebuildViewIndex(true)
	st.initialMatched = st.view.Count()
	st.notice = "支持列筛选（多列 AND）、表头排序、列宽/列序调整、框选与限额复制（只读）"
	st.noticeErr = false
	if snapshot.previewLayout.layout.Version != 0 {
		if err := st.applyLayout(snapshot.previewLayout.layout); err != nil {
			st.restoreDefaultColumns()
			st.notice = "已保存的列布局无效，已回退默认布局"
		}
	}
	st.applySortIndicator()
	return st
}

// newP32PreviewViewCore 构建视图公共骨架；不挂 CellEditor，开启单元格矩形选区与横向滚动。
func newP32PreviewViewCore(provider *p32RowProvider, labels []string) *p32PreviewView {
	if provider == nil {
		provider = &p32RowProvider{}
	}
	st := &p32PreviewView{provider: provider}
	st.baseSrc = provider
	cols := make([]widget.Column, max(0, provider.colCount))
	st.colLabels = make(map[uint64]string, len(cols))
	for i := range cols {
		label := fmt.Sprintf("列%d", i+1)
		if i < len(labels) && labels[i] != "" {
			label = labels[i]
		}
		key := p32ColKeyOf(i)
		w := int32(132)
		cols[i] = widget.Column{Key: key, Label: label, Width: w, MinWidth: 56}
		st.colLabels[key] = label
	}
	st.cols = cols
	st.baseCols = append([]widget.Column(nil), cols...)
	st.table.CellSelection = &st.cells
	st.table.Horizontal = true
	st.table.Editor = nil // 只读试点：永不挂载编辑器
	for s := 0; s < p32FilterSlotCount; s++ {
		colIdx := s
		if colIdx >= len(cols) {
			colIdx = len(cols) - 1
		}
		if colIdx < 0 {
			colIdx = 0
		}
		st.slots[s].colKey = p32ColKeyOf(colIdx)
		st.slots[s].mode = widget.FilterContains
		st.slots[s].edit.Placeholder = "输入筛选值（包含或精确）…"
		st.slots[s].edit.Submit = p32CmdApplyFilter
		st.slots[s].edit.Cancel = 0 // 非 IME 组合下 Esc 交给模态关闭；IME 组合 Esc 由宿主优先取消组合
	}
	return st
}

func (st *p32PreviewView) targetMatches() bool {
	if st == nil || st.released {
		return false
	}
	if st.standalone {
		return st.provider != nil && st.table.Editor == nil
	}
	if st.d == nil || st.d.app == nil || st.session == nil || st.snapshot == nil || st.rootResult == nil {
		return false
	}
	if st.d.app.module != moduleSQL || st.d.app.currentSession() != st.session {
		return false
	}
	if st.session.result != st.rootResult || st.session.result.active() != st.snapshot {
		return false
	}
	if st.session.view.resultTab != st.resultTab || st.resultTab != resultTabResults {
		return false
	}
	return st.snapshot.dataKey() == st.dataKey && st.snapshot.sampleMatches(st.sample)
}

// observeTarget 只置状态标志，绝不关闭窗口（Draw 中禁止重入关闭）。
func (st *p32PreviewView) observeTarget() {
	if st == nil || st.released || st.stale {
		return
	}
	if !st.targetMatches() {
		st.stale = true
		st.noticeErr = true
		st.notice = "预览绑定目标已变化，相关命令已禁用；请关闭后重新打开"
	}
}

func (st *p32PreviewView) ensureUsable() bool {
	if st == nil || st.released {
		return false
	}
	st.observeTarget()
	return !st.stale
}

func (st *p32PreviewView) persistLayout() {
	if !st.ensureUsable() || st.snapshot == nil || st.table.CellSelection == nil {
		return
	}
	lay := st.table.SaveLayout(st.cols)
	lay.SortKey, lay.SortDir = 0, 0 // 布局不携带排序状态；排序每次打开按原网格确定
	st.snapshot.previewLayout = p32SavedLayout{layout: lay}
}

func (st *p32PreviewView) release() {
	if st == nil || st.released {
		return
	}
	// 异步复制回调可能晚于关窗，连同 dataKey 内的指针一起释放。
	*st = p32PreviewView{released: true}
}

func (st *p32PreviewView) sortCompare() func(a, b int) int {
	if !st.sortActive || st.sortColKey == 0 || st.baseSrc == nil {
		return nil
	}
	srcCol, ok := st.provider.sourceColumn(st.sortColKey)
	if !ok {
		return nil
	}
	return p32BuildSortCompare(st.provider, srcCol, st.sortAsc)
}

// rebuildViewIndex 仅在打开、显式应用/清除筛选、显式排序时调用；绝不在 Draw/滚动/悬停中调用。
func (st *p32PreviewView) rebuildViewIndex(resetOffset bool) {
	if st.provider == nil {
		st.view.Reset(nil, 0, nil, nil)
		return
	}
	keep := p32MainFilterKeep(st.provider, st.mainFilterLower)
	cmp := st.sortCompare()
	st.view.ResetFiltered(st.baseSrc, st.provider.rowCount, st.filters, keep, cmp)
	if resetOffset {
		st.table.Offset = 0
	} else {
		maxOff := max(0, st.view.Len()-max(1, st.table.Visible))
		st.table.Offset = min(max(0, st.table.Offset), maxOff)
	}
	st.table.RevalidateCells(&st.view, st.view.Len(), st.cols)
}

func (st *p32PreviewView) applySortIndicator() {
	for i := range st.cols {
		if st.sortActive && st.cols[i].Key == st.sortColKey {
			if st.sortAsc {
				st.cols[i].Sort = 1
			} else {
				st.cols[i].Sort = -1
			}
		} else {
			st.cols[i].Sort = 0
		}
	}
}

func (st *p32PreviewView) compileSlotFilters() (widget.ColumnFilterSet, error) {
	var raw [p32FilterSlotCount]widget.ColumnFilter
	for i := 0; i < p32FilterSlotCount; i++ {
		raw[i] = widget.ColumnFilter{
			Column: st.slots[i].colKey, Text: st.slots[i].edit.Value,
			Mode: st.slots[i].mode, CaseSensitive: st.slots[i].caseSens,
		}
	}
	return widget.CompileColumnFilters(raw[:])
}

func (st *p32PreviewView) applyFilters() error {
	if !st.ensureUsable() {
		return errors.New("预览绑定目标已变化，无法应用筛选")
	}
	set, err := st.compileSlotFilters()
	if err != nil {
		st.notice = "筛选条件无效：" + err.Error()
		st.noticeErr = true
		return err
	}
	st.filters = set
	for i := 0; i < p32FilterSlotCount; i++ {
		s := &st.slots[i]
		s.appliedF = widget.ColumnFilter{Column: s.colKey, Text: s.edit.Value, Mode: s.mode, CaseSensitive: s.caseSens}
		// 与 CompileColumnFilters 规则严格一致：包含+空文本被省略，精确+空文本保留。
		s.appliedOK = !(s.mode == widget.FilterContains && s.edit.Value == "")
		s.applied = s.appliedOK
	}
	st.rebuildViewIndex(true) // 筛选后回顶部并重校验选区
	st.notice = fmt.Sprintf("已应用 %d 个列筛选条件（AND），匹配 %d 行；点击「重置布局」不影响筛选", set.Len(), st.view.Len())
	st.noticeErr = false
	return nil
}

func (st *p32PreviewView) rebuildFromAppliedSlots(cleared int) {
	var activeList []widget.ColumnFilter
	for i := 0; i < p32FilterSlotCount; i++ {
		if st.slots[i].appliedOK {
			activeList = append(activeList, st.slots[i].appliedF)
		}
	}
	set, err := widget.CompileColumnFilters(activeList)
	if err != nil {
		st.notice = "筛选条件无效：" + err.Error()
		st.noticeErr = true
		return
	}
	st.filters = set
	st.rebuildViewIndex(true)
	st.notice = fmt.Sprintf("已清除第 %d 个筛选条件，剩余 %d 个条件生效", cleared+1, set.Len())
	st.noticeErr = false
}

func (st *p32PreviewView) clearFilterSlot(slot int) {
	if slot < 0 || slot >= p32FilterSlotCount || !st.ensureUsable() {
		return
	}
	s := &st.slots[slot]
	s.edit.Value = ""
	s.mode = widget.FilterContains
	s.caseSens = false
	s.applied = false
	s.appliedOK = false
	s.appliedF = widget.ColumnFilter{}
	st.rebuildFromAppliedSlots(slot)
}

func (st *p32PreviewView) clearAllFilters() {
	if !st.ensureUsable() {
		return
	}
	for i := 0; i < p32FilterSlotCount; i++ {
		s := &st.slots[i]
		s.edit.Value = ""
		s.mode = widget.FilterContains
		s.caseSens = false
		s.applied = false
		s.appliedOK = false
		s.appliedF = widget.ColumnFilter{}
	}
	st.filters.Clear()
	st.filters = widget.ColumnFilterSet{}
	st.rebuildViewIndex(true)
	st.notice = fmt.Sprintf("已清除全部列筛选条件（保留原网格初始筛选与排序），显示 %d 行", st.view.Len())
	st.noticeErr = false
}

func (st *p32PreviewView) sortByColumnKey(key uint64) bool {
	if key == 0 || !st.ensureUsable() {
		return false
	}
	if _, ok := st.provider.sourceColumn(key); !ok {
		return false
	}
	if st.sortActive && st.sortColKey == key {
		st.sortAsc = !st.sortAsc
	} else {
		st.sortColKey, st.sortAsc, st.sortActive = key, true, true
	}
	st.applySortIndicator()
	st.rebuildViewIndex(false)
	dir := "升序"
	if !st.sortAsc {
		dir = "降序"
	}
	st.notice = fmt.Sprintf("已按列「%s」%s排序（仅预览视图，原网格排序未变）", st.colLabels[key], dir)
	st.noticeErr = false
	return true
}

func (st *p32PreviewView) restoreDefaultColumns() {
	if st.baseCols != nil {
		st.cols = append(st.cols[:0], st.baseCols...)
	}
	st.table.Offset = 0
	st.table.ScrollX = 0
	st.table.Frozen = 0
	st.applySortIndicator()
	st.table.RevalidateCells(&st.view, st.view.Len(), st.cols)
}

// applyLayout 先原子校验并恢复布局，再按当前排序设置表头指示；失败时 cols 与表格状态不变。
func (st *p32PreviewView) applyLayout(l widget.TableLayout) error {
	if l.Version != widget.TableLayoutVersion {
		return widget.ErrTableLayoutVersion
	}
	// 列键映射要求 cols 为非零唯一键；RestoreLayout 内部先完整验证再原子替换。
	backup := append([]widget.Column(nil), st.cols...)
	frozen, scrollX, offset := st.table.Frozen, st.table.ScrollX, st.table.Offset
	if err := st.table.RestoreLayout(&st.view, st.view.Len(), st.cols, l); err != nil {
		copy(st.cols, backup)
		st.table.Frozen, st.table.ScrollX, st.table.Offset = frozen, scrollX, offset
		return err
	}
	st.table.RevalidateCells(&st.view, st.view.Len(), st.cols)
	return nil
}

func (st *p32PreviewView) resetLayout() {
	if !st.ensureUsable() {
		return
	}
	st.restoreDefaultColumns()
	st.persistLayout()
	st.notice = "已重置为默认列宽与列顺序（列布局不保存筛选词）"
	st.noticeErr = false
}

// copySelection 只在限额 TSV 完整生成成功后复用 OpsTool 复制路径写入剪贴板。
func (st *p32PreviewView) copySelection(w *host.Window) bool {
	if !st.ensureUsable() {
		return false
	}
	text, rows, ncols, err := p32BuildSelectionTSV(&st.cells, &st.view, st.view.Len(), st.cols)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, errP32CopyLimitCells) || errors.Is(err, errP32CopyLimitBytes) {
			msg += "；已取消复制，剪贴板保持原内容未变"
		}
		st.notice = msg
		st.noticeErr = true
		if w != nil {
			w.Invalidate()
		}
		return false
	}
	if st.d == nil {
		st.notice = "复制失败：窗口环境不可用，剪贴板未改动"
		st.noticeErr = true
		return false
	}
	ok := st.d.copyForInput(text, func() {
		if !st.released {
			st.notice = fmt.Sprintf("已复制选区 %d 行 × %d 列（%d 字节 UTF-8）", rows, ncols, len(text))
			st.noticeErr = false
		}
		if w != nil {
			w.Invalidate()
		}
	})
	if !ok {
		st.notice = "复制失败：剪贴板正忙或写入被拒绝，未写入部分内容"
		st.noticeErr = true
	}
	return ok
}

func (st *p32PreviewView) computeLayout(f *host.Frame) p32PreviewRects {
	b, px := f.Bounds, f.Px
	l := p32PreviewRects{}
	left, right := b.Left+px(16), b.Right-px(16)
	l.summaryR = dialogBox(left, b.Top+px(8), right-left, px(20))
	l.noticeR = dialogBox(left, b.Top+px(30), right-left, px(20))
	room := right - left
	gap, modeW, caseW, clearW := px(6), px(58), px(104), px(70)
	if room < px(400) {
		gap, modeW, caseW, clearW = px(4), px(48), px(92), px(54)
	}
	colW := min(px(168), max(0, room-modeW-caseW-clearW-4*gap-px(64)))
	for i := 0; i < p32FilterSlotCount; i++ {
		top := b.Top + px(56) + int32(i)*px(34)
		l.slotColR[i] = dialogBox(left, top, colW, px(28))
		l.slotModeR[i] = dialogBox(l.slotColR[i].Right+gap, top, modeW, px(28))
		l.slotCaseR[i] = dialogBox(l.slotModeR[i].Right+gap, top, caseW, px(28))
		l.slotClearR[i] = dialogBox(right-clearW, top, clearW, px(28))
		editLeft := l.slotCaseR[i].Right + gap
		editRight := l.slotClearR[i].Left - gap
		l.slotEditR[i] = gfx.Rect{Left: editLeft, Top: top, Right: editRight, Bottom: top + px(28)}
	}
	barTop := b.Top + px(128)
	l.applyR = dialogBox(left, barTop, px(88), px(30))
	l.clearAllR = dialogBox(l.applyR.Right+px(8), barTop, px(88), px(30))
	l.resetLayoutR = dialogBox(l.clearAllR.Right+px(8), barTop, px(88), px(30))
	// 工作区受 DPI 或小屏幕限制时将后三个按钮换行。
	reorderX := l.resetLayoutR.Right + px(8)
	if reorderX+px(116)+px(96)+px(72)+2*px(8) > right {
		barTop += px(36)
		reorderX = left
	}
	l.reorderR = dialogBox(reorderX, barTop, px(116), px(30))
	l.closeR = dialogBox(right-px(72), barTop, px(72), px(30))
	l.copyR = dialogBox(max(l.reorderR.Right+px(8), l.closeR.Left-px(8)-px(96)), barTop, px(96), px(30))

	tableTop := barTop + px(38)
	l.footerInfoR = dialogBox(left, b.Bottom-px(32), max(0, room-px(210)-px(10)), px(22))
	l.footerRangeR = dialogBox(right-px(210), b.Bottom-px(32), px(210), px(22))
	tableBottom := l.footerInfoR.Top - px(14)
	l.tableBox = gfx.Rect{Left: left, Top: tableTop, Right: right - px(14), Bottom: tableBottom}
	l.vbarTrack = gfx.Rect{Left: right - px(12), Top: tableTop + px(32), Right: right, Bottom: tableBottom}
	l.hbarTrack = gfx.Rect{Left: left, Top: tableBottom + px(3), Right: l.tableBox.Right, Bottom: tableBottom + px(11)}
	return l
}

func p32HThumbRect(track gfx.Rect, maxScroll int32, dpi int32) gfx.Rect {
	w := track.Right - track.Left
	if maxScroll <= 0 || w <= 0 {
		return gfx.Rect{}
	}
	if dpi <= 0 {
		dpi = 96
	}
	viewLogical := max(int64(1), int64(w)*96/int64(dpi))
	totalLogical := viewLogical + int64(maxScroll)
	thumbW := int32(int64(w) * viewLogical / totalLogical)
	minThumb := min(w, max(int32(8), int32(24)*dpi/96))
	thumbW = max(minThumb, min(w, thumbW))
	return gfx.Rect{Left: track.Left, Top: track.Top, Right: track.Left + thumbW, Bottom: track.Bottom}
}

func (st *p32PreviewView) hbarThumb(fDPI int32) gfx.Rect {
	base := p32HThumbRect(st.rects.hbarTrack, st.table.MaxScrollX, fDPI)
	if base.Right <= base.Left {
		return base
	}
	travel := max(1, st.rects.hbarTrack.Right-st.rects.hbarTrack.Left-(base.Right-base.Left))
	shift := int32(int64(travel) * int64(st.table.ScrollX) / int64(max(1, st.table.MaxScrollX)))
	shift = max(0, min(shift, travel))
	return gfx.Rect{Left: base.Left + shift, Top: base.Top, Right: base.Right + shift, Bottom: base.Bottom}
}

func (st *p32PreviewView) summaryText() string {
	loaded := 0
	if st.provider != nil {
		loaded = st.provider.rowCount
	}
	summary := fmt.Sprintf("预览行数 %d · 已加载 %d 行", st.view.Len(), loaded)
	if st.mainFilterLower != "" {
		summary += fmt.Sprintf(" · 继承原网格筛选（初始匹配 %d）", st.initialMatched)
	}
	if st.snapshot != nil && (st.snapshot.truncated || (st.snapshot.raw != nil && st.snapshot.raw.Truncated)) {
		summary += " · 原结果已截断，仅含已加载部分"
	}
	return summary
}

func (st *p32PreviewView) noticeLine() (string, bool) {
	if st.stale {
		return "预览绑定目标已变化：命令已禁用，请关闭后重新打开（Esc 或「关闭」返回原网格）", true
	}
	text, isErr := st.notice, st.noticeErr
	if st.stagedEdits > 0 {
		text = fmt.Sprintf("只读预览仅含已加载快照，不含 %d 项待提交/暂存编辑", st.stagedEdits) + " · " + text
	}
	return text, isErr
}

func (st *p32PreviewView) Draw(f *host.Frame) {
	if st == nil || st.released || f == nil {
		return
	}
	st.observeTarget()
	b, c := f.Bounds, f.Theme
	f.Fill(b, c.PageCanvas)
	l := st.computeLayout(f)
	st.rects = l
	st.lastDPI = f.DPI
	st.stagedEdits = p32SessionStagedEdits(st.session)

	f.Text(l.summaryR, gfx.FontSub, c.Text, st.summaryText(), gfx.AlignLeft)
	noticeText, isErr := st.noticeLine()
	noticeInk := c.Muted
	if isErr {
		noticeInk = c.Danger
	}
	f.Text(l.noticeR, gfx.FontSub, noticeInk, noticeText, gfx.AlignLeft)

	if st.stale {
		// 行索引属于打开时的快照，禁止把它应用到变更后的数据。
		widget.Button(f, f.ID(uint64(p32CmdClosePreview)), p32CmdClosePreview, l.closeR, "关闭", widget.Primary)
		return
	}
	btnStyle := widget.Style(0)
	for i := 0; i < p32FilterSlotCount; i++ {
		s := &st.slots[i]
		colLabel := st.colLabels[s.colKey]
		if colLabel == "" {
			colLabel = "?"
		}
		widget.Button(f, f.ID(uint64(p32SlotCmd(i, 0))), p32SlotCmd(i, 0), l.slotColR[i], "列: "+colLabel, btnStyle)
		modeLabel := "包含"
		if s.mode == widget.FilterExact {
			modeLabel = "精确"
		}
		widget.Button(f, f.ID(uint64(p32SlotCmd(i, 1))), p32SlotCmd(i, 1), l.slotModeR[i], modeLabel, btnStyle)
		widget.CheckBox(f, f.ID(uint64(p32SlotCmd(i, 2))), p32SlotCmd(i, 2), l.slotCaseR[i], "区分大小写", s.caseSens, false)
		s.edit.Submit = p32CmdApplyFilter
		st.fieldIDs[i] = f.ID(p32SlotEditWidgetID + uint64(i))
		if _, err := widget.TextField(f, st.fieldIDs[i], &s.edit, l.slotEditR[i]); err != nil {
			f.Text(l.slotEditR[i], gfx.FontSub, c.Danger, "输入框不可用", gfx.AlignLeft)
		}
		widget.Button(f, f.ID(uint64(p32SlotCmd(i, 3))), p32SlotCmd(i, 3), l.slotClearR[i], "清除本项", btnStyle)
	}

	widget.Button(f, f.ID(uint64(p32CmdApplyFilter)), p32CmdApplyFilter, l.applyR, "应用筛选", btnStyle|widget.Primary)
	widget.Button(f, f.ID(uint64(p32CmdClearAllFilters)), p32CmdClearAllFilters, l.clearAllR, "全部清除", btnStyle)
	widget.Button(f, f.ID(uint64(p32CmdResetLayout)), p32CmdResetLayout, l.resetLayoutR, "重置布局", btnStyle)
	reorderStyle := btnStyle
	reorderLabel := "列重排:关"
	if st.reorderMode {
		reorderStyle |= widget.Selected
		reorderLabel = "列重排:开"
	}
	widget.Button(f, f.ID(uint64(p32CmdToggleReorder)), p32CmdToggleReorder, l.reorderR, reorderLabel, reorderStyle)
	widget.Button(f, f.ID(uint64(p32CmdCopySelection)), p32CmdCopySelection, l.copyR, "复制选区", btnStyle)
	widget.Button(f, f.ID(uint64(p32CmdClosePreview)), p32CmdClosePreview, l.closeR, "关闭", widget.Primary)

	st.table.Horizontal = true
	st.table.Editor = nil
	st.table.CellSelection = &st.cells
	st.table.Draw(f, f.ID(p32TableWidgetID), p32CmdTable, l.tableBox, st.cols, st.view.Len(), &st.view)
	st.vbar.Draw(f, f.ID(p32VBarWidgetID), p32CmdVBar, l.vbarTrack, st.view.Len(), st.table.Visible, st.table.Offset)

	// 横向滚动条：在 Table.Draw 之后绘制以使用最新 MaxScrollX，命中优先于数据拖选。
	hTrack := l.hbarTrack
	if hTrack.Right > hTrack.Left && hTrack.Bottom > hTrack.Top {
		f.Fill(hTrack, c.Bar)
		if st.table.MaxScrollX > 0 {
			thumb := st.hbarThumb(f.DPI)
			l.hThumbR = thumb
			st.rects.hThumbR = thumb
			f.Fill(thumb, c.BorderStrong)
			f.Hit(f.ID(p32HBarWidgetID), p32CmdHBar, hTrack)
		}
	}

	selR, selC := 0, 0
	if st.cells.Active() {
		selR, selC = st.cells.Size(st.cols)
	}
	info := fmt.Sprintf("选区 %d 行 × %d 列 · 生效条件 %d 个 AND（只读）", selR, selC, st.filters.Len())
	f.Text(l.footerInfoR, gfx.FontSub, c.Muted, info, gfx.AlignLeft)
	total := st.view.Len()
	first, end := 0, 0
	if total > 0 {
		first, end = widget.ListRange(total, st.table.Offset, max(0, l.tableBox.Bottom-(l.tableBox.Top+f.Px(32))), f.Px(28))
		if first < total {
			first++
		}
	}
	rangeText := fmt.Sprintf("%d – %d / %d 行", first, end, total)
	f.Text(l.footerRangeR, gfx.FontSub, c.Muted, rangeText, gfx.AlignRight)
}

func (st *p32PreviewView) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	if st == nil || st.released {
		return
	}
	if cmd == p32CmdClosePreview {
		if w != nil {
			w.Close()
		} else if st.d != nil {
			st.d.closeModal()
		}
		return
	}
	if !st.ensureUsable() {
		if w != nil {
			w.Invalidate()
		}
		return
	}
	if cmd == p32CmdTable { // 表头点击排序（未进入重排拖动的同目标释放）
		if hKey := st.table.Header(id); hKey != 0 {
			st.sortByColumnKey(hKey)
		}
		if w != nil {
			w.Invalidate()
		}
		return
	}
	switch cmd {
	case p32CmdApplyFilter:
		_ = st.applyFilters()
	case p32CmdClearAllFilters:
		st.clearAllFilters()
	case p32CmdResetLayout:
		st.resetLayout()
	case p32CmdToggleReorder:
		st.reorderMode = !st.reorderMode
		if st.reorderMode {
			st.notice = "列重排模式已开启：拖动表头调整列顺序（点击表头排序请关闭该模式）"
		} else {
			st.notice = "列重排模式已关闭：点击表头排序，拖动分隔线调宽"
		}
		st.noticeErr = false
	case p32CmdCopySelection:
		st.copySelection(w)
	default:
		for s := 0; s < p32FilterSlotCount; s++ {
			slot := &st.slots[s]
			switch cmd {
			case p32SlotCmd(s, 0): // 循环切换列（Shift 点击反向循环）；仅改草稿
				delta := 1
				if w != nil && w.Activation().Shift {
					delta = -1
				}
				if next, ok := st.nextNonHiddenColumnKey(slot.colKey, delta); ok {
					slot.colKey = next
					st.notice = "筛选列草稿已切换，点击「应用筛选」后生效"
					st.noticeErr = false
				}
			case p32SlotCmd(s, 1): // 包含 ↔ 精确草稿
				if slot.mode == widget.FilterContains {
					slot.mode = widget.FilterExact
					st.notice = "已切换为「精确」草稿（精确+空文本匹配空串，空包含条件自动忽略）；点击「应用筛选」生效"
				} else {
					slot.mode = widget.FilterContains
					st.notice = "已切换为「包含」草稿；点击「应用筛选」生效"
				}
				st.noticeErr = false
			case p32SlotCmd(s, 2): // 区分大小写草稿
				slot.caseSens = !slot.caseSens
				st.notice = "大小写选项草稿已更新，点击「应用筛选」生效"
				st.noticeErr = false
			case p32SlotCmd(s, 3):
				st.clearFilterSlot(s)
			}
		}
	}
}

// nextNonHiddenColumnKey 在非隐藏列中循环定位下一个列键（纯列数小循环，只由按钮点击触发）。
func (st *p32PreviewView) nextNonHiddenColumnKey(cur uint64, delta int) (uint64, bool) {
	keys := make([]uint64, 0, len(st.cols))
	idx := -1
	for _, col := range st.cols {
		if col.Hidden {
			continue
		}
		keys = append(keys, col.Key)
		if col.Key == cur {
			idx = len(keys) - 1
		}
	}
	if len(keys) == 0 {
		return 0, false
	}
	if idx < 0 {
		return keys[0], true
	}
	n := len(keys)
	next := ((idx+delta)%n + n) % n
	return keys[next], true
}

func (st *p32PreviewView) DragPress(w *host.Window, id host.WidgetID, cmd host.CommandID, p gfx.Point, start bool) bool {
	if !st.ensureUsable() {
		return false
	}
	switch cmd {
	case p32CmdVBar: // 滚动条优先于数据拖选
		off := st.vbar.Drag(int32(p.Y), start)
		maxOff := max(0, st.view.Len()-max(1, st.table.Visible))
		st.table.Offset = max(0, min(maxOff, off))
		return true
	case p32CmdHBar:
		track := st.rects.hbarTrack
		trackW := track.Right - track.Left
		thumb := st.hbarThumb(st.lastDPI)
		thumbW := thumb.Right - thumb.Left
		travel := trackW - thumbW
		if trackW <= 0 || st.table.MaxScrollX <= 0 || travel <= 0 {
			return true
		}
		if start {
			st.dragStartX, st.dragScrollX = p.X, st.table.ScrollX
			if p.X < thumb.Left || p.X >= thumb.Right {
				// 点击轨道时居中。直接抓住滑块时保留指针在块内的相对位置。
				st.dragStartX, st.dragScrollX = track.Left+thumbW/2, 0
			}
		}
		dx := int64(p.X) - int64(st.dragStartX)
		off := int64(st.dragScrollX) + dx*int64(st.table.MaxScrollX)/int64(travel)
		st.table.ScrollX = int32(max(int64(0), min(int64(st.table.MaxScrollX), off)))
		return true
	case p32CmdTable:
		if st.table.Resize(st.cols, id, int32(p.X), start) { // 表头调宽手柄优先于数据拖选
			return true
		}
		if st.reorderMode && st.table.Reorder(st.cols, id, int32(p.X), start) { // 显式列重排模式
			return true
		}
		return st.table.DragCellsWithPress(&st.view, st.view.Len(), p, start, w.PressInfo())
	}
	return false
}

func (st *p32PreviewView) Key(w *host.Window, ev host.KeyEvent) bool {
	if st == nil || st.released || ev.Alt {
		return false
	}
	if ev.Ctrl && (ev.Key == 'C' || ev.Key == 'c') {
		if ev.Repeat {
			return true
		}
		st.copySelection(w)
		return true
	}
	if !st.ensureUsable() {
		return false
	}
	// Esc 返回 false 交给宿主模态默认关闭路径（IME 组合 Esc 已被宿主优先拦截）。
	return st.table.Key(&st.view, st.view.Len(), st.cols, ev)
}

// 原生 EDIT 处理自己的 Ctrl+C。按钮及滚动条获焦时仍复制表格选区。
func (st *p32PreviewView) Copy(w *host.Window, _ host.WidgetID, _ host.CommandID) {
	st.copySelection(w)
}

func (st *p32PreviewView) Wheel(p gfx.Point, delta int) {
	if !st.ensureUsable() {
		return
	}
	st.wheelRem += delta
	ticks := st.wheelRem / 120
	st.wheelRem %= 120
	if ticks == 0 {
		return
	}
	inRect := func(r gfx.Rect) bool { return p.X >= r.Left && p.X < r.Right && p.Y >= r.Top && p.Y < r.Bottom }
	if inRect(st.rects.hbarTrack) {
		off := int(st.table.ScrollX) - 60*ticks
		st.table.ScrollX = int32(max(0, min(int(st.table.MaxScrollX), off)))
		return
	}
	if inRect(st.rects.tableBox) || st.rects.tableBox == (gfx.Rect{}) {
		maxOff := max(0, st.view.Len()-max(1, st.table.Visible))
		st.table.Offset = max(0, min(maxOff, st.table.Offset-3*ticks))
	}
}
