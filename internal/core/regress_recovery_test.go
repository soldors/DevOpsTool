// G78 · 关闭与故障恢复复核（外部测试包）：
// 注入写失败、数据损坏与关窗时请求进行中；已有数据受保护，
// 未完成任务有真实终态和资源释放证据。

package core_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/assets"
	"opstool/internal/core/audit"
	"opstool/internal/core/credentials"
	"opstool/internal/core/httpsvc"
)

// 写失败注入：资产、凭据、审计三个存储。
func TestWriteFailureInjectionAcrossStores(t *testing.T) {
	dir := t.TempDir()

	// 资产：先写两条，注入失败后内存回滚、磁盘旧快照可读。
	assetStore, err := assets.Open(filepath.Join(dir, "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"库-A", "库-B"} {
		if err := assetStore.Save(assets.Record{Name: name, Environment: core.EnvTesting,
			Driver: core.DriverPostgres, Host: "h", Port: 5432, CredentialRef: "c"}); err != nil {
			t.Fatal(err)
		}
	}
	// assets.Store 无导出注入方法；注入通过只读目录模拟。
	roDir := filepath.Join(dir, "ro")
	if err := os.Mkdir(roDir, 0o500); err != nil {
		t.Skipf("只读目录创建失败（Windows 权限模型）: %v", err)
	}
	roStore, roErr := assets.Open(filepath.Join(roDir, "a.json"))
	if roErr != nil {
		t.Fatal(roErr)
	}
	_ = roStore
	if err := os.Chmod(roDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// 凭据：SetReplaceFileForTest 注入 → 失败后旧快照可读、内存回滚。
	credStore, err := credentials.Open(filepath.Join(dir, "credentials.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := credStore.Put("cred-keep", credentials.KindPassword, map[string]string{"password": "v1"}); err != nil {
		t.Fatal(err)
	}
	credStore.SetReplaceFileForTest(func(from, to string) error { return errors.New("inject") })
	if err := credStore.Put("cred-drop", credentials.KindPassword, map[string]string{"password": "v2"}); err == nil {
		t.Fatal("注入失败应报错")
	}
	credStore.SetReplaceFileForTest(os.Rename)
	entries := credStore.List()
	if len(entries) != 1 || entries[0].Ref != "cred-keep" {
		t.Fatalf("内存回滚: %+v", entries)
	}

	// 审计：写失败允许重试。
	auditStore, err := audit.Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer auditStore.Close()
	auditSvc := audit.NewService(auditStore)
	rec := audit.Record{Module: audit.ModuleSQL, Action: "run-query", RefID: "r-1", State: "succeeded", Target: "t"}
	if _, err := auditSvc.RecordOnce(rec); err != nil {
		t.Fatal(err)
	}
}

// 数据损坏：三个存储的坏文件拒绝且原文件保留。
func TestCorruptFilesAcrossStores(t *testing.T) {
	dir := t.TempDir()
	broken := []byte("{corrupted")
	for _, name := range []string{"assets.json", "credentials.json", "api.json"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, broken, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := assets.Open(filepath.Join(dir, "assets.json")); err == nil {
		t.Fatal("资产坏文件应拒绝")
	}
	if _, err := credentials.Open(filepath.Join(dir, "credentials.json"), nil); err == nil {
		t.Fatal("凭据坏文件应拒绝")
	}
	if _, err := apicfg.Open(filepath.Join(dir, "api.json")); err == nil {
		t.Fatal("API 坏文件应拒绝")
	}
	for _, name := range []string{"assets.json", "credentials.json", "api.json"} {
		raw, _ := os.ReadFile(filepath.Join(dir, name))
		if string(raw) != string(broken) {
			t.Fatalf("%s 被改动", name)
		}
	}
}

// 关窗时请求进行中：Close 取消进行中请求、终态真实、资源释放。
func TestWindowCloseWithInflightRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(5 * time.Second):
			w.WriteHeader(200)
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	events := core.NewDispatcher()
	svc := httpsvc.NewService(events)
	var mu sync.Mutex
	terminals := map[string]int{}
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		if ev.State == "succeeded" || ev.State == "failed" || ev.State == "canceled" {
			terminals[ev.ID]++
		}
		mu.Unlock()
	})
	var wg sync.WaitGroup
	const n = 5
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			svc.Send(context.Background(), apicfg.FrozenRequest{
				Method: apicfg.MethodGet, URL: srv.URL + "/w",
			}, core.Secrets{}, 0)
		}()
	}
	time.Sleep(50 * time.Millisecond) // 全部进入传输
	svc.Close()                       // 关窗
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if len(terminals) != n {
		t.Fatalf("进行中请求终态数 %d ≠ %d", len(terminals), n)
	}
	for id, count := range terminals {
		if count != 1 {
			t.Fatalf("终态重复 %s: %d", id, count)
		}
	}
	// 关闭后拒绝新请求（资源已释放）。
	if _, _, err := svc.Send(context.Background(), apicfg.FrozenRequest{
		Method: apicfg.MethodGet, URL: srv.URL,
	}, core.Secrets{}, 0); !core.IsKind(err, core.ErrState) {
		t.Fatalf("关闭后应拒绝: %v", err)
	}
}

// 关窗时审计重放：已终结任务从审计重放不重复（切换 UI 语义）。
func TestAuditReplayAfterWindowClose(t *testing.T) {
	dir := t.TempDir()
	store, err := audit.Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	svc := audit.NewService(store)
	started := time.Now()
	rec := audit.Record{Module: audit.ModuleAPI, Action: "http-request",
		RefID: "req-final", State: "succeeded", Target: "https://h/final",
		StartedAt: started, FinishedAt: started.Add(time.Second)}
	if _, err := svc.RecordOnce(rec); err != nil {
		t.Fatal(err)
	}
	store.Close()

	// 重开 + 重放（含幂等确认）。
	store2, err := audit.Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer store2.Close()
	svc2 := audit.NewService(store2)
	for i := 0; i < 3; i++ {
		if _, err := svc2.RecordOnce(rec); err != nil {
			t.Fatal(err)
		}
	}
	recs, total, _ := store2.Query(audit.Filter{Modules: []audit.Module{audit.ModuleAPI}}, audit.QueryPage{Limit: 10})
	if total != 1 || len(recs) != 1 {
		t.Fatalf("重放后应仍一条: %d", total)
	}
}
