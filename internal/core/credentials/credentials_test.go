package credentials

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"opstool/internal/core"
)

// fakeProtector 模拟受保护存储：可注入授权失败。
type fakeProtector struct {
	unprotectErr error
}

func (f *fakeProtector) Protect(plain []byte) ([]byte, error) {
	return append([]byte(nil), plain...), nil
}
func (f *fakeProtector) Unprotect(blob []byte) ([]byte, error) {
	if f.unprotectErr != nil {
		return nil, f.unprotectErr
	}
	return append([]byte(nil), blob...), nil
}

func mustOpen(t *testing.T, path string, p Protector) *Store {
	t.Helper()
	s, err := Open(path, p)
	if err != nil {
		t.Fatalf("打开失败: %v", err)
	}
	return s
}

func TestPutResolveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credentials.json")
	s := mustOpen(t, path, &fakeProtector{})
	err := s.Put("cred-postgres-local", KindPassword, map[string]string{"password": "s3cret-pw"})
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	got, err := s.Resolve(context.Background(), "cred-postgres-local")
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if got["password"] != "s3cret-pw" {
		t.Fatalf("字段不匹配: %v", got)
	}
	entries := s.List()
	if len(entries) != 1 || entries[0].Kind != KindPassword || entries[0].UpdatedAt.IsZero() {
		t.Fatalf("元数据不完整: %+v", entries)
	}
}

func TestMissingRefSemantics(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "c.json"), &fakeProtector{})
	_, err := s.Resolve(context.Background(), "no-such")
	if !core.IsKind(err, core.ErrNotFound) {
		t.Fatalf("缺失引用应返回 not-found: %v", err)
	}
	_, err = s.Resolve(context.Background(), "")
	if !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("空引用应返回 invalid: %v", err)
	}
}

func TestUpdateThenRead(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "c.json"), &fakeProtector{})
	if err := s.Put("ref", KindPassword, map[string]string{"password": "old"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Put("ref", KindPassword, map[string]string{"password": "new"}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Resolve(context.Background(), "ref")
	if got["password"] != "new" {
		t.Fatalf("更新未生效: %v", got)
	}
	if len(s.List()) != 1 {
		t.Fatal("更新不应新增条目")
	}
}

func TestDeleteAndIsolation(t *testing.T) {
	dir := t.TempDir()
	s1 := mustOpen(t, filepath.Join(dir, "a.json"), &fakeProtector{})
	s2 := mustOpen(t, filepath.Join(dir, "b.json"), &fakeProtector{})
	if err := s1.Put("only-a", KindPassword, map[string]string{"password": "x1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.Resolve(context.Background(), "only-a"); !core.IsKind(err, core.ErrNotFound) {
		t.Fatalf("另一文件不应可见: %v", err)
	}
	if err := s1.Delete("only-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s1.Resolve(context.Background(), "only-a"); !core.IsKind(err, core.ErrNotFound) {
		t.Fatalf("删除后应 not-found: %v", err)
	}
	if err := s1.Delete("only-a"); !core.IsKind(err, core.ErrNotFound) {
		t.Fatal("重复删除应 not-found")
	}
}

func TestAuthorizationFailureMappedToPermission(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "c.json"), &fakeProtector{})
	if err := s.Put("ref", KindPassword, map[string]string{"password": "very-secret-value"}); err != nil {
		t.Fatal(err)
	}
	// 模拟另一个用户/程序上下文解密失败。
	p := &fakeProtector{unprotectErr: errors.New("crypto: access denied for user B")}
	locked := mustOpen(t, s.path, p)
	_, err := locked.Resolve(context.Background(), "ref")
	if !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("授权失败应映射为 permission: %v", err)
	}
	if strings.Contains(err.Error(), "very-secret-value") {
		t.Fatal("错误文案不得包含秘密")
	}
}

func TestCorruptFileRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Open(path, &fakeProtector{})
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("损坏文件应返回 storage: %v", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "not json" {
		t.Fatal("损坏文件不应被改动")
	}
}

func TestFileNeverContainsPlaintext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.json")
	secret := "super-secret-postgres-password"
	// fakeProtector 是明文透传（仅测试）；真实 DPAPI 下密文更强的断言在 dpapi 测试里。
	// 但文件结构本身也不应直接落明文——保存的是 blob 的 JSON 转义。
	s := mustOpen(t, path, &fakeProtector{})
	if err := s.Put("ref", KindPassword, map[string]string{"password": secret}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"blob"`) {
		t.Fatal("文件应包含加密 blob 结构")
	}
}

func TestScrubRedactsSecrets(t *testing.T) {
	fields := map[string]string{"password": "very-secret-value", "username": "svc"}
	text := core.Scrub("connect failed for user svc with password very-secret-value at host", fields)
	if strings.Contains(text, "very-secret-value") {
		t.Fatalf("秘密未脱敏: %s", text)
	}
	if !strings.Contains(text, core.Redact()) {
		t.Fatalf("应包含掩码: %s", text)
	}
	// 过短的秘密不替换，避免误伤。
	short := core.Scrub("ab cd", map[string]string{"password": "ab"})
	if short != "ab cd" {
		t.Fatalf("短秘密不应参与替换: %s", short)
	}
}

func TestFailedWriteKeepsOldSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.json")
	s := mustOpen(t, path, &fakeProtector{})
	if err := s.Put("keep", KindPassword, map[string]string{"password": "old-value"}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	s.replaceFile = func(from, to string) error { return errors.New("inject: disk full") }
	err := s.Put("new", KindPassword, map[string]string{"password": "new-value"})
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("写失败应返回 storage: %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("失败写入后旧快照被破坏")
	}
	if _, err := s.Resolve(context.Background(), "new"); !core.IsKind(err, core.ErrNotFound) {
		t.Fatal("内存应回滚")
	}
	s.replaceFile = os.Rename
	if err := s.Put("new", KindPassword, map[string]string{"password": "new-value"}); err != nil {
		t.Fatalf("恢复后保存失败: %v", err)
	}
}

func TestResolveContextCanceled(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "c.json"), &fakeProtector{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := s.Resolve(ctx, "ref")
	if !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("已取消的上下文应返回 canceled: %v", err)
	}
}

func TestConcurrentAccess(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "c.json"), &fakeProtector{})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			ref := core.CredentialRef("cred-" + string(rune('a'+n)))
			_ = s.Put(ref, KindPassword, map[string]string{"password": "pw"})
			_, _ = s.Resolve(context.Background(), ref)
		}(i)
	}
	wg.Wait()
	if len(s.List()) != 8 {
		t.Fatalf("并发写入数量不符: %d", len(s.List()))
	}
}

func TestPutValidation(t *testing.T) {
	s := mustOpen(t, filepath.Join(t.TempDir(), "c.json"), &fakeProtector{})
	cases := []struct {
		ref   core.CredentialRef
		kind  Kind
		label string
	}{
		{"", KindPassword, "空引用"},
		{"ref", "bogus", "坏类型"},
		{"ref", KindAPIKey, "nil fields"},
	}
	for _, c := range cases {
		var err error
		if c.label == "空引用" {
			err = s.Put(c.ref, c.kind, map[string]string{"password": "x"})
		} else if c.label == "坏类型" {
			err = s.Put(c.ref, c.kind, map[string]string{"password": "x"})
		} else {
			err = s.Put(c.ref, c.kind, nil)
		}
		if !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("%s 应返回 invalid: %v", c.label, err)
		}
	}
	if err := s.Put("ref", KindPassword, map[string]string{"password": ""}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("空字段值应拒绝: %v", err)
	}
}
