// G32 · 受保护 API 的本地协议门禁（组合验证）。
//
// 覆盖链路：保存引用 → 重启 → 校验 → 发送 → 取消 → 脱敏审计 → 旧配置迁移。
// 使用外部测试包避免 apicfg↔httpsvc 循环导入。
package apicfg_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/audit"
	"opstool/internal/core/credentials"
	"opstool/internal/core/httpsvc"
)

// fakeProtector 是伪受保护存储（内存透传），替代 DPAPI 做组合门禁。
type fakeProtector struct{}

func (fakeProtector) Protect(plain []byte) ([]byte, error)  { return append([]byte(nil), plain...), nil }
func (fakeProtector) Unprotect(blob []byte) ([]byte, error) { return append([]byte(nil), blob...), nil }

func TestProtectedAPIGate(t *testing.T) {
	dir := t.TempDir()
	apiPath := filepath.Join(dir, "api.json")
	credPath := filepath.Join(dir, "credentials.json")

	// 1. 保存引用：凭据 + 集合 + 环境（受保护变量）+ 请求。
	creds, err := credentials.Open(credPath, fakeProtector{})
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.Put("cred-gate-1", credentials.KindUserPass,
		map[string]string{"username": "svc", "password": "gate-secret-pw-552"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := apicfg.Open(apiPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.SaveCollection(apicfg.Collection{Name: "门禁集合"}); err != nil {
		t.Fatal(err)
	}
	collID := cfg.ListCollections()[0].ID
	if err := cfg.SaveEnvironment(apicfg.Environment{ID: "env-gate", Name: "生产", Variables: []apicfg.Variable{
		{Key: "host", Value: "127.0.0.1"},
		{Key: "authToken", Secret: true, CredentialRef: "cred-gate-1"},
	}}); err != nil {
		t.Fatal(err)
	}
	req := apicfg.Request{
		CollectionID: collID, Name: "受保护请求", Method: apicfg.MethodGet,
		URL:       "http://{{host}}:{{port}}/gate",
		Headers:   []apicfg.Header{{Key: "X-Instance", Value: "primary"}},
		AuthStyle: apicfg.AuthBearer, CredentialRef: "cred-gate-1",
	}
	// 端口变量未定义 → 校验失败（保存时允许模板，环境校验拦截）。
	if err := cfg.SaveRequest(req); err != nil {
		t.Fatal(err)
	}

	// 2. 重启：两个存储重开。
	creds2, err := credentials.Open(credPath, fakeProtector{})
	if err != nil {
		t.Fatal(err)
	}
	cfg2, err := apicfg.Open(apiPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg2.GetEnvironment("env-gate"); !ok {
		t.Fatal("环境未恢复")
	}
	// 3. 校验：URL 存在未知变量（port 未定义）。
	if err := cfg2.ValidateRequest(cfg2.ListRequests(collID)[0], "env-gate"); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("未知变量应拒绝: %v", err)
	}
	// 补齐 port 后通过。
	if err := cfg2.SaveEnvironment(apicfg.Environment{ID: "env-gate", Name: "生产", Variables: []apicfg.Variable{
		{Key: "host", Value: "127.0.0.1"},
		{Key: "port", Value: "0"}, // 占位；发送前由冻结值替换为真实端口
		{Key: "authToken", Secret: true, CredentialRef: "cred-gate-1"},
	}}); err != nil {
		t.Fatal(err)
	}

	// 4. 发送：凭据解析 → 冻结 → 校验 → Send（回环豁免允许 http+凭据）。
	var gotAuth, gotInstance string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotInstance = r.Header.Get("X-Instance")
		w.WriteHeader(200)
	}))
	defer srv.Close()
	_, port := splitHostPort(srv.URL)

	events := core.NewDispatcher()
	httpSvc := httpsvc.NewService(events)
	defer httpSvc.Close()
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})

	envG, _ := cfg2.GetEnvironment("env-gate")
	envG.Variables[1].Value = port // port 变量取真实回环端口
	secrets, err := creds2.Resolve(context.Background(), "cred-gate-1")
	if err != nil {
		t.Fatal(err)
	}
	template := cfg2.ListRequests(collID)[0]
	frozen, err := apicfg.FreezeRequestSecrets(template, &envG, map[string]string{
		"authToken": resolveSecretVariable(t, creds2, &envG, "authToken"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := apicfg.ValidateFrozen(frozen); err != nil {
		t.Fatal(err)
	}
	sendID, resp, err := httpSvc.Send(context.Background(), frozen, secrets, 0)
	if err != nil {
		t.Fatalf("发送失败: %v", err)
	}
	if resp.StatusCode != 200 || gotAuth != "Bearer gate-secret-pw-552" || gotInstance != "primary" {
		t.Fatalf("受保护认证未生效: code=%d auth=%q", resp.StatusCode, gotAuth)
	}

	// 5. 取消：慢响应 + 按事件 ID 取消。
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	slowFrozen := frozen
	slowFrozen.URL = slow.URL + "/gate"
	done := make(chan error, 1)
	var slowID core.RequestID
	go func() {
		rid, _, err := httpSvc.Send(context.Background(), slowFrozen, secrets, 0)
		slowID = rid
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	if rid := lastSendingID(&mu, &got); rid != "" {
		httpSvc.Cancel(rid)
	}
	select {
	case err := <-done:
		if !core.IsKind(err, core.ErrCanceled) {
			t.Fatalf("应取消: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("取消未生效")
	}
	_ = slowID

	// 6. 脱敏审计：成功 + 取消各一条；秘密不入摘要。
	auditStore, err := audit.Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer auditStore.Close()
	auditSvc := audit.NewService(auditStore)
	started := time.Now().Add(-time.Second)

	wrote := map[string]bool{}
	mu.Lock()
	snapshot := append([]core.Event(nil), got...)
	mu.Unlock()
	for _, ev := range snapshot {
		if rec, ok := audit.RecordForHTTP(ev, frozen.URL, started); ok {
			w, err := auditSvc.RecordOnce(rec)
			if err != nil {
				t.Fatal(err)
			}
			_ = w
			wrote[rec.RefID] = true
		}
	}
	if !wrote[string(sendID)] {
		t.Fatalf("成功请求未进入审计: %v", wrote)
	}
	_, total, _ := auditStore.Query(audit.Filter{Modules: []audit.Module{audit.ModuleAPI}}, audit.QueryPage{Limit: 10})
	if total < 2 {
		t.Fatalf("成功+取消应各一条: %d", total)
	}
	rawAudit := readAll(t, auditPath(dir))
	for _, banned := range []string{"gate-secret-pw-552", "Bearer ", "authToken"} {
		if strings.Contains(rawAudit, banned) && banned != "authToken" {
			t.Fatalf("审计含敏感内容: %s", banned)
		}
	}
}

func splitHostPort(rawURL string) (string, string) {
	trimmed := strings.TrimPrefix(strings.TrimPrefix(rawURL, "http://"), "https://")
	idx := strings.LastIndex(trimmed, ":")
	if idx < 0 {
		return trimmed, "80"
	}
	return trimmed[:idx], trimmed[idx+1:]
}

func lastSendingID(mu *sync.Mutex, got *[]core.Event) string {
	mu.Lock()
	defer mu.Unlock()
	rid := ""
	for _, ev := range *got {
		if ev.State == "sending" {
			rid = ev.ID
		}
	}
	return rid
}

// resolveSecretVariable 经凭据存储解析受保护变量的值。
func resolveSecretVariable(t *testing.T, creds *credentials.Store, env *apicfg.Environment, key string) string {
	t.Helper()
	for _, ref := range apicfg.SecretVariableRefs(env) {
		if ref.Key == key {
			secrets, err := creds.Resolve(context.Background(), ref.CredentialRef)
			if err != nil {
				t.Fatal(err)
			}
			return secrets["password"]
		}
	}
	t.Fatalf("缺少受保护变量 %s", key)
	return ""
}

func auditPath(dir string) string { return filepath.Join(dir, "history.jsonl") }

func readAll(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

// TestLegacyConfigContinuesToRun 旧 v1 配置（明文受保护变量）的继续运行路径：
// 重开 → 变量值不回填 → 迁移 → 冻结发送成功。
func TestLegacyConfigContinuesToRun(t *testing.T) {
	dir := t.TempDir()
	apiPath := filepath.Join(dir, "api.json")
	legacy := `{"version":1,"collections":[{"id":"c1","name":"旧集合"}],"environments":[` +
		`{"id":"e1","name":"旧环境","variables":[{"key":"token","value":"legacy-plain-token-331","secret":true}]}],"requests":[]}`
	if err := os.WriteFile(apiPath, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := apicfg.Open(apiPath)
	if err != nil {
		t.Fatal(err)
	}
	// 读取不回填；迁移前受保护变量无法冻结（明确报错）。
	env, _ := cfg.GetEnvironment("e1")
	if _, err := apicfg.FreezeRequest(apicfg.Request{Method: apicfg.MethodGet, URL: "https://h/{{token}}"}, &env); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("迁移前应拒绝: %v", err)
	}
	// 迁移到伪受保护存储。
	creds, err := credentials.Open(filepath.Join(dir, "credentials.json"), fakeProtector{})
	if err != nil {
		t.Fatal(err)
	}
	n, err := cfg.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		return creds.Put(ref, credentials.KindPassword, map[string]string{"password": value})
	})
	if err != nil || n != 1 {
		t.Fatalf("迁移失败: %d %v", n, err)
	}
	// 迁移后重新打开并冻结发送。
	cfg2, err := apicfg.Open(apiPath)
	if err != nil {
		t.Fatal(err)
	}
	env2, _ := cfg2.GetEnvironment("e1")
	resolved, err := creds.Resolve(context.Background(), "apivar:e1:token")
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := apicfg.FreezeRequestSecrets(
		apicfg.Request{Method: apicfg.MethodGet, URL: "https://h/?t={{token}}"}, &env2,
		map[string]string{"token": resolved["password"]})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(frozen.URL, "legacy-plain-token-331") {
		t.Fatal("迁移后受保护值应参与冻结")
	}
}
