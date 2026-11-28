package exec

import (
	"context"
	"testing"
	"time"

	"opstool/internal/core"
)

type closeTrackingRunner struct {
	fakeRunner
	closed int
}

func (r *closeTrackingRunner) Close() { r.closed++ }

func TestServiceCloseCancelsThenClosesRunnerResources(t *testing.T) {
	events := core.NewDispatcher()
	service := NewService(events, okResolver{})
	runner := &closeTrackingRunner{fakeRunner: fakeRunner{delay: time.Hour}}
	service.RegisterRunner(core.DriverPostgres, runner)
	if _, err := service.Start(context.Background(), request("SELECT 1")); err != nil {
		t.Fatal(err)
	}
	service.Close()
	service.Close()
	if !runner.lastCancelled || runner.closed != 1 {
		t.Fatalf("close order changed: cancelled=%v closed=%d", runner.lastCancelled, runner.closed)
	}
	if _, err := service.Start(context.Background(), request("SELECT 1")); !core.IsKind(err, core.ErrState) {
		t.Fatalf("closed service accepted work: %v", err)
	}
}
