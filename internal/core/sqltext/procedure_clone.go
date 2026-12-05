package sqltext

import (
	"errors"
	"strings"

	"opstool/internal/core/sqlident"
)

// ProcedureCloneSQL changes only the catalog-verified declaration header.
func ProcedureCloneSQL(source, dialect, schema, original, name string) (string, error) {
	return procedureCloneSQL(source, dialect, schema, original, name, false)
}

// RewriteSQLServerProcedureDefinition uses a definition retrieved by an exact
// catalog object ID. sp_rename can leave its original declaration name behind.
func RewriteSQLServerProcedureDefinition(source, schema, name string) (string, error) {
	return procedureCloneSQL(source, sqlident.MSSQL, schema, name, name, true)
}

func procedureCloneSQL(source, dialect, schema, original, name string, catalogDefinition bool) (string, error) {
	var style FormatDialect
	switch dialect {
	case sqlident.MSSQL:
		style = FormatSQLServer
	case sqlident.Oracle:
		style = FormatOracle
	case sqlident.MySQL:
		style = FormatMySQL
	}
	tokens, err := lexFormat(source, style)
	if err != nil {
		return "", err
	}
	code := make([]formatToken, 0, len(tokens))
	for _, t := range tokens {
		raw := source[t.start:t.end]
		if style == FormatSQLServer && t.word && strings.EqualFold(raw, "GO") {
			line := source[strings.LastIndexByte(source[:t.start], '\n')+1 : t.start]
			if strings.TrimSpace(line) == "" {
				return "", errors.New("存储过程定义不能包含 GO 批处理分隔符")
			}
		}
		if strings.HasPrefix(raw, "--") || strings.HasPrefix(raw, "/*") {
			continue
		}
		code = append(code, t)
	}
	raw := func(i int) string { return source[code[i].start:code[i].end] }
	bad := errors.New("未能核对完整的存储过程声明，无法生成复制脚本")
	if len(code) < 4 || (!strings.EqualFold(raw(0), "CREATE") && !(style == FormatSQLServer && strings.EqualFold(raw(0), "ALTER"))) {
		return "", bad
	}
	header := 1
	if len(code) > 3 && strings.EqualFold(raw(1), "OR") && (strings.EqualFold(raw(2), "REPLACE") || strings.EqualFold(raw(2), "ALTER")) {
		header = 3
	}
	if style == FormatOracle && header < len(code) && (strings.EqualFold(raw(header), "EDITIONABLE") || strings.EqualFold(raw(header), "NONEDITIONABLE")) {
		header++
	}
	if style == FormatMySQL && header < len(code) && strings.EqualFold(raw(header), "DEFINER") {
		for header < len(code) && header < 12 && !strings.EqualFold(raw(header), "PROCEDURE") {
			header++
		}
	}
	i := header + 1
	if i >= len(code) || !(strings.EqualFold(raw(header), "PROCEDURE") || style == FormatSQLServer && strings.EqualFold(raw(header), "PROC")) {
		return "", bad
	}
	orig, ok := editIdentifier(raw(i), style)
	equal := func(a, b string) bool { return a == b || style == FormatSQLServer && strings.EqualFold(a, b) }
	if i+2 < len(code) && raw(i+1) == "." {
		if !ok || !equal(orig, schema) {
			return "", bad
		}
		i += 2
		orig, ok = editIdentifier(raw(i), style)
	}
	if !ok || (!catalogDefinition && !equal(orig, original)) || i+1 == len(code) || raw(i+1) == "." || raw(i+1) == ";" || name == "" {
		return "", bad
	}
	return "CREATE PROCEDURE " + sqlident.QuoteQualified(dialect, schema, name) + source[code[i].end:], nil
}

// ReplacePostgresProcedureSQL preserves the exact parameter declaration so that
// editing one overload cannot add or overwrite a different overload.
func ReplacePostgresProcedureSQL(original, edited, schema, name string) (string, error) {
	old, err := ProcedureCloneSQL(original, sqlident.Postgres, schema, name, name)
	if err != nil {
		return "", err
	}
	next, err := ProcedureCloneSQL(edited, sqlident.Postgres, schema, name, name)
	if err != nil {
		return "", err
	}
	args := func(sql string) string {
		tokens, _ := lexFormat(sql, FormatPostgres)
		for _, t := range tokens {
			if t.depth == 1 && sql[t.start:t.end] == ")" {
				return sql[:t.end]
			}
		}
		return ""
	}
	if args(old) == "" || args(old) != args(next) || len(SplitAll(next)) != 1 {
		return "", errors.New("此入口只保存原签名的单个过程定义")
	}
	return "CREATE OR REPLACE" + strings.TrimPrefix(next, "CREATE"), nil
}
