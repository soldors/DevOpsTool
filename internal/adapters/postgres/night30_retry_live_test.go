//go:build live

package postgres

import (
	"context"
	"net"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestNight30C32ConnectionTimeoutRetry(t *testing.T) {
	live := newNight30Live(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr == nil {
			accepted <- conn
		}
	}()
	stalled := live.target
	stalled.Port = listener.Addr().(*net.TCPAddr).Port
	adapter := New()
	adapter.ReadOnlySession = true
	ctx, cancel := context.WithTimeout(live.ctx, 150*time.Millisecond)
	defer cancel()
	if _, err := adapter.RunQuery(ctx, stalled, live.secrets, "SELECT 1", 10); !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("stalled handshake = %v, want timeout", err)
	}
	select {
	case conn := <-accepted:
		_ = conn.Close()
	case <-time.After(2 * time.Second):
		t.Fatal("stalled endpoint did not receive connection")
	}
	baseline := night30Activity(t, live)
	snap, err := adapter.RunQuery(live.ctx, live.target, live.secrets, "SELECT 7 AS healthy", 10)
	if err != nil || len(snap.Rows) != 1 || snap.Rows[0][0].Text != "7" {
		t.Fatalf("healthy retry = %+v, %v", snap, err)
	}
	night30WaitActivityCount(t, live, baseline)
	t.Log("stalled_handshake=ErrTimeout healthy_retry=ok connections_released=true")
}
