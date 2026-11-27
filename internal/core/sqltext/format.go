// Package sqltext · 方言感知的保守 SQL 格式化。
//
// 目标：只重排“词法与空白”，不改写任何字面量内容。字符串、注释、PostgreSQL
// dollar quote、双引号标识符与 SQL Server 方括号标识符按原样输出；括号不配对
// 或字面量未闭合时返回错误，调用方保留原文并提示。
package sqltext

import (
	"errors"
	"strings"
)

// ErrUnsupported 表示输入含本格式化器无法安全处理的结构（未闭合字面量/注释/括号）。
var ErrUnsupported = errors.New("sqltext: 不支持的语法，已保留原文")

type formatTokenKind int

const (
	tokWord formatTokenKind = iota
	tokNumber
	tokString
	tokQuotedIdent
	tokBracketIdent
	tokDollar
	tokLineComment
	tokBlockComment
	tokPunct
)

type formatToken struct {
	kind formatTokenKind
	text string
	// spaceBefore 记录原文本中该 token 前是否有空白（用于判断是否需要分隔）。
	spaceBefore bool
	depth       int // 括号深度（token 开始处）
}

var formatKeywords = map[string]bool{
	"SELECT": true, "FROM": true, "WHERE": true, "GROUP": true, "ORDER": true, "BY": true,
	"HAVING": true, "LIMIT": true, "OFFSET": true, "UNION": true, "EXCEPT": true, "INTERSECT": true,
	"INSERT": true, "INTO": true, "VALUES": true, "UPDATE": true, "SET": true, "DELETE": true,
	"JOIN": true, "LEFT": true, "RIGHT": true, "FULL": true, "INNER": true, "OUTER": true, "CROSS": true,
	"ON": true, "USING": true, "AND": true, "OR": true, "NOT": true, "AS": true, "DISTINCT": true,
	"WITH": true, "CASE": true, "WHEN": true, "THEN": true, "ELSE": true, "END": true, "NULLS": true,
	"RETURNING": true, "TOP": true, "ASC": true, "DESC": true, "EXISTS": true, "IN": true, "IS": true,
}

// clauseStarters 在这些关键字前换行（仅 depth==0，且不是行首）。
var clauseStarters = map[string]bool{
	"SELECT": true, "FROM": true, "WHERE": true, "GROUP": true, "ORDER": true, "HAVING": true,
	"LIMIT": true, "OFFSET": true, "UNION": true, "EXCEPT": true, "INTERSECT": true,
	"INSERT": true, "UPDATE": true, "DELETE": true, "VALUES": true, "RETURNING": true, "WITH": true,
}

// FormatSQL 格式化 SQL 文本；成功时返回新文本，失败时返回错误且调用方必须保留原文。
func FormatSQL(script string) (string, error) {
	tokens, err := lexFormat(script)
	if err != nil {
		return "", err
	}
	if len(tokens) == 0 {
		return "", nil
	}
	var b strings.Builder
	depth := 0
	lineStart := true
	pendingSpace := false
	write := func(s string) {
		if pendingSpace && !lineStart {
			b.WriteByte(' ')
		}
		pendingSpace = false
		if lineStart {
			if depth > 0 {
				b.WriteString(strings.Repeat("  ", depth))
			}
			lineStart = false
		}
		b.WriteString(s)
	}
	newline := func(blank bool) {
		text := strings.TrimRight(b.String(), " ")
		b.Reset()
		b.WriteString(text)
		b.WriteByte('\n')
		if blank {
			b.WriteByte('\n')
		}
		lineStart = true
		pendingSpace = false
	}
	for i, tok := range tokens {
		if tok.spaceBefore {
			pendingSpace = true
		}
		switch tok.kind {
		case tokLineComment, tokBlockComment:
			if !lineStart {
				newline(false)
			}
			write(tok.text)
			newline(false)
			continue
		case tokPunct:
			switch tok.text {
			case ";":
				pendingSpace = false
				for b.Len() > 0 && strings.HasSuffix(b.String(), " ") {
					text := strings.TrimRight(b.String(), " ")
					b.Reset()
					b.WriteString(text)
				}
				write(";")
				last := i == len(tokens)-1
				newline(!last)
				depth = 0
				continue
			case "(":
				write("(")
				depth++
				continue
			case ")":
				pendingSpace = false
				depth = max(0, depth-1)
				text := strings.TrimRight(b.String(), " ")
				b.Reset()
				b.WriteString(text)
				if lineStart {
					write(")")
				} else {
					b.WriteString(")")
				}
				continue
			case ",":
				text := strings.TrimRight(b.String(), " ")
				b.Reset()
				b.WriteString(text)
				b.WriteString(",")
				pendingSpace = true
				continue
			}
			write(tok.text)
			continue
		case tokWord:
			upper := strings.ToUpper(tok.text)
			if clauseStarters[upper] && !lineStart && depth == 0 && !isClauseModifier(tokens, i) {
				newline(false)
			}
			if formatKeywords[upper] {
				write(upper)
				continue
			}
			write(tok.text)
			continue
		default:
			if tok.spaceBefore {
				pendingSpace = true
			}
			write(tok.text)
			continue
		}
	}
	out := strings.TrimRight(b.String(), "\n")
	return out + "\n", nil
}

// isClauseModifier 处理 "GROUP BY" / "ORDER BY" 这类两词结构：BY 不换行。
func isClauseModifier(tokens []formatToken, i int) bool {
	if i == 0 {
		return false
	}
	prev := strings.ToUpper(tokens[i-1].text)
	return prev == "GROUP" || prev == "ORDER"
}

func lexFormat(script string) ([]formatToken, error) {
	var tokens []formatToken
	depth := 0
	i := 0
	spaceBefore := false
	push := func(kind formatTokenKind, text string) {
		tokens = append(tokens, formatToken{kind: kind, text: text, spaceBefore: spaceBefore, depth: depth})
		spaceBefore = false
	}
	for i < len(script) {
		c := script[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			spaceBefore = true
			i++
		case c == '-' && i+1 < len(script) && script[i+1] == '-':
			start := i
			for i < len(script) && script[i] != '\n' {
				i++
			}
			push(tokLineComment, strings.TrimRight(script[start:i], "\r"))
		case c == '/' && i+1 < len(script) && script[i+1] == '*':
			end := strings.Index(script[i+2:], "*/")
			if end < 0 {
				return nil, ErrUnsupported
			}
			end += i + 4
			push(tokBlockComment, script[i:end])
			i = end
		case c == '\'':
			end, ok := skipString(script, i, false)
			if !ok {
				return nil, ErrUnsupported
			}
			push(tokString, script[i:end])
			i = end
		case c == '"':
			end, ok := skipQuotedIdent(script, i)
			if !ok {
				return nil, ErrUnsupported
			}
			push(tokQuotedIdent, script[i:end])
			i = end
		case c == '[':
			end := i + 1
			for {
				if end >= len(script) {
					return nil, ErrUnsupported
				}
				if script[end] == ']' {
					if end+1 < len(script) && script[end+1] == ']' {
						end += 2
						continue
					}
					end++
					break
				}
				end++
			}
			push(tokBracketIdent, script[i:end])
			i = end
		case c == '$':
			tagLen := dollarTagLen(script, i)
			if tagLen == 0 {
				push(tokPunct, "$")
				i++
				continue
			}
			end, ok := skipDollar(script, i, tagLen)
			if !ok {
				return nil, ErrUnsupported
			}
			push(tokDollar, script[i:end])
			i = end
		case isIdentStart(c):
			start := i
			for i < len(script) && isTagContinue(script[i]) {
				i++
			}
			push(tokWord, script[start:i])
		case c >= '0' && c <= '9':
			start := i
			for i < len(script) && (script[i] >= '0' && script[i] <= '9' || script[i] == '.') {
				i++
			}
			push(tokNumber, script[start:i])
		case c == '(':
			push(tokPunct, "(")
			depth++
			i++
		case c == ')':
			depth--
			if depth < 0 {
				return nil, ErrUnsupported
			}
			push(tokPunct, ")")
			i++
		default:
			push(tokPunct, string(c))
			i++
		}
	}
	if depth != 0 {
		return nil, ErrUnsupported
	}
	return tokens, nil
}
