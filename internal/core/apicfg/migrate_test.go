package apicfg

// G53 · 旧配置秘密迁移的回滚、重入与兼容重开。

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"opstool/internal/core"
)

// threeSecretsEnv 是含 3 个 v1 明文受保护变量的旧配置（另有合法匿名集合）。
const threeSecrets = `{"version":1,"collections":[{"id":"c1","name":"匿名集合"}],"environments":[` +
	`{"id":"env-1","name":"生产","variables":[` +
	`{"key":"k1","value":"legacy-secret-one","secret":true},` +
	`{"key":"k2","value":"legacy-secret-two","secret":true},` +
	`{"key":"k3","value":"legacy-secret-three","secret":true}]}],` +
	`"requests":[{"id":"r1","collectionId":"c1","name":"匿名请求","method":"GET","url":"https://example.com/health"}]}`

// countingStore 记录写入并支持第 N 次失败注入。
type countingStore struct {
	mu      sync.Mutex
	entries map[core.CredentialRef]string
	failAt  int
	calls   int
}

func (p *countingStore) put(ref core.CredentialRef, key, value string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if p.failAt > 0 && p.calls == p.failAt {
		return errors.New("inject: protect failed")
	}
	if p.entries == nil {
		p.entries = map[core.CredentialRef]string{}
	}
	p.entries[ref] = value
	return nil
}

func openLegacy(t *testing.T, dir string) *Store {
	t.Helper()
	path := filepath.Join(dir, "api.json")
	if err := os.WriteFile(path, []byte(threeSecrets), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("v1 配置应可重开: %v", err)
	}
	return s
}

func TestMigrationProtectFailureRollbackAndRetry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "api.json")
	s := openLegacy(t, dir)
	before, _ := os.ReadFile(path)

	// 保护失败在第 2 条：文件保持原样，已有配置仍可读。
	ps := &countingStore{failAt: 2}
	_, err := s.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		return ps.put(ref, key, value)
	})
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("保护失败应 storage: %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("保护失败后文件被改动")
	}
	// 迁移期间已有合法配置仍可恢复：匿名请求可继续冻结使用。
	if _, ok := s.GetRequest("r1"); !ok {
		t.Fatal("迁移失败期间已有配置丢失")
	}
	frozen, err := FreezeRequest(Request{Method: MethodGet, URL: "https://example.com/health"}, nil)
	if err != nil {
		t.Fatalf("匿名配置在迁移失败期间应可用: %v", err)
	}
	if frozen.URL != "https://example.com/health" {
		t.Fatal("匿名冻结异常")
	}
	// 重试（不再失败）：全部迁移成功。
	n, err := s.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		return ps.put(ref, key, value)
	})
	if err != nil || n != 3 {
		t.Fatalf("重试迁移失败: %d %v", n, err)
	}
	raw, _ := os.ReadFile(path)
	for _, banned := range []string{"legacy-secret-one", "legacy-secret-two", "legacy-secret-three"} {
		if strings.Contains(string(raw), banned) {
			t.Fatalf("重试后文件仍含明文 %q", banned)
		}
	}
}

func TestMigrationReplaceFailureKeptOriginal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "api.json")
	s := openLegacy(t, dir)
	before, _ := os.ReadFile(path)

	ps := &countingStore{}
	// 凭据写入全部成功，但配置文件替换失败。
	s.replaceFile = func(from, to string) error { return errors.New("inject: rename denied") }
	_, err := s.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		return ps.put(ref, key, value)
	})
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("替换失败应 storage: %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("替换失败后文件被改动")
	}
	// 凭据已写入（幂等重试覆盖同引用）；再次迁移成功。
	s.replaceFile = os.Rename
	n, err := s.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		return ps.put(ref, key, value)
	})
	if err != nil || n != 3 {
		t.Fatalf("重入迁移失败: %d %v", n, err)
	}
	if len(ps.entries) != 3 {
		t.Fatalf("引用应幂等覆盖为 3 条: %d", len(ps.entries))
	}
}

func TestMigrationReentrantConcurrent(t *testing.T) {
	dir := t.TempDir()
	s := openLegacy(t, dir)
	ps := &countingStore{}
	migrate := func(ref core.CredentialRef, key, value string) error {
		return ps.put(ref, key, value)
	}
	// 并发重入：互斥保证只有一方真正迁移；另一方返回 0 条。
	var wg sync.WaitGroup
	var total int
	var mu sync.Mutex
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := s.MigrateLegacySecrets(migrate)
			if err != nil {
				t.Errorf("并发迁移失败: %v", err)
				return
			}
			mu.Lock()
			total += n
			mu.Unlock()
		}()
	}
	wg.Wait()
	if total != 3 {
		t.Fatalf("并发重入合计应迁移 3 条: %d", total)
	}
	if len(ps.entries) != 3 {
		t.Fatalf("凭据引用数: %d", len(ps.entries))
	}
}

func TestV1V2AndAnonymousReopen(t *testing.T) {
	dir := t.TempDir()
	// v1（明文待迁移）。
	p1 := filepath.Join(dir, "v1.json")
	if err := os.WriteFile(p1, []byte(threeSecrets), 0o600); err != nil {
		t.Fatal(err)
	}
	s1, err := Open(p1)
	if err != nil {
		t.Fatalf("v1 应可重开: %v", err)
	}
	if len(s1.PendingLegacySecrets()) != 3 {
		t.Fatalf("v1 待迁移数: %d", len(s1.PendingLegacySecrets()))
	}
	// v2（已是引用）。
	p2 := filepath.Join(dir, "v2.json")
	v2 := `{"version":2,"collections":[],"environments":[{"id":"e","name":"E","variables":[{"key":"token","secret":true,"credentialRef":"cred-v2"}]}],"requests":[]}`
	if err := os.WriteFile(p2, []byte(v2), 0o600); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(p2)
	if err != nil {
		t.Fatalf("v2 应可重开: %v", err)
	}
	if len(s2.PendingLegacySecrets()) != 0 {
		t.Fatal("v2 不应有待迁移项")
	}
	// 旧合法匿名配置（v0 无 version + 无认证请求）。
	p0 := filepath.Join(dir, "v0.json")
	legacy := `{"collections":[{"id":"c","name":"旧匿名"}],"environments":[],"requests":[{"id":"r","collectionId":"c","name":"匿名","method":"GET","url":"https://old.example"}]}`
	if err := os.WriteFile(p0, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	s0, err := Open(p0)
	if err != nil {
		t.Fatalf("匿名旧配置应可重开: %v", err)
	}
	reqs := s0.ListRequests("c")
	if len(reqs) != 1 || reqs[0].Method != MethodGet {
		t.Fatalf("匿名请求未恢复: %+v", reqs)
	}
	// 匿名请求可冻结（无 Secret 变量、无凭据）。
	if _, err := FreezeRequest(reqs[0], nil); err != nil {
		t.Fatalf("匿名冻结失败: %v", err)
	}
}
