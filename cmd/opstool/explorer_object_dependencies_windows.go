package main

import (
	"encoding/hex"
	"fmt"
	"strings"

	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

func explorerObjectDependencies(dialect string, e browse.ExplorerEntry) (in, out, note string) {
	switch dialect {
	case sqlident.MSSQL:
		q := sqlident.EscapeLiteral(sqlident.QuoteQualified(dialect, e.Schema, e.Name))
		id := fmt.Sprintf("OBJECT_ID(N'%s')", q)
		if e.OID != 0 {
			id = fmt.Sprintf("(SELECT object_id FROM sys.objects WHERE object_id=%d AND object_id=%s)", e.OID, id)
		}
		return `SELECT DISTINCT OBJECT_SCHEMA_NAME(d.referencing_id) AS schema_name,o.name AS object_name,o.type_desc AS object_type
			FROM sys.sql_expression_dependencies d JOIN sys.objects o ON o.object_id=d.referencing_id WHERE d.referenced_id=` + id,
			`SELECT DISTINCT COALESCE(d.referenced_schema_name,OBJECT_SCHEMA_NAME(d.referenced_id)) AS schema_name,
			d.referenced_entity_name AS object_name,COALESCE(o.type_desc,'OBJECT') AS object_type
			FROM sys.sql_expression_dependencies d LEFT JOIN sys.objects o ON o.object_id=d.referenced_id WHERE d.referencing_id=` + id, ""
	case sqlident.Postgres:
		return postgresObjectDependencies(e)
	case sqlident.Oracle:
		schema, name := sqlident.EscapeLiteral(e.Schema), sqlident.EscapeLiteral(e.Name)
		kind := strings.ToUpper(string(e.Kind))
		if e.RelationKind == browse.ObjectMaterializedView {
			kind = "MATERIALIZED VIEW"
		}
		return fmt.Sprintf("SELECT DISTINCT owner AS schema_name,name AS object_name,type AS object_type FROM all_dependencies WHERE referenced_owner='%s' AND referenced_name='%s' AND referenced_type='%s'", schema, name, kind),
			fmt.Sprintf("SELECT DISTINCT referenced_owner AS schema_name,referenced_name AS object_name,referenced_type AS object_type FROM all_dependencies WHERE owner='%s' AND name='%s' AND type='%s'", schema, name, kind), ""
	case sqlident.MySQL:
		encode := func(s string) string { return "CONVERT(0x" + hex.EncodeToString([]byte(s)) + " USING utf8mb4)" }
		schema, name := encode(e.Schema), encode(e.Name)
		switch e.Kind {
		case browse.ExplorerFunction:
			return `SELECT ROUTINE_SCHEMA AS schema_name,ROUTINE_NAME AS object_name,ROUTINE_TYPE AS object_type
				FROM information_schema.ROUTINES WHERE ROUTINE_DEFINITION IS NOT NULL AND LOCATE(LOWER(` + name + `),LOWER(ROUTINE_DEFINITION))>0
				AND NOT (ROUTINE_SCHEMA=` + schema + ` AND ROUTINE_NAME=` + name + `)`, "", "按可见例程正文查找潜在调用方，动态 SQL 和外部调用不在目录中。"
		case browse.ExplorerTrigger:
			return "", `SELECT EVENT_OBJECT_SCHEMA AS schema_name,EVENT_OBJECT_TABLE AS object_name,'TABLE' AS object_type
				FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA=` + schema + " AND TRIGGER_NAME=" + name, ""
		case browse.ExplorerTable, browse.ExplorerView:
			in = `SELECT DISTINCT view_schema AS schema_name,view_name AS object_name,'VIEW' AS object_type
				FROM information_schema.VIEW_TABLE_USAGE WHERE table_schema=` + schema + " AND table_name=" + name
			if e.Kind == browse.ExplorerView {
				out = `SELECT DISTINCT table_schema AS schema_name,table_name AS object_name,'RELATION' AS object_type
					FROM information_schema.VIEW_TABLE_USAGE WHERE view_schema=` + schema + " AND view_name=" + name
			} else {
				in += ` UNION SELECT DISTINCT TRIGGER_SCHEMA,TRIGGER_NAME,'TRIGGER' FROM information_schema.TRIGGERS
					WHERE EVENT_OBJECT_SCHEMA=` + schema + " AND EVENT_OBJECT_TABLE=" + name
				out = `SELECT DISTINCT REFERENCED_TABLE_SCHEMA AS schema_name,REFERENCED_TABLE_NAME AS object_name,'FOREIGN KEY' AS object_type
					FROM information_schema.KEY_COLUMN_USAGE WHERE TABLE_SCHEMA=` + schema + " AND TABLE_NAME=" + name + " AND REFERENCED_TABLE_NAME IS NOT NULL"
			}
			return in, out, ""
		}
	}
	return "", "", ""
}

func postgresObjectDependencies(e browse.ExplorerEntry) (string, string, string) {
	class := "pg_class"
	switch e.Kind {
	case browse.ExplorerFunction:
		class = "pg_proc"
	case browse.ExplorerTrigger:
		class = "pg_trigger"
	}
	id := fmt.Sprint(e.OID)
	regclass := "'pg_catalog." + class + "'::regclass"
	// View edges are attached to the rewrite rule. Show the view owning the
	// rule instead of the implementation name _RETURN.
	in := `SELECT DISTINCT COALESCE(vn.nspname,i.schema) AS schema_name,
		COALESCE(v.relname,i.name,i.identity) AS object_name,
		CASE WHEN v.oid IS NOT NULL THEN 'VIEW' ELSE i.type END AS object_type
		FROM pg_catalog.pg_depend d
		LEFT JOIN pg_catalog.pg_rewrite r ON d.classid='pg_catalog.pg_rewrite'::regclass AND r.oid=d.objid
		LEFT JOIN pg_catalog.pg_class v ON v.oid=r.ev_class
		LEFT JOIN pg_catalog.pg_namespace vn ON vn.oid=v.relnamespace
		CROSS JOIN LATERAL pg_catalog.pg_identify_object(d.classid,d.objid,d.objsubid) i
		WHERE d.refclassid=` + regclass + " AND d.refobjid=" + id
	from := "(d.classid=" + regclass + " AND d.objid=" + id + ")"
	if class == "pg_class" {
		in += " AND COALESCE(v.oid,0)<>" + id
	}
	if e.Kind == browse.ExplorerView {
		from += " OR (d.classid='pg_catalog.pg_rewrite'::regclass AND d.objid IN (SELECT oid FROM pg_catalog.pg_rewrite WHERE ev_class=" + id + "))"
	}
	out := `SELECT DISTINCT COALESCE(rn.nspname,i.schema) AS schema_name,
		COALESCE(rel.relname,i.name,i.identity) AS object_name,
		CASE rel.relkind WHEN 'r' THEN 'TABLE' WHEN 'p' THEN 'PARTITIONED TABLE'
		  WHEN 'v' THEN 'VIEW' WHEN 'm' THEN 'MATERIALIZED VIEW' ELSE i.type END AS object_type
		FROM pg_catalog.pg_depend d
		LEFT JOIN pg_catalog.pg_class rel ON d.refclassid='pg_catalog.pg_class'::regclass AND rel.oid=d.refobjid
		LEFT JOIN pg_catalog.pg_namespace rn ON rn.oid=rel.relnamespace
		CROSS JOIN LATERAL pg_catalog.pg_identify_object(d.refclassid,d.refobjid,d.refobjsubid) i
		WHERE (` + from + ") AND NOT (d.refclassid=" + regclass + " AND d.refobjid=" + id + ")"
	return in, out, "结果来自 PostgreSQL 目录，动态 SQL 和文本函数体中的引用可能无法追踪。"
}
