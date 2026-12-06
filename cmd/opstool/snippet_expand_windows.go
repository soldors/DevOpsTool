package main

// snippet_expand_windows.go · 编辑器内「短语 + Tab」展开的纯逻辑与接线。
//
// 纯函数 expandSnippetInText 便于单测：给定全文、光标与方言，返回替换后的全文、
// 新光标位置与命中的片段 ID；字符串字面量 / 注释内不展开。

import (
	"opstool/internal/editor"
	"opstool/internal/sqlstore"
)

// snippetWordBefore 返回光标前紧邻的触发词起点（连续 [A-Za-z0-9_-]）。
func snippetWordBefore(text string, caret int) (word string, start int, ok bool) {
	if caret < 0 || caret > len(text) {
		return "", 0, false
	}
	start = caret
	for start > 0 {
		c := text[start-1]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' {
			start--
			continue
		}
		break
	}
	if start == caret {
		return "", 0, false
	}
	return text[start:caret], start, true
}

// snippetInLiteralOrComment 判断光标是否位于字符串字面量或 SQL 注释内。
func snippetInLiteralOrComment(text string, caret int) bool {
	if caret > len(text) {
		caret = len(text)
	}
	inString, inLine, inBlock := false, false, false
	for i := 0; i < caret; i++ {
		c := text[i]
		next := byte(0)
		if i+1 < len(text) {
			next = text[i+1]
		}
		switch {
		case inLine:
			if c == '\n' {
				inLine = false
			}
		case inBlock:
			if c == '*' && next == '/' {
				inBlock = false
				i++
			}
		case inString:
			if c == '\'' {
				if next == '\'' {
					i++
				} else {
					inString = false
				}
			}
		case c == '-' && next == '-':
			inLine = true
			i++
		case c == '/' && next == '*':
			inBlock = true
			i++
		case c == '\'':
			inString = true
		}
	}
	return inString || inLine || inBlock
}

// expandSnippetInText 在文本中尝试展开触发词。
//
// 返回 newText/newCaret 与命中片段 ID；未命中返回 ok=false（调用方放行默认缩进）。
func expandSnippetInText(text string, caret int, store *sqlstore.FavoritesStore, driver string) (string, int, string, bool) {
	word, start, ok := snippetWordBefore(text, caret)
	if !ok {
		return text, caret, "", false
	}
	if snippetInLiteralOrComment(text, start) {
		return text, caret, "", false
	}
	item, found := matchSnippetByTrigger(store, driver, word)
	if !found {
		return text, caret, "", false
	}
	expanded, rel := expandSnippetSQL(item.SQL)
	newText := text[:start] + expanded + text[caret:]
	return newText, start + rel, item.ID, true
}

// tryExpandSnippet 把纯逻辑接到编辑器：单步撤销组内替换并定位光标。
func (d *nativeWindow) tryExpandSnippet(pane *editor.Pane, s *session) bool {
	if d == nil || pane == nil || d.favoritesStore == nil {
		return false
	}
	start, end := pane.Selection()
	if !snippetSelectionAllowsExpand(start, end) {
		return false
	}
	text := pane.GetText()
	newText, newCaret, usedID, ok := expandSnippetInText(text, start, d.favoritesStore, d.executionDialect(s))
	if !ok {
		return false
	}
	_, wordStart, _ := snippetWordBefore(text, start)
	replacement := newText[wordStart:newCaret]
	pane.UndoGroup(func() {
		pane.ReplaceRange(wordStart, start, replacement)
		pane.SetCaret(newCaret)
	})
	if usedID != "" {
		_ = d.favoritesStore.MarkUsed(usedID)
	}
	return true
}

// snippetSelectionAllowsExpand 只有"无选区"（光标折叠）时才允许 Tab 展开，
// 存在文本选区时必须放行默认缩进，避免误替换用户选中的内容。
func snippetSelectionAllowsExpand(start, end int) bool { return start == end }
