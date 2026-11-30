package mssql

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/datatransfer"
)

func TestLiveImportTransactionBoundaries(t *testing.T) {
	fixture := startLocalDBFixture(t)
	name := fmt.Sprintf("import_live_%d", time.Now().UnixNano())
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := fixture.exec(ctx, "CREATE DATABASE "+sqlIdentForImport(name)+";"); err != nil {
		t.Fatal(err)
	}
	a := New()
	t.Cleanup(func() {
		a.Close()
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		if err := fixture.exec(cleanupCtx, "ALTER DATABASE "+sqlIdentForImport(name)+" SET SINGLE_USER WITH ROLLBACK IMMEDIATE; DROP DATABASE "+sqlIdentForImport(name)+"; IF DB_ID("+fixtureSQLString(name)+") IS NOT NULL THROW 51200, N'fixture database remains', 1;"); err != nil {
			t.Errorf("drop fixture database: %v", err)
		}
	})
	target := fixture.target
	target.Database = name
	target.ReadOnly = false
	target.ConnectUser = fixture.adminLogin
	secrets := core.Secrets{"username": fixture.adminLogin, "password": fixture.adminPassword}
	verify, err := open(ctx, target, secrets)
	if err != nil {
		t.Fatal(err)
	}
	defer verify.Close()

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
			Source: datatransfer.SourceOptions{Path: path}, Target: target, Schema: "dbo", Table: table, Mode: mode,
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
	count := func(table string) int {
		t.Helper()
		var value int
		if err := verify.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+sqlQualifiedForImport("dbo", table)).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	exists := func(table string) bool {
		t.Helper()
		var value int
		if err := verify.QueryRowContext(ctx, "SELECT COUNT(*) FROM sys.objects WHERE object_id = OBJECT_ID(@p1)", sql.Named("p1", sqlQualifiedForImport("dbo", table))).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value != 0
	}

	createPlan, createConfirmation := preflight(writeCSV("id,label\n1,one\n2,\"line1\nline2\"\n"), "created", datatransfer.ModeCreate, 2, nil)
	if createPlan.CreateSQL() == "" {
		t.Fatal("create SQL missing")
	}
	result, err := run(createPlan, createConfirmation, nil)
	if err != nil || result.Transaction != datatransfer.TransactionCommitted || result.RowsCommitted != 2 {
		t.Fatalf("create result=%+v err=%v", result, err)
	}
	if count("created") != 2 {
		t.Fatalf("created count=%d", count("created"))
	}
	appendPlan, appendConfirmation := preflight(writeCSV("id,label\n3,\n"), "created", datatransfer.ModeAppend, 1, nil)
	result, err = run(appendPlan, appendConfirmation, nil)
	if err != nil || result.RowsCommitted != 1 || count("created") != 3 {
		t.Fatalf("append result=%+v err=%v count=%d", result, err, count("created"))
	}

	rows, err := verify.QueryContext(ctx, "SELECT id, label FROM "+sqlQualifiedForImport("dbo", "created")+" ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		var label sql.NullString
		if err := rows.Scan(&id, &label); err != nil {
			t.Fatal(err)
		}
		t.Logf("created row id=%d label=%q valid=%v", id, label.String, label.Valid)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	var nullLabels int
	if err := verify.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+sqlQualifiedForImport("dbo", "created")+" WHERE label IS NULL").Scan(&nullLabels); err != nil {
		t.Fatal(err)
	}
	if nullLabels != 1 {
		t.Fatalf("empty string not NULL: %d", nullLabels)
	}

	wideColumns := make([]string, 10)
	wideMapping := make([]datatransfer.ColumnMapping, len(wideColumns))
	for i := range wideColumns {
		wideColumns[i] = fmt.Sprintf("c%d", i)
		wideMapping[i].TargetColumn = wideColumns[i]
	}
	var wideContent strings.Builder
	wideContent.WriteString(strings.Join(wideColumns, ",") + "\n")
	for row := 0; row < 500; row++ {
		wideContent.WriteString(strings.TrimSuffix(strings.Repeat("value,", len(wideColumns)), ",") + "\n")
	}
	widePlan, err := datatransfer.Preflight(ctx, a, secrets, datatransfer.PreflightOptions{
		Source: datatransfer.SourceOptions{Path: writeCSV(wideContent.String())}, Target: target, Schema: "dbo", Table: "wide", Mode: datatransfer.ModeCreate,
		Mapping: wideMapping, BatchRows: 500,
	})
	if err != nil {
		t.Fatal(err)
	}
	wideConfirmation, err := widePlan.Confirm(target, false)
	if err != nil {
		t.Fatal(err)
	}
	result, err = run(widePlan, wideConfirmation, nil)
	if err != nil || result.RowsCommitted != 500 || result.Batches != 3 || count("wide") != 500 {
		t.Fatalf("wide result=%+v err=%v count=%d", result, err, count("wide"))
	}

	if _, err := verify.ExecContext(ctx, "CREATE TABLE "+sqlQualifiedForImport("dbo", "rollback")+" (id int PRIMARY KEY, label nvarchar(50) NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	if _, err := verify.ExecContext(ctx, "INSERT INTO "+sqlQualifiedForImport("dbo", "rollback")+" VALUES (1, N'old')"); err != nil {
		t.Fatal(err)
	}
	rollbackPlan, rollbackConfirmation := preflight(writeCSV("id,label\n2,new\n2,duplicate\n"), "rollback", datatransfer.ModeReplace, 1, nil)
	result, err = run(rollbackPlan, rollbackConfirmation, nil)
	if err == nil || result.Transaction != datatransfer.TransactionRolledBack || result.RowsCommitted != 0 || result.RowsFailed != 1 {
		t.Fatalf("rollback result=%+v err=%v", result, err)
	}
	if count("rollback") != 1 {
		t.Fatalf("old row lost: count=%d", count("rollback"))
	}
	var label string
	if err := verify.QueryRowContext(ctx, "SELECT label FROM "+sqlQualifiedForImport("dbo", "rollback")+" WHERE id=1").Scan(&label); err != nil || label != "old" {
		t.Fatalf("old label=%q err=%v", label, err)
	}

	badPlan, badConfirmation := preflight(writeCSV("id,label\nbad,value\n"), "bad_create", datatransfer.ModeCreate, 1, []datatransfer.NewColumn{{Name: "id", Type: datatransfer.TypeInteger}, {Name: "label", Type: datatransfer.TypeText, MaxLength: 20}})
	result, err = run(badPlan, badConfirmation, nil)
	if err == nil || result.Transaction != datatransfer.TransactionRolledBack || exists("bad_create") {
		t.Fatalf("bad create result=%+v err=%v exists=%v", result, err, exists("bad_create"))
	}

	cancelPlan, cancelConfirmation := preflight(writeCSV("id,label\n1,one\n2,two\n3,three\n"), "cancel_create", datatransfer.ModeCreate, 1, nil)
	cancelCtx, cancelImport := context.WithCancel(ctx)
	defer cancelImport()
	result, err = a.RunImport(cancelCtx, datatransfer.ImportRequest{Plan: cancelPlan, Confirmation: cancelConfirmation, Secrets: secrets}, func(progress datatransfer.ImportProgress) {
		if progress.RowsStaged == 1 {
			cancelImport()
		}
	})
	if err == nil || !core.IsKind(err, core.ErrCanceled) || result.Transaction != datatransfer.TransactionRolledBack || exists("cancel_create") {
		t.Fatalf("cancel result=%+v err=%v exists=%v", result, err, exists("cancel_create"))
	}
	if strings.Contains(result.Notice, "已提交") {
		t.Fatalf("unsafe notice=%q", result.Notice)
	}
}

func TestLiveImportAcceptanceMatrix(t *testing.T) {
	fixture := startLocalDBFixture(t)
	name := fmt.Sprintf("import_matrix_%d", time.Now().UnixNano())
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := fixture.exec(ctx, "CREATE DATABASE "+sqlIdentForImport(name)+";"); err != nil {
		t.Fatal(err)
	}
	a := New()
	t.Cleanup(func() {
		a.Close()
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		if err := fixture.exec(cleanupCtx, "ALTER DATABASE "+sqlIdentForImport(name)+" SET SINGLE_USER WITH ROLLBACK IMMEDIATE; DROP DATABASE "+sqlIdentForImport(name)+"; IF DB_ID("+fixtureSQLString(name)+") IS NOT NULL THROW 51200, N'fixture database remains', 1;"); err != nil {
			t.Errorf("drop fixture database: %v", err)
		}
	})
	target := fixture.target
	target.Database = name
	target.ReadOnly = false
	target.ConnectUser = fixture.adminLogin
	secrets := core.Secrets{"username": fixture.adminLogin, "password": fixture.adminPassword}
	verify, err := open(ctx, target, secrets)
	if err != nil {
		t.Fatal(err)
	}
	defer verify.Close()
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
			Source: datatransfer.SourceOptions{Path: path}, Target: importTarget, Schema: "dbo", Table: table, Mode: mode, Mapping: mapping, BatchRows: 2,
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
	count := func(table string) int {
		t.Helper()
		var value int
		if err := verify.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+sqlQualifiedForImport("dbo", table)).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	mapping := []datatransfer.ColumnMapping{{TargetColumn: "id"}, {TargetColumn: "label"}}
	leftPath := writeCSV("id,label\n1,left\n")
	headers, preview, encoding, delimiter, err := datatransfer.ImportCSVFile(leftPath)
	if err != nil || len(headers) != 2 || len(preview) != 1 || encoding != "UTF-8" || delimiter != ',' {
		t.Fatalf("preview headers=%v rows=%d encoding=%s delimiter=%q err=%v", headers, len(preview), encoding, delimiter, err)
	}
	leftPlan, leftConfirmation := preflight(leftPath, "left", datatransfer.ModeCreate, mapping, target, secrets)
	if len(leftPlan.Preview()) != 1 {
		t.Fatalf("plan preview=%+v", leftPlan.Preview())
	}
	if result, err := run(leftPlan, leftConfirmation); err != nil || result.RowsCommitted != 1 || count("left") != 1 {
		t.Fatalf("create left result=%+v err=%v count=%d", result, err, count("left"))
	}
	rightPlan, rightConfirmation := preflight(writeCSV("id,label\n1,right\n"), "right", datatransfer.ModeCreate, mapping, target, secrets)
	if result, err := run(rightPlan, rightConfirmation); err != nil || result.RowsCommitted != 1 || count("right") != 1 {
		t.Fatalf("create right result=%+v err=%v count=%d", result, err, count("right"))
	}

	remap := []datatransfer.ColumnMapping{{TargetColumn: "label"}, {TargetColumn: "id"}, {TargetColumn: ""}}
	remapPlan, remapConfirmation := preflight(writeCSV("label,id,ignored\nleft2,2,skip\n"), "left", datatransfer.ModeAppend, remap, target, secrets)
	if result, err := run(remapPlan, remapConfirmation); err != nil || result.RowsCommitted != 1 || count("left") != 2 || count("right") != 1 {
		t.Fatalf("remap result=%+v err=%v left=%d right=%d", result, err, count("left"), count("right"))
	}
	var leftLabel string
	if err := verify.QueryRowContext(ctx, "SELECT label FROM "+sqlQualifiedForImport("dbo", "left")+" WHERE id=2").Scan(&leftLabel); err != nil || leftLabel != "left2" {
		t.Fatalf("remapped label=%q err=%v", leftLabel, err)
	}

	replacePlan, replaceConfirmation := preflight(writeCSV("id,label\n3,replaced\n"), "left", datatransfer.ModeReplace, mapping, target, secrets)
	if result, err := run(replacePlan, replaceConfirmation); err != nil || result.RowsCommitted != 1 || count("left") != 1 || count("right") != 1 {
		t.Fatalf("replace result=%+v err=%v left=%d right=%d", result, err, count("left"), count("right"))
	}
	emptyPlan, emptyConfirmation := preflight(writeCSV("id,label\n"), "left", datatransfer.ModeReplace, mapping, target, secrets)
	if result, err := run(emptyPlan, emptyConfirmation); err != nil || result.RowsRead != 0 || count("left") != 0 || count("right") != 1 {
		t.Fatalf("empty replace result=%+v err=%v left=%d right=%d", result, err, count("left"), count("right"))
	}

	login := "opstool_import_ro_" + strings.TrimPrefix(name, "import_matrix_")
	password := fixturePassword()
	if err := fixture.exec(ctx, "CREATE LOGIN "+sqlIdentForImport(login)+" WITH PASSWORD = "+fixtureSQLString(password)+", CHECK_POLICY = OFF;"); err != nil {
		t.Fatal(err)
	}
	if _, err := verify.ExecContext(ctx, "CREATE USER "+sqlIdentForImport(login)+" FOR LOGIN "+sqlIdentForImport(login)+"; GRANT SELECT ON "+sqlQualifiedForImport("dbo", "right")+" TO "+sqlIdentForImport(login)+";"); err != nil {
		t.Fatal(err)
	}
	readOnlyTarget := target
	readOnlyTarget.ConnectUser = login
	readOnlySecrets := core.Secrets{"username": login, "password": password}
	if _, err := datatransfer.Preflight(ctx, a, readOnlySecrets, datatransfer.PreflightOptions{
		Source: datatransfer.SourceOptions{Path: writeCSV("id,label\n2,denied\n")}, Target: readOnlyTarget, Schema: "dbo", Table: "right", Mode: datatransfer.ModeAppend, Mapping: mapping,
	}); err == nil || !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("permission error=%v", err)
	}
	if count("right") != 1 {
		t.Fatalf("permission denial changed right table: %d", count("right"))
	}

	driftPlan, driftConfirmation := preflight(writeCSV("id,label\n4,four\n"), "left", datatransfer.ModeAppend, mapping, target, secrets)
	if _, err := verify.ExecContext(ctx, "ALTER TABLE "+sqlQualifiedForImport("dbo", "left")+" ADD extra nvarchar(50) NULL"); err != nil {
		t.Fatal(err)
	}
	if result, err := run(driftPlan, driftConfirmation); err == nil || result.Transaction != datatransfer.TransactionRolledBack || count("left") != 0 {
		t.Fatalf("drift result=%+v err=%v count=%d", result, err, count("left"))
	}
}

func sqlIdentForImport(name string) string {
	return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
}

func sqlQualifiedForImport(schema, table string) string {
	return sqlIdentForImport(schema) + "." + sqlIdentForImport(table)
}
