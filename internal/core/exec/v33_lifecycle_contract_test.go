package exec

import (
	"context"
	"testing"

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
