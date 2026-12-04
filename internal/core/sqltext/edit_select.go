package sqltext

import (
	"errors"
	"strings"
)

// EditSelect 描述可安全追溯到单表物理列的编辑查询。
type EditSelect struct {
	Query, Schema, Table string
	Columns              []string // nil 表示 SELECT *
	Editable             []string // nil 表示可编辑所有受支持的非主键字段
}

// ParseEditSelect 消费应用级 FOR UPDATE 后缀，只把 SELECT 部分发送给数据库。
func ParseEditSelect(script string, dialect FormatDialect) (edit EditSelect, editable bool, err error) {
	lex, lexErr := lexFormat(script, dialect)
	if lexErr != nil {
		return edit, false, nil // 原有的执行/只读规则仍然处理无法识别的语句。
	}
	tokens := make([]string, 0, len(lex))
	positions := make([]int, 0, len(lex))
	marker := -1
	depth := make([]int, 0, len(lex))
	for _, token := range lex {
		raw := script[token.start:token.end]
		if strings.HasPrefix(raw, "--") || strings.HasPrefix(raw, "/*") {
			// 拒绝 MySQL 可执行注释，不能按普通注释忽略。
			if strings.HasPrefix(raw, "/*!") {
				return edit, false, nil
			}
			continue
		}
		if token.depth == 0 && len(tokens) > 0 && depth[len(depth)-1] == 0 &&
			strings.EqualFold(raw, "UPDATE") && strings.EqualFold(tokens[len(tokens)-1], "FOR") {
			marker = len(tokens) - 1
		}
		tokens = append(tokens, raw)
		depth = append(depth, token.depth)
		positions = append(positions, token.start)
	}
	if marker < 0 {
		return edit, false, nil
	}
	reject := errors.New("FOR UPDATE 编辑仅支持单表 SELECT，请使用 Schema.表名，并直接选择原始字段")
	if len(tokens) > 0 && tokens[len(tokens)-1] == ";" {
		tokens = tokens[:len(tokens)-1]
	}
	if marker < 4 || !strings.EqualFold(tokens[0], "SELECT") {
		return edit, true, reject
	}
	left := tokens[1:marker]
	if dialect == FormatSQLServer && len(left) > 3 && strings.EqualFold(left[0], "TOP") {
		n := 2
		if len(left) > 4 && left[1] == "(" && left[3] == ")" && decimalToken(left[2]) {
			n = 4
		} else if !decimalToken(left[1]) {
			return edit, true, reject
		}
		left = left[n:]
	}
	from := -1
	for i, token := range left {
		if strings.EqualFold(token, "FROM") {
			from = i
			break
		}
	}
	if from < 1 || len(left)-from < 4 || left[from+2] != "." {
		return edit, true, reject
	}
	var ok bool
	if from != 1 || left[0] != "*" {
		edit.Columns, ok = editColumnList(left[:from], dialect)
		if !ok {
			return edit, true, reject
		}
	}
	edit.Schema, ok = editIdentifier(left[from+1], dialect)
	if !ok {
		return edit, true, reject
	}
	edit.Table, ok = editIdentifier(left[from+3], dialect)
	if !ok {
		return edit, true, reject
	}
	if tail := left[from+4:]; len(tail) > 0 {
		switch strings.ToUpper(tail[0]) {
		case "WHERE", "ORDER", "LIMIT", "OFFSET", "FETCH":
		default:
			return edit, true, reject
		}
		for _, token := range tail {
			switch strings.ToUpper(token) {
			case ";", "SELECT", "FROM", "INTO", "UNION", "INTERSECT", "EXCEPT", "JOIN", "WITH", "FOR", "GROUP", "HAVING", "OPTION":
				return edit, true, reject
			}
		}
	}
	extra := tokens[marker+2:]
	if len(extra) > 0 {
		if len(extra) < 2 || !strings.EqualFold(extra[0], "OF") {
			return edit, true, errors.New("请使用 FOR UPDATE 或 FOR UPDATE OF 字段1, 字段2")
		}
		edit.Editable, ok = editColumnList(extra[1:], dialect)
		if !ok {
			return edit, true, errors.New("FOR UPDATE OF 后只能填写字段名")
		}
	}
	edit.Query = strings.TrimSpace(script[:positions[marker]])
	return edit, true, nil
}

func decimalToken(s string) bool {
	return s != "" && strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' }) < 0
}

func editColumnList(tokens []string, dialect FormatDialect) ([]string, bool) {
	if len(tokens)%2 == 0 {
		return nil, false
	}
	names := make([]string, 0, (len(tokens)+1)/2)
	seen := make(map[string]bool)
	for i, token := range tokens {
		if i%2 != 0 {
			if token != "," {
				return nil, false
			}
			continue
		}
		name, ok := editIdentifier(token, dialect)
		if !ok || seen[name] {
			return nil, false
		}
		seen[name] = true
		names = append(names, name)
	}
	return names, true
}

func editIdentifier(token string, dialect FormatDialect) (string, bool) {
	if len(token) >= 2 {
		open, close := token[0], token[len(token)-1]
		if open == '"' && close == '"' || dialect == FormatSQLServer && open == '[' && close == ']' ||
			dialect == FormatMySQL && open == '`' && close == '`' {
			value := strings.ReplaceAll(token[1:len(token)-1], string(close)+string(close), string(close))
			return value, value != "" && !strings.ContainsAny(value, "\x00\r\n")
		}
	}
	if len(token) == 0 || !isIdentStart(token[0]) {
		return "", false
	}
	for i := 1; i < len(token); i++ {
		if !isTagContinue(token[i]) {
			return "", false
		}
	}
	switch dialect {
	case FormatOracle:
		return strings.ToUpper(token), true
	case FormatPostgres:
		return strings.ToLower(token), true
	default:
		return token, true
	}
}
