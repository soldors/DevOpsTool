package ssh

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

// trustFixture 打开独立信任存储。
func trustFixture(t *testing.T) *sshcfg.Store {
	t.Helper()
	store, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestInspectUnknownThenConfirm(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw")
	store := trustFixture(t)
	c := New(store)
	addr := srv.Addr()
	host, port := splitAddr(addr)

	// 首次：unknown + 指纹可见，错误为 host-key。
	info, state, err := c.InspectHostKey(context.Background(), host, port)
	if !core.IsKind(err, core.ErrHostKey) {
		t.Fatalf("未知主机应返回 host-key: %v", err)
	}
	if state != sshcfg.TrustUnknown || info.Fingerprint == "" || info.Algorithm == "" {
		t.Fatalf("指纹信息缺失: %+v state=%s", info, state)
	}
	if info.Fingerprint != srv.Fingerprint() {
		t.Fatalf("指纹与服务端不一致: %s vs %s", info.Fingerprint, srv.Fingerprint())
	}
	// 用户确认后重新检查：confirmed。
	if err := store.Confirm(host, port, info.Algorithm, info.Fingerprint); err != nil {
		t.Fatal(err)
	}
	info2, state2, err := c.InspectHostKey(context.Background(), host, port)
	if err != nil {
		t.Fatalf("确认后不应报错: %v", err)
	}
	if state2 != sshcfg.TrustConfirmed || info2.Fingerprint != info.Fingerprint {
		t.Fatalf("确认后状态错误: %+v %s", info2, state2)
	}
}

func TestHostKeyChanged(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw")
	store := trustFixture(t)
	c := New(store)
	host, port := splitAddr(srv.Addr())

	info, _, err := c.InspectHostKey(context.Background(), host, port)
	if !core.IsKind(err, core.ErrHostKey) || info.Fingerprint == "" {
		t.Fatalf("首次检查应返回指纹: %v", err)
	}
	if err := store.Confirm(host, port, info.Algorithm, info.Fingerprint); err != nil {
		t.Fatal(err)
	}
	// 服务器更换密钥。
	if err := srv.RotateKey(); err != nil {
		t.Fatal(err)
	}
	srv.rotateConfig()
	_, state, err := c.InspectHostKey(context.Background(), host, port)
	if !core.IsKind(err, core.ErrHostKey) || state != sshcfg.TrustChanged {
		t.Fatalf("密钥变化应返回 changed: %v state=%s", err, state)
	}
	// 完整连接同样拒绝。
	_, err = c.Ping(context.Background(), target(host, port), core.Secrets{"username": "ops", "password": "pw"})
	if !core.IsKind(err, core.ErrHostKey) {
		t.Fatalf("密钥变化后连接应拒绝: %v", err)
	}
	// 用户重新确认新指纹后恢复。
	newInfo, _, _ := c.InspectHostKey(context.Background(), host, port)
	if err := store.Confirm(host, port, newInfo.Algorithm, newInfo.Fingerprint); err != nil {
		t.Fatal(err)
	}
	_, state, err = c.InspectHostKey(context.Background(), host, port)
	if err != nil || state != sshcfg.TrustConfirmed {
		t.Fatalf("重新确认后应恢复: %v %s", err, state)
	}
}

func TestAuthSuccessAndFailure(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret")
	store := trustFixture(t)
	c := New(store)
	host, port := splitAddr(srv.Addr())

	// 先确认指纹。
	info, _, _ := c.InspectHostKey(context.Background(), host, port)
	if err := store.Confirm(host, port, info.Algorithm, info.Fingerprint); err != nil {
		t.Fatal(err)
	}
	// 正确密码。
	serverInfo, err := c.Ping(context.Background(), target(host, port), core.Secrets{"username": "ops", "password": "pw-secret"})
	if err != nil {
		t.Fatalf("认证应成功: %v", err)
	}
	if serverInfo.Version == "" || serverInfo.Permission != core.PermissionReadWrite {
		t.Fatalf("服务器信息不完整: %+v", serverInfo)
	}
	// 错误密码。
	_, err = c.Ping(context.Background(), target(host, port), core.Secrets{"username": "ops", "password": "wrong"})
	if !core.IsKind(err, core.ErrAuth) {
		t.Fatalf("认证失败应分类 auth: %v", err)
	}
	// 缺少用户名。
	_, err = c.Ping(context.Background(), target(host, port), core.Secrets{})
	if !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("缺少用户名应拒绝: %v", err)
	}
}

func TestTrustPersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "trust.json")
	srv := newSSHServer(t, "ops", "pw")
	c := New(mustTrust(t, path))
	host, port := splitAddr(srv.Addr())

	info, _, _ := c.InspectHostKey(context.Background(), host, port)
	if err := c.Trust.Confirm(host, port, info.Algorithm, info.Fingerprint); err != nil {
		t.Fatal(err)
	}
	// 重新打开存储：状态保持 confirmed。
	reopened := mustTrust(t, path)
	state, rec := reopened.Check(host, port)
	if state != sshcfg.TrustConfirmed || rec.Fingerprint != info.Fingerprint {
		t.Fatalf("信任未持久化: %s %+v", state, rec)
	}
	// Revoke 后回到 unknown。
	if err := reopened.Revoke(host, port); err != nil {
		t.Fatal(err)
	}
	if state, _ := reopened.Check(host, port); state != sshcfg.TrustUnknown {
		t.Fatalf("撤销后应为 unknown: %s", state)
	}
	// 用重启后的存储实例检查（c.Trust 仍持有旧内存状态）。
	c2 := New(reopened)
	_, _, err := c2.InspectHostKey(context.Background(), host, port)
	if !core.IsKind(err, core.ErrHostKey) {
		t.Fatalf("撤销后应重新请求确认: %v", err)
	}
}

func TestAddressFailureClassification(t *testing.T) {
	store := trustFixture(t)
	c := New(store)
	// 未监听端口。
	_, _, err := c.InspectHostKey(context.Background(), "127.0.0.1", 1)
	if !core.IsKind(err, core.ErrAddress) {
		t.Fatalf("不可达应分类 address: %v", err)
	}
	_, err = c.Ping(context.Background(), target("127.0.0.1", 1), core.Secrets{"username": "u", "password": "p"})
	if !core.IsKind(err, core.ErrAddress) {
		t.Fatalf("Ping 不可达应分类 address: %v", err)
	}
}

func TestInspectDeadline(t *testing.T) {
	store := trustFixture(t)
	c := New(store)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, _, err := c.InspectHostKey(ctx, "10.255.255.1", 22) // 不可路由地址
	if err == nil {
		t.Skip("环境可直接路由，跳过")
	}
	if core.IsKind(err, core.ErrInternal) && strings.Contains(err.Error(), "captured") {
		t.Fatal("不应出现捕获错误泄漏")
	}
}

func splitAddr(addr string) (string, int) {
	idx := strings.LastIndex(addr, ":")
	host := addr[:idx]
	var port int
	for _, ch := range addr[idx+1:] {
		port = port*10 + int(ch-'0')
	}
	return host, port
}

func target(host string, port int) core.Target {
	return core.Target{
		AssetID: core.NewAssetID(), Driver: core.DriverSSH,
		Host: host, Port: port,
		CredentialRef: "cred-ssh-1", ReadOnly: false,
	}
}

func mustTrust(t *testing.T, path string) *sshcfg.Store {
	t.Helper()
	store, err := sshcfg.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return store
}
