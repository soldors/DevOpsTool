package ssh

// G37 · 同目标多会话、PTY 尺寸与输入输出归属；输出及时且有界。

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

// collector 按会话聚合输出回调。
type collector struct {
	mu   sync.Mutex
	data map[core.SSHID][]byte
	ids  map[core.SSHID]int // 回调次数
}

func newCollector() *collector {
	return &collector{data: map[core.SSHID][]byte{}, ids: map[core.SSHID]int{}}
}

func (c *collector) onOutput(id core.SSHID, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.data[id] = append(c.data[id], data...)
	c.ids[id]++
}

func (c *collector) bytes(id core.SSHID) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.data[id]...)
}

func (c *collector) count(id core.SSHID) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ids[id]
}

// waitForContent 等待会话输出包含指定内容（流式回显的确定性等待）。
func waitForContent(t *testing.T, c *collector, id core.SSHID, content string, timeout time.Duration) []byte {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		got := c.bytes(id)
		if strings.Contains(string(got), content) {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	got := c.bytes(id)
	t.Fatalf("会话 %s 输出未包含目标内容（got %d bytes）", id, len(got))
	return nil
}

// stripEcho 重组服务端分块回显：去掉标记前缀、回显就绪行与块间换行，
// 还原客户端写入的原始字节序（G37 的字节序断言基础）。
func stripEcho(stream string, markers ...string) string {
	// 去掉 banner。
	if idx := strings.Index(stream, "echo ready"); idx >= 0 {
		end := strings.Index(stream[idx:], "\r\n")
		if end >= 0 {
			stream = stream[idx+end+2:]
		} else {
			stream = stream[idx:]
		}
	} else {
		// banner 未到：从首个标记开始。
		for _, m := range markers {
			if idx := strings.Index(stream, m); idx >= 0 {
				stream = stream[idx+len(m):]
				break
			}
		}
	}
	for _, m := range markers {
		stream = strings.ReplaceAll(stream, m+" ", "")
	}
	return strings.ReplaceAll(stream, "\r\n", "")
}

func TestSessionOwnershipAndByteOrder(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret")
	store := trustFixture(t)
	fxtestConfirm := func() { ConfirmServerForTest(t, store, srv) }
	fxtestConfirm()
	m := NewManager(store, core.NewDispatcher())
	defer m.Close()

	// 中文 UTF-8 长载荷（多字节切分风险 + 字节序验证）。
	payloadA := strings.Repeat("运维终端甲，", 200) // 每字 3 字节
	payloadB := strings.Repeat("session-B-payload;", 300)

	col := newCollector()
	ctx := context.Background()
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	idA, sessA, err := m.Start(ctx, targetFromAddr(srv.Addr()), secrets, WindowSize{Cols: 120, Rows: 40}, col.onOutput, nil)
	if err != nil {
		t.Fatal(err)
	}
	idB, sessB, err := m.Start(ctx, targetFromAddr(srv.Addr()), secrets, WindowSize{Cols: 80, Rows: 24}, col.onOutput, nil)
	if err != nil {
		t.Fatal(err)
	}
	if idA == idB {
		t.Fatal("会话 ID 应独立")
	}

	// 等待两边的 banner 到达（标记 s1>/s2>）。
	waitForContent(t, col, idA, "s1> echo ready", 3*time.Second)
	waitForContent(t, col, idB, "s2> echo ready", 3*time.Second)

	// 并发写入各自的载荷。
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); sessA.Write([]byte(payloadA + "\n")) }()
	go func() { defer wg.Done(); sessB.Write([]byte(payloadB + "\n")) }()
	wg.Wait()

	// 各自回显：字节序完整、内容精确、无串扰。
	// 分块回显会在每 1024 字节间插入标记，谓词等待只能用块内片段。
	gotA := waitForContent(t, col, idA, payloadA[:800], 8*time.Second)
	gotB := waitForContent(t, col, idB, payloadB[:800], 8*time.Second)
	// 重组后与原始字节序完全一致（UTF-8 多字节切分无损坏）。
	echoA := strings.TrimSuffix(stripEcho(string(gotA), "s1>"), "\n")
	echoB := strings.TrimSuffix(stripEcho(string(gotB), "s2>"), "\n")
	if echoA != payloadA {
		t.Fatalf("A 的回显字节序不一致: got %d bytes want %d", len(echoA), len(payloadA))
	}
	if echoB != payloadB {
		t.Fatalf("B 的回显字节序不一致: got %d bytes want %d", len(echoB), len(payloadB))
	}
	if strings.Contains(string(gotA), payloadB) || strings.Contains(string(gotB), payloadA) {
		t.Fatal("会话输出串扰")
	}
	// 消息归属：回调携带的 ID 与会话一致（collector 按 ID 聚合已隐式验证）。
	if col.count(idA) == 0 || col.count(idB) == 0 {
		t.Fatal("回调应携带正确会话 ID")
	}
	if strings.Contains(string(col.bytes(idA)), "s2>") || strings.Contains(string(col.bytes(idB)), "s1>") {
		t.Fatal("banner 标记串扰")
	}
	// 关闭 A 不影响 B（补充归属验证）。
	if err := sessA.Close(); err != nil {
		t.Fatalf("关闭 A: %v", err)
	}
	if _, err := sessB.Write([]byte("after-close\n")); err != nil {
		t.Fatalf("B 应继续可用: %v", err)
	}
	_ = sessA
}

func TestSessionOutputBoundedThroughput(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret")
	store := trustFixture(t)
	ConfirmServerForTest(t, store, srv)
	m := NewManager(store, core.NewDispatcher())
	defer m.Close()

	col := newCollector()
	id, sess, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24},
		col.onOutput, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitForContent(t, col, id, "s1> echo ready", 3*time.Second)

	payload := strings.Repeat("x", 512*1024) // 512KB
	started := time.Now()
	if _, err := sess.Write([]byte(payload + "\n")); err != nil {
		t.Fatal(err)
	}
	waitForContent(t, col, id, payload[:1024], 8*time.Second)
	// 等待全部字节到达。
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if len(stripEcho(string(col.bytes(id)), "s1>")) >= len(payload) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	echo := strings.TrimSuffix(stripEcho(string(col.bytes(id)), "s1>"), "\n")
	if echo != payload {
		t.Fatalf("512KB 回显字节序不一致: got %d bytes want %d", len(echo), len(payload))
	}
	elapsed := time.Since(started)
	if elapsed > 8*time.Second {
		t.Fatalf("吞吐过慢: %v", elapsed)
	}
}

func TestSessionResizeRepeated(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret")
	store := trustFixture(t)
	ConfirmServerForTest(t, store, srv)
	m := NewManager(store, core.NewDispatcher())
	defer m.Close()

	_, sess, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 连续尺寸更新。
	for _, size := range [][2]int{{120, 40}, {200, 50}, {80, 24}} {
		if err := sess.Resize(size[0], size[1]); err != nil {
			t.Fatalf("Resize %v 失败: %v", size, err)
		}
	}
}

// ConfirmServerForTest 包装 fxtest.ConfirmServer（本包内便于调用）。
func ConfirmServerForTest(t *testing.T, store *sshcfg.Store, srv *testSSHServer) {
	t.Helper()
	host, port := srv.HostPort()
	if err := store.Confirm(host, port, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatalf("预写信任失败: %v", err)
	}
}
