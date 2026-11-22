// G62 · 受保护 API 联合门禁（v3）：受保护存储 → 重开 → 验证 → 发送 → 审计 →
// 响应裁切 → 取消。外部测试包避免 apicfg↔httpsvc 循环导入。

package apicfg_test

import (
	"context"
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

type gateProtector62 struct{}

func (gateProtector62) Protect(plain []byte) ([]byte, error) {
	return append([]byte(nil), plain...), nil
}
func (gateProtector62) Unprotect(blob []byte) ([]byte, error) {
	return append([]byte(nil), blob...), nil
}

func TestProtectedAPIGateV3(t *testing.T) {
	dir := t.TempDir()

	// 1. 受保护存储：写入 userpass 凭据。
	creds, err := credentials.Open(filepath.Join(dir, "credentials.json"), gateProtector62{})
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.Put("cred-g62", credentials.KindUserPass, map[string]string{
		"username": "svc", "password": "g62-secret-pw",
	}); err != nil {
		t.Fatal(err)
	}

	// 2. 配置保存：环境（受保护变量）+ 请求（Bearer 认证）。
	cfg, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.SaveCollection(apicfg.Collection{Name: "G62 集合"}); err != nil {
		t.Fatal(err)
	}
	collID := cfg.ListCollections()[0].ID
	if err := cfg.SaveEnvironment(apicfg.Environment{ID: "env-g62", Name: "生产", Variables: []apicfg.Variable{
		{Key: "authToken", Secret: true, CredentialRef: "cred-g62"},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := cfg.SaveRequest(apicfg.Request{
		CollectionID: collID, Name: "受保护请求", Method: apicfg.MethodGet,
		URL: "https://{{host}}/gate", AuthStyle: apicfg.AuthBearer, CredentialRef: "cred-g62",
	}); err != nil {
		t.Fatal(err)
	}

	// 3. 重开：凭据引用与元数据恢复。
	creds2, err := credentials.Open(filepath.Join(dir, "credentials.json"), gateProtector62{})
	if err != nil {
		t.Fatal(err)
	}
	cfg2, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := creds2.ValidateRef("cred-g62", "bearer"); err != nil {
		t.Fatalf("重开后引用校验失败: %v", err)
	}

	// 4. 验证 + 冻结：TLS 回环服务作为目标（受保护凭据合法出站）。
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer g62-secret-pw" {
			http.Error(w, "unauthorized", 401)
			return
		}
		w.Write([]byte(strings.Repeat("G62 响应内容，", 500))) // 3.5KB 正文
	}))
	defer tlsSrv.Close()

	template := cfg2.ListRequests(collID)[0]
	template.URL = tlsSrv.URL + "/gate" // 本地门禁：目标指向回环 TLS 源
	events := core.NewDispatcher()
	svc := httpsvc.NewService(events)
	svc.SetTransportForTest(tlsSrv.Client().Transport)
	defer svc.Close()
	bridge := httpsvc.NewBridge(svc, creds2)

	var mu sync.Mutex
	var eventLog []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		eventLog = append(eventLog, ev)
		mu.Unlock()
	})
	started := time.Now()

	env, _ := cfg2.GetEnvironment("env-g62")
	frozen, err := apicfg.FreezeRequestSecrets(template, &env,
		map[string]string{"authToken": resolveVarForGate(t, creds2, "cred-g62")})
	if err != nil {
		t.Fatal(err)
	}
	if err := apicfg.ValidateFrozen(frozen); err != nil {
		t.Fatal(err)
	}
	const gateLimit = 4096
	_, resp, err := bridge.SendProtected(context.Background(), "local-g62", frozen, "cred-g62", gateLimit)
	if err != nil {
		t.Fatalf("受保护发送失败: %v", err)
	}
	if resp.StatusCode != 200 || len(resp.BodyPreview) != gateLimit {
		t.Fatalf("响应裁切: bytes=%d preview=%d", resp.BodyBytes, len(resp.BodyPreview))
	}
	if !resp.Truncated || resp.BodyBytes != gateLimit {
		t.Fatalf("应截断至上限: truncated=%v bytes=%d", resp.Truncated, resp.BodyBytes)
	}

	// 5. 审计：终态唯一 + 摘要脱敏。
	auditStore, err := audit.Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer auditStore.Close()
	auditSvc := audit.NewService(auditStore)

	mu.Lock()
	snapshot := append([]core.Event(nil), eventLog...)
	mu.Unlock()
	written := 0
	for _, ev := range snapshot {
		if rec, ok := audit.RecordForHTTP(ev, template.URL, started); ok {
			w, err := auditSvc.RecordOnce(rec)
			if err != nil {
				t.Fatal(err)
			}
			if w {
				written++
			}
		}
	}
	if written != 1 {
		t.Fatalf("终态应恰写一条审计: %d", written)
	}
	recs, total, _ := auditStore.Query(audit.Filter{Modules: []audit.Module{audit.ModuleAPI}}, audit.QueryPage{Limit: 10})
	if total != 1 || recs[0].State != "succeeded" || recs[0].Counts["bytes"] != int64(gateLimit) {
		t.Fatalf("审计记录错误: %d %+v", total, recs)
	}
	if strings.Contains(recs[0].Target, "g62-secret-pw") {
		t.Fatal("审计泄漏秘密")
	}

	// 6. 取消语义：慢目标 + 事件触发取消（经桥接）。
	slow := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(3 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	slowFrozen := frozen
	slowFrozen.URL = slow.URL + "/gate"
	// 取消语义一：context 取消（本地标识未返回即可用）。
	slowCtx, slowCancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, _, sendErr := bridge.SendProtected(slowCtx, "local-slow", slowFrozen, "cred-g62", 0)
		done <- sendErr
	}()
	time.Sleep(50 * time.Millisecond) // 进入传输
	slowCancel()
	select {
	case sendErr := <-done:
		if !core.IsKind(sendErr, core.ErrCanceled) {
			t.Fatalf("context 取消应生效: %v", sendErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("context 取消未生效")
	}

	// 7. 迁移证据：v1 明文配置经 MigrateLegacySecrets 可续跑。
	v1Path := filepath.Join(dir, "v1.json")
	if err := os.WriteFile(v1Path, []byte(`{"version":1,"collections":[],"environments":[{"id":"e1","name":"E","variables":[{"key":"t","value":"v1-plain-secret-9","secret":true}]}],"requests":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	legacyCfg, err := apicfg.Open(v1Path)
	if err != nil {
		t.Fatal(err)
	}
	n, err := legacyCfg.MigrateLegacySecrets(func(ref core.CredentialRef, key, value string) error {
		return creds2.Put(ref, credentials.KindPassword, map[string]string{"password": value})
	})
	if err != nil || n != 1 {
		t.Fatalf("迁移失败: %d %v", n, err)
	}
	rawV1, _ := os.ReadFile(v1Path)
	if strings.Contains(string(rawV1), "v1-plain-secret-9") {
		t.Fatal("迁移后 v1 文件含明文")
	}
}

func resolveVarForGate(t *testing.T, creds *credentials.Store, ref string) string {
	t.Helper()
	secrets, err := creds.Resolve(context.Background(), core.CredentialRef(ref))
	if err != nil {
		t.Fatal(err)
	}
	return secrets["password"]
}
