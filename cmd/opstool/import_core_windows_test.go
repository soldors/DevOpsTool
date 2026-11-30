package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
	"opstool/internal/core/credentials"
	"opstool/internal/core/datatransfer"
)

type fakeImportInspector struct {
	description datatransfer.TableDescription
	err         error
}

func (f fakeImportInspector) InspectImportTable(context.Context, core.Target, core.Secrets, string, string) (datatransfer.TableDescription, error) {
	return f.description, f.err
}

type fakeImportRunner struct {
	request  datatransfer.ImportRequest
	result   datatransfer.ImportResult
	err      error
	progress []datatransfer.ImportProgress
	calls    int
}

func (f *fakeImportRunner) RunImport(_ context.Context, request datatransfer.ImportRequest, progress func(datatransfer.ImportProgress)) (datatransfer.ImportResult, error) {
	f.calls++
	f.request = request
	step := datatransfer.ImportProgress{Phase: datatransfer.ImportReading, RowsRead: 2, RowsStaged: 2}
	f.progress = append(f.progress, step)
	if progress != nil {
		progress(step)
	}
	return f.result, f.err
}

func importUITestWindow(t *testing.T) (*nativeWindow, *explorerNode, string) {
	t.Helper()
	parent := v22CreateParent(t)
	dir := t.TempDir()
	store, err := assets.Open(filepath.Join(dir, "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	record := assets.Record{ID: "imp", Name: "fixture", Driver: core.DriverPostgres, Host: "127.0.0.1",
		Port: 5432, Database: "db", Environment: core.EnvTesting, ReadOnly: true, CredentialRef: "cred"}
	if err := store.Save(record); err != nil {
		t.Fatal(err)
	}
	creds, err := credentials.Open(filepath.Join(dir, "creds.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.Put("cred", credentials.KindUserPass, map[string]string{"username": "u", "password": "p"}); err != nil {
		t.Fatal(err)
	}
	d := &nativeWindow{hwnd: parent, dpi: 96, app: newAppState(),
		live: &liveWorkbench{ctx: context.Background(), assets: store, creds: creds}}
	d.app.module = moduleSQL
	n := &explorerNode{id: "schema", asset: "imp",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: "db", Schema: "public"}}
	return d, n, dir
}

func bindWizardPreviewForTest(t *testing.T, d *nativeWindow, path, table string) {
	t.Helper()
	if fingerprint, err := datatransfer.FingerprintSource(path); err == nil {
		d.modal.wizardPreviewFingerprint = fingerprint
	}
	d.modal.wizardPreviewSignature = d.wizardImportSignature(&d.modal, table)
}

func TestRunImportUIPreflightConfirmRun(t *testing.T) {
	d, n, dir := importUITestWindow(t)
	source := filepath.Join(dir, "rows.csv")
	if err := os.WriteFile(source, []byte("id,name\n1,甲\n2,乙\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeImportRunner{result: datatransfer.ImportResult{
		State: datatransfer.ImportSucceeded, Transaction: datatransfer.TransactionCommitted,
		RowsRead: 2, RowsAttempted: 2, RowsStaged: 2, RowsCommitted: 2,
	}}
	d.importInspector = fakeImportInspector{description: datatransfer.TableDescription{Exists: false}}
	d.importRunner = runner
	d.modal = modalDialog{open: true, kind: modalWizard, hwnd: d.hwnd, wizardNode: n,
		wizardHeaders: []string{"id", "name"}, wizardWrite: true, wizardBatch: 500, wizardTx: true}
	mapping := []datatransfer.ColumnMapping{{TargetColumn: "id"}, {TargetColumn: "name"}}
	bindWizardPreviewForTest(t, d, source, "target")
	d.runImport(n, "target", "public",
		datatransfer.SourceOptions{Path: source}, mapping,
		[]datatransfer.NewColumn{{Name: "id", Type: datatransfer.TypeInteger}, {Name: "name", Type: datatransfer.TypeText}},
		datatransfer.ModeCreate, false, 500, false, -1)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		d.drainPending()
		if d.modal.wizardTerminal != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if runner.request.Plan == nil || runner.request.Confirmation == nil {
		t.Fatalf("runner did not receive plan/confirmation: %+v", runner.request)
	}
	if runner.calls != 1 {
		t.Fatalf("unchanged preview should run exactly once, calls=%d", runner.calls)
	}
	if runner.request.Plan.Table() != "target" || runner.request.Plan.Schema() != "public" || runner.request.Plan.Mode() != datatransfer.ModeCreate {
		t.Fatalf("plan target/mode = %s.%s %v", runner.request.Plan.Schema(), runner.request.Plan.Table(), runner.request.Plan.Mode())
	}
	if runner.request.Plan.Target().ReadOnly {
		t.Fatal("import target must be writable for the explicit request")
	}
	if d.modal.wizardTerminal == "" || !strings.Contains(d.modal.wizardTerminal, "[完成]") || !strings.Contains(d.modal.wizardTerminal, "已提交 2 行") {
		t.Fatalf("terminal=%q", d.modal.wizardTerminal)
	}
	if !strings.Contains(strings.Join(d.modal.wizardLog, "\n"), "预检通过") {
		t.Fatalf("missing preflight log: %q", d.modal.wizardLog)
	}
	if len(d.modal.wizardPreview) != 2 || d.modal.wizardHeaders[1] != "name" {
		t.Fatalf("plan preview not applied: %#v", d.modal.wizardPreview)
	}
}

func TestRunImportUITerminalUnknownDoesNotClaimRollback(t *testing.T) {
	d, n, dir := importUITestWindow(t)
	source := filepath.Join(dir, "rows.csv")
	if err := os.WriteFile(source, []byte("id\n1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.importInspector = fakeImportInspector{description: datatransfer.TableDescription{Exists: false}}
	d.importRunner = &fakeImportRunner{result: datatransfer.ImportResult{
		State: datatransfer.ImportFailed, Transaction: datatransfer.TransactionCommitUnknown,
		RowsRead: 1, RowsUnknown: 1,
	}}
	d.modal = modalDialog{open: true, kind: modalWizard, hwnd: d.hwnd, wizardNode: n,
		wizardHeaders: []string{"id"}, wizardWrite: true, wizardBatch: 500, wizardTx: true}
	bindWizardPreviewForTest(t, d, source, "target")
	d.runImport(n, "target", "public", datatransfer.SourceOptions{Path: source},
		[]datatransfer.ColumnMapping{{TargetColumn: "id"}},
		[]datatransfer.NewColumn{{Name: "id", Type: datatransfer.TypeInteger}},
		datatransfer.ModeCreate, false, 500, false, -1)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		d.drainPending()
		if d.modal.wizardTerminal != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !strings.Contains(d.modal.wizardTerminal, "[未知]") || !strings.Contains(d.modal.wizardTerminal, "独立核对") {
		t.Fatalf("unknown terminal misreported: %q", d.modal.wizardTerminal)
	}
	if strings.Contains(d.modal.wizardTerminal, "已回滚") {
		t.Fatalf("unknown terminal claimed rollback: %q", d.modal.wizardTerminal)
	}
}

func TestImportTerminalTextPartialAndCanceled(t *testing.T) {
	if got := importTerminalText(datatransfer.ImportResult{Transaction: datatransfer.TransactionPartialCommitted,
		RowsCommitted: 5, RowsUnknown: 1}, nil); !strings.Contains(got, "部分成功") {
		t.Fatalf("partial=%q", got)
	}
	if got := importTerminalText(datatransfer.ImportResult{State: datatransfer.ImportCanceled,
		Transaction: datatransfer.TransactionRolledBack}, nil); !strings.Contains(got, "已回滚") {
		t.Fatalf("canceled=%q", got)
	}
	if got := importTerminalText(datatransfer.ImportResult{State: datatransfer.ImportFailed},
		core.NewError(core.ErrPermission, "test", "只读目标不允许导入", errors.New("raw"))); !strings.Contains(got, "只读目标不允许导入") ||
		strings.Contains(got, "raw") {
		t.Fatalf("classified error leaked raw cause: %q", got)
	}
}

type blockingImportRunner struct {
	started chan struct{}
}

func (b *blockingImportRunner) RunImport(ctx context.Context, _ datatransfer.ImportRequest, progress func(datatransfer.ImportProgress)) (datatransfer.ImportResult, error) {
	if progress != nil {
		progress(datatransfer.ImportProgress{Phase: datatransfer.ImportReading, RowsRead: 1})
	}
	close(b.started)
	<-ctx.Done()
	return datatransfer.ImportResult{State: datatransfer.ImportCanceled, Transaction: datatransfer.TransactionRolledBack,
		RowsRead: 1, RowsSkipped: 1}, nil
}

type mutatingInspector struct {
	path string
	once bool
}

func (m *mutatingInspector) InspectImportTable(context.Context, core.Target, core.Secrets, string, string) (datatransfer.TableDescription, error) {
	if !m.once {
		m.once = true
		_ = os.WriteFile(m.path, []byte("id\n2\n3\n"), 0o600)
	}
	return datatransfer.TableDescription{Exists: false}, nil
}

func TestRunImportUICancelReportsRolledBack(t *testing.T) {
	d, n, dir := importUITestWindow(t)
	source := filepath.Join(dir, "rows.csv")
	if err := os.WriteFile(source, []byte("id\n1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &blockingImportRunner{started: make(chan struct{})}
	d.importInspector = fakeImportInspector{description: datatransfer.TableDescription{Exists: false}}
	d.importRunner = runner
	d.modal = modalDialog{open: true, kind: modalWizard, hwnd: d.hwnd, wizardNode: n,
		wizardHeaders: []string{"id"}, wizardWrite: true, wizardBatch: 500, wizardTx: true}
	bindWizardPreviewForTest(t, d, source, "target")
	d.runImport(n, "target", "public", datatransfer.SourceOptions{Path: source},
		[]datatransfer.ColumnMapping{{TargetColumn: "id"}},
		[]datatransfer.NewColumn{{Name: "id", Type: datatransfer.TypeInteger}},
		datatransfer.ModeCreate, false, 500, false, -1)
	select {
	case <-runner.started:
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not start")
	}
	if d.modal.onCancel == nil {
		t.Fatal("cancel callback missing")
	}
	d.modal.onCancel()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		d.drainPending()
		if d.modal.wizardTerminal != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !strings.Contains(d.modal.wizardTerminal, "[已取消]") || !strings.Contains(d.modal.wizardTerminal, "已回滚") {
		t.Fatalf("cancel terminal=%q", d.modal.wizardTerminal)
	}
}

func TestRunImportUIRejectsChangedSourceBeforeRun(t *testing.T) {
	d, n, dir := importUITestWindow(t)
	source := filepath.Join(dir, "rows.csv")
	if err := os.WriteFile(source, []byte("id\n1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeImportRunner{result: datatransfer.ImportResult{State: datatransfer.ImportSucceeded, Transaction: datatransfer.TransactionCommitted}}
	d.importInspector = &mutatingInspector{path: source}
	d.importRunner = runner
	d.modal = modalDialog{open: true, kind: modalWizard, hwnd: d.hwnd, wizardNode: n,
		wizardHeaders: []string{"id"}, wizardWrite: true, wizardBatch: 500, wizardTx: true}
	bindWizardPreviewForTest(t, d, source, "target")
	d.runImport(n, "target", "public", datatransfer.SourceOptions{Path: source},
		[]datatransfer.ColumnMapping{{TargetColumn: "id"}},
		[]datatransfer.NewColumn{{Name: "id", Type: datatransfer.TypeInteger}},
		datatransfer.ModeCreate, false, 500, false, -1)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		d.drainPending()
		if d.modal.wizardTerminal != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !strings.Contains(d.modal.wizardTerminal, "源文件校验失败") {
		t.Fatalf("changed source terminal=%q", d.modal.wizardTerminal)
	}
	if runner.request.Plan != nil {
		t.Fatal("runner must not receive a plan after source change")
	}
}

func TestImportCancelMessageMatchesTransactionState(t *testing.T) {
	if got := importTerminalText(datatransfer.ImportResult{State: datatransfer.ImportCanceled,
		Transaction: datatransfer.TransactionNotStarted}, context.Canceled); strings.Contains(got, "已回滚") ||
		!strings.Contains(got, "未开始写入") {
		t.Fatalf("not-started cancel=%q", got)
	}
	if got := importTerminalText(datatransfer.ImportResult{State: datatransfer.ImportCanceled,
		Transaction: datatransfer.TransactionRolledBack}, context.Canceled); !strings.Contains(got, "已回滚") {
		t.Fatalf("rolled-back cancel=%q", got)
	}
	if got := importTerminalText(datatransfer.ImportResult{State: datatransfer.ImportFailed,
		Transaction: datatransfer.TransactionCommitUnknown, RowsUnknown: 1}, context.Canceled); !strings.Contains(got, "未知") ||
		!strings.Contains(got, "独立核对") || strings.Contains(got, "已回滚") {
		t.Fatalf("commit-unknown cancel=%q", got)
	}
	if got := importTerminalText(datatransfer.ImportResult{State: datatransfer.ImportFailed,
		Transaction: datatransfer.TransactionPartialCommitted, RowsCommitted: 3}, context.Canceled); !strings.Contains(got, "部分成功") {
		t.Fatalf("partial cancel=%q", got)
	}
}

func waitWizardSettled(d *nativeWindow, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		d.drainPending()
		if !d.modal.wizardBusy && d.modal.wizardTerminal != "" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestWizardChangedPreviewRequiresSecondApproval(t *testing.T) {
	d, n, dir := importUITestWindow(t)
	source := filepath.Join(dir, "rows.csv")
	if err := os.WriteFile(source, []byte("id,name\n1,old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeImportRunner{result: datatransfer.ImportResult{State: datatransfer.ImportSucceeded,
		Transaction: datatransfer.TransactionCommitted, RowsCommitted: 1}}
	d.importInspector = fakeImportInspector{description: datatransfer.TableDescription{Exists: false}}
	d.importRunner = runner
	edit := wizardEdit(t, d.hwnd, "target")
	d.modal = modalDialog{open: true, kind: modalWizard, hwnd: d.hwnd, edit: edit, wizardNode: n,
		wizardPath: source, wizardHeaders: []string{"id", "name"}, wizardPreview: [][]string{{"1", "old"}},
		wizardWrite: true, wizardBatch: 500, wizardTx: true, wizardInclude: []bool{true, true},
		wizardTargets: []string{"id", "name"}, wizardTypes: []string{"BIGINT", "TEXT"}}
	if err := os.WriteFile(source, []byte("id,name\n1,new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.startWizardImport()
	waitWizardSettled(d, 5*time.Second)
	if runner.request.Plan != nil {
		t.Fatal("changed preview started RunImport on the first click")
	}
	if !strings.Contains(d.modal.wizardTerminal, "需确认") || len(d.modal.wizardPreview) != 1 || d.modal.wizardPreview[0][1] != "new" {
		t.Fatalf("preview not refreshed: terminal=%q preview=%v", d.modal.wizardTerminal, d.modal.wizardPreview)
	}
	d.startWizardImport()
	waitWizardSettled(d, 5*time.Second)
	if runner.request.Plan == nil || !strings.Contains(d.modal.wizardTerminal, "[完成]") {
		t.Fatalf("second approval did not run: terminal=%q", d.modal.wizardTerminal)
	}
}

func TestWizardImportSignatureCoversBindingInputs(t *testing.T) {
	m := &modalDialog{wizardPath: "a.csv", wizardSheet: 0, wizardSheets: []string{"S1", "S2"},
		wizardHeaders: []string{"id"}, wizardInclude: []bool{true}, wizardTargets: []string{"id"},
		wizardMap: []int{0}, wizardTypes: []string{"BIGINT"}, wizardWrite: true}
	d := &nativeWindow{dpi: 96}
	base := d.wizardImportSignature(m, "t")
	if got := d.wizardImportSignature(m, "t2"); got == base {
		t.Fatal("target table not bound")
	}
	m.wizardMap[0] = -1
	if d.wizardImportSignature(m, "t") == base {
		t.Fatal("mapping not bound")
	}
	m.wizardMap[0] = 0
	m.wizardClear = true
	if d.wizardImportSignature(m, "t") == base {
		t.Fatal("clear option not bound")
	}
	m.wizardClear = false
	m.wizardSheet = 1
	if d.wizardImportSignature(m, "t") == base {
		t.Fatal("worksheet not bound")
	}
}
