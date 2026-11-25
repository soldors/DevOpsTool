//go:build live && windows

package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/exec"
	"opstool/internal/core/export"
	"opstool/internal/core/sqltext"
)

func TestV33C3586ConsumerContracts(t *testing.T) {
	pg := newV33PG(t, 16)
	target, secrets := pg.target()
	target.CredentialRef = "credential-consumer"
	t.Run("C3586", func(t *testing.T) {
		dispatcher := core.NewDispatcher()
		service := browse.NewService(dispatcher, v33StaticResolver{secrets: secrets})
		service.RegisterReader(core.DriverPostgres, New())
		t.Cleanup(service.Close)
		stream := make(chan core.Event, 8)
		dispatcher.Subscribe(func(ev core.Event) { stream <- ev })
		load := func() *browse.BrowseResult {
			id, err := service.Start(context.Background(), target, "session-directory", 1, browse.BrowseRequest{Kind: browse.KindColumns, Database: v33Database, Schema: "mixed", Relation: "partial", Page: core.Paging{Limit: 10}})
			if err != nil {
				t.Fatal(err)
			}
			for {
				select {
				case ev := <-stream:
					if ev.ID != string(id) {
						t.Fatalf("unrelated directory event: %+v", ev)
					}
					if ev.State == string(core.BrowseReady) {
						result, ok := ev.Payload.(*browse.BrowseResult)
						if !ok {
							t.Fatalf("directory payload = %+v", ev.Payload)
						}
						return result
					}
					if core.BrowseState(ev.State).Terminal() {
						t.Fatalf("directory terminal = %+v", ev)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("missing directory result")
				}
			}
		}
		first := load()
		second := load()
		if len(first.Identities) != 1 || len(second.Identities) != 1 || first.Identities[0] != second.Identities[0] {
			t.Fatalf("directory identity changed: first=%+v second=%+v", first.Identities, second.Identities)
		}
		v33LogConsumer(t, "C3586", first.Identities[0])
	})
	t.Run("C3587", func(t *testing.T) {
		script := "-- 头\nSELECT '中😀' AS 值;\nSELECT 2;"
		start := strings.Index(script, "SELECT '中")
		end := strings.Index(script, ";")
		statement, ok := sqltext.Locate(script, start, end)
		if !ok || statement.Start != start || statement.End != end || statement.Text != "SELECT '中😀' AS 值" {
			t.Fatalf("captured statement=%+v ok=%v", statement, ok)
		}
		v33LogConsumer(t, "C3587", statement)
	})
	t.Run("C3588", func(t *testing.T) {
		snapshot := v33ExecutionSnapshot(t, pg, `SELECT NULL::text AS n, 9007199254740993::bigint AS i, 0.10000000000000001::numeric AS d, '=公式' AS f`)
		if len(snapshot.Rows) != 1 || len(snapshot.Rows[0]) != 4 {
			t.Fatalf("cell snapshot rows=%+v", snapshot.Rows)
		}
		cells := snapshot.Rows[0]
		if cells[0].Value != nil || cells[0].Text != "" || cells[1].Text != "9007199254740993" || cells[2].Text != "0.10000000000000001" || cells[3].Text != "=公式" {
			t.Fatalf("cell contract values=%+v", cells)
		}
		observation := make([]map[string]any, len(cells))
		for i, cell := range cells {
			observation[i] = map[string]any{"column": snapshot.Columns[i].Name, "type": fmt.Sprintf("%T", cell.Value), "text": cell.Text, "null": cell.Value == nil}
		}
		v33LogConsumer(t, "C3588", observation)
	})
	t.Run("C3589", func(t *testing.T) {
		snapshot := v33ExecutionSnapshot(t, pg, `SELECT 1 AS id, 'a,b' AS label`)
		dispatcher := core.NewDispatcher()
		service := export.NewService(dispatcher)
		stream := make(chan core.Event, 16)
		dispatcher.Subscribe(func(ev core.Event) { stream <- ev })
		id, err := service.Start(context.Background(), export.Request{TargetPath: t.TempDir() + "/events.csv", Snapshot: snapshot, IncludeHeader: true})
		if err != nil {
			t.Fatal(err)
		}
		var states []string
		var outcome *export.Outcome
		for {
			ev := <-stream
			if ev.ID != string(id) || ev.Kind != core.EventExport || ev.Seq != uint64(len(states)+1) {
				t.Fatalf("export event identity=%+v", ev)
			}
			states = append(states, ev.State)
			if ev.State == "succeeded" {
				outcome, _ = ev.Payload.(*export.Outcome)
			}
			if ev.State == "succeeded" || ev.State == "failed" || ev.State == "canceled" {
				break
			}
		}
		service.Close()
		if outcome == nil || outcome.TransferID != id || outcome.RowsWritten != 1 || len(states) < 2 || states[0] != "running" || states[len(states)-1] != "succeeded" {
			t.Fatalf("export event states=%v outcome=%+v", states, outcome)
		}
		v33LogConsumer(t, "C3589", map[string]any{"id": id, "states": states, "rows": outcome.RowsWritten, "bytes": outcome.Bytes})
	})
	t.Run("C3590", func(t *testing.T) {
		execService := exec.NewService(core.NewDispatcher(), v33StaticResolver{secrets: secrets})
		execService.RegisterRunner(core.DriverPostgres, New())
		execService.Close()
		_, execErr := execService.Start(context.Background(), exec.Request{SessionID: "closed", Target: target, SQL: `SELECT 1`})
		exportService := export.NewService(core.NewDispatcher())
		exportService.Close()
		_, exportErr := exportService.StartSync(context.Background(), export.Request{TargetPath: t.TempDir() + "/closed.csv", Snapshot: v33ExecutionSnapshot(t, pg, `SELECT 1`)})
		browseService := browse.NewService(core.NewDispatcher(), v33StaticResolver{secrets: secrets})
		browseService.Close()
		_, browseErr := browseService.Start(context.Background(), target, "closed", 1, browse.BrowseRequest{Kind: browse.KindDatabases})
		for name, err := range map[string]error{"exec": execErr, "export": exportErr, "browse": browseErr} {
			if !core.IsKind(err, core.ErrState) {
				t.Fatalf("%s close error=%v", name, err)
			}
			var ce *core.Error
			if !errors.As(err, &ce) {
				t.Fatalf("%s close error is not classified: %v", name, err)
			}
			v33LogConsumer(t, "C3590", map[string]any{"service": name, "kind": ce.Kind, "op": ce.Op, "message": ce.Message})
		}
	})
}

func v33LogConsumer(t *testing.T, round string, observation any) {
	t.Helper()
	data, err := json.Marshal(observation)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("consumer=%s %s", round, data)
}
