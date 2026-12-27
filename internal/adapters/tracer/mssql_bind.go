package tracer

import (
	"strings"
)

// ParseMSSQLSpExecutesql 资源上限：防止畸形超长参数串导致解析器 CPU/内存尖峰。
const (
	maxSpExecuteSQLBytes  = 8 << 20  // 8 MiB SQL 文本上限
	maxSpExecuteParamList = 4096     // 参数声明/实参个数上限
	maxFormattedSQLBytes  = 16 << 20 // FormatMSSQLWithParams 展开后总字节上限（防占位符重复展开 OOM）
)

func mssqlSkipWS(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\r' || s[i] == '\n') {
		i++
	}
	return i
}

func mssqlSplitTopLevel(s string) ([]string, bool) {
	var out []string
	start, depth := 0, 0
	single, double, bracket := false, false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if single {
			if c == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
					continue
				}
				single = false
			}
			continue
		}
		if double {
			if c == '"' {
				if i+1 < len(s) && s[i+1] == '"' {
					i++
					continue
				}
				double = false
			}
			continue
		}
		if bracket {
			if c == ']' {
				bracket = false
			}
			continue
		}
		switch c {
		case '\'':
			single = true
		case '"':
			double = true
		case '[':
			bracket = true
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return nil, false
			}
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				if len(out) > maxSpExecuteParamList {
					return nil, false
				}
				start = i + 1
			}
		}
	}
	if single || double || bracket || depth != 0 {
		return nil, false
	}
	out = append(out, strings.TrimSpace(s[start:]))
	for _, p := range out {
		if p == "" {
			return nil, false
		}
	}
	return out, true
}

func mssqlUnquoteString(s string) (string, bool) {
	s = strings.TrimSpace(s)
	off := 0
	if len(s) >= 1 && (s[0] == 'N' || s[0] == 'n') {
		off = 1
	}
	if len(s) < off+2 || s[off] != '\'' || s[len(s)-1] != '\'' {
		return "", false
	}
	body := s[off+1 : len(s)-1]
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		if body[i] == '\'' {
			if i+1 < len(body) && body[i+1] == '\'' {
				b.WriteByte('\'')
				i++
				continue
			}
			return "", false
		}
		b.WriteByte(body[i])
	}
	return b.String(), true
}

func mssqlStripArgName(arg string) (name, value string) {
	arg = strings.TrimSpace(arg)
	if !strings.HasPrefix(arg, "@") {
		return "", arg
	}
	i := 1
	for i < len(arg) && (isBindNamePart(arg[i]) || arg[i] == '@') {
		i++
	}
	j := mssqlSkipWS(arg, i)
	if j < len(arg) && arg[j] == '=' {
		return arg[:i], strings.TrimSpace(arg[j+1:])
	}
	return "", arg
}

func mssqlNumericLiteral(v string) bool {
	v = strings.TrimSpace(v)
	return oracleNumericLiteral.MatchString(v)
}

func mssqlParamValue(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if strings.EqualFold(v, "NULL") {
		return "NULL", true
	}
	if mssqlNumericLiteral(v) {
		return v, true
	}
	if strings.HasPrefix(strings.ToUpper(v), "N'") || strings.HasPrefix(v, "'") {
		return mssqlUnquoteString(v)
	}
	return "", false
}

func mssqlParseDecls(decl string) ([]Param, bool) {
	parts, ok := mssqlSplitTopLevel(decl)
	if !ok || len(parts) == 0 {
		return nil, false
	}
	out := make([]Param, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if !strings.HasPrefix(part, "@") {
			return nil, false
		}
		i := 1
		for i < len(part) && (isBindNamePart(part[i]) || part[i] == '@') {
			i++
		}
		if i == 1 {
			return nil, false
		}
		name := part[:i]
		typ := strings.TrimSpace(part[i:])
		low := strings.ToLower(typ)
		if strings.HasSuffix(low, " output") {
			typ = strings.TrimSpace(typ[:len(typ)-len(" output")])
		} else if strings.HasSuffix(low, " out") {
			typ = strings.TrimSpace(typ[:len(typ)-len(" out")])
		}
		if typ == "" {
			return nil, false
		}
		out = append(out, Param{Name: name, Type: typ})
	}
	return out, true
}

// ParseMSSQLSpExecutesql 解析 EXEC [sys.]sp_executesql N'<stmt>', N'<decls>', [@p=]<literal>...
// 无法安全识别的表达式返回 ok=false，绝不猜测或改写原文。
func ParseMSSQLSpExecutesql(sql string) (body string, params []Param, ok bool) {
	if len(sql) > maxSpExecuteSQLBytes {
		return "", nil, false
	}
	s := strings.TrimSpace(sql)
	i := 0
	// 第一个词：EXEC / EXECUTE
	start := i
	for i < len(s) && ((s[i] >= 'a' && s[i] <= 'z') || (s[i] >= 'A' && s[i] <= 'Z')) {
		i++
	}
	verb := strings.ToLower(s[start:i])
	if verb != "exec" && verb != "execute" {
		return "", nil, false
	}
	i = mssqlSkipWS(s, i)
	start = i
	for i < len(s) && s[i] != ' ' && s[i] != '\t' && s[i] != '\r' && s[i] != '\n' {
		i++
	}
	proc := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s[start:i])), "[", "")
	proc = strings.ReplaceAll(proc, "]", "")
	if k := strings.LastIndex(proc, "."); k >= 0 {
		proc = proc[k+1:]
	}
	if proc != "sp_executesql" {
		return "", nil, false
	}
	i = mssqlSkipWS(s, i)
	if i >= len(s) {
		return "", nil, false
	}
	rest := strings.TrimRight(strings.TrimSpace(s[i:]), ";")
	args, ok := mssqlSplitTopLevel(rest)
	if !ok || len(args) == 0 {
		return "", nil, false
	}
	stmtName, stmtVal := mssqlStripArgName(args[0])
	if stmtName != "" && !strings.EqualFold(stmtName, "@stmt") && !strings.EqualFold(stmtName, "@statement") && !strings.EqualFold(stmtName, "@sql") {
		return "", nil, false
	}
	body, ok = mssqlUnquoteString(stmtVal)
	if !ok {
		return "", nil, false
	}
	if len(args) == 1 {
		return body, nil, true
	}
	declName, declVal := mssqlStripArgName(args[1])
	if declName != "" && !strings.EqualFold(declName, "@params") && !strings.EqualFold(declName, "@parameters") {
		return "", nil, false
	}
	declText, ok := mssqlUnquoteString(declVal)
	if !ok {
		return "", nil, false
	}
	params, ok = mssqlParseDecls(declText)
	if !ok {
		return "", nil, false
	}
	byName := make(map[string]int, len(params))
	for i := range params {
		byName[strings.ToLower(params[i].Name)] = i
	}
	pos := 0
	seen := map[int]bool{}
	for _, a := range args[2:] {
		name, expr := mssqlStripArgName(a)
		idx := -1
		if name != "" {
			idx = byName[strings.ToLower(name)]
			if _, ok := byName[strings.ToLower(name)]; !ok {
				return "", nil, false
			}
		} else {
			if pos >= len(params) {
				return "", nil, false
			}
			idx = pos
			pos++
		}
		if seen[idx] {
			return "", nil, false
		}
		val, ok := mssqlParamValue(expr)
		if !ok {
			return "", nil, false
		}
		params[idx].Value = val
		seen[idx] = true
	}
	return body, params, true
}

func mssqlQuoteLiteral(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}

func mssqlNumericType(typ string) bool {
	t := strings.ToUpper(strings.TrimSpace(typ))
	if i := strings.IndexAny(t, "( \t"); i >= 0 {
		t = t[:i]
	}
	switch t {
	case "BIT", "TINYINT", "SMALLINT", "INT", "BIGINT", "DECIMAL", "NUMERIC", "MONEY", "SMALLMONEY", "FLOAT", "REAL":
		return true
	}
	return false
}

func mssqlFormatParam(placeholder string, p Param) string {
	v := strings.TrimSpace(p.Value)
	if strings.EqualFold(v, "NULL") || strings.EqualFold(v, "<NULL>") {
		return "NULL"
	}
	typ := strings.TrimSpace(p.Type)
	if mssqlNumericType(typ) {
		if mssqlNumericLiteral(v) {
			return v
		}
		return placeholder + " /* " + commentSafe(v) + " */"
	}
	if typ == "" && mssqlNumericLiteral(v) {
		return v
	}
	if strings.ContainsAny(v, "\r\n\x00") {
		return placeholder + " /* " + commentSafe(v) + " */"
	}
	return mssqlQuoteLiteral(v)
}

// FormatMSSQLWithParams 在字符串字面量与注释之外展开 @param（不区分大小写、最长名优先）。
func FormatMSSQLWithParams(sql string, params []Param) string {
	if len(params) == 0 || sql == "" {
		return sql
	}
	lookup := make(map[string]Param, len(params))
	for _, p := range params {
		name := strings.TrimLeft(strings.TrimSpace(p.Name), "@")
		if name != "" {
			lookup[strings.ToLower(name)] = p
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
		case c == '[':
			j := i + 1
			for j < len(sql) && sql[j] != ']' {
				j++
			}
			if j < len(sql) {
				j++
			}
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
		case c == '@' && i+1 < len(sql) && sql[i+1] == '@':
			out.WriteString(sql[i : i+2])
			i += 2
		case c == '@':
			j := i + 1
			for j < len(sql) && (isBindNamePart(sql[j]) || sql[j] == '@') {
				j++
			}
			raw := sql[i:j]
			name := strings.ToLower(strings.TrimPrefix(raw, "@"))
			if p, ok := lookup[name]; ok {
				formatted := mssqlFormatParam(raw, p)
				if out.Len()+len(formatted) > maxFormattedSQLBytes {
					out.WriteString(raw) // 达到展开预算后保留占位符原文，输出大小线性有界
				} else {
					out.WriteString(formatted)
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
