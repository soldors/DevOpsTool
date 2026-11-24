package export

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

type night30ManualDeadline struct {
	done chan struct{}
	once sync.Once
}

func (d *night30ManualDeadline) Deadline() (time.Time, bool) { return time.Now().Add(time.Hour), true }
func (d *night30ManualDeadline) Done() <-chan struct{}       { return d.done }
func (d *night30ManualDeadline) Value(any) any               { return nil }
func (d *night30ManualDeadline) Err() error {
	select {
	case <-d.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}
func (d *night30ManualDeadline) expire() { d.once.Do(func() { close(d.done) }) }

func TestNight30C6DeadlineStageBoundaries(t *testing.T) {
	for _, stage := range []string{"write", "after_flush", "after_sync", "entered_commit"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "deadline.csv")
			before := c5WriteOldTarget(t, path)
			var ctx context.Context
			var cancel context.CancelFunc
			if stage == "entered_commit" {
				manual := &night30ManualDeadline{done: make(chan struct{})}
				ctx, cancel = manual, manual.expire
			} else {
				ctx, cancel = context.WithTimeout(context.Background(), 40*time.Millisecond)
			}
			defer cancel()
			svc, events := c9NewService()
			svc.progressEvery = 1
			waitDeadline := func() {
				if manual, ok := ctx.(*night30ManualDeadline); ok {
					manual.expire()
				}
				<-ctx.Done()
			}
			if stage == "write" {
				events.dispatcher.Subscribe(func(ev core.Event) {
					if ev.Kind == core.EventExport && ev.State == "running" {
						if progress, ok := ev.Payload.(*Progress); ok && progress.RowsWritten == 1 {
							waitDeadline()
						}
					}
				})
			}
			if stage == "after_flush" || stage == "after_sync" {
				svc.flushWriter = func(w *bufio.Writer) error {
					if err := w.Flush(); err != nil {
						return err
					}
					if stage == "after_flush" {
						waitDeadline()
					}
					return nil
				}
				svc.syncFile = func(f *os.File) error {
					if err := f.Sync(); err != nil {
						return err
					}
					if stage == "after_sync" {
						waitDeadline()
					}
					return nil
				}
			}
			if stage == "entered_commit" {
				svc.replaceFile = func(from, to string) error {
					waitDeadline()
					return os.Rename(from, to)
				}
			}
			rows := c9LargeSnapshot(10)
			if stage == "write" {
				rows = c9LargeSnapshot(1000)
			}
			_, err := svc.StartSync(ctx, Request{TargetPath: path, Snapshot: rows, IncludeHeader: true})
			svc.Close()
			ev := c9Terminal(t, events, c2OnlyTerminalID(t, events))
			if stage == "entered_commit" {
				if err != nil || ev.State != "succeeded" || bytes.Equal(c9ReadFile(t, path), before) {
					t.Fatalf("commit deadline ownership = err %v, event %+v", err, ev)
				}
			} else {
				if err == nil || !core.IsKind(err, core.ErrTimeout) || ev.State != "failed" || !core.IsKind(ev.Err, core.ErrTimeout) {
					t.Fatalf("deadline boundary = err %v, event %+v", err, ev)
				}
				c5AssertOldTarget(t, path, before)
			}
			c5AssertNoPart(t, dir)
			c9AssertSingleTerminals(t, events)
		})
	}
}
