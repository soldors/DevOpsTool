package sqltext

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// ErrUnsupported leaves a document unchanged when a range or its surrounding syntax is unsafe to format.
var ErrUnsupported = errors.New("sqltext: 不支持的语法或选区，已保留原文")

type FormatDialect uint8

const (
	FormatPostgres FormatDialect = iota
	FormatSQLServer
	FormatMySQL
	FormatOracle
)

type formatToken struct {
	start, end int
	depth      int
	word       bool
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

var clauses = map[string]bool{
	"SELECT": true, "FROM": true, "WHERE": true, "GROUP": true, "ORDER": true, "HAVING": true,
	"LIMIT": true, "OFFSET": true, "UNION": true, "EXCEPT": true, "INTERSECT": true,
	"INSERT": true, "UPDATE": true, "DELETE": true, "VALUES": true, "RETURNING": true,
}

func FormatSQL(script string) (string, error) {
	return FormatSQLRange(script, 0, len(script), FormatPostgres)
}

// FormatSQLRange returns only the replacement for [start,end). Offsets refer to UTF-8 bytes.
// Existing line breaks and opaque text are copied verbatim. SQL Server keeps identifier casing
// because a case-sensitive database can use a contextual keyword as an unquoted identifier.
func FormatSQLRange(script string, start, end int, dialect FormatDialect) (string, error) {
	if start < 0 || end < start || end > len(script) || !utf8.ValidString(script) ||
		(start < len(script) && !utf8.RuneStart(script[start])) ||
		(end < len(script) && !utf8.RuneStart(script[end])) {
		return "", ErrUnsupported
	}
	tokens, err := lexFormat(script, dialect)
	if err != nil {
		return "", err
	}
	eol := "\n"
	if i := strings.IndexAny(script, "\r\n"); i >= 0 && script[i] == '\r' {
		eol = "\r"
		if i+1 < len(script) && script[i+1] == '\n' {
			eol = "\r\n"
		}
	}
	var out strings.Builder
	out.Grow(end - start)
	pos := start
	previous := ""
	preserveNextIdent := false
	for _, token := range tokens {
		if token.end <= start || token.start >= end {
			continue
		}
		if token.start < start || token.end > end {
			return "", ErrUnsupported
		}
		raw := script[token.start:token.end]
		gap := script[pos:token.start]
		if token.word && len(raw) == len([]rune(raw)) {
			upper := strings.ToUpper(raw)
			if token.depth == 0 && previous != "" && gap != "" && !strings.ContainsAny(gap, "\r\n") {
				if previous == ";" && dialect == FormatPostgres {
					gap = eol + eol
				} else if clauses[upper] && !strings.ContainsAny(previous, ".:@#") {
					gap = eol
				}
			}
			if formatKeywords[upper] && !preserveNextIdent {
				raw = upper
			}
			switch upper {
			case "FROM", "JOIN", "INTO", "UPDATE", "TABLE", "AS":
				preserveNextIdent = true
			default:
				preserveNextIdent = false
			}
		} else if raw == "." {
			// schema.table / alias.column：点号两侧都保持标识符原大小写。
			preserveNextIdent = true
		} else {
			preserveNextIdent = false
		}
		out.WriteString(gap)
		out.WriteString(raw)
		previous, pos = raw, token.end
	}
	out.WriteString(script[pos:end])
	return out.String(), nil
}

func lexFormat(script string, dialect FormatDialect) ([]formatToken, error) {
	var tokens []formatToken
	var delimiters []byte
	for i := 0; i < len(script); {
		start, depth := i, len(delimiters)
		c := script[i]
		next := byte(0)
		if i+1 < len(script) {
			next = script[i+1]
		}
		word, ok := false, true
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == '\v':
			i++
			continue
		case c == '-' && next == '-':
			i += 2
			for i < len(script) && script[i] != '\r' && script[i] != '\n' {
				i++
			}
		case c == '#' && dialect == FormatMySQL:
			i++
			for i < len(script) && script[i] != '\r' && script[i] != '\n' {
				i++
			}
		case c == '/' && next == '*':
			i, ok = skipBlockComment(script, i)
		case dialect == FormatPostgres && (c == 'e' || c == 'E') && next == '\'':
			i, ok = skipString(script, i+1, true)
		case c == '\'':
			i, ok = skipString(script, i, dialect == FormatMySQL)
			if ok && dialect == FormatPostgres && strings.ContainsRune(script[start:i], '\\') {
				return nil, ErrUnsupported
			}
		case c == '`' && dialect == FormatMySQL:
			i, ok = skipBacktickIdent(script, i)
		case c == '"':
			i, ok = skipQuotedIdent(script, i)
		case c == '[' && dialect == FormatSQLServer:
			i, ok = skipFormatBracket(script, i)
		case c == '$' && dialect == FormatPostgres && dollarTagLen(script, i) > 0:
			i, ok = skipDollar(script, i, dollarTagLen(script, i))
		case c == '(' || c == '[':
			delimiters = append(delimiters, c)
			i++
		case c == ')' || c == ']':
			if depth == 0 || c == ')' && delimiters[depth-1] != '(' || c == ']' && delimiters[depth-1] != '[' {
				return nil, ErrUnsupported
			}
			delimiters = delimiters[:depth-1]
			i++
		case c == '\\' || c == 0:
			return nil, ErrUnsupported
		case isTagContinue(c) || c == '$' || dialect == FormatSQLServer && (c == '@' || c == '#'):
			word = isIdentStart(c)
			i++
			for i < len(script) && (isTagContinue(script[i]) || script[i] == '$' ||
				dialect == FormatSQLServer && (script[i] == '@' || script[i] == '#')) {
				i++
			}
		default:
			i++
		}
		if !ok {
			return nil, ErrUnsupported
		}
		tokens = append(tokens, formatToken{start: start, end: i, depth: depth, word: word})
	}
	if len(delimiters) != 0 {
		return nil, ErrUnsupported
	}
	return tokens, nil
}

func skipFormatBracket(script string, start int) (int, bool) {
	for i := start + 1; i < len(script); i++ {
		if script[i] != ']' {
			continue
		}
		if i+1 < len(script) && script[i+1] == ']' {
			i++
			continue
		}
		return i + 1, true
	}
	return len(script), false
}
