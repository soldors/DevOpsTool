package datatransfer

import (
	"context"
	"os"
	"strings"
	"testing"

	"opstool/internal/core"
)

type driftBackend struct {
	*fakeImportBackend
	mutateOriginal bool
	midImport      bool
	originalPath   string
}

func (b *driftBackend) OpenImport(ctx context.Context, plan *Plan, secrets core.Secrets, transactional bool) (ImportSession, error) {
	b.originalPath = plan.SourceFingerprint().Path
	if b.mutateOriginal {
		if err := os.WriteFile(b.originalPath, []byte("id,label\n1,new\n2,new2\n"), 0o600); err != nil {
			return nil, err
		}
	}
	session, err := b.fakeImportBackend.OpenImport(ctx, plan, secrets, transactional)
	if err != nil || !b.midImport {
		return session, err
	}
	return &driftSession{ImportSession: session, backend: b}, nil
}

type driftSession struct {
	ImportSession
	backend *driftBackend
	first   bool
}

func (s *driftSession) ExecImport(ctx context.Context, statement string, args []any) error {
	err := s.ImportSession.ExecImport(ctx, statement, args)
	if err == nil && !s.first && len(args) > 0 {
		s.first = true
		if writeErr := os.WriteFile(s.backend.originalPath, []byte("id,label\n9,drift\n"), 0o600); writeErr != nil {
			return writeErr
		}
	}
	return err
}

func TestImportSnapshotKeepsConfirmedRowsWhenOriginalChanges(t *testing.T) {
	for _, mid := range []bool{false, true} {
		desc := TableDescription{Exists: true, Kind: "table", Columns: []TableColumn{
			{Name: "id", TypeName: "integer", Ordinal: 1, CanInsert: true},
			{Name: "label", TypeName: "text", Ordinal: 2, CanInsert: true},
		}}
		plan, confirmation, backend := importPlanForTest(t, "id,label\n1,old\n2,old2\n", ModeAppend, TransactionPerBatch, desc)
		drift := &driftBackend{fakeImportBackend: backend, mutateOriginal: !mid, midImport: mid}
		result, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, drift, nil)
		if err != nil {
			t.Fatalf("mid=%v err=%v", mid, err)
		}
		if result.RowsCommitted != 2 {
			t.Fatalf("mid=%v committed=%d", mid, result.RowsCommitted)
		}
		for _, args := range backend.session.args {
			if len(args) == 2 && args[1] != "old" && args[1] != "old2" {
				t.Fatalf("mid=%v unconfirmed row committed: %v", mid, args)
			}
		}
	}
}

func importSnapshotTempCount(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "opstool-import-source-") {
			count++
		}
	}
	return count
}

func TestImportSnapshotLeavesNoTempFile(t *testing.T) {
	before := importSnapshotTempCount(t)
	desc := TableDescription{Exists: true, Kind: "table", Columns: []TableColumn{
		{Name: "id", TypeName: "integer", Ordinal: 1, CanInsert: true},
		{Name: "label", TypeName: "text", Ordinal: 2, CanInsert: true},
	}}
	plan, confirmation, backend := importPlanForTest(t, "id,label\n1,old\n", ModeAppend, TransactionFull, desc)
	if _, err := ExecuteImport(context.Background(), ImportRequest{Plan: plan, Confirmation: confirmation}, backend, nil); err != nil {
		t.Fatal(err)
	}
	if after := importSnapshotTempCount(t); after != before {
		t.Fatalf("temp snapshot leaked: before=%d after=%d", before, after)
	}
}
