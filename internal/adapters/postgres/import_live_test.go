//go:build live

package postgres

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

	wideColumns := make([]string, 100)
	wideMapping := make([]datatransfer.ColumnMapping, len(wideColumns))
	for i := range wideColumns {
		wideColumns[i] = fmt.Sprintf("c%d", i)
		wideMapping[i].TargetColumn = wideColumns[i]
	}
	var wideContent strings.Builder
	wideContent.WriteString(strings.Join(wideColumns, ",") + "\n")
	for row := 0; row < 700; row++ {
		wideContent.WriteString(strings.TrimSuffix(strings.Repeat("value,", len(wideColumns)), ",") + "\n")
	}
	wide := prefix + "_wide"
	widePlan, err := datatransfer.Preflight(ctx, a, secrets, datatransfer.PreflightOptions{
		Source: datatransfer.SourceOptions{Path: writeCSV(wideContent.String())}, Target: target, Schema: "public", Table: wide, Mode: datatransfer.ModeCreate,
		Mapping: wideMapping, BatchRows: 700,
	})
	if err != nil {
		t.Fatal(err)
	}
	wideConfirmation, err := widePlan.Confirm(target, false)
	if err != nil {
		t.Fatal(err)
	}
	result, err = run(widePlan, wideConfirmation, nil)
	if err != nil || result.RowsCommitted != 700 || result.Batches != 2 || count(wide) != 700 {
		t.Fatalf("wide result=%+v err=%v count=%d", result, err, count(wide))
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

func TestLiveImportAcceptanceMatrix(t *testing.T) {
	pg := newV34PG(t, 15)
	target, _ := pg.target()
	target.ReadOnly = false
	target.ConnectUser = "postgres"
	secrets := core.Secrets{"username": "postgres", "password": v34AdminPW}
	a := New()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	prefix := fmt.Sprintf("import_matrix_%d", time.Now().UnixNano())
	writeCSV := func(content string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "source.csv")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	preflight := func(path, table string, mode datatransfer.ImportMode, mapping []datatransfer.ColumnMapping, importTarget core.Target, importSecrets core.Secrets) (*datatransfer.Plan, *datatransfer.Confirmation) {
		t.Helper()
		plan, err := datatransfer.Preflight(ctx, a, importSecrets, datatransfer.PreflightOptions{
			Source: datatransfer.SourceOptions{Path: path}, Target: importTarget, Schema: "public", Table: table, Mode: mode, Mapping: mapping, BatchRows: 2,
		})
		if err != nil {
			t.Fatal(err)
		}
		confirmation, err := plan.Confirm(importTarget, mode == datatransfer.ModeReplace)
		if err != nil {
			t.Fatal(err)
		}
		return plan, confirmation
	}
	run := func(plan *datatransfer.Plan, confirmation *datatransfer.Confirmation) (datatransfer.ImportResult, error) {
		t.Helper()
		return a.RunImport(ctx, datatransfer.ImportRequest{Plan: plan, Confirmation: confirmation, Secrets: secrets}, nil)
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
	mapping := []datatransfer.ColumnMapping{{TargetColumn: "id"}, {TargetColumn: "label"}}
	left, right := prefix+"_left", prefix+"_right"
	leftPath := writeCSV("id,label\n1,left\n")
	headers, preview, encoding, delimiter, err := datatransfer.ImportCSVFile(leftPath)
	if err != nil || len(headers) != 2 || len(preview) != 1 || encoding != "UTF-8" || delimiter != ',' {
		t.Fatalf("preview headers=%v rows=%d encoding=%s delimiter=%q err=%v", headers, len(preview), encoding, delimiter, err)
	}
	leftPlan, leftConfirmation := preflight(leftPath, left, datatransfer.ModeCreate, mapping, target, secrets)
	if len(leftPlan.Preview()) != 1 {
		t.Fatalf("plan preview=%+v", leftPlan.Preview())
	}
	if result, err := run(leftPlan, leftConfirmation); err != nil || result.RowsCommitted != 1 || count(left) != 1 {
		t.Fatalf("create left result=%+v err=%v count=%d", result, err, count(left))
	}
	rightPlan, rightConfirmation := preflight(writeCSV("id,label\n1,right\n"), right, datatransfer.ModeCreate, mapping, target, secrets)
	if result, err := run(rightPlan, rightConfirmation); err != nil || result.RowsCommitted != 1 || count(right) != 1 {
		t.Fatalf("create right result=%+v err=%v count=%d", result, err, count(right))
	}

	remap := []datatransfer.ColumnMapping{{TargetColumn: "label"}, {TargetColumn: "id"}, {TargetColumn: ""}}
	remapPlan, remapConfirmation := preflight(writeCSV("label,id,ignored\nleft2,2,skip\n"), left, datatransfer.ModeAppend, remap, target, secrets)
	if result, err := run(remapPlan, remapConfirmation); err != nil || result.RowsCommitted != 1 || count(left) != 2 || count(right) != 1 {
		t.Fatalf("remap result=%+v err=%v left=%d right=%d", result, err, count(left), count(right))
	}
	var leftLabel string
	if err := pg.conn.QueryRow(ctx, "SELECT label FROM "+qualified(left)+" WHERE id=2").Scan(&leftLabel); err != nil || leftLabel != "left2" {
		t.Fatalf("remapped label=%q err=%v", leftLabel, err)
	}

	replacePlan, replaceConfirmation := preflight(writeCSV("id,label\n3,replaced\n"), left, datatransfer.ModeReplace, mapping, target, secrets)
	if result, err := run(replacePlan, replaceConfirmation); err != nil || result.RowsCommitted != 1 || count(left) != 1 || count(right) != 1 {
		t.Fatalf("replace result=%+v err=%v left=%d right=%d", result, err, count(left), count(right))
	}
	emptyPlan, emptyConfirmation := preflight(writeCSV("id,label\n"), left, datatransfer.ModeReplace, mapping, target, secrets)
	if result, err := run(emptyPlan, emptyConfirmation); err != nil || result.RowsRead != 0 || count(left) != 0 || count(right) != 1 {
		t.Fatalf("empty replace result=%+v err=%v left=%d right=%d", result, err, count(left), count(right))
	}

	pg.exec(t, "GRANT SELECT ON "+qualified(right)+" TO v34_ro")
	readOnlyTarget := target
	readOnlyTarget.ConnectUser = v34ROUser
	readOnlySecrets := core.Secrets{"username": v34ROUser, "password": v34ROPW}
	if _, err := datatransfer.Preflight(ctx, a, readOnlySecrets, datatransfer.PreflightOptions{
		Source: datatransfer.SourceOptions{Path: writeCSV("id,label\n2,denied\n")}, Target: readOnlyTarget, Schema: "public", Table: right, Mode: datatransfer.ModeAppend, Mapping: mapping,
	}); err == nil || !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("permission error=%v", err)
	}
	if count(right) != 1 {
		t.Fatalf("permission denial changed right table: %d", count(right))
	}

	driftPlan, driftConfirmation := preflight(writeCSV("id,label\n4,four\n"), left, datatransfer.ModeAppend, mapping, target, secrets)
	pg.exec(t, "ALTER TABLE "+qualified(left)+" ADD COLUMN extra text")
	if result, err := run(driftPlan, driftConfirmation); err == nil || result.Transaction != datatransfer.TransactionRolledBack || count(left) != 0 {
		t.Fatalf("drift result=%+v err=%v count=%d", result, err, count(left))
	}
}
