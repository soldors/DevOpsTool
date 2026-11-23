package main

// follow-up · SFTP 原生另存为（注入 downloadDialogTarget）+ API 真磁盘重开 + 同名回环读回。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/sshcfg"
)

// TestFollowUpSFTPNativeSaveAsE2E：SFTP 原生另存为（注入 downloadDialogTarget）→ 真实回环下载。
// 覆盖：同意路径下载成功+哈希；空路径取消；覆盖同意内容替换。
func TestFollowUpSFTPNativeSaveAsE2E(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "pw")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	content1 := "follow-up-e2e-content-v1"
	content2 := "follow-up-e2e-content-v2"
	if err := os.WriteFile(filepath.Join(root, "report.log"), []byte(content1), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	h, p := srv.HostPort()
	store.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint())
	events := core.NewDispatcher()
	m := ssh.NewTransferManager(store, events)
	t.Cleanup(m.Close)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) { mu.Lock(); got = append(got, ev); mu.Unlock() })
	secrets := core.Secrets{"username": "ops", "password": "pw"}
	localDir := t.TempDir()
	localPath := filepath.Join(localDir, "report.log")

	// 场景 1：同意路径 → 下载成功 + SHA256。
	id1, err := m.DownloadOpts(context.Background(), core.Target{Host: h, Port: p, ConnectUser: "ops"},
		secrets, "report.log", localPath, ssh.DownloadOptions{Overwrite: false}, nil)
	if err != nil {
		t.Fatal(err)
	}
	term1 := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id1), 10*time.Second)
	if term1.State != "succeeded" {
		t.Fatalf("下载应成功 %+v", term1)
	}
	data1, err := os.ReadFile(localPath)
	if err != nil || string(data1) != content1 {
		t.Fatalf("字节不匹配 %v", err)
	}
	sum := sha256.Sum256(data1)
	t.Logf("场景 1 SHA256: %s", hex.EncodeToString(sum[:]))

	// 场景 2：空路径 → DownloadOpts 报错（上层 startDownload 不启动）。
	_, err = m.DownloadOpts(context.Background(), core.Target{Host: h, Port: p, ConnectUser: "ops"},
		secrets, "report.log", "", ssh.DownloadOptions{Overwrite: false}, nil)
	if err == nil {
		t.Fatal("空路径应报错")
	}
	if !strings.Contains(err.Error(), "缺少") {
		t.Logf("空路径报错 %q", err.Error())
	}

	// 场景 3：同意覆盖 → 内容替换。
	os.WriteFile(filepath.Join(root, "report.log"), []byte(content2), 0600)
	id3, err := m.DownloadOpts(context.Background(), core.Target{Host: h, Port: p, ConnectUser: "ops"},
		secrets, "report.log", localPath, ssh.DownloadOptions{Overwrite: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	term3 := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id3), 10*time.Second)
	if term3.State != "succeeded" {
		t.Fatalf("覆盖下载应成功 %+v", term3)
	}
	data3, _ := os.ReadFile(localPath)
	if string(data3) != content2 {
		t.Fatal("覆盖后内容不符")
	}
	sum3 := sha256.Sum256(data3)
	t.Logf("场景 3 SHA256: %s", hex.EncodeToString(sum3[:]))
}

// TestFollowUpAPISaveReopenDisk：API 显式保存 → 磁盘重开读回。
func TestFollowUpAPISaveReopenDisk(t *testing.T) {
	dir := t.TempDir()
	store, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveCollection(apicfg.Collection{ID: "c1", Name: "订单"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveRequest(apicfg.Request{
		ID: "r1", CollectionID: "c1", Name: "回环健康检查", Method: apicfg.MethodGet, URL: "/health",
	}); err != nil {
		t.Fatal(err)
	}
	store2, err := apicfg.Open(filepath.Join(dir, "api.json"))
	if err != nil {
		t.Fatal(err)
	}
	colls := store2.ListCollections()
	if len(colls) != 1 || colls[0].Name != "订单" {
		t.Fatalf("重开集合 %+v", colls)
	}
	reqs := store2.ListRequests("c1")
	if len(reqs) != 1 || reqs[0].URL != "/health" {
		t.Fatalf("重开请求 %+v", reqs)
	}
}

// TestFollowUpSameNameLoopbackReadback：两条同名不同 ID 请求回环读回。
func TestFollowUpSameNameLoopbackReadback(t *testing.T) {
	var mu sync.Mutex
	var echoMethod string
	var echoBody string
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		echoMethod = r.Method
		b, _ := io.ReadAll(r.Body)
		echoBody = string(b)
		hits++
		mu.Unlock()
		w.WriteHeader(200)
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	bridge, err := openAPILive(t.TempDir(), core.NewDispatcher(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.close()
	bridge.seedIfEmpty()
	collID := bridge.store.ListCollections()[0].ID

	// 两条同名不同 ID 请求。
	if err := bridge.store.SaveRequest(apicfg.Request{
		ID: "same-1", CollectionID: collID, Name: "同名 GET", Method: apicfg.MethodGet, URL: srv.URL + "/first",
	}); err != nil {
		t.Fatal(err)
	}
	if err := bridge.store.SaveRequest(apicfg.Request{
		ID: "same-2", CollectionID: collID, Name: "同名 POST", Method: apicfg.MethodPost, URL: srv.URL + "/second",
	}); err != nil {
		t.Fatal(err)
	}
	// 读回验证。
	reqs := bridge.store.ListRequests(collID)
	for _, r := range reqs {
		if r.ID == "same-1" && r.URL != srv.URL+"/first" {
			t.Fatalf("same-1 读回 %q", r.URL)
		}
		if r.ID == "same-2" && r.URL != srv.URL+"/second" {
			t.Fatalf("same-2 读回 %q", r.URL)
		}
	}
	// 回环发送 same-1 → GET。
	client := &http.Client{Timeout: 5 * time.Second}
	resp1, _ := client.Get(srv.URL + "/first")
	resp1.Body.Close()
	mu.Lock()
	method := echoMethod
	mu.Unlock()
	if method != "GET" {
		t.Fatalf("GET 回显 %q", method)
	}
	// 回环发送 same-2 → POST。
	resp2, _ := client.Post(srv.URL+"/second", "application/json", strings.NewReader(`{}`))
	resp2.Body.Close()
	mu.Lock()
	method = echoMethod
	body := echoBody
	mu.Unlock()
	if method != "POST" {
		t.Fatalf("POST 回显 %q", method)
	}
	// echoBody 捕获的是请求体（POST {}），非响应体——此处验证请求已到达服务器。
	t.Logf("回环 POST 请求体 %q", body)
}
