package exec_test

import (
	"context"
	"fmt"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/exec"
)

type exampleResolver struct{}

func (exampleResolver) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return core.Secrets{"username": "reader", "password": "secret"}, nil
}

type examplePreviewRunner struct{}

func (examplePreviewRunner) RunQuery(context.Context, core.Target, core.Secrets, string, int) (*core.ResultSnapshot, error) {
	return nil, core.NewError(core.ErrInvalid, "example", "text execution disabled", nil)
}

func (examplePreviewRunner) RunObjectPreview(context.Context, core.Target, core.Secrets, browse.ObjectPreviewRequest) (*core.ResultSnapshot, error) {
	return &core.ResultSnapshot{Permission: core.PermissionReadOnly, SQL: "SELECT TOP (2) * FROM [demo].[dbo].[orders]",
		Columns: []core.Column{{Name: "id", TypeName: "bigint"}}, Rows: []core.Row{{{Value: int64(1), Text: "1"}}}, ReadRows: 1}, nil
}

func ExampleService_Start_objectPreview() {
	target := core.Target{AssetID: "asset-1", Driver: core.DriverMSSQL, Host: "127.0.0.1", Port: 1433,
		Database: "demo", CredentialRef: "reader"}
	ref := browse.ObjectRef{AssetID: target.AssetID, Driver: target.Driver, Database: target.Database,
		Schema: "dbo", Relation: "orders", Kind: browse.ObjectTable, OID: 42}
	events := core.NewDispatcher()
	service := exec.NewService(events, exampleResolver{})
	defer service.Close()
	service.RegisterRunner(core.DriverMSSQL, examplePreviewRunner{})
	done := make(chan core.Event, 1)
	events.Subscribe(func(event core.Event) {
		if core.RunState(event.State).Terminal() {
			done <- event
		}
	})
	runID, err := service.Start(context.Background(), exec.Request{SessionID: "session-1", Generation: 1,
		Target: target, Object: &browse.ObjectPreviewRequest{Object: ref, Limit: 1}, Timeout: 5 * time.Second})
	if err != nil {
		fmt.Println(err)
		return
	}
	terminal := <-done
	result := terminal.Payload.(*exec.Result)
	fmt.Printf("run=%t rows=%d truncated=%v\n", result.RunID == runID, len(result.Snapshot.Rows), result.Snapshot.Truncated)
	// Output: run=true rows=1 truncated=false
}
