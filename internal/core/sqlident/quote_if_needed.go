package sqlident

// quote_if_needed.go · 自动补全时的"按需转义"：普通标识符直接插入裸名称，
// 只有含特殊字符/数字开头/命中保留字时才套用方言引号。

import (
	"regexp"
	"strings"
)

// simpleIdentPattern 匹配无需转义的普通标识符。
var simpleIdentPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// reservedWords 是各方言常见保留字（小写），命中时必须转义。
// 覆盖补全最常插入、却又最容易撞关键字的词。
var reservedWords = map[string]bool{
	"select": true, "from": true, "where": true, "group": true, "order": true,
	"by": true, "having": true, "union": true, "all": true, "distinct": true,
	"table": true, "index": true, "key": true, "primary": true, "foreign": true,
	"check": true, "default": true, "constraint": true, "references": true,
	"user": true, "current_user": true, "session_user": true, "sysdate": true,
	"desc": true, "asc": true, "join": true, "inner": true, "outer": true,
	"left": true, "right": true, "full": true, "cross": true, "on": true,
	"insert": true, "update": true, "delete": true, "create": true, "drop": true,
	"alter": true, "column": true, "values": true, "set": true, "into": true,
	"and": true, "or": true, "not": true, "null": true, "true": true, "false": true,
	"case": true, "when": true, "then": true, "else": true, "end": true,
	"as": true, "is": true, "in": true, "like": true, "between": true, "exists": true,
	"limit": true, "offset": true, "top": true, "row": true, "rows": true,
	"level": true, "dual": true, "rownum": true, "procedure": true, "function": true,
	"trigger": true, "view": true, "database": true, "schema": true, "grant": true,
	"revoke": true, "commit": true, "rollback": true, "begin": true, "declare": true,
	"return": true, "returns": true, "to": true, "open": true, "close": true,
}

// QuoteIdentIfNeeded 返回自动补全应插入的标识符文本：
//   - 普通标识符（^[A-Za-z_][A-Za-z0-9_]*$）且非保留字 → 裸名称（如 biz_visit_info）
//   - 含空格/中划线/中文/数字开头等，或命中保留字 → 按方言 QuoteIdent 包裹
//
// 这样既保留可读性，又不会对合法标识符强行加 [] / `` / ""。
func QuoteIdentIfNeeded(ident, dialect string) string {
	name := strings.TrimSpace(ident)
	if name == "" {
		return ident
	}
	if simpleIdentPattern.MatchString(name) && !reservedWords[strings.ToLower(name)] {
		return name
	}
	return QuoteIdent(dialect, name)
}

// IsReservedWord 判断标识符（大小写不敏感）是否为已知保留字。
func IsReservedWord(ident string) bool {
	return reservedWords[strings.ToLower(strings.TrimSpace(ident))]
}
