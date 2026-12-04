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

// ProbeSQL returns a minimal dialect-safe liveness query.
func ProbeSQL(dialect string) string {
	if Normalize(dialect) == Oracle {
		return "SELECT 1 FROM DUAL"
	}
	return "SELECT 1"
}

// PreviewSQL builds a read-only first-N-rows query.
// PreviewSQL 生成"预览前 N 行"SQL，按方言选择分页语法。
//
// Oracle 兼容性：12c 及以上才支持的 OFFSET/FETCH 分页子句在常见的
// Oracle 11g 上会直接抛 ORA-00933。这里统一改用 ROWNUM 包裹写法，
// 覆盖 Oracle 11g ~ 23ai 全版本：
//
//	SELECT * FROM (SELECT * FROM "SCHEMA"."TABLE") WHERE ROWNUM <= n
//
// 且 Oracle 分支不带末尾分号——go-ora 直接下发 `...;` 会触发 ORA-00911。
func PreviewSQL(dialect, schema, name string, limit int) string {
	if limit <= 0 {
		limit = 100
	}
	table := QuoteQualified(dialect, schema, name)
	switch Normalize(dialect) {
	case MSSQL:
		return fmt.Sprintf("SELECT TOP (%d) * FROM %s;", limit, table)
	case Oracle:
		return fmt.Sprintf("SELECT * FROM (SELECT * FROM %s) WHERE ROWNUM <= %d", table, limit)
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
	if Normalize(dialect) == Oracle {
		return fmt.Sprintf("SELECT * FROM (SELECT %s, COUNT(1) AS cnt FROM %s GROUP BY %s ORDER BY cnt DESC) WHERE ROWNUM <= %d;", col, table, col, limit)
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
	switch Normalize(dialect) {
	case MSSQL:
		return "EXEC " + q + " /* args */;"
	case MySQL:
		if procedure {
			return "CALL " + q + "(/* args */);"
		}
		return "SELECT " + q + "(/* args */);"
	case Oracle:
		if procedure {
			return "BEGIN " + q + "(/* args */); END;"
		}
		return "SELECT " + q + "(/* args */) FROM DUAL;"
	}
	if procedure {
		return "CALL " + q + "(/* args */);"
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

// RenameSQL 生成重命名对象的语句（表）。
func RenameSQL(dialect, schema, oldName, newName string) string {
	switch Normalize(dialect) {
	case MSSQL:
		oldQ := escapeSingle(schema) + "." + escapeSingle(oldName)
		return fmt.Sprintf("EXEC sp_rename N'%s', N'%s', N'OBJECT';", oldQ, escapeSingle(newName))
	case MySQL:
		return fmt.Sprintf("RENAME TABLE %s TO %s;", QuoteQualified(dialect, schema, oldName),
			QuoteQualified(dialect, schema, newName))
	default:
		return fmt.Sprintf("ALTER TABLE %s RENAME TO %s;", QuoteQualified(dialect, schema, oldName), QuoteIdent(dialect, newName))
	}
}

// CloneTableSQL 生成复制/备份表语句（withData 决定是否复制数据）。
func CloneTableSQL(dialect, schema, source, target string, withData bool) []string {
	d := Normalize(dialect)
	src := QuoteQualified(d, schema, source)
	dst := QuoteQualified(d, schema, target)
	switch d {
	case MSSQL:
		if withData {
			return []string{fmt.Sprintf("SELECT * INTO %s FROM %s;", dst, src)}
		}
		return []string{fmt.Sprintf("SELECT TOP (0) * INTO %s FROM %s;", dst, src)}
	case MySQL:
		base := fmt.Sprintf("CREATE TABLE %s LIKE %s;", dst, src)
		if withData {
			return []string{base, fmt.Sprintf("INSERT INTO %s SELECT * FROM %s;", dst, src)}
		}
		return []string{base}
	case Oracle:
		if withData {
			return []string{fmt.Sprintf("CREATE TABLE %s AS SELECT * FROM %s;", dst, src)}
		}
		return []string{fmt.Sprintf("CREATE TABLE %s AS SELECT * FROM %s WHERE 1 = 0;", dst, src)}
	default: // PostgreSQL
		if withData {
			return []string{fmt.Sprintf("CREATE TABLE %s AS TABLE %s;", dst, src)}
		}
		return []string{fmt.Sprintf("CREATE TABLE %s (LIKE %s INCLUDING ALL);", dst, src)}
	}
}

// TruncateSQL 生成清空表语句。
func TruncateSQL(dialect, schema, name string) string {
	return "TRUNCATE TABLE " + QuoteQualified(dialect, schema, name) + ";"
}

// DropSQL 生成删除对象语句；kind 取 table/view/procedure/function。
func DropSQL(dialect, kind, schema, name string) string {
	objectKind := "TABLE"
	switch strings.ToLower(kind) {
	case "view":
		objectKind = "VIEW"
	case "procedure":
		objectKind = "PROCEDURE"
	case "function":
		objectKind = "FUNCTION"
	}
	return "DROP " + objectKind + " " + QuoteQualified(dialect, schema, name) + ";"
}

// CreateDatabaseSQL 生成建库语句。
func CreateDatabaseSQL(dialect, name string) string {
	return "CREATE DATABASE " + QuoteIdent(dialect, name) + ";"
}

// CreateTableTemplateSQL 生成建表骨架。
func CreateTableTemplateSQL(dialect, schema, name string) string {
	q := QuoteQualified(dialect, schema, name)
	id := QuoteIdent(dialect, "id")
	switch Normalize(dialect) {
	case MSSQL:
		return fmt.Sprintf("CREATE TABLE %s (\n  %s BIGINT IDENTITY(1,1) NOT NULL PRIMARY KEY,\n  %s NVARCHAR(200) NOT NULL DEFAULT N'',\n  %s DATETIME2 NOT NULL DEFAULT SYSUTCDATETIME()\n);", q, id, QuoteIdent(dialect, "name"), QuoteIdent(dialect, "created_at"))
	case MySQL:
		return fmt.Sprintf("CREATE TABLE %s (\n  %s BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,\n  %s VARCHAR(200) NOT NULL DEFAULT '',\n  %s DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP\n);", q, id, QuoteIdent(dialect, "name"), QuoteIdent(dialect, "created_at"))
	case Oracle:
		return fmt.Sprintf("CREATE TABLE %s (\n  %s NUMBER PRIMARY KEY,\n  %s VARCHAR2(200) NOT NULL,\n  %s TIMESTAMP DEFAULT SYSTIMESTAMP NOT NULL\n);", q, id, QuoteIdent(dialect, "name"), QuoteIdent(dialect, "created_at"))
	default:
		return fmt.Sprintf("CREATE TABLE %s (\n  %s BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY,\n  %s VARCHAR(200) NOT NULL DEFAULT '',\n  %s TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP\n);", q, id, QuoteIdent(dialect, "name"), QuoteIdent(dialect, "created_at"))
	}
}

// CreateViewTemplateSQL 生成视图骨架。
func CreateViewTemplateSQL(dialect, schema, name, table string, columns []string) string {
	cols := ColumnList(dialect, columns)
	if cols == "" {
		cols = "*"
	}
	prefix := "CREATE VIEW "
	if Normalize(dialect) == Oracle {
		prefix = "CREATE OR REPLACE VIEW "
	}
	return fmt.Sprintf("%s%s AS\nSELECT %s\nFROM %s;", prefix, QuoteQualified(dialect, schema, name), cols, QuoteQualified(dialect, schema, table))
}

// CreateRoutineTemplateSQL 生成函数/存储过程骨架。
func CreateRoutineTemplateSQL(dialect, kind, schema, name string) string {
	q := QuoteQualified(dialect, schema, name)
	if strings.EqualFold(kind, "procedure") {
		switch Normalize(dialect) {
		case MSSQL:
			return fmt.Sprintf("CREATE PROCEDURE %s\nAS\nBEGIN\n  SET NOCOUNT ON;\n  -- TODO: 编写过程体\nEND;", q)
		case MySQL:
			return fmt.Sprintf("CREATE PROCEDURE %s()\nBEGIN\n  -- TODO: 编写过程体\nEND;", q)
		case Oracle:
			return fmt.Sprintf("CREATE OR REPLACE PROCEDURE %s AS\nBEGIN\n  NULL; -- TODO: 编写过程体\nEND;\n/", q)
		default:
			return fmt.Sprintf("CREATE OR REPLACE PROCEDURE %s()\nLANGUAGE plpgsql\nAS $$\nBEGIN\n  -- TODO: 编写过程体\nEND;\n$$;", q)
		}
	}
	switch Normalize(dialect) {
	case MSSQL:
		return fmt.Sprintf("CREATE FUNCTION %s()\nRETURNS INT\nAS\nBEGIN\n  RETURN 0;\nEND;", q)
	case MySQL:
		return fmt.Sprintf("CREATE FUNCTION %s()\nRETURNS INT\nDETERMINISTIC\nBEGIN\n  RETURN 0;\nEND;", q)
	case Oracle:
		return fmt.Sprintf("CREATE OR REPLACE FUNCTION %s RETURN NUMBER AS\nBEGIN\n  RETURN 0;\nEND;\n/", q)
	default:
		return fmt.Sprintf("CREATE OR REPLACE FUNCTION %s()\nRETURNS INT\nLANGUAGE plpgsql\nAS $$\nBEGIN\n  RETURN 0;\nEND;\n$$;", q)
	}
}

// CreateSequenceTemplateSQL 生成序列骨架；MySQL 没有序列对象，返回空串。
func CreateSequenceTemplateSQL(dialect, schema, name string) string {
	q := QuoteQualified(dialect, schema, name)
	switch Normalize(dialect) {
	case MySQL:
		return ""
	case MSSQL:
		return fmt.Sprintf("CREATE SEQUENCE %s\n  AS BIGINT\n  START WITH 1\n  INCREMENT BY 1;", q)
	case Oracle:
		return fmt.Sprintf("CREATE SEQUENCE %s\n  START WITH 1\n  INCREMENT BY 1\n  NOCACHE;\n/", q)
	default:
		return fmt.Sprintf("CREATE SEQUENCE %s\n  AS BIGINT\n  START WITH 1\n  INCREMENT BY 1\n  NO CYCLE;", q)
	}
}

// CreateSynonymTemplateSQL 生成同义词骨架；仅 SQL Server/Oracle 支持。
func CreateSynonymTemplateSQL(dialect, schema, name, target string) string {
	q := QuoteQualified(dialect, schema, name)
	switch Normalize(dialect) {
	case MSSQL:
		return fmt.Sprintf("CREATE SYNONYM %s FOR %s;", q, target)
	case Oracle:
		return fmt.Sprintf("CREATE OR REPLACE SYNONYM %s FOR %s;\n/", q, target)
	default:
		return ""
	}
}

// CreateTriggerTemplateSQL 生成触发器骨架；parent 为关联表或视图。
func CreateTriggerTemplateSQL(dialect, schema, name, parentSchema, parent string) string {
	q := QuoteQualified(dialect, schema, name)
	parentQ := QuoteQualified(dialect, parentSchema, parent)
	switch Normalize(dialect) {
	case MSSQL:
		return fmt.Sprintf("CREATE TRIGGER %s ON %s\nAFTER INSERT\nAS\nBEGIN\n  SET NOCOUNT ON;\n  -- TODO: 编写触发器主体\nEND;", q, parentQ)
	case MySQL:
		return fmt.Sprintf("CREATE TRIGGER %s BEFORE INSERT ON %s\nFOR EACH ROW\n  SET @opstool_todo = 1;", q, parentQ)
	case Oracle:
		return fmt.Sprintf("CREATE OR REPLACE TRIGGER %s\nBEFORE INSERT ON %s\nFOR EACH ROW\nBEGIN\n  NULL; -- TODO: 编写触发器主体（Oracle 11g 兼容）\nEND;\n/", q, parentQ)
	default:
		fn := QuoteQualified(dialect, schema, name+"_fn")
		return fmt.Sprintf("CREATE OR REPLACE FUNCTION %s() RETURNS trigger\nLANGUAGE plpgsql\nAS $$\nBEGIN\n  -- TODO: 编写触发器主体\n  RETURN NEW;\nEND;\n$$;\n\nCREATE TRIGGER %s\nBEFORE INSERT ON %s\nFOR EACH ROW\nEXECUTE FUNCTION %s();", fn, q, parentQ, fn)
	}
}

func escapeSingle(s string) string { return strings.ReplaceAll(s, "'", "''") }
