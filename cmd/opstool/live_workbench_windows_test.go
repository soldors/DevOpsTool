//go:build live

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	coreexec "opstool/internal/core/exec"
	"opstool/internal/core/export"
)

func TestLiveWorkbenchPostgreSQL(t *testing.T) {
	if os.Getenv("OPSTOOL_PG_LIVE") != "1" {
		t.Skip("requires the authorized PostgreSQL fixture")
	}
	dir := t.TempDir()
	events := make(chan core.Event, 64)
	open := func() *liveWorkbench {
		b, err := openLiveWorkbench(dir, func(ev core.Event) { events <- ev })
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := open()
	input := connDialogState{
		live: true, name: "本地只读测试", host: os.Getenv("OPSTOOL_PG_HOST"),
		port: os.Getenv("OPSTOOL_PG_PORT"), db: os.Getenv("OPSTOOL_PG_DB"),
		username: os.Getenv("OPSTOOL_PG_USER"), password: os.Getenv("OPSTOOL_PG_PASS"),
		tlsMode: core.TLSPrefer,
	}
	asset, fields, err := input.connectionInput()
	if err != nil {
		b.close()
		t.Fatal(err)
	}
	err = b.persistConnection(asset, fields)
	b.close()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"assets.json", "credentials.json"} {
		content, readErr := os.ReadFile(filepath.Join(dir, name))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if strings.Contains(string(content), input.password) {
			t.Fatalf("%s contains a plaintext password", name)
		}
	}

	b = open()
	defer func() {
		if b != nil {
			b.close()
		}
	}()
	records := b.assets.List()
	if len(records) != 1 {
		t.Fatalf("saved asset count %d", len(records))
	}
	target := records[0].Target()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	wait := func(kind core.EventKind, id, state string) core.Event {
		t.Helper()
		for {
			select {
			case ev := <-events:
				if ev.Kind == kind && ev.ID == id {
					if ev.State == state {
						return ev
					}
					if ev.Err != nil {
						t.Fatalf("%s %s: %s", kind, ev.State, ev.Err.Kind)
					}
				}
			case <-ctx.Done():
				t.Fatalf("timeout waiting for %s %s", kind, state)
			}
		}
	}
	connID, err := b.connections.Start(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	ready := wait(core.EventConnectTest, string(connID), string(core.TestSucceeded)).Payload.(*core.TestOutcome)
	if ready.Info.Permission != core.PermissionReadOnly {
		t.Fatalf("connection permission %v", ready.Info.Permission)
	}
	metaID, err := b.catalog.Start(ctx, target, "1", 0, browse.BrowseRequest{
		Kind: browse.KindColumns, Database: target.Database, Schema: "public", Relation: "带点.名称",
	})
	if err != nil {
		t.Fatal(err)
	}
	meta := wait(core.EventBrowse, string(metaID), string(core.BrowseReady)).Payload.(*browse.BrowseResult)
	if len(meta.Columns) != 1 || meta.Columns[0].Name != "x" {
		t.Fatalf("catalog columns: %+v", meta.Columns)
	}
	runID, err := b.queries.Start(ctx, coreexec.Request{SessionID: "1", Target: target,
		SQL: "SELECT v AS duplicate, NULL::text AS duplicate FROM generate_series(1,3) AS v"})
	if err != nil {
		t.Fatal(err)
	}
	query := wait(core.EventRun, string(runID), string(core.RunSucceeded)).Payload.(*coreexec.Result)
	display := liveSnapshot(query.Snapshot)
	if display.rowCount() != 3 || display.displayText(0, "0") != "1" || display.displayText(0, "1") != "NULL" || display.rows != nil {
		t.Fatalf("unexpected displayed values: %+v", display.raw)
	}
	order := visibleRowOrder(display, viewState{sortKey: "0", sortAsc: false})
	path := filepath.Join(dir, "结果.csv")
	transferID, err := b.exports.Start(ctx, export.Request{
		TargetPath: path, Snapshot: display.raw, Order: order, IncludeHeader: true, Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	wait(core.EventExport, string(transferID), "succeeded")
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "\ufeffduplicate,duplicate\r\n3,\r\n2,\r\n1,\r\n" {
		t.Fatalf("CSV output %q, error %v", raw, err)
	}
	slowID, err := b.queries.Start(ctx, coreexec.Request{
		SessionID: "1", Target: target, SQL: "SELECT pg_sleep(10)",
	})
	if err != nil {
		t.Fatal(err)
	}
	wait(core.EventRun, string(slowID), string(core.RunRunning))
	b.queries.Cancel(slowID)
	wait(core.EventRun, string(slowID), string(core.RunCanceled))
	again, err := b.queries.Start(ctx, coreexec.Request{SessionID: "2", Target: target, SQL: "SELECT 1"})
	if err != nil {
		t.Fatalf("execution slot was not released: %v", err)
	}
	wait(core.EventRun, string(again), string(core.RunSucceeded))
	history := b.history
	b.close()
	b = nil
	logged, _, err := history.ReadAll()
	if err != nil || len(logged) != 3 {
		t.Fatalf("persisted query audit count %d, error %v", len(logged), err)
	}
}
