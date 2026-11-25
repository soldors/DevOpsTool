package exec

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"opstool/internal/core"
)

func TestV33C3577LifecyclePressure(t *testing.T) {
	for i := 0; i < 100; i++ {
		events, service, runner := lifecycleFixture(t)
		snapshot := trackEvents(events)
		id, err := service.Start(context.Background(), request("SELECT 1"))
		if err != nil {
			t.Fatal(err)
		}
		service.Close()
		got := snapshot()
		if len(got) < 2 || got[0].ID != string(id) || got[0].State != string(core.RunConnecting) {
			t.Fatalf("iteration %d lost initial event: %+v", i, got)
		}
		last := got[len(got)-1]
		if !core.RunState(last.State).Terminal() || last.Seq != uint64(len(got)) || atomic.LoadInt32(&runner.active) != 0 {
			t.Fatalf("iteration %d leaked lifecycle state: %+v active=%d", i, got, atomic.LoadInt32(&runner.active))
		}
	}
}

func TestV33C3578LifecyclePressure(t *testing.T) {
	const workers = 8
	const iterations = 40
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				events := core.NewDispatcher()
				service := NewService(events, okResolver{})
				runner := &lifecycleRunner{}
				service.RegisterRunner(core.DriverPostgres, runner)
				var mu sync.Mutex
				var got []core.Event
				events.Subscribe(func(ev core.Event) {
					mu.Lock()
					got = append(got, ev)
					mu.Unlock()
				})
				id, err := service.Start(context.Background(), request("SELECT 1"))
				if err != nil {
					errs <- fmt.Errorf("worker %d iteration %d start: %w", worker, i, err)
					return
				}
				service.Close()
				mu.Lock()
				eventsSnapshot := append([]core.Event(nil), got...)
				mu.Unlock()
				if len(eventsSnapshot) < 2 || eventsSnapshot[0].State != string(core.RunConnecting) || eventsSnapshot[0].ID != string(id) {
					errs <- fmt.Errorf("worker %d iteration %d invalid initial events: %+v", worker, i, eventsSnapshot)
					return
				}
				last := eventsSnapshot[len(eventsSnapshot)-1]
				if !core.RunState(last.State).Terminal() || last.Seq != uint64(len(eventsSnapshot)) || atomic.LoadInt32(&runner.active) != 0 {
					errs <- fmt.Errorf("worker %d iteration %d invalid terminal: %+v", worker, i, eventsSnapshot)
					return
				}
			}
		}(worker)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
