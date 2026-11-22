package core_test

import (
	"context"
	"errors"
	"fmt"
	"time"

	"opstool/internal/core"
)

// ExampleDispatcher 演示 UI 接线的最小调用方式：
// 服务后台 goroutine 发布事件，UI 在收到后自行投递到界面线程，
// 并按 Generation 丢弃换代事件。
func ExampleDispatcher() {
	events := core.NewDispatcher()
	stop := events.Subscribe(func(ev core.Event) {
		// UI 线程回调（此处仅演示）。真实接线中通过 XC_CallUT / PostMessage 投递。
		switch core.RunState(ev.State) {
		case core.RunSucceeded:
			fmt.Printf("run %s 成功 seq=%d\n", ev.ID, ev.Seq)
		default:
			if ev.Generation != currentGeneration {
				return // 换代后丢弃
			}
			fmt.Printf("run %s %s\n", ev.ID, ev.State)
		}
	})
	defer stop()

	currentGeneration = 1
	go func() {
		events.Publish(core.Event{Kind: core.EventRun, ID: "run-1", Generation: 1, State: string(core.RunConnecting)})
		events.Publish(core.Event{Kind: core.EventRun, ID: "run-2", Generation: 2, State: string(core.RunRunning)}) // 过期
		events.Publish(core.Event{Kind: core.EventRun, ID: "run-1", Generation: 1, State: string(core.RunSucceeded)})
	}()
	time.Sleep(50 * time.Millisecond)

	// Output:
	// run run-1 connecting
	// run run-1 成功 seq=2
}

var currentGeneration uint64

// ExampleQueryRunner 演示执行服务如何组合凭据解析与驱动适配器。
func ExampleQueryRunner() {
	ctx, cancel := context.WithTimeout(context.Background(), core.DefaultQueryTimeout)
	defer cancel()

	// fakeResolver 实现 CredentialResolver（G03 提供真实实现）。
	var fakeResolver core.CredentialResolver = fakeResolver{}
	// fakeRunner 实现 QueryRunner（G05 提供真实 PostgreSQL 实现）。
	var runner core.QueryRunner = fakeRunner{}

	secrets, err := fakeResolver.Resolve(ctx, "cred-ref-1")
	if err != nil {
		var ce *core.Error
		if errors.As(err, &ce) && ce.Kind == core.ErrNotFound {
			fmt.Println("凭据缺失:", ce.Message)
			return
		}
		return
	}
	target := core.Target{
		AssetID:     core.NewAssetID(),
		AssetName:   "本地测试库",
		Environment: core.EnvTesting,
		Driver:      core.DriverPostgres,
		Host:        "127.0.0.1",
		Port:        5432,
		Database:    "demo",
		ReadOnly:    true,
	}
	snap, err := runner.RunQuery(ctx, target, secrets, "SELECT 1", core.PreviewRowLimit)
	if err != nil {
		if core.IsKind(err, core.ErrPermission) {
			fmt.Println("权限拒绝:", core.KindOf(err))
		}
		return
	}
	fmt.Printf("%d 列 %d 行, 截断=%v\n", len(snap.Columns), len(snap.Rows), snap.Truncated)

	// Output:
	// 1 列 1 行, 截断=false
}

type fakeResolver struct{}

func (fakeResolver) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return core.Secrets{"password": "***"}, nil
}

type fakeRunner struct{}

func (fakeRunner) RunQuery(context.Context, core.Target, core.Secrets, string, int) (*core.ResultSnapshot, error) {
	return &core.ResultSnapshot{
		RunID:    core.NewRunID(),
		Columns:  []core.Column{{Name: "?column?", TypeName: "int4"}},
		Rows:     []core.Row{{{Value: int64(1), Text: "1"}}},
		ReadRows: 1,
	}, nil
}
