// Package export 实现可取消的 CSV 导出（G12）。
//
// 契约（开发文档 RES-02）：
//   - 与结果视图共用同一快照与排序顺序，不重跑 SQL；
//   - UTF-8 BOM 开头；字段含逗号、引号、换行时按 RFC 4180 引号包裹，
//     内部引号翻倍；行结束符 \r\n；
//   - 公式防护：以 =、+、@ 或 Tab 开头的单元格前置单引号
//     （负号数字保持数值语义，见报告裁决点）；
//   - 写入目标目录临时文件，Flush、Sync、Close 成功后原子替换为目标；
//     取消或失败时清理临时文件且不改动既有目标文件；
//   - 进度事件按行数批量发布；取消只作用于本次导出。
package export

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"opstool/internal/core"
)

// Request 描述一次导出。Order 为 result.View 输出的行号顺序
// （nil 表示快照原始顺序）。
type Request struct {
	TargetPath    string               `json:"targetPath"`
	Snapshot      *core.ResultSnapshot `json:"-"`
	Order         []int                `json:"order,omitempty"`
	Columns       []int                `json:"columns,omitempty"` // 导出列；nil 为全部
	IncludeHeader bool                 `json:"includeHeader"`
	Timeout       time.Duration        `json:"timeout"` // <=0 不限时
}

// Progress 是进行中事件的载荷。
type Progress struct {
	RowsWritten int64 `json:"rowsWritten"`
	Bytes       int64 `json:"bytes"`
}

// Outcome 是终态事件的载荷（成功时）。
type Outcome struct {
	TransferID  core.TransferID `json:"transferId"`
	Path        string          `json:"path"`
	RowsWritten int64           `json:"rowsWritten"`
	Bytes       int64           `json:"bytes"`
	Elapsed     time.Duration   `json:"elapsedNanos"`
}

type exportTask struct {
	id     core.TransferID
	cancel context.CancelFunc
}

// Service 编排导出任务。
type Service struct {
	events *core.Dispatcher

	mu     sync.Mutex
	tasks  map[core.TransferID]*exportTask
	wg     sync.WaitGroup
	closed bool
	// 文件阶段钩子供测试注入故障；生产实现使用系统调用。
	createTemp    func(dir, pattern string) (*os.File, error)
	replaceFile   func(from, to string) error
	flushWriter   func(*bufio.Writer) error
	syncFile      func(*os.File) error
	closeFile     func(*os.File) error
	progressEvery int64
}

func NewService(events *core.Dispatcher) *Service {
	return &Service{
		events:        events,
		tasks:         make(map[core.TransferID]*exportTask),
		createTemp:    os.CreateTemp,
		replaceFile:   replaceTarget,
		flushWriter:   func(w *bufio.Writer) error { return w.Flush() },
		syncFile:      func(f *os.File) error { return f.Sync() },
		closeFile:     func(f *os.File) error { return f.Close() },
		progressEvery: 1000,
	}
}

// Start 异步发起导出，事件序列 running → succeeded/failed/canceled。
func (s *Service) Start(parent context.Context, req Request) (core.TransferID, error) {
	req = freezeRequest(req)
	if err := Validate(req); err != nil {
		return "", err
	}
	return s.start(parent, req, nil)
}

// StartFrozen 使用 Freeze 固定的投影异步导出。
func (s *Service) StartFrozen(parent context.Context, frozen *FrozenExport) (core.TransferID, error) {
	if frozen == nil {
		return "", core.NewError(core.ErrInvalid, "export.start", "缺少冻结导出", nil)
	}
	if err := Validate(frozen.request); err != nil {
		return "", err
	}
	return s.start(parent, frozen.request, &frozen.projection)
}

func (s *Service) start(parent context.Context, req Request, projection *csvProjection) (core.TransferID, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return "", core.NewError(core.ErrState, "export.start", "服务已关闭", nil)
	}
	id := core.NewTransferID()
	ctx, cancel := exportContext(parent, req.Timeout)
	task := &exportTask{id: id, cancel: cancel}
	s.tasks[id] = task
	s.wg.Add(1)
	s.mu.Unlock()

	go s.run(ctx, id, req, projection, cancel)
	return id, nil
}

// StartSync 同步执行导出（测试与命令行用），事件同样发布。
func (s *Service) StartSync(ctx context.Context, req Request) (core.TransferID, error) {
	req = freezeRequest(req)
	if err := Validate(req); err != nil {
		return "", err
	}
	return s.startSync(ctx, req, nil)
}

// StartSyncFrozen 使用 Freeze 固定的投影同步导出。
func (s *Service) StartSyncFrozen(ctx context.Context, frozen *FrozenExport) (core.TransferID, error) {
	if frozen == nil {
		return "", core.NewError(core.ErrInvalid, "export.start", "缺少冻结导出", nil)
	}
	if err := Validate(frozen.request); err != nil {
		return "", err
	}
	return s.startSync(ctx, frozen.request, &frozen.projection)
}

func (s *Service) startSync(ctx context.Context, req Request, projection *csvProjection) (core.TransferID, error) {
	id := core.NewTransferID()
	ctx, cancel := exportContext(ctx, req.Timeout)
	defer cancel()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return "", core.NewError(core.ErrState, "export.start", "服务已关闭", nil)
	}
	s.tasks[id] = &exportTask{id: id, cancel: cancel}
	s.wg.Add(1)
	s.mu.Unlock()
	defer s.wg.Done()
	defer s.finishTask(id)
	_, execErr := s.execute(ctx, id, req, projection)
	if execErr != nil {
		return "", execErr
	}
	return id, nil
}

func freezeRequest(req Request) Request {
	if req.Order != nil {
		order := make([]int, len(req.Order))
		copy(order, req.Order)
		req.Order = order
	}
	if req.Columns != nil {
		columns := make([]int, len(req.Columns))
		copy(columns, req.Columns)
		req.Columns = columns
	}
	req.Snapshot = cloneSnapshot(req.Snapshot)
	return req
}

func exportContext(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout > 0 {
		return context.WithTimeout(parent, timeout)
	}
	return context.WithCancel(parent)
}

// Cancel 取消导出；临时文件被清理。
func (s *Service) Cancel(id core.TransferID) {
	s.mu.Lock()
	task, ok := s.tasks[id]
	s.mu.Unlock()
	if ok {
		task.cancel()
	}
}

// Close 等待全部导出结束（先取消进行中的）。
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	for _, t := range s.tasks {
		t.cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

// Validate 检查请求结构。
func Validate(req Request) *core.Error {
	switch {
	case req.Snapshot == nil:
		return core.NewError(core.ErrInvalid, "export.start", "缺少结果快照", nil)
	case strings.TrimSpace(req.TargetPath) == "":
		return core.NewError(core.ErrInvalid, "export.start", "缺少导出目标路径", nil)
	case !strings.EqualFold(filepath.Ext(req.TargetPath), ".csv"):
		return core.NewError(core.ErrInvalid, "export.start", "导出目标必须是 .csv 文件", nil)
	}
	for _, col := range req.Columns {
		if col < 0 || col >= len(req.Snapshot.Columns) {
			return core.NewError(core.ErrInvalid, "export.start", "导出列不存在", nil)
		}
	}
	return nil
}

func (s *Service) run(ctx context.Context, id core.TransferID, req Request, projection *csvProjection, cancel context.CancelFunc) {
	defer s.wg.Done()
	defer cancel()
	defer s.finishTask(id)
	s.execute(ctx, id, req, projection)
}

func (s *Service) finishTask(id core.TransferID) {
	s.mu.Lock()
	delete(s.tasks, id)
	s.mu.Unlock()
}

// execute 执行一次导出并发布事件；返回成功时的 Outcome。
func (s *Service) execute(ctx context.Context, id core.TransferID, req Request, frozenProjection *csvProjection) (*Outcome, *core.Error) {
	s.publish(id, "running", nil, nil)
	var projection csvProjection
	if frozenProjection != nil {
		projection = *frozenProjection
	} else {
		var projectionErr *core.Error
		projection, projectionErr = resolveProjection(req, "export.start")
		if projectionErr != nil {
			s.fail(ctx, id, projectionErr)
			return nil, projectionErr
		}
	}
	started := time.Now()

	dir := filepath.Dir(req.TargetPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		ce := core.NewError(core.ErrStorage, "export.mkdir", "无法创建导出目录", err)
		s.fail(ctx, id, ce)
		return nil, ce
	}
	temp, err := s.createTemp(dir, ".export-*.csv.part")
	if err != nil {
		ce := core.NewError(core.ErrStorage, "export.temp", "无法创建临时文件", err)
		s.fail(ctx, id, ce)
		return nil, ce
	}
	tempName := temp.Name()
	cleanup := func() { os.Remove(tempName) }

	writer := bufio.NewWriter(temp)
	rows, bytes, werr := writeCSV(ctx, writer, req, projection, func(written int64, b int64) {
		if written%s.progressEvery == 0 {
			s.publish(id, "running", &Progress{RowsWritten: written, Bytes: b}, nil)
		}
	})
	if werr == nil {
		if ferr := s.flushWriter(writer); ferr != nil {
			werr = core.NewError(core.ErrStorage, "export.flush", "临时文件刷新失败", ferr)
		}
	}
	if werr == nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			werr = exportInterruptedError(ctxErr)
		} else if serr := s.syncFile(temp); serr != nil {
			werr = core.NewError(core.ErrStorage, "export.sync", "临时文件同步失败", serr)
		}
	}
	closeErr := s.closeFile(temp)
	if werr == nil {
		if closeErr != nil {
			werr = core.NewError(core.ErrStorage, "export.close", "临时文件关闭失败", closeErr)
		}
	}
	if werr == nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			werr = exportInterruptedError(ctxErr)
		}
	}
	if werr != nil {
		cleanup()
		s.fail(ctx, id, werr)
		return nil, werr
	}
	if err := s.replaceFile(tempName, req.TargetPath); err != nil {
		cleanup()
		ce := core.NewError(core.ErrStorage, "export.rename", "写入目标文件失败，原文件未改动", err)
		s.fail(ctx, id, ce)
		return nil, ce
	}
	outcome := &Outcome{
		TransferID:  id,
		Path:        req.TargetPath,
		RowsWritten: rows,
		Bytes:       bytes,
		Elapsed:     time.Since(started),
	}
	s.publish(id, "succeeded", outcome, nil)
	return outcome, nil
}

func exportInterruptedError(err error) *core.Error {
	if err == context.DeadlineExceeded {
		return core.NewError(core.ErrTimeout, "export.write", "导出已超时，临时文件已清理", err)
	}
	return core.NewError(core.ErrCanceled, "export.write", "导出已取消，临时文件已清理", err)
}

func (s *Service) fail(ctx context.Context, id core.TransferID, err *core.Error) {
	state := "failed"
	if core.IsKind(err, core.ErrCanceled) {
		state = "canceled"
	}
	_ = ctx
	s.publish(id, state, nil, err)
}

func (s *Service) publish(id core.TransferID, state string, payload any, err *core.Error) {
	s.events.Publish(core.Event{
		Kind:    core.EventExport,
		ID:      string(id),
		State:   state,
		Payload: payload,
		Err:     err,
	})
}

// writeCSV 把快照按顺序写入 w；每行回调 onRow 汇报进度。
// 返回写入的数据行数与字节数。
func writeCSV(ctx context.Context, w *bufio.Writer, req Request, projection csvProjection, onRow func(written, bytes int64)) (int64, int64, *core.Error) {
	var bytes int64
	snap := req.Snapshot
	columns := projection.columns
	bom := []byte{0xEF, 0xBB, 0xBF}
	if n, err := w.Write(bom); err != nil {
		return 0, 0, core.NewError(core.ErrStorage, "export.write", "写入失败", err)
	} else {
		bytes += int64(n)
	}
	if req.IncludeHeader {
		n, err := writeCSVHeader(w, snap.Columns, columns)
		bytes += n
		if err != nil {
			return 0, bytes, core.NewError(core.ErrStorage, "export.write", "写入失败", err)
		}
	}
	var written int64
	rowCount := projection.rowCount(len(snap.Rows))
	for position := 0; position < rowCount; position++ {
		if ctx.Err() != nil {
			return written, bytes, nil // 取消：调用方依据 ctx 状态收尾
		}
		n, err := writeCSVRow(w, snap.Rows[projection.rowAt(position)], columns, len(snap.Columns))
		bytes += n
		if err != nil {
			return written, bytes, core.NewError(core.ErrStorage, "export.write", "写入失败", err)
		}
		written++
		if onRow != nil {
			onRow(written, bytes)
		}
	}
	return written, bytes, nil
}

func writeCSVHeader(w *bufio.Writer, columns []core.Column, indexes []int) (int64, error) {
	var total int64
	count := len(indexes)
	if indexes == nil {
		count = len(columns)
	}
	for i := 0; i < count; i++ {
		column := i
		if indexes != nil {
			column = indexes[i]
		}
		if i > 0 {
			if err := w.WriteByte(','); err != nil {
				return total, err
			}
			total++
		}
		n, err := writeCSVField(w, formulaGuard(columns[column].Name), count)
		total += n
		if err != nil {
			return total, err
		}
	}
	if _, err := w.WriteString("\r\n"); err != nil {
		return total, err
	}
	return total + 2, nil
}

func writeCSVRow(w *bufio.Writer, row core.Row, columns []int, totalColumns int) (int64, error) {
	var total int64
	count := len(columns)
	if columns == nil {
		count = totalColumns
	}
	for i := 0; i < count; i++ {
		column := i
		if columns != nil {
			column = columns[i]
		}
		if i > 0 {
			if err := w.WriteByte(','); err != nil {
				return total, err
			}
			total++
		}
		field := ""
		if column < len(row) {
			field = csvCellText(row[column])
		}
		n, err := writeCSVField(w, formulaGuard(field), count)
		total += n
		if err != nil {
			return total, err
		}
	}
	if _, err := w.WriteString("\r\n"); err != nil {
		return total, err
	}
	return total + 2, nil
}

func writeCSVField(w *bufio.Writer, field string, columnCount int) (int64, error) {
	if !csvFieldQuoted(field, columnCount) {
		n, err := w.WriteString(field)
		return int64(n), err
	}
	var total int64
	if err := w.WriteByte('"'); err != nil {
		return total, err
	}
	total++
	start := 0
	for i := 0; i < len(field); i++ {
		if field[i] != '"' {
			continue
		}
		n, err := w.WriteString(field[start:i])
		total += int64(n)
		if err != nil {
			return total, err
		}
		n, err = w.WriteString("\"\"")
		total += int64(n)
		if err != nil {
			return total, err
		}
		start = i + 1
	}
	n, err := w.WriteString(field[start:])
	total += int64(n)
	if err != nil {
		return total, err
	}
	if err := w.WriteByte('"'); err != nil {
		return total, err
	}
	return total + 1, nil
}

// FormulaGuard 是公式防护的导出入口（G97 审计证据 CSV 复用）。
func FormulaGuard(text string) string { return formulaGuard(text) }

// formulaGuard 防护表格软件公式注入。
func formulaGuard(text string) string {
	if text == "" {
		return text
	}
	trimmed := strings.TrimLeft(text, " ")
	if trimmed == "" {
		return text
	}
	switch trimmed[0] {
	case '=', '+', '@', '\t', '\r', '\n':
		return "'" + text
	case '-':
		if _, err := strconv.ParseFloat(trimmed, 64); err != nil && !isDecimalNumber(trimmed) {
			return "'" + text
		}
	}
	return text
}

func isDecimalNumber(text string) bool {
	index := 0
	if text[index] == '+' || text[index] == '-' {
		index++
	}
	digits := 0
	for index < len(text) && text[index] >= '0' && text[index] <= '9' {
		index++
		digits++
	}
	if index < len(text) && text[index] == '.' {
		index++
		for index < len(text) && text[index] >= '0' && text[index] <= '9' {
			index++
			digits++
		}
	}
	if digits == 0 {
		return false
	}
	if index < len(text) && (text[index] == 'e' || text[index] == 'E') {
		index++
		if index < len(text) && (text[index] == '+' || text[index] == '-') {
			index++
		}
		exponentStart := index
		for index < len(text) && text[index] >= '0' && text[index] <= '9' {
			index++
		}
		if index == exponentStart {
			return false
		}
	}
	return index == len(text)
}
