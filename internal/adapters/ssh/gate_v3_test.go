package ssh

// G68 · 真实 SSH 组合验收（v3）：资产目标 → 指纹确认 → 认证 → 输入 →
// 重连 → 指纹变更拒绝 → 关闭回收。示例演示正常连接，不自动下发命令。

import (
	"context"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

func TestSSHJourneyGateV3(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret-68")
	store := trustFixture(t)
	events := core.NewDispatcher()
	rec := newEventRecorder()
	rec.subs = events
	rec.subscribe()
	m := NewManager(store, events)
	defer m.Close()
	ctx := context.Background()
	secrets := core.Secrets{"username": "ops", "password": "pw-secret-68"}

	// 1. 资产目标：规范化构造（ResolveTarget）。
	client := New(store)
	host, port := srv.HostPort()
	tgt, terr := client.ResolveTarget(host, port, "cred-ssh-68")
	if terr != nil {
		t.Fatalf("目标构造失败: %v", terr)
	}

	// 2. 首次指纹确认（令牌生命周期）。
	info, state, err := client.InspectHostKey(ctx, tgt.Host, tgt.Port)
	if !core.IsKind(err, core.ErrHostKey) || state != sshcfg.TrustUnknown {
		t.Fatalf("首次探查: %v %s", err, state)
	}
	if got := srv.AuthAttempts(); got != 0 {
		t.Fatalf("确认前认证尝试 %d ≠ 0", got)
	}
	pending, err := client.BeginHostKeyConfirmation(tgt.Host, tgt.Port, info)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ConfirmPending(pending.Token); err != nil {
		t.Fatal(err)
	}

	// 3. 认证 + 输入（正常连接，不自动下发命令）。
	col := newCollector()
	id, sess, err := m.Start(ctx, tgt, secrets, WindowSize{Cols: 100, Rows: 30}, col.onOutput, nil)
	if err != nil {
		t.Fatalf("开终端失败: %v", err)
	}
	waitForContent(t, col, id, "echo ready", 3*time.Second)
	if _, err := sess.Write([]byte("手动输入样例\n")); err != nil {
		t.Fatal(err)
	}
	waitForContent(t, col, id, "手动输入样例", 3*time.Second)

	// 4. 重连：同 ID 新代次；旧代次输出停止。
	reconnected, err := m.Reconnect(ctx, id, tgt, secrets, WindowSize{Cols: 80, Rows: 24}, col.onOutput, nil)
	if err != nil {
		t.Fatal(err)
	}
	if reconnected.Generation != 2 {
		t.Fatalf("重连代次: %d", reconnected.Generation)
	}

	// 5. 指纹变更拒绝：轮换密钥后探查与连接均阻断。
	if err := srv.RotateKey(); err != nil {
		t.Fatal(err)
	}
	_, state, err = client.InspectHostKey(ctx, tgt.Host, tgt.Port)
	if !core.IsKind(err, core.ErrHostKey) || state != sshcfg.TrustChanged {
		t.Fatalf("变更指纹: %v %s", err, state)
	}
	_, _, err = m.Start(ctx, tgt, secrets, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if !core.IsKind(err, core.ErrHostKey) {
		t.Fatalf("变更后连接应阻断: %v", err)
	}

	// 6. 关闭回收：全部会话与连接归零。
	if err := reconnected.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && (srv.ActiveSessions() != 0 || srv.ConnCount() != 0) {
		time.Sleep(20 * time.Millisecond)
	}
	if srv.ActiveSessions() != 0 || srv.ConnCount() != 0 {
		t.Fatalf("资源未归零: sessions=%d conns=%d", srv.ActiveSessions(), srv.ConnCount())
	}
	if m.Count() != 0 {
		t.Fatalf("管理器残留: %d", m.Count())
	}
	// 错误信息脱敏抽查：closed 事件的错误不含密码。
	for _, ev := range rec.snapshot() {
		if ev.Err != nil && strings.Contains(ev.Err.Message, "pw-secret-68") {
			t.Fatal("事件错误含密码")
		}
	}
}
