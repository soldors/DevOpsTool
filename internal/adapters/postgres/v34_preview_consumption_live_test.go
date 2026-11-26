//go:build live

package postgres

import (
	"context"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/exec"
)

type v34ExecResolver struct{}

func (v34ExecResolver) Resolve(_ context.Context, ref core.CredentialRef) (core.Secrets, error) {
	if ref != "v34-credential" {
		return nil, core.NewError(core.ErrNotFound, "credential.resolve", "凭据引用不存在", nil)
	}
	return core.Secrets{"username": v34ROUser, "password": v34ROPW}, nil
}

func v34PreviewFor(t *testing.T, pg *v34PG, relation string, kind browse.ObjectKind, selected []string) *Preview {
	t.Helper()
	target, secrets := pg.target()
	ref := browse.ObjectRef{AssetID: target.AssetID, Driver: target.Driver, Database: target.Database, Schema: "catalog", Relation: relation, Kind: kind}
	page, err := New().ColumnsForRef(context.Background(), target, secrets, ref, core.Paging{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	preview, previewErr := BuildPreview(ref, page.Columns, selected, 10)
	if previewErr != nil {
		t.Fatal(previewErr)
	}
	return preview
}

func v34ExecutePreview(t *testing.T, pg *v34PG, preview *Preview) (core.RunID, core.Event) {
	t.Helper()
	events := core.NewDispatcher()
	service := exec.NewService(events, v34ExecResolver{})
	service.RegisterRunner(core.DriverPostgres, New())
	defer service.Close()
	stream := make(chan core.Event, 16)
	events.Subscribe(func(ev core.Event) { stream <- ev })
	target, _ := pg.target()
	target.CredentialRef = "v34-credential"
	id, err := service.Start(context.Background(), exec.Request{SessionID: core.SessionID("sess-v34-preview"), Generation: 1, Target: target, SQL: preview.SQL, Preview: preview.Limit, Timeout: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.After(20 * time.Second)
	for {
		select {
		case ev := <-stream:
			if ev.ID == string(id) && core.RunState(ev.State).Terminal() {
				return id, ev
			}
		case <-deadline:
			t.Fatal("preview execution did not reach a terminal event")
		}
	}
}

func v34AssertSuccessfulPreview(t *testing.T, pg *v34PG, preview *Preview, rows int) {
	t.Helper()
	id, terminal := v34ExecutePreview(t, pg, preview)
	if terminal.State != string(core.RunSucceeded) {
		t.Fatalf("PG%d terminal=%+v", pg.major, terminal)
	}
	result, ok := terminal.Payload.(*exec.Result)
	if !ok || result.RunID != id || result.Snapshot == nil || result.Snapshot.RunID != id {
		t.Fatalf("PG%d RunID ownership=%+v", pg.major, terminal.Payload)
	}
	if result.Snapshot.Target.AssetID != preview.Object.AssetID || result.Snapshot.SQL != preview.SQL || result.Snapshot.Permission != core.PermissionReadOnly {
		t.Fatalf("PG%d frozen snapshot=%+v", pg.major, result.Snapshot)
	}
	if len(result.Snapshot.Rows) != rows {
		t.Fatalf("PG%d rows=%d want=%d", pg.major, len(result.Snapshot.Rows), rows)
	}
}

func TestC3626PreviewConsumption(t *testing.T) {
	pg15, pg16 := newV34PG(t, 15), newV34PG(t, 16)
	t.Run("C3626_pg15", func(t *testing.T) {
		preview := v34PreviewFor(t, pg15, "metadata", browse.ObjectTable, []string{"id", "amount"})
		v34AssertSuccessfulPreview(t, pg15, preview, 0)
	})
	t.Run("C3627_pg16", func(t *testing.T) {
		preview := v34PreviewFor(t, pg16, "metadata", browse.ObjectTable, []string{"id", "amount"})
		v34AssertSuccessfulPreview(t, pg16, preview, 0)
	})
	t.Run("C3628_empty", func(t *testing.T) {
		preview := v34PreviewFor(t, pg16, "empty_table", browse.ObjectTable, nil)
		v34AssertSuccessfulPreview(t, pg16, preview, 0)
		_, terminal := v34ExecutePreview(t, pg16, preview)
		result := terminal.Payload.(*exec.Result)
		if result.Snapshot.ReadRows != 0 || result.Snapshot.Truncated {
			t.Fatalf("empty snapshot=%+v", result.Snapshot)
		}
	})
	t.Run("C3629_permission", func(t *testing.T) {
		preview := v34PreviewFor(t, pg16, "metadata", browse.ObjectTable, []string{"id"})
		pg16.exec(t, `REVOKE SELECT ON catalog.metadata FROM v34_ro`)
		id, terminal := v34ExecutePreview(t, pg16, preview)
		pg16.exec(t, `GRANT SELECT ON catalog.metadata TO v34_ro`)
		if terminal.State != string(core.RunFailed) || terminal.Err == nil || terminal.Err.Kind != core.ErrPermission || terminal.ID != string(id) {
			t.Fatalf("permission terminal=%+v", terminal)
		}
	})
	t.Run("C3630_stale_object", func(t *testing.T) {
		preview := v34PreviewFor(t, pg16, "metadata_view", browse.ObjectView, nil)
		pg16.exec(t, `DROP VIEW catalog.metadata_view`)
		id, terminal := v34ExecutePreview(t, pg16, preview)
		if terminal.State != string(core.RunFailed) || terminal.Err == nil || terminal.Err.Kind != core.ErrNotFound || terminal.ID != string(id) {
			t.Fatalf("stale terminal=%+v", terminal)
		}
	})
}
