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
		if loader.Loading() || loader.Load(owner, -1, 1, first, stale) || loader.Loading() {
			t.Fatal("unexpected loading state")
		}
		if !loader.Load(owner, 0, 1, func(ctx context.Context, _, _ int) (TableRows, int, error) {
			<-ctx.Done()
			return nil, 0, ctx.Err()
		}, stale) || !loader.Loading() {
			t.Fatal("did not enter loading state")
		}
		loader.Cancel()
		if loader.Loading() {
			t.Fatal("Cancel did not end loading")
		}
		if !loader.Load(owner, 0, 1, first, stale) || !loader.Loading() {
			t.Fatal("invalid request contract")
		}
		<-started
		loader.Load(owner, 16, 4, func(ctx context.Context, offset, limit int) (TableRows, int, error) {
			<-canceled
			return gridRows{uint64(offset), uint64(limit)}, 2, nil
		}, func(rows TableRows, n int, err error) {
			applied++
			if loader.Loading() {
				t.Error("still loading inside apply")
			}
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
			if !loader.Loading() {
				t.Error("missing loading state on replacement")
			}
			owner.Close()
		})
		return nil
	})
	if loader.Loading() {
		t.Fatal("still loading after window close")
	}
	if err != nil || applied != 1 {
		t.Fatal(err, applied)
	}
	select {
	case <-shut:
	case <-time.After(time.Second):
		t.Fatal("window closure did not cancel fetch")
	}
}
