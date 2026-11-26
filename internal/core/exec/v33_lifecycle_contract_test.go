package exec

import (
	"context"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestV33InitialConnectingEvent(t *testing.T) {
	events, service, _ := lifecycleFixture(t)
	snapshot := trackEvents(events)
	id, err := service.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	service.Close()
	got := snapshot()
	if len(got) == 0 || got[0].ID != string(id) || got[0].State != string(core.RunConnecting) || got[0].Seq != 1 {
		t.Fatalf("Start must publish connecting before the worker can finish: %+v", got)
	}
	last := got[len(got)-1]
	if !core.RunState(last.State).Terminal() || last.Seq != uint64(len(got)) {
		t.Fatalf("terminal event must retain contiguous sequence: %+v", got)
	}
}

func TestStartDoesNotWaitForConnectingSubscriber(t *testing.T) {
	events, service, _ := lifecycleFixture(t)
	defer service.Close()
	release := make(chan struct{})
	defer close(release)
	started := make(chan struct{})
	var once sync.Once
	events.Subscribe(func(event core.Event) {
		if event.State == string(core.RunConnecting) {
			once.Do(func() { close(started) })
			<-release
		}
	})

	result := make(chan error, 1)
	go func() {
		_, err := service.Start(context.Background(), request("SELECT 1"))
		result <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("no connecting event")
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Start waited for its connecting subscriber")
	}
}
