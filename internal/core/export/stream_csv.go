package export

// stream_csv.go · 后台流式全量导出 CSV（恒定内存 + .part 原子落盘 + 写语句硬门禁）。
//
// 与 UI 解耦：调用方提供纯数据流（逐行回调）与目标路径。导出前必须先经
// ValidateStreamExportSQL 校验为单条纯只读查询（写语句/多语句/PL\/SQL 一律拦截）。

import (
	"bufio"
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"opstool/internal/core/sqltext"
)

// StreamExportError 是写语句/多语句硬门禁返回的错误（UI 用它弹中文 Toast）。
type StreamExportError struct{ Reason string }

func (e *StreamExportError) Error() string { return e.Reason }

// ValidateStreamExportSQL 校验待流式导出的 SQL 必须是单条纯只读查询。
// 任何写语句、DDL、PL/SQL 块、存储过程或多语句组合都会被硬拦截。
func ValidateStreamExportSQL(sqlText, dialect string) error {
	stmts := sqltext.SplitSQLStatements(sqlText, dialect)
	nonEmpty := make([]string, 0, len(stmts))
	for _, st := range stmts {
		if strings.TrimSpace(st.Text) == "" {
			continue
		}
		nonEmpty = append(nonEmpty, st.Text)
	}
	if len(nonEmpty) != 1 {
		return &StreamExportError{Reason: "仅支持对单条纯只读查询执行全量流式导出，请使用「导出当前已展示行」"}
	}
	write, _ := sqltext.ClassifySQLWriteRisk(nonEmpty[0], dialect)
	if write {
		return &StreamExportError{Reason: "仅支持对单条纯只读查询执行全量流式导出，请使用「导出当前已展示行」"}
	}
	return nil
}

// StreamRowSource 抽象数据来源：Stream 逐行回调 cols/row，返回总行数。
// 实现方（各适配器）需复用 StreamQuery，不得新建连接池。
type StreamRowSource func(onRow func(cols []string, row []string) error) (int, error)

// ProgressFunc 每 200ms 节流的进度回调（调用方负责节流）；rows/mb 为累计值。
type ProgressFunc func(rows int64, bytes int64)

// StreamExportOptions 控制导出行为。
type StreamExportOptions struct {
	// IncludeHeader 是否写首行表头（默认 true）。
	IncludeHeader bool
	// Progress 可选的节流进度回调（由调用方节流）。
	Progress ProgressFunc
	// ProgressEvery 内部进度回调最小间隔（默认 200ms）。
	ProgressEvery time.Duration
}

// StreamExportResult 汇报导出结果。
type StreamExportResult struct {
	Rows     int64
	Bytes    int64
	Path     string
	Duration time.Duration
}

// countingWriter 统计已写字节数。
type countingWriter struct {
	w *bufio.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// StreamExportCSV 将数据源流式写入 target（.csv），恒定内存。
//
//   - 先写 UTF-8 BOM，再 bufio(64KB) + encoding/csv；
//   - 写同目录 <target>.csv.part，flush/sync/close 后 os.Rename 原子覆盖；
//   - ctx 取消或出错：cancel 传播到数据源、关闭文件、残留 .part 会被删除。
func StreamExportCSV(ctx context.Context, target string, source StreamRowSource, opts StreamExportOptions) (StreamExportResult, error) {
	var res StreamExportResult
	start := time.Now()
	if source == nil {
		return res, fmt.Errorf("数据源为空")
	}
	if !opts.IncludeHeader && opts.IncludeHeader != false {
		// default true via caller; nothing
	}
	part := target + ".part"
	// 确保目录存在。
	if dir := filepath.Dir(target); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return res, err
		}
	}
	file, err := os.Create(part)
	if err != nil {
		return res, err
	}
	// 任何失败都清理 .part，避免半成品残留。
	cleanup := func() {
		_ = file.Close()
		_ = os.Remove(part)
	}
	// UTF-8 BOM，保证中文 Windows 下 Excel 双击不乱码。
	if _, err := file.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		cleanup()
		return res, err
	}
	bufW := bufio.NewWriterSize(file, 64*1024)
	counter := &countingWriter{w: bufW}
	csvW := csv.NewWriter(counter)

	every := opts.ProgressEvery
	if every <= 0 {
		every = 200 * time.Millisecond
	}
	var lastProgress time.Time
	var rowBufMu sync.Mutex
	rows := int64(0)
	headerWritten := false

	onRow := func(cols []string, row []string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		rowBufMu.Lock()
		defer rowBufMu.Unlock()
		if !headerWritten && len(cols) > 0 {
			if err := csvW.Write(cols); err != nil {
				return err
			}
			headerWritten = true
		}
		if err := csvW.Write(row); err != nil {
			return err
		}
		rows++
		if opts.Progress != nil && time.Since(lastProgress) >= every {
			lastProgress = time.Now()
			csvW.Flush()
			opts.Progress(rows, counter.n)
		}
		return nil
	}

	_, srcErr := source(onRow)
	if srcErr != nil {
		cleanup()
		return res, srcErr
	}
	csvW.Flush()
	if ferr := csvW.Error(); ferr != nil {
		cleanup()
		return res, ferr
	}
	if ferr := bufW.Flush(); ferr != nil {
		cleanup()
		return res, ferr
	}
	if serr := file.Sync(); serr != nil {
		cleanup()
		return res, serr
	}
	if cerr := file.Close(); cerr != nil {
		_ = os.Remove(part)
		return res, cerr
	}
	if rerr := os.Rename(part, target); rerr != nil {
		_ = os.Remove(part)
		return res, rerr
	}
	res.Rows = rows
	res.Bytes = counter.n
	res.Path = target
	res.Duration = time.Since(start)
	return res, nil
}

