package sshcfg

// G33 · 主机规范化、信任持久化与冲突状态。

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func mustOpen(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatalf("打开失败: %v", err)
	}
	return s
}

func TestNormalizeHost(t *testing.T) {
	cases := []struct {
		host string
		port int
		want string
	}{
		{"192.168.1.1", 0, "192.168.1.1:22"},          // 默认端口
		{"192.168.1.1", 2222, "192.168.1.1:2222"},     // 显式端口
		{"db.example.com", 22, "db.example.com:22"},   // 域名
		{" db.example.com ", 22, "db.example.com:22"}, // 空白修剪
		{"fe80::1", 22, "[fe80::1]:22"},               // IPv6 + 默认端口
		{"fe80::1", 2222, "[fe80::1]:2222"},           // IPv6 + 显式端口
		{"[fe80::1]", 22, "[fe80::1]:22"},             // 已带括号
		{"::1", 2222, "[::1]:2222"},                   // 回环 IPv6
	}
	for _, c := range cases {
		if got := NormalizeHost(c.host, c.port); got != c.want {
			t.Fatalf("NormalizeHost(%q,%d)=%q want %q", c.host, c.port, got, c.want)
		}
	}
}

func TestIPv6KeyConsistency(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trust.json")
	s := mustOpen(t, path)
	if err := s.Confirm("fe80::1", 22, "ssh-ed25519", "SHA256:abc"); err != nil {
		t.Fatal(err)
	}
	// 各种等价写法命中同一记录。
	for _, probe := range []struct {
		host string
		port int
	}{{"fe80::1", 22}, {"fe80::1", 0}, {"[fe80::1]", 22}} {
		state, rec := s.Check(probe.host, probe.port)
		if state != TrustConfirmed || rec.Fingerprint != "SHA256:abc" {
			t.Fatalf("键不一致 %q:%d → %s %+v", probe.host, probe.port, state, rec)
		}
	}
	// Verify：指纹匹配 confirmed；不同 → changed；不同算法也 changed。
	if got := s.Verify("fe80::1", 22, "ssh-ed25519", "SHA256:abc"); got != TrustConfirmed {
		t.Fatalf("应为 confirmed: %s", got)
	}
	if got := s.Verify("fe80::1", 22, "ssh-ed25519", "SHA256:xyz"); got != TrustChanged {
		t.Fatalf("指纹不同应为 changed: %s", got)
	}
	if got := s.Verify("fe80::1", 22, "ssh-rsa", "SHA256:abc"); got != TrustChanged {
		t.Fatalf("算法不同应为 changed: %s", got)
	}
	if got := s.Verify("fe80::2", 22, "ssh-ed25519", "SHA256:abc"); got != TrustUnknown {
		t.Fatalf("未记录主机应为 unknown: %s", got)
	}
}

func TestFirstAndChangedDistinguishable(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "trust.json"))
	// 首次：unknown（可与 changed 区分）。
	if state, _ := s.Check("h1", 0); state != TrustUnknown {
		t.Fatalf("首次应 unknown: %s", state)
	}
	if err := s.Confirm("h1", 0, "ssh-ed25519", "SHA256:k1"); err != nil {
		t.Fatal(err)
	}
	// 已确认后 Revoke → 回到 unknown（首次语义）。
	if err := s.Revoke("h1", 0); err != nil {
		t.Fatal(err)
	}
	if state, _ := s.Check("h1", 0); state != TrustUnknown {
		t.Fatalf("撤销后应 unknown: %s", state)
	}
}

func TestLegacyTrustFileReopens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trust.json")
	legacy := `{"version":1,"records":[{"host":"10.0.0.5:22","algorithm":"ssh-ed25519","fingerprint":"SHA256:old","addedAt":"2025-06-01T00:00:00Z"}]}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	s := mustOpen(t, path)
	state, rec := s.Check("10.0.0.5", 22)
	if state != TrustConfirmed || rec.Fingerprint != "SHA256:old" || rec.AddedAt.IsZero() {
		t.Fatalf("旧信任文件应重开: %s %+v", state, rec)
	}
	// 继续写入仍可用。
	if err := s.Confirm("10.0.0.6", 2222, "ssh-rsa", "SHA256:new"); err != nil {
		t.Fatal(err)
	}
	reopened := mustOpen(t, path)
	if len(reopened.List()) != 2 {
		t.Fatalf("重开后记录数: %d", len(reopened.List()))
	}
	if _, rec := reopened.Check("10.0.0.6", 2222); rec.Fingerprint != "SHA256:new" {
		t.Fatalf("显式端口记录: %+v", rec)
	}
	// 显式端口与默认端口是不同的键（设计如此）。
	if state, _ := reopened.Check("10.0.0.6", 0); state != TrustUnknown {
		t.Fatalf("默认端口不应命中显式端口记录: %s", state)
	}
}

func TestConfirmValidationAndOverwrite(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "trust.json"))
	if err := s.Confirm("", 22, "ssh-ed25519", "SHA256:x"); !isInvalid(err) {
		t.Fatalf("空主机应拒绝: %v", err)
	}
	if err := s.Confirm("h", 22, "ssh-ed25519", ""); !isInvalid(err) {
		t.Fatalf("空指纹应拒绝: %v", err)
	}
	// 覆盖更新（密钥变更后重新确认）。
	if err := s.Confirm("h", 22, "ssh-ed25519", "SHA256:old"); err != nil {
		t.Fatal(err)
	}
	if err := s.Confirm("h", 22, "ssh-ed25519", "SHA256:new"); err != nil {
		t.Fatal(err)
	}
	if _, rec := s.Check("h", 0); rec.Fingerprint != "SHA256:new" {
		t.Fatalf("覆盖未生效: %+v", rec)
	}
	// Revoke 不存在 → not-found。
	if err := s.Revoke("ghost", 22); !isNotFound(err) {
		t.Fatalf("撤销不存在的记录应 not-found: %v", err)
	}
}

func TestAddedAtStable(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "trust.json"))
	if err := s.Confirm("h", 0, "ssh-ed25519", "SHA256:a"); err != nil {
		t.Fatal(err)
	}
	_, before := s.Check("h", 0)
	time.Sleep(1100 * time.Millisecond)
	if err := s.Confirm("h", 0, "ssh-ed25519", "SHA256:b"); err != nil {
		t.Fatal(err)
	}
	_, after := s.Check("h", 0)
	if after.AddedAt.Before(before.AddedAt) {
		t.Fatal("AddedAt 应随更新推进")
	}
}

func isInvalid(err error) bool  { return err != nil && containsKind(err, "invalid") }
func isNotFound(err error) bool { return err != nil && containsKind(err, "not-found") }

func containsKind(err error, kind string) bool {
	return err != nil && len(err.Error()) > 0 && matchKind(err.Error(), kind)
}

func matchKind(text, kind string) bool {
	// core.Error 的 Error() 形如 "op: kind: message"。
	return len(text) > len(kind) && text[0:len(kind)] != kind && indexOfKind(text, kind)
}

func indexOfKind(text, kind string) bool {
	for i := 0; i+len(kind) <= len(text); i++ {
		if text[i:i+len(kind)] == kind {
			return true
		}
	}
	return false
}
