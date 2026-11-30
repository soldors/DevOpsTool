//go:build live

package postgres

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/datatransfer"
	"opstool/internal/core/sqlident"
)

func TestLiveImportTransactionBoundaries(t *testing.T) {
	pg := newV34PG(t, 15)
	target, _ := pg.target()
	target.ReadOnly = false
	target.ConnectUser = "postgres"
	secrets := core.Secrets{"username": "postgres", "password": v34AdminPW}
	a := New()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	prefix := fmt.Sprintf("import_live_%d", time.Now().UnixNano())

	writeCSV := func(content string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "source.csv")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	preflight := func(path, table string, mode datatransfer.ImportMode, batch int, newColumns []datatransfer.NewColumn) (*datatransfer.Plan, *datatransfer.Confirmation) {
		t.Helper()
		plan, err := datatransfer.Preflight(ctx, a, secrets, datatransfer.PreflightOptions{
			Source: datatransfer.SourceOptions{Path: path}, Target: target, Schema: "public", Table: table, Mode: mode,
			Mapping: []datatransfer.ColumnMapping{{TargetColumn: "id"}, {TargetColumn: "label"}}, BatchRows: batch, NewColumns: newColumns,
		})
		if err != nil {
			t.Fatal(err)
		}
		confirmation, err := plan.Confirm(target, mode == datatransfer.ModeReplace)
		if err != nil {
			t.Fatal(err)
		}
		return plan, confirmation
	}
	run := func(plan *datatransfer.Plan, confirmation *datatransfer.Confirmation, progress func(datatransfer.ImportProgress)) (datatransfer.ImportResult, error) {
		t.Helper()
		return a.RunImport(ctx, datatransfer.ImportRequest{Plan: plan, Confirmation: confirmation, Secrets: secrets}, progress)
	}
	qualified := func(table string) string { return sqlident.QuoteQualified(string(target.Driver), "public", table) }
	count := func(table string) int {
		t.Helper()
		var value int
		if err := pg.conn.QueryRow(ctx, "SELECT COUNT(*) FROM "+qualified(table)).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	exists := func(table string) bool {
		t.Helper()
		var value bool
		if err := pg.conn.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", qualified(table)).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}

	created := prefix + "_created"
	createPlan, createConfirmation := preflight(writeCSV("id,label\n1,one\n2,\"line1\nline2\"\n"), created, datatransfer.ModeCreate, 2, nil)
	result, err := run(createPlan, createConfirmation, nil)
	if err != nil || result.Transaction != datatransfer.TransactionCommitted || result.RowsCommitted != 2 || count(created) != 2 {
		t.Fatalf("create result=%+v err=%v count=%d", result, err, count(created))
	}
	appendPlan, appendConfirmation := preflight(writeCSV("id,label\n3,\n"), created, datatransfer.ModeAppend, 1, nil)
	result, err = run(appendPlan, appendConfirmation, nil)
	if err != nil || result.RowsCommitted != 1 || count(created) != 3 {
		t.Fatalf("append result=%+v err=%v count=%d", result, err, count(created))
	}
	var nullLabels int
	if err := pg.conn.QueryRow(ctx, "SELECT COUNT(*) FROM "+qualified(created)+" WHERE label IS NULL").Scan(&nullLabels); err != nil || nullLabels != 1 {
		t.Fatalf("null labels=%d err=%v", nullLabels, err)
	}

	rollback := prefix + "_rollback"
	pg.exec(t, "CREATE TABLE "+qualified(rollback)+" (id integer PRIMARY KEY, label text NOT NULL)")
	pg.exec(t, "INSERT INTO "+qualified(rollback)+" VALUES (1, 'old')")
	rollbackPlan, rollbackConfirmation := preflight(writeCSV("id,label\n2,new\n2,duplicate\n"), rollback, datatransfer.ModeReplace, 1, nil)
	result, err = run(rollbackPlan, rollbackConfirmation, nil)
	if err == nil || result.Transaction != datatransfer.TransactionRolledBack || result.RowsCommitted != 0 || result.RowsFailed != 1 || count(rollback) != 1 {
		t.Fatalf("rollback result=%+v err=%v count=%d", result, err, count(rollback))
	}
	var label string
	if err := pg.conn.QueryRow(ctx, "SELECT label FROM "+qualified(rollback)+" WHERE id=1").Scan(&label); err != nil || label != "old" {
		t.Fatalf("old label=%q err=%v", label, err)
	}

	emptyPlan, emptyConfirmation := preflight(writeCSV("id,label\n"), rollback, datatransfer.ModeReplace, 1, nil)
	result, err = run(emptyPlan, emptyConfirmation, nil)
	if err != nil || result.Transaction != datatransfer.TransactionCommitted || result.RowsRead != 0 || count(rollback) != 0 {
		t.Fatalf("empty replace result=%+v err=%v count=%d", result, err, count(rollback))
	}

	badCreate := prefix + "_bad_create"
	badPlan, badConfirmation := preflight(writeCSV("id,label\nbad,value\n"), badCreate, datatransfer.ModeCreate, 1, []datatransfer.NewColumn{{Name: "id", Type: datatransfer.TypeInteger}, {Name: "label", Type: datatransfer.TypeText, MaxLength: 20}})
	result, err = run(badPlan, badConfirmation, nil)
	if err == nil || result.Transaction != datatransfer.TransactionRolledBack || exists(badCreate) {
		t.Fatalf("bad create result=%+v err=%v exists=%v", result, err, exists(badCreate))
	}

	cancelCreate := prefix + "_cancel_create"
	cancelPlan, cancelConfirmation := preflight(writeCSV("id,label\n1,one\n2,two\n3,three\n"), cancelCreate, datatransfer.ModeCreate, 1, nil)
	cancelCtx, cancelImport := context.WithCancel(ctx)
	defer cancelImport()
	result, err = a.RunImport(cancelCtx, datatransfer.ImportRequest{Plan: cancelPlan, Confirmation: cancelConfirmation, Secrets: secrets}, func(progress datatransfer.ImportProgress) {
		if progress.RowsStaged == 1 {
			cancelImport()
		}
	})
	if err == nil || !core.IsKind(err, core.ErrCanceled) || result.Transaction != datatransfer.TransactionRolledBack || exists(cancelCreate) {
		t.Fatalf("cancel result=%+v err=%v exists=%v", result, err, exists(cancelCreate))
	}

	driftPlan, driftConfirmation := preflight(writeCSV("id,label\n4,four\n"), rollback, datatransfer.ModeAppend, 1, nil)
	pg.exec(t, "ALTER TABLE "+qualified(rollback)+" ADD COLUMN extra text")
	result, err = run(driftPlan, driftConfirmation, nil)
	if err == nil || result.Transaction != datatransfer.TransactionRolledBack || count(rollback) != 0 {
		t.Fatalf("drift result=%+v err=%v count=%d", result, err, count(rollback))
	}
}
