// Package sqlident centralizes dialect-aware identifier quoting and safe SQL templates.
package sqlident

import (
	"fmt"
	"strings"
)

const (
	MSSQL    = "mssql"
	Postgres = "postgres"
	MySQL    = "mysql"
	Oracle   = "oracle"
)

// Normalize maps UI driver labels to canonical dialect names.
func Normalize(driver string) string {
	d := strings.ToLower(strings.TrimSpace(driver))
	switch {
	case strings.Contains(d, "sql server"), strings.Contains(d, "mssql"), d == "tsql", strings.Contains(d, "t-sql"):
		return MSSQL
	case strings.Contains(d, "postgres"), d == "pg":
		return Postgres
	case strings.Contains(d, "mysql"), strings.Contains(d, "mariadb"):
		return MySQL
	case strings.Contains(d, "oracle"), strings.Contains(d, "ora"):
		return Oracle
	}
	return Postgres
}

// QuoteIdent quotes a single identifier for the dialect.
func QuoteIdent(dialect, name string) string {
	switch Normalize(dialect) {
	case MSSQL:
		return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
	case MySQL:
		return "`" + strings.ReplaceAll(name, "`", "``") + "`"
	default:
		return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
	}
}

// QuoteQualified quotes schema.name, skipping empty schema.
func QuoteQualified(dialect, schema, name string) string {
	if schema == "" {
		return QuoteIdent(dialect, name)
	}
	return QuoteIdent(dialect, schema) + "." + QuoteIdent(dialect, name)
}

// PreviewSQL builds a read-only first-N-rows query.
func PreviewSQL(dialect, schema, name string, limit int) string {
	table := QuoteQualified(dialect, schema, name)
	switch Normalize(dialect) {
	case MSSQL:
		return fmt.Sprintf("SELECT TOP (%d) * FROM %s;", limit, table)
	case Oracle:
		return fmt.Sprintf("SELECT * FROM %s FETCH FIRST %d ROWS ONLY;", table, limit)
	default:
		return fmt.Sprintf("SELECT * FROM %s LIMIT %d;", table, limit)
	}
}

// CountSQL builds a total row count query.
func CountSQL(dialect, schema, name string) string {
	return "SELECT COUNT(1) AS total_count FROM " + QuoteQualified(dialect, schema, name) + ";"
}

// GroupCountSQL builds a group-by count query ordered by count desc.
func GroupCountSQL(dialect, schema, name, column string, limit int) string {
	table := QuoteQualified(dialect, schema, name)
	col := QuoteIdent(dialect, column)
	if Normalize(dialect) == MSSQL {
		return fmt.Sprintf("SELECT TOP (%d) %s, COUNT(1) AS cnt FROM %s GROUP BY %s ORDER BY cnt DESC;", limit, col, table, col)
	}
	return fmt.Sprintf("SELECT %s, COUNT(1) AS cnt FROM %s GROUP BY %s ORDER BY cnt DESC LIMIT %d;", col, table, col, limit)
}

// SelectAllColumnsSQL builds "SELECT col, ... FROM table;".
func SelectAllColumnsSQL(dialect, schema, name string, columns []string) string {
	table := QuoteQualified(dialect, schema, name)
	if len(columns) == 0 {
		return "SELECT * FROM " + table + ";"
	}
	quoted := make([]string, 0, len(columns))
	for _, c := range columns {
		quoted = append(quoted, QuoteIdent(dialect, c))
	}
	return fmt.Sprintf("SELECT %s\nFROM %s;", strings.Join(quoted, ", "), table)
}

// InsertTemplateSQL builds a safe INSERT skeleton (never executed automatically).
func InsertTemplateSQL(dialect, schema, name string, columns []string) string {
	table := QuoteQualified(dialect, schema, name)
	if len(columns) == 0 {
		return "INSERT INTO " + table + " (/* columns */)\nVALUES (/* values */);"
	}
	names, values := make([]string, 0, len(columns)), make([]string, 0, len(columns))
	for i, c := range columns {
		names = append(names, QuoteIdent(dialect, c))
		values = append(values, fmt.Sprintf(":v%d", i+1))
	}
	return fmt.Sprintf("INSERT INTO %s (%s)\nVALUES (%s);", table, strings.Join(names, ", "), strings.Join(values, ", "))
}

// UpdateTemplateSQL builds an UPDATE skeleton guarded by WHERE 1 = 0.
func UpdateTemplateSQL(dialect, schema, name string, columns []string) string {
	table := QuoteQualified(dialect, schema, name)
	assign := "/* col */ = /* value */"
	if len(columns) > 0 {
		assign = QuoteIdent(dialect, columns[0]) + " = /* value */"
	}
	return fmt.Sprintf("UPDATE %s\nSET %s\nWHERE 1 = 0 /* TODO: 替换为实际更新条件 */;", table, assign)
}

// DeleteTemplateSQL builds a DELETE skeleton guarded by WHERE 1 = 0.
func DeleteTemplateSQL(dialect, schema, name string) string {
	return "DELETE FROM " + QuoteQualified(dialect, schema, name) + "\nWHERE 1 = 0 /* TODO: 替换为实际删除条件 */;"
}

// CallTemplateSQL builds a routine call skeleton.
func CallTemplateSQL(dialect, schema, name string, procedure bool) string {
	q := QuoteQualified(dialect, schema, name)
	if procedure || Normalize(dialect) == MSSQL {
		return "EXEC " + q + " /* args */;"
	}
	return "SELECT " + q + "(/* args */);"
}

// ColumnList returns comma separated quoted columns.
func ColumnList(dialect string, columns []string) string {
	out := make([]string, 0, len(columns))
	for _, c := range columns {
		out = append(out, QuoteIdent(dialect, c))
	}
	return strings.Join(out, ", ")
}
