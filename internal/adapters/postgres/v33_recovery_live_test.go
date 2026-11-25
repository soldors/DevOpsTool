//go:build live && windows

package postgres

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"opstool/internal/core"
	"opstool/internal/core/exec"
)

func TestV33C3566RecoveryAndOwnership(t *testing.T) {
	pg := newV33PG(t, 16)
	t.Run("C3566", func(t *testing.T) {
		target, secrets := pg.target()
		pool, err := New().OpenPool(context.Background(), target, secrets)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		first, err := pool.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		pid, readOnly, user, sessionErr := v33PoolSession(first)
		if sessionErr != nil {
			first.Release()
			t.Fatal(sessionErr)
		}
		if readOnly != "on" || user != v33ROUser {
			first.Release()
			t.Fatalf("initial pool session readOnly=%q user=%q", readOnly, user)
		}
		first.Release()
		for i := 0; i < 4; i++ {
			conn, err := pool.Conn(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			gotPID, gotReadOnly, gotUser, sessionErr := v33PoolSession(conn)
			conn.Release()
			if sessionErr != nil {
				t.Fatal(sessionErr)
			}
			if gotPID != pid || gotReadOnly != "on" || gotUser != v33ROUser {
				t.Fatalf("pool session changed: pid=%d readOnly=%q user=%q", gotPID, gotReadOnly, gotUser)
			}
		}
		if pool.Target() != target || pool.TLSUsed() {
			t.Fatalf("pool ownership target=%+v tls=%v", pool.Target(), pool.TLSUsed())
		}
	})
	t.Run("C3567", func(t *testing.T) {
		target, secrets := pg.target()
		pool, err := New().OpenPool(context.Background(), target, secrets)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		conn, err := pool.Conn(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var pid int
		if err := conn.QueryRow(context.Background(), `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			conn.Release()
			t.Fatal(err)
		}
		conn.Release()
		if _, err := pg.conn.Exec(context.Background(), `SELECT pg_catalog.pg_terminate_backend($1)`, pid); err != nil {
			t.Fatal(err)
		}
		recovered := false
		for attempt := 0; attempt < 3; attempt++ {
			conn, err := pool.Conn(context.Background())
			if err != nil {
				continue
			}
			_, readOnly, user, sessionErr := v33PoolSession(conn)
			conn.Release()
			if sessionErr == nil && readOnly == "on" && user == v33ROUser {
				recovered = true
				break
			}
		}
		if !recovered {
			t.Fatal("pool did not recover a fresh read-only session after backend termination")
		}
	})
	t.Run("C3568", func(t *testing.T) {
		firstTarget, secrets := pg.target()
		first, err := New().OpenPool(context.Background(), firstTarget, secrets)
		if err != nil {
			t.Fatal(err)
		}
		secondTarget := firstTarget
		secondTarget.AssetID = core.AssetID("asset-v33-switched")
		second, err := New().OpenPool(context.Background(), secondTarget, secrets)
		if err != nil {
			first.Close()
			t.Fatal(err)
		}
		t.Cleanup(second.Close)
		if second.Target() != secondTarget || second.Target().AssetID == first.Target().AssetID {
			t.Fatalf("target switch ownership first=%+v second=%+v", first.Target(), second.Target())
		}
		conn, err := second.Conn(context.Background())
		if err != nil {
			first.Close()
			t.Fatal(err)
		}
		_, readOnly, _, sessionErr := v33PoolSession(conn)
		conn.Release()
		first.Close()
		if sessionErr != nil {
			t.Fatal(sessionErr)
		}
		if _, err := first.Conn(context.Background()); err == nil {
			t.Fatal("closed source pool still returned a connection")
		}
		if readOnly != "on" {
			t.Fatalf("switched target session readOnly=%q", readOnly)
		}
	})
	t.Run("C3569", func(t *testing.T) {
		v33AssertStaleGenerationDropped(t, pg)
	})
	t.Run("C3570", func(t *testing.T) {
		target, secrets := pg.target()
		target.CredentialRef = "credential-close"
		dispatcher := core.NewDispatcher()
		service := exec.NewService(dispatcher, v33StaticResolver{secrets: secrets})
		service.RegisterRunner(core.DriverPostgres, New())
		stream := make(chan core.Event, 16)
		dispatcher.Subscribe(func(ev core.Event) { stream <- ev })
		id, err := service.Start(context.Background(), exec.Request{SessionID: "session-close", Generation: 1, Target: target, SQL: `SELECT pg_sleep(2)`})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case ev := <-stream:
			if ev.ID != string(id) || ev.State != string(core.RunConnecting) {
				t.Fatalf("first close event=%+v", ev)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("missing connecting event")
		}
		select {
		case ev := <-stream:
			if ev.ID != string(id) || ev.State != string(core.RunRunning) {
				t.Fatalf("running close event=%+v", ev)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("missing running event")
		}
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); service.Close() }()
		}
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("concurrent Close calls did not finish")
		}
		select {
		case ev := <-stream:
			if ev.ID != string(id) || ev.State != string(core.RunCanceled) {
				t.Fatalf("close terminal=%+v", ev)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("missing close terminal event")
		}
		if _, _, ok := service.ActiveRun(); ok {
			t.Fatal("service retained an active run after Close")
		}
		v33AssertNoSleepingBackend(t, pg)
	})
}

func v33PoolSession(conn *pgxpool.Conn) (int, string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var pid int
	var readOnly, user string
	err := conn.QueryRow(ctx, `SELECT pg_backend_pid(), current_setting('transaction_read_only'), current_user`).Scan(&pid, &readOnly, &user)
	return pid, readOnly, user, err
}

func v33AssertStaleGenerationDropped(t *testing.T, pg *v33PG) {
	t.Helper()
	target, secrets := pg.target()
	target.CredentialRef = "credential-generation"
	dispatcher := core.NewDispatcher()
	service := exec.NewService(dispatcher, v33StaticResolver{secrets: secrets})
	service.RegisterRunner(core.DriverPostgres, New())
	t.Cleanup(service.Close)
	stream := make(chan core.Event, 16)
	dispatcher.Subscribe(func(ev core.Event) { stream <- ev })
	currentGeneration := uint64(1)
	accepted := 0
	consume := func(ev core.Event) {
		if ev.SessionID == "session-generation" && ev.Generation == currentGeneration {
			accepted++
		}
	}
	oldID, err := service.Start(context.Background(), exec.Request{SessionID: "session-generation", Generation: 1, Target: target, SQL: `SELECT 1`})
	if err != nil {
		t.Fatal(err)
	}
	var oldEvents []core.Event
	for {
		ev := <-stream
		oldEvents = append(oldEvents, ev)
		if core.RunState(ev.State).Terminal() {
			break
		}
	}
	currentGeneration = 2
	for _, ev := range oldEvents {
		consume(ev)
	}
	if accepted != 0 {
		t.Fatalf("stale generation events were accepted: %+v", oldEvents)
	}
	newID, err := service.Start(context.Background(), exec.Request{SessionID: "session-generation", Generation: 2, Target: target, SQL: `SELECT 2`})
	if err != nil {
		t.Fatal(err)
	}
	if newID == oldID {
		t.Fatal("new generation reused the old RunID")
	}
	for {
		ev := <-stream
		consume(ev)
		if core.RunState(ev.State).Terminal() {
			break
		}
	}
	if accepted != 3 {
		t.Fatalf("current generation accepted %d events want 3", accepted)
	}
}
