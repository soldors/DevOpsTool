package main

import (
	"regexp"
	"strconv"

	"github.com/twgh/xcgui/wapi"
)

type findState struct {
	open         bool
	query        string
	matches      [][]int // 原文中的字节区间
	current      int
	document     string
	selection    [2]int
	hasSelection bool
	originalSel  [2]int
	originalText string
	originalScroll int // D3: 打开查找前的首可见行，关闭时恢复视口
}

// findMatches returns non-overlapping literal matches in original UTF-8 offsets.
func findMatches(text, query string) [][]int {
	if query == "" {
		return nil
	}
	pattern, err := regexp.Compile("(?i)" + regexp.QuoteMeta(query))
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
	d.connPicker = connPickerState{}
	if !d.find.open {
		d.find.open = true
		d.find.originalText = d.sqlFindText()
		if pane := d.panes[d.sessionID()]; pane != nil {
			// D3: 保存完整选区端点（anchor,caret，保留反向/空选）与首可见行。
			anchor, caret := pane.SelectionEndpoints()
			d.find.originalSel = [2]int{anchor, caret}
			d.find.originalScroll = pane.FirstVisibleLine()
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
	// 仅当当前选区/文档仍是本查找产生的、未被用户改动时，恢复原选区方向、光标与视口（D3）。
	if d.clearFindSelection() {
		if pane := d.panes[d.sessionID()]; pane != nil {
			anchor, caret := d.find.originalSel[0], d.find.originalSel[1]
			if pane.GetText() == d.find.originalText &&
				utf8RangeValid(d.find.originalText, anchor, anchor) &&
				utf8RangeValid(d.find.originalText, caret, caret) {
				if anchor == caret {
					pane.SetCaret(anchor) // 无初始选区：光标回到原位（不停在查找命中）
				} else {
					pane.SetSelection(anchor, caret) // 保留反向/正向方向（anchor→caret）
				}
				if d.find.originalScroll > 0 {
					pane.SetFirstVisibleLine(d.find.originalScroll) // 恢复视口
				}
			}
		}
	}
	d.find = findState{query: d.find.query, current: -1}
}

// sqlFindAppend 追加查找文本。
func (d *nativeWindow) sqlFindAppend(text string) {
	d.find.query += text
	d.sqlFindRefresh()
	d.invalidate()
}

// sqlFindBackspace 删除查找文本末尾字符。
func (d *nativeWindow) sqlFindBackspace() {
	d.find.query = trimLastRune(d.find.query)
	d.sqlFindRefresh()
	d.invalidate()
}

// sqlFindRefresh 重新计算匹配并把当前项定位到第一个（或保留最近位置）。
func (d *nativeWindow) sqlFindRefresh() {
	d.clearFindSelection()
	d.find.document = d.sqlFindText()
	d.find.matches = findMatches(d.find.document, d.find.query)
	if len(d.find.matches) == 0 {
		d.find.current = -1
		return
	}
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
		pane.SetSelection(match[0], match[1])
		d.find.selection = [2]int{match[0], match[1]}
		d.find.hasSelection = true
	}
}

// A search highlight must never be mistaken for explicitly selected SQL.
func (d *nativeWindow) clearFindSelection() bool {
	if !d.find.hasSelection {
		return false
	}
	d.find.hasSelection = false
	if pane := d.panes[d.sessionID()]; pane != nil {
		start, end := pane.Selection()
		if d.find.selection == [2]int{start, end} {
			pane.SetSelection(end, end)
			return true
		}
	}
	return false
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
