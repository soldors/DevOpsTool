package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

type routineParameter struct{ name, typ, mode string }
type routineDraft struct {
	node       explorerNode
	key        string
	invocation *regexp.Regexp
}

func (d *nativeWindow) routineHistoryKey(n *explorerNode) string {
	if d.live == nil || d.live.assets == nil || n == nil || n.entry.Name == "" {
		return ""
	}
	record, ok := d.live.assets.Get(core.AssetID(n.asset))
	if !ok {
		return ""
	}
	target := record.Target()
	target.Database = firstNonEmpty(n.entry.Database, target.Database)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(targetIdentity(target)+"\n"+n.entry.CatalogKey(target.AssetID)+"\n"+n.entry.Signature)))
}

func normalizeRoutineStatement(s string) string {
	s = strings.TrimSpace(s)
	for strings.HasPrefix(s, "--") {
		_, next, ok := strings.Cut(s, "\n")
		if !ok {
			return ""
		}
		s = strings.TrimSpace(next)
	}
	return strings.TrimSpace(strings.TrimSuffix(s, ";"))
}

// The matcher holds object names and casts fixed while accepting literal parameter edits.
const routineLiteral = `(?:[Nn]?'(?:[^'\\]|'')*'|NULL|TRUE|FALSE|true|false|[+-]?[0-9]+(?:\.[0-9]+)?)`

func (d *nativeWindow) showRoutineHistory(s *session, n *explorerNode) {
	key := d.routineHistoryKey(n)
	if key == "" {
		d.setToast("无法确认对象身份")
		return
	}
	d.v4SetTab(s, "历史")
	s.explorer.histObjectKey, s.explorer.histObjectLabel = key, n.label
	s.explorer.histFilter, s.explorer.histSameDB = 0, false
	if d.historyStore != nil {
		s.explorer.hist = nil
		for _, h := range d.historyStore.Entries() {
			s.explorer.hist = append(s.explorer.hist, explorerHistoryEntry{
				id: h.ID, label: firstNonEmpty(h.TabTitle, summarizeSQL(h.SQL)), sql: h.SQL, at: h.ExecutedAt,
				status: h.Status, durationMs: h.DurationMs, rows: h.RowCount, affected: h.AffectedRows,
				connID: h.ConnID, connName: h.ConnName, database: h.Database, dialect: h.Dialect,
				errorMsg: h.ErrorMsg, routineKey: h.RoutineKey,
			})
		}
	}
	d.app.sidebarFilter = ""
	d.app.sidebarScroll = 0
	d.setToast("执行历史 · " + n.label + "（再次点击历史标签可看全部）")
}

func routineCatalogSQL(dialect string, e browse.ExplorerEntry) string {
	schema, name := sqlident.EscapeLiteral(e.Schema), sqlident.EscapeLiteral(e.Name)
	if dialect == sqlident.MySQL {
		encoded := func(s string) string { return "CONVERT(0x" + hex.EncodeToString([]byte(s)) + " USING utf8mb4)" }
		return fmt.Sprintf(`SELECT 'scalar',COALESCE(p.PARAMETER_NAME,''),COALESCE(p.DTD_IDENTIFIER,''),'in'
			FROM information_schema.ROUTINES r LEFT JOIN information_schema.PARAMETERS p
			 ON p.SPECIFIC_SCHEMA=r.ROUTINE_SCHEMA AND p.SPECIFIC_NAME=r.SPECIFIC_NAME AND p.ORDINAL_POSITION>0
			WHERE r.ROUTINE_TYPE='FUNCTION' AND r.ROUTINE_SCHEMA=%s AND r.ROUTINE_NAME=%s ORDER BY p.ORDINAL_POSITION`,
			encoded(e.Schema), encoded(e.Name))
	}
	if dialect == sqlident.Oracle {
		return fmt.Sprintf(`SELECT 'scalar', a.ARGUMENT_NAME, a.DATA_TYPE, NVL(a.IN_OUT,'IN')
			FROM ALL_OBJECTS o LEFT JOIN ALL_ARGUMENTS a ON a.OBJECT_ID=o.OBJECT_ID AND a.POSITION>0 AND a.DATA_LEVEL=0
			WHERE o.OBJECT_TYPE='FUNCTION' AND o.OWNER='%s' AND o.OBJECT_NAME='%s' ORDER BY a.POSITION`, schema, name)
	}
	if dialect == sqlident.MSSQL {
		return fmt.Sprintf(`SELECT RTRIM(o.type), COALESCE(p.name,N''),
    COALESCE(CASE WHEN t.is_user_defined=1 THEN QUOTENAME(SCHEMA_NAME(t.schema_id))+N'.' ELSE N'' END+QUOTENAME(t.name)
        + CASE WHEN t.is_user_defined=1 THEN N''
               WHEN t.name IN ('varchar','char','varbinary','binary','nvarchar','nchar')
                 THEN CONCAT(N'(', CASE WHEN p.max_length<0 THEN N'max'
                     WHEN t.name IN ('nvarchar','nchar') THEN CONVERT(varchar(10),p.max_length/2)
                     ELSE CONVERT(varchar(10),p.max_length) END, N')')
               WHEN t.name IN ('numeric','decimal') THEN CONCAT(N'(',p.precision,N',',p.scale,N')')
               WHEN t.name IN ('time','datetime2','datetimeoffset') THEN CONCAT(N'(',p.scale,N')') ELSE N'' END,N''),
    CASE WHEN t.is_table_type=1 THEN 'table' WHEN p.is_output=1 THEN 'out' ELSE 'in' END
FROM sys.objects o JOIN sys.schemas s ON s.schema_id=o.schema_id
LEFT JOIN sys.parameters p ON p.object_id=o.object_id AND p.parameter_id>0
LEFT JOIN sys.types t ON t.user_type_id=p.user_type_id
WHERE o.object_id=%d AND s.name=N'%s' AND o.name=N'%s'
  AND o.type IN ('P','PC','FN','FS','IF','TF','FT','AF')
ORDER BY p.parameter_id`, e.OID, schema, name)
	}
	return fmt.Sprintf(`SELECT CASE WHEN p.prokind='p' THEN 'p'
                    WHEN p.proretset OR p.prorettype='pg_catalog.record'::regtype THEN 'set' ELSE 'scalar' END,
    COALESCE(p.proargnames[a.position::int],''),
    CASE WHEN t.oid IS NULL THEN '' ELSE pg_catalog.format('%%I.%%I',tn.nspname,t.typname) END,
    COALESCE(p.proargmodes[a.position::int]::text,'i')
FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace
LEFT JOIN LATERAL pg_catalog.unnest(COALESCE(p.proallargtypes,p.proargtypes::oid[])) WITH ORDINALITY a(typeid,position)
    ON COALESCE(p.proargmodes[a.position::int]::text,'i') IN ('i','b','v')
    OR (p.prokind='p' AND p.proargmodes[a.position::int]::text='o')
LEFT JOIN pg_catalog.pg_type t ON t.oid=a.typeid
LEFT JOIN pg_catalog.pg_namespace tn ON tn.oid=t.typnamespace
WHERE p.oid=%d AND n.nspname=E'%s' AND p.proname=E'%s'
AND pg_catalog.has_schema_privilege(n.oid,'USAGE') AND pg_catalog.has_function_privilege(p.oid,'EXECUTE')
ORDER BY a.position`, e.OID, strings.ReplaceAll(schema, "\\", "\\\\"), strings.ReplaceAll(name, "\\", "\\\\"))
}

func routineTemplate(dialect string, e browse.ExplorerEntry, kind string, params []routineParameter) (draft, invocation string, match *regexp.Regexp) {
	return routineTemplateValues(dialect, e, kind, params, nil)
}

func routineTemplateValues(dialect string, e browse.ExplorerEntry, kind string, params []routineParameter, values []string) (draft, invocation string, match *regexp.Regexp) {
	qualified := sqlident.QuoteQualified(dialect, e.Schema, e.Name)
	var declarations, notes strings.Builder
	args := make([]string, 0, len(params))
	patterns := make([]string, 0, len(params))
	for i, p := range params {
		value := "NULL"
		if i < len(values) {
			value = values[i]
		}
		if p.name != "" {
			name := strings.NewReplacer("\r", " ", "\n", " ").Replace(p.name)
			fmt.Fprintf(&notes, "-- 参数 %d：%s\n", i+1, name)
		}
		if dialect == sqlident.MSSQL {
			switch {
			case kind != "P" && kind != "PC":
				suffix := " AS " + p.typ + ")"
				args = append(args, "CAST("+value+suffix)
				patterns = append(patterns, "CAST\\("+routineLiteral+regexp.QuoteMeta(suffix))
			case p.mode == "table" || p.mode == "out":
				variable := fmt.Sprintf("@p%d", i+1)
				fmt.Fprintf(&declarations, "DECLARE %s %s;\n", variable, p.typ)
				if p.mode == "out" {
					variable += " OUTPUT"
				}
				args = append(args, variable)
				patterns = append(patterns, regexp.QuoteMeta(variable))
			default:
				args = append(args, "NULL")
				patterns = append(patterns, routineLiteral)
			}
			continue
		}
		if dialect == sqlident.MySQL || dialect == sqlident.Oracle {
			args = append(args, value)
			patterns = append(patterns, routineLiteral)
			continue
		}
		if p.mode == "o" {
			args = append(args, "NULL")
			patterns = append(patterns, "NULL")
			continue
		}
		prefix := ""
		if p.mode == "v" {
			prefix = "VARIADIC "
		}
		suffix := "::" + p.typ
		args = append(args, prefix+value+suffix)
		patterns = append(patterns, regexp.QuoteMeta(prefix)+routineLiteral+regexp.QuoteMeta(suffix))
	}
	prefix, suffix := "SELECT "+qualified+"(", ")"
	if dialect == sqlident.Oracle {
		suffix += " FROM DUAL"
	}
	switch kind {
	case "P", "PC":
		prefix, suffix = "EXEC "+qualified, ""
		if len(args) > 0 {
			prefix += " "
		}
	case "p":
		prefix = "CALL " + qualified + "("
	case "set", "IF", "TF", "FT":
		prefix = "SELECT * FROM " + qualified + "("
	}
	invocation = prefix + strings.Join(args, ", ") + suffix + ";"
	// Names, types and syntax are quoted as regex literals. Only argument slots accept edits.
	match = regexp.MustCompile("^" + regexp.QuoteMeta(prefix) + strings.Join(patterns, ", ") + regexp.QuoteMeta(suffix) + "$")
	return "-- 调用草稿。请核对目标及参数后再执行。\n" + notes.String() + declarations.String() + invocation + "\n", invocation, match
}
