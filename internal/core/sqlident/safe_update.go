package sqlident

// safe_update.go · 「安全编辑数据 (UPDATE)」的 WHERE 校验、SQL 生成与事务执行抽象。

import (
	"errors"
	"fmt"
	"strings"
)

// ---- WHERE 校验 ----

// SafeWhereError 描述不安全的 WHERE 条件。
type SafeWhereError struct{ Reason string }

func (e *SafeWhereError) Error() string { return e.Reason }

// ValidateSafeWhereClause 校验 UPDATE 的 WHERE 条件是否安全（纯 Go，无外部依赖）。
//
//   - 拒绝空/纯注释；
//   - 拒绝引号外分号 ; 、独立行 GO、危险写动词（DROP/DELETE/TRUNCATE/EXEC）；
//   - 拦截常见永真式：裸 1=1、0=0、true、'a'='a'，以及顶层 OR 1=1 / OR true；
//   - 字符串字面量内部的 1=1 等合法通过。
func ValidateSafeWhereClause(whereExpr string) error {
	raw := strings.TrimSpace(whereExpr)
	if raw == "" {
		return &SafeWhereError{Reason: "请填写 WHERE 条件（禁止空条件或全表更新）"}
	}
	// 去掉注释/字符串，得到“代码骨架”用于危险项检测；同时保留一份去字符串的骨架。
	code, stripped := stripWhereNoise(raw)
	if strings.TrimSpace(code) == "" {
		return &SafeWhereError{Reason: "WHERE 条件不能只有注释"}
	}
	upper := strings.ToUpper(code)
	// 引号外分号（多语句注入）。
	if strings.Contains(code, ";") {
		return &SafeWhereError{Reason: "WHERE 条件中不得包含分号 ;"}
	}
	// 独立行 GO。
	for _, line := range strings.Split(stripped, "\n") {
		if strings.EqualFold(strings.TrimSpace(line), "GO") {
			return &SafeWhereError{Reason: "WHERE 条件中不得包含 GO 批处理分隔"}
		}
	}
	// 危险写动词。
	for _, verb := range []string{"DROP", "DELETE", "TRUNCATE", "EXEC", "EXECUTE", "UPDATE", "INSERT", "ALTER", "CREATE"} {
		if containsWord(upper, verb) {
			return &SafeWhereError{Reason: "WHERE 条件中不得包含写动词 " + verb}
		}
	}
	// 永真式检测：仅看代码骨架（字符串已抹为空标记）。
	if alwaysTrueWhere(upper) {
		return &SafeWhereError{Reason: "检测到永真条件（如 1=1 / true / OR 1=1），会绕过 WHERE 造成全表更新"}
	}
	return nil
}

// stripWhereNoise 返回 (去掉字符串字面量内容的代码骨架, 去掉注释后的原样)。
func stripWhereNoise(s string) (code string, stripped string) {
	var cb strings.Builder // 代码骨架：字符串内容替换为 ''
	var sb strings.Builder // 去注释：保留字符串原样
	i := 0
	n := len(s)
	for i < n {
		c := s[i]
		switch {
		case c == '\'' || c == '"':
			quote := c
			// 找闭合引号（处理双写转义）。
			j := i + 1
			for j < n {
				if s[j] == quote {
					if j+1 < n && s[j+1] == quote {
						j += 2
						continue
					}
					break
				}
				j++
			}
			// 代码骨架中把字符串整体标记为 ''，便于永真式如 'a'='a' 被识别为 ''=''
			cb.WriteString("''")
			if j < n {
				sb.WriteString(s[i : j+1])
				i = j + 1
			} else {
				sb.WriteString(s[i:])
				i = n
			}
		case c == '-' && i+1 < n && s[i+1] == '-':
			for i < n && s[i] != '\n' {
				i++
			}
			// 注释必须留一个分隔符：否则 id=1--x\nOR 1=1 会与后续词粘连。
			cb.WriteByte(' ')
			sb.WriteByte(' ')
		case c == '/' && i+1 < n && s[i+1] == '*':
			i += 2
			for i+1 < n && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			i += 2
			// 同上：id=1/**/OR/**/1=1 必须先补空格再拼接。
			cb.WriteByte(' ')
			sb.WriteByte(' ')
		default:
			cb.WriteByte(c)
			sb.WriteByte(c)
			i++
		}
	}
	return cb.String(), sb.String()
}

// alwaysTrueWhere 判断代码骨架是否为永真式。
func alwaysTrueWhere(code string) bool {
	// 归一化：去多余空白。
	norm := strings.Join(strings.Fields(code), " ")
	norm = strings.TrimSpace(norm)
	if norm == "" {
		return true
	}
	// 整体裸永真（含括号包裹、2=2、NOT FALSE 等常量恒等式）。
	if alwaysTrueExpr(norm) {
		return true
	}
	// 顶层 OR 永真：OR 1=1 / OR true / OR 0=0 / OR ''=''
	if falseOrTail(norm) {
		return true
	}
	return false
}

// falseOrTail 判断任一顶层 OR 分支（**含首段**）是否为永真常量。
// 覆盖 1=1 OR id=2 / TRUE OR id=1 / id=1 OR(1=1) / id=1 OR 2=2 等写法。
func falseOrTail(norm string) bool {
	parts := splitTopLevelOr(norm)
	if len(parts) < 2 {
		return false
	}
	for _, p := range parts {
		if alwaysTrueExpr(p) {
			return true
		}
	}
	return false
}

// splitTopLevelOr 按顶层（括号外、字符串外）的 OR 拆分条件。
func splitTopLevelOr(norm string) []string {
	var parts []string
	depth := 0
	inQuote := byte(0)
	start := 0
	upper := norm
	for i := 0; i < len(upper); i++ {
		ch := upper[i]
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"':
			inQuote = ch
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		}
		if depth != 0 {
			continue
		}
		if i+2 <= len(upper) && strings.EqualFold(upper[i:minInt(i+2, len(upper))], "OR") {
			beforeOK := i == 0 || !isIdentChar(upper[i-1])
			afterOK := i+2 >= len(upper) || !isIdentChar(upper[i+2])
			if beforeOK && afterOK {
				parts = append(parts, upper[start:i])
				start = i + 2
				i += 1
			}
		}
	}
	parts = append(parts, upper[start:])
	return parts
}

// alwaysTrueExpr 判断单个条件是否为可识别的恒真（含括号包裹与 NOT FALSE）。
func alwaysTrueExpr(expr string) bool {
	v := strings.ToUpper(strings.Join(strings.Fields(expr), " "))
	v = strings.TrimSpace(v)
	// 去掉完整包裹的成对括号。
	for len(v) >= 2 && v[0] == '(' && v[len(v)-1] == ')' {
		depth := 0
		balanced := true
		for i := 0; i < len(v); i++ {
			switch v[i] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 && i != len(v)-1 {
					balanced = false
				}
			}
		}
		if !balanced || depth != 0 {
			break
		}
		v = strings.TrimSpace(v[1 : len(v)-1])
	}
	switch v {
	case "TRUE", "1=1", "1 = 1", "0=0", "0 = 0", "''=''", "'' = ''", "NOT FALSE", "NOT(FALSE)",
		"2=2", "2 = 2", "3=3", "3 = 3", "'A'='A'":
		return true
	}
	// 形如 <常量> = <同一常量>（整数或带引号字符串），含 NULL 自身比较除外。
	if a, b, ok := splitEquality(v); ok && a == b && a != "NULL" {
		return true
	}
	return false
}

// splitEquality 拆分形如 "A = B" 的等值比较（顶层、无其它运算符）。
func splitEquality(expr string) (string, string, bool) {
	if strings.Contains(expr, " AND ") || strings.Contains(expr, " OR ") {
		return "", "", false
	}
	if strings.Count(expr, "=") != 1 {
		return "", "", false
	}
	if strings.ContainsAny(expr, "<>!") {
		return "", "", false
	}
	lhs, rhs, _ := strings.Cut(expr, "=")
	lhs, rhs = strings.TrimSpace(lhs), strings.TrimSpace(rhs)
	if lhs == "" || rhs == "" {
		return "", "", false
	}
	return lhs, rhs, true
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// containsWord 判断 upper 中是否含作为独立词的 verb。
func containsWord(upper, verb string) bool {
	idx := 0
	for {
		p := strings.Index(upper[idx:], verb)
		if p < 0 {
			return false
		}
		p += idx
		before := p == 0 || !isIdentChar(upper[p-1])
		afterIdx := p + len(verb)
		after := afterIdx >= len(upper) || !isIdentChar(upper[afterIdx])
		if before && after {
			return true
		}
		idx = afterIdx
	}
}

func isIdentChar(b byte) bool {
	return b == '_' || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
}

// ---- SQL 生成 ----

// SafeUpdateSet 是一个 SET 赋值项。
type SafeUpdateSet struct {
	Column string
	Value  string
	Null   bool
}

// SafeUpdateSpec 描述一次 UPDATE。
type SafeUpdateSpec struct {
	Dialect string
	Schema  string
	Table   string
	Sets    []SafeUpdateSet
	Where   string
}

// BuildSafeUpdateSQL 生成带显式事务的多行 UPDATE 预览。
// 标识符经 QuoteIdent 转义；单引号转义字符串；数值合法性校验。
func BuildSafeUpdateSQL(spec SafeUpdateSpec) (string, error) {
	if strings.TrimSpace(spec.Table) == "" {
		return "", errors.New("目标表为空")
	}
	if len(spec.Sets) == 0 {
		return "", errors.New("至少需要一个 SET 字段")
	}
	if err := ValidateSafeWhereClause(spec.Where); err != nil {
		return "", err
	}
	d := Normalize(spec.Dialect)
	q := QuoteQualified(d, spec.Schema, spec.Table)
	var assigns []string
	for _, st := range spec.Sets {
		if st.Null {
			assigns = append(assigns, QuoteIdent(d, st.Column)+" = NULL")
			continue
		}
		// 值安全：按字面量处理；数值不加引号，其余单引号转义。
		lit, err := safeUpdateLiteral(st.Value)
		if err != nil {
			return "", err
		}
		assigns = append(assigns, QuoteIdent(d, st.Column)+" = "+lit)
	}
	var b strings.Builder
	switch d {
	case Oracle:
		b.WriteString("BEGIN\n  UPDATE " + q + "\n    SET " + strings.Join(assigns, ",\n        ") +
			"\n    WHERE " + strings.TrimSpace(spec.Where) + ";\n  COMMIT;\nEND;")
	default:
		b.WriteString("BEGIN TRANSACTION;\n")
		b.WriteString("UPDATE " + q + "\n  SET " + strings.Join(assigns, ",\n      ") +
			"\n  WHERE " + strings.TrimSpace(spec.Where) + ";\n")
		b.WriteString("-- 确认影响行数符合预期后：COMMIT;  如需放弃：ROLLBACK;")
	}
	return b.String(), nil
}

// safeUpdateLiteral 生成安全的字面量（数值直出，其余转义单引号）。
func safeUpdateLiteral(v string) (string, error) {
	t := strings.TrimSpace(v)
	if t == "" {
		return "''", nil
	}
	if isNumericLiteral(t) {
		return t, nil
	}
	return "'" + EscapeLiteral(v) + "'", nil
}

// isNumericLiteral 判断 v 是否为可直接内联的数值字面量。
// 含前导零的多位整数（"00123"、"-00123"）一律按字符串处理：
// 手机号/工号/邮编这类值写成数值会丢前导零，必须保留引号。
func isNumericLiteral(s string) bool {
	if s == "" {
		return false
	}
	body := s
	neg := false
	if body[0] == '-' {
		neg = true
		body = body[1:]
	}
	if body == "" {
		return false
	}
	dot := -1
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c == '.' {
			if dot >= 0 {
				return false
			}
			dot = i
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
	}
	// "0.5" / "-0.5" / "0" / "-42" 合法；"." / "-." 已在上面的空检查/loop 后排除。
	intPart := body
	if dot >= 0 {
		intPart = body[:dot]
		if body[dot+1:] == "" { // "1." 视为数值；"." 已在 body 空判断里排除
			intPart = body[:dot]
		}
	}
	if len(intPart) > 1 && intPart[0] == '0' {
		return false // 前导零：按字符串保留
	}
	_ = neg
	return true
}

// ---- 事务执行抽象 ----

// DecideSafeUpdateCommit 依据预检行数与实际影响行数决定是否提交。
// 一致 -> commit=true；不一致 -> commit=false 且返回错误（调用方必须 Rollback）。
func DecideSafeUpdateCommit(expect, actual int) (bool, error) {
	if actual != expect {
		return false, fmt.Errorf("影响行数不一致（预检 %d，实际 %d），已回滚以防并发改动覆盖", expect, actual)
	}
	return true, nil
}

// CountQuery 构造预检 COUNT 语句。
func CountQuery(dialect, schema, table, where string) string {
	q := QuoteQualified(Normalize(dialect), schema, table)
	return "SELECT COUNT(1) FROM " + q + " WHERE " + strings.TrimSpace(where)
}

// UpdateQuery 构造单条 UPDATE 语句（事务执行用，不含 BEGIN/COMMIT 包裹）。
func UpdateQuery(dialect, schema, table, where string, sets []SafeUpdateSet) (string, error) {
	if err := ValidateSafeWhereClause(where); err != nil {
		return "", err
	}
	if len(sets) == 0 {
		return "", errors.New("至少需要一个 SET 字段")
	}
	d := Normalize(dialect)
	q := QuoteQualified(d, schema, table)
	var assigns []string
	for _, st := range sets {
		if st.Null {
			assigns = append(assigns, QuoteIdent(d, st.Column)+" = NULL")
			continue
		}
		lit, err := safeUpdateLiteral(st.Value)
		if err != nil {
			return "", err
		}
		assigns = append(assigns, QuoteIdent(d, st.Column)+" = "+lit)
	}
	return fmt.Sprintf("UPDATE %s SET %s WHERE %s", q, strings.Join(assigns, ", "), strings.TrimSpace(where)), nil
}
