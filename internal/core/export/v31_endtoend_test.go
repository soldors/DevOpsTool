package export

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/exec"
)

func TestV31C31EndToEnd(t *testing.T) {
	t.Run("C3326", func(t *testing.T) { testV31C3326(t) })
	t.Run("C3329", func(t *testing.T) { testV31C3329(t) })
	t.Run("C3330", func(t *testing.T) { testV31C3330(t) })
}

func testV31C3326(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session-exit.csv")
	before := c5WriteOldTarget(t, path)
	service, events := c9NewService()
	service.progressEvery = 1
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	events.dispatcher.Subscribe(func(event core.Event) {
		if event.Kind == core.EventExport && event.State == "running" {
			if progress, ok := event.Payload.(*Progress); ok && progress.RowsWritten == 1 {
				once.Do(func() {
					close(started)
					<-release
				})
			}
		}
	})
	id, err := service.Start(ctx, Request{TargetPath: path, Snapshot: c9LargeSnapshot(1000), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, started, "session export progress")
	cancel()
	close(release)
	event := c9WaitTerminal(t, events, id)
	service.Close()
	if event.State != "canceled" || !core.IsKind(event.Err, core.ErrCanceled) {
		t.Fatalf("session exit terminal=%+v", event)
	}
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, events)
	t.Logf("session_context=canceled transfer=%s terminal=canceled old_target=unchanged temp_residue=0", id)
}

type v31BlockingQueryRunner struct {
	started chan struct{}
	once    sync.Once
}

func (r *v31BlockingQueryRunner) RunQuery(ctx context.Context, _ core.Target, _ core.Secrets, _ string, _ int) (*core.ResultSnapshot, error) {
	r.once.Do(func() { close(r.started) })
	<-ctx.Done()
	return nil, ctx.Err()
}

type v31EndToEndResolver struct{}

func (v31EndToEndResolver) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return core.Secrets{"username": "synthetic", "password": "synthetic"}, nil
}

func testV31C3329(t *testing.T) {
	runEvents := core.NewDispatcher()
	runService := exec.NewService(runEvents, v31EndToEndResolver{})
	runner := &v31BlockingQueryRunner{started: make(chan struct{})}
	runService.RegisterRunner(core.DriverPostgres, runner)
	runTerminal := make(chan core.Event, 1)
	runEvents.Subscribe(func(event core.Event) {
		if event.Kind == core.EventRun && core.RunState(event.State).Terminal() {
			runTerminal <- event
		}
	})
	target := core.Target{
		AssetID: core.NewAssetID(), Driver: core.DriverPostgres, Host: "127.0.0.1", Port: 5432,
		Database: "synthetic", CredentialRef: "synthetic", ReadOnly: true,
	}
	runID, err := runService.Start(context.Background(), exec.Request{
		SessionID: core.NewSessionID(), Generation: 1, Target: target, SQL: "SELECT pg_sleep(10)", Timeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, runner.started, "blocking query")

	dir := t.TempDir()
	path := filepath.Join(dir, "query-export-cancel.csv")
	before := c5WriteOldTarget(t, path)
	exportService, exportEvents := c9NewService()
	exportService.progressEvery = 1
	exportStarted := make(chan struct{})
	releaseExport := make(chan struct{})
	var exportOnce sync.Once
	exportEvents.dispatcher.Subscribe(func(event core.Event) {
		if event.Kind == core.EventExport && event.State == "running" {
			if progress, ok := event.Payload.(*Progress); ok && progress.RowsWritten == 1 {
				exportOnce.Do(func() {
					close(exportStarted)
					<-releaseExport
				})
			}
		}
	})
	transferID, err := exportService.Start(context.Background(), Request{TargetPath: path, Snapshot: c9LargeSnapshot(1000), IncludeHeader: true})
	if err != nil {
		t.Fatal(err)
	}
	c9WaitSignal(t, exportStarted, "blocking export")
	runService.Cancel(runID)
	exportService.Cancel(transferID)
	close(releaseExport)
	runEvent := <-runTerminal
	exportEvent := c9WaitTerminal(t, exportEvents, transferID)
	runService.Close()
	exportService.Close()
	if runEvent.ID != string(runID) || exportEvent.ID != string(transferID) || runID == "" || transferID == "" || string(runID) == string(transferID) {
		t.Fatalf("mixed cancellation owners run=%+v export=%+v", runEvent, exportEvent)
	}
	if runEvent.State != string(core.RunCanceled) || exportEvent.State != "canceled" || !core.IsKind(runEvent.Err, core.ErrCanceled) || !core.IsKind(exportEvent.Err, core.ErrCanceled) {
		t.Fatalf("mixed cancellation states run=%+v export=%+v", runEvent, exportEvent)
	}
	if !strings.HasPrefix(string(runID), "run-") || !strings.HasPrefix(string(transferID), "xfers-") {
		t.Fatalf("mixed ID types run=%q transfer=%q", runID, transferID)
	}
	c5AssertOldTarget(t, path, before)
	c5AssertNoPart(t, dir)
	c9AssertSingleTerminals(t, exportEvents)
	t.Logf("run_id=%s transfer_id=%s types_distinct=true both_canceled=true export_old_target=unchanged", runID, transferID)
}

func testV31C3330(t *testing.T) {
	for _, stage := range []string{"flush", "sync", "close", "replace"} {
		dir := t.TempDir()
		path := filepath.Join(dir, "recovery.csv")
		before := c5WriteOldTarget(t, path)
		service, events := c9NewService()
		var trace []string
		if stage == "replace" {
			c2InstallHooks(service, &trace, "", nil, "")
			service.replaceFile = func(from, to string) error {
				trace = append(trace, "rename")
				return errors.New("inject: replace failed")
			}
		} else {
			c2InstallHooks(service, &trace, stage, nil, "")
		}
		request := Request{TargetPath: path, Snapshot: snap([][]string{{stage}}, core.Column{Name: "value"}), IncludeHeader: true}
		began := time.Now()
		_, err := service.StartSync(context.Background(), request)
		failedElapsed := time.Since(began)
		if !core.IsKind(err, core.ErrStorage) {
			t.Fatalf("%s failure=%v", stage, err)
		}
		c5AssertOldTarget(t, path, before)
		c5AssertNoPart(t, dir)
		c2ResetHooks(service)
		began = time.Now()
		retryID, retryErr := service.StartSync(context.Background(), request)
		retryElapsed := time.Since(began)
		service.Close()
		if retryErr != nil {
			t.Fatalf("%s retry: %v", stage, retryErr)
		}
		retry := c9Terminal(t, events, retryID)
		if retry.State != "succeeded" {
			t.Fatalf("%s retry terminal=%+v", stage, retry)
		}
		data := c9ReadFile(t, path)
		if bytes.Equal(data, before) || !bytes.Contains(data, []byte(stage)) {
			t.Fatalf("%s retry data=%q", stage, data)
		}
		c9AssertNoPart(t, dir)
		c9AssertSingleTerminals(t, events)
		t.Logf("stage=%s fail_ms=%d retry_ms=%d stages=%s retry_sha256=%x old_preserved=true", stage,
			failedElapsed.Milliseconds(), retryElapsed.Milliseconds(), fmt.Sprint(trace), sha256.Sum256(data))
	}
}
