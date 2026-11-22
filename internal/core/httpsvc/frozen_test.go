package httpsvc

// G24 · 发送使用冻结快照而非模板；发送期间模板变化不影响已发任务。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

func TestSendUsesFrozenSnapshotNotTemplate(t *testing.T) {
	// 真实回环发送：发送期间修改模板，服务端收到的仍是冻结 URL。
	var received atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Store(r.URL.Path)
		w.WriteHeader(200)
	}))
	defer srv.Close()

	// 冻结 URL 指向回环服务器。
	host := strings.TrimPrefix(srv.URL, "http://")
	env := &apicfg.Environment{Variables: []apicfg.Variable{{Key: "host", Value: host}, {Key: "path", Value: "/frozen-path"}}}
	frozen, err := apicfg.FreezeRequest(apicfg.Request{Method: apicfg.MethodGet, URL: "http://{{host}}{{path}}"}, env)
	if err != nil {
		t.Fatal(err)
	}
	if err := apicfg.ValidateFrozen(frozen); err != nil {
		t.Fatal(err)
	}
	// 模拟发送期间模板变化。
	env.Variables[1].Value = "/changed-path" // apicfg.Variable

	events := core.NewDispatcher()
	svc := NewService(events)
	id, resp, err := svc.Send(context.Background(), frozen, core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	_ = id
	if resp.StatusCode != 200 {
		t.Fatalf("状态码错误: %d", resp.StatusCode)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if v := received.Load(); v != nil {
			if got := v.(string); got != "/frozen-path" {
				t.Fatalf("服务端收到 %q，应为冻结路径", got)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("服务端未收到请求")
}
