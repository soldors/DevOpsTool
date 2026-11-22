package httpsvc

// G57 · 桥接契约验收：凭据解析、冻结、提交、结果属性；
// 事件由唯一任务 ID 归属；早期取消与重复关闭可验证。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/credentials"
)

// resolverForBridge 是本地凭据解析器（伪受保护存储）。
type resolverForBridge struct {
	store *credentials.Store
}

func (r resolverForBridge) Resolve(ctx context.Context, ref core.CredentialRef) (core.Secrets, error) {
	return r.store.Resolve(ctx, ref)
}

func TestBridgeSendProtectedFlow(t *testing.T) {
	// 凭据存储（伪保护器，本地门禁不验证 DPAPI 本身）。
	creds, err := credentials.Open(t.TempDir()+"/credentials.json", bridgeProtector{})
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.Put("cred-bridge", credentials.KindUserPass, map[string]string{
		"username": "svc", "password": "bridge-pw-88",
	}); err != nil {
		t.Fatal(err)
	}

	var gotAuth, gotUser, gotPass string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotUser, gotPass, _ = r.BasicAuth()
		w.WriteHeader(200)
	}))
	defer srv.Close()

	var mu sync.Mutex
	var eventLog []core.Event
	events := core.NewDispatcher()
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		eventLog = append(eventLog, ev)
		mu.Unlock()
	})
	svc := NewService(events)
	defer svc.Close()
	bridge := NewBridge(svc, resolverForBridge{store: creds})

	frozen := apicfg.FrozenRequest{
		Method: apicfg.MethodGet, URL: srv.URL,
		AuthStyle: apicfg.AuthBasic, CredentialRef: "cred-bridge",
	}
	id, resp, err := bridge.SendProtected(context.Background(), "local-1", frozen, "cred-bridge", 0)
	if err != nil {
		t.Fatalf("桥接发送失败: %v", err)
	}
	// 结果属性：RequestID 唯一、状态、头、耗时。
	if id == "" || resp.StatusCode != 200 {
		t.Fatalf("结果属性异常: %s %d", id, resp.StatusCode)
	}
	if resp.Elapsed < 0 || resp.CompletedAt.IsZero() {
		t.Fatal("耗时/完成时间缺失")
	}
	if !strings.HasPrefix(gotAuth, "Basic ") || gotUser != "svc" || gotPass != "bridge-pw-88" {
		t.Fatalf("Basic 认证未生效: %q %q %q", gotAuth, gotUser, gotPass)
	}
	// 事件由唯一任务 ID 归属：恰一个终态。
	mu.Lock()
	terminalCount := 0
	for _, ev := range eventLog {
		if ev.ID == string(id) && isTerminalState(ev.State) {
			terminalCount++
		}
	}
	mu.Unlock()
	if terminalCount != 1 {
		t.Fatalf("终态数 %d ≠ 1", terminalCount)
	}
}

type bridgeProtector struct{}

func (bridgeProtector) Protect(plain []byte) ([]byte, error) {
	return append([]byte(nil), plain...), nil
}
func (bridgeProtector) Unprotect(blob []byte) ([]byte, error) {
	return append([]byte(nil), blob...), nil
}

func TestBridgeEarlyCancelAndMissingRef(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()

	creds, _ := credentials.Open(t.TempDir()+"/credentials.json", bridgeProtector{})
	if err := creds.Put("cred-slow", credentials.KindPassword, map[string]string{"password": "pw"}); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	svc := NewService(events)
	defer svc.Close()
	bridge := NewBridge(svc, resolverForBridge{store: creds})

	var mu sync.Mutex
	terminals := map[string]int{}
	var sendingIDs []string
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		if ev.State == "sending" {
			sendingIDs = append(sendingIDs, ev.ID)
		}
		if isTerminalState(ev.State) {
			terminals[ev.ID]++
		}
		mu.Unlock()
	})

	// 早期取消：ctx 在发送前已取消 → ErrCanceled 且零出站。
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	frozen := apicfg.FrozenRequest{
		Method: apicfg.MethodGet, URL: slow.URL,
		AuthStyle: apicfg.AuthBearer, CredentialRef: "cred-slow",
	}
	_, _, err := bridge.SendProtected(ctx, "local-early", frozen, "cred-slow", 0)
	if !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("早期取消应返回 canceled: %v", err)
	}

	// 缺失引用：not-found 且零出站（服务器无连接）。
	_, _, err = bridge.SendProtected(context.Background(), "local-missing", frozen, "cred-nope", 0)
	if !core.IsKind(err, core.ErrNotFound) {
		t.Fatalf("缺失引用应 not-found: %v", err)
	}

	// 字段缺失（password 空场景：apikey 凭据被用于 bearer）。
	if err := creds.Put("cred-key", credentials.KindAPIKey, map[string]string{"apiKey": "k"}); err != nil {
		t.Fatal(err)
	}
	_, _, err = bridge.SendProtected(context.Background(), "local-field", frozen, "cred-key", 0)
	if !core.IsKind(err, core.ErrInvalid) || !strings.Contains(err.(*core.Error).Message, "password") {
		t.Fatalf("字段缺失应 invalid: %v", err)
	}

	// 正常发送 + 立即取消：终态唯一。
	slowRunner := make(chan error, 1)
	go func() {
		_, _, sendErr := bridge.SendProtected(context.Background(), "local-slow", frozen, "cred-slow", 0)
		slowRunner <- sendErr
	}()
	time.Sleep(40 * time.Millisecond)
	// 经 sending 事件捕获 RequestID 并取消。
	mu.Lock()
	rid := ""
	if len(sendingIDs) > 0 {
		rid = sendingIDs[len(sendingIDs)-1]
	}
	mu.Unlock()
	if rid == "" {
		t.Fatal("未捕获 sending 事件")
	}
	svc.Cancel(rid)
	select {
	case sendErr := <-slowRunner:
		if !core.IsKind(sendErr, core.ErrCanceled) {
			t.Fatalf("应取消: %v", sendErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("取消未生效")
	}
	// 重复关闭：幂等，不产生双终态。
	svc.Close()
	svc.Close()
	mu.Lock()
	defer mu.Unlock()
	for id, count := range terminals {
		if count != 1 {
			t.Fatalf("ID %s 终态数 %d ≠ 1", id, count)
		}
	}
}

func TestBridgeDuplicateCloseAndRetry(t *testing.T) {
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer fast.Close()
	creds, _ := credentials.Open(t.TempDir()+"/credentials.json", bridgeProtector{})
	if err := creds.Put("cred-fast", credentials.KindPassword, map[string]string{"password": "pw"}); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	svc := NewService(events)
	bridge := NewBridge(svc, resolverForBridge{store: creds})
	frozen := apicfg.FrozenRequest{
		Method: apicfg.MethodGet, URL: fast.URL,
		AuthStyle: apicfg.AuthBearer, CredentialRef: "cred-fast",
	}
	// 正常一次。
	if _, _, err := bridge.SendProtected(context.Background(), "t1", frozen, "cred-fast", 0); err != nil {
		t.Fatal(err)
	}
	// 关闭后重试：ErrState（可判定，非 panic）。
	svc.Close()
	_, _, err := bridge.SendProtected(context.Background(), "t2", frozen, "cred-fast", 0)
	if !core.IsKind(err, core.ErrState) {
		t.Fatalf("关闭后应 ErrState: %v", err)
	}
}
