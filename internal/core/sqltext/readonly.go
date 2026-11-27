package sqltext

// readonly.go · 只读 SQL 校验：去注释/字符串后按键字判断语句类型。

import (
	"fmt"
	"strings"
)

// readOnlyWriteKeywords 是写/高危操作关键字（按字面词匹配）。
var readOnlyWriteKeywords = []string{
	"INSERT", "UPDATE", "DELETE", "MERGE", "DROP", "ALTER", "CREATE", "TRUNCATE",
	"EXEC", "EXECUTE", "GRANT", "REVOKE", "DENY", "BACKUP", "RESTORE", "DBCC", "USE",
	"INTO", // SELECT ... INTO 会建表
}

// StripSQLNoise 去除注释、字符串字面量与独立行 GO 分隔符，返回用于校验的代码文本。
func StripSQLNoise(script string) string {
	var b strings.Builder
	rs := []rune(script)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == '-' && i+1 < len(rs) && rs[i+1] == '-':
			for i < len(rs) && rs[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
		case c == '/' && i+1 < len(rs) && rs[i+1] == '*':
			i += 2
			for i+1 < len(rs) && !(rs[i] == '*' && rs[i+1] == '/') {
				i++
			}
			i++
			b.WriteByte(' ')
		case c == '\'' || c == '"':
			quote := c
			i++
			for i < len(rs) {
				if rs[i] == quote {
					if i+1 < len(rs) && rs[i+1] == quote {
						i += 2
						continue
					}
					break
				}
				i++
			}
			b.WriteString("''")
		default:
			b.WriteRune(c)
		}
	}
	// 移除独立行的 GO 批处理分隔符。
	var out []string
	for _, line := range strings.Split(b.String(), "\n") {
		if strings.EqualFold(strings.TrimSpace(line), "GO") {
			out = append(out, "")
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// ValidateReadOnly 校验 SQL 是否只读；返回中文错误信息。
func ValidateReadOnly(script string) error {
	code := StripSQLNoise(script)
	// 去掉末尾分号后按分号切分，要求恰好一条语句。
	trimmed := strings.TrimSpace(code)
	trimmed = strings.TrimRight(trimmed, ";")
	if strings.TrimSpace(trimmed) == "" {
		return fmt.Errorf("SQL 为空，无法执行")
	}
	parts := splitStatements(trimmed)
	if len(parts) > 1 {
		return fmt.Errorf("只读保护：一次只能执行一条语句")
	}
	upper := strings.ToUpper(parts[0])
	fields := strings.Fields(upper)
	if len(fields) == 0 {
		return fmt.Errorf("SQL 为空，无法执行")
	}
	first := fields[0]
	switch first {
	case "SELECT", "VALUES":
	case "WITH":
		if !strings.Contains(upper, " SELECT ") && !strings.HasPrefix(upper, "SELECT") {
			return fmt.Errorf("只读保护：WITH 语句必须包含 SELECT")
		}
	case "EXPLAIN":
		return nil // 解释计划走单独通道
	default:
		return fmt.Errorf("只读保护：仅允许 SELECT / WITH 查询（检测到 %s）", first)
	}
	for _, kw := range readOnlyWriteKeywords {
		if containsKeyword(upper, kw) {
			return fmt.Errorf("只读保护：不允许 %s 写入/高危操作", kw)
		}
	}
	return nil
}

// splitStatements 按顶层分号切分（括号与字符串噪声已在上一步处理）。
func splitStatements(code string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(code); i++ {
		switch code[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth == 0 {
				if s := strings.TrimSpace(code[start:i]); s != "" {
					out = append(out, s)
				}
				start = i + 1
			}
		}
	}
	if s := strings.TrimSpace(code[start:]); s != "" {
		out = append(out, s)
	}
	return out
}

// containsKeyword 报告代码中是否出现独立词（按非字母数字界符判断）。
func containsKeyword(upper, kw string) bool {
	idx := 0
	for {
		i := strings.Index(upper[idx:], kw)
		if i < 0 {
			return false
		}
		pos := idx + i
		beforeOK := pos == 0 || !isIdentRune(rune(upper[pos-1]))
		after := pos + len(kw)
		afterOK := after >= len(upper) || !isIdentRune(rune(upper[after]))
		if beforeOK && afterOK {
			return true
		}
		idx = pos + len(kw)
	}
}

func isIdentRune(r rune) bool {
	return r == '_' || r == '$' || r == '#' || (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')
}
