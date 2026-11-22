package apicfg

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"opstool/internal/core"
)

// G23 · 受保护环境变量：明文拒绝、迁移路径、读取不回填、新文件无明文。

// v1 旧配置：受保护变量携带明文值。
const legacyWithPlaintext = `{"version":1,"collections":[],"environments":[{"id":"env-1","name":"生产","variables":[{"key":"host","value":"api.example.com"},{"key":"token","value":"legacy-plaintext-token-987","secret":true}]}],"requests":[]}`

// protectedStore 是伪受保护存储（内存映射，模拟 credentials.Store.Put）。
type protectedStore struct {
	mu      sync.Mutex
	entries map[core.CredentialRef]map[string]string
	failAt  int // 第 n 次调用注入失败（1 基；0 = 不失败）
	calls   int
}

func (p *protectedStore) Put(ref core.CredentialRef, key, value string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if p.failAt > 0 && p.calls == p.failAt {
		return errors.New("inject: dpapi unavailable")
	}
	if p.entries == nil {
		p.entries = map[core.CredentialRef]map[string]string{}
	}
	p.entries[ref] = map[string]string{"value": value, "key": key}
	return nil
}

func (p *protectedStore) Resolve(ref core.CredentialRef) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fields, ok := p.entries[ref]
	if !ok {
		return "", false
	}
	v, ok := fields["value"]
	return v, ok
}

func TestLegacyPlaintextQuarantinedAndMigrated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	if err := os.WriteFile(path, []byte(legacyWithPlaintext), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("v1 配置应可重开: %v", err)
	}
	// 读取不回填秘密。
	env, ok := s.GetEnvironment("env-1")
	if !ok {
		t.Fatal("环境缺失")
	}
	if v, _ := env.Value("token"); v != "" {
		t.Fatalf("读取不应回填明文: %q", v)
	}
	// 迁移清单可见（仅供迁移）。
	pending := s.PendingLegacySecrets()
	if len(pending) != 1 || pending[0].Value != "legacy-plaintext-token-987" {
		t.Fatalf("迁移清单错误: %+v", pending)
	}
	// 迁移：伪凭据存储。
	ps := &protectedStore{}
	n, err := s.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		return ps.Put(ref, key, value)
	})
	if err != nil || n != 1 {
		t.Fatalf("迁移失败: %d %v", n, err)
	}
	// 新文件无明文。
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "legacy-plaintext-token-987") {
		t.Fatal("迁移后文件仍含明文")
	}
	if !strings.Contains(string(raw), `"credentialRef": "apivar:env-1:token"`) {
		t.Fatalf("变量应改为凭据引用: %s", raw)
	}
	// 引用可解析出原值。
	value, ok := ps.Resolve("apivar:env-1:token")
	if !ok || value != "legacy-plaintext-token-987" {
		t.Fatalf("伪凭据解析失败: %q", value)
	}
	// 读取不回填、清单清空。
	env2, _ := s.GetEnvironment("env-1")
	if v, _ := env2.Value("token"); v != "" || env2.Variables[1].CredentialRef == "" {
		t.Fatalf("迁移后变量形态错误: %+v", env2.Variables[1])
	}
	if len(s.PendingLegacySecrets()) != 0 {
		t.Fatal("迁移后清单应清空")
	}
}

func TestMigrationFailureKeepsOriginal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	if err := os.WriteFile(path, []byte(legacyWithPlaintext), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	// 注入凭据写入失败。
	ps := &protectedStore{failAt: 1}
	_, err = s.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		return ps.Put(ref, key, value)
	})
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("迁移失败应返回 storage: %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("迁移失败后原件被改动")
	}
	// 原件仍可重开（可恢复）。
	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("原件应可重开: %v", err)
	}
	if len(reopened.PendingLegacySecrets()) != 1 {
		t.Fatal("重开后仍应列出待迁移项")
	}
	// 重试（不失败）成功。
	ps2 := &protectedStore{}
	n, err := reopened.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		return ps2.Put(ref, key, value)
	})
	if err != nil || n != 1 {
		t.Fatalf("重试迁移失败: %d %v", n, err)
	}
}

func TestFreezeRejectsUnresolvedSecretVars(t *testing.T) {
	// FreezeRequest（旧签名）遇到受保护变量必须明确拒绝。
	env := &Environment{ID: "env-1", Name: "生产", Variables: []Variable{
		{Key: "host", Value: "api.example.com"},
		{Key: "token", Secret: true, CredentialRef: "cred-token-1"},
	}}
	_, err := FreezeRequest(Request{Method: MethodGet, URL: "https://{{host}}/{{token}}"}, env)
	if !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("未解析的受保护变量应拒绝: %v", err)
	}
	if !strings.Contains(err.(*core.Error).Message, "token") {
		t.Fatalf("应指明变量名: %s", err.(*core.Error).Message)
	}
}

func TestFreezeRequestSecretsSubstitutesWithoutLeaking(t *testing.T) {
	env := &Environment{ID: "env-1", Name: "生产", Variables: []Variable{
		{Key: "host", Value: "api.example.com"},
		{Key: "token", Secret: true, CredentialRef: "cred-token-1"},
		{Key: "trace", Value: "tr-9"},
	}}
	refs := SecretVariableRefs(env)
	if len(refs) != 1 || refs[0].CredentialRef != "cred-token-1" {
		t.Fatalf("引用列表错误: %+v", refs)
	}
	// 调用方经凭据服务解析（伪值）。
	fakeResolved := "fake-secret-value-abc123"
	frozen, err := FreezeRequestSecrets(
		Request{Method: MethodGet, URL: "https://{{host}}/p?token={{token}}&t={{trace}}",
			Headers: []Header{{Key: "Authorization", Value: "Bearer {{token}}", Secret: true}}},
		env, map[string]string{"token": fakeResolved})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(frozen.URL, "token=fake-secret-value-abc123") {
		t.Fatalf("受保护值未替换: %s", frozen.URL)
	}
	if frozen.Headers[0].Value != "Bearer fake-secret-value-abc123" {
		t.Fatalf("头未替换: %+v", frozen.Headers[0])
	}
	// 错误不泄漏秘密值：缺失变量名而非值。
	_, err = FreezeRequestSecrets(
		Request{Method: MethodGet, URL: "https://{{host}}/{{missing}}"},
		env, map[string]string{"token": fakeResolved})
	if err == nil {
		t.Fatal("缺失变量应报错")
	}
	if strings.Contains(err.Error(), fakeResolved) {
		t.Fatal("错误不得包含已解析的秘密值")
	}
	if !strings.Contains(err.Error(), "missing") {
		t.Fatalf("应报变量名: %s", err.Error())
	}
}

func TestSecretRefsRequireCredentialStoreRoundTrip(t *testing.T) {
	// 引用 → 伪凭据存储 → 值 的完整链路（伪凭据）。
	dir := t.TempDir()
	path := filepath.Join(dir, "api.json")
	s := mustOpen(t, path)
	if err := s.SaveEnvironment(Environment{Name: "E", Variables: []Variable{
		{Key: "apiKey", Secret: true, CredentialRef: "cred-apikey-42"},
	}}); err != nil {
		t.Fatal(err)
	}
	env, _ := s.GetEnvironment(s.ListEnvironments()[0].ID)
	refs := SecretVariableRefs(&env)
	if len(refs) != 1 {
		t.Fatalf("引用缺失: %+v", refs)
	}
	ps := &protectedStore{}
	if err := ps.Put(refs[0].CredentialRef, refs[0].Key, "fake-api-key-value"); err != nil {
		t.Fatal(err)
	}
	v, ok := ps.Resolve(refs[0].CredentialRef)
	if !ok || v != "fake-api-key-value" {
		t.Fatalf("链路失败: %q", v)
	}
	// 新文件无明文。
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "fake-api-key-value") {
		t.Fatal("新配置文件包含明文秘密")
	}
}
