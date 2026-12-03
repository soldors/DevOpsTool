package assets

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"opstool/internal/core"
)

func sample(id core.AssetID, name string) Record {
	return Record{
		ID: id, Name: name,
		Environment:   core.EnvTesting,
		Driver:        core.DriverPostgres,
		Host:          "127.0.0.1",
		Port:          5432,
		Database:      "demo",
		CredentialRef: "cred-postgres-local",
		ReadOnly:      true,
	}
}

func mustOpen(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatalf("打开失败: %v", err)
	}
	return s
}

func TestSaveAndReloadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.json")
	s := mustOpen(t, path)
	a := sample(core.AssetID(""), "本地测试库")
	if err := s.Save(a); err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	a2 := sample(core.AssetID(""), "生产库")
	a2.Environment = core.EnvProduction
	a2.Port = 5433
	if err := s.Save(a2); err != nil {
		t.Fatalf("保存失败: %v", err)
	}

	reopened := mustOpen(t, path)
	list := reopened.List()
	if len(list) != 2 {
		t.Fatalf("应有 2 条资产: %d", len(list))
	}
	if list[0].Name != "本地测试库" || list[1].Name != "生产库" {
		t.Fatalf("按名称排序不正确: %v", list)
	}
	got, ok := reopened.FindByName("生产库")
	if !ok || got.Port != 5433 || got.Environment != core.EnvProduction {
		t.Fatalf("字段未恢复: %+v", got)
	}
	if got.ID == "" || got.CreatedAt.IsZero() || got.UpdatedAt.Before(got.CreatedAt) {
		t.Fatalf("ID/时间戳缺失: %+v", got)
	}
	// 名称查找大小写不敏感。
	if _, ok := reopened.FindByName("本地测试库"); !ok {
		t.Fatal("应按原名找到")
	}
}

func TestUpdateKeepsIDAndCreatedAt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.json")
	s := mustOpen(t, path)
	a := sample(core.AssetID(""), "开发库")
	if err := s.Save(a); err != nil {
		t.Fatal(err)
	}
	first := s.List()
	a.ID = first[0].ID
	a.Port = 6543
	a.Name = "开发库-2"
	if err := s.Save(a); err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	second := s.List()
	if len(second) != 1 {
		t.Fatalf("不应新增记录: %d", len(second))
	}
	if second[0].ID != first[0].ID || !second[0].CreatedAt.Equal(first[0].CreatedAt) {
		t.Fatalf("更新应保留 ID 与创建时间: %+v vs %+v", second[0], first[0])
	}
	if second[0].Port != 6543 || second[0].Name != "开发库-2" {
		t.Fatalf("更新内容未生效: %+v", second[0])
	}
}

func TestDuplicateNameRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.json")
	s := mustOpen(t, path)
	if err := s.Save(sample(core.AssetID(""), "生产库")); err != nil {
		t.Fatal(err)
	}
	// 完全重名。
	err := s.Save(sample(core.AssetID(""), "生产库"))
	if !core.IsKind(err, core.ErrInvalid) || !strings.Contains(err.(*core.Error).Message, "已存在") {
		t.Fatalf("应拒绝重名: %v", err)
	}
	// 大小写变体重名。
	if err := s.Save(sample(core.AssetID(""), "ProdDB")); err != nil {
		t.Fatal(err)
	}
	err = s.Save(sample(core.AssetID(""), "proddb"))
	if !core.IsKind(err, core.ErrInvalid) {
		t.Fatal("变体应被拒绝")
	}
	// 另一条资产的名称更新撞已有名称。
	b := sample(core.AssetID(""), "测试库")
	if err := s.Save(b); err != nil {
		t.Fatal(err)
	}
	b.Name = "生产库"
	err = s.Save(b)
	if !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("改名撞名应被拒绝: %v", err)
	}
	if len(s.List()) != 3 {
		t.Fatal("拒绝后不应改动集合")
	}
}

func TestValidationFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.json")
	s := mustOpen(t, path)
	bad := []Record{
		sample("", "空主机"), // Host 为空 → 名称合法但主机为空
		sample("", "坏端口"), // Port=0
		sample("", "坏驱动"), // Driver=postgres 但 Host 缺失
	}
	bad[0].Host = " "
	bad[1].Port = 0
	bad[2].Driver = "mongodb"
	bad[2].Host = "h"
	bad[2].Port = 5432
	for i, r := range bad {
		err := s.Save(r)
		if !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("用例 %d 应返回 invalid: %v", i, err)
		}
	}
	missingRef := sample("", "无凭据")
	missingRef.CredentialRef = ""
	if err := s.Save(missingRef); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("缺少凭据引用应拒绝: %v", err)
	}
	badEnv := sample("", "坏环境")
	badEnv.Environment = "staging"
	if err := s.Save(badEnv); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("未知环境应拒绝: %v", err)
	}
	if len(s.List()) != 0 {
		t.Fatal("全部拒绝后集合应为空")
	}
}

func TestFirstOpenMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "assets.json")
	s := mustOpen(t, path)
	if len(s.List()) != 0 {
		t.Fatal("首次打开应为空")
	}
	if err := s.Save(sample(core.AssetID(""), "首次")); err != nil {
		t.Fatalf("首次保存失败: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("文件未创建: %v", err)
	}
}

func TestCorruptFileRejectedAndUntouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.json")
	broken := []byte("{\"version\": 1, \"assets\": [ {\"id\": ")
	if err := os.WriteFile(path, broken, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Open(path)
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("损坏文件应返回 storage 错误: %v", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != string(broken) {
		t.Fatal("损坏文件不应被改动")
	}
}

func TestUnknownVersionRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.json")
	content := []byte(`{"version": 99, "assets": []}`)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Open(path)
	if !core.IsKind(err, core.ErrStorage) || !strings.Contains(err.Error(), "不受支持") {
		t.Fatalf("未知版本应拒绝: %v", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != string(content) {
		t.Fatal("未知版本文件不应被改动")
	}
}

func TestLegacyFormatMigratesOnSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.json")
	legacy := []byte(`[{"id":"asset-00","name":"旧库","environment":"testing","driver":"postgres","host":"127.0.0.1","port":5432,"database":"demo","readOnly":true,"createdAt":"2024-01-01T00:00:00Z","updatedAt":"2024-01-01T00:00:00Z"}]`)
	if err := os.WriteFile(path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	s := mustOpen(t, path)
	if len(s.List()) != 1 {
		t.Fatal("旧格式应可读")
	}
	// 旧记录可能缺少凭据引用；补一条新记录触发保存。
	if err := s.Save(sample(core.AssetID(""), "新库")); err != nil {
		t.Fatalf("迁移保存失败: %v", err)
	}
	reopened := mustOpen(t, path)
	if len(reopened.List()) != 2 {
		t.Fatalf("迁移后应保留旧记录: %d", len(reopened.List()))
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"version": 1`) {
		t.Fatal("保存后应为版本 1 信封")
	}
}

func TestFailedWriteKeepsOldSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.json")
	s := mustOpen(t, path)
	if err := s.Save(sample(core.AssetID(""), "原库")); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)

	s.replaceFile = func(from, to string) error {
		return fmt.Errorf("inject: disk full")
	}
	err := s.Save(sample(core.AssetID(""), "新库"))
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("注入失败应返回 storage: %v", err)
	}
	// 磁盘仍是旧快照。
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("失败写入后旧快照被破坏")
	}
	// 内存回滚到已持久化状态。
	if len(s.List()) != 1 || s.List()[0].Name != "原库" {
		t.Fatalf("内存应回滚: %+v", s.List())
	}
	// 恢复写入能力后再次保存成功。
	s.replaceFile = os.Rename
	if err := s.Save(sample(core.AssetID(""), "新库")); err != nil {
		t.Fatalf("恢复后保存失败: %v", err)
	}
	if len(mustOpen(t, path).List()) != 2 {
		t.Fatal("恢复后应保存 2 条")
	}
}

func TestDeletePersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.json")
	s := mustOpen(t, path)
	a := sample(core.AssetID(""), "待删")
	if err := s.Save(a); err != nil {
		t.Fatal(err)
	}
	id, _ := func() (core.AssetID, bool) { r, ok := s.FindByName("待删"); return r.ID, ok }()
	if err := s.Delete(id); err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if _, ok := s.Get(id); ok {
		t.Fatal("删除后不应存在")
	}
	if len(mustOpen(t, path).List()) != 0 {
		t.Fatal("删除未落盘")
	}
	err := s.Delete(id)
	if !core.IsKind(err, core.ErrNotFound) {
		t.Fatalf("重复删除应返回 not-found: %v", err)
	}
}

func TestConcurrentSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "assets.json")
	s := mustOpen(t, path)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			errs[n] = s.Save(sample(core.AssetID(""), fmt.Sprintf("并发库-%d", n)))
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("并发保存 %d 失败: %v", i, err)
		}
	}
	if len(s.List()) != 8 {
		t.Fatalf("并发保存后数量不符: %d", len(s.List()))
	}
}

func TestRecordTargetMapping(t *testing.T) {
	r := sample(core.NewAssetID(), "映射")
	tg := r.Target()
	if tg.AssetID != r.ID || tg.AssetName != r.Name || tg.Port != r.Port ||
		tg.CredentialRef != r.CredentialRef || !tg.ReadOnly || tg.Driver != core.DriverPostgres {
		t.Fatalf("Target 映射不完整: %+v", tg)
	}
	_ = errors.New
}
