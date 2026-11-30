package datatransfer

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeImportExec struct {
	execs      []string
	argCounts  []int
	savepoints []string
	rollbacks  []string
	releases   []string
	fail       func(query string, args []any) error
}

func (f *fakeImportExec) Exec(_ context.Context, query string, args ...any) error {
	f.execs = append(f.execs, query)
	f.argCounts = append(f.argCounts, len(args))
	if f.fail != nil {
		return f.fail(query, args)
	}
	return nil
}

func (f *fakeImportExec) Savepoint(_ context.Context, name string) error {
	f.savepoints = append(f.savepoints, name)
	return nil
}

func (f *fakeImportExec) RollbackTo(_ context.Context, name string) error {
	f.rollbacks = append(f.rollbacks, name)
	return nil
}

func (f *fakeImportExec) Release(_ context.Context, name string) error {
	f.releases = append(f.releases, name)
	return nil
}

func importRowsOf(lines [][]string, start int) func(func([]string, int) error) error {
	return func(yield func([]string, int) error) error {
		for i, row := range lines {
			if err := yield(row, start+i); err != nil {
				return err
			}
		}
		return nil
	}
}

func TestImportStreamContinuesPerRowInTransaction(t *testing.T) {
	bad := "bad"
	fake := &fakeImportExec{fail: func(query string, args []any) error {
		for _, a := range args {
			if s, ok := a.(string); ok && s == bad {
				return errors.New("constraint violation")
			}
		}
		return nil
	}}
	var lines []int
	var progress [][2]int
	written, err := ImportStream(context.Background(), fake, ImportOptions{
		Dialect: "postgres", Qualified: `"public"."t"`, Columns: []string{"id", "name"}, Batch: 3,
		UseTx: true, ContinueOnError: true,
		Progress: func(done, skipped int, _ string) { progress = append(progress, [2]int{done, skipped}) },
		RowError: func(line int, _ error) { lines = append(lines, line) },
	}, importRowsOf([][]string{
		{"1", "ok"}, {"2", bad}, {"3", "ok"}, {"4", "ok"}, {"5", "ok"},
	}, 2))
	if err != nil {
		t.Fatal(err)
	}
	if written != 4 {
		t.Fatalf("written=%d want 4", written)
	}
	if len(fake.execs) != 5 {
		t.Fatalf("execs=%d want 5", len(fake.execs))
	}
	if len(lines) != 1 || lines[0] != 3 {
		t.Fatalf("row error lines=%v want [3]", lines)
	}
	if len(fake.rollbacks) == 0 || fake.rollbacks[0] != importBatchSavepoint {
		t.Fatalf("rollbacks=%v", fake.rollbacks)
	}
	if len(progress) != 2 || progress[1] != [2]int{4, 1} {
		t.Fatalf("progress=%v", progress)
	}
	if !strings.Contains(fake.execs[0], `VALUES ($1, $2), ($3, $4), ($5, $6)`) {
		t.Fatalf("batch sql=%s", fake.execs[0])
	}
}

func TestImportStreamStopsWithoutContinue(t *testing.T) {
	fake := &fakeImportExec{fail: func(string, []any) error { return errors.New("boom") }}
	written, err := ImportStream(context.Background(), fake, ImportOptions{
		Dialect: "mssql", Qualified: "[dbo].[t]", Columns: []string{"id"}, Batch: 2, UseTx: true,
	}, importRowsOf([][]string{{"1"}, {"2"}, {"3"}}, 2))
	if err == nil || written != 0 {
		t.Fatalf("err=%v written=%d", err, written)
	}
	if len(fake.execs) != 1 {
		t.Fatalf("execs=%d want 1", len(fake.execs))
	}
	if len(fake.rollbacks) != 0 || len(fake.releases) != 0 {
		t.Fatalf("unexpected savepoint cleanup rollbacks=%v releases=%v", fake.rollbacks, fake.releases)
	}
}

func TestImportStreamNoTransactionRetriesRows(t *testing.T) {
	fake := &fakeImportExec{fail: func(query string, args []any) error {
		if len(args) > 1 {
			return errors.New("batch rejected")
		}
		return nil
	}}
	written, err := ImportStream(context.Background(), fake, ImportOptions{
		Dialect: "postgres", Qualified: `"t"`, Columns: []string{"id"}, Batch: 2, ContinueOnError: true,
	}, importRowsOf([][]string{{"1"}, {"2"}, {"3"}}, 2))
	if err != nil || written != 3 {
		t.Fatalf("err=%v written=%d", err, written)
	}
	if len(fake.savepoints) != 0 {
		t.Fatalf("savepoints without tx: %v", fake.savepoints)
	}
	if len(fake.execs) != 4 {
		t.Fatalf("execs=%d want 4", len(fake.execs))
	}
}

func TestImportStreamCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fake := &fakeImportExec{}
	written, err := ImportStream(ctx, fake, ImportOptions{
		Dialect: "postgres", Qualified: `"t"`, Columns: []string{"id"}, Batch: 10, UseTx: true,
	}, func(yield func([]string, int) error) error {
		if err := yield([]string{"1"}, 2); err != nil {
			return err
		}
		cancel()
		return yield([]string{"2"}, 3)
	})
	if !errors.Is(err, context.Canceled) || written != 0 {
		t.Fatalf("err=%v written=%d", err, written)
	}
	if len(fake.execs) != 0 {
		t.Fatalf("execs=%v", fake.execs)
	}
}

func TestImportStreamCapsBatchByParameterLimit(t *testing.T) {
	cols := make([]string, 171)
	for i := range cols {
		cols[i] = "c" + strings.Repeat("x", 1)
	}
	rows := make([][]string, 12)
	for i := range rows {
		rows[i] = make([]string, 171)
	}
	fake := &fakeImportExec{}
	written, err := ImportStream(context.Background(), fake, ImportOptions{
		Dialect: "mssql", Qualified: "[dbo].[wide]", Columns: cols, Batch: 500, UseTx: true,
	}, importRowsOf(rows, 2))
	if err != nil || written != 12 {
		t.Fatalf("err=%v written=%d", err, written)
	}
	if len(fake.argCounts) != 2 || fake.argCounts[0] != 11*171 || fake.argCounts[1] != 171 {
		t.Fatalf("arg counts=%v", fake.argCounts)
	}
}

func TestBuildInsertSQLPlaceholdersAndQuoting(t *testing.T) {
	got := BuildInsertSQL("postgres", `"s"."t"`, []string{"a", `b"c`}, 2)
	want := `INSERT INTO "s"."t" ("a", "b""c") VALUES ($1, $2), ($3, $4)`
	if got != want {
		t.Fatalf("postgres sql=%q", got)
	}
	got = BuildInsertSQL("mssql", "[dbo].[t]", []string{"a]b"}, 1)
	want = `INSERT INTO [dbo].[t] ([a]]b]) VALUES (@p1)`
	if got != want {
		t.Fatalf("mssql sql=%q", got)
	}
}

type abortingImportExec struct {
	fakeImportExec
	aborted bool
}

func (f *abortingImportExec) Exec(ctx context.Context, query string, args ...any) error {
	if f.aborted {
		return errors.New("current transaction is aborted")
	}
	err := f.fakeImportExec.Exec(ctx, query, args...)
	if err != nil && strings.Contains(err.Error(), "bad") {
		f.aborted = true
	}
	return err
}

func (f *abortingImportExec) RollbackTo(ctx context.Context, name string) error {
	f.aborted = false
	return f.fakeImportExec.RollbackTo(ctx, name)
}

func TestImportStreamRecoversFromAbortedTransaction(t *testing.T) {
	fake := &abortingImportExec{fakeImportExec: fakeImportExec{fail: func(_ string, args []any) error {
		for _, a := range args {
			if s, ok := a.(string); ok && s == "bad" {
				return errors.New("bad value")
			}
		}
		return nil
	}}}
	var failed []int
	written, err := ImportStream(context.Background(), fake, ImportOptions{
		Dialect: "postgres", Qualified: `"t"`, Columns: []string{"v"}, Batch: 3, UseTx: true,
		ContinueOnError: true, RowError: func(line int, _ error) { failed = append(failed, line) },
	}, importRowsOf([][]string{{"ok1"}, {"bad"}, {"ok2"}, {"ok3"}}, 2))
	if err != nil || written != 3 {
		t.Fatalf("err=%v written=%d", err, written)
	}
	if len(failed) != 1 || failed[0] != 3 {
		t.Fatalf("failed lines=%v", failed)
	}
	if fake.aborted {
		t.Fatal("transaction left aborted")
	}
}
