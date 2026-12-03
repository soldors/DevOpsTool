package main

import (
	"strings"

	"opstool/internal/editor"
)

// ToggleSQLComments 对选区覆盖的完整行切换 `--` 注释。
// 返回值是全文、以及覆盖原行范围的新选区（字节偏移）。
func ToggleSQLComments(fullText string, selStart, selEnd int) (string, int, int) {
	if selStart < 0 {
		selStart = 0
	}
	if selEnd < selStart {
		selStart, selEnd = selEnd, selStart
	}
	if selEnd > len(fullText) {
		selEnd = len(fullText)
	}
	spans := commentLineSpans(fullText, selStart, selEnd)
	if len(spans) == 0 {
		return fullText, selStart, selEnd
	}
	allCommented, anyContent := true, false
	minIndent := int(^uint(0) >> 1)
	for _, span := range spans {
		content := fullText[span.start:span.end]
		if strings.TrimSpace(content) == "" {
			continue
		}
		anyContent = true
		indent := commentIndentWidth(content)
		if indent < minIndent {
			minIndent = indent
		}
		rest := content[indent:]
		if !strings.HasPrefix(rest, "--") {
			allCommented = false
		}
	}
	if !anyContent {
		return fullText, selStart, selEnd
	}
	if minIndent == int(^uint(0)>>1) {
		minIndent = 0
	}
	var b strings.Builder
	b.Grow(len(fullText) + len(spans)*3)
	cursor := 0
	newStart, newEnd := selStart, selEnd
	for i, span := range spans {
		b.WriteString(fullText[cursor:span.start])
		if i == 0 {
			newStart = b.Len()
		}
		content := fullText[span.start:span.end]
		if strings.TrimSpace(content) != "" {
			if allCommented {
				indent := commentIndentWidth(content)
				rest := content[indent:]
				remove := 2
				if strings.HasPrefix(rest, "-- ") {
					remove = 3
				}
				content = content[:indent] + rest[remove:]
			} else {
				pos := min(minIndent, len(content))
				content = content[:pos] + "-- " + content[pos:]
			}
		}
		b.WriteString(content)
		newEnd = b.Len()
		cursor = span.end
	}
	b.WriteString(fullText[cursor:])
	return b.String(), newStart, newEnd
}

type commentLineSpan struct {
	start, end int // [start,end) 不含换行符
}

func commentLineSpans(text string, selStart, selEnd int) []commentLineSpan {
	if len(text) == 0 {
		return nil
	}
	if selStart > len(text) {
		selStart = len(text)
	}
	if selEnd > len(text) {
		selEnd = len(text)
	}
	lastPos := selStart
	if selEnd > selStart {
		lastPos = selEnd - 1 // 选区终点在下一行行首时，不包含该空尾行
	}
	if lastPos >= len(text) {
		lastPos = len(text) - 1
	}
	first := lineStartOffset(text, selStart)
	lastStart := lineStartOffset(text, lastPos)
	var spans []commentLineSpan
	for pos := first; pos <= lastStart && pos <= len(text); {
		end := lineContentEnd(text, pos)
		spans = append(spans, commentLineSpan{start: pos, end: end})
		if end >= len(text) {
			break
		}
		pos = end
		if pos < len(text) && text[pos] == '\r' {
			pos++
		}
		if pos < len(text) && text[pos] == '\n' {
			pos++
		}
	}
	return spans
}

func lineStartOffset(text string, pos int) int {
	if pos <= 0 {
		return 0
	}
	if pos > len(text) {
		pos = len(text)
	}
	if pos == len(text) && pos > 0 && text[pos-1] == '\n' {
		return pos // 末尾换行后的空行仍按该行处理
	}
	idx := strings.LastIndexByte(text[:pos], '\n')
	if idx < 0 {
		return 0
	}
	return idx + 1
}

func lineContentEnd(text string, start int) int {
	if start >= len(text) {
		return len(text)
	}
	idx := strings.IndexByte(text[start:], '\n')
	end := len(text)
	if idx >= 0 {
		end = start + idx
	}
	if end > start && text[end-1] == '\r' {
		end--
	}
	return end
}

func commentIndentWidth(line string) int {
	n := 0
	for n < len(line) && (line[n] == ' ' || line[n] == '\t') {
		n++
	}
	return n
}

// CycleSQLTextCase 三态循环：小写/混合 -> 大写 -> 小写 -> 蛇形首字母大写。
func CycleSQLTextCase(text string) string {
	if text == "" {
		return text
	}
	hasLower, hasUpper := false, false
	for _, r := range text {
		if r >= 'a' && r <= 'z' {
			hasLower = true
		}
		if r >= 'A' && r <= 'Z' {
			hasUpper = true
		}
	}
	if !hasLower && !hasUpper {
		return text // 中文/纯符号安全透传
	}
	switch {
	case hasLower && !hasUpper:
		return snakeTitleCase(text)
	case hasUpper && !hasLower:
		return strings.ToLower(text)
	default:
		return strings.ToUpper(text)
	}
}

func snakeTitleCase(text string) string {
	parts := strings.Split(text, "_")
	for i, part := range parts {
		runes := []rune(part)
		for j, r := range runes {
			if r >= 'a' && r <= 'z' {
				runes[j] = r - 'a' + 'A'
				break
			}
			if r >= 'A' && r <= 'Z' {
				break
			}
		}
		parts[i] = string(runes)
	}
	return strings.Join(parts, "_")
}

func isIdentifierByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func sqlIdentifierRange(text string, caret int) (int, int, bool) {
	if caret < 0 {
		caret = 0
	}
	if caret > len(text) {
		caret = len(text)
	}
	start, end := caret, caret
	for start > 0 && isIdentifierByte(text[start-1]) {
		start--
	}
	for end < len(text) && isIdentifierByte(text[end]) {
		end++
	}
	return start, end, end > start
}

// toggleCurrentSQLComments 对当前编辑面板执行注释切换，并同步会话模型。
func (d *nativeWindow) toggleCurrentSQLComments() bool {
	s := d.app.currentSession()
	if s == nil {
		return false
	}
	pane := d.panes[s.id]
	if pane == nil {
		return false
	}
	text := pane.GetText()
	start, end := pane.Selection()
	next, newStart, newEnd := ToggleSQLComments(text, start, end)
	if next == text {
		return false
	}
	top := pane.FirstVisibleLine()
	pane.UndoGroup(func() { pane.ReplaceRange(0, len(text), next) })
	pane.SetSelection(newStart, newEnd)
	pane.SetFirstVisibleLine(top)
	d.syncEditedSession(s, pane)
	// 工具栏按钮点击后把焦点还给编辑器，避免光标/选区上下文丢失。
	pane.Focus()
	return true
}

// cycleCurrentSQLCase 对选区或光标所在标识符做大小写三态循环。
func (d *nativeWindow) cycleCurrentSQLCase() bool {
	s := d.app.currentSession()
	if s == nil {
		return false
	}
	pane := d.panes[s.id]
	if pane == nil {
		return false
	}
	text := pane.GetText()
	start, end := pane.Selection()
	if start == end {
		var ok bool
		start, end, ok = sqlIdentifierRange(text, end)
		if !ok {
			return false
		}
	}
	if start < 0 || end > len(text) || end <= start {
		return false
	}
	next := CycleSQLTextCase(text[start:end])
	if next == text[start:end] {
		pane.SetSelection(start, end)
		return false
	}
	pane.UndoGroup(func() { pane.ReplaceRange(start, end, next) })
	pane.SetSelection(start, start+len(next))
	d.syncEditedSession(s, pane)
	pane.Focus()
	return true
}

func (d *nativeWindow) syncEditedSession(s *session, pane *editor.Pane) {
	if s == nil || pane == nil {
		return
	}
	s.text = pane.GetText()
	_, s.cursor = pane.SelectionEndpoints()
	s.dirty = sessionTextHash(s.text) != s.savedHash
	d.invalidate()
}

// openHistorySearch 切到对象浏览器“历史”页并聚焦搜索框，不改变当前 SQL 标签上下文。
func (d *nativeWindow) openHistorySearch() {
	s := d.app.currentSession()
	if s == nil {
		return
	}
	s.explorer.tab = v4TabHistory
	d.app.sidebarFilter = d.app.filterHistory
	d.app.sidebarScroll = 0
	d.focusAfterPaint = act("explorer-search", "", s.id)
	d.invalidate()
}
