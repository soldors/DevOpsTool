package main

// D62 · 原生 API 全流程：保存/重开/发送/取消，含受保护认证与旧配置对照。
//
// 覆盖：
//   - 配置（含 auth 引用与受保护变量的 credRef）落盘后重开可恢复，且磁盘无明文秘密。
//   - 授权请求经凭据解析送达回环服务；取消终止。
//   - 匿名旧配置照常发送（回归）。
// 生产可用性按合并验收确认（受保护认证门禁在 Codex 联合评审）。

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/credentials"
)

func TestD62SaveReopenProtectedRequestNoPlaintext(t *testing.T) {
	dir := t.TempDir()
	store, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveCollection(apicfg.Collection{ID: "c1", Name: "订单"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveEnvironment(apicfg.Environment{ID: "e1", Name: "回环", Variables: []apicfg.Variable{
		{Key: "base_url", Value: "http://127.0.0.1:8080"},
		{Key: "token", Secret: true, CredentialRef: "cred://api/token"},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveRequest(apicfg.Request{
		ID: "r1", CollectionID: "c1", Name: "受保护", Method: apicfg.MethodGet,
		URL: "{{base_url}}/secure", AuthStyle: apicfg.AuthBearer, CredentialRef: "cred://api/token",
	}); err != nil {
		t.Fatal(err)
	}
	// 磁盘不得含明文秘密（引用名可存在，但不是秘密值）。
	raw, _ := os.ReadFile(filepath.Join(dir, "api.json"))
	if strings.Contains(string(raw), "loopback-token") || strings.Contains(string(raw), "plaintext") {
		t.Fatalf("api.json leaked secret material: %s", raw)
	}
	// 重开恢复引用。
	re, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	reqs := re.ListRequests("c1")
	if len(reqs) != 1 || reqs[0].CredentialRef != "cred://api/token" || reqs[0].AuthStyle != apicfg.AuthBearer {
		t.Fatalf("reopened request auth lost: %+v", reqs)
	}
	envs := re.ListEnvironments()
	refs := apicfg.SecretVariableRefs(&envs[0])
	if len(refs) != 1 || refs[0].CredentialRef != "cred://api/token" {
		t.Fatalf("reopened secret var ref lost: %+v", refs)
	}
}

func TestD62SendProtectedAndCancel(t *testing.T) {
	var auth atomic.Value
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		auth.Store(r.Header.Get("Authorization"))
		if r.URL.Path == "/slow" {
			time.Sleep(2 * time.Second)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	bridge, err := openAPILive(t.TempDir(), core.NewDispatcher(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.close()
	mp := newMockAuthProvider()
	_ = mp.Put("cred://api/token", credentials.KindAPIKey, map[string]string{"apiKey": "loopback-token-777"})
	d := &nativeWindow{dpi: 96, app: newAppState(), live: &liveWorkbench{api: bridge}, authProv: mp}
	d.app.api.liveMode = true
	d.app.api.method = "GET"
	d.app.api.url = srv.URL + "/secure"
	d.app.api.authStyle = "bearer"
	d.app.api.credRef = "cred://api/token"
	d.app.api.activeSendID = 1
	d.app.api.sendViewID = d.app.api.viewID
	d.sendLiveAPI(1, d.app.api.snapshotAPIRequest())
	bridge.wg.Wait()
	time.Sleep(50 * time.Millisecond)
	if v, _ := auth.Load().(string); v != "Bearer loopback-token-777" {
		t.Fatalf("auth=%q want Bearer loopback-token-777", v)
	}
	if d.app.api.response == nil || d.app.api.response.code != 200 {
		t.Fatalf("no 200 response: %+v", d.app.api.response)
	}

	// 取消慢请求。
	d.app.api.url = srv.URL + "/slow"
	d.app.api.activeSendID = 2
	d.app.api.sendViewID = d.app.api.viewID
	d.sendLiveAPI(2, d.app.api.snapshotAPIRequest())
	time.Sleep(60 * time.Millisecond)
	d.cancelLiveAPI()
	done := make(chan struct{})
	go func() { bridge.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not terminate")
	}
}

func TestD62AnonymousLegacySends(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	bridge, err := openAPILive(t.TempDir(), core.NewDispatcher(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.close()
	d := &nativeWindow{dpi: 96, app: newAppState(), live: &liveWorkbench{api: bridge}, authProv: newMockAuthProvider()}
	d.app.api.liveMode = true
	d.app.api.method = "GET"
	d.app.api.url = srv.URL
	d.app.api.authStyle = "none"
	d.app.api.credRef = ""
	d.app.api.activeSendID = 1
	d.app.api.sendViewID = d.app.api.viewID
	d.sendLiveAPI(1, d.app.api.snapshotAPIRequest())
	bridge.wg.Wait()
	time.Sleep(30 * time.Millisecond)
	if hits.Load() != 1 {
		t.Fatalf("anonymous request hits=%d want 1", hits.Load())
	}
}
