package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

const explorerRelationAccess = `pg_catalog.has_schema_privilege(n.oid, 'USAGE')
 AND (pg_catalog.has_table_privilege(c.oid, 'SELECT') OR pg_catalog.has_any_column_privilege(c.oid, 'SELECT'))`

const explorerRelations = `
 SELECT c.oid, c.relname::text, n.nspname::text, ''::text,
        CASE WHEN c.relkind IN ('m','v') THEN 'view' ELSE 'table' END,
        c.relkind::text, '', '', COALESCE(pg_catalog.obj_description(c.oid, 'pg_class'), ''), 0::oid
 FROM pg_catalog.pg_class c
 JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
 WHERE c.relkind IN ('r','p','v','m','f') AND ` + explorerRelationAccess

const explorerRoutines = `
 SELECT p.oid, p.proname::text, n.nspname::text, ''::text,
        CASE WHEN p.prokind = 'p' THEN 'procedure' ELSE 'function' END,
        '', pg_catalog.pg_get_function_identity_arguments(p.oid),
        pg_catalog.pg_get_function_arguments(p.oid),
        COALESCE(pg_catalog.obj_description(p.oid, 'pg_proc'), ''), 0::oid
 FROM pg_catalog.pg_proc p
 JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
 WHERE p.prokind IN ('f','p','w')
   AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
   AND pg_catalog.has_function_privilege(p.oid, 'EXECUTE')`

const explorerTriggers = `
 SELECT t.oid, t.tgname::text, n.nspname::text, c.relname::text, 'trigger',
        c.relkind::text, t.tgenabled::text, pg_catalog.pg_get_triggerdef(t.oid),
        COALESCE(pg_catalog.obj_description(t.oid, 'pg_trigger'), ''), c.oid
 FROM pg_catalog.pg_trigger t
 JOIN pg_catalog.pg_class c ON c.oid = t.tgrelid
 JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
 WHERE NOT t.tgisinternal AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
   AND pg_catalog.has_table_privilege(c.oid, 'SELECT')`

const explorerSequences = `
 SELECT c.oid, c.relname::text, n.nspname::text, ''::text, 'sequence', '', '',
        pg_catalog.format('AS %s INCREMENT BY %s MINVALUE %s MAXVALUE %s START WITH %s CACHE %s %s',
          pg_catalog.format_type(s.seqtypid, NULL), s.seqincrement, s.seqmin, s.seqmax,
          s.seqstart, s.seqcache, CASE WHEN s.seqcycle THEN 'CYCLE' ELSE 'NO CYCLE' END),
        COALESCE(pg_catalog.obj_description(c.oid, 'pg_class'), ''), 0::oid
 FROM pg_catalog.pg_sequence s
 JOIN pg_catalog.pg_class c ON c.oid = s.seqrelid
 JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
 WHERE pg_catalog.has_schema_privilege(n.oid, 'USAGE')
   AND (pg_catalog.has_sequence_privilege(s.seqrelid, 'USAGE') OR pg_catalog.has_sequence_privilege(s.seqrelid, 'SELECT'))`

// Child definitions can disclose hidden columns, so these require table-level SELECT.
const explorerIndexes = `
 SELECT i.indexrelid, child.relname::text, n.nspname::text, c.relname::text, 'index', '',
        '', pg_catalog.pg_get_indexdef(i.indexrelid),
        COALESCE(pg_catalog.obj_description(child.oid, 'pg_class'), ''), c.oid
 FROM pg_catalog.pg_index i
 JOIN pg_catalog.pg_class child ON child.oid = i.indexrelid
 JOIN pg_catalog.pg_class c ON c.oid = i.indrelid
 JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
 WHERE pg_catalog.has_schema_privilege(n.oid, 'USAGE') AND pg_catalog.has_table_privilege(c.oid, 'SELECT')
   AND c.oid = $7`

const explorerConstraints = `
 SELECT x.oid, x.conname::text, n.nspname::text, c.relname::text, 'constraint', '',
        '', pg_catalog.pg_get_constraintdef(x.oid),
        COALESCE(pg_catalog.obj_description(x.oid, 'pg_constraint'), ''), c.oid
 FROM pg_catalog.pg_constraint x
 JOIN pg_catalog.pg_class c ON c.oid = x.conrelid
 JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
 WHERE pg_catalog.has_schema_privilege(n.oid, 'USAGE') AND pg_catalog.has_table_privilege(c.oid, 'SELECT')
   AND c.oid = $7`

const explorerPartitions = `
 SELECT child.oid, child.relname::text, childns.nspname::text, c.relname::text, 'partition',
        child.relkind::text, '', COALESCE(pg_catalog.pg_get_expr(child.relpartbound, child.oid), ''),
        COALESCE(pg_catalog.obj_description(child.oid, 'pg_class'), ''), c.oid
 FROM pg_catalog.pg_inherits i
 JOIN pg_catalog.pg_class c ON c.oid = i.inhparent
 JOIN pg_catalog.pg_class child ON child.oid = i.inhrelid
 JOIN pg_catalog.pg_namespace childns ON childns.oid = child.relnamespace
 WHERE child.relispartition AND c.oid = $7 AND pg_catalog.has_table_privilege(c.oid, 'SELECT')
   AND pg_catalog.has_schema_privilege(childns.oid, 'USAGE') AND pg_catalog.has_table_privilege(child.oid, 'SELECT')`

func (a *Adapter) Explore(ctx context.Context, target core.Target, secrets core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	rows, page, err := a.explore(ctx, target, secrets, req, page)
	if err != nil {
		return nil, core.Paging{}, classify(err, "postgres.explorer", secrets)
	}
	return rows, page, nil
}

func (a *Adapter) explore(ctx context.Context, target core.Target, secrets core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	parent := req.Parent
	page.Limit, page.Offset = pageOf(page)
	switch req.Kind {
	case browse.ExplorerDatabase:
		databases, page, err := a.Databases(ctx, target, secrets, page)
		rows := make([]browse.ExplorerEntry, 0, len(databases))
		for _, db := range databases {
			rows = append(rows, browse.ExplorerEntry{Kind: req.Kind, Database: db.Name, Name: db.Name, Detail: db.Owner, Comment: db.Comment})
		}
		return rows, page, err
	case browse.ExplorerSchema:
		schemas, page, err := a.Schemas(ctx, target, secrets, parent.Database, page)
		rows := make([]browse.ExplorerEntry, 0, len(schemas))
		for _, schema := range schemas {
			rows = append(rows, browse.ExplorerEntry{Kind: req.Kind, Database: parent.Database, Schema: schema.Name, Name: schema.Name, Detail: schema.Owner, Comment: schema.Comment})
		}
		return rows, page, err
	case browse.ExplorerColumn:
		ref := browse.ObjectRef{AssetID: target.AssetID, Driver: target.Driver, Database: parent.Database, Schema: parent.Schema, Relation: parent.Name, Kind: parent.RelationKind, OID: parent.OID}
		columns, err := a.ColumnsForRef(ctx, target, secrets, ref, page)
		rows := make([]browse.ExplorerEntry, 0, len(columns.Columns))
		for _, col := range columns.Columns {
			detail := col.TypeName
			if !col.Nullable {
				detail += " NOT NULL"
			}
			if col.Generated {
				detail += " GENERATED ALWAYS AS (" + col.Default + ")"
			} else if col.Default != "" {
				detail += " DEFAULT " + col.Default
			}
			// OID preserves the legacy parent-based key; Ordinal distinguishes columns in CatalogKey.
			rows = append(rows, browse.ExplorerEntry{Kind: req.Kind, Database: parent.Database, Schema: parent.Schema, Name: col.Name, Parent: parent.Name, ParentOID: parent.OID, OID: parent.OID, Ordinal: uint32(col.Position), RelationKind: parent.RelationKind, Detail: detail, Comment: col.Comment})
		}
		return rows, columns.Page, err
	case browse.ExplorerDefinition:
		var definition string
		err := a.withConn(ctx, useDatabase(target, parent.Database), secrets, parent.Database, func(conn *pgx.Conn) error {
			// Deparse external expressions relative to pg_catalog, so application objects are qualified.
			if _, err := conn.Exec(ctx, "SET search_path TO pg_catalog"); err != nil {
				return err
			}
			var err error
			definition, err = explorerDefinition(ctx, conn, parent)
			return err
		})
		parent.Detail = definition
		page.Total = 1
		return []browse.ExplorerEntry{parent}, page, err
	case browse.ExplorerSearch:
		if strings.TrimSpace(req.Search) == "" {
			return nil, page, nil
		}
		if parent.Database == "" {
			return a.exploreAllDatabases(ctx, target, secrets, req, page)
		}
	}
	if parent.Database == "" {
		return nil, page, core.NewError(core.ErrInvalid, "postgres.explorer", "缺少对象所属数据库", nil)
	}
	return a.exploreDatabase(ctx, target, secrets, req, page)
}

func explorerListSQL(kind browse.ExplorerKind) string {
	switch kind {
	case browse.ExplorerTable, browse.ExplorerView:
		return explorerRelations
	case browse.ExplorerFunction, browse.ExplorerProcedure:
		return explorerRoutines
	case browse.ExplorerTrigger:
		return explorerTriggers
	case browse.ExplorerSequence:
		return explorerSequences
	case browse.ExplorerIndex:
		return explorerIndexes
	case browse.ExplorerConstraint:
		return explorerConstraints
	case browse.ExplorerPartition:
		return explorerPartitions
	case browse.ExplorerSearch:
		return strings.Join([]string{explorerRelations, explorerRoutines, explorerTriggers, explorerSequences}, " UNION ALL ")
	}
	return ""
}

func (a *Adapter) exploreDatabase(ctx context.Context, target core.Target, secrets core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	list := explorerListSQL(req.Kind)
	if list == "" {
		return nil, page, core.NewError(core.ErrInvalid, "postgres.explorer", "未知对象分类", nil)
	}
	parent := req.Parent
	schema, relation := parent.Schema, ""
	if req.Kind == browse.ExplorerTrigger && parent.RelationKind != "" {
		relation = parent.Name
	}
	if req.Kind == browse.ExplorerPartition {
		schema = "" // A partition can live in another schema.
	}
	order, outputOrder := "ns, name, kind, parent, signature, oid", "p.ns, p.name, p.kind, p.parent, p.signature, p.oid"
	if req.Descending {
		order, outputOrder = "ns, name DESC, kind, parent, signature, oid", "p.ns, p.name DESC, p.kind, p.parent, p.signature, p.oid"
	}
	var out []browse.ExplorerEntry
	err := a.withConn(ctx, useDatabase(target, parent.Database), secrets, parent.Database, func(conn *pgx.Conn) error {
		args := []any{string(req.Kind), schema, relation, req.Search, page.Limit, page.Offset}
		switch req.Kind {
		case browse.ExplorerIndex, browse.ExplorerConstraint, browse.ExplorerPartition:
			args = append(args, parent.OID)
		}
		rows, err := conn.Query(ctx, `
			WITH entries(oid, name, ns, parent, kind, relkind, signature, detail, comment, parent_oid) AS (`+list+`),
			filtered AS (
				SELECT * FROM entries
				WHERE ($1 = 'search' OR kind = $1) AND ($2 = '' OR ns = $2)
				  AND ($3 = '' OR parent = $3)
				  AND ($4 = '' OR strpos(lower(name), lower($4)) > 0)
			), paged AS (
				SELECT * FROM filtered ORDER BY `+order+` LIMIT $5 OFFSET $6
			)
			SELECT p.oid, p.name, p.ns, p.parent, p.kind, p.relkind, p.signature, p.detail, p.comment, p.parent_oid, t.total
			FROM (SELECT count(*) AS total FROM filtered) t LEFT JOIN paged p ON true
			ORDER BY `+outputOrder,
			args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var oid, parentOID *uint32
			var name, ns, rel, kind, relkind, sig, detail, comment *string
			if err := rows.Scan(&oid, &name, &ns, &rel, &kind, &relkind, &sig, &detail, &comment, &parentOID, &page.Total); err != nil {
				return err
			}
			if oid != nil {
				entry := browse.ExplorerEntry{OID: *oid, Kind: browse.ExplorerKind(*kind),
					Database: parent.Database, Schema: *ns, Name: *name, Parent: *rel,
					RelationKind: postgresObjectKind(*relkind), Signature: *sig, Detail: *detail, Comment: *comment}
				if parentOID != nil {
					entry.ParentOID = *parentOID
				}
				if entry.Kind == browse.ExplorerTrigger {
					entry.ParentSchema = entry.Schema
					switch entry.Signature {
					case "O":
						entry.TriggerStatus = "已启用"
					case "D":
						entry.TriggerStatus = "已禁用"
					case "R":
						entry.TriggerStatus = "仅复制模式启用"
					case "A":
						entry.TriggerStatus = "始终启用"
					}
					entry.Signature = ""
				}
				out = append(out, entry)
			}
		}
		return rows.Err()
	})
	return out, page, err
}

func (a *Adapter) exploreAllDatabases(ctx context.Context, target core.Target, secrets core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	var out []browse.ExplorerEntry
	var total int64
	for offset := 0; ; {
		databases, batch, err := a.Databases(ctx, target, secrets, core.Paging{Limit: defaultCatalogPage, Offset: offset})
		if err != nil {
			return nil, page, err
		}
		for _, db := range databases {
			req.Parent.Database = db.Name
			from := max(int64(0), int64(page.Offset)-total)
			rows, result, err := a.exploreDatabase(ctx, target, secrets, req, core.Paging{Limit: page.Limit - len(out), Offset: int(from)})
			if err != nil {
				return nil, page, err
			}
			total += result.Total
			out = append(out, rows...)
			if len(out) == page.Limit {
				// The next request checks the remaining databases.
				page.Total = -1
				return out, page, nil
			}
		}
		offset += len(databases)
		if len(databases) == 0 || int64(offset) >= batch.Total {
			page.Total = total
			return out, page, nil
		}
	}
}

func explorerDefinition(ctx context.Context, conn *pgx.Conn, e browse.ExplorerEntry) (string, error) {
	qualified := QuoteQualified(e.Schema, e.Name)
	var source string
	var err error
	switch e.Kind {
	case browse.ExplorerFunction, browse.ExplorerProcedure:
		err = conn.QueryRow(ctx, `SELECT pg_catalog.pg_get_functiondef(p.oid)
			FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
			WHERE p.oid = $1 AND n.nspname = $2 AND p.proname = $3 AND p.prokind IN ('p','f','w')
			  AND pg_catalog.has_schema_privilege(n.oid, 'USAGE') AND pg_catalog.has_function_privilege(p.oid, 'EXECUTE')`,
			e.OID, e.Schema, e.Name).Scan(&source)
	case browse.ExplorerView:
		var kind string
		err = conn.QueryRow(ctx, `SELECT c.relkind::text, pg_catalog.pg_get_viewdef(c.oid)
			FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
			WHERE c.oid = $1 AND n.nspname = $2 AND c.relname = $3 AND c.relkind IN ('v','m')
			  AND pg_catalog.has_schema_privilege(n.oid, 'USAGE') AND pg_catalog.has_table_privilege(c.oid, 'SELECT')`,
			e.OID, e.Schema, e.Name).Scan(&kind, &source)
		if err == nil {
			label := "VIEW"
			if kind == "m" {
				label = "MATERIALIZED VIEW"
			}
			source = "CREATE " + label + " " + qualified + " AS\n" + source
		}
	case browse.ExplorerTable, browse.ExplorerPartition:
		source, err = explorerTableDDL(ctx, conn, e, qualified, false)
	case browse.ExplorerSequence, browse.ExplorerTrigger:
		rows, queryErr := conn.Query(ctx, `SELECT detail FROM (`+explorerListSQL(e.Kind)+`)
			AS entries(oid, name, ns, parent, kind, relkind, signature, detail, comment, parent_oid)
			WHERE oid = $1 AND ns = $2 AND name = $3 AND parent = $4`, e.OID, e.Schema, e.Name, e.Parent)
		if queryErr != nil {
			return "", queryErr
		}
		source, err = pgx.CollectExactlyOneRow(rows, pgx.RowTo[string])
		if err == nil && e.Kind == browse.ExplorerSequence {
			source = "CREATE SEQUENCE " + qualified + " " + source
		}
	default:
		return "", core.NewError(core.ErrInvalid, "postgres.explorer", "该对象不提供独立定义", nil)
	}
	if err == pgx.ErrNoRows {
		return "", core.NewError(core.ErrNotFound, "postgres.explorer", "对象已变化或当前账号无法读取定义，请刷新目录", nil)
	}
	if err != nil {
		return "", err
	}
	return strings.TrimRight(strings.TrimSpace(source), ";") + ";\n", nil
}

type explorerDDLReader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func explorerTableDDL(ctx context.Context, conn explorerDDLReader, e browse.ExplorerEntry, qualified string, deferForeignKeys bool) (string, error) {
	var kind, persistence, partitionKey, partitionOf, tableComment string
	err := conn.QueryRow(ctx, `SELECT c.relkind::text, c.relpersistence::text,
		COALESCE(pg_catalog.pg_get_partkeydef(c.oid), ''),
		COALESCE((SELECT pg_catalog.format('%I.%I %s', pn.nspname, p.relname, pg_catalog.pg_get_expr(c.relpartbound, c.oid))
		          FROM pg_catalog.pg_inherits i JOIN pg_catalog.pg_class p ON p.oid=i.inhparent
		          JOIN pg_catalog.pg_namespace pn ON pn.oid=p.relnamespace
		          WHERE i.inhrelid=c.oid AND c.relispartition LIMIT 1), ''),
		COALESCE(pg_catalog.obj_description(c.oid, 'pg_class'), '')
		FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
		WHERE c.oid=$1 AND n.nspname=$2 AND c.relname=$3 AND c.relkind IN ('r','p','f')
		  AND pg_catalog.has_schema_privilege(n.oid, 'USAGE') AND pg_catalog.has_table_privilege(c.oid, 'SELECT')`,
		e.OID, e.Schema, e.Name).Scan(&kind, &persistence, &partitionKey, &partitionOf, &tableComment)
	if err != nil {
		return "", err
	}

	var definitions, comments []string
	rows, err := conn.Query(ctx, `SELECT a.attname, pg_catalog.format_type(a.atttypid,a.atttypmod),
		a.attnotnull, a.attidentity::text, a.attgenerated::text,
		COALESCE(pg_catalog.pg_get_expr(d.adbin,d.adrelid), ''),
		COALESCE(pg_catalog.pg_get_serial_sequence($2, a.attname), ''),
		COALESCE(pg_catalog.col_description(a.attrelid,a.attnum), '')
		FROM pg_catalog.pg_attribute a
		LEFT JOIN pg_catalog.pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
		WHERE a.attrelid=$1 AND a.attnum>0 AND NOT a.attisdropped ORDER BY a.attnum`, e.OID, qualified)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var name, typeName, identity, generated, expression, serial, comment string
		var notNull bool
		if err := rows.Scan(&name, &typeName, &notNull, &identity, &generated, &expression, &serial, &comment); err != nil {
			return "", err
		}
		clause := ""
		switch {
		case identity == "a":
			clause = " GENERATED ALWAYS AS IDENTITY"
		case identity == "d":
			clause = " GENERATED BY DEFAULT AS IDENTITY"
		case generated != "":
			storage := " STORED"
			if generated == "v" {
				storage = " VIRTUAL"
			}
			clause = " GENERATED ALWAYS AS (" + expression + ")" + storage
		case strings.HasPrefix(expression, "nextval(") && serial != "" && typeName == "smallint":
			typeName = "smallserial"
		case strings.HasPrefix(expression, "nextval(") && serial != "" && typeName == "integer":
			typeName = "serial"
		case strings.HasPrefix(expression, "nextval(") && serial != "" && typeName == "bigint":
			typeName = "bigserial"
		case expression != "":
			clause = " DEFAULT " + expression
		}
		if notNull {
			clause += " NOT NULL"
		}
		definitions = append(definitions, QuoteIdentifier(name)+" "+typeName+clause)
		if comment != "" {
			comments = append(comments, "COMMENT ON COLUMN "+qualified+"."+QuoteIdentifier(name)+" IS "+explorerLiteral(comment)+";")
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	rows, err = conn.Query(ctx, `SELECT pg_catalog.format('CONSTRAINT %I %s', conname, pg_catalog.pg_get_constraintdef(oid))
		FROM pg_catalog.pg_constraint WHERE conrelid=$1 AND conislocal AND (NOT $2 OR contype <> 'f') ORDER BY conname`, e.OID, deferForeignKeys)
	if err != nil {
		return "", err
	}
	constraints, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", err
	}
	rows, err = conn.Query(ctx, `SELECT pg_catalog.pg_get_indexdef(i.indexrelid)
		FROM pg_catalog.pg_index i WHERE i.indrelid=$1
		AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_constraint x WHERE x.conrelid=i.indrelid AND x.conindid=i.indexrelid)
		AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_inherits x WHERE x.inhrelid=i.indexrelid)
		ORDER BY i.indexrelid`, e.OID)
	if err != nil {
		return "", err
	}
	indexes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", err
	}
	prefix := "CREATE TABLE "
	switch {
	case kind == "f":
		prefix = "CREATE FOREIGN TABLE "
	case persistence == "u":
		prefix = "CREATE UNLOGGED TABLE "
	}
	body := prefix + qualified
	if partitionOf != "" {
		body += " PARTITION OF " + partitionOf
	} else {
		body += " (\n    " + strings.Join(append(definitions, constraints...), ",\n    ") + "\n)"
	}
	if partitionKey != "" {
		body += " PARTITION BY " + partitionKey
	}
	if kind == "f" {
		var server, options string
		err := conn.QueryRow(ctx, `SELECT s.srvname,
			COALESCE((SELECT string_agg(pg_catalog.format('%I %L', option_name, option_value), ', ' ORDER BY option_name)
			          FROM pg_catalog.pg_options_to_table(f.ftoptions)
			          WHERE option_name IN ('schema_name', 'table_name')), '')
			FROM pg_catalog.pg_foreign_table f JOIN pg_catalog.pg_foreign_server s ON s.oid=f.ftserver
			WHERE f.ftrelid=$1 AND pg_catalog.has_server_privilege(s.oid, 'USAGE')`, e.OID).Scan(&server, &options)
		if err != nil {
			return "", err
		}
		body += " SERVER " + QuoteIdentifier(server)
		if options != "" {
			body += " OPTIONS (" + options + ")"
		}
	}
	lines := []string{body + ";"}
	for _, index := range indexes {
		lines = append(lines, index+";")
	}
	if tableComment != "" {
		label := "TABLE "
		if kind == "f" {
			label = "FOREIGN TABLE "
		}
		lines = append(lines, "COMMENT ON "+label+qualified+" IS "+explorerLiteral(tableComment)+";")
	}
	return strings.Join(append(lines, comments...), "\n"), nil
}

func explorerLiteral(s string) string {
	return fmt.Sprintf("E'%s'", strings.NewReplacer("\\", "\\\\", "'", "''").Replace(s))
}

var _ browse.ExplorerCatalogReader = (*Adapter)(nil)
