package sqlident

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// Param 描述存储过程/函数参数。
type Param struct {
	Name    string
	Type    string
	Default string
	Output  bool
}

// SplitBatches 按方言切分脚本：MSSQL 使用独立行 GO，其余使用分号。
// 单引号字符串、-- 行注释、/* */ 块注释内的分隔符不会触发切分。
func SplitBatches(dialect, script string) []string {
	if Normalize(dialect) == MSSQL {
		return splitGO(script)
	}
	return splitSemicolon(script)
}

func splitGO(script string) []string {
	var batches []string
	var cur strings.Builder
	inSingle, inLine, inBlock := false, false, false
	for _, line := range strings.SplitAfter(script, "\n") {
		trim := strings.TrimSpace(line)
		upper := strings.ToUpper(trim)
		if !inSingle && !inBlock && upper == "GO" || (!inSingle && !inBlock && upper == "GO;") {
			body := strings.TrimSpace(cur.String())
			if body != "" {
				batches = append(batches, body)
			}
			cur.Reset()
			inLine = false
			continue
		}
		cur.WriteString(line)
		for i := 0; i < len(line); i++ {
			c := line[i]
			if inLine {
				break
			}
			if inBlock {
				if c == '*' && i+1 < len(line) && line[i+1] == '/' {
					inBlock = false
					i++
				}
				continue
			}
			if inSingle {
				if c == '\'' {
					if i+1 < len(line) && line[i+1] == '\'' {
						i++
					} else {
						inSingle = false
					}
				}
				continue
			}
			switch {
			case c == '\'':
				inSingle = true
			case c == '-' && i+1 < len(line) && line[i+1] == '-':
				inLine = true
			case c == '/' && i+1 < len(line) && line[i+1] == '*':
				inBlock = true
				i++
			}
		}
		inLine = false
	}
	if body := strings.TrimSpace(cur.String()); body != "" {
		batches = append(batches, body)
	}
	return batches
}

func splitSemicolon(script string) []string {
	var out []string
	var cur strings.Builder
	inSingle, inLine, inBlock := false, false, false
	for i := 0; i < len(script); i++ {
		c := script[i]
		if inLine {
			cur.WriteByte(c)
			if c == '\n' {
				inLine = false
			}
			continue
		}
		if inBlock {
			cur.WriteByte(c)
			if c == '*' && i+1 < len(script) && script[i+1] == '/' {
				cur.WriteByte('/')
				i++
				inBlock = false
			}
			continue
		}
		if inSingle {
			cur.WriteByte(c)
			if c == '\'' {
				if i+1 < len(script) && script[i+1] == '\'' {
					cur.WriteByte('\'')
					i++
				} else {
					inSingle = false
				}
			}
			continue
		}
		switch {
		case c == '\'':
			inSingle = true
			cur.WriteByte(c)
		case c == '-' && i+1 < len(script) && script[i+1] == '-':
			inLine = true
			cur.WriteByte(c)
		case c == '/' && i+1 < len(script) && script[i+1] == '*':
			inBlock = true
			cur.WriteByte(c)
		case c == ';':
			cur.WriteByte(c)
			if body := strings.TrimSpace(cur.String()); body != "" {
				out = append(out, body)
			}
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	if body := strings.TrimSpace(cur.String()); body != "" {
		out = append(out, body)
	}
	return out
}

// DecodeScript 自动识别 UTF-8 / UTF-8 BOM / GB18030 编码。
func DecodeScript(data []byte) (string, string) {
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		return string(data[3:]), "UTF-8 BOM"
	}
	if utf8.Valid(data) {
		return string(data), "UTF-8"
	}
	if decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(data); err == nil {
		return string(decoded), "GB18030"
	}
	return string(data), "UTF-8(替换)"
}

// NormalizeCreateAlter 把首个 CREATE 定义规范为可覆盖更新的形式。
func NormalizeCreateAlter(dialect, script string) string {
	d := Normalize(dialect)
	upper := strings.ToUpper(script)
	idx := strings.Index(upper, "CREATE")
	if idx < 0 {
		return script
	}
	rest := upper[idx:]
	for _, kw := range []string{"PROCEDURE", "PROC", "VIEW", "FUNCTION", "TRIGGER"} {
		if p := strings.Index(rest, kw); p >= 0 {
			_ = p
			if d == MSSQL {
				if strings.HasPrefix(strings.TrimLeft(rest[len("CREATE"):], " "), "OR ALTER") {
					return script
				}
				return script[:idx] + "CREATE OR ALTER" + script[idx+len("CREATE"):]
			}
			afterCreate := strings.TrimLeft(script[idx+len("CREATE"):], " \r\n\t")
			if strings.HasPrefix(strings.ToUpper(afterCreate), "OR REPLACE") {
				return script
			}
			insert := idx + len("CREATE")
			return script[:insert] + " OR REPLACE" + script[insert:]
		}
	}
	return script
}

// CallTemplate 生成带参数声明的调用骨架（MSSQL 使用 DECLARE）。
func CallTemplate(dialect, schema, name string, params []Param, procedure bool) string {
	d := Normalize(dialect)
	q := QuoteQualified(d, schema, name)
	var b strings.Builder
	fmt.Fprintf(&b, "-- 调用%s: %s\n", map[bool]string{true: "存储过程", false: "函数"}[procedure], q)
	if d == MSSQL {
		names := make([]string, 0, len(params))
		for _, p := range params {
			varName := fmt.Sprintf("@p_%s", strings.TrimPrefix(p.Name, "@"))
			decl := fmt.Sprintf("DECLARE %s %s = NULL; -- %s", varName, p.Type, p.Type)
			if p.Output {
				decl += " OUTPUT"
			}
			b.WriteString(decl + "\n")
			names = append(names, fmt.Sprintf("\t%s = %s", p.Name, varName))
		}
		b.WriteString("\n")
		if len(names) == 0 {
			fmt.Fprintf(&b, "EXEC %s;", q)
		} else {
			fmt.Fprintf(&b, "EXEC %s\n%s;", q, strings.Join(names, ",\n"))
		}
		return b.String()
	}
	args := make([]string, 0, len(params))
	for _, p := range params {
		args = append(args, "/* "+p.Name+" "+p.Type+" */ NULL")
	}
	if procedure {
		fmt.Fprintf(&b, "CALL %s(%s);", q, strings.Join(args, ", "))
	} else {
		fmt.Fprintf(&b, "SELECT %s(%s);", q, strings.Join(args, ", "))
	}
	return b.String()
}

// EscapeLiteral 转义 SQL 单引号字面量。
func EscapeLiteral(s string) string { return strings.ReplaceAll(s, "'", "''") }

// SearchSQL 全库搜索表/列/源码，最多 500 行。
func SearchSQL(dialect, keyword string, tables, columns, code, caseSensitive bool) string {
	d := Normalize(dialect)
	kw := strings.ReplaceAll(keyword, "'", "''")
	likeOp := "LIKE"
	if d == Postgres && !caseSensitive {
		likeOp = "ILIKE"
	}
	like := fmt.Sprintf("'%%%s%%'", kw)
	var parts []string
	switch d {
	case MSSQL:
		if tables {
			parts = append(parts, fmt.Sprintf(`SELECT TOP (500) 'TABLE' AS kind, s.name+'.'+o.name AS qualified, o.name AS name, CAST(NULL AS nvarchar(200)) AS detail,
       DB_NAME() AS database_name, s.name AS schema_name, o.name AS object_name,
       CAST(NULL AS nvarchar(200)) AS parent_name, o.object_id AS object_id
FROM sys.objects o JOIN sys.schemas s ON s.schema_id=o.schema_id WHERE o.type IN ('U','V') AND o.name LIKE N%s`, like))
		}
		if columns {
			parts = append(parts, fmt.Sprintf(`SELECT TOP (500) 'COLUMN', s.name+'.'+o.name+'.'+c.name, c.name, ty.name,
       DB_NAME(), s.name, o.name, o.name, o.object_id
FROM sys.columns c JOIN sys.objects o ON o.object_id=c.object_id JOIN sys.schemas s ON s.schema_id=o.schema_id JOIN sys.types ty ON ty.user_type_id=c.user_type_id WHERE c.name LIKE N%s`, like))
		}
		if code {
			parts = append(parts, fmt.Sprintf(`SELECT TOP (500) 'CODE', s.name+'.'+o.name, o.name, o.type_desc,
       DB_NAME(), s.name, o.name, NULL, o.object_id
FROM sys.sql_modules m JOIN sys.objects o ON o.object_id=m.object_id JOIN sys.schemas s ON s.schema_id=o.schema_id WHERE m.definition LIKE N%s`, like))
		}
		if len(parts) == 0 {
			return ""
		}
		return strings.Join(parts, "\nUNION ALL\n") + ";"
	case MySQL:
		if tables {
			parts = append(parts, fmt.Sprintf("SELECT 'TABLE', CONCAT(table_schema,'.',table_name), table_name, table_type FROM information_schema.TABLES WHERE table_name %s %s", likeOp, like))
		}
		if columns {
			parts = append(parts, fmt.Sprintf("SELECT 'COLUMN', CONCAT(table_schema,'.',table_name,'.',column_name), column_name, data_type FROM information_schema.COLUMNS WHERE column_name %s %s", likeOp, like))
		}
		if code {
			parts = append(parts, fmt.Sprintf("SELECT 'ROUTINE', CONCAT(routine_schema,'.',routine_name), routine_name, routine_type FROM information_schema.ROUTINES WHERE routine_definition %s %s", likeOp, like))
		}
		if len(parts) == 0 {
			return ""
		}
		return strings.Join(parts, "\nUNION ALL\n") + " LIMIT 500;"
	case Oracle:
		if tables {
			parts = append(parts, fmt.Sprintf("SELECT 'TABLE', owner||'.'||table_name, table_name, 'TABLE' FROM all_tables WHERE table_name LIKE %s", like))
		}
		if columns {
			parts = append(parts, fmt.Sprintf("SELECT 'COLUMN', owner||'.'||table_name||'.'||column_name, column_name, data_type FROM all_tab_columns WHERE column_name LIKE %s", like))
		}
		if code {
			parts = append(parts, fmt.Sprintf("SELECT 'CODE', owner||'.'||name, name, type FROM all_source WHERE text LIKE %s", like))
		}
		if len(parts) == 0 {
			return ""
		}
		return "SELECT * FROM (" + strings.Join(parts, " UNION ALL ") + ") WHERE ROWNUM <= 500;"
	default: // PostgreSQL
		if tables {
			parts = append(parts, fmt.Sprintf("SELECT 'TABLE', table_schema||'.'||table_name, table_name, table_type, current_database(), table_schema, table_name, NULL::text, NULL::oid FROM information_schema.tables WHERE table_name %s %s", likeOp, like))
		}
		if columns {
			parts = append(parts, fmt.Sprintf("SELECT 'COLUMN', table_schema||'.'||table_name||'.'||column_name, column_name, data_type, current_database(), table_schema, table_name, table_name, NULL::oid FROM information_schema.columns WHERE column_name %s %s", likeOp, like))
		}
		if code {
			parts = append(parts, fmt.Sprintf("SELECT 'CODE', n.nspname||'.'||p.proname, p.proname, 'FUNCTION', current_database(), n.nspname, p.proname, NULL::text, p.oid FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE p.prosrc %s %s", likeOp, like))
			parts = append(parts, fmt.Sprintf("SELECT 'CODE', schemaname||'.'||viewname, viewname, 'VIEW', current_database(), schemaname, viewname, NULL::text, NULL::oid FROM pg_views WHERE definition %s %s", likeOp, like))
		}
		if len(parts) == 0 {
			return ""
		}
		return strings.Join(parts, "\nUNION ALL\n") + "\nLIMIT 500;"
	}
}

// DependencySQL 查询对象依赖（direction: referenced_by / depends_on）。
func DependencySQL(dialect, schema, name string, referencedBy bool) string {
	d := Normalize(dialect)
	qualified := EscapeLiteral(name)
	switch d {
	case MSSQL:
		if referencedBy {
			return fmt.Sprintf(`SELECT DISTINCT OBJECT_SCHEMA_NAME(d.referencing_id) AS schema_name, OBJECT_NAME(d.referencing_id) AS object_name, o.type_desc AS object_type
FROM sys.sql_expression_dependencies d JOIN sys.objects o ON o.object_id=d.referencing_id
WHERE d.referenced_entity_name=N'%s';`, qualified)
		}
		return fmt.Sprintf(`SELECT DISTINCT d.referenced_schema_name AS schema_name, d.referenced_entity_name AS object_name, 'OBJECT' AS object_type
FROM sys.sql_expression_dependencies d WHERE OBJECT_NAME(d.referencing_id)=N'%s';`, qualified)
	case MySQL:
		if referencedBy {
			return fmt.Sprintf("SELECT table_schema AS schema_name, table_name AS object_name, constraint_name AS object_type FROM information_schema.referential_constraints WHERE referenced_table_name='%s';", qualified)
		}
		return fmt.Sprintf("SELECT table_schema AS schema_name, table_name AS object_name, constraint_name AS object_type FROM information_schema.key_column_usage WHERE referenced_table_name='%s';", qualified)
	case Oracle:
		if referencedBy {
			return fmt.Sprintf("SELECT owner AS schema_name, name AS object_name, type AS object_type FROM all_dependencies WHERE referenced_name='%s';", qualified)
		}
		return fmt.Sprintf("SELECT referenced_owner AS schema_name, referenced_name AS object_name, referenced_type AS object_type FROM all_dependencies WHERE name='%s';", qualified)
	default:
		if referencedBy {
			return fmt.Sprintf(`SELECT DISTINCT n.nspname AS schema_name, c.relname AS object_name, c.relkind::text AS object_type
FROM pg_depend d JOIN pg_class c ON c.oid=d.objid JOIN pg_namespace n ON n.oid=c.relnamespace
JOIN pg_class t ON t.oid=d.refobjid WHERE t.relname='%s';`, qualified)
		}
		return fmt.Sprintf(`SELECT DISTINCT n.nspname AS schema_name, t.relname AS object_name, t.relkind::text AS object_type
FROM pg_depend d JOIN pg_class c ON c.oid=d.objid JOIN pg_namespace n ON n.oid=c.relnamespace
JOIN pg_class t ON t.oid=d.refobjid WHERE c.relname='%s';`, qualified)
	}
}

// ServerStatusSQL 返回版本/运行时长/连接数等监控查询。
func ServerStatusSQL(dialect string) string {
	switch Normalize(dialect) {
	case MSSQL:
		return `SELECT @@VERSION AS version, cpu_count,
       CAST(physical_memory_kb/1024.0/1024 AS DECIMAL(10,2)) AS memory_gb,
       sqlserver_start_time,
       DATEDIFF(MINUTE, sqlserver_start_time, GETDATE()) AS uptime_minutes,
       (SELECT COUNT(*) FROM sys.dm_exec_sessions WHERE is_user_process=1) AS user_sessions
FROM sys.dm_os_sys_info;`
	case MySQL:
		return `SELECT VERSION() AS version, @@uptime AS uptime_seconds,
       (SELECT COUNT(*) FROM information_schema.PROCESSLIST) AS sessions;`
	case Oracle:
		return `SELECT banner AS version, startup_time,
       ROUND((SYSDATE-startup_time)*24*60) AS uptime_minutes,
       (SELECT COUNT(*) FROM v$session WHERE type='USER') AS sessions
FROM v$instance;`
	default:
		return `SELECT version() AS version,
       pg_size_pretty(pg_database_size(current_database())) AS db_size,
       EXTRACT(EPOCH FROM (now()-pg_postmaster_start_time()))/60 AS uptime_minutes,
       (SELECT count(*) FROM pg_stat_activity WHERE state <> 'idle') AS active_sessions;`
	}
}

// SessionListSQL 返回活跃会话/锁与阻塞关系。
func SessionListSQL(dialect string) string {
	switch Normalize(dialect) {
	case MSSQL:
		return `-- 终止阻塞会话: KILL <session_id>;（请确认后手动执行）
SELECT TOP (200) s.session_id, r.blocking_session_id, s.status, r.wait_type, r.wait_time AS wait_time_ms,
       DB_NAME(r.database_id) AS database_name, s.login_name, s.host_name, s.program_name,
       SUBSTRING(t.text, (r.statement_start_offset/2)+1, 4000) AS running_sql
FROM sys.dm_exec_sessions s
LEFT JOIN sys.dm_exec_requests r ON r.session_id = s.session_id
OUTER APPLY sys.dm_exec_sql_text(r.sql_handle) t
WHERE s.is_user_process = 1
ORDER BY CASE WHEN r.blocking_session_id > 0 THEN 0 ELSE 1 END, r.wait_time DESC;`
	case MySQL:
		return "SELECT id, user, host, db, command, time, state, info FROM information_schema.PROCESSLIST ORDER BY time DESC;"
	case Oracle:
		return `SELECT s.sid, s.serial#, s.status, s.username, s.program, s.blocking_session, s.sql_id, q.sql_text
FROM v$session s LEFT JOIN v$sql q ON q.sql_id=s.sql_id WHERE s.type='USER' ORDER BY s.status;`
	default:
		return `SELECT pid, pg_blocking_pids(pid) AS blocking_pids, state, wait_event_type, wait_event,
       now()-query_start AS duration, datname, application_name, client_addr, query
FROM pg_stat_activity WHERE state <> 'idle' ORDER BY cardinality(pg_blocking_pids(pid)) DESC, query_start;`
	}
}

// TableSpaceSQL 返回表空间与行数排行。
func TableSpaceSQL(dialect string) string {
	switch Normalize(dialect) {
	case MSSQL:
		return `SELECT TOP (100) s.name AS schema_name, t.name AS table_name, SUM(p.rows) AS row_count,
       CAST(SUM(a.total_pages)*8.0/1024 AS DECIMAL(12,2)) AS total_mb,
       CAST(SUM(CASE WHEN i.index_id IN (0,1) THEN a.total_pages ELSE 0 END)*8.0/1024 AS DECIMAL(12,2)) AS data_mb,
       CAST(SUM(CASE WHEN i.index_id > 1 THEN a.total_pages ELSE 0 END)*8.0/1024 AS DECIMAL(12,2)) AS index_mb,
       CAST(SUM(a.used_pages)*8.0/1024 AS DECIMAL(12,2)) AS used_mb,
       CAST(SUM(a.total_pages-a.used_pages)*8.0/1024 AS DECIMAL(12,2)) AS unused_mb
FROM sys.tables t
JOIN sys.schemas s ON s.schema_id=t.schema_id
JOIN sys.indexes i ON i.object_id=t.object_id
JOIN sys.partitions p ON p.object_id=t.object_id AND p.index_id=i.index_id
JOIN sys.allocation_units a ON a.container_id=p.partition_id
GROUP BY s.name, t.name ORDER BY total_mb DESC;`
	case MySQL:
		return `SELECT table_schema, table_name, table_rows AS row_count,
       ROUND((data_length+index_length)/1024/1024,2) AS total_mb
FROM information_schema.TABLES ORDER BY total_mb DESC LIMIT 100;`
	case Oracle:
		return `SELECT * FROM (SELECT owner AS schema_name, table_name, num_rows AS row_count, blocks*8/1024 AS total_mb
FROM all_tables ORDER BY total_mb DESC) WHERE ROWNUM <= 100;`
	default:
		return `SELECT schemaname AS schema_name, relname AS table_name, n_live_tup AS row_count,
       pg_size_pretty(pg_total_relation_size(relid)) AS total_size,
       ROUND(pg_total_relation_size(relid)/1024.0/1024,2) AS total_mb,
       ROUND(pg_table_size(relid)/1024.0/1024,2) AS data_mb,
       ROUND(pg_indexes_size(relid)/1024.0/1024,2) AS index_mb
FROM pg_stat_user_tables ORDER BY pg_total_relation_size(relid) DESC LIMIT 100;`
	}
}

// DictionaryColumn 数据字典列。
type DictionaryColumn struct {
	Table, Column, Type, Nullable, Default, Comment string
}

// FormatDictionaryCSV 输出 Excel 友好 CSV（带 UTF-8 BOM）。
func FormatDictionaryCSV(rows []DictionaryColumn) string {
	var b strings.Builder
	b.WriteString("\ufeff表名,列名,类型,可空,默认值,注释\r\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "%s,%s,%s,%s,%s,%s\r\n", csvCell(r.Table), csvCell(r.Column), csvCell(r.Type), csvCell(r.Nullable), csvCell(r.Default), csvCell(r.Comment))
	}
	return b.String()
}

// FormatDictionaryMarkdown 输出 Markdown 表格。
func FormatDictionaryMarkdown(rows []DictionaryColumn) string {
	var b strings.Builder
	b.WriteString("| 表名 | 列名 | 类型 | 可空 | 默认值 | 注释 |\n|---|---|---|---|---|---|\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n", mdCell(r.Table), mdCell(r.Column), mdCell(r.Type), mdCell(r.Nullable), mdCell(r.Default), mdCell(r.Comment))
	}
	return b.String()
}

func csvCell(s string) string {
	s = strings.ReplaceAll(s, `"`, `""`)
	if strings.ContainsAny(s, ",\"\r\n") {
		return `"` + s + `"`
	}
	return s
}

func mdCell(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ") }

// ParameterSQL 查询存储过程/函数参数元数据。
func ParameterSQL(dialect, schema, name string) string {
	s, n := EscapeLiteral(schema), EscapeLiteral(name)
	switch Normalize(dialect) {
	case MSSQL:
		return fmt.Sprintf(`SELECT p.name AS parameter_name, TYPE_NAME(p.user_type_id) AS data_type, p.is_output
FROM sys.parameters p WHERE p.object_id = OBJECT_ID(N'%s.%s') ORDER BY p.parameter_id;`, s, n)
	case MySQL:
		return fmt.Sprintf(`SELECT parameter_name, data_type, parameter_mode FROM information_schema.PARAMETERS
WHERE specific_schema = '%s' AND specific_name = '%s' ORDER BY ordinal_position;`, s, n)
	case Oracle:
		return fmt.Sprintf(`SELECT argument_name AS parameter_name, data_type, in_out FROM all_arguments
WHERE owner = '%s' AND object_name = '%s' AND argument_name IS NOT NULL ORDER BY position;`, s, n)
	default:
		return fmt.Sprintf(`SELECT COALESCE(p.parameter_name, 'arg' || p.ordinal_position) AS parameter_name,
       p.data_type, p.parameter_mode
FROM information_schema.parameters p
WHERE p.specific_schema = '%s' AND p.specific_name LIKE '%s%%'
ORDER BY p.ordinal_position;`, s, n)
	}
}

// DictionarySQL 一次性拉取库/架构下的数据字典。
func DictionarySQL(dialect, schema string) string {
	s := EscapeLiteral(schema)
	switch Normalize(dialect) {
	case MSSQL:
		filter := ""
		if s != "" {
			filter = fmt.Sprintf(" AND sch.name = N'%s'", s)
		}
		return fmt.Sprintf(`SELECT sch.name AS table_schema, t.name AS table_name, c.name AS column_name,
       ty.name AS data_type, CASE WHEN c.is_nullable=1 THEN 'YES' ELSE 'NO' END AS is_nullable,
       COALESCE(CAST(dc.definition AS nvarchar(4000)), '') AS column_default,
       COALESCE(CAST(ep.value AS nvarchar(4000)), '') AS comment
FROM sys.columns c
JOIN sys.tables t ON t.object_id = c.object_id
JOIN sys.schemas sch ON sch.schema_id = t.schema_id
JOIN sys.types ty ON ty.user_type_id = c.user_type_id
LEFT JOIN sys.default_constraints dc ON dc.object_id = c.default_object_id
LEFT JOIN sys.extended_properties ep ON ep.major_id = c.object_id AND ep.minor_id = c.column_id AND ep.class = 1 AND ep.name = N'MS_Description'
WHERE 1=1%s ORDER BY sch.name, t.name, c.column_id;`, filter)
	case MySQL:
		filter := ""
		if s != "" {
			filter = fmt.Sprintf(" AND table_schema = '%s'", s)
		}
		return fmt.Sprintf(`SELECT table_schema, table_name, column_name, data_type, is_nullable,
       COALESCE(column_default, ''), COALESCE(column_comment, '')
FROM information_schema.COLUMNS WHERE 1=1%s ORDER BY table_schema, table_name, ordinal_position;`, filter)
	case Oracle:
		filter := ""
		if s != "" {
			filter = fmt.Sprintf(" AND c.owner = '%s'", s)
		}
		return fmt.Sprintf(`SELECT c.owner, c.table_name, c.column_name, c.data_type, c.nullable,
       COALESCE(c.data_default, ''), COALESCE(cc.comments, '')
FROM all_tab_columns c LEFT JOIN all_col_comments cc ON cc.owner=c.owner AND cc.table_name=c.table_name AND cc.column_name=c.column_name
WHERE 1=1%s ORDER BY c.owner, c.table_name, c.column_id;`, filter)
	default:
		filter := ""
		if s != "" {
			filter = fmt.Sprintf(" AND c.table_schema = '%s'", s)
		}
		return fmt.Sprintf(`SELECT c.table_schema, c.table_name, c.column_name, c.data_type, c.is_nullable,
       COALESCE(c.column_default, ''),
       COALESCE(pgd.description, '')
FROM information_schema.columns c
LEFT JOIN pg_catalog.pg_statio_all_tables st ON st.schemaname=c.table_schema AND st.relname=c.table_name
LEFT JOIN pg_catalog.pg_description pgd ON pgd.objoid=st.relid AND pgd.objsubid=c.ordinal_position
WHERE 1=1%s ORDER BY c.table_schema, c.table_name, c.ordinal_position;`, filter)
	}
}
