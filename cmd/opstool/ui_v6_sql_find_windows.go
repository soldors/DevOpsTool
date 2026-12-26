package main

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

type findState struct {
	open          bool
	query         string
	caseSensitive bool
	matches       [][]int // 原文中的字节区间
	current       int
	document      string
	selection     [2]int
	selectionTop  int
	hasSelection  bool
	pane          *editor.Pane
	originalSel   [2]int
	originalText  string
	originalTop   int
	prefilled     bool
}

// findMatches returns non-overlapping literal matches in original UTF-8 offsets.
func findMatches(text, query string) [][]int {
	return findMatchesCase(text, query, false)
}

func findMatchesCase(text, query string, caseSensitive bool) [][]int {
	if query == "" {
		return nil
	}
	expr := "(?i)" + regexp.QuoteMeta(query)
	if caseSensitive {
		expr = regexp.QuoteMeta(query)
	}
	pattern, err := regexp.Compile(expr)
	if err != nil {
		return nil
	}
	return pattern.FindAllStringIndex(text, -1)
}

// findStep 在给定匹配集合与当前索引下按 forward 求下一个索引（环绕）。
func findStep(n, cur int, forward bool) int {
	if n == 0 {
		return -1
	}
	if cur < 0 {
		if forward {
			return 0
		}
		return n - 1
	}
	if forward {
		return (cur + 1) % n
	}
	return (cur - 1 + n) % n
}

// sqlFindText 返回当前会话编辑器文档文本（从 Scintilla 读取，回退到会话草稿）。
func (d *nativeWindow) sqlFindText() string {
	if pane, ok := d.panes[d.sessionID()]; ok {
		return pane.GetText()
	}
	if s := d.app.currentSession(); s != nil {
		return s.text
	}
	return ""
}

// sqlFindOpen 打开查找并立即对当前查询执行一次匹配。
func (d *nativeWindow) sqlFindOpen() {
	d.dismissSQLCompletion()
	d.connPicker = connPickerState{}
	if !d.find.open {
		d.find.open = true
		d.find.originalText = d.sqlFindText()
		if pane := d.panes[d.sessionID()]; pane != nil {
			anchor, caret := pane.SelectionEndpoints()
			d.find.pane = pane
			d.find.originalSel = [2]int{anchor, caret}
			d.find.originalTop = pane.FirstVisibleLine()
			if anchor != caret {
				text := pane.GetText()
				start, end := min(anchor, caret), max(anchor, caret)
				if end <= len(text) && !strings.ContainsAny(text[start:end], "\r\n") {
					d.find.query = text[start:end]
					d.find.prefilled = true
				}
			}
		}
		d.sqlFindRefresh()
	}
	d.focusAfterPaint = act("sql-find-input", "", 0)
	d.keyboardFocus = true
	d.relayout()
	if d.hwnd != 0 {
		wapi.SetFocus(d.hwnd)
	}
	d.invalidate()
}

// sqlFindClose 关闭查找（不清除查询，便于再次打开）。
func (d *nativeWindow) sqlFindClose() {
	d.cancelInputComposition()
	d.finishSQLFind()
	d.focusAfterPaint = action{}
	d.relayout()
	d.restoreEditorFocusIfSQL()
	d.invalidate()
}

func (d *nativeWindow) finishSQLFind() {
	if !d.find.open {
		return
	}
	if pane := d.panes[d.sessionID()]; pane != nil {
		pane.ClearFindRanges()
	}
	d.restoreFindView()
	d.find = findState{query: d.find.query, current: -1, caseSensitive: d.find.caseSensitive}
}

func (d *nativeWindow) restoreFindView() {
	pane := d.findHighlightPane()
	d.find.hasSelection = false
	if pane == nil {
		return
	}
	top := pane.FirstVisibleLine()
	anchor, caret := d.find.originalSel[0], d.find.originalSel[1]
	if d.find.document == d.find.originalText &&
		utf8RangeValid(d.find.originalText, min(anchor, caret), max(anchor, caret)) {
		if top == d.find.selectionTop {
			top = d.find.originalTop
		}
		pane.SetSelection(anchor, caret)
	} else {
		end := d.find.selection[1]
		pane.SetSelection(end, end)
	}
	// SetSelection scrolls the caret into view. The saved first visible line may be zero.
	pane.SetFirstVisibleLine(top)
}

// sqlFindAppend 追加查找文本。
func (d *nativeWindow) sqlFindAppend(text string) {
	if d.find.prefilled {
		d.find.query = ""
		d.find.prefilled = false
	}
	d.find.query += text
	d.sqlFindRefresh()
	d.invalidate()
}

// sqlFindBackspace 删除查找文本末尾字符。
func (d *nativeWindow) sqlFindBackspace() {
	if d.find.prefilled {
		d.find.query = ""
		d.find.prefilled = false
		d.sqlFindRefresh()
		d.invalidate()
		return
	}
	d.find.query = trimLastRune(d.find.query)
	d.sqlFindRefresh()
	d.invalidate()
}

// sqlFindRefresh 重新计算匹配并把当前项定位到第一个（或保留最近位置）。
func (d *nativeWindow) sqlFindRefresh() {
	text := d.sqlFindText()
	d.find.matches = findMatchesCase(text, d.find.query, d.find.caseSensitive)
	if pane := d.panes[d.sessionID()]; pane != nil {
		if d.find.query == "" {
			pane.ClearFindRanges()
		} else {
			pane.SetFindRanges(d.find.matches)
		}
	}
	if len(d.find.matches) == 0 {
		d.restoreFindView()
		d.find.document = text
		d.find.current = -1
		return
	}
	d.find.document = text
	if d.find.current < 0 || d.find.current >= len(d.find.matches) {
		d.find.current = 0
	}
	d.sqlFindApply()
}

// sqlFindNext / sqlFindPrev：环绕到下一个/上一个匹配并高亮。
func (d *nativeWindow) sqlFindNext() bool {
	return d.sqlFindMove(true)
}

func (d *nativeWindow) sqlFindPrev() bool {
	return d.sqlFindMove(false)
}

func (d *nativeWindow) sqlFindMove(forward bool) bool {
	if d.sqlFindText() != d.find.document {
		d.sqlFindRefresh()
	}
	if len(d.find.matches) == 0 {
		return false
	}
	d.find.current = findStep(len(d.find.matches), d.find.current, forward)
	d.sqlFindApply()
	d.invalidate()
	return true
}

// sqlFindApply 把当前匹配区间设为 Scintilla 选区（无匹配则不动）。
func (d *nativeWindow) sqlFindApply() {
	idx := d.find.current
	if idx < 0 || idx >= len(d.find.matches) {
		return
	}
	match := d.find.matches[idx]
	if pane, ok := d.panes[d.sessionID()]; ok {
		pane.SetFindSelectionVisible(true)
		pane.SetSelection(match[0], match[1])
		d.find.selection = [2]int{match[0], match[1]}
		d.find.selectionTop = pane.FirstVisibleLine()
		d.find.hasSelection = true
	}
}

func (d *nativeWindow) findHighlightPane() *editor.Pane {
	if !d.find.hasSelection {
		return nil
	}
	pane := d.panes[d.sessionID()]
	if pane == nil || pane != d.find.pane {
		return nil
	}
	anchor, caret := pane.SelectionEndpoints()
	if d.find.selection != [2]int{anchor, caret} || pane.GetText() != d.find.document {
		return nil
	}
	return pane
}

// restoreEditorFocusIfSQL 在 SQL 模块把焦点还给当前编辑器（关闭查找后回焦）。
func (d *nativeWindow) restoreEditorFocusIfSQL() {
	if d.app.module == moduleSQL {
		if pane, ok := d.panes[d.sessionID()]; ok {
			pane.Focus()
		}
	}
}

// sqlFindStatus 返回「当前/总数」文案。
func (d *nativeWindow) sqlFindStatus() string {
	if d.find.query == "" {
		return ""
	}
	if len(d.find.matches) == 0 {
		return "无匹配"
	}
	return strconv.Itoa(d.find.current+1) + "/" + strconv.Itoa(len(d.find.matches))
}

// sqlFindCount 返回查找条徽章文案（空查询 0/0，无匹配 0/0）。
func (d *nativeWindow) sqlFindCount() string {
	total := len(d.find.matches)
	if total == 0 {
		return "0/0"
	}
	current := d.find.current + 1
	if current < 1 {
		current = 1
	}
	return strconv.Itoa(current) + "/" + strconv.Itoa(total)
}

// sqlFindRefreshPassive 在编辑器正文变动时被动刷新查找高亮与计数。
// 只更新 matches、指示器范围与当前序号钳位，绝不调用 SetSelection / restoreFindView 抢光标。
func (d *nativeWindow) sqlFindRefreshPassive() {
	if d == nil || !d.find.open {
		return
	}
	text := d.sqlFindText()
	if text == d.find.document {
		return
	}
	d.find.matches = findMatchesCase(text, d.find.query, d.find.caseSensitive)
	d.find.document = text
	if pane := d.panes[d.sessionID()]; pane != nil {
		if d.find.query == "" {
			pane.ClearFindRanges()
		} else {
			pane.SetFindRanges(d.find.matches)
		}
	}
	if len(d.find.matches) == 0 {
		d.find.current = -1
	} else if d.find.current < 0 || d.find.current >= len(d.find.matches) {
		d.find.current = 0
	}
	d.invalidate()
	if d.findBarHwnd != 0 {
		invalidate(d.findBarHwnd)
	}
}

func (d *nativeWindow) sqlFindToggleCase() {
	d.find.caseSensitive = !d.find.caseSensitive
	d.sqlFindRefresh()
	d.invalidate()
}
