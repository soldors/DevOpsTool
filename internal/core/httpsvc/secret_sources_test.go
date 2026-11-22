package httpsvc

// G54 · 区分公开模板、冻结请求、出站秘密；来源记录与不出站验证。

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
)

// 回显服务器：把路径、查询、头、正文全部回显进响应（最大化泄漏面）。
func echoServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := make([]byte, r.ContentLength)
		read, _ := r.Body.Read(body)
		w.Header().Set("X-Echo-Auth", r.Header.Get("Authorization"))
		w.Header().Set("X-Echo-Query", r.URL.RawQuery)
		w.WriteHeader(200)
		w.Write([]byte(r.URL.Path + "\n"))
		w.Write(body[:read])
	}))
}

func TestSecretUsageRecordedAndNeverLeaked(t *testing.T) {
	const (
		varSecret = "url-var-secret-value-311"
		authToken = "bearer-auth-secret-value-733"
	)

	srv := echoServer(t)
	defer srv.Close()

	// 冻结：同一受保护变量用于路径、查询、头、正文。
	env := &apicfg.Environment{ID: "e1", Name: "生产", Variables: []apicfg.Variable{
		{Key: "token", Secret: true, CredentialRef: "cred-token-1"},
	}}
	tpl := apicfg.Request{
		Method: apicfg.MethodPost,
		URL:    "https://h/p/{{token}}?q={{token}}",
		Headers: []apicfg.Header{
			{Key: "Authorization", Value: "Bearer {{token}}"},
			{Key: "X-Token", Value: "{{token}}"},
		},
		Body:      `{"auth": "{{token}}"}`,
		AuthStyle: apicfg.AuthBearer, CredentialRef: "cred-token-1",
	}
	frozen, err := apicfg.FreezeRequestSecrets(tpl, env, map[string]string{"token": varSecret})
	if err != nil {
		t.Fatal(err)
	}
	// 来源记录：4 个位置 + auth，全部无值。
	if len(frozen.SecretSources) < 4 {
		t.Fatalf("来源记录不足: %+v", frozen.SecretSources)
	}
	locations := map[apicfg.SecretLocation]int{}
	for _, src := range frozen.SecretSources {
		locations[src.Location]++
		if strings.Contains(string(src.Location)+src.Key+src.Name, varSecret) {
			t.Fatal("来源记录含秘密值")
		}
	}
	if locations[apicfg.LocURLPath] == 0 || locations[apicfg.LocURLQuery] == 0 ||
		locations[apicfg.LocHeader] == 0 || locations[apicfg.LocBody] == 0 {
		t.Fatalf("位置覆盖不足: %+v", frozen.SecretSources)
	}

	// 发送（覆盖回显面）：响应头/正文都会带回秘密值。
	events := core.NewDispatcher()
	s := NewService(events)
	defer s.Close()
	var mu sync.Mutex
	var got []core.Event
	var sendErr error
	var resp *Response
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	// 冻结 URL 指向 example.com —— 改写为回环地址仅用于本地回环验证；
	// 秘密值保持不变（仍出现在路径/查询/头/正文中）。
	loopURL := strings.Replace(frozen.URL, "https://h", srv.URL, 1)
	frozen.URL = loopURL
	authSecrets := core.Secrets{"password": authToken}
	var sendID core.RequestID
	sendID, resp, sendErr = s.Send(context.Background(), frozen, authSecrets, 0)
	if sendErr != nil {
		t.Fatalf("发送失败: %v", sendErr)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("状态码: %d", resp.StatusCode)
	}

	// 泄漏扫描：事件（含响应预览、头）、错误、审计目标与摘要。
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n >= 2 { // sending + succeeded
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	mu.Lock()
	snapshot := append([]core.Event(nil), got...)
	mu.Unlock()
	for _, ev := range snapshot {
		text := serializeForScan(ev)
		for _, secret := range []string{varSecret, authToken} {
			if strings.Contains(text, secret) {
				t.Fatalf("事件泄漏秘密（%s 状态）: %s", ev.State, secret)
			}
		}
	}
	_ = sendID
	_ = resp
}

func serializeForScan(ev core.Event) string {
	var b strings.Builder
	b.WriteString(ev.State + "|" + ev.ID)
	if ev.Err != nil {
		b.WriteString("|" + ev.Err.Message)
	}
	if payload, ok := ev.Payload.(*Response); ok {
		b.WriteString("|" + payload.BodyPreview)
		for _, h := range payload.Headers {
			b.WriteString("|" + h.Key + "=" + h.Value)
		}
	}
	return b.String()
}

func TestNoSecretsWrittenBackToPlainConfig(t *testing.T) {
	// 冻结后再保存模板：文件中不得出现已解析值。
	const varSecret = "writeback-secret-value-51"
	env := &apicfg.Environment{Variables: []apicfg.Variable{
		{Key: "token", Secret: true, CredentialRef: "cred-1"},
	}}
	tpl := apicfg.Request{Method: apicfg.MethodGet, URL: "https://h/{{token}}"}
	frozen, err := apicfg.FreezeRequestSecrets(tpl, env, map[string]string{"token": varSecret})
	if err != nil {
		t.Fatal(err)
	}
	_ = frozen
	// 保存模板（值应保持占位符而非秘密）。
	dir := t.TempDir()
	apiPath := filepath.Join(dir, "api.json")
	store, err := apicfg.Open(apiPath)
	if err != nil {
		t.Fatal(err)
	}
	tpl.Name = "模板"
	if err := store.SaveCollection(apicfg.Collection{Name: "C"}); err != nil {
		t.Fatal(err)
	}
	tpl.CollectionID = store.ListCollections()[0].ID
	if err := store.SaveRequest(tpl); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(apiPath)
	if strings.Contains(string(raw), varSecret) {
		t.Fatalf("模板保存回写了秘密值: %s", raw)
	}
	if !strings.Contains(string(raw), "{{token}}") {
		t.Fatalf("模板应保留占位符，实际文件: %s", raw)
	}
	// FreezeRequestSecrets 不修改模板与环境。
	if strings.Contains(tpl.URL, varSecret) {
		t.Fatal("冻结把秘密写回模板")
	}
}

func TestAuditTargetOmitsResolvedQuery(t *testing.T) {
	const varSecret = "query-secret-value-63"
	// 审计摘要：带秘密查询参数的 URL → 查询整体省略。
	summary := audit.SanitizeHTTPURL("https://h/p?token=" + varSecret)
	if strings.Contains(summary, varSecret) {
		t.Fatal("审计摘要泄漏查询秘密")
	}
	if !strings.Contains(summary, "(query-omitted)") {
		t.Fatalf("摘要应标记省略: %s", summary)
	}
	// 头/正文来源不进入审计目标（目标只含 scheme://host/path）。
	if strings.Contains(summary, "Bearer") {
		t.Fatal("摘要含认证头")
	}
}
