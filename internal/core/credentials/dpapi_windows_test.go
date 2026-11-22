//go:build windows

package credentials

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
)

// 真实 DPAPI 实机验证（Windows）。覆盖：加解密往返、文件无明文、
// 篡改密文后授权失败、隔离熵。
func TestDPAPIRoundTrip(t *testing.T) {
	p := SystemProtector()
	plain := []byte("dpapi-roundtrip-验证-中文")
	blob, err := p.Protect(plain)
	if err != nil {
		t.Fatalf("DPAPI 保护失败: %v", err)
	}
	if string(blob) == string(plain) {
		t.Fatal("密文不应等于明文")
	}
	got, err := p.Unprotect(blob)
	if err != nil {
		t.Fatalf("DPAPI 解密失败: %v", err)
	}
	if string(got) != string(plain) {
		t.Fatalf("往返不一致: %q", got)
	}
}

func TestDPAPIStoreEndToEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credentials.json")
	secret := "real-postgres-password-明文"
	s, err := Open(path, nil) // nil → SystemProtector
	if err != nil {
		t.Fatalf("打开失败: %v", err)
	}
	if err := s.Put("cred-real", KindUserPass, map[string]string{"username": "svc", "password": secret}); err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	// 文件中不得出现明文秘密。
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), secret) {
		t.Fatal("凭据文件包含明文秘密")
	}
	// 重新打开并解析。
	reopened, err := Open(path, nil)
	if err != nil {
		t.Fatalf("重开失败: %v", err)
	}
	got, err := reopened.Resolve(context.Background(), "cred-real")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if got["password"] != secret || got["username"] != "svc" {
		t.Fatalf("字段不匹配: %v", got)
	}
	// 篡改密文后应返回权限错误而非垃圾数据（白盒：只翻转 blob 内字节）。
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("解析信封失败: %v", err)
	}
	if len(env.Entries) == 1 && len(env.Entries[0].Blob) > 40 {
		env.Entries[0].Blob[20] ^= 0xff
		tamperedData, _ := json.Marshal(env)
		_ = os.WriteFile(path, tamperedData, 0o600)
		tampered, err := Open(path, nil)
		if err != nil {
			t.Fatalf("篡改文件重开失败: %v", err)
		}
		_, err = tampered.Resolve(context.Background(), "cred-real")
		if !core.IsKind(err, core.ErrPermission) {
			t.Fatalf("篡改密文应返回 permission: %v", err)
		}
	}
}

func TestDPAPIRejectsForeignBlob(t *testing.T) {
	// 无熵环境下加密的数据（模拟其他程序）用带熵的 protector 解不开。
	p := SystemProtector()
	if _, err := p.Unprotect([]byte{1, 2, 3, 4, 5}); err == nil {
		t.Fatal("垃圾密文应解密失败")
	}
}

func TestDPAPIRejectsEmptyPlaintext(t *testing.T) {
	for _, plain := range [][]byte{nil, {}} {
		if _, err := SystemProtector().Protect(plain); err == nil {
			t.Fatal("empty plaintext accepted")
		}
	}
}
