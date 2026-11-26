package exec

import (
	"context"
	"sync"
	"testing"

	"opstool/internal/core"
)

func TestC3671SessionWithTwoAssets(t *testing.T) {
	events, service, _ := lifecycleFixture(t)
	defer service.Close()
	firstReq := request("SELECT 1")
	secondReq := request("SELECT 2")
	secondReq.SessionID = firstReq.SessionID
	secondReq.Generation = firstReq.Generation
	firstID, first := diagnosticEvents(t, service, events, firstReq)
	secondID, second := diagnosticEvents(t, service, events, secondReq)
	if firstID == secondID || first[len(first)-1].Target == nil || second[len(second)-1].Target == nil {
		t.Fatalf("missing distinct run ownership: %s %s", firstID, secondID)
	}
	if *first[len(first)-1].Target != firstReq.Target || *second[len(second)-1].Target != secondReq.Target {
		t.Fatalf("session diagnostics crossed assets: %+v %+v", first[len(first)-1].Target, second[len(second)-1].Target)
	}
}

func TestC3672TargetNameRewrite(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	started, release := make(chan struct{}), make(chan struct{})
	runner.onStart = func() { close(started); <-release }
	snapshot := trackEvents(events)
	req := request("SELECT 1")
	original := req.Target
	id, err := service.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	req.Target.AssetName = "renamed-during-run"
	req.Target.Database = "other-db"
	close(release)
	terminal := waitDiagnosticTerminal(t, snapshot, id)
	if terminal.Target == nil || *terminal.Target != original {
		t.Fatalf("target was not frozen: got=%+v want=%+v", terminal.Target, original)
	}
}

func TestC3673DatabaseSwitch(t *testing.T) {
	events, service, _ := lifecycleFixture(t)
	defer service.Close()
	firstReq := request("SELECT 1")
	firstReq.Target.Database = "db_one"
	secondReq := request("SELECT 2")
	secondReq.Target.Database = "db_two"
	_, first := diagnosticEvents(t, service, events, firstReq)
	_, second := diagnosticEvents(t, service, events, secondReq)
	if first[len(first)-1].Target == nil || second[len(second)-1].Target == nil || first[len(first)-1].Target.Database != "db_one" || second[len(second)-1].Target.Database != "db_two" {
		t.Fatalf("database binding=%+v %+v", first[len(first)-1].Target, second[len(second)-1].Target)
	}
}

func TestC3674PermissionRevoked(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	req := request("SELECT 1")
	_, first := diagnosticEvents(t, service, events, req)
	if first[len(first)-1].State != string(core.RunSucceeded) {
		t.Fatalf("first=%+v", first[len(first)-1])
	}
	runner.err = core.NewError(core.ErrPermission, "postgres.run", "permission denied", nil)
	_, second := diagnosticEvents(t, service, events, req)
	terminal := second[len(second)-1]
	if terminal.State != string(core.RunFailed) || terminal.Err == nil || terminal.Err.Kind != core.ErrPermission || terminal.Target == nil || *terminal.Target != req.Target {
		t.Fatalf("revoked terminal=%+v", terminal)
	}
	diag := terminal.Payload.(*Diagnostic)
	if diag.ErrorKind != core.ErrPermission {
		t.Fatalf("diagnostic=%+v", diag)
	}
}

func TestC3675AssetEditedDuringRun(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	runner.onStart = func() { once.Do(func() { close(started) }); <-release }
	snapshot := trackEvents(events)
	req := request("SELECT 1")
	original := req.Target
	id, err := service.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	req.Target.AssetID = core.NewAssetID()
	req.Target.Host = "192.0.2.1"
	req.Target.Database = "edited-db"
	close(release)
	terminal := waitDiagnosticTerminal(t, snapshot, id)
	result := terminal.Payload.(*Result)
	if terminal.Target == nil || *terminal.Target != original || result.Snapshot.Target != original {
		t.Fatalf("run-time edit changed frozen target: event=%+v snapshot=%+v", terminal.Target, result.Snapshot.Target)
	}
}

func TestC3675RetryRequiresCompletedPreviousRun(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	started, release := make(chan struct{}), make(chan struct{})
	runner.onStart = func() { close(started); <-release }
	req := request("SELECT 1")
	snapshot := trackEvents(events)
	id, err := service.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if _, err := service.Retry(context.Background(), id, req); !core.IsKind(err, core.ErrState) {
		t.Fatalf("active retry error=%v", err)
	}
	close(release)
	terminal := waitDiagnosticTerminal(t, snapshot, id)
	if terminal.State != string(core.RunSucceeded) {
		t.Fatalf("terminal=%+v", terminal)
	}
	if _, err := service.Retry(context.Background(), core.RunID("run-missing"), req); !core.IsKind(err, core.ErrNotFound) {
		t.Fatalf("missing retry error=%v", err)
	}
}
