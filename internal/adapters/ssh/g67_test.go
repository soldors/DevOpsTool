package ssh

// G67 · PTY 建立、多会话交错进出、输出拥塞（慢消费）与关闭边界。

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestSlowConsumerBoundedClose(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret")
	store := trustFixture(t)
	ConfirmServerForTest(t, store, srv)
	m := NewManager(store, core.NewDispatcher())

	var callbackCount atomicInt32
	slowConsumer := func(_ core.SSHID, data []byte) {
		callbackCount.add()
		time.Sleep(50 * time.Millisecond) // 慢消费：每回调 50ms
	}
	id, sess, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24},
		slowConsumer, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 写入触发持续输出。
	if _, err := sess.Write([]byte(strings.Repeat("慢消费", 100) + "\n")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // 进入慢消费循环

	// 关闭有界：Close 等待泵退出最多 2s（不因慢消费永久阻塞）。
	started := time.Now()
	if err := sess.Close(); err != nil {
		t.Fatalf("关闭失败: %v", err)
	}
	elapsed := time.Since(started)
	if elapsed > 4*time.Second {
		t.Fatalf("关闭超界: %v", elapsed)
	}
	if m.Count() != 0 {
		t.Fatalf("关闭后残留: %d", m.Count())
	}
	// 关闭后再写：拒绝而非阻塞。
	if _, err := sess.Write([]byte("x")); !core.IsKind(err, core.ErrState) {
		t.Fatalf("关闭后写入应拒绝: %v", err)
	}
	_ = id
}

func TestInterleavedOpenCloseSessions(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret")
	store := trustFixture(t)
	ConfirmServerForTest(t, store, srv)
	m := NewManager(store, core.NewDispatcher())
	defer m.Close()
	ctx := context.Background()
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	// 交错序列：A 开 → B 开 → A 关 → C 开 → B 关 → C 关。
	col := newCollector()
	idA, sessA, err := m.Start(ctx, targetFromAddr(srv.Addr()), secrets, WindowSize{Cols: 80, Rows: 24}, col.onOutput, nil)
	if err != nil {
		t.Fatal(err)
	}
	idB, sessB, err := m.Start(ctx, targetFromAddr(srv.Addr()), secrets, WindowSize{Cols: 80, Rows: 24}, col.onOutput, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := sessA.Close(); err != nil {
		t.Fatal(err)
	}
	idC, sessC, err := m.Start(ctx, targetFromAddr(srv.Addr()), secrets, WindowSize{Cols: 80, Rows: 24}, col.onOutput, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := sessB.Close(); err != nil {
		t.Fatal(err)
	}
	// C 可正常交互（交错后无残留影响）。
	if _, err := sessC.Write([]byte("c-session-alive\n")); err != nil {
		t.Fatal(err)
	}
	waitForContent(t, col, idC, "c-session-alive", 3*time.Second)
	if err := sessC.Close(); err != nil {
		t.Fatal(err)
	}
	// ID 互不相同。
	if idA == idB || idB == idC || idA == idC {
		t.Fatal("交错会话 ID 应互异")
	}
	// 无跨会话输出：A 的流不含 B/C 的标记。
	if strings.Contains(string(col.bytes(idA)), "c-session-alive") {
		t.Fatal("跨会话输出")
	}
	if m.Count() != 0 {
		t.Fatalf("全部关闭后应清空: %d", m.Count())
	}
}

func TestPTYEstablishedAndInputBound(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret")
	store := trustFixture(t)
	ConfirmServerForTest(t, store, srv)
	m := NewManager(store, core.NewDispatcher())
	defer m.Close()
	col := newCollector()
	id, sess, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 100, Rows: 30},
		col.onOutput, nil)
	if err != nil {
		t.Fatalf("PTY 建立（含 pty-req+shell）失败: %v", err)
	}
	// 尺寸变化在 PTY 上生效（重复调整）。
	for _, size := range [][2]int{{120, 40}, {60, 20}} {
		if err := sess.Resize(size[0], size[1]); err != nil {
			t.Fatalf("Resize %v: %v", size, err)
		}
	}
	// 输入有界：一次 256KB 写入不阻塞、完整回显。
	payload := strings.Repeat("入", 85_000) // 255KB UTF-8
	started := time.Now()
	if _, err := sess.Write([]byte(payload + "\n")); err != nil {
		t.Fatal(err)
	}
	// 分块回显：等待首个块内片段，随后重组断言字节序。
	waitForContent(t, col, id, payload[:800], 8*time.Second)
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if len(stripEcho(string(col.bytes(id)), "s1>")) >= len(payload) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	echo := strings.TrimSuffix(stripEcho(string(col.bytes(id)), "s1>"), "\n")
	if echo != payload {
		t.Fatalf("256KB 回显字节序不一致: got %d want %d", len(echo), len(payload))
	}
	elapsed := time.Since(started)
	if elapsed > 8*time.Second {
		t.Fatalf("256KB 输入回显过慢: %v", elapsed)
	}
}

// atomicInt32 并发安全计数（G67 慢消费统计）。
type atomicInt32 struct {
	v atomic.Int32
}

func (c *atomicInt32) add()       { c.v.Add(1) }
func (c *atomicInt32) get() int32 { return c.v.Load() }
