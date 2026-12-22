package tracer

import (
	"regexp"
	"strings"
)

// oracleNumericLiteral accepts the values produced by the local OCI hook
// (and ordinary Oracle numeric literals) but rejects placeholders such as
// "<无法读取>" so they are never pasted unquoted into executable SQL.
var oracleNumericLiteral = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$`)

// FormatSQLWithParams expands Oracle bind placeholders outside string
// literals and comments into executable Oracle literals. Parameter names are
// matched case-insensitively, with or without a leading ':'. Unknown or
// non-representable values stay as placeholders with a SQL comment.
func FormatSQLWithParams(sql string, params []Param) string {
	if len(params) == 0 || sql == "" {
		return sql
	}
	lookup := make(map[string]Param, len(params))
	for _, p := range params {
		name := strings.TrimSpace(p.Name)
		name = strings.TrimLeft(name, ":")
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if _, exists := lookup[key]; !exists {
			lookup[key] = p
		}
	}
	if len(lookup) == 0 {
		return sql
	}

	var out strings.Builder
	out.Grow(len(sql) + 32)
	for i := 0; i < len(sql); {
		c := sql[i]
		switch {
		case c == '\'':
			j := skipSQLSingleQuote(sql, i)
			out.WriteString(sql[i:j])
			i = j
		case c == '"':
			j := skipSQLDoubleQuote(sql, i)
			out.WriteString(sql[i:j])
			i = j
		case c == '-' && i+1 < len(sql) && sql[i+1] == '-':
			j := i + 2
			for j < len(sql) && sql[j] != '\n' {
				j++
			}
			out.WriteString(sql[i:j])
			i = j
		case c == '/' && i+1 < len(sql) && sql[i+1] == '*':
			j := i + 2
			for j+1 < len(sql) && !(sql[j] == '*' && sql[j+1] == '/') {
				j++
			}
			if j+1 < len(sql) {
				j += 2
			} else {
				j = len(sql)
			}
			out.WriteString(sql[i:j])
			i = j
		case (c == 'q' || c == 'Q') && i+2 < len(sql) && sql[i+1] == '\'':
			j := skipSQLQQuote(sql, i)
			out.WriteString(sql[i:j])
			i = j
		case c == ':':
			j := i + 1
			if j < len(sql) && isBindNameStart(sql[j]) {
				j++
				for j < len(sql) && isBindNamePart(sql[j]) {
					j++
				}
				placeholder := sql[i:j]
				if p, ok := lookup[strings.ToLower(placeholder[1:])]; ok {
					out.WriteString(formatSQLParam(placeholder, p))
				} else {
					out.WriteString(placeholder)
				}
				i = j
			} else {
				out.WriteByte(c)
				i++
			}
		default:
			out.WriteByte(c)
			i++
		}
	}
	return out.String()
}

func skipSQLSingleQuote(sql string, start int) int {
	for j := start + 1; j < len(sql); j++ {
		if sql[j] != '\'' {
			continue
		}
		if j+1 < len(sql) && sql[j+1] == '\'' {
			j++
			continue
		}
		return j + 1
	}
	return len(sql)
}

func skipSQLDoubleQuote(sql string, start int) int {
	for j := start + 1; j < len(sql); j++ {
		if sql[j] != '"' {
			continue
		}
		if j+1 < len(sql) && sql[j+1] == '"' {
			j++
			continue
		}
		return j + 1
	}
	return len(sql)
}

func skipSQLQQuote(sql string, start int) int {
	delim := sql[start+2]
	closing := delim
	switch delim {
	case '[':
		closing = ']'
	case '{':
		closing = '}'
	case '(':
		closing = ')'
	case '<':
		closing = '>'
	}
	for j := start + 3; j+1 < len(sql); j++ {
		if sql[j] == closing && sql[j+1] == '\'' {
			return j + 2
		}
	}
	return len(sql)
}

func isBindNameStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

func isBindNamePart(c byte) bool {
	return isBindNameStart(c) || c == '$' || c == '#'
}

func normalizeBindType(value string) string {
	t := strings.ToUpper(strings.TrimSpace(value))
	if i := strings.IndexAny(t, "( \t"); i >= 0 {
		t = t[:i]
	}
	return t
}

func formatSQLParam(placeholder string, p Param) string {
	value := p.Value
	typ := normalizeBindType(p.Type)
	if value == "<NULL>" {
		return "NULL"
	}
	if value == "<CURSOR>" {
		return placeholder + " /* OUT CURSOR */"
	}
	if value == "<LOB>" {
		return placeholder + " /* LOB */"
	}
	if strings.HasPrefix(value, "<") && strings.HasSuffix(value, ">") {
		note := strings.TrimSuffix(strings.TrimPrefix(value, "<"), ">")
		return placeholder + " /* " + commentSafe(note) + " */"
	}
	switch typ {
	case "STRING", "CHAR", "VARCHAR2", "VARCHAR", "NCHAR", "NVARCHAR2", "CHARACTER":
		return "'" + strings.ReplaceAll(value, "'", "''") + "'"
	case "INT", "NUMBER", "FLOAT", "UINT", "BFLOAT", "BDOUBLE", "FLT", "FLOAT32", "FLOAT64", "DOUBLE", "DECIMAL", "NUMERIC":
		if oracleNumericLiteral.MatchString(strings.TrimSpace(value)) {
			return strings.TrimSpace(value)
		}
		return placeholder + " /* " + commentSafe(value) + " */"
	case "DATE":
		return "TO_DATE('" + strings.ReplaceAll(value, "'", "''") + "', 'YYYY-MM-DD HH24:MI:SS')"
	case "TIMESTAMP":
		return "TO_TIMESTAMP('" + strings.ReplaceAll(value, "'", "''") + "', 'YYYY-MM-DD HH24:MI:SS')"
	default:
		note := value
		if note == "" {
			note = typ
		}
		return placeholder + " /* " + commentSafe(note) + " */"
	}
}

func commentSafe(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		value = "UNSUPPORTED"
	}
	value = strings.ReplaceAll(value, "*/", "* /")
	value = strings.ReplaceAll(value, "\r", " ")
	value = strings.ReplaceAll(value, "\n", " ")
	return value
}
