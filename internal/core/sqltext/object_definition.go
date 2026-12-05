package sqltext

import (
	"errors"
	"strings"

	"opstool/internal/core/sqlident"
)

type objectDeclaration struct {
	schema, name, signature, parentSchema, parent string
	prefix, tail                                  string
}

// ObjectReplacementSQL rewrites a single definition while retaining the
// selected object, the function signature and the trigger's parent relation.
func ObjectReplacementSQL(original, edited, dialect, kind, schema, name, next, parentSchema, parent string, clone bool) (string, error) {
	bad := errors.New("无法核对定义目标、参数签名或触发器关联表，请从对象树重新读取")
	old, err := readObjectDeclaration(original, dialect, kind)
	if err != nil {
		return "", err
	}
	current, err := readObjectDeclaration(edited, dialect, kind)
	if err != nil {
		return "", err
	}
	eq := func(a, b string) bool {
		return a == b || dialect == sqlident.MSSQL && strings.EqualFold(a, b)
	}
	if (old.schema != "" && !eq(old.schema, schema)) || (current.schema != "" && !eq(current.schema, schema)) ||
		(!eq(old.name, name) && dialect != sqlident.MSSQL) ||
		(!eq(current.name, old.name) && !eq(current.name, name)) {
		return "", bad
	}
	if kind == "FUNCTION" && old.signature != current.signature {
		return "", errors.New("请保留函数的参数声明，以免修改其他重载")
	}
	if kind == "TRIGGER" && (parent == "" || !eq(current.parent, parent) ||
		(current.parentSchema != "" && !eq(current.parentSchema, parentSchema)) || !eq(current.parentSchema, old.parentSchema)) {
		return "", bad
	}
	qualified := sqlident.QuoteQualified(dialect, schema, next)
	if kind == "TRIGGER" && dialect == sqlident.Postgres {
		qualified = sqlident.QuoteIdent(dialect, next)
	}
	verb := "CREATE"
	if !clone {
		verb = "CREATE OR REPLACE"
		switch dialect {
		case sqlident.MSSQL:
			verb = "ALTER"
		case sqlident.MySQL:
			if kind != "VIEW" {
				return "", errors.New("MySQL 此对象的定义无法直接替换")
			}
			verb = "ALTER"
		}
	}
	prefix := " "
	if (dialect == sqlident.MySQL || dialect == sqlident.Oracle) && current.prefix != "" {
		prefix = " " + current.prefix + " "
	}
	ddl := verb + prefix + kind + " " + qualified + current.tail
	if dialect == sqlident.Oracle && kind == "VIEW" {
		ddl = strings.TrimSuffix(strings.TrimSpace(ddl), ";")
	}
	return ddl, nil
}

func readObjectDeclaration(source, dialect, kind string) (objectDeclaration, error) {
	bad := errors.New("无法识别完整的 CREATE 或 ALTER 对象定义")
	style := FormatPostgres
	switch dialect {
	case sqlident.MSSQL:
		style = FormatSQLServer
	case sqlident.MySQL:
		style = FormatMySQL
	case sqlident.Oracle:
		style = FormatOracle
	}
	tokens, err := lexFormat(source, style)
	if err != nil {
		return objectDeclaration{}, err
	}
	code := make([]formatToken, 0, len(tokens))
	for _, t := range tokens {
		raw := source[t.start:t.end]
		if strings.HasPrefix(raw, "--") || strings.HasPrefix(raw, "/*") {
			continue
		}
		if t.word && strings.EqualFold(raw, "GO") && dialect == sqlident.MSSQL &&
			strings.TrimSpace(source[strings.LastIndexByte(source[:t.start], '\n')+1:t.start]) == "" {
			return objectDeclaration{}, bad
		}
		code = append(code, t)
	}
	if len(code) < 4 {
		return objectDeclaration{}, bad
	}
	raw := func(i int) string { return source[code[i].start:code[i].end] }
	is := func(i int, word string) bool { return i < len(code) && strings.EqualFold(raw(i), word) }
	if !is(0, "CREATE") && !is(0, "ALTER") {
		return objectDeclaration{}, bad
	}
	if dialect == sqlident.Postgres && len(SplitAll(source)) != 1 ||
		kind == "VIEW" && len(SplitSQLStatements(source, dialect)) != 1 {
		return objectDeclaration{}, bad
	}
	header := 1
	if is(header, "OR") && (is(header+1, "REPLACE") || is(header+1, "ALTER")) {
		header += 2
	}
	decl := objectDeclaration{}
	if dialect == sqlident.MySQL && (is(header, "ALGORITHM") || is(header, "DEFINER") || is(header, "SQL")) {
		start := code[header].start
		for header < len(code) && !is(header, kind) && raw(header) != ";" {
			header++
		}
		if header < len(code) {
			decl.prefix = strings.TrimSpace(source[start:code[header].start])
		}
	}
	if dialect == sqlident.Oracle {
		start := header
		for is(header, "EDITIONABLE") || is(header, "NONEDITIONABLE") || is(header, "FORCE") || is(header, "NOFORCE") || is(header, "EDITIONING") {
			header++
		}
		if header > start && header < len(code) {
			decl.prefix = strings.TrimSpace(source[code[start].start:code[header].start])
		}
	}
	if !is(header, kind) {
		return objectDeclaration{}, bad
	}
	readName := func(i int) (sch, n string, end int, ok bool) {
		if i >= len(code) {
			return "", "", i, false
		}
		n, ok = editIdentifier(raw(i), style)
		if i+2 < len(code) && raw(i+1) == "." && ok {
			sch = n
			i += 2
			n, ok = editIdentifier(raw(i), style)
		}
		return sch, n, i, ok
	}
	sch, name, last, ok := readName(header + 1)
	if !ok || last+1 >= len(code) || raw(last+1) == "." {
		return objectDeclaration{}, bad
	}
	decl.schema, decl.name, decl.tail = sch, name, source[code[last].end:]
	if kind == "FUNCTION" {
		i := last + 1
		if raw(i) != "(" {
			// Oracle permits declaration of a parameterless function without parentheses.
			if dialect != sqlident.Oracle || !is(i, "RETURN") {
				return objectDeclaration{}, bad
			}
		} else {
			for j := i + 1; j < len(code); j++ {
				if code[j].depth == 1 && raw(j) == ")" {
					decl.signature = source[code[i].start:code[j].end]
					break
				}
			}
			if decl.signature == "" {
				return objectDeclaration{}, bad
			}
		}
	}
	if kind == "TRIGGER" {
		for i := last + 1; i < len(code); i++ {
			if code[i].depth == 0 && is(i, "ON") {
				var valid bool
				decl.parentSchema, decl.parent, _, valid = readName(i + 1)
				if valid {
					return decl, nil
				}
				break
			}
		}
		return objectDeclaration{}, bad
	}
	return decl, nil
}
