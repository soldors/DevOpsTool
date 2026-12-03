package sqlident

// proc_sql.go · 存储过程调用脚本生成（四方言）。纯函数、无外部依赖，供调试弹窗实时预览。

import (
	"fmt"
	"strconv"
	"strings"
)

// ProcArgValue 是单个参数的填值。Null 表示用户勾选 NULL，输出 NULL 字面量。
type ProcArgValue struct {
	Name  string
	Value string
	Null  bool
}

// ProcParamSpec 是生成 SQL 所需的参数字段（与 browse.ProcParam 对齐，避免循环依赖）。
type ProcParamSpec struct {
	Name      string
	Direction string // IN/OUT/INOUT
	DataType  string
}

// ProcCallSpec 描述一次过程调用的全部输入。
type ProcCallSpec struct {
	Dialect string // mssql / oracle / mysql / postgres
	Schema  string
	Package string // Oracle 包名（可空）
	Name    string
	Params  []ProcParamSpec
	Values  map[string]ProcArgValue // 键为参数名
}

func procValueLiteral(dialect, dataType string, arg ProcArgValue) (string, error) {
	if arg.Null {
		return "NULL", nil
	}
	t := strings.ToUpper(strings.TrimSpace(dataType))
	if isNumericProcType(t) {
		v := strings.TrimSpace(arg.Value)
		if v == "" {
			return "", fmt.Errorf("参数 %s 需要数值", arg.Name)
		}
		if _, err := strconv.ParseFloat(v, 64); err != nil {
			return "", fmt.Errorf("参数 %s 不是合法数值：%s", arg.Name, v)
		}
		return v, nil
	}
	if t == "BIT" || t == "BOOLEAN" || t == "BOOL" {
		v := strings.ToLower(strings.TrimSpace(arg.Value))
		switch v {
		case "1", "true", "t", "yes":
			if strings.EqualFold(dialect, "postgres") {
				return "TRUE", nil
			}
			return "1", nil
		case "0", "false", "f", "no", "":
			if strings.EqualFold(dialect, "postgres") {
				return "FALSE", nil
			}
			return "0", nil
		}
	}
	return "'" + EscapeLiteral(arg.Value) + "'", nil
}

func isNumericProcType(t string) bool {
	switch t {
	case "INT", "INTEGER", "BIGINT", "SMALLINT", "TINYINT", "DECIMAL", "NUMERIC", "NUMBER",
		"FLOAT", "REAL", "DOUBLE", "DOUBLE PRECISION", "MONEY", "SMALLMONEY", "INT2", "INT4", "INT8",
		"FLOAT4", "FLOAT8", "SERIAL", "BIGSERIAL":
		return true
	}
	base := t
	if i := strings.IndexByte(base, '('); i > 0 {
		base = strings.TrimSpace(base[:i])
	}
	switch base {
	case "DECIMAL", "NUMERIC", "NUMBER":
		return true
	}
	return false
}

// BuildProcExecSQL 生成可执行的过程调用脚本。
func BuildProcExecSQL(spec ProcCallSpec) (string, error) {
	switch strings.ToLower(strings.TrimSpace(spec.Dialect)) {
	case "mssql", "sqlserver", "sql server":
		return buildMSSQLProcCall(spec)
	case "oracle", "ora":
		return buildOracleProcCall(spec)
	case "mysql", "mariadb":
		return buildMySQLProcCall(spec)
	default:
		return buildPostgresProcCall(spec)
	}
}

// procQualifiedQi 生成 SCHEMA.[PKG.]NAME 的限定名（各段 QuoteIdent）。
func procQualifiedQi(dialect, schema, pkg, name string) string {
	parts := make([]string, 0, 3)
	if schema != "" {
		parts = append(parts, QuoteIdent(dialect, schema))
	}
	if pkg != "" {
		parts = append(parts, QuoteIdent(dialect, pkg))
	}
	parts = append(parts, QuoteIdent(dialect, name))
	return strings.Join(parts, ".")
}

func buildMSSQLProcCall(spec ProcCallSpec) (string, error) {
	var b strings.Builder
	var assigns []string
	var outSelects []string
	for _, p := range spec.Params {
		dir := strings.ToUpper(strings.ReplaceAll(p.Direction, " ", ""))
		if dir == "OUT" || dir == "INOUT" {
			typ := strings.TrimSpace(p.DataType)
			if typ == "" {
				typ = "NVARCHAR(MAX)"
			}
			varName := "@" + sanitizeVarName(p.Name)
			b.WriteString(fmt.Sprintf("DECLARE %s %s;\n", varName, typ))
			assigns = append(assigns, fmt.Sprintf("%s = %s OUTPUT", varName, varName))
			outSelects = append(outSelects, fmt.Sprintf("%s AS [%s]", varName, p.Name))
			continue
		}
		val := spec.Values[p.Name]
		lit, err := procValueLiteral("mssql", p.DataType, val)
		if err != nil {
			return "", err
		}
		varName := "@" + sanitizeVarName(p.Name)
		assigns = append(assigns, fmt.Sprintf("%s = %s", varName, lit))
	}
	q := QuoteQualified("mssql", spec.Schema, spec.Name)
	b.WriteString("EXEC " + q)
	if len(assigns) > 0 {
		b.WriteString("\n  " + strings.Join(assigns, ",\n  "))
	}
	b.WriteString(";\n")
	if len(outSelects) > 0 {
		b.WriteString("SELECT " + strings.Join(outSelects, ", ") + ";")
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func buildOracleProcCall(spec ProcCallSpec) (string, error) {
	var decls []string
	var args []string
	for _, p := range spec.Params {
		dir := strings.ToUpper(strings.ReplaceAll(p.Direction, " ", ""))
		varName := "v_" + sanitizeVarName(p.Name)
		typ := strings.TrimSpace(p.DataType)
		if typ == "" {
			typ = "VARCHAR2(4000)"
		}
		switch dir {
		case "OUT":
			// 纯 OUT：声明局部变量占位（禁止直接传 NULL 触发 PLS-00363）。
			decls = append(decls, fmt.Sprintf("  %s %s;", varName, typ))
			args = append(args, varName)
			continue
		case "INOUT":
			lit, err := procValueLiteral("oracle", p.DataType, spec.Values[p.Name])
			if err != nil {
				return "", err
			}
			decls = append(decls, fmt.Sprintf("  %s %s := %s;", varName, typ, lit))
			args = append(args, varName)
			continue
		}
		lit, err := procValueLiteral("oracle", p.DataType, spec.Values[p.Name])
		if err != nil {
			return "", err
		}
		args = append(args, lit)
	}
	q := procQualifiedQi("oracle", spec.Schema, spec.Package, spec.Name)
	var b strings.Builder
	if len(decls) > 0 {
		b.WriteString("DECLARE\n" + strings.Join(decls, "\n") + "\n")
	}
	b.WriteString("BEGIN\n  " + q + "(" + strings.Join(args, ", ") + ");\nEND;")
	return b.String(), nil
}

func buildMySQLProcCall(spec ProcCallSpec) (string, error) {
	var args []string
	for _, p := range spec.Params {
		if strings.EqualFold(p.Direction, "OUT") {
			args = append(args, "@"+sanitizeVarName(p.Name))
			continue
		}
		lit, err := procValueLiteral("mysql", p.DataType, spec.Values[p.Name])
		if err != nil {
			return "", err
		}
		args = append(args, lit)
	}
	q := QuoteQualified("mysql", spec.Schema, spec.Name)
	return fmt.Sprintf("CALL %s(%s);", q, strings.Join(args, ", ")), nil
}

func buildPostgresProcCall(spec ProcCallSpec) (string, error) {
	var placeholders []string
	for _, p := range spec.Params {
		if strings.EqualFold(p.Direction, "OUT") {
			placeholders = append(placeholders, "NULL")
			continue
		}
		lit, err := procValueLiteral("postgres", p.DataType, spec.Values[p.Name])
		if err != nil {
			return "", err
		}
		placeholders = append(placeholders, lit)
	}
	q := QuoteQualified("postgres", spec.Schema, spec.Name)
	return fmt.Sprintf("CALL %s(%s);", q, strings.Join(placeholders, ", ")), nil
}

func sanitizeVarName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r == '@' {
			continue
		}
		b.WriteRune(r)
	}
	s := b.String()
	if s == "" {
		s = "p"
	}
	if s[0] >= '0' && s[0] <= '9' {
		s = "p" + s
	}
	return s
}
