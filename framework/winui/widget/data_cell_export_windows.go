package widget

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/soldors/winui/host"
)

// ExportProgress reports only data already processed by a cell export. Rows
// counts data rows (the optional header is not a data row); Bytes counts
// encoded bytes flushed to the destination so far.
type ExportProgress struct {
	Rows, Total int
	Bytes       int64
}

// ErrCellExportClosed marks a background export stopped by its owning window.
var ErrCellExportClosed = errors.New("winui: cell export window closed")

// ErrNoCellSelection reports a background export start without a live range.
var ErrNoCellSelection = errors.New("winui: no cell selection to export")

const exportProgressInterval = 50 * time.Millisecond

type exportCountingWriter struct {
	w io.Writer
	n int64
}

func (c *exportCountingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

func checkExportStop(ctx context.Context, closed <-chan struct{}) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	if closed != nil {
		select {
		case <-closed:
			return ErrCellExportClosed
		default:
		}
	}
	return nil
}

// writeCellRange is the single delimited-stream implementation shared by
// Write, Export and CellExport. cols is an immutable ordered snapshot of the
// selected non-hidden columns. It never builds a whole-string buffer.
func writeCellRange(ctx context.Context, w io.Writer, src TableRows, start, end int, cols []Column,
	format ExportFormat, header bool, progress func(ExportProgress)) (int, int64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if w == nil {
		return 0, 0, errors.New("winui: nil export writer")
	}
	if format != ExportTSV && format != ExportCSV {
		return 0, 0, errors.New("winui: unsupported export format")
	}
	if len(cols) == 0 || start < 0 || end < start {
		return 0, 0, nil
	}
	delim := byte('\t')
	special := "\t\r\n\""
	if format == ExportCSV {
		delim = ','
		special = ",\"\r\n"
	}
	cw := &exportCountingWriter{w: w}
	bw := bufio.NewWriter(cw)
	writeField := func(text string) error {
		// A blank CSV line is skipped by readers such as encoding/csv.
		// Quote a single empty field to preserve the selected record.
		if !(format == ExportCSV && len(cols) == 1 && text == "") && !strings.ContainsAny(text, special) {
			_, err := bw.WriteString(text)
			return err
		}
		if err := bw.WriteByte('"'); err != nil {
			return err
		}
		for {
			i := strings.IndexByte(text, '"')
			if i < 0 {
				break
			}
			if _, err := bw.WriteString(text[:i]); err != nil {
				return err
			}
			if _, err := bw.WriteString(`""`); err != nil {
				return err
			}
			text = text[i+1:]
		}
		if _, err := bw.WriteString(text); err != nil {
			return err
		}
		return bw.WriteByte('"')
	}
	writeRow := func(index int) error {
		for k, c := range cols {
			if err := ctx.Err(); err != nil {
				return err
			}
			if k > 0 {
				if err := bw.WriteByte(delim); err != nil {
					return err
				}
			}
			text := c.Label
			if index >= 0 {
				text = src.CellText(index, c.Key)
			}
			if err := writeField(text); err != nil {
				return err
			}
		}
		_, err := bw.WriteString("\r\n")
		return err
	}
	totalRows := end - start
	lastReport := time.Time{}
	report := func(rows int, force bool) {
		if progress == nil {
			return
		}
		if !force && !lastReport.IsZero() && time.Since(lastReport) < exportProgressInterval {
			return
		}
		lastReport = time.Now()
		progress(ExportProgress{Rows: rows, Total: totalRows, Bytes: cw.n})
	}
	if err := checkExportStop(ctx, nil); err != nil {
		return 0, 0, err
	}
	if header {
		if err := writeRow(-1); err != nil {
			return 0, 0, err
		}
	}
	processed := 0
	for i := start; i < end; i++ {
		if err := checkExportStop(ctx, nil); err != nil {
			return processed, cw.n, err
		}
		if err := writeRow(i); err != nil {
			return processed, cw.n, err
		}
		processed++
		report(processed, false)
	}
	if err := ctx.Err(); err != nil {
		return processed, cw.n, err
	}
	if err := bw.Flush(); err != nil {
		return processed, cw.n, err
	}
	report(processed, true)
	return processed, cw.n, ctx.Err()
}

func (s *CellSelection) exportColumns(cols []Column, loC, hiC int) []Column {
	out := make([]Column, 0, hiC-loC+1)
	pos := 0
	for _, c := range cols {
		if c.Hidden {
			continue
		}
		if pos >= loC && pos <= hiC {
			out = append(out, Column{Key: c.Key, Label: c.Label})
		}
		pos++
	}
	return out
}

// Write streams the selected rectangle to w as delimited text with CRLF record
// separators without building a whole-string buffer or touching the system
// clipboard. Columns follow current non-hidden cols order (reordered columns
// move with their keys; hidden columns are skipped); rows follow current src
// view order from min to max endpoint index. CellText original text is kept
// verbatim inside quoted fields, with embedded double quotes doubled.
//
// When there is no selection (or s is nil), Write writes nothing and returns
// nil, even when header is true. Write calls Revalidate first; if an endpoint
// row or visible endpoint column is missing it clears the selection, writes
// nothing and returns nil. Any writer failure is returned immediately.
func (s *CellSelection) Write(w io.Writer, src TableRows, total int, cols []Column, format ExportFormat, header bool) error {
	return s.Export(context.Background(), w, src, total, cols, format, header, nil)
}

// Export is the context-aware streaming form of Write. It shares the exact
// TSV/CSV escaping, newline, empty-selection and writer-error behavior. ctx
// cancellation is checked before each row; progress receives monotonic
// processed-row updates (at most about 20 per second, plus one final update
// after a successful Flush). It still requires src to be immutable or safe for
// the caller's use during the call; callers run it in a background goroutine
// only when their TableRows implementation is concurrency-safe.
func (s *CellSelection) Export(ctx context.Context, w io.Writer, src TableRows, total int,
	cols []Column, format ExportFormat, header bool, progress func(ExportProgress)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if !s.Revalidate(src, total, cols) {
		return nil
	}
	if w == nil {
		return errors.New("winui: nil export writer")
	}
	if format != ExportTSV && format != ExportCSV {
		return errors.New("winui: unsupported export format")
	}
	loC, hiC, ok := visibleColRange(cols, s.anchorCol, s.activeCol)
	if !ok {
		return nil
	}
	selected := s.exportColumns(cols, loC, hiC)
	if len(selected) == 0 {
		return nil
	}
	loR, hiR := min(s.anchorIndex, s.activeIndex), max(s.anchorIndex, s.activeIndex)
	_, _, err := writeCellRange(ctx, w, src, loR, hiR+1, selected, format, header, progress)
	return err
}

// CellExport owns one background streaming cell export. Use it as a field of
// a view and call Start from the UI thread. The worker never touches HWND,
// Frame, mutable view state or columns: it receives an immutable selection and
// column snapshot, and src must be an immutable snapshot or a caller-provided
// concurrency-safe TableRows implementation for the duration of the export.
// Progress and Done callbacks run on the UI thread through Window.Post.
//
// Path exports to a temporary file in the target directory and renames it only
// after a complete Flush/Close; cancellation, window close or any error closes
// and removes the temporary file and leaves any original target untouched.
// Writer exports directly to the supplied io.Writer and cannot roll it back.
type CellExport struct {
	ownerDone <-chan struct{}
	gen       uint64
	cancel    context.CancelFunc
	running   bool
	stopped   bool
}

// CellExportOptions configures one background cell export. Exactly one of
// Path or Writer must be set. Writer and its underlying resource are used only
// by the worker and must not be used concurrently by the caller.
type CellExportOptions struct {
	Format   ExportFormat
	Header   bool
	Path     string
	Writer   io.Writer
	Progress func(ExportProgress)
	Done     func(CellExportResult)
}

// CellExportResult reports the final state of a background export. Err is nil
// only for a completed success; Canceled is true for context cancellation or
// owning-window close. Stale generations are never delivered.
type CellExportResult struct {
	Rows     int
	Total    int
	Bytes    int64
	Err      error
	Canceled bool
	Path     string
}

// Running reports whether the current generation is still active.
func (e *CellExport) Running() bool {
	if e == nil || !e.running || e.stopped {
		return false
	}
	// On destruction queued callbacks expire, including finish().
	select {
	case <-e.ownerDone:
		return false
	default:
		return true
	}
}

// Cancel requests cancellation of the current generation. The worker cleans
// up any temporary file and reports Canceled/context.Canceled through Done;
// queued progress for this stopped generation is ignored.
func (e *CellExport) Cancel() {
	if e == nil {
		return
	}
	e.stopped = true
	e.running = false
	if e.cancel != nil {
		e.cancel()
	}
}

// Start snapshots the selection range and selected visible column keys/labels
// and starts streaming in one background goroutine. It must be called on the
// UI thread. A new Start supersedes any running generation; its late progress
// and Done callbacks are ignored. Revalidation of the selection happens here,
// before the worker starts.
func (e *CellExport) Start(w *host.Window, sel *CellSelection, src TableRows, total int,
	cols []Column, opts CellExportOptions) error {
	if e == nil || w == nil {
		return errors.New("winui: missing cell export owner")
	}
	closed := w.Done()
	if closed == nil {
		return ErrCellExportClosed
	}
	select {
	case <-closed:
		return ErrCellExportClosed
	default:
	}
	if (opts.Path == "") == (opts.Writer == nil) {
		return errors.New("winui: choose exactly one cell export destination")
	}
	if opts.Format != ExportTSV && opts.Format != ExportCSV {
		return errors.New("winui: unsupported export format")
	}
	if sel == nil || !sel.Revalidate(src, total, cols) || !sel.Active() {
		return ErrNoCellSelection
	}
	loC, hiC, ok := visibleColRange(cols, sel.anchorCol, sel.activeCol)
	if !ok {
		return ErrNoCellSelection
	}
	snapCols := sel.exportColumns(cols, loC, hiC)
	if len(snapCols) == 0 {
		return ErrNoCellSelection
	}
	startRow := min(sel.anchorIndex, sel.activeIndex)
	endRow := max(sel.anchorIndex, sel.activeIndex) + 1
	if startRow < 0 || endRow > total || startRow >= endRow {
		return ErrNoCellSelection
	}
	if e.cancel != nil {
		e.cancel()
	}
	e.gen++
	gen := e.gen
	e.stopped = false
	e.running = true
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	e.ownerDone = closed
	go func() {
		select {
		case <-closed:
			cancel()
		case <-ctx.Done():
		}
	}()
	go e.run(ctx, gen, cancel, w, src, startRow, endRow, snapCols, opts, closed)
	return nil
}

func (e *CellExport) run(ctx context.Context, gen uint64, cancel context.CancelFunc, w *host.Window, src TableRows,
	startRow, endRow int, cols []Column, opts CellExportOptions, closed <-chan struct{}) {
	// Stop the window-close watcher when this generation finishes normally.
	// Otherwise every completed export would leave a goroutine waiting for the
	// owner window to close.
	defer cancel()
	res := CellExportResult{Total: endRow - startRow}
	writer := opts.Writer
	var file *os.File
	var tmpName string
	if opts.Path != "" {
		dir := filepath.Dir(opts.Path)
		tmp, err := os.CreateTemp(dir, ".winui-cell-export-*")
		if err != nil {
			e.finish(w, gen, opts.Done, CellExportResult{Err: err, Total: res.Total})
			return
		}
		file = tmp
		tmpName = tmp.Name()
		writer = tmp
	}
	progressFn := func(p ExportProgress) {
		if opts.Progress == nil {
			return
		}
		_ = w.Post(func() {
			if gen != e.gen || e.stopped {
				return
			}
			opts.Progress(p)
		})
	}
	// Use a small forwarded chunk for progress: writeCellRange throttles its
	// callback to about 20 Hz and always reports processed rows only.
	rows, bytes, err := writeCellRange(ctx, writer, src, startRow, endRow, cols, opts.Format, opts.Header, progressFn)
	if err == nil && file != nil {
		if stopErr := checkExportStop(ctx, closed); stopErr != nil {
			err = stopErr
		} else if closeErr := file.Close(); closeErr != nil {
			err = closeErr
		} else {
			file = nil
			if stopErr := checkExportStop(ctx, closed); stopErr != nil {
				// Cancellation/close arrived while finishing; never publish
				// the completed temporary file as a successful target.
				err = stopErr
			} else if renameErr := os.Rename(tmpName, opts.Path); renameErr != nil {
				err = renameErr
			} else {
				tmpName = ""
				res.Path = opts.Path
			}
		}
	}
	if file != nil {
		_ = file.Close()
	}
	if tmpName != "" {
		_ = os.Remove(tmpName)
	}
	res.Rows, res.Bytes = rows, bytes
	if err != nil {
		res.Err = err
		res.Canceled = errors.Is(err, context.Canceled) || errors.Is(err, ErrCellExportClosed) || ctx.Err() != nil
	}
	e.finish(w, gen, opts.Done, res)
}

func (e *CellExport) finish(w *host.Window, gen uint64, done func(CellExportResult), res CellExportResult) {
	if w == nil {
		return
	}
	fn := func() {
		if gen != e.gen {
			return
		}
		e.running = false
		e.cancel = nil
		e.stopped = true
		if done != nil {
			done(res)
		}
	}
	for !w.Post(fn) {
		select {
		case <-w.Done():
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
}
