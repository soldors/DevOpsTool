package datatransfer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
)

type fakeImportSession struct {
	description   TableDescription
	statements    []string
	args          [][]any
	insertCount   int
	failInsertAt  int
	execErr       error
	commitErr     error
	rollbackErr   error
	commitCalls   int
	rollbackCalls int
	lockCalls     int
	closeCalls    int
}

func (s *fakeImportSession) InspectImportTable(context.Context, string, string) (TableDescription, error) {
	return s.description, nil
}

func (s *fakeImportSession) LockImportTable(context.Context, string, string) error {
	s.lockCalls++
	s.statements = append(s.statements, "LOCK")
	return nil
}

func (s *fakeImportSession) ExecImport(_ context.Context, statement string, args []any) error {
	s.statements = append(s.statements, statement)
	s.args = append(s.args, append([]any(nil), args...))
	if strings.HasPrefix(statement, "INSERT") {
		s.insertCount++
		if s.insertCount == s.failInsertAt {
			return s.execErr
		}
	}
	return nil
}

func (s *fakeImportSession) CommitImport(context.Context) error {
	s.commitCalls++
	return s.commitErr
}

func (s *fakeImportSession) RollbackImport(context.Context) error {
	s.rollbackCalls++
	return s.rollbackErr
}

func (s *fakeImportSession) CloseImport() error {
	s.closeCalls++
	return nil
}

type fakeImportBackend struct {
	session       *fakeImportSession
	openCalls     int
	transactional bool
}

func (b *fakeImportBackend) OpenImport(_ context.Context, _ *Plan, _ core.Secrets, transactional bool) (ImportSession, error) {
	b.openCalls++
	b.transactional = transactional
	return b.session, nil
}

func importPlanForTest(t *testing.T, content string, mode ImportMode, transaction TransactionMode, description TableDescription) (*Plan, *Confirmation, *fakeImportBackend) {
	t.Helper()
	path := writeImportCSV(t, content)
	target := importTestTarget(core.DriverPostgres)
	plan, err := Preflight(context.Background(), &fakeImportInspector{description: description}, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: path}, Target: target, Schema: "public", Table: "t", Mode: mode,
		Mapping: []ColumnMapping{{TargetColumn: "id"}, {TargetColumn: "label"}}, BatchRows: 1, Transaction: transaction,
	})
	if err != nil {
		t.Fatal(err)
	}
	confirmation, err := plan.Confirm(target, mode == ModeReplace)
	if err != nil {
		t.Fatal(err)
	}
	backend := &fakeImportBackend{session: &fakeImportSession{description: description}}
	return plan, confirmation, backend
}

func TestExecuteImportCreateFailureRollsBackDDLAndRows(t *testing.T) {
	plan, confirmation, backend := importPlanForTest(t, "id,label\n1,one\n2,two\n3,three\n", ModeCreate, TransactionFull, TableDescription{})
	backend.session.failInsertAt = 2
	backend.session.execErr = errors.New("sensitive-value must not be shown")
	result, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, backend, nil)
	if err == nil || strings.Contains(err.Error(), "sensitive-value") {
		t.Fatalf("unsafe error: %v", err)
	}
	if result.State != ImportFailed || result.Transaction != TransactionRolledBack || result.RowsCommitted != 0 {
		t.Fatalf("result=%+v", result)
	}
	if result.RowsRead != 2 || result.RowsAttempted != 2 || result.RowsStaged != 1 || result.RowsFailed != 1 {
		t.Fatalf("counters=%+v", result)
	}
	if backend.session.rollbackCalls != 1 || backend.session.commitCalls != 0 || !backend.transactional {
		t.Fatalf("session=%+v transactional=%v", backend.session, backend.transactional)
	}
	if len(backend.session.statements) != 3 || !strings.HasPrefix(backend.session.statements[0], "CREATE TABLE") || !strings.HasPrefix(backend.session.statements[2], "INSERT") {
		t.Fatalf("statements=%v", backend.session.statements)
	}
	if backend.session.closeCalls != 1 {
		t.Fatalf("close calls=%d", backend.session.closeCalls)
	}
}

func TestExecuteImportFirstBatchFailureRollsBackBeforeStagedRows(t *testing.T) {
	plan, confirmation, backend := importPlanForTest(t, "id,label\n1,one\n2,two\n", ModeCreate, TransactionFull, TableDescription{})
	backend.session.failInsertAt = 1
	backend.session.execErr = errors.New("first batch failed")
	result, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, backend, nil)
	if err == nil || result.Transaction != TransactionRolledBack || result.RowsStaged != 0 || result.RowsFailed != 1 || result.RowsAttempted != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestExecuteImportCancellationDuringCommitIsUnknown(t *testing.T) {
	plan, confirmation, backend := importPlanForTest(t, "id,label\n1,one\n", ModeCreate, TransactionFull, TableDescription{})
	backend.session.commitErr = context.Canceled
	result, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, backend, nil)
	if err == nil || !core.IsKind(err, core.ErrCanceled) || result.State != ImportCanceled || result.Transaction != TransactionCommitUnknown || result.RowsUnknown != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if backend.session.rollbackCalls != 0 {
		t.Fatalf("rollback after commit attempt=%d", backend.session.rollbackCalls)
	}
}

func TestExecuteImportReplaceLocksAndRollsBackClearWithInsert(t *testing.T) {
	description := TableDescription{Exists: true, Kind: "table", Columns: []TableColumn{
		{Name: "id", TypeName: "integer", Ordinal: 1, Nullable: true, CanInsert: true},
		{Name: "label", TypeName: "text", Ordinal: 2, Nullable: true, CanInsert: true},
	}}
	plan, confirmation, backend := importPlanForTest(t, "id,label\n1,one\n2,two\n", ModeReplace, TransactionFull, description)
	backend.session.failInsertAt = 2
	backend.session.execErr = errors.New("insert failed")
	result, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, backend, nil)
	if err == nil || result.Transaction != TransactionRolledBack {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if backend.session.lockCalls != 1 || len(backend.session.statements) != 4 || backend.session.statements[0] != "LOCK" || !strings.HasPrefix(backend.session.statements[1], "TRUNCATE TABLE") {
		t.Fatalf("statements=%v lock=%d", backend.session.statements, backend.session.lockCalls)
	}
}

func TestExecuteImportCommitFailureIsUnknownAndDoesNotRollback(t *testing.T) {
	plan, confirmation, backend := importPlanForTest(t, "id,label\n1,one\n2,two\n", ModeCreate, TransactionFull, TableDescription{})
	backend.session.commitErr = errors.New("connection lost during commit")
	result, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, backend, nil)
	if err == nil || !core.IsKind(err, core.ErrState) || !strings.Contains(err.Error(), "提交结果未知") {
		t.Fatalf("err=%v", err)
	}
	if result.Transaction != TransactionCommitUnknown || result.RowsCommitted != 0 || result.RowsUnknown != 2 {
		t.Fatalf("result=%+v", result)
	}
	if backend.session.rollbackCalls != 0 || backend.session.commitCalls != 1 {
		t.Fatalf("commit=%d rollback=%d", backend.session.commitCalls, backend.session.rollbackCalls)
	}
}

func TestExecuteImportCancellationBeforeCommitRollsBack(t *testing.T) {
	plan, confirmation, backend := importPlanForTest(t, "id,label\n1,one\n2,two\n", ModeCreate, TransactionFull, TableDescription{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result, err := ExecuteImport(ctx, ImportRequest{Plan: plan, Confirmation: confirmation}, backend, func(progress ImportProgress) {
		if progress.RowsStaged == 1 {
			cancel()
		}
	})
	if err == nil || !core.IsKind(err, core.ErrCanceled) || result.State != ImportCanceled || result.Transaction != TransactionRolledBack {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if result.RowsCommitted != 0 || result.RowsAttempted != 1 || backend.session.commitCalls != 0 || backend.session.rollbackCalls != 1 {
		t.Fatalf("result=%+v session=%+v", result, backend.session)
	}
}

func TestExecuteImportPerBatchFailureKeepsKnownCommitsAndUnknownBatch(t *testing.T) {
	description := TableDescription{Exists: true, Kind: "table", Columns: []TableColumn{
		{Name: "id", TypeName: "integer", Ordinal: 1, Nullable: true, CanInsert: true},
		{Name: "label", TypeName: "text", Ordinal: 2, Nullable: true, CanInsert: true},
	}}
	plan, confirmation, backend := importPlanForTest(t, "id,label\n1,one\n2,two\n3,three\n", ModeAppend, TransactionPerBatch, description)
	backend.session.failInsertAt = 2
	backend.session.execErr = errors.New("connection lost")
	result, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, backend, nil)
	if err == nil || result.Transaction != TransactionPartialUnknown {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if result.RowsCommitted != 1 || result.RowsUnknown != 1 || result.RowsAttempted != 2 || backend.transactional {
		t.Fatalf("result=%+v transactional=%v", result, backend.transactional)
	}
	if backend.session.rollbackCalls != 0 || backend.session.lockCalls != 0 {
		t.Fatalf("session=%+v", backend.session)
	}
}

func TestExecuteImportPerBatchCancellationReportsPartialCommit(t *testing.T) {
	description := TableDescription{Exists: true, Kind: "table", Columns: []TableColumn{
		{Name: "id", TypeName: "integer", Ordinal: 1, Nullable: true, CanInsert: true},
		{Name: "label", TypeName: "text", Ordinal: 2, Nullable: true, CanInsert: true},
	}}
	plan, confirmation, backend := importPlanForTest(t, "id,label\n1,one\n2,two\n", ModeAppend, TransactionPerBatch, description)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result, err := ExecuteImport(ctx, ImportRequest{Plan: plan, Confirmation: confirmation}, backend, func(progress ImportProgress) {
		if progress.RowsCommitted == 1 {
			cancel()
		}
	})
	if err == nil || !core.IsKind(err, core.ErrCanceled) || result.Transaction != TransactionPartialCommitted || result.RowsCommitted != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestExecuteImportRollbackFailureIsUnknown(t *testing.T) {
	plan, confirmation, backend := importPlanForTest(t, "id,label\n1,one\n2,two\n", ModeCreate, TransactionFull, TableDescription{})
	backend.session.failInsertAt = 2
	backend.session.execErr = errors.New("insert failed")
	backend.session.rollbackErr = errors.New("rollback failed")
	result, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, backend, nil)
	if err == nil || result.Transaction != TransactionRollbackUnknown || result.RowsUnknown != 1 || result.RowsCommitted != 0 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if !strings.Contains(result.Notice, "回滚结果未知") {
		t.Fatalf("notice=%q", result.Notice)
	}
}

func TestExecuteImportCanceledBeforeOpenDoesNotConnect(t *testing.T) {
	plan, confirmation, backend := importPlanForTest(t, "id,label\n1,one\n", ModeCreate, TransactionFull, TableDescription{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := ExecuteImport(ctx, ImportRequest{Plan: plan, Confirmation: confirmation}, backend, nil)
	if err == nil || !core.IsKind(err, core.ErrCanceled) || result.Transaction != TransactionNotStarted || backend.openCalls != 0 {
		t.Fatalf("result=%+v err=%v open=%d", result, err, backend.openCalls)
	}
}

func TestExecuteImportSourceDriftRejectedBeforeOpen(t *testing.T) {
	plan, confirmation, backend := importPlanForTest(t, "id,label\n1,one\n", ModeCreate, TransactionFull, TableDescription{})
	if err := os.WriteFile(plan.Source().Path, []byte("id,label\n2,two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, backend, nil)
	if err == nil || result.Transaction != TransactionNotStarted || backend.openCalls != 0 {
		t.Fatalf("result=%+v err=%v open=%d", result, err, backend.openCalls)
	}
}

func TestExecuteImportEmptyReplaceCommitsClearOnly(t *testing.T) {
	description := TableDescription{Exists: true, Kind: "table", Columns: []TableColumn{
		{Name: "id", TypeName: "integer", Ordinal: 1, Nullable: true, CanInsert: true},
		{Name: "label", TypeName: "text", Ordinal: 2, Nullable: true, CanInsert: true},
	}}
	plan, confirmation, backend := importPlanForTest(t, "id,label\n", ModeReplace, TransactionFull, description)
	result, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, backend, nil)
	if err != nil || result.Transaction != TransactionCommitted || result.RowsRead != 0 || result.RowsCommitted != 0 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if backend.session.commitCalls != 1 || len(backend.session.statements) != 2 || backend.session.statements[0] != "LOCK" || !strings.HasPrefix(backend.session.statements[1], "TRUNCATE TABLE") {
		t.Fatalf("statements=%v", backend.session.statements)
	}
}

func TestExecuteImportWideTableUsesParameterBudget(t *testing.T) {
	columns := make([]string, 10)
	mapping := make([]ColumnMapping, 10)
	for i := range columns {
		columns[i] = "c" + string(rune('a'+i))
		mapping[i].TargetColumn = columns[i]
	}
	var content strings.Builder
	content.WriteString(strings.Join(columns, ",") + "\n")
	for row := 0; row < 500; row++ {
		content.WriteString(strings.TrimSuffix(strings.Repeat("value,", len(columns)), ",") + "\n")
	}
	path := filepath.Join(t.TempDir(), "wide.csv")
	if err := os.WriteFile(path, []byte(content.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	target := importTestTarget(core.DriverMSSQL)
	plan, err := Preflight(context.Background(), &fakeImportInspector{}, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: path}, Target: target, Schema: "dbo", Table: "wide", Mode: ModeCreate, Mapping: mapping, BatchRows: 500,
	})
	if err != nil {
		t.Fatal(err)
	}
	confirmation, err := plan.Confirm(target, false)
	if err != nil {
		t.Fatal(err)
	}
	backend := &fakeImportBackend{session: &fakeImportSession{}}
	result, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, backend, nil)
	if err != nil || result.RowsCommitted != 500 || backend.session.insertCount != 3 {
		t.Fatalf("result=%+v err=%v batches=%d", result, err, backend.session.insertCount)
	}
	maxArgs := 0
	for _, args := range backend.session.args {
		if len(args) > maxArgs {
			maxArgs = len(args)
		}
	}
	if maxArgs != 2000 {
		t.Fatalf("maxArgs=%d", maxArgs)
	}
}

func TestExecuteImportSplitsOversizedByteBatch(t *testing.T) {
	value := strings.Repeat("x", 3<<20)
	path := writeImportCSV(t, "value\n"+value+"\n"+value+"\n")
	target := importTestTarget(core.DriverPostgres)
	plan, err := Preflight(context.Background(), &fakeImportInspector{}, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: path}, Target: target, Schema: "public", Table: "large", Mode: ModeCreate,
		Mapping: []ColumnMapping{{TargetColumn: "value"}}, BatchRows: 500, PreviewLimit: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	confirmation, err := plan.Confirm(target, false)
	if err != nil {
		t.Fatal(err)
	}
	backend := &fakeImportBackend{session: &fakeImportSession{}}
	result, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, backend, nil)
	if err != nil || result.RowsCommitted != 2 || backend.session.insertCount != 2 {
		t.Fatalf("result=%+v err=%v batches=%d", result, err, backend.session.insertCount)
	}
}

func TestImportProgressKeepsFullTransactionUncommittedUntilResult(t *testing.T) {
	plan, confirmation, backend := importPlanForTest(t, "id,label\n1,one\n2,two\n", ModeCreate, TransactionFull, TableDescription{})
	var progress []ImportProgress
	result, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, backend, func(update ImportProgress) {
		progress = append(progress, update)
	})
	if err != nil || result.RowsCommitted != 2 || len(progress) != 3 {
		t.Fatalf("result=%+v err=%v progress=%+v", result, err, progress)
	}
	for i, update := range progress {
		if update.RunID != result.RunID || update.PlanID != result.PlanID || update.Target != result.Target || update.RowsCommitted != 0 {
			t.Fatalf("progress[%d]=%+v result=%+v", i, update, result)
		}
	}
	if progress[0].RowsStaged != 1 || progress[1].RowsStaged != 2 || progress[2].Phase != ImportCommitting || progress[2].RowsStaged != 2 {
		t.Fatalf("progress=%+v", progress)
	}
	second, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, backend, nil)
	if err != nil || second.RunID == result.RunID {
		t.Fatalf("second run=%+v err=%v first=%s", second, err, result.RunID)
	}
}

func TestBuildImportInsertSQLUsesDialectPlaceholders(t *testing.T) {
	pg := buildImportInsertSQL(core.DriverPostgres, "public", "t", []string{"id", "label"}, 2, 1)
	if pg != `INSERT INTO "public"."t" ("id", "label") VALUES ($1, $2), ($3, $4)` {
		t.Fatalf("pg=%s", pg)
	}
	ms := buildImportInsertSQL(core.DriverMSSQL, "dbo", "t", []string{"id", "label"}, 1, 7)
	if ms != `INSERT INTO [dbo].[t] ([id], [label]) VALUES (@p7, @p8)` {
		t.Fatalf("mssql=%s", ms)
	}
}
