package ssh

// G63 · SSH 目标、资产及信任持久化的兼容接线接口。
//
// ResolveTarget 为桌面提供目标构造与校验入口：规范化主机、端口校验、
// 凭据引用检查；Target 为值类型（冻结语义）。

import (
	"context"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

// ResolveTarget 把桌面输入（主机/端口/凭据引用）规范化为冻结目标。
// 校验失败返回分类错误（ErrInvalid）。
func (c *Client) ResolveTarget(host string, port int, credRef core.CredentialRef) (core.Target, *core.Error) {
	if strings.TrimSpace(host) == "" {
		return core.Target{}, core.NewError(core.ErrInvalid, "ssh.target", "主机不能为空", nil)
	}
	if port < 1 || port > 65535 {
		return core.Target{}, core.NewError(core.ErrInvalid, "ssh.target", "端口必须在 1-65535 之间", nil)
	}
	if credRef == "" {
		return core.Target{}, core.NewError(core.ErrInvalid, "ssh.target", "缺少凭据引用", nil)
	}
	return core.Target{
		Driver:        core.DriverSSH,
		Host:          strings.TrimSpace(host),
		Port:          port,
		CredentialRef: credRef,
	}, nil
}

func TestResolveTargetValidation(t *testing.T) {
	store := trustFixture(t)
	c := New(store)
	cases := []struct {
		name    string
		host    string
		port    int
		credRef core.CredentialRef
	}{
		{"空主机", " ", 22, "c1"},
		{"端口 0", "h", 0, "c1"},
		{"端口越界", "h", 70000, "c1"},
		{"缺凭据引用", "h", 22, ""},
	}
	for _, tc := range cases {
		if _, err := c.ResolveTarget(tc.host, tc.port, tc.credRef); !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("%s 应拒绝: %v", tc.name, err)
		}
	}
	// 合法：IPv6 目标与信任键一致。
	tgt, err := c.ResolveTarget("fe80::1", 22, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if sshcfg.NormalizeHost(tgt.Host, tgt.Port) != "[fe80::1]:22" {
		t.Fatalf("IPv6 目标键: %s", sshcfg.NormalizeHost(tgt.Host, tgt.Port))
	}
	// 目标冻结语义：值类型，修改副本不影响原值。
	clone := tgt
	clone.Host = "changed"
	if tgt.Host == "changed" {
		t.Fatal("Target 应为值冻结")
	}
}

func TestTrustPortIsolationPersisted(t *testing.T) {
	store := trustFixture(t)
	// 同主机不同端口：两条独立信任记录。
	if err := store.Confirm("10.1.1.1", 22, "ssh-ed25519", "SHA256:port22"); err != nil {
		t.Fatal(err)
	}
	if err := store.Confirm("10.1.1.1", 2222, "ssh-ed25519", "SHA256:port2222"); err != nil {
		t.Fatal(err)
	}
	if state, rec := store.Check("10.1.1.1", 22); state != sshcfg.TrustConfirmed || rec.Fingerprint != "SHA256:port22" {
		t.Fatalf("22 端口记录: %s %+v", state, rec)
	}
	if state, rec := store.Check("10.1.1.1", 2222); state != sshcfg.TrustConfirmed || rec.Fingerprint != "SHA256:port2222" {
		t.Fatalf("2222 端口记录: %s %+v", state, rec)
	}
}

func TestErrorMessagesScrubbedOfCombo(t *testing.T) {
	srv := newSSHServer(t, "svc-user-63", "svc-password-63")
	store := trustFixture(t)
	ConfirmServerForTest(t, store, srv)
	c := New(store)
	host, port := splitAddr(srv.Addr())
	tgt := target(host, port)

	// 错误密码：文案与错误链不含密码、用户名组合串。
	_, err := c.Ping(context.Background(), tgt, core.Secrets{"username": "svc-user-63", "password": "wrong-pass-63"})
	if !core.IsKind(err, core.ErrAuth) {
		t.Fatalf("应认证失败: %v", err)
	}
	for _, banned := range []string{"svc-password-63", "wrong-pass-63", "svc-user-63:svc", "password rejected"} {
		if strings.Contains(err.Error(), banned) {
			t.Fatalf("错误信息含敏感串 %q: %s", banned, err.Error())
		}
	}
	// 缺失用户名：不回显调用输入。
	_, err = c.Ping(context.Background(), tgt, core.Secrets{"username": "leaked-user-63", "password": "p"})
	if !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("缺失用户名应 invalid: %v", err)
	}
	if strings.Contains(err.Error(), "leaked-user-63") {
		t.Fatal("错误信息回显用户名")
	}
}
