package tracer

import (
	"context"
	"errors"
	"opstool/internal/core"
	"strings"
	"testing"
)

func TestXEventCleanupOwnership(t *testing.T) {
	r := &fakeRunner{rows: map[string][][]string{"HAS_PERMS_BY_NAME": {{"1", "1", "0", "2"}}}}
	makeEngine := func() *MSSQLEngine { return NewMSSQLEngine(r, core.Target{}, nil, MSSQLConfig{}) }
	e := makeEngine()
	if e.SessionName() == makeEngine().SessionName() {
		t.Fatal("reused name")
	}
	ctx := context.Background()
	if err := e.Start(ctx); err != nil || !strings.Contains(e.Notice(), "已有") {
		t.Fatal(err, e.Notice())
	}
	ddl := r.lastExec()
	if strings.Index(ddl, "DROP EVENT") < strings.Index(ddl, "CREATE EVENT") {
		t.Fatal("preempted another owner")
	}
	r.execErr = errors.New("offline")
	if err := e.Stop(ctx); err == nil || !strings.Contains(err.Error(), e.SessionName()) {
		t.Fatal(err)
	}
	r.execErr = nil
	if err := e.Stop(ctx); err != nil || len(r.execs) != 3 {
		t.Fatal(err, r.execs)
	}
	e.Stop(ctx)
	if len(r.execs) != 3 {
		t.Fatal("duplicate cleanup")
	}
	r.execErr = errors.New("already exists")
	other := makeEngine()
	if other.Start(ctx) == nil {
		t.Fatal("collision accepted")
	}
	other.Stop(ctx)
	if len(r.execs) != 4 {
		t.Fatal("dropped unowned session")
	}
}
func TestXEventLateStartCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &fakeRunner{onExec: func(string) { cancel() }}
	e := NewMSSQLEngine(r, core.Target{}, nil, MSSQLConfig{})
	if !errors.Is(e.Start(ctx), context.Canceled) || len(r.execs) != 2 || !strings.Contains(r.lastExec(), "DROP EVENT") {
		t.Fatal(r.execs)
	}
}
