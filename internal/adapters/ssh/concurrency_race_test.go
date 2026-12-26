package ssh

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"opstool/internal/core"
)

func TestConcurrentSessionCloseAndAccess(t *testing.T) {
	srv, m, _ := sessionFixture(t)
	_, sess, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"},
		WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	const workers, loops = 16, 30
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		w := w
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < loops; j++ {
				switch (w + j) % 6 {
				case 0:
					_ = sess.Close()
				case 1:
					_, _ = sess.Write([]byte("ping\n"))
				case 2:
					_ = sess.Resize(80+j%20, 24)
				case 3:
					_ = sess.MonitorClient()
				case 4:
					_ = m.Count()
					_, _ = m.Get(sess.ID)
				case 5:
					select {
					case <-sess.Done():
					default:
					}
				}
			}
		}()
	}
	wg.Wait()
	m.Close()
	if m.Count() != 0 {
		t.Fatalf("sessions remain after concurrent close: %d", m.Count())
	}
}

func BenchmarkTunnelRuntimeAtomicCounters(b *testing.B) {
	var rt tunnelRuntime
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			atomic.AddInt64(&rt.active, 1)
			atomic.AddInt64(&rt.bytesIn, 1024)
			atomic.AddInt64(&rt.bytesOut, 1024)
			_ = atomic.LoadInt64(&rt.active)
			_ = atomic.LoadInt64(&rt.bytesIn)
			_ = atomic.LoadInt64(&rt.bytesOut)
			atomic.AddInt64(&rt.active, -1)
		}
	})
}

func BenchmarkManagerCountParallel(b *testing.B) {
	m := NewManager(nil, core.NewDispatcher())
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = m.Count()
		}
	})
}
