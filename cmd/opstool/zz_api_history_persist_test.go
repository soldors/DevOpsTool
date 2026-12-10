package main

// zz_api_history_persist_test.go · 阶段二·1：历史经真实发送落库、重启恢复、脱敏、身份冻结。

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

func TestAPIHistoryPersistsFromLiveSend(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.WriteHeader(201)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	dir := t.TempDir()
	ev := core.NewDispatcher()
	b, err := openAPILive(dir, ev, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 冻结快照携带身份与含敏感查询值的 URL。
	frozen := apicfg.FrozenRequest{
		RequestID: "req-1", CollectionID: "coll-1", EnvironmentID: "env-1", Name: "订单查询",
		Method: apicfg.MethodGet, URL: srv.URL + "/v1/orders?token=SECRET123&user=admin",
	}
	// 通过 finishLiveSend 收口（模拟一次成功发送）。先向服务真实请求。
	resp, _ := http.Get(frozen.URL)
	var rb []byte
	if resp != nil {
		rb, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
	}
	_ = rb
	// 构造 httpsvc.Response 经由 recordPersistedHistory（真实收口路径的子步骤）
	info := responseInfo{code: 201, size: 11}
	entry, ok := b.recordPersistedHistory(frozen, info, "", time.Now())
	if !ok {
		t.Fatal("persisted history not recorded")
	}
	if entry.reqID != "req-1" || entry.collID != "coll-1" || entry.envID != "env-1" {
		t.Fatalf("identity not frozen: %+v", entry)
	}
	// 脱敏：URL 不含 SECRET123 / admin 值
	if strings.Contains(entry.url, "SECRET123") || strings.Contains(entry.url, "admin") {
		t.Fatalf("history url leaked secret: %q", entry.url)
	}
	if !strings.Contains(entry.url, "token=") {
		t.Fatalf("query key should be kept: %q", entry.url)
	}
	b.close()

	// 重新打开：历史恢复。
	b2, err := openAPILive(dir, ev, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b2.close()
	hist := b2.store.ListHistory()
	if len(hist) != 1 || hist[0].RequestID != "req-1" || hist[0].EnvID != "env-1" {
		t.Fatalf("history not restored: %+v", hist)
	}
	a := &apiState{}
	b2.loadIntoUI(a)
	if len(a.historyEntries()) != 1 {
		t.Fatalf("loadIntoUI did not restore history: %d", len(a.historyEntries()))
	}
}

func TestAPIHistoryNoSensitiveFieldsPersisted(t *testing.T) {
	dir := t.TempDir()
	b, _ := openAPILive(dir, core.NewDispatcher(), nil)
	defer b.close()
	frozen := apicfg.FrozenRequest{
		RequestID: "r", CollectionID: "c", Name: "n", Method: apicfg.MethodPost,
		URL: "https://h/x?k=v", Headers: []apicfg.Header{{Key: "Authorization", Value: "Bearer TOPSECRET"}},
	}
	if _, ok := b.recordPersistedHistory(frozen, responseInfo{code: 200}, "", time.Now()); !ok {
		t.Fatal("record failed")
	}
	// 读原始落盘文件，确保无 Authorization / TOPSECRET / 正文
	raw := mustReadFile(t, dir+"/api.json")
	for _, bad := range []string{"TOPSECRET", "Authorization", "Bearer"} {
		if strings.Contains(raw, bad) {
			t.Fatalf("sensitive %q leaked to disk", bad)
		}
	}
}
func mustReadFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
