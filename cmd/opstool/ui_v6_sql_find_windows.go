package main

// ui_v6_sql_find_windows.go · V605 编辑器轻量查找（本线原型）。
//
// 纯查找逻辑 findMatches 可独立单测（中文/空串/换行/长语句/大小写/环绕）。UI 状态
// findState 保存查询与当前匹配序号；sqlFindNext/Prev 在当前会话文档中定位并把 Scintilla
// 选区设为匹配区间（Pane.SetSelection）。打开/关闭/退格等输入路由由 Codex 接线（见
// V605/INTEGRATION.md），本线提供处理器并直接测试。

import (
	"strconv"
	"strings"
)

type findState struct {
	open    bool
	query   string
	matches []int // 匹配起始偏移（字节）
	current int   // 当前匹配索引；-1 表示无
}

// findMatches 返回 text 中 query 的所有匹配起始字节偏移（大小写不敏感，非重叠）。
// query 为空返回 nil。支持中文/换行等 UTF-8 内容（按字节匹配，子串语义）。
func findMatches(text, query string) []int {
	if query == "" {
		return nil
	}
	lt, lq := strings.ToLower(text), strings.ToLower(query)
	var out []int
	from := 0
	for {
		i := strings.Index(lt[from:], lq)
		if i < 0 {
			break
		}
		out = append(out, from+i)
		from += i + len(lq)
		if from > len(lt) {
			break
		}
	}
	return out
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
	d.find.open = true
	d.sqlFindRefresh()
	d.invalidate()
}

// sqlFindClose 关闭查找（不清除查询，便于再次打开）。
func (d *nativeWindow) sqlFindClose() {
	d.find.open = false
	d.find.current = -1
	d.restoreEditorFocusIfSQL()
	d.invalidate()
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
	d.find.matches = findMatches(d.sqlFindText(), d.find.query)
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
	if len(d.find.matches) == 0 {
		return false
	}
	d.find.current = findStep(len(d.find.matches), d.find.current, true)
	d.sqlFindApply()
	d.invalidate()
	return true
}

func (d *nativeWindow) sqlFindPrev() bool {
	if len(d.find.matches) == 0 {
		return false
	}
	d.find.current = findStep(len(d.find.matches), d.find.current, false)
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
	start := d.find.matches[idx]
	end := start + len(d.find.query)
	if pane, ok := d.panes[d.sessionID()]; ok {
		pane.SetSelection(start, end)
	}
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
