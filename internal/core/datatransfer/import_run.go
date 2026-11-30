package datatransfer

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sqlident"
)

const (
	ImportBatchByteLimit  = 4 << 20
	importRollbackTimeout = 5 * time.Second
)

type ImportRequest struct {
	Plan         *Plan
	Confirmation *Confirmation
	Secrets      core.Secrets
}

type ImportRunner interface {
	RunImport(ctx context.Context, request ImportRequest, progress func(ImportProgress)) (ImportResult, error)
}

type ImportBackend interface {
	OpenImport(ctx context.Context, plan *Plan, secrets core.Secrets, transactional bool) (ImportSession, error)
}

type ImportSession interface {
	InspectImportTable(ctx context.Context, schema, table string) (TableDescription, error)
	LockImportTable(ctx context.Context, schema, table string) error
	ExecImport(ctx context.Context, statement string, args []any) error
	CommitImport(ctx context.Context) error
	RollbackImport(ctx context.Context) error
	CloseImport() error
}

type ImportState string

const (
	ImportRunning   ImportState = "running"
	ImportSucceeded ImportState = "succeeded"
	ImportFailed    ImportState = "failed"
	ImportCanceled  ImportState = "canceled"
)

type ImportTransactionState string

const (
	TransactionNotStarted       ImportTransactionState = "not-started"
	TransactionActive           ImportTransactionState = "active"
	TransactionAutocommit       ImportTransactionState = "autocommit"
	TransactionCommitted        ImportTransactionState = "committed"
	TransactionRolledBack       ImportTransactionState = "rolled-back"
	TransactionPartialCommitted ImportTransactionState = "partial-committed"
	TransactionCommitUnknown    ImportTransactionState = "commit-unknown"
	TransactionRollbackUnknown  ImportTransactionState = "rollback-unknown"
	TransactionPartialUnknown   ImportTransactionState = "partial-unknown"
)

type ImportPhase string

const (
	ImportPreparing  ImportPhase = "preparing"
	ImportReading    ImportPhase = "reading"
	ImportCommitting ImportPhase = "committing"
)

type ImportBatchRange struct {
	Number          int
	Rows            int
	FirstSourceLine int
	LastSourceLine  int
}

type ImportResult struct {
	RunID          core.RunID
	PlanID         [32]byte
	Target         core.Target
	State          ImportState
	Transaction    ImportTransactionState
	Phase          ImportPhase
	RowsRead       int
	RowsAttempted  int
	RowsStaged     int
	RowsCommitted  int
	RowsSkipped    int
	RowsFailed     int
	RowsUnknown    int
	Batches        int
	BlankRows      int
	LastSourceLine int
	FailedBatch    *ImportBatchRange
	Notice         string
	StartedAt      time.Time
	FinishedAt     time.Time
}

type ImportProgress struct {
	RunID          core.RunID
	PlanID         [32]byte
	Target         core.Target
	Phase          ImportPhase
	RowsRead       int
	RowsAttempted  int
	RowsStaged     int
	RowsCommitted  int
	RowsSkipped    int
	RowsFailed     int
	RowsUnknown    int
	Batches        int
	LastSourceLine int
}

type importBatch struct {
	args      []any
	rows      int
	bytes     int
	firstLine int
	lastLine  int
}

func ExecuteImport(ctx context.Context, request ImportRequest, backend ImportBackend, progress func(ImportProgress)) (ImportResult, error) {
	result := ImportResult{RunID: core.NewRunID(), State: ImportRunning, Phase: ImportPreparing, StartedAt: time.Now()}
	finish := func(state ImportState, transaction ImportTransactionState) (ImportResult, error) {
		result.State = state
		result.Transaction = transaction
		result.FinishedAt = time.Now()
		return result, nil
	}
	if backend == nil {
		result.State = ImportFailed
		result.Transaction = TransactionNotStarted
		result.FinishedAt = time.Now()
		return result, core.NewError(core.ErrInvalid, "datatransfer.import", "缺少导入后端", nil)
	}
	plan := request.Plan
	if plan == nil {
		result.State = ImportFailed
		result.Transaction = TransactionNotStarted
		result.FinishedAt = time.Now()
		return result, core.NewError(core.ErrInvalid, "datatransfer.import", "导入计划不能为空", nil)
	}
	result.PlanID = plan.ID()
	result.Target = plan.Target()
	result.BlankRows = plan.BlankRows()
	if err := ctx.Err(); err != nil {
		result.State = importErrorState(ctx, err)
		result.Transaction = TransactionNotStarted
		result.FinishedAt = time.Now()
		return result, classifyImportError(err, "datatransfer.import.start")
	}
	if err := plan.ValidateConfirmation(request.Confirmation, plan.Target()); err != nil {
		result.State = ImportFailed
		result.Transaction = TransactionNotStarted
		result.FinishedAt = time.Now()
		return result, err
	}
	if err := plan.ValidateSource(); err != nil {
		result.State = ImportFailed
		result.Transaction = TransactionNotStarted
		result.FinishedAt = time.Now()
		return result, err
	}
	snapshotPath, cleanupSource, err := snapshotImportSource(ctx, plan)
	if err != nil {
		result.State = importErrorState(ctx, err)
		result.Transaction = TransactionNotStarted
		result.FinishedAt = time.Now()
		return result, classifyImportError(err, "datatransfer.import.source")
	}
	defer cleanupSource()
	plan = plan.withSourcePath(snapshotPath)

	fullTransaction := plan.Transaction() == TransactionFull
	session, err := backend.OpenImport(ctx, plan, request.Secrets, fullTransaction)
	if err != nil {
		result.State = importErrorState(ctx, err)
		result.Transaction = TransactionNotStarted
		result.FinishedAt = time.Now()
		return result, classifyImportError(err, "datatransfer.import.open")
	}
	defer func() { _ = session.CloseImport() }()
	if fullTransaction {
		result.Transaction = TransactionActive
	} else {
		result.Transaction = TransactionAutocommit
	}

	emit := func() {
		if progress == nil {
			return
		}
		progress(ImportProgress{
			RunID: result.RunID, PlanID: result.PlanID, Target: result.Target, Phase: result.Phase,
			RowsRead: result.RowsRead, RowsAttempted: result.RowsAttempted, RowsStaged: result.RowsStaged,
			RowsCommitted: result.RowsCommitted, RowsSkipped: result.RowsSkipped, RowsFailed: result.RowsFailed,
			RowsUnknown: result.RowsUnknown, Batches: result.Batches, LastSourceLine: result.LastSourceLine,
		})
	}
	fail := func(err error, op string) (ImportResult, error) {
		result.State = importErrorState(ctx, err)
		if fullTransaction {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), importRollbackTimeout)
			defer cancel()
			if rollbackErr := session.RollbackImport(cleanupCtx); rollbackErr == nil {
				result.Transaction = TransactionRolledBack
				result.RowsCommitted = 0
			} else {
				result.Transaction = TransactionRollbackUnknown
				result.RowsCommitted = 0
				result.RowsUnknown = result.RowsStaged
				result.Notice = "回滚结果未知，请独立核对目标表"
				kind := core.KindOf(err)
				if errors.Is(err, context.Canceled) {
					kind = core.ErrCanceled
				} else if errors.Is(err, context.DeadlineExceeded) {
					kind = core.ErrTimeout
				}
				err = core.NewError(kind, op, "导入失败且回滚结果未知，请独立核对目标表", err)
			}
		} else {
			switch {
			case result.RowsUnknown > 0 && result.RowsCommitted > 0:
				result.Transaction = TransactionPartialUnknown
				result.Notice = "部分批次已提交，失败批次结果未知，请独立核对目标表"
			case result.RowsUnknown > 0:
				result.Transaction = TransactionCommitUnknown
				result.Notice = "批次提交结果未知，请独立核对目标表"
			case result.RowsCommitted > 0:
				result.Transaction = TransactionPartialCommitted
				result.Notice = "导入未完成，已提交批次保留"
			default:
				result.Transaction = TransactionNotStarted
			}
		}
		result.FinishedAt = time.Now()
		return result, classifyImportError(err, op)
	}

	if plan.Mode() != ModeCreate && fullTransaction {
		if err := session.LockImportTable(ctx, plan.Schema(), plan.Table()); err != nil {
			return fail(err, "datatransfer.import.lock")
		}
	}
	description, err := session.InspectImportTable(ctx, plan.Schema(), plan.Table())
	if err != nil {
		return fail(err, "datatransfer.import.inspect")
	}
	if err := plan.ValidateTable(description); err != nil {
		return fail(err, "datatransfer.import.inspect")
	}
	if plan.Mode() == ModeCreate {
		if err := session.ExecImport(ctx, plan.CreateSQL(), nil); err != nil {
			return fail(err, "datatransfer.import.create")
		}
	} else if plan.Mode() == ModeReplace {
		statement := sqlident.TruncateSQL(string(plan.Target().Driver), plan.Schema(), plan.Table())
		if err := session.ExecImport(ctx, statement, nil); err != nil {
			return fail(err, "datatransfer.import.clear")
		}
	}

	mappedSources := make([]int, 0, len(plan.columns))
	for sourceIndex, mapping := range plan.mapping {
		if mapping.TargetColumn != "" {
			mappedSources = append(mappedSources, sourceIndex)
		}
	}
	if len(mappedSources) != len(plan.columns) {
		return fail(core.NewError(core.ErrInvalid, "datatransfer.import", "导入计划列映射无效", nil), "datatransfer.import.mapping")
	}
	batchRows := BatchRowsForParams(len(plan.columns), string(plan.Target().Driver), plan.BatchRows())
	if batchRows < 1 {
		return fail(core.NewError(core.ErrInvalid, "datatransfer.import", "导入批次参数预算无效", nil), "datatransfer.import.batch")
	}
	batch := importBatch{}
	flush := func() error {
		if batch.rows == 0 {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		result.RowsAttempted += batch.rows
		result.Batches++
		statement := buildImportInsertSQL(plan.Target().Driver, plan.Schema(), plan.Table(), plan.columns, batch.rows, 1)
		err := session.ExecImport(ctx, statement, batch.args)
		if err != nil {
			result.FailedBatch = &ImportBatchRange{Number: result.Batches, Rows: batch.rows, FirstSourceLine: batch.firstLine, LastSourceLine: batch.lastLine}
			if fullTransaction {
				result.RowsFailed += batch.rows
			} else {
				result.RowsUnknown += batch.rows
			}
			emit()
			return err
		}
		if fullTransaction {
			result.RowsStaged += batch.rows
		} else {
			result.RowsCommitted += batch.rows
		}
		batch = importBatch{}
		emit()
		return nil
	}

	result.Phase = ImportReading
	dataRow := 0
	headers, err := walkSource(ctx, plan.Source(), func(row []string, line int) error {
		dataRow++
		result.LastSourceLine = line
		if dataRow < plan.rowRange.First || (plan.rowRange.Last > 0 && dataRow > plan.rowRange.Last) {
			return nil
		}
		values, present, err := normalizeSourceRow(row, len(plan.headers), line)
		if err != nil {
			return err
		}
		if allEmpty(values) {
			result.RowsSkipped++
			return nil
		}
		result.RowsRead++
		args := make([]any, len(plan.columns))
		rowBytes := 0
		for columnIndex, sourceIndex := range mappedSources {
			value := values[sourceIndex]
			if !present[sourceIndex] || (value == "" && plan.EmptyStrings() == EmptyAsNull) {
				args[columnIndex] = nil
				continue
			}
			args[columnIndex] = value
			rowBytes += len(value)
		}
		if batch.rows > 0 && (batch.rows >= batchRows || batch.bytes+rowBytes > ImportBatchByteLimit) {
			if err := flush(); err != nil {
				return err
			}
		}
		if batch.rows == 0 {
			batch.firstLine = line
		}
		batch.lastLine = line
		batch.args = append(batch.args, args...)
		batch.rows++
		batch.bytes += rowBytes
		if batch.rows >= batchRows || batch.bytes >= ImportBatchByteLimit {
			if err := flush(); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return fail(err, "datatransfer.import.source")
		}
		return fail(core.NewError(core.ErrInvalid, "datatransfer.import.source", "源文件解析失败", err), "datatransfer.import.source")
	}
	currentSource, err := fingerprintSource(plan.Source().Path)
	if err != nil {
		return fail(core.NewError(core.ErrState, "datatransfer.import.source", "源文件复核失败，请重新预检", err), "datatransfer.import.source")
	}
	if currentSource.Size != plan.SourceFingerprint().Size || currentSource.SHA256 != plan.SourceFingerprint().SHA256 {
		return fail(core.NewError(core.ErrState, "datatransfer.import.source", "导入期间源文件发生变化，请重新预检", nil), "datatransfer.import.source")
	}
	if !slices.Equal(headers, plan.headers) {
		return fail(core.NewError(core.ErrState, "datatransfer.import.source", "源文件表头已变化，请重新预检", nil), "datatransfer.import.source")
	}
	if err := flush(); err != nil {
		return fail(err, "datatransfer.import.insert")
	}
	if err := ctx.Err(); err != nil {
		return fail(err, "datatransfer.import.cancel")
	}

	if fullTransaction {
		result.Phase = ImportCommitting
		emit()
		if err := session.CommitImport(ctx); err != nil {
			result.State = importErrorState(ctx, err)
			result.Transaction = TransactionCommitUnknown
			result.RowsCommitted = 0
			result.RowsUnknown = result.RowsStaged
			result.Notice = "提交结果未知，请独立核对目标表"
			result.FinishedAt = time.Now()
			kind := core.ErrState
			if errors.Is(err, context.Canceled) {
				kind = core.ErrCanceled
			} else if errors.Is(err, context.DeadlineExceeded) {
				kind = core.ErrTimeout
			}
			return result, core.NewError(kind, "datatransfer.import.commit", "提交结果未知，请独立核对目标表", err)
		}
		result.RowsCommitted = result.RowsStaged
		result.Transaction = TransactionCommitted
	} else {
		result.Transaction = TransactionCommitted
	}
	return finish(ImportSucceeded, result.Transaction)
}

func buildImportInsertSQL(driver core.Driver, schema, table string, columns []string, rowCount, firstArgument int) string {
	var b strings.Builder
	b.WriteString("INSERT INTO ")
	b.WriteString(sqlident.QuoteQualified(string(driver), schema, table))
	b.WriteString(" (")
	b.WriteString(sqlident.ColumnList(string(driver), columns))
	b.WriteString(") VALUES ")
	argument := firstArgument
	for row := 0; row < rowCount; row++ {
		if row > 0 {
			b.WriteString(", ")
		}
		b.WriteByte('(')
		for column := range columns {
			if column > 0 {
				b.WriteString(", ")
			}
			if driver == core.DriverMSSQL {
				fmt.Fprintf(&b, "@p%d", argument)
			} else {
				fmt.Fprintf(&b, "$%d", argument)
			}
			argument++
		}
		b.WriteByte(')')
	}
	return b.String()
}

func importErrorState(ctx context.Context, err error) ImportState {
	if errors.Is(err, context.Canceled) {
		return ImportCanceled
	}
	if ctx.Err() != nil {
		return ImportCanceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ImportCanceled
	}
	return ImportFailed
}

func classifyImportError(err error, op string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return core.NewError(core.ErrCanceled, op, "导入已取消", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return core.NewError(core.ErrTimeout, op, "导入已超时", err)
	}
	var coreErr *core.Error
	if errors.As(err, &coreErr) {
		return err
	}
	return core.NewError(core.ErrInternal, op, "导入失败", err)
}
