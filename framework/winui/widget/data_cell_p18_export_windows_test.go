package widget

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/soldors/winui/host"
	"golang.org/x/sys/windows"
)

type p18ExportView struct{}

func (p18ExportView) Draw(f *host.Frame)                                   { f.Fill(f.Bounds, f.Theme.PageCanvas) }
func (p18ExportView) Activate(*host.Window, host.WidgetID, host.CommandID) {}

type p18SlowRows struct {
	n     int
	delay time.Duration
	key   func(i int) uint64
}

func (s *p18SlowRows) RowKey(i int) uint64 {
	if i < 0 || i >= s.n {
		return 0
	}
	if s.key != nil {
		return s.key(i)
	}
	return uint64(1000 + i)
}

func (s *p18SlowRows) CellText(i int, col uint64) string {
	if s.delay > 0 {
		time.Sleep(s.delay)
	}
	return fmt.Sprintf("v%d-%d", i, col)
}

type p18CancelRows struct {
	src    TableRows
	cancel context.CancelFunc
	after  int
	calls  int
}

func (s *p18CancelRows) RowKey(i int) uint64 { return s.src.RowKey(i) }
func (s *p18CancelRows) CellText(i int, col uint64) string {
	s.calls++
	if s.calls == s.after {
		s.cancel()
	}
	return s.src.CellText(i, col)
}

func TestP18CellExportSyncProgressCancelAndWriterErrors(t *testing.T) {
	src := newSelGrid()
	cols := selCols()
	for _, format := range []ExportFormat{ExportTSV, ExportCSV} {
		var sel CellSelection
		sel.setCell(102, 2, 1)
		sel.extendCell(105, 4, 4)
		want := exportString(t, &sel, src, 5, cols, format, true)
		var got bytes.Buffer
		var progress []ExportProgress
		err := sel.Export(context.Background(), &got, src, 5, cols, format, true, func(p ExportProgress) {
			progress = append(progress, p)
		})
		if err != nil || got.String() != want {
			t.Fatalf("format=%d err=%v got=%q want=%q", format, err, got.String(), want)
		}
		if len(progress) == 0 {
			t.Fatal("missing final progress")
		}
		last := progress[len(progress)-1]
		if last.Rows != 4 || last.Total != 4 || last.Bytes != int64(got.Len()) {
			t.Fatalf("final progress = %+v bytes=%d want rows=4 total=4 bytes=%d", last, got.Len(), got.Len())
		}
		for i, p := range progress {
			if p.Rows <= 0 || p.Rows > p.Total || (i > 0 && p.Rows < progress[i-1].Rows) {
				t.Fatalf("non-monotonic/processed-only progress %+v", progress)
			}
		}
	}

	// Context cancellation stops between rows and returns context.Canceled.
	fast := &benchRows{vals: []string{"甲", "乙", "x,y"}}
	bigCols := []Column{{Key: 1, Label: "A"}, {Key: 2, Label: "B"}}
	var bigSel CellSelection
	bigSel.setCell(1, 1, 0)
	bigSel.extendCell(500, 2, 499)
	ctx, cancel := context.WithCancel(context.Background())
	cr := &p18CancelRows{src: fast, cancel: cancel, after: 5}
	var partial bytes.Buffer
	var cancelProgress []ExportProgress
	err := bigSel.Export(ctx, &partial, cr, 1000, bigCols, ExportTSV, true, func(p ExportProgress) {
		cancelProgress = append(cancelProgress, p)
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel err = %v", err)
	}
	for _, p := range cancelProgress {
		if p.Rows >= 500 {
			t.Fatalf("cancel reported full success progress: %+v", p)
		}
	}
	// Already-cancelled context writes nothing.
	ctx2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	var empty bytes.Buffer
	if err := bigSel.Export(ctx2, &empty, fast, 1000, bigCols, ExportTSV, true, nil); !errors.Is(err, context.Canceled) || empty.Len() != 0 {
		t.Fatalf("pre-cancel err=%v bytes=%d", err, empty.Len())
	}
	// Writer failure and nil/invalid arguments preserve the original contract.
	failErr := errors.New("short write")
	fw := &failWriter{limit: 12, err: failErr}
	var selFail CellSelection
	selFail.setCell(101, 1, 0)
	selFail.extendCell(105, 2, 4)
	if err := selFail.Export(context.Background(), fw, src, 5, cols, ExportCSV, true, nil); !errors.Is(err, failErr) {
		t.Fatalf("writer failure = %v want %v", err, failErr)
	}
	var noSel CellSelection
	if err := noSel.Export(context.Background(), nil, src, 5, cols, ExportTSV, true, nil); err != nil {
		t.Fatalf("no selection must not touch writer: %v", err)
	}
	if err := selFail.Export(context.Background(), nil, src, 5, cols, ExportTSV, true, nil); err == nil {
		t.Fatal("nil writer accepted")
	}
	if err := selFail.Export(context.Background(), &bytes.Buffer{}, src, 5, cols, ExportFormat(9), true, nil); err == nil {
		t.Fatal("invalid format accepted")
	}
	// Progress is rate limited instead of one callback per row.
	slow := &p18SlowRows{n: 200, delay: 2 * time.Millisecond}
	var slowSel CellSelection
	slowSel.setCell(1000, 1, 0)
	slowSel.extendCell(1039, 2, 39)
	slowProgress := 0
	if err := slowSel.Export(context.Background(), &bytes.Buffer{}, slow, 200, []Column{{Key: 1, Label: "A"}, {Key: 2, Label: "B"}}, ExportTSV, false, func(p ExportProgress) {
		slowProgress++
	}); err != nil {
		t.Fatal(err)
	}
	if slowProgress == 0 || slowProgress >= 40 {
		t.Fatalf("progress not rate-limited: %d callbacks for 40 rows", slowProgress)
	}
}

func p18TempFiles(t *testing.T, dir string) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(dir, ".winui-cell-export-*"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func p18WaitTempGone(t *testing.T, dir string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for len(p18TempFiles(t, dir)) != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("temporary export files left: %v", p18TempFiles(t, dir))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestP18CellExportBackgroundAtomicSuccess(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "cells.tsv")
	if err := os.WriteFile(target, []byte("old-target"), 0644); err != nil {
		t.Fatal(err)
	}
	src := &benchRows{vals: []string{"甲", "乙", "含\t制表符", "含,逗号"}}
	cols := []Column{{Key: 1, Label: "列一"}, {Key: 2, Label: "列二"}}
	var sel CellSelection
	sel.setCell(1, 1, 0)
	sel.extendCell(10, 2, 9)
	want := exportString(t, &sel, src, 1000, cols, ExportTSV, true)
	var e CellExport
	var res CellExportResult
	done := 0
	var progress []ExportProgress
	uiThread := uint32(0)
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 360, Height: 220}, p18ExportView{})
		if err != nil {
			return err
		}
		uiThread = windows.GetCurrentThreadId()
		startErr := e.Start(w, &sel, src, 1000, cols, CellExportOptions{
			Format: ExportTSV, Header: true, Path: target,
			Progress: func(p ExportProgress) {
				progress = append(progress, p)
				if windows.GetCurrentThreadId() != uiThread {
					t.Errorf("progress callback off UI thread")
				}
			},
			Done: func(r CellExportResult) {
				done++
				res = r
				if windows.GetCurrentThreadId() != uiThread {
					t.Errorf("Done callback off UI thread")
				}
				w.Close()
			},
		})
		if startErr != nil {
			w.Close()
			return startErr
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if done != 1 || res.Err != nil || res.Canceled || res.Rows != 10 || res.Total != 10 || res.Path != target {
		t.Fatalf("result = %+v done=%d", res, done)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != want {
		t.Fatalf("file err=%v\ngot  %q\nwant %q", err, data, want)
	}
	if len(progress) == 0 {
		t.Fatal("missing progress")
	}
	if last := progress[len(progress)-1]; last.Rows != 10 || last.Total != 10 || last.Bytes != res.Bytes {
		t.Fatalf("final progress %+v result bytes=%d", last, res.Bytes)
	}
	if left := p18TempFiles(t, dir); len(left) != 0 {
		t.Fatalf("temp files left after success: %v", left)
	}
}

func TestP18CellExportCancelPreservesTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "cells.csv")
	if err := os.WriteFile(target, []byte("keep-original"), 0644); err != nil {
		t.Fatal(err)
	}
	src := &p18SlowRows{n: 100, delay: 3 * time.Millisecond}
	cols := []Column{{Key: 1, Label: "A"}, {Key: 2, Label: "B"}}
	var sel CellSelection
	sel.setCell(1000, 1, 0)
	sel.extendCell(1099, 2, 99)
	var e CellExport
	var res CellExportResult
	done := 0
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 360, Height: 220}, p18ExportView{})
		if err != nil {
			return err
		}
		if err := e.Start(w, &sel, src, 100, cols, CellExportOptions{
			Format: ExportCSV, Header: true, Path: target,
			Done: func(r CellExportResult) {
				done++
				res = r
				w.Close()
			},
		}); err != nil {
			w.Close()
			return err
		}
		time.AfterFunc(30*time.Millisecond, func() {
			if !w.Post(func() { e.Cancel() }) {
				t.Errorf("cancel post failed")
			}
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if done != 1 || !res.Canceled || !errors.Is(res.Err, context.Canceled) || res.Rows >= 100 {
		t.Fatalf("cancel result = %+v done=%d", res, done)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "keep-original" {
		t.Fatalf("cancel damaged target: %q err=%v", data, err)
	}
	if left := p18TempFiles(t, dir); len(left) != 0 {
		t.Fatalf("cancel left temp files: %v", left)
	}
}

func TestP18CellExportWindowCloseCleansTempWithoutSuccess(t *testing.T) {
	dir := t.TempDir()
	var owner *host.Window
	target := filepath.Join(dir, "closed.tsv")
	if err := os.WriteFile(target, []byte("keep-close"), 0644); err != nil {
		t.Fatal(err)
	}
	src := &p18SlowRows{n: 100, delay: 3 * time.Millisecond}
	cols := []Column{{Key: 1, Label: "A"}, {Key: 2, Label: "B"}}
	var sel CellSelection
	sel.setCell(1000, 1, 0)
	sel.extendCell(1099, 2, 99)
	var e CellExport
	done, success := 0, 0
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 360, Height: 220}, p18ExportView{})
		if err != nil {
			return err
		}
		owner = w
		if err := e.Start(w, &sel, src, 100, cols, CellExportOptions{
			Format: ExportTSV, Header: true, Path: target,
			Done: func(r CellExportResult) {
				done++
				if r.Err == nil && !r.Canceled && r.Path != "" {
					success++
				}
			},
		}); err != nil {
			w.Close()
			return err
		}
		time.AfterFunc(25*time.Millisecond, func() {
			_ = w.Post(func() { w.Close() })
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p18WaitTempGone(t, dir)
	if e.Running() {
		t.Error("closed owner left export running")
	}
	if err := e.Start(owner, &sel, src, 100, cols, CellExportOptions{Path: target}); !errors.Is(err, ErrCellExportClosed) {
		t.Errorf("accepted export for a closed owner: %v", err)
	}
	if success != 0 {
		t.Fatalf("window close reported export success: done=%d success=%d", done, success)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "keep-close" {
		t.Fatalf("window close damaged target: %q err=%v", data, err)
	}
}

func TestP18CellExportRenameFailureAndSupersede(t *testing.T) {
	dir := t.TempDir()
	// Rename target directory: write completes, rename fails, temp is removed.
	dirTarget := filepath.Join(dir, "target-dir")
	if err := os.Mkdir(dirTarget, 0755); err != nil {
		t.Fatal(err)
	}
	src := &benchRows{vals: []string{"甲", "乙"}}
	cols := []Column{{Key: 1, Label: "A"}}
	var sel CellSelection
	sel.setCell(1, 1, 0)
	sel.extendCell(3, 1, 2)
	var e CellExport
	var res CellExportResult
	done := 0
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 360, Height: 220}, p18ExportView{})
		if err != nil {
			return err
		}
		if err := e.Start(w, &sel, src, 100, cols, CellExportOptions{
			Format: ExportTSV, Header: true, Path: dirTarget,
			Done: func(r CellExportResult) {
				done++
				res = r
				w.Close()
			},
		}); err != nil {
			w.Close()
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if done != 1 || res.Err == nil || res.Canceled {
		t.Fatalf("rename failure result = %+v done=%d", res, done)
	}
	if fi, err := os.Stat(dirTarget); err != nil || !fi.IsDir() {
		t.Fatalf("target directory damaged: %v %v", fi, err)
	}
	if left := p18TempFiles(t, dir); len(left) != 0 {
		t.Fatalf("rename failure left temp files: %v", left)
	}
	// Supersede: first slow export must never report success; second succeeds.
	slow := &p18SlowRows{n: 100, delay: 3 * time.Millisecond}
	fast := &benchRows{vals: []string{"快速"}}
	fastCols := []Column{{Key: 1, Label: "快速列"}}
	var selSlow, selFast CellSelection
	selSlow.setCell(1000, 1, 0)
	selSlow.extendCell(1099, 2, 99)
	selFast.setCell(1, 1, 0)
	selFast.extendCell(2, 1, 1)
	targetA, targetB := filepath.Join(dir, "a.tsv"), filepath.Join(dir, "b.tsv")
	var e2 CellExport
	var resB CellExportResult
	doneA, successA, doneB := 0, 0, 0
	err = host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 360, Height: 220}, p18ExportView{})
		if err != nil {
			return err
		}
		if err := e2.Start(w, &selSlow, slow, 100, []Column{{Key: 1, Label: "A"}, {Key: 2, Label: "B"}}, CellExportOptions{
			Format: ExportTSV, Header: true, Path: targetA,
			Done: func(r CellExportResult) {
				doneA++
				if r.Err == nil && !r.Canceled {
					successA++
				}
			},
		}); err != nil {
			w.Close()
			return err
		}
		time.AfterFunc(25*time.Millisecond, func() {
			_ = w.Post(func() {
				if err := e2.Start(w, &selFast, fast, 10, fastCols, CellExportOptions{
					Format: ExportTSV, Header: true, Path: targetB,
					Done: func(r CellExportResult) {
						doneB++
						resB = r
						w.Close()
					},
				}); err != nil {
					t.Errorf("supersede start failed: %v", err)
					w.Close()
				}
			})
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	p18WaitTempGone(t, dir)
	if doneB != 1 || resB.Err != nil || resB.Rows != 2 || resB.Path != targetB {
		t.Fatalf("supersede second result = %+v done=%d", resB, doneB)
	}
	if successA != 0 {
		t.Fatalf("stale generation reported success: doneA=%d successA=%d", doneA, successA)
	}
	if _, err := os.Stat(targetA); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale export produced targetA: %v", err)
	}
	if data, err := os.ReadFile(targetB); err != nil || !strings.HasPrefix(string(data), "快速列\r\n") {
		t.Fatalf("second export target: %q %v", data, err)
	}
}

func TestP18CellExportWriterOptionAndNoSelection(t *testing.T) {
	src := &benchRows{vals: []string{"甲", "乙"}}
	cols := []Column{{Key: 1, Label: "A"}}
	var sel CellSelection
	sel.setCell(1, 1, 0)
	sel.extendCell(3, 1, 2)
	var e CellExport
	var out bytes.Buffer
	var res CellExportResult
	done := 0
	noSelErr := error(nil)
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 360, Height: 220}, p18ExportView{})
		if err != nil {
			return err
		}
		var empty CellSelection
		noSelErr = e.Start(w, &empty, src, 100, cols, CellExportOptions{Writer: &out})
		if err := e.Start(w, &sel, src, 100, cols, CellExportOptions{
			Format: ExportTSV, Header: false, Writer: &out,
			Done: func(r CellExportResult) {
				done++
				res = r
				w.Close()
			},
		}); err != nil {
			w.Close()
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(noSelErr, ErrNoCellSelection) {
		t.Fatalf("no selection Start err = %v", noSelErr)
	}
	if done != 1 || res.Err != nil || res.Rows != 3 || out.String() != "乙\r\n甲\r\n乙\r\n" {
		t.Fatalf("writer result=%+v done=%d out=%q", res, done, out.String())
	}
}

func TestP18CellExportCompletedGenerationsReleaseWindowWatchers(t *testing.T) {
	src := &benchRows{vals: []string{"甲", "乙"}}
	cols := []Column{{Key: 1, Label: "A"}}
	var sel CellSelection
	sel.setCell(1, 1, 0)
	sel.extendCell(3, 1, 2)
	const jobsN = 32
	var base, observed int
	var doneCount int
	var firstErr error
	observedAll := false
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 360, Height: 220}, p18ExportView{})
		if err != nil {
			return err
		}
		base = runtime.NumGoroutine()
		jobs := make([]CellExport, jobsN)
		finishAll := func(r CellExportResult) {
			if r.Err != nil && firstErr == nil {
				firstErr = r.Err
			}
			doneCount++
			if doneCount != jobsN {
				return
			}
			deadline := time.Now().Add(2 * time.Second)
			for {
				observed = runtime.NumGoroutine()
				if observed <= base+4 || time.Now().After(deadline) {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			observedAll = true
			w.Close()
		}
		for i := range jobs {
			if err := jobs[i].Start(w, &sel, src, 100, cols, CellExportOptions{
				Writer: io.Discard,
				Done:   finishAll,
			}); err != nil {
				w.Close()
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !observedAll || doneCount != jobsN || firstErr != nil {
		t.Fatalf("completed exports: all=%v done=%d err=%v", observedAll, doneCount, firstErr)
	}
	if observed > base+4 {
		t.Fatalf("completed exports left goroutines behind: base=%d observed=%d (expected window watchers to exit)", base, observed)
	}
}
