package main

import (
	"encoding/hex"
	"fmt"

	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

func procedureDependencyQueries(dialect string, e browse.ExplorerEntry) (in, out string) {
	schema, name := sqlident.EscapeLiteral(e.Schema), sqlident.EscapeLiteral(e.Name)
	switch dialect {
	case sqlident.MSSQL:
		q := sqlident.EscapeLiteral(sqlident.QuoteQualified(dialect, e.Schema, e.Name))
		identity := fmt.Sprintf("OBJECT_ID(N'%s')", q)
		if e.OID != 0 {
			identity = fmt.Sprintf("(SELECT object_id FROM sys.procedures WHERE object_id=%d AND object_id=%s)", e.OID, identity)
		}
		return `SELECT DISTINCT OBJECT_SCHEMA_NAME(d.referencing_id) AS schema_name,o.name AS object_name,o.type_desc AS object_type
FROM sys.sql_expression_dependencies d JOIN sys.objects o ON o.object_id=d.referencing_id
WHERE d.referenced_id=` + identity,
			`SELECT DISTINCT COALESCE(d.referenced_schema_name,OBJECT_SCHEMA_NAME(d.referenced_id)) AS schema_name,
d.referenced_entity_name AS object_name,COALESCE(o.type_desc,'OBJECT') AS object_type
FROM sys.sql_expression_dependencies d LEFT JOIN sys.objects o ON o.object_id=d.referenced_id
WHERE d.referencing_id=` + identity
	case sqlident.Postgres:
		match := fmt.Sprintf("(SELECT p.oid FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace WHERE p.oid=%d AND p.prokind='p' AND n.nspname='%s' AND p.proname='%s')", e.OID, schema, name)
		return `SELECT DISTINCT o.schema AS schema_name, COALESCE(o.name,o.identity) AS object_name,o.type AS object_type
FROM pg_catalog.pg_depend d CROSS JOIN LATERAL pg_catalog.pg_identify_object(d.classid,d.objid,d.objsubid) o
WHERE d.refclassid='pg_catalog.pg_proc'::regclass AND d.refobjid=` + match,
			`SELECT DISTINCT o.schema AS schema_name, COALESCE(o.name,o.identity) AS object_name,o.type AS object_type
FROM pg_catalog.pg_depend d CROSS JOIN LATERAL pg_catalog.pg_identify_object(d.refclassid,d.refobjid,d.refobjsubid) o
WHERE d.classid='pg_catalog.pg_proc'::regclass AND d.objid=` + match
	case sqlident.Oracle:
		kind := "PROCEDURE"
		if p := procSummaryFromNode(e, dialect).Package; p != "" {
			name, kind = sqlident.EscapeLiteral(p), "PACKAGE"
		}
		return fmt.Sprintf("SELECT DISTINCT owner AS schema_name,name AS object_name,type AS object_type FROM all_dependencies WHERE referenced_owner='%s' AND referenced_name='%s' AND referenced_type='%s'", schema, name, kind),
			fmt.Sprintf("SELECT DISTINCT referenced_owner AS schema_name,referenced_name AS object_name,referenced_type AS object_type FROM all_dependencies WHERE owner='%s' AND name='%s' AND type IN ('%s','PACKAGE BODY')", schema, name, kind)
	case sqlident.MySQL:
		encoded := hex.EncodeToString([]byte(e.Name))
		if encoded == "" {
			return "", ""
		}
		return `SELECT ROUTINE_SCHEMA AS schema_name,ROUTINE_NAME AS object_name,ROUTINE_TYPE AS object_type
FROM information_schema.ROUTINES WHERE LOCATE(LOWER(CONVERT(0x` + encoded + ` USING utf8mb4)),LOWER(ROUTINE_DEFINITION))>0 AND ROUTINE_DEFINITION IS NOT NULL`, ""
	}
	return "", ""
}
