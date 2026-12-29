package widget

import (
	"context"
	"testing"
	"time"

	"github.com/soldors/winui/host"
)

func TestPageLoader(t *testing.T) {
	var loader PageLoader
	started := make(chan struct{})
	canceled := make(chan struct{})
	shut := make(chan struct{})
	var owner *host.Window
	applied := 0
	err := host.Run(func(a *host.App) error {
		var err error
		owner, err = a.Open(host.Options{Width: 370, Height: 260}, &page{})
		if err != nil {
			return err
		}
		stale := func(TableRows, int, error) { t.Error("stale page applied") }
		first := func(ctx context.Context, _, _ int) (TableRows, int, error) {
			close(started)
			<-ctx.Done()
			close(canceled)
			return gridRows{1}, 1, nil
		}
		if loader.Load(owner, -1, 1, first, stale) || !loader.Load(owner, 0, 1, first, stale) {
			t.Fatal("invalid request contract")
		}
		<-started
		loader.Load(owner, 16, 4, func(ctx context.Context, offset, limit int) (TableRows, int, error) {
			<-canceled
			return gridRows{uint64(offset), uint64(limit)}, 2, nil
		}, func(rows TableRows, n int, err error) {
			applied++
			if err != nil || n != 2 || rows.RowKey(0) != 16 || rows.RowKey(1) != 4 {
				t.Error("wrong page")
			}
			running := make(chan struct{})
			loader.Load(owner, 20, 4, func(ctx context.Context, _, _ int) (TableRows, int, error) {
				close(running)
				<-ctx.Done()
				close(shut)
				return nil, 0, ctx.Err()
			}, stale)
			<-running
			owner.Close()
		})
		return nil
	})
	if err != nil || applied != 1 {
		t.Fatal(err, applied)
	}
	select {
	case <-shut:
	case <-time.After(time.Second):
		t.Fatal("window closure did not cancel fetch")
	}
}
