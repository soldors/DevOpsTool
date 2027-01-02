package logdata

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ExportFormat selects raw log bytes or a CSV projection.
type ExportFormat uint8

var (
	lfBytes   = []byte("\n")
	crlfBytes = []byte("\r\n")
)

const (
	FormatRaw ExportFormat = iota
	FormatCSV
)

// ExportOptions configures a streaming atomic export. Query is applied to the
// entire source from line one; an empty Query exports every line.
type ExportOptions struct {
	Format    ExportFormat
	Query     Query
	Path      string
	Overwrite bool
	Progress  func(ExportProgress)
}

// ExportProgress is a throttled snapshot. Bytes counts payload bytes handed to
// the writer; Done is set only after a successful atomic replace.
type ExportProgress struct {
	ScannedLines int64
	Matches      int64
	Bytes        int64
	Done         bool
}

// ExportStats describes a completed export.
type ExportStats struct {
	ScannedLines int64
	Matches      int64
	Bytes        int64
	Path         string
}

// exportHooks are nil in production and let same-package tests inject write and
// replace failures without touching the user's filesystem outside temp dirs.
type exportHooks struct {
	afterTempCreate func(tmp string)
	afterWrite      func(matches int64) error
	beforeRename    func(tmp, target string) error
}

// Export streams the matching records to a temporary file in the target's
// directory, flushes/fsyncs/closes and verifies its size, then atomically
// replaces the target. Cancellation, source-read errors, write errors, or a
// failed replace leave any old target untouched and remove the temporary file.
func (s *Source) Export(ctx context.Context, opts ExportOptions) (ExportStats, error) {
	return s.export(ctx, opts, nil)
}

func (s *Source) export(ctx context.Context, opts ExportOptions, hooks *exportHooks) (ExportStats, error) {
	var stats ExportStats
	stats.Path = opts.Path
	if hooks == nil {
		hooks = &exportHooks{}
	}
	if s == nil {
		return stats, ErrClosed
	}
	if opts.Path == "" {
		return stats, errors.New("logdata: empty export target")
	}
	if opts.Format != FormatRaw && opts.Format != FormatCSV {
		return stats, errors.New("logdata: unknown export format")
	}
	if err := s.ensureReady(); err != nil {
		return stats, err
	}
	target := opts.Path
	if same, err := sameSourcePath(s.Path(), target); err != nil {
		return stats, err
	} else if same {
		return stats, ErrSameSource
	}
	original, statErr := os.Stat(target)
	if info, err := original, statErr; err == nil {
		if info.IsDir() {
			return stats, fmt.Errorf("logdata: export target is a directory")
		}
		if !opts.Overwrite {
			return stats, ErrTargetExists
		}
		if !info.Mode().IsRegular() {
			return stats, fmt.Errorf("logdata: export target is not a regular file")
		}
		// On Windows os.Stat may defer opening the path until SameFile.
		// Capture the file ID now, before the export can race a replacement.
		f, err := os.Open(target)
		if err != nil {
			return stats, err
		}
		original, err = f.Stat()
		_ = f.Close()
		if err != nil {
			return stats, err
		}
		if !original.Mode().IsRegular() || info.Size() != original.Size() || !info.ModTime().Equal(original.ModTime()) {
			return stats, ErrTargetExists
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return stats, err
	}
	dir := filepath.Dir(target)
	if info, err := os.Stat(dir); err != nil {
		return stats, err
	} else if !info.IsDir() {
		return stats, fmt.Errorf("logdata: export directory is not a directory")
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(target)+".tmp-*")
	if err != nil {
		return stats, err
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return stats, err
	}
	if hooks.afterTempCreate != nil {
		hooks.afterTempCreate(tmpName)
	}
	closed := false
	committed := false
	defer func() {
		if !closed {
			_ = tmp.Close()
		}
		if !committed {
			_ = os.Remove(tmpName)
		}
	}()
	buf := bufio.NewWriterSize(tmp, ScanChunkBytes)
	cw := &countWriter{w: buf}
	var csvw *csv.Writer
	if opts.Format == FormatCSV {
		csvw = csv.NewWriter(cw)
		if err := csvw.Write([]string{"line", "level", "text"}); err != nil {
			return stats, err
		}
	}
	m := NewMatcher(opts.Query)
	if opts.Progress != nil {
		opts.Progress(ExportProgress{})
	}
	var last time.Time
	const progressLines = 2048
	report := func(done bool, force bool) {
		if opts.Progress == nil {
			return
		}
		if !force && time.Since(last) < 50*time.Millisecond {
			return
		}
		last = time.Now()
		opts.Progress(ExportProgress{ScannedLines: stats.ScannedLines, Matches: stats.Matches, Bytes: cw.n, Done: done})
	}
	err = s.walkRecords(ctx, 1, func(wl scanRecord) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		stats.ScannedLines = wl.Number
		match, err := s.matchRecord(ctx, m, wl)
		if err != nil {
			return err
		}
		if !match {
			if wl.Number%progressLines == 0 {
				report(false, false)
			}
			return nil
		}
		stats.Matches++
		switch opts.Format {
		case FormatRaw:
			if wl.long() {
				n, err := io.Copy(cw, s.recordReader(ctx, wl))
				if err != nil {
					return err
				}
				if n != wl.size {
					return io.ErrUnexpectedEOF
				}
			} else if _, err := cw.Write(wl.Content); err != nil {
				return err
			}
			switch wl.TermLen {
			case 2:
				if _, err := cw.Write(crlfBytes); err != nil {
					return err
				}
			case 1:
				if _, err := cw.Write(lfBytes); err != nil {
					return err
				}
			}
		case FormatCSV:
			level := ParseLevel(wl.Content)
			if wl.long() {
				csvw.Flush()
				if err := csvw.Error(); err != nil {
					return err
				}
				if err := s.writeLongCSV(ctx, cw, wl, level); err != nil {
					return err
				}
				break
			}
			text := strings.ToValidUTF8(string(lineText(wl.Content)), "\uFFFD")
			text = defuseCSVFormula(text)
			if err := csvw.Write([]string{
				strconv.FormatInt(wl.Number, 10),
				level.String(),
				text,
			}); err != nil {
				return err
			}
		}
		if hooks.afterWrite != nil {
			if err := hooks.afterWrite(stats.Matches); err != nil {
				return err
			}
		}
		if wl.Number%progressLines == 0 || stats.Matches%progressLines == 0 {
			report(false, false)
		}
		return nil
	})
	if err != nil {
		return stats, err
	}
	if err := ctx.Err(); err != nil {
		return stats, err
	}
	if csvw != nil {
		csvw.Flush()
		if err := csvw.Error(); err != nil {
			return stats, err
		}
	}
	if err := buf.Flush(); err != nil {
		return stats, err
	}
	stats.Bytes = cw.n
	if err := tmp.Sync(); err != nil {
		return stats, err
	}
	if err := tmp.Close(); err != nil {
		closed = true
		return stats, err
	}
	closed = true
	info, err := os.Stat(tmpName)
	if err != nil {
		return stats, err
	}
	if info.Size() != stats.Bytes {
		return stats, fmt.Errorf("logdata: export size mismatch: wrote %d, file has %d", stats.Bytes, info.Size())
	}
	if hooks.beforeRename != nil {
		if err := hooks.beforeRename(tmpName, target); err != nil {
			return stats, err
		}
	}
	// Sync/close can take seconds. Recheck the input and the exact file
	// approved for overwrite, then honor cancellation up to publication.
	if err := s.ensureReady(); err != nil {
		return stats, err
	}
	if same, err := sameSourcePath(s.Path(), target); err != nil {
		return stats, err
	} else if same {
		return stats, ErrSameSource
	}
	if original != nil {
		current, err := os.Stat(target)
		if err != nil || !os.SameFile(original, current) || original.Size() != current.Size() || !original.ModTime().Equal(current.ModTime()) {
			return stats, ErrTargetExists
		}
	}
	if err := ctx.Err(); err != nil {
		return stats, err
	}
	if original == nil {
		// Atomic create-if-absent. A regular rename would clobber a file
		// created by another writer during the scan. The defer removes
		// the temporary name while the completed file keeps its new link.
		if err := os.Link(tmpName, target); err != nil {
			if errors.Is(err, os.ErrExist) {
				return stats, ErrTargetExists
			}
			return stats, err
		}
	} else {
		if err := os.Rename(tmpName, target); err != nil {
			return stats, err
		}
		committed = true
	}
	if opts.Progress != nil {
		opts.Progress(ExportProgress{ScannedLines: stats.ScannedLines, Matches: stats.Matches, Bytes: stats.Bytes, Done: true})
	}
	return stats, nil
}

type countWriter struct {
	w io.Writer
	n int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// defuseCSVFormula preserves the complete field while preventing spreadsheet
// interpretation of a leading = + - @ (also after leading spaces or when the
// field starts with tab/CR/LF): an apostrophe prefix forces text.
func defuseCSVFormula(s string) string {
	if s == "" {
		return s
	}
	if s[0] == '\t' || s[0] == '\r' || s[0] == '\n' {
		return "'" + s
	}
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + s
		}
	}
	return s
}

func resolvePath(abs string) (string, error) {
	if p, err := filepath.EvalSymlinks(abs); err == nil {
		return p, nil
	}
	parent := filepath.Dir(abs)
	if p, err := filepath.EvalSymlinks(parent); err == nil {
		return filepath.Join(p, filepath.Base(abs)), nil
	}
	return "", os.ErrNotExist
}

func sameSourcePath(source, target string) (bool, error) {
	if source == "" || target == "" {
		return false, nil
	}
	sa, err := filepath.Abs(source)
	if err != nil {
		return false, err
	}
	ta, err := filepath.Abs(target)
	if err != nil {
		return false, err
	}
	sa, ta = filepath.Clean(sa), filepath.Clean(ta)
	if strings.EqualFold(sa, ta) {
		return true, nil
	}
	si, serr := os.Stat(sa)
	ti, terr := os.Stat(ta)
	if serr == nil && terr == nil && os.SameFile(si, ti) {
		return true, nil
	}
	sr, srerr := resolvePath(sa)
	tr, trerr := resolvePath(ta)
	if srerr == nil && trerr == nil && strings.EqualFold(filepath.Clean(sr), filepath.Clean(tr)) {
		return true, nil
	}
	return false, nil
}
