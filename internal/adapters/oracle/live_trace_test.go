package oracle

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/tracer"
)

// Uses only SELECTs. Requires the same explicit opt-in as the Oracle live suite.
func TestLiveOracleTraceViews(t *testing.T) {
	target, secrets := liveOracleIdentity(t)
	a, db := liveOracleAdapter(t, target, secrets)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	e := tracer.NewOracleEngine(a, target, secrets, tracer.OracleConfig{})
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer e.Stop(ctx)
	token := fmt.Sprintf("ops_probe_%d", time.Now().UnixNano())
	var n int
	if err := db.QueryRowContext(ctx, "SELECT /* "+token+" */ :1 FROM dual", 42).Scan(&n); err != nil || n != 42 {
		t.Fatalf("probe %d: %v", n, err)
	}
	found := false
	for i := 0; i < 6 && !found; i++ {
		time.Sleep(time.Second)
		batch, err := e.Poll(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range batch {
			if strings.Contains(ev.SQL, token) && ev.SQLID != "" && ev.Executions > 0 {
				found = true
				if _, err := e.ReadBindings(ctx, ev); err != nil {
					t.Logf("optional binding view: %v", err)
				}
				break
			}
		}
	}
	if !found {
		t.Error("probe missing from V$SQL samples")
	}
	sessions := tracer.NewOracleEngine(a, target, secrets, tracer.OracleConfig{})
	sessions.SetMode(tracer.ModeSessionV)
	if err := sessions.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer sessions.Stop(ctx)
	if _, err := sessions.Poll(ctx); err != nil {
		t.Fatal(err)
	}
}
