package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

type TableStructure struct {
	DDL             string
	ForeignKeys     []string
	PartitionParent uint32
}

// TableStructure reads the table definition and holds foreign keys until all tables exist.
func (a *Adapter) TableStructure(ctx context.Context, target core.Target, secrets core.Secrets, entry browse.ExplorerEntry) (TableStructure, error) {
	var structure TableStructure
	err := a.withConn(ctx, useDatabase(target, entry.Database), secrets, entry.Database, func(conn *pgx.Conn) error {
		tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if err != nil {
			return err
		}
		defer tx.Rollback(context.Background())
		if _, err := tx.Exec(ctx, "SET LOCAL search_path TO pg_catalog"); err != nil {
			return err
		}
		qualified := QuoteQualified(entry.Schema, entry.Name)
		// The existing definition reader can share this transaction through the pgx query interface.
		structure.DDL, err = explorerTableDDL(ctx, tx, entry, qualified, true)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT i.inhparent FROM pg_catalog.pg_inherits i
JOIN pg_catalog.pg_class c ON c.oid=i.inhrelid WHERE i.inhrelid=$1 AND c.relispartition LIMIT 1), 0::oid)`, entry.OID).Scan(&structure.PartitionParent); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT pg_catalog.format('ALTER TABLE %s ADD CONSTRAINT %I %s;', $2::text, conname, pg_catalog.pg_get_constraintdef(oid))
FROM pg_catalog.pg_constraint WHERE conrelid=$1 AND conislocal AND contype='f' ORDER BY conname`, entry.OID, qualified)
		if err != nil {
			return err
		}
		structure.ForeignKeys, err = pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		return tx.Commit(ctx)
	})
	if err != nil {
		return TableStructure{}, classify(err, "postgres.table-structure", secrets)
	}
	return structure, nil
}
