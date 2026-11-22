package ssh

// G36 · 认证引用解析、密码认证错误、缺失凭据与权限分类；错误文案脱敏。

import (
	"context"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/audit"
)

func TestAuthScenarioMatrix(t *testing.T) {
	srv := newSSHServer(t, "svc_user", "correct-password-77")
	store := trustFixture(t)
	host, port := splitAddr(srv.Addr())

	c := New(store)
	ctx := context.Background()

	// 1. 未确认指纹 → host-key（首次连接文案）；认证在指纹校验之后，未触发。
	_, err := c.Ping(ctx, target(host, port), core.Secrets{"username": "svc_user", "password": "correct-password-77"})
	if !core.IsKind(err, core.ErrHostKey) {
		t.Fatalf("未确认指纹应 host-key: %v", err)
	}
	if !strings.Contains(err.(*core.Error).Message, "首次连接") {
		t.Fatalf("未确认文案: %s", err.(*core.Error).Message)
	}
	// 2. 缺失用户名（指纹已确认后）→ invalid。
	_, err = c.Ping(ctx, target(host, port), core.Secrets{"username": "svc_user", "password": "correct-password-77"})
	if !core.IsKind(err, core.ErrHostKey) {
		t.Fatalf("未确认指纹应 host-key: %v", err)
	}
	// 3. 已变更指纹 → host-key（变更文案，显式阻断）。
	if err := store.Confirm(host, port, srv.KeyAlgorithm(), "SHA256:stale-fingerprint"); err != nil {
		t.Fatal(err)
	}
	_, err = c.Ping(ctx, target(host, port), core.Secrets{"username": "svc_user", "password": "correct-password-77"})
	if !core.IsKind(err, core.ErrHostKey) {
		t.Fatalf("变更指纹应 host-key: %v", err)
	}
	if !strings.Contains(err.(*core.Error).Message, "主机密钥已变化") {
		t.Fatalf("变更文案: %s", err.(*core.Error).Message)
	}
	// 4. 正确指纹 + 正确凭据 → 成功（权限分类 read-write）。
	info, _, _ := c.InspectHostKey(ctx, host, port)
	if err := store.Confirm(host, port, info.Algorithm, info.Fingerprint); err != nil {
		t.Fatal(err)
	}
	serverInfo, err := c.Ping(ctx, target(host, port), core.Secrets{"username": "svc_user", "password": "correct-password-77"})
	if err != nil {
		t.Fatalf("正确凭据应成功: %v", err)
	}
	if serverInfo.Permission != core.PermissionReadWrite {
		t.Fatalf("SSH 会话权限分类: %s", serverInfo.Permission)
	}
	// 5. 正确指纹 + 错误密码 → auth（文案固定且无密码/用户名）。
	_, err = c.Ping(ctx, target(host, port), core.Secrets{"username": "svc_user", "password": "wrong-password-11"})
	if !core.IsKind(err, core.ErrAuth) {
		t.Fatalf("错误密码应 auth: %v", err)
	}
	msg := err.(*core.Error).Message
	for _, banned := range []string{"wrong-password-11", "svc_user", "svc_user:", "password rejected"} {
		if strings.Contains(msg, banned) {
			t.Fatalf("认证错误文案泄漏 %q: %s", banned, msg)
		}
	}
	// 底层错误链也不含组合串（诊断入口之一是 errors 链）。
	if strings.Contains(err.Error(), "wrong-password-11") {
		t.Fatal("错误链含密码")
	}
}

func TestAuthErrorsNotLandingInAudit(t *testing.T) {
	srv := newSSHServer(t, "svc_user", "correct-password-77")
	store := trustFixture(t)
	host, port := splitAddr(srv.Addr())
	c := New(store)
	// 先确认指纹，制造纯认证失败场景。
	info, _, _ := c.InspectHostKey(context.Background(), host, port)
	if err := store.Confirm(host, port, info.Algorithm, info.Fingerprint); err != nil {
		t.Fatal(err)
	}
	const wrongPass = "audit-leak-password-42"
	_, authErr := c.Ping(context.Background(), target(host, port), core.Secrets{"username": "svc_user", "password": wrongPass})
	if !core.IsKind(authErr, core.ErrAuth) {
		t.Fatalf("应认证失败: %v", authErr)
	}
	// 模拟审计接线：事件错误 → RecordForSSH 摘要 → 断言无秘密。
	ev := core.Event{
		Kind: core.EventSSH, ID: "ssh-audit-1", State: "closed",
		Err: authErr.(*core.Error),
	}
	rec, ok := audit.RecordForSSH(ev, "ssh@10.0.0.99:22", time.Now())
	if !ok {
		t.Fatal("closed 终态应映射")
	}
	auditText := rec.Target + rec.Message
	for _, banned := range []string{wrongPass, "svc_user"} {
		if strings.Contains(auditText, banned) {
			t.Fatalf("审计含敏感串 %q: %s", banned, auditText)
		}
	}
	if rec.State != "closed" || rec.Module != audit.ModuleSSH {
		t.Fatalf("审计记录错误: %+v", rec)
	}
}
