package ssh

// keyauth_test.go · SSH 私钥认证全链路（适配器层）。
//
// 密钥对在测试内动态生成（Ed25519 / RSA，含带口令加密私钥），不提交静态私钥文件；
// 通过 fxtest 环回服务端验证「无口令成功 / 带口令成功 / 缺口令与错口令明确报错 /
// 路径不存在明确报错 / 密码认证无回归」。

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gossh "golang.org/x/crypto/ssh"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/core"
)

// writeKeyFile 把 PEM 块写入临时文件并返回路径。
func writeKeyFile(t *testing.T, name string, block *pem.Block) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatalf("写入私钥失败: %v", err)
	}
	return path
}

// ed25519KeyPair 生成 Ed25519 密钥对，返回（PEM 块，公钥）。
func ed25519KeyPair(t *testing.T) (*pem.Block, gossh.PublicKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("生成 Ed25519 密钥失败: %v", err)
	}
	signer, err := gossh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("构建签名器失败: %v", err)
	}
	block, err := gossh.MarshalPrivateKey(priv, "opstool-test")
	if err != nil {
		t.Fatalf("序列化 Ed25519 私钥失败: %v", err)
	}
	_ = pub
	return block, signer.PublicKey()
}

// rsaKeyPair 生成 RSA 密钥对。
func rsaKeyPair(t *testing.T) (*pem.Block, gossh.PublicKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("生成 RSA 密钥失败: %v", err)
	}
	signer, err := gossh.NewSignerFromKey(key)
	if err != nil {
		t.Fatalf("构建签名器失败: %v", err)
	}
	block, err := gossh.MarshalPrivateKey(key, "opstool-test-rsa")
	if err != nil {
		t.Fatalf("序列化 RSA 私钥失败: %v", err)
	}
	return block, signer.PublicKey()
}

// keyServer 启动只接受指定公钥的环回服务端，并预置信任。
func keyServer(t *testing.T, user string, keys ...gossh.PublicKey) (*Client, *fxtest.SSHServer, core.Target) {
	t.Helper()
	srv := fxtest.NewSSHServerWithKeys(t, user, "", keys)
	store := trustFixture(t)
	ConfirmServerForTest(t, store, srv)
	return New(store), srv, targetFromAddr(srv.Addr())
}

// TestPrivateKeyAuthEd25519NoPassphrase 无口令 Ed25519 私钥认证成功。
func TestPrivateKeyAuthEd25519NoPassphrase(t *testing.T) {
	block, pub := ed25519KeyPair(t)
	path := writeKeyFile(t, "id_ed25519", block)
	c, _, tgt := keyServer(t, "ops", pub)
	info, err := c.Ping(context.Background(), tgt, core.Secrets{
		"username": "ops", "keyPath": path,
	})
	if err != nil {
		t.Fatalf("私钥认证失败: %v", err)
	}
	if info.Version == "" {
		t.Fatal("应返回服务端版本")
	}
}

// TestPrivateKeyAuthRSAEncrypted 带口令加密私钥 + 正确口令认证成功。
func TestPrivateKeyAuthRSAEncrypted(t *testing.T) {
	block, pub := rsaKeyPair(t)
	const passphrase = "correct horse battery"
	enc, err := gossh.MarshalPrivateKeyWithPassphrase(mustRSAPrivate(t, block), "opstool-rsa", []byte(passphrase))
	if err != nil {
		t.Fatalf("加密私钥失败: %v", err)
	}
	path := writeKeyFile(t, "id_rsa_enc", enc)
	c, _, tgt := keyServer(t, "ops", pub)
	if _, err := c.Ping(context.Background(), tgt, core.Secrets{
		"username": "ops", "keyPath": path, "passphrase": passphrase,
	}); err != nil {
		t.Fatalf("加密私钥认证失败: %v", err)
	}
}

// mustRSAPrivate 返回 pem 块解析后的 RSA 私钥。
func mustRSAPrivate(t *testing.T, block *pem.Block) any {
	t.Helper()
	key, err := gossh.ParseRawPrivateKey(pem.EncodeToMemory(block))
	if err != nil {
		t.Fatalf("解析 RSA 私钥失败: %v", err)
	}
	return key
}

// TestPrivateKeyAuthEncryptedMissingPassphrase 加密私钥未填口令 → 明确中文错误。
func TestPrivateKeyAuthEncryptedMissingPassphrase(t *testing.T) {
	block, pub := ed25519KeyPair(t)
	enc, err := gossh.MarshalPrivateKeyWithPassphrase(mustEDPrivate(t, block), "opstool-enc", []byte("pw-1"))
	if err != nil {
		t.Fatalf("加密私钥失败: %v", err)
	}
	path := writeKeyFile(t, "id_enc", enc)
	c, _, tgt := keyServer(t, "ops", pub)
	_, msgErr := c.Ping(context.Background(), tgt, core.Secrets{"username": "ops", "keyPath": path})
	if msgErr == nil {
		t.Fatal("缺口令应报错，不得假成功")
	}
	if !strings.Contains(msgErr.Error(), "私钥已加密，请输入私钥口令") {
		t.Fatalf("错误文案不明确: %v", msgErr)
	}
}

func mustEDPrivate(t *testing.T, block *pem.Block) any {
	t.Helper()
	key, err := gossh.ParseRawPrivateKey(pem.EncodeToMemory(block))
	if err != nil {
		t.Fatalf("解析 Ed25519 私钥失败: %v", err)
	}
	return key
}

// TestPrivateKeyAuthWrongPassphrase 口令错误 → 明确中文错误且不泄漏口令。
func TestPrivateKeyAuthWrongPassphrase(t *testing.T) {
	block, pub := ed25519KeyPair(t)
	const realPass = "real-passphrase"
	enc, err := gossh.MarshalPrivateKeyWithPassphrase(mustEDPrivate(t, block), "opstool-enc", []byte(realPass))
	if err != nil {
		t.Fatalf("加密私钥失败: %v", err)
	}
	path := writeKeyFile(t, "id_enc", enc)
	c, _, tgt := keyServer(t, "ops", pub)
	const wrong = "totally-wrong-secret"
	_, msgErr := c.Ping(context.Background(), tgt, core.Secrets{
		"username": "ops", "keyPath": path, "passphrase": wrong,
	})
	if msgErr == nil {
		t.Fatal("错口令应报错")
	}
	if !strings.Contains(msgErr.Error(), "私钥口令错误") {
		t.Fatalf("错误文案不明确: %v", msgErr)
	}
	if strings.Contains(msgErr.Error(), wrong) {
		t.Fatal("错误信息泄漏了口令")
	}
}

// TestPrivateKeyAuthFileMissing 路径不存在 → 明确中文错误。
func TestPrivateKeyAuthFileMissing(t *testing.T) {
	c, _, tgt := keyServer(t, "ops")
	missing := filepath.Join(t.TempDir(), "nope", "id_ed25519")
	_, err := c.Ping(context.Background(), tgt, core.Secrets{"username": "ops", "keyPath": missing})
	if err == nil {
		t.Fatal("不存在的私钥路径应报错")
	}
	if !strings.Contains(err.Error(), "私钥文件不存在") {
		t.Fatalf("错误文案不明确: %v", err)
	}
}

// TestPrivateKeyAuthBadFormat 非法内容 → 格式错误提示。
func TestPrivateKeyAuthBadFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "garbage.pem")
	if err := os.WriteFile(path, []byte("not a key"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, _, tgt := keyServer(t, "ops")
	_, err := c.Ping(context.Background(), tgt, core.Secrets{"username": "ops", "keyPath": path})
	if err == nil {
		t.Fatal("非法私钥应报错")
	}
	if !strings.Contains(err.Error(), "私钥格式") {
		t.Fatalf("错误文案不明确: %v", err)
	}
}

// TestPrivateKeyAuthRejectsWrongKey 未登记公钥 → 认证失败且提示私钥。
func TestPrivateKeyAuthRejectsWrongKey(t *testing.T) {
	_, allowed := ed25519KeyPair(t)
	otherBlock, _ := ed25519KeyPair(t)
	path := writeKeyFile(t, "id_other", otherBlock)
	c, _, tgt := keyServer(t, "ops", allowed)
	_, err := c.Ping(context.Background(), tgt, core.Secrets{"username": "ops", "keyPath": path})
	if err == nil {
		t.Fatal("未登记公钥应认证失败")
	}
	if !strings.Contains(err.Error(), "私钥") {
		t.Fatalf("文案应提示私钥: %v", err)
	}
}

// TestPasswordAuthNoRegression 密码认证既有路径无回归。
func TestPasswordAuthNoRegression(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-regress")
	store := trustFixture(t)
	ConfirmServerForTest(t, store, srv)
	c := New(store)
	if _, err := c.Ping(context.Background(), targetFromAddr(srv.Addr()), core.Secrets{
		"username": "ops", "password": "pw-regress",
	}); err != nil {
		t.Fatalf("密码认证回归: %v", err)
	}
}

// TestAuthMethodsFromSecretsShape 认证方法按 secrets 正确分流（密钥 vs 密码）。
func TestAuthMethodsFromSecretsShape(t *testing.T) {
	// 无 keyPath → 单个密码方法。
	methods, err := authMethodsFromSecrets(core.Secrets{"username": "u", "password": "p"})
	if err != nil || len(methods) != 1 {
		t.Fatalf("密码方法构造异常: %v %d", err, len(methods))
	}
	if AuthUsesKey(core.Secrets{"username": "u", "password": "p"}) {
		t.Fatal("无 keyPath 不应判定为私钥认证")
	}
	// 有 keyPath → 公钥方法。
	block, _ := ed25519KeyPair(t)
	path := writeKeyFile(t, "id", block)
	methods, err = authMethodsFromSecrets(core.Secrets{"username": "u", "keyPath": path})
	if err != nil || len(methods) != 1 {
		t.Fatalf("公钥方法构造异常: %v %d", err, len(methods))
	}
	if !AuthUsesKey(core.Secrets{"keyPath": path}) {
		t.Fatal("有 keyPath 应判定为私钥认证")
	}
}

// TestExpandKeyPath 支持 `~` 展开与常规 Windows 路径。
func TestExpandKeyPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("无用户目录")
	}
	if got := expandKeyPath("~/.ssh/id_ed25519"); got != filepath.Join(home, ".ssh", "id_ed25519") {
		t.Fatalf("~ 展开异常: %q", got)
	}
	if got := expandKeyPath(`~\.ssh\id_rsa`); got != filepath.Join(home, ".ssh", "id_rsa") {
		t.Fatalf("~\\ 展开异常: %q", got)
	}
	if got := expandKeyPath("  C:\\keys\\id_rsa  "); got != filepath.Clean(`C:\keys\id_rsa`) {
		t.Fatalf("常规路径处理异常: %q", got)
	}
}

// TestPrivateKeyAuthUnencryptedIgnoresStalePassphrase 未加密私钥即使残留旧口令也应成功
// （用户取消私钥加密后，旧口令不得干扰认证）。
func TestPrivateKeyAuthUnencryptedIgnoresStalePassphrase(t *testing.T) {
	block, pub := ed25519KeyPair(t)
	path := writeKeyFile(t, "id_plain", block)
	c, _, tgt := keyServer(t, "ops", pub)
	if _, err := c.Ping(context.Background(), tgt, core.Secrets{
		"username": "ops", "keyPath": path, "passphrase": "stale-leftover",
	}); err != nil {
		t.Fatalf("未加密私钥不应受残留旧口令影响: %v", err)
	}
}
