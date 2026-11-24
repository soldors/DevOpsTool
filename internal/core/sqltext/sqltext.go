// Package sqltext 实现 PostgreSQL 方言的语句扫描与定位（G07）。
//
// 边界规则（与开发文档 F5/Ctrl+Enter 语义对应）：
//   - 优先级：非空选区 > 光标所在语句 > 光标后的下一条 > 最后一条。
//   - 分号只在顶层拆分；'字符串'（含 ” 转义与 E” 反斜杠转义）、
//     "标识符"、$tag$ dollar quote、-- 行注释与可嵌套 /* 块注释
//     内部的分号一律不拆分。
//   - Start/End 为脚本内 UTF-8 字节偏移（含头不含尾），与 Scintilla
//     的字节定位一致；多字节字符不会被切开。
//   - 不处理 U& 转义串与 psql 反斜杠命令（首期无此需求）。
package sqltext

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Statement 是脚本中的一条语句。
type Statement struct {
	Start int    // 起始字节偏移（含）
	End   int    // 结束字节偏移（不含，分号与尾随空白除外）
	Text  string // script[Start:End]
}

// SplitAll 扫描全部语句。
func SplitAll(script string) []Statement {
	return scan(script)
}

// Locate 定位应执行的语句。
//
//   - selEnd > selStart 表示有选区：把选区文本当作独立脚本扫描，
//     返回其中第一条语句（可能是不完整的片段）；选区只有空白或注释时
//     退回光标语义（以 selStart 为光标）。
//   - selEnd <= selStart 表示无选区：返回光标 selStart 所在语句；
//     光标在注释或空白中时，返回其后的第一条语句，没有则返回之前的一条。
//   - 端点先夹取到脚本范围，再向下/向上对齐到 UTF-8 边界，避免切开字符。
//   - selEnd <= selStart 仍按光标处理，不交换反向选区。
//   - 脚本无语句时返回 false。
func Locate(script string, selStart, selEnd int) (Statement, bool) {
	if selStart < 0 {
		selStart = 0
	}
	if selStart > len(script) {
		selStart = len(script)
	}
	hasSelection := selEnd > selStart
	selStart = utf8Floor(script, selStart)
	if hasSelection {
		if selEnd > len(script) {
			selEnd = len(script)
		}
		selEnd = utf8Ceil(script, selEnd)
		return locateInSelection(script, selStart, selEnd)
	}
	stmts := scan(script)
	if len(stmts) == 0 {
		return Statement{}, false
	}
	return locateAtCursor(stmts, selStart)
}

func utf8Floor(script string, offset int) int {
	for offset > 0 && offset < len(script) && !utf8.RuneStart(script[offset]) {
		offset--
	}
	return offset
}

func utf8Ceil(script string, offset int) int {
	for offset < len(script) && !utf8.RuneStart(script[offset]) {
		offset++
	}
	return offset
}

func locateInSelection(script string, selStart, selEnd int) (Statement, bool) {
	if selEnd > len(script) {
		selEnd = len(script)
	}
	// 选区是独立的待执行脚本：优先返回其中的第一条语句。
	sub := scan(script[selStart:selEnd])
	if len(sub) > 0 {
		st := sub[0]
		st.Start += selStart
		st.End += selStart
		st.Text = script[st.Start:st.End]
		return st, true
	}
	// 选区只有空白/注释：退回光标语义。
	stmts := scan(script)
	if len(stmts) == 0 {
		return Statement{}, false
	}
	return locateAtCursor(stmts, selStart)
}

func locateAtCursor(stmts []Statement, offset int) (Statement, bool) {
	for _, st := range stmts {
		if offset < st.End {
			return st, true
		}
	}
	last := stmts[len(stmts)-1]
	return last, true
}

func isIdentStartRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r)
}

func isIdentContinueRune(r rune) bool {
	return isIdentStartRune(r) || unicode.IsDigit(r)
}

func scan(script string) []Statement {
	var stmts []Statement
	stmtStart := -1 // 当前语句起点；-1 表示尚未开始

	flush := func(end int) {
		if stmtStart >= 0 {
			start, stop := trimRange(script, stmtStart, end)
			if stop > start {
				stmts = append(stmts, Statement{Start: start, End: stop, Text: script[start:stop]})
			}
			stmtStart = -1
		}
	}

	i := 0
	for i < len(script) {
		c := script[i]
		switch c {
		case '-':
			if i+1 < len(script) && script[i+1] == '-' {
				i = skipLineComment(script, i)
				continue
			}
			if stmtStart < 0 {
				stmtStart = i
			}
			i++
		case '/':
			if i+1 < len(script) && script[i+1] == '*' {
				i = skipBlockComment(script, i)
				continue
			}
			if stmtStart < 0 {
				stmtStart = i
			}
			i++
		case '\'':
			if stmtStart < 0 {
				stmtStart = i
			}
			i = skipString(script, i, escapeEnabled(script, i))
		case '"':
			if stmtStart < 0 {
				stmtStart = i
			}
			i = skipQuotedIdent(script, i)
		case '$':
			if tagLen := dollarTagLen(script, i); tagLen >= 0 {
				if stmtStart < 0 {
					stmtStart = i
				}
				i = skipDollar(script, i, tagLen)
				continue
			}
			if stmtStart < 0 {
				stmtStart = i
			}
			i++
		case ';':
			flush(i)
			i++
		default:
			if stmtStart < 0 && !isSpace(c) {
				stmtStart = i
			}
			i++
		}
	}
	flush(len(script))
	return stmts
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

// trimRange 收缩语句范围：去尾随分号与两端空白。
func trimRange(script string, start, end int) (int, int) {
	if end > start && script[end-1] == ';' {
		end--
	}
	for start < end && isSpace(script[start]) {
		start++
	}
	for end > start && isSpace(script[end-1]) {
		end--
	}
	return start, end
}

// skipLineComment 返回换行符位置之后。
func skipLineComment(script string, i int) int {
	for i < len(script) && script[i] != '\n' {
		i++
	}
	if i < len(script) {
		i++ // 跳过换行
	}
	return i
}

// skipBlockComment 处理可嵌套块注释，返回结束位置之后。
func skipBlockComment(script string, i int) int {
	depth := 0
	for i < len(script) {
		if i+1 < len(script) && script[i] == '/' && script[i+1] == '*' {
			depth++
			i += 2
			continue
		}
		if i+1 < len(script) && script[i] == '*' && script[i+1] == '/' {
			depth--
			i += 2
			if depth == 0 {
				return i
			}
			continue
		}
		i++
	}
	return i
}

// skipString 扫描单引号字符串；escape 为 true 时处理反斜杠转义（E”）。
func skipString(script string, i int, escape bool) int {
	i++ // 跳过开头引号
	for i < len(script) {
		c := script[i]
		if escape && c == '\\' {
			i += 2 // 跳过转义字符
			continue
		}
		if c == '\'' {
			if i+1 < len(script) && script[i+1] == '\'' {
				i += 2 // '' 转义
				continue
			}
			return i + 1
		}
		i++
	}
	return i
}

// escapeEnabled 判断位置 i 的单引号是否属于 E” 转义字符串。
func escapeEnabled(script string, i int) bool {
	if i == 0 {
		return false
	}
	eIndex := i - 1
	if script[eIndex] != 'E' && script[eIndex] != 'e' {
		return false
	}
	if eIndex == 0 {
		return true
	}
	previous, _ := utf8.DecodeLastRuneInString(script[:eIndex])
	return !isIdentContinueRune(previous)
}

// skipQuotedIdent 扫描双引号标识符（"" 转义）。
func skipQuotedIdent(script string, i int) int {
	i++
	for i < len(script) {
		if script[i] == '"' {
			if i+1 < len(script) && script[i+1] == '"' {
				i += 2
				continue
			}
			return i + 1
		}
		i++
	}
	return i
}

// dollarTagLen 检查位置 i 是否为 dollar quote 开始。
// 返回 "$tag$" 的总长度；非 dollar quote 返回 -1。
// tag 须符合 PostgreSQL 标识符规则（Unicode 字母/下划线开头）或为空（$$）；
// 紧邻标识符的 $ 属于该标识符，不作为 dollar quote 起点。
func dollarTagLen(script string, i int) int {
	if i >= len(script) || script[i] != '$' {
		return -1
	}
	if i > 0 {
		previous, _ := utf8.DecodeLastRuneInString(script[:i])
		if isIdentContinueRune(previous) {
			return -1
		}
	}
	j := i + 1
	if j >= len(script) {
		return -1
	}
	first, size := utf8.DecodeRuneInString(script[j:])
	if first == '$' {
		return 2
	}
	if !isIdentStartRune(first) {
		return -1
	}
	j += size
	for j < len(script) {
		r, size := utf8.DecodeRuneInString(script[j:])
		if r == '$' {
			return j - i + 1
		}
		if !isIdentContinueRune(r) {
			return -1
		}
		j += size
	}
	return -1
}

// skipDollar 跳过 "$tag$ ... $tag$"，返回结束位置之后。
func skipDollar(script string, i int, tagLen int) int {
	opening := script[i : i+tagLen]
	next := strings.Index(script[i+tagLen:], opening)
	if next < 0 {
		return len(script) // 未闭合：消费到结尾
	}
	return i + tagLen + next + tagLen
}
