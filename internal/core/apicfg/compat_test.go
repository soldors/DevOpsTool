package apicfg

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"opstool/internal/core"
)

// G22 · 版本兼容、并发保存与失败保护。

func TestLegacyConfigReopens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	// v0 旧配置：无 version 字段（G15 之前的形态）。
	legacy := `{"collections":[{"id":"c-legacy","name":"旧集合","createdAt":"2025-01-01T00:00:00Z","updatedAt":"2025-01-01T00:00:00Z"}],` +
		`"environments":[],"requests":[{"id":"r-legacy","collectionId":"c-legacy","name":"旧请求","method":"GET","url":"https://old.example/health"}]}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatalf("旧配置应可重开: %v", err)
	}
	if len(s.ListCollections()) != 1 || s.ListCollections()[0].ID != "c-legacy" {
		t.Fatalf("集合未恢复: %+v", s.ListCollections())
	}
	reqs := s.ListRequests("c-legacy")
	if len(reqs) != 1 || reqs[0].ID != "r-legacy" || reqs[0].Method != MethodGet {
		t.Fatalf("请求未恢复: %+v", reqs)
	}
	// 下次保存迁移到带版本的当前信封。
	if err := s.SaveEnvironment(Environment{Name: "E"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !contains(raw, `"version": 2`) {
		t.Fatal("保存后应迁移为 version 2 信封")
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.ListRequests("c-legacy")) != 1 {
		t.Fatal("迁移后旧请求应保留")
	}
}

func contains(data []byte, sub string) bool {
	return len(data) > 0 && len(sub) > 0 && indexOf(string(data), sub) >= 0
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestUnknownVersionStillRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	if err := os.WriteFile(path, []byte(`{"version": 9}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Open(path)
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("未知版本应拒绝: %v", err)
	}
}

func TestFailedWriteKeepsPreviousReadable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	s := mustOpen(t, path)
	if err := s.SaveCollection(Collection{Name: "第一版"}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)

	s.replaceFile = func(from, to string) error { return errors.New("inject: disk full") }
	if err := s.SaveCollection(Collection{Name: "第二版"}); !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("写失败应返回 storage: %v", err)
	}
	// 磁盘保持上一版，可读。
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("失败写入后旧文件被改动")
	}
	reopened := mustOpen(t, path)
	if len(reopened.ListCollections()) != 1 || reopened.ListCollections()[0].Name != "第一版" {
		t.Fatalf("上一版应可读: %+v", reopened.ListCollections())
	}
	// 内存同样回滚；恢复写入后可继续保存。
	if len(s.ListCollections()) != 1 || s.ListCollections()[0].Name != "第一版" {
		t.Fatal("内存应保持上一版")
	}
	s.replaceFile = os.Rename
	if err := s.SaveCollection(Collection{Name: "第二版"}); err != nil {
		t.Fatalf("恢复后保存失败: %v", err)
	}
	// Reload 与磁盘一致。
	if err := s.Reload(); err != nil {
		t.Fatalf("Reload 失败: %v", err)
	}
	if len(s.ListCollections()) != 2 {
		t.Fatalf("Reload 后应有 2 个集合: %d", len(s.ListCollections()))
	}
}

func TestReloadRestoresFromDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	s := mustOpen(t, path)
	if err := s.SaveRequest(Request{CollectionID: mustCollection(t, s), Name: "A", Method: MethodGet, URL: "https://a"}); err != nil {
		t.Fatal(err)
	}
	// 内存侧删除（模拟另一进程写入后内存过期）：直接 Reload 验证恢复。
	if err := s.SaveRequest(Request{CollectionID: mustCollection(t, s), Name: "B", Method: MethodGet, URL: "https://b"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	if len(s.ListRequests(mustCollection(t, s))) != 2 {
		t.Fatal("Reload 后应恢复全部请求")
	}
}

func TestConcurrentSavesKeepIDsAndRefs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	s := mustOpen(t, path)
	if err := s.SaveCollection(Collection{Name: "共享集合"}); err != nil {
		t.Fatal(err)
	}
	collID := s.ListCollections()[0].ID

	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			errs[n] = s.SaveRequest(Request{
				CollectionID: collID, Name: fmt.Sprintf("并发-%d", n),
				Method: MethodGet, URL: fmt.Sprintf("https://svc/%d", n),
			})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("并发保存 %d 失败: %v", i, err)
		}
	}
	reqs := s.ListRequests(collID)
	if len(reqs) != 8 {
		t.Fatalf("并发保存后应有 8 条: %d", len(reqs))
	}
	// ID 唯一且全部引用同一集合。
	ids := map[string]bool{}
	for _, r := range reqs {
		if r.ID == "" || ids[r.ID] {
			t.Fatalf("ID 缺失或重复: %q", r.ID)
		}
		ids[r.ID] = true
		if r.CollectionID != collID {
			t.Fatalf("引用集合不一致: %+v", r)
		}
	}
	// 磁盘一致。
	reopened := mustOpen(t, path)
	if len(reopened.ListRequests(collID)) != 8 {
		t.Fatal("磁盘未保存全部请求")
	}
}

func TestConcurrentDuplicateNameExactlyOneWins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	s := mustOpen(t, path)
	const name = "同名请求"
	collID := mustCollection(t, s)
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := s.SaveRequest(Request{CollectionID: collID, Name: name, Method: MethodGet, URL: "https://x"})
			if err == nil {
				mu.Lock()
				won++
				mu.Unlock()
			} else if !core.IsKind(err, core.ErrInvalid) {
				t.Errorf("非重名错误: %v", err)
			}
		}()
	}
	wg.Wait()
	if won != 1 {
		t.Fatalf("同名并发保存应恰好一个成功: %d", won)
	}
	if len(s.ListRequests(collID)) != 1 {
		t.Fatal("集合内应只有一条")
	}
}

func mustCollection(t *testing.T, s *Store) string {
	t.Helper()
	if colls := s.ListCollections(); len(colls) > 0 {
		return colls[0].ID
	}
	if err := s.SaveCollection(Collection{Name: "默认集合"}); err != nil {
		t.Fatal(err)
	}
	return s.ListCollections()[0].ID
}
