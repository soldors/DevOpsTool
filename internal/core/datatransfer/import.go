package datatransfer

import (
	"context"
	"fmt"
	"strings"

	"opstool/internal/core/sqlident"
)

// ImportExecer 是流式导入所需的数据库执行面。事务由调用方开启和提交；
// 导入器只在 UseTx 时调用保存点方法。非事务模式下保存点方法可为空实现。
type ImportExecer interface {
	Exec(ctx context.Context, query string, args ...any) error
	Savepoint(ctx context.Context, name string) error
	RollbackTo(ctx context.Context, name string) error
	Release(ctx context.Context, name string) error
}

// ImportOptions 控制流式导入的批次、事务和错误策略。
type ImportOptions struct {
	Dialect         string
	Qualified       string
	Columns         []string
	Batch           int
	UseTx           bool
	ContinueOnError bool
	Progress        func(done, skipped int, msg string)
	RowError        func(line int, err error)
}

const (
	importBatchSavepoint = "opstool_import_batch"
	importRowSavepoint   = "opstool_import_row"
)

// ImportStream 逐行消费 rows 回调并分批写入；内存占用只与批次大小相关。
// rows 通过 yield 交付一行及其源行号，yield 返回错误时 rows 应停止读取。
// 批次失败且 ContinueOnError 时回滚到批次保存点并逐行重试，以定位坏行；
// 这样 PostgreSQL 事务不会因一条坏行进入 aborted 状态而拖垮后续批次。
func ImportStream(ctx context.Context, ex ImportExecer, opt ImportOptions, rows func(yield func(row []string, line int) error) error) (int, error) {
	if rows == nil || len(opt.Columns) == 0 {
		return 0, nil
	}
	if opt.Batch < 1 {
		opt.Batch = 500
	}
	if limit := BatchRowsForParams(len(opt.Columns), opt.Dialect, opt.Batch); limit > 0 && limit < opt.Batch {
		opt.Batch = limit
	}
	var batch [][]string
	var lines []int
	written, skipped := 0, 0
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if opt.UseTx {
			if err := ex.Savepoint(ctx, importBatchSavepoint); err != nil {
				return err
			}
		}
		err := ex.Exec(ctx, BuildInsertSQL(opt.Dialect, opt.Qualified, opt.Columns, len(batch)), insertArgs(batch, len(opt.Columns))...)
		if err == nil {
			written += len(batch)
			if opt.UseTx {
				if err := ex.Release(ctx, importBatchSavepoint); err != nil {
					return err
				}
			}
			if opt.Progress != nil {
				opt.Progress(written, skipped, "")
			}
			batch, lines = batch[:0], lines[:0]
			return nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if !opt.ContinueOnError {
			return err
		}
		if opt.UseTx {
			if err := ex.RollbackTo(ctx, importBatchSavepoint); err != nil {
				return err
			}
			if err := ex.Release(ctx, importBatchSavepoint); err != nil {
				return err
			}
		}
		for i, row := range batch {
			line := lines[i]
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			if opt.UseTx {
				if err := ex.Savepoint(ctx, importRowSavepoint); err != nil {
					return err
				}
			}
			rowErr := ex.Exec(ctx, BuildInsertSQL(opt.Dialect, opt.Qualified, opt.Columns, 1), insertArgs([][]string{row}, len(opt.Columns))...)
			if rowErr != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return ctxErr
				}
				skipped++
				if opt.UseTx {
					_ = ex.RollbackTo(ctx, importRowSavepoint)
					_ = ex.Release(ctx, importRowSavepoint)
				}
				if opt.RowError != nil {
					opt.RowError(line, rowErr)
				}
				continue
			}
			written++
			if opt.UseTx {
				if err := ex.Release(ctx, importRowSavepoint); err != nil {
					return err
				}
			}
		}
		if opt.Progress != nil {
			opt.Progress(written, skipped, "")
		}
		batch, lines = batch[:0], lines[:0]
		return nil
	}
	yield := func(row []string, line int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch = append(batch, row)
		lines = append(lines, line)
		if len(batch) >= opt.Batch {
			return flush()
		}
		return nil
	}
	if err := rows(yield); err != nil {
		return written, err
	}
	if err := flush(); err != nil {
		return written, err
	}
	return written, nil
}

// BuildInsertSQL 构造多行参数化 INSERT（PostgreSQL $n / SQL Server @pN）。
func BuildInsertSQL(dialect, qualified string, columns []string, rowCount int) string {
	var b strings.Builder
	b.WriteString("INSERT INTO ")
	b.WriteString(qualified)
	b.WriteString(" (")
	for i, col := range columns {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(sqlident.QuoteIdent(dialect, col))
	}
	b.WriteString(") VALUES ")
	arg := 1
	for r := 0; r < rowCount; r++ {
		if r > 0 {
			b.WriteString(", ")
		}
		b.WriteString("(")
		for c := range columns {
			if c > 0 {
				b.WriteString(", ")
			}
			b.WriteString(importPlaceholder(dialect, arg))
			arg++
		}
		b.WriteString(")")
	}
	return b.String()
}

func importPlaceholder(dialect string, n int) string {
	if sqlident.Normalize(dialect) == sqlident.MSSQL {
		return fmt.Sprintf("@p%d", n)
	}
	return fmt.Sprintf("$%d", n)
}

// insertArgs 按列数展平行值；空字符串按 NULL 处理，与既有导入行为一致。
func insertArgs(rows [][]string, cols int) []any {
	args := make([]any, 0, len(rows)*cols)
	for _, row := range rows {
		for c := 0; c < cols; c++ {
			if c < len(row) && row[c] != "" {
				args = append(args, row[c])
			} else {
				args = append(args, nil)
			}
		}
	}
	return args
}
