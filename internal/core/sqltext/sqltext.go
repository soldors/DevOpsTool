// Package sqltext 实现 SQL 语句扫描与定位，默认使用 PostgreSQL 方言。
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
	"unicode/utf8"
)

// Statement 是脚本中的一条语句。
type Statement struct {
	Start int    // 起始字节偏移（含）
	End   int    // 结束字节偏移（不含，分号与尾随空白除外）
	Text  string // script[Start:End]
}

// DiagnosticKind 标识客户端可明确提示的词法问题。
type DiagnosticKind string

const (
	UnclosedString       DiagnosticKind = "unclosed_string"
	UnclosedIdentifier   DiagnosticKind = "unclosed_identifier"
	UnclosedDollarQuote  DiagnosticKind = "unclosed_dollar_quote"
	UnclosedBlockComment DiagnosticKind = "unclosed_block_comment"
	EmptyStatement       DiagnosticKind = "empty_statement"
	UnknownDirective     DiagnosticKind = "unknown_directive"
)

// Diagnostic 使用与 Statement 相同的 UTF-8 字节偏移。
type Diagnostic struct {
	Kind    DiagnosticKind `json:"kind"`
	Start   int            `json:"start"`
	End     int            `json:"end"`
	Message string         `json:"message"`
}

// Diagnose 返回未闭合词法构造；它不改变 SplitAll/Locate 的既有切片行为。
func Diagnose(script string) []Diagnostic {
	_, diagnostics := scanScript(script, DialectPostgres, true)
	return diagnostics
}

// SplitAll 扫描全部语句。
func SplitAll(script string) []Statement {
	return SplitAllDialect(script, DialectPostgres)
}

// SplitAllDialect 按指定方言扫描全部语句。
func SplitAllDialect(script string, dialect Dialect) []Statement {
	return scan(script, dialect)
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
	return LocateDialect(script, selStart, selEnd, DialectPostgres)
}

// LocateDialect 按指定方言使用与 Locate 相同的选区和光标规则。
func LocateDialect(script string, selStart, selEnd int, dialect Dialect) (Statement, bool) {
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
		return locateInSelection(script, selStart, selEnd, dialect)
	}
	stmts := scan(script, dialect)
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

func locateInSelection(script string, selStart, selEnd int, dialect Dialect) (Statement, bool) {
	if selEnd > len(script) {
		selEnd = len(script)
	}
	// 选区是独立的待执行脚本：优先返回其中的第一条语句。
	sub := scan(script[selStart:selEnd], dialect)
	if len(sub) > 0 {
		st := sub[0]
		st.Start += selStart
		st.End += selStart
		st.Text = script[st.Start:st.End]
		return st, true
	}
	// 选区只有空白/注释：退回光标语义。
	stmts := scan(script, dialect)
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

func isIdentStart(c byte) bool {
	return c == '_' || c >= 0x80 || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isTagContinue(c byte) bool {
	return isIdentStart(c) || c >= '0' && c <= '9'
}

func scan(script string, dialect Dialect) []Statement {
	stmts, _ := scanScript(script, dialect, false)
	return stmts
}

func scanScript(script string, dialect Dialect, collectDiagnostics bool) ([]Statement, []Diagnostic) {
	var stmts []Statement
	var diagnostics []Diagnostic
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

	report := func(kind DiagnosticKind, start int, message string) {
		if collectDiagnostics {
			diagnostics = append(diagnostics, Diagnostic{Kind: kind, Start: start, End: len(script), Message: message})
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
				start := i
				var closed bool
				i, closed = skipBlockComment(script, i)
				if !closed {
					report(UnclosedBlockComment, start, "块注释未闭合")
				}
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
			start := i
			var closed bool
			i, closed = skipString(script, i, false)
			if !closed {
				report(UnclosedString, start, "字符串未闭合")
			}
		case '"':
			if stmtStart < 0 {
				stmtStart = i
			}
			start := i
			var closed bool
			i, closed = skipQuotedIdent(script, i)
			if !closed {
				report(UnclosedIdentifier, start, "引号标识符未闭合")
			}
		case '[':
			if stmtStart < 0 {
				stmtStart = i
			}
			if dialect == DialectTSQL {
				start := i
				var closed bool
				i, closed = skipBracketIdent(script, i)
				if !closed {
					report(UnclosedIdentifier, start, "方括号标识符未闭合")
				}
				continue
			}
			i++
		case '$':
			if tagLen := dollarTagLen(script, i); dialect == DialectPostgres && tagLen >= 0 {
				if stmtStart < 0 {
					stmtStart = i
				}
				start := i
				var closed bool
				i, closed = skipDollar(script, i, tagLen)
				if !closed {
					report(UnclosedDollarQuote, start, "dollar 引用未闭合")
				}
				continue
			}
			if stmtStart < 0 {
				stmtStart = i
			}
			i++
		case '\\':
			if collectDiagnostics && stmtStart < 0 {
				start := i
				for i < len(script) && script[i] != '\n' {
					i++
				}
				diagnostics = append(diagnostics, Diagnostic{Kind: UnknownDirective, Start: start, End: i, Message: "无法辨识的方言指令"})
				continue
			}
			if stmtStart < 0 {
				stmtStart = i
			}
			i++
		case ';':
			if collectDiagnostics && stmtStart < 0 {
				diagnostics = append(diagnostics, Diagnostic{Kind: EmptyStatement, Start: i, End: i + 1, Message: "空语句"})
			}
			flush(i)
			i++
		default:
			if stmtStart < 0 && !isSpace(c) {
				stmtStart = i
			}
			if !isIdentStart(c) {
				i++
				continue
			}
			if dialect == DialectPostgres && (c == 'e' || c == 'E') && i+1 < len(script) && script[i+1] == '\'' {
				start := i
				var closed bool
				i, closed = skipString(script, i+1, true)
				if !closed {
					report(UnclosedString, start, "转义字符串未闭合")
				}
				continue
			}
			// PostgreSQL consumes the whole identifier, including embedded dollar signs.
			i++
			for i < len(script) && (isTagContinue(script[i]) || script[i] == '$') {
				i++
			}
		}
	}
	flush(len(script))
	return stmts, diagnostics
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
func skipBlockComment(script string, i int) (int, bool) {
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
				return i, true
			}
			continue
		}
		i++
	}
	return i, false
}

// skipString 扫描单引号字符串；escape 为 true 时处理反斜杠转义（E”）。
func skipString(script string, i int, escape bool) (int, bool) {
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
			return i + 1, true
		}
		i++
	}
	return i, false
}

// skipQuotedIdent 扫描双引号标识符（"" 转义）。
func skipQuotedIdent(script string, i int) (int, bool) {
	i++
	for i < len(script) {
		if script[i] == '"' {
			if i+1 < len(script) && script[i+1] == '"' {
				i += 2
				continue
			}
			return i + 1, true
		}
		i++
	}
	return i, false
}

// dollarTagLen 检查位置 i 是否为 dollar quote 开始。
// 返回 "$tag$" 的总长度；非 dollar quote 返回 -1。
// PostgreSQL 允许非 ASCII 字节出现在标签中，$ 只能用作标签分隔符。
func dollarTagLen(script string, i int) int {
	if i >= len(script) || script[i] != '$' {
		return -1
	}
	j := i + 1
	if j >= len(script) {
		return -1
	}
	if script[j] == '$' {
		return 2
	}
	if !isIdentStart(script[j]) {
		return -1
	}
	for j++; j < len(script) && isTagContinue(script[j]); j++ {
	}
	if j < len(script) && script[j] == '$' {
		return j - i + 1
	}
	return -1
}

// skipDollar 跳过 "$tag$ ... $tag$"，返回结束位置之后。
func skipDollar(script string, i int, tagLen int) (int, bool) {
	opening := script[i : i+tagLen]
	next := strings.Index(script[i+tagLen:], opening)
	if next < 0 {
		return len(script), false // 未闭合：消费到结尾
	}
	return i + tagLen + next + tagLen, true
}
