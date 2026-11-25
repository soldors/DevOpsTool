package browse

import (
	"context"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestV33C3377HealthRecovery(t *testing.T) {
	t.Run("C3377", func(t *testing.T) {
		events, s, reader := fixture(t)
		snapshot := trackEvents(events)
		reader.delay = 200 * time.Millisecond
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
		defer cancel()
		id, err := s.Start(ctx, testTarget, "session-a", 1, v33GenerationRequest(0))
		if err != nil {
			t.Fatal(err)
		}
		terminal := waitForTerminal(t, snapshot, string(id), 2*time.Second)
		if terminal.State != string(core.BrowseCanceled) || terminal.Payload != nil || terminal.Err == nil || terminal.Err.Kind != core.ErrTimeout {
			t.Fatalf("post-connect timeout was not classified: %+v", terminal)
		}
		reader.delay = 0
		retry := v33IdentityResult(t, s, events, testTarget, 2, v33GenerationRequest(0))
		if retry.Page.Total != 7 || len(retry.Relations) != 1 {
			t.Fatalf("same-layer retry did not recover: %+v", retry)
		}
		s.Close()
	})
	t.Run("C3380", func(t *testing.T) {
		events, s, reader := v33GenerationFixture(t)
		snapshot := trackEvents(events)
		firstID, err := s.Start(context.Background(), testTarget, "session-a", 1, v33GenerationRequest(0))
		if err != nil {
			t.Fatal(err)
		}
		v33WaitStarted(t, reader, "relations:public:0")
		reader.mu.Lock()
		firstGate := reader.gate
		reader.mu.Unlock()
		reader.setGate()
		columnID, err := s.Start(context.Background(), testTarget, "session-a", 1, BrowseRequest{Kind: KindColumns, Database: "demo", Schema: "public", Relation: "row-0"})
		if err != nil {
			t.Fatal(err)
		}
		v33WaitStarted(t, reader, "columns:public:row-0")
		reader.mu.Lock()
		columnGate := reader.gate
		reader.mu.Unlock()
		reader.setGate()
		otherID, err := s.Start(context.Background(), testTarget, "session-b", 1, v33GenerationRequest(20))
		if err != nil {
			t.Fatal(err)
		}
		v33WaitStarted(t, reader, "relations:public:20")
		reader.mu.Lock()
		otherGate := reader.gate
		reader.mu.Unlock()
		otherGate.close()
		other := waitForTerminal(t, snapshot, string(otherID), 2*time.Second)
		columnGate.close()
		columns := waitForTerminal(t, snapshot, string(columnID), 2*time.Second)
		firstGate.close()
		first := waitForTerminal(t, snapshot, string(firstID), 2*time.Second)
		for name, terminal := range map[string]core.Event{"other": other, "columns": columns, "first": first} {
			if terminal.State != string(core.BrowseReady) || terminal.Payload == nil {
				t.Fatalf("interleaved %s request lost ownership: %+v", name, terminal)
			}
		}
		if other.SessionID != "session-b" || columns.SessionID != "session-a" || first.SessionID != "session-a" {
			t.Fatalf("interleaved session metadata mismatch: %+v / %+v / %+v", other, columns, first)
		}
	})
}
