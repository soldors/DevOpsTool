package ssh

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
)

// TestKeepalivePeriodicRequestsAndBroken 心跳周期发送、失败触发 onBroken 并走
// 统一断连通知（非本地关闭 → 触发自动重连链路）。
func TestKeepalivePeriodicRequestsAndBroken(t *testing.T) {
	srv, m, events := sessionFixture(t)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	id, sess, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatalf("会话启动失败: %v", err)
	}
	var broken atomic.Int32
	sess.StartKeepalive(15*time.Millisecond, func() { broken.Add(1) })
	deadline := time.Now().Add(2 * time.Second)
	for srv.KeepaliveRequests() < 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if srv.KeepaliveRequests() < 3 {
		t.Fatalf("心跳未按周期发送：%d", srv.KeepaliveRequests())
	}
	if broken.Load() != 0 {
		t.Fatal("健康心跳不应触发 onBroken")
	}
	// 服务器停止应答心跳（连接仍在）：下一次心跳超时 → onBroken，
	// 底层连接被关闭，输出泵以意外中断结束（非本地主动关闭 → 自动重连）。
	srv.SetStallKeepalive(true)
	deadline = time.Now().Add(3 * time.Second)
	for broken.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if broken.Load() == 0 {
		t.Fatal("心跳失败未触发 onBroken")
	}
	ev := waitEvent(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), "closed", 3*time.Second)
	if ClassifyClose(ev.Err) == CloseLocal {
		t.Fatalf("心跳失败被记为本地主动关闭（会跳过自动重连）：%v", ev.Err)
	}
}

// TestKeepaliveStalledReplyTimesOut 服务器不应答心跳时按回复超时判定断开，不长期阻塞。
func TestKeepaliveStalledReplyTimesOut(t *testing.T) {
	srv, m, _ := sessionFixture(t)
	srv.SetStallKeepalive(true)
	_, sess, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatalf("会话启动失败: %v", err)
	}
	var broken atomic.Int32
	started := time.Now()
	sess.StartKeepalive(10*time.Millisecond, func() { broken.Add(1) })
	deadline := time.Now().Add(3 * time.Second)
	for broken.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if broken.Load() == 0 {
		t.Fatal("心跳无应答未超时触发 onBroken")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("心跳超时保护过慢：%v", elapsed)
	}
	select {
	case <-sess.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("心跳超时后底层连接未关闭（输出泵未退出）")
	}
}

// TestKeepaliveZeroIntervalAndCloseExit interval<=0 不启动；会话关闭后 goroutine 退出无残留发送。
func TestKeepaliveZeroIntervalAndCloseExit(t *testing.T) {
	srv, m, _ := sessionFixture(t)
	_, sess, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatalf("会话启动失败: %v", err)
	}
	var called atomic.Int32
	sess.StartKeepalive(0, func() { called.Add(1) })
	sess.StartKeepalive(-time.Second, func() { called.Add(1) })
	time.Sleep(80 * time.Millisecond)
	if srv.KeepaliveRequests() != 0 {
		t.Fatalf("interval<=0 仍发送了心跳：%d", srv.KeepaliveRequests())
	}
	sess.StartKeepalive(10*time.Millisecond, func() { called.Add(1) })
	deadline := time.Now().Add(2 * time.Second)
	for srv.KeepaliveRequests() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if srv.KeepaliveRequests() == 0 {
		t.Fatal("心跳未启动")
	}
	sess.StartKeepalive(0, nil)
	time.Sleep(50 * time.Millisecond)
	before := srv.KeepaliveRequests()
	time.Sleep(100 * time.Millisecond)
	if srv.KeepaliveRequests() != before {
		t.Fatal("关闭后仍在发送心跳")
	}
	sess.StartKeepalive(10*time.Millisecond, nil)
	deadline = time.Now().Add(2 * time.Second)
	for srv.KeepaliveRequests() == before && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if srv.KeepaliveRequests() == before {
		t.Fatal("心跳未恢复")
	}
	if err := sess.Close(); err != nil {
		t.Fatalf("关闭会话失败: %v", err)
	}
	afterClose := srv.KeepaliveRequests()
	time.Sleep(120 * time.Millisecond)
	if got := srv.KeepaliveRequests(); got > afterClose+1 {
		t.Fatalf("关闭后仍有心跳持续发送：%d -> %d", afterClose, got)
	}
	if called.Load() != 0 {
		t.Fatal("本地主动关闭不应触发 onBroken")
	}
}
