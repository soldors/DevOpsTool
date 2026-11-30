package datatransfer

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

type discardImportSession struct {
	columns       int
	batches       int
	rows          int
	maxArgs       int
	maxBatchBytes int
}

func (s *discardImportSession) InspectImportTable(context.Context, string, string) (TableDescription, error) {
	return TableDescription{}, nil
}
func (s *discardImportSession) LockImportTable(context.Context, string, string) error { return nil }
func (s *discardImportSession) ExecImport(_ context.Context, statement string, args []any) error {
	if !strings.HasPrefix(statement, "INSERT") {
		return nil
	}
	s.batches++
	s.rows += len(args) / s.columns
	if len(args) > s.maxArgs {
		s.maxArgs = len(args)
	}
	bytes := 0
	for _, arg := range args {
		if value, ok := arg.(string); ok {
			bytes += len(value)
		}
	}
	if bytes > s.maxBatchBytes {
		s.maxBatchBytes = bytes
	}
	return nil
}
func (s *discardImportSession) CommitImport(context.Context) error   { return nil }
func (s *discardImportSession) RollbackImport(context.Context) error { return nil }
func (s *discardImportSession) CloseImport() error                   { return nil }

type discardImportBackend struct{ session *discardImportSession }

func (b *discardImportBackend) OpenImport(context.Context, *Plan, core.Secrets, bool) (ImportSession, error) {
	return b.session, nil
}

func TestImportWideTableResourceMeasurement(t *testing.T) {
	if os.Getenv("OPSTOOL_IMPORT_BENCH") != "1" {
		t.Skip("set OPSTOOL_IMPORT_BENCH=1 to record 10k-row resource usage")
	}
	const (
		rows    = 10_000
		columns = 32
	)
	path := filepath.Join(t.TempDir(), "wide-10k.csv")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := bufio.NewWriterSize(file, 64*1024)
	for column := 0; column < columns; column++ {
		if column > 0 {
			writer.WriteByte(',')
		}
		fmt.Fprintf(writer, "c%d", column)
	}
	writer.WriteByte('\n')
	for row := 0; row < rows; row++ {
		for column := 0; column < columns; column++ {
			if column > 0 {
				writer.WriteByte(',')
			}
			fmt.Fprintf(writer, "值-%d-%d", row, column)
		}
		writer.WriteByte('\n')
	}
	if err := writer.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	mapping := make([]ColumnMapping, columns)
	for i := range mapping {
		mapping[i].TargetColumn = fmt.Sprintf("c%d", i)
	}
	target := importTestTarget(core.DriverPostgres)
	runtime.GC()
	var beforePreflight, afterPreflight, beforeRun, afterRun runtime.MemStats
	runtime.ReadMemStats(&beforePreflight)
	preflightStart := time.Now()
	plan, err := Preflight(context.Background(), &fakeImportInspector{}, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: path}, Target: target, Schema: "public", Table: "wide", Mode: ModeCreate,
		Mapping: mapping, BatchRows: 500, PreviewLimit: 50,
	})
	if err != nil {
		t.Fatal(err)
	}
	preflightElapsed := time.Since(preflightStart)
	runtime.ReadMemStats(&afterPreflight)
	confirmation, err := plan.Confirm(target, false)
	if err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	runtime.ReadMemStats(&beforeRun)
	session := &discardImportSession{columns: columns}
	runStart := time.Now()
	result, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, &discardImportBackend{session: session}, nil)
	runElapsed := time.Since(runStart)
	runtime.ReadMemStats(&afterRun)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Preview()) != 50 || result.RowsCommitted != rows || session.batches != 20 || session.maxArgs != 500*columns {
		t.Fatalf("preview=%d result=%+v session=%+v", len(plan.Preview()), result, session)
	}
	t.Logf("rows=%d columns=%d batches=%d maxArgs=%d maxBatchBytes=%d", rows, columns, session.batches, session.maxArgs, session.maxBatchBytes)
	t.Logf("preflight elapsed=%s totalAlloc=%d heapAlloc=%d", preflightElapsed, afterPreflight.TotalAlloc-beforePreflight.TotalAlloc, int64(afterPreflight.HeapAlloc)-int64(beforePreflight.HeapAlloc))
	t.Logf("run elapsed=%s totalAlloc=%d heapAlloc=%d", runElapsed, afterRun.TotalAlloc-beforeRun.TotalAlloc, int64(afterRun.HeapAlloc)-int64(beforeRun.HeapAlloc))
}
