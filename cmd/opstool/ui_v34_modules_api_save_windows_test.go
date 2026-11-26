package main

// ui_v34_modules_api_save_windows_test.go · v34 G34-01 保存恢复 / 编辑路径 / 布局兼容
import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core/apicfg"
)

func glmStore(t *testing.T) (*apicfg.Store, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "api.json")
	s, err := apicfg.Open(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if err := s.SaveCollection(apicfg.Collection{ID: "c1", Name: "订单服务"}); err != nil {
		t.Fatalf("save collection: %v", err)
	}
	return s, path
}

func glmRequest(id, name, url string) apicfg.Request {
	return apicfg.Request{ID: id, CollectionID: "c1", Name: name, Method: apicfg.MethodGet, URL: url}
}

// G3871: 初次保存后独立读回同一请求。
func TestG3871FirstSave(t *testing.T) {
	s, path := glmStore(t)
	if err := s.SaveRequest(glmRequest("r1", "健康检查", "http://127.0.0.1:1/health")); err != nil {
		t.Fatalf("save: %v", err)
	}
	reopened, err := apicfg.Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	reqs := reopened.ListRequests("c1")
	if len(reqs) != 1 || reqs[0].ID != "r1" || reqs[0].URL == "" {
		t.Fatalf("readback=%+v", reqs)
	}
}

// G3872: 重复保存同一请求保持单条记录（幂等）。
func TestG3872RepeatClick(t *testing.T) {
	s, path := glmStore(t)
	req := glmRequest("r1", "健康检查", "http://127.0.0.1:1/health")
	for i := 0; i < 3; i++ {
		if err := s.SaveRequest(req); err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
	}
	reopened, _ := apicfg.Open(path)
	if got := len(reopened.ListRequests("c1")); got != 1 {
		t.Fatalf("rows=%d", got)
	}
}

// G3873: 目标占用（路径指向目录）时报错且不产生半成品。
func TestG3873TargetBusy(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "as-dir")
	if err := os.Mkdir(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := apicfg.Open(bad); err == nil {
		t.Fatalf("open on directory should fail")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") || strings.HasSuffix(e.Name(), ".part") {
			t.Fatalf("temp left: %s", e.Name())
		}
	}
}

// G3874: 原文件保护：只读目标导致写入失败且旧内容可读。
func TestG3874OriginalProtection(t *testing.T) {
	s, path := glmStore(t)
	if err := s.SaveRequest(glmRequest("r1", "健康检查", "http://127.0.0.1:1/health")); err != nil {
		t.Fatalf("save: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o444); err != nil {
		t.Skipf("chmod unsupported: %v", err)
	}
	err = s.SaveRequest(glmRequest("r2", "新增", "http://127.0.0.1:1/x"))
	if err == nil {
		t.Fatalf("save on read-only target should fail")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("old file unreadable: %v", err)
	}
	if string(before) != string(after) {
		t.Fatalf("old content changed on failed write")
	}
}

// G3875: 释放只读后重试成功。
func TestG3875RetryAfterRelease(t *testing.T) {
	s, path := glmStore(t)
	req := glmRequest("r1", "健康检查", "http://127.0.0.1:1/health")
	if err := s.SaveRequest(req); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o444); err != nil {
		t.Skipf("chmod unsupported: %v", err)
	}
	if err := s.SaveRequest(glmRequest("r2", "新增", "http://127.0.0.1:1/x")); err == nil {
		t.Fatalf("expected failure while read-only")
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatalf("chmod back: %v", err)
	}
	if err := s.SaveRequest(glmRequest("r2", "新增", "http://127.0.0.1:1/x")); err != nil {
		t.Fatalf("retry: %v", err)
	}
	reopened, _ := apicfg.Open(path)
	if got := len(reopened.ListRequests("c1")); got != 2 {
		t.Fatalf("rows=%d", got)
	}
}

// G3876: 重复参数（同名查询参数）经磁盘往返保持两条。
func TestG3876DuplicateParams(t *testing.T) {
	s, path := glmStore(t)
	req := glmRequest("r1", "重复参数", "http://127.0.0.1:1/a?x=1&x=2")
	if err := s.SaveRequest(req); err != nil {
		t.Fatal(err)
	}
	reopened, _ := apicfg.Open(path)
	got := reopened.ListRequests("c1")[0].URL
	if got != req.URL {
		t.Fatalf("url=%q want %q", got, req.URL)
	}
}

// G3877: 非 ASCII URL 经磁盘往返保持原样。
func TestG3877NonASCIIURL(t *testing.T) {
	s, path := glmStore(t)
	req := glmRequest("r1", "中文", "http://127.0.0.1:1/订单/查询?名称=甲")
	if err := s.SaveRequest(req); err != nil {
		t.Fatal(err)
	}
	reopened, _ := apicfg.Open(path)
	if got := reopened.ListRequests("c1")[0].URL; got != req.URL {
		t.Fatalf("url=%q", got)
	}
}

// G3878: 请求头顺序经磁盘往返保持。
func TestG3878HeaderOrder(t *testing.T) {
	s, path := glmStore(t)
	req := glmRequest("r1", "头顺序", "http://127.0.0.1:1/a")
	req.Headers = []apicfg.Header{{Key: "A", Value: "1"}, {Key: "B", Value: "2"}, {Key: "C", Value: "3"}}
	if err := s.SaveRequest(req); err != nil {
		t.Fatal(err)
	}
	reopened, _ := apicfg.Open(path)
	got := reopened.ListRequests("c1")[0].Headers
	if len(got) != 3 || got[0].Key != "A" || got[2].Key != "C" {
		t.Fatalf("headers=%+v", got)
	}
}

// G3879: 长正文经磁盘往返保持长度与内容。
func TestG3879LongBody(t *testing.T) {
	s, path := glmStore(t)
	body := strings.Repeat("长正文内容-0123456789", 500)
	req := glmRequest("r1", "长正文", "http://127.0.0.1:1/a")
	req.Body = body
	if err := s.SaveRequest(req); err != nil {
		t.Fatal(err)
	}
	reopened, _ := apicfg.Open(path)
	if got := reopened.ListRequests("c1")[0].Body; got != body {
		t.Fatalf("body len=%d want %d", len(got), len(body))
	}
}

// G3880: 空字段请求被校验拒绝，且原有文件保持可读（不产生半成品）。
func TestG3880EmptyFields(t *testing.T) {
	s, path := glmStore(t)
	if err := s.SaveRequest(glmRequest("r1", "正常", "http://127.0.0.1:1/ok")); err != nil {
		t.Fatalf("seed: %v", err)
	}
	req := glmRequest("r2", "空字段", "")
	req.Body = ""
	req.Headers = nil
	if err := s.SaveRequest(req); err == nil {
		t.Fatalf("empty URL should be rejected by validation")
	}
	reopened, err := apicfg.Open(path)
	if err != nil {
		t.Fatalf("file unreadable after rejection: %v", err)
	}
	if got := len(reopened.ListRequests("c1")); got != 1 {
		t.Fatalf("rows=%d want 1", got)
	}
}



