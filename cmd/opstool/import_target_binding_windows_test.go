package main

// import_target_binding_windows_test.go · 导入批准绑定完整目标与稳定快照。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/credentials"
	"opstool/internal/core/datatransfer"
)

func prepareWizardImportBinding(t *testing.T, mode datatransfer.ImportMode, clear bool) (*nativeWindow, *explorerNode, string, *fakeImportRunner, string) {
	t.Helper()
	d, n, dir := importUITestWindow(t)
	source := filepath.Join(dir, "orders.csv")
	if err := os.WriteFile(source, []byte("id,name\n1,old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeImportRunner{result: datatransfer.ImportResult{
		State: datatransfer.ImportSucceeded, Transaction: datatransfer.TransactionCommitted, RowsCommitted: 1,
	}}
	d.importInspector = fakeImportInspector{description: datatransfer.TableDescription{
		Exists: mode != datatransfer.ModeCreate, Kind: "table",
		Columns: []datatransfer.TableColumn{
			{Name: "id", TypeName: "bigint", Ordinal: 1, CanInsert: true},
			{Name: "name", TypeName: "text", Ordinal: 2, Nullable: true, CanInsert: true},
		},
	}}
	d.importRunner = runner
	d.modal = modalDialog{open: true, kind: modalWizard, hwnd: d.hwnd, edit: wizardEdit(t, d.hwnd, "orders"),
		wizardNode: n, wizardPath: source, wizardHeaders: []string{"id", "name"},
		wizardPreview: [][]string{{"1", "old"}}, wizardWrite: true, wizardBatch: 500, wizardTx: true,
		wizardInclude: []bool{true, true}, wizardTargets: []string{"id", "name"},
		wizardTypes: []string{"BIGINT", "TEXT"}, wizardAppend: mode != datatransfer.ModeCreate,
		wizardClear: clear}
	bindWizardPreviewForTest(t, d, source, "orders")
	return d, n, dir, runner, source
}

func TestWizardChangedHostRequiresSecondApprovalAndRunsOnce(t *testing.T) {
	d, _, _, runner, _ := prepareWizardImportBinding(t, datatransfer.ModeCreate, false)
	record, ok := d.live.assets.Get("imp")
	if !ok {
		t.Fatal("missing fixture asset")
	}
	record.Host = "changed.db.example"
	if err := d.live.assets.Save(record); err != nil {
		t.Fatal(err)
	}
	d.startWizardImport()
	waitWizardSettled(d, 5*time.Second)
	if runner.calls != 0 || runner.request.Plan != nil {
		t.Fatalf("old approval ran against changed host: calls=%d plan=%+v", runner.calls, runner.request.Plan)
	}
	if d.modal.wizardConfirm != nil || d.modal.wizardPlan == nil {
		t.Fatalf("approval state not refreshed: confirm=%v plan=%v", d.modal.wizardConfirm, d.modal.wizardPlan)
	}
	if !strings.Contains(d.modal.wizardTerminal, "需确认") || !strings.Contains(d.modal.wizardTerminal, "changed.db.example") {
		t.Fatalf("new target not shown: %q", d.modal.wizardTerminal)
	}
	d.startWizardImport()
	waitWizardSettled(d, 5*time.Second)
	if runner.calls != 1 || runner.request.Plan == nil {
		t.Fatalf("second approval should run exactly once: calls=%d", runner.calls)
	}
	if got := runner.request.Plan.Target().Host; got != "changed.db.example" {
		t.Fatalf("run used %q rather than the newly approved host", got)
	}
}

func TestWizardChangedDatabaseOrCredentialRequiresNewApproval(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(t *testing.T, d *nativeWindow)
	}{
		{name: "database", mutate: func(t *testing.T, d *nativeWindow) {
			record, _ := d.live.assets.Get("imp")
			record.Database = "other"
			if err := d.live.assets.Save(record); err != nil {
				t.Fatal(err)
			}
			n := d.modal.wizardNode
			n.entry.Database = "other"
		}},
		{name: "credential-ref", mutate: func(t *testing.T, d *nativeWindow) {
			record, _ := d.live.assets.Get("imp")
			record.CredentialRef = "cred2"
			if err := d.live.assets.Save(record); err != nil {
				t.Fatal(err)
			}
			if err := d.live.creds.Put("cred2", credentials.KindUserPass,
				map[string]string{"username": "u2", "password": "p2"}); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, _, _, runner, _ := prepareWizardImportBinding(t, datatransfer.ModeCreate, false)
			tc.mutate(t, d)
			d.startWizardImport()
			waitWizardSettled(d, 5*time.Second)
			if runner.calls != 0 || runner.request.Plan != nil {
				t.Fatalf("stale approval executed import: calls=%d", runner.calls)
			}
			if !strings.Contains(d.modal.wizardTerminal, "需确认") {
				t.Fatalf("missing reapproval prompt: %q", d.modal.wizardTerminal)
			}
			d.startWizardImport()
			waitWizardSettled(d, 5*time.Second)
			if runner.calls != 1 || runner.request.Plan == nil {
				t.Fatalf("fresh approval did not run once: calls=%d", runner.calls)
			}
			if tc.name == "database" && runner.request.Plan.Target().Database != "other" {
				t.Fatalf("run database=%q", runner.request.Plan.Target().Database)
			}
			if tc.name == "credential-ref" && runner.request.Plan.Target().CredentialRef != "cred2" {
				t.Fatalf("run credential ref=%q", runner.request.Plan.Target().CredentialRef)
			}
		})
	}
}

func TestWizardClearApprovalDoesNotCrossSchemaForSameTable(t *testing.T) {
	d, n, _, runner, source := prepareWizardImportBinding(t, datatransfer.ModeReplace, true)
	mapping := []datatransfer.ColumnMapping{{TargetColumn: "id"}, {TargetColumn: "name"}}
	d.runImport(n, "orders", "audit", datatransfer.SourceOptions{Path: source}, mapping, nil,
		datatransfer.ModeReplace, true, 500, false, -1)
	waitWizardSettled(d, 5*time.Second)
	if runner.calls != 0 || runner.request.Plan != nil {
		t.Fatalf("clear approval for public.orders executed against audit.orders: calls=%d", runner.calls)
	}
	if d.modal.wizardConfirm != nil {
		t.Fatal("stale clear approval was retained")
	}
	if !strings.Contains(d.modal.wizardTerminal, "需确认") || !strings.Contains(d.modal.wizardTerminal, "audit.orders") {
		t.Fatalf("new target not shown: %q", d.modal.wizardTerminal)
	}
	n.entry.Schema = "audit"
	bindWizardPreviewForTest(t, d, source, "orders")
	d.runImport(n, "orders", "audit", datatransfer.SourceOptions{Path: source}, mapping, nil,
		datatransfer.ModeReplace, true, 500, false, -1)
	waitWizardSettled(d, 5*time.Second)
	if runner.calls != 1 || runner.request.Plan == nil {
		t.Fatalf("approved clear import did not run: calls=%d", runner.calls)
	}
	if got := runner.request.Plan.Schema(); got != "audit" {
		t.Fatalf("clear import ran in schema %q", got)
	}
	if runner.request.Confirmation == nil {
		t.Fatal("missing confirmation for approved clear import")
	}
}

func TestWizardTransactionChangeRequiresSecondApproval(t *testing.T) {
	d, _, _, runner, source := prepareWizardImportBinding(t, datatransfer.ModeAppend, false)
	d.modal.wizardMap = []int{0, 1}
	bindWizardPreviewForTest(t, d, source, "orders")
	d.modal.wizardTx = false
	d.startWizardImport()
	waitWizardSettled(d, 5*time.Second)
	if runner.calls != 0 || d.modal.wizardConfirm != nil {
		t.Fatalf("transaction change reused old approval: calls=%d confirm=%v", runner.calls, d.modal.wizardConfirm)
	}
	if !strings.Contains(d.modal.wizardTerminal, "需确认") || !strings.Contains(d.modal.wizardTerminal, "逐批提交") ||
		!strings.Contains(d.modal.wizardTerminal, "不会回滚已提交批次") {
		t.Fatalf("per-batch semantics not shown: %q", d.modal.wizardTerminal)
	}
	if d.modal.wizardPlan == nil {
		t.Fatal("missing refreshed plan")
	}
	if got := d.modal.wizardPlan.Transaction(); got != datatransfer.TransactionPerBatch {
		t.Fatalf("refreshed plan transaction=%v", got)
	}
	d.startWizardImport()
	waitWizardSettled(d, 5*time.Second)
	if runner.calls != 1 || runner.request.Plan == nil || runner.request.Confirmation == nil {
		t.Fatalf("second approval did not run once: calls=%d", runner.calls)
	}
	if got := runner.request.Plan.Transaction(); got != datatransfer.TransactionPerBatch {
		t.Fatalf("run transaction=%v", got)
	}
}

func TestWizardTableFingerprintChangeAfterPromptRequiresAnotherApproval(t *testing.T) {
	d, _, _, runner, source := prepareWizardImportBinding(t, datatransfer.ModeAppend, false)
	d.modal.wizardMap = []int{0, 1}
	bindWizardPreviewForTest(t, d, source, "orders")
	// 模拟第一次预检发现绑定变化：刷新确认页并记录表结构指纹。
	d.modal.wizardPreviewSignature = ""
	d.startWizardImport()
	waitWizardSettled(d, 5*time.Second)
	if runner.calls != 0 || d.modal.wizardPlan == nil || d.modal.wizardConfirm != nil {
		t.Fatalf("first refresh state: calls=%d terminal=%q", runner.calls, d.modal.wizardTerminal)
	}
	previous := d.modal.wizardPlan.TableFingerprint()
	if previous == "" || d.modal.wizardPreviewTableFingerprint != previous {
		t.Fatalf("table fingerprint not bound to confirmation: plan=%q bound=%q", previous, d.modal.wizardPreviewTableFingerprint)
	}
	inspector := d.importInspector.(fakeImportInspector)
	inspector.description.Columns = append([]datatransfer.TableColumn(nil), inspector.description.Columns...)
	inspector.description.Columns[1].Nullable = false
	d.importInspector = inspector
	d.startWizardImport()
	waitWizardSettled(d, 5*time.Second)
	if runner.calls != 0 || d.modal.wizardConfirm != nil {
		t.Fatalf("schema drift reused approval: calls=%d confirm=%v", runner.calls, d.modal.wizardConfirm)
	}
	if !strings.Contains(d.modal.wizardTerminal, "需确认") || d.modal.wizardPlan == nil {
		t.Fatalf("schema drift did not return to confirmation: %q", d.modal.wizardTerminal)
	}
	refreshed := d.modal.wizardPlan.TableFingerprint()
	if refreshed == previous || d.modal.wizardPreviewTableFingerprint != refreshed {
		t.Fatalf("schema fingerprint not refreshed: before=%q after=%q bound=%q",
			previous, refreshed, d.modal.wizardPreviewTableFingerprint)
	}
	d.startWizardImport()
	waitWizardSettled(d, 5*time.Second)
	if runner.calls != 1 || runner.request.Plan == nil || runner.request.Confirmation == nil {
		t.Fatalf("stable fingerprint did not run once: calls=%d", runner.calls)
	}
	if got := runner.request.Plan.TableFingerprint(); got != refreshed {
		t.Fatalf("run fingerprint=%q want %q", got, refreshed)
	}
}

type mutatingTargetInspector struct {
	store *assets.Store
	host  string
	once  bool
}

func (m *mutatingTargetInspector) InspectImportTable(context.Context, core.Target, core.Secrets, string, string) (datatransfer.TableDescription, error) {
	if !m.once {
		m.once = true
		if rec, ok := m.store.Get("imp"); ok {
			rec.Host = m.host
			_ = m.store.Save(rec)
		}
	}
	return datatransfer.TableDescription{Exists: false}, nil
}

func TestImportRunUsesOneTargetSnapshot(t *testing.T) {
	d, n, dir := importUITestWindow(t)
	source := filepath.Join(dir, "rows.csv")
	if err := os.WriteFile(source, []byte("id\n1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeImportRunner{result: datatransfer.ImportResult{State: datatransfer.ImportSucceeded,
		Transaction: datatransfer.TransactionCommitted, RowsCommitted: 1}}
	d.importInspector = &mutatingTargetInspector{store: d.live.assets, host: "background.example"}
	d.importRunner = runner
	d.modal = modalDialog{open: true, kind: modalWizard, hwnd: d.hwnd, wizardNode: n,
		wizardHeaders: []string{"id"}, wizardWrite: true, wizardBatch: 500, wizardTx: true}
	bindWizardPreviewForTest(t, d, source, "target")
	d.runImport(n, "target", "public", datatransfer.SourceOptions{Path: source},
		[]datatransfer.ColumnMapping{{TargetColumn: "id"}},
		[]datatransfer.NewColumn{{Name: "id", Type: datatransfer.TypeInteger}},
		datatransfer.ModeCreate, false, 500, false, -1)
	waitWizardSettled(d, 5*time.Second)
	if runner.request.Plan == nil || runner.request.Confirmation == nil {
		t.Fatalf("import did not run: %+v", runner.request)
	}
	if got := runner.request.Plan.Target().Host; got != "127.0.0.1" {
		t.Fatalf("run switched to a changed host mid-flight: %q", got)
	}
	rec, _ := d.live.assets.Get("imp")
	if rec.Host != "background.example" {
		t.Fatal("test inspector did not mutate the stored target")
	}
}
