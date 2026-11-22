package audit

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestAppendReadAllRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	finished := time.Now()
	recs := []Record{
		{ID: "a1", Module: ModuleSQL, Action: "run-query", RefID: "run-1",
			AssetID: core.NewAssetID(), Environment: core.EnvProduction,
			Target: DescribeTarget("reader", "10.0.0.8", 5432, "prod"),
			State:  "succeeded", StartedAt: finished.Add(-time.Second), FinishedAt: finished,
			Duration: time.Second, Counts: map[string]int64{"rows": 42, "truncated": 0},
			SQLPreview: SQLPreviewOf("SELECT * FROM 服务器清单 WHERE 状态 = '正常'", 24)},
		{ID: "a2", Module: ModuleAPI, Action: "http-request", RefID: "req-1",
			Target: "https://api.example.com/health", State: "failed",
			ErrorKind: core.ErrTimeout, Message: "请求超时",
			StartedAt: finished.Add(-2 * time.Second), FinishedAt: finished,
			Duration: 2 * time.Second, Counts: map[string]int64{"bytes": 0}},
		{ID: "a3", Module: ModuleSSH, Action: "ssh-session", RefID: "ssh-1",
			Target: "ops@192.168.1.10:22", State: "canceled", Duration: time.Second},
		{ID: "a4", Module: ModuleSFTP, Action: "sftp-download", RefID: "xfers-1",
			Target: "ops@192.168.1.10:22/logs/app.log", State: "succeeded",
			Counts: map[string]int64{"bytes": 1024}},
	}
	for _, rec := range recs {
		if err := store.Append(rec); err != nil {
			t.Fatalf("追加失败: %v", err)
		}
	}
	got, corrupt, err := store.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if corrupt != 0 || len(got) != 4 {
		t.Fatalf("应读回 4 条: %d (损坏 %d)", len(got), corrupt)
	}
	for i, want := range recs {
		g := got[i]
		if g.Module != want.Module || g.RefID != want.RefID || g.State != want.State ||
			g.Target != want.Target || g.Duration != want.Duration || g.AssetID != want.AssetID ||
			g.Environment != want.Environment {
			t.Fatalf("记录 %d 不一致: %+v vs %+v", i, g, want)
		}
	}
	if got[0].Counts["rows"] != 42 || got[3].Counts["bytes"] != 1024 {
		t.Fatalf("计数丢失: %+v", got)
	}
	if got[0].SQLPreview != SQLPreviewOf("SELECT * FROM 服务器清单 WHERE 状态 = '正常'", 24) {
		t.Fatalf("SQL 摘要错误: %s", got[0].SQLPreview)
	}
	if !strings.HasSuffix(got[0].SQLPreview, "…") {
		t.Fatal("超长 SQL 应截断")
	}
	store.Close()
}

func TestRecordOnceIdempotent(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(store)
	rec := Record{Module: ModuleSQL, Action: "run-query", RefID: "run-9", State: "succeeded", Target: "x"}
	first, err := svc.RecordOnce(rec)
	if err != nil || !first {
		t.Fatalf("首次应写入: %v %v", first, err)
	}
	second, err := svc.RecordOnce(rec)
	if err != nil {
		t.Fatal(err)
	}
	if second {
		t.Fatal("重复终态应被跳过")
	}
	if !svc.Recorded(ModuleSQL, "run-9") {
		t.Fatal("Recorded 应为真")
	}
	got, _, _ := store.ReadAll()
	if len(got) != 1 {
		t.Fatalf("文件中只有一条: %d", len(got))
	}
	// 不同模块相同 RefID 不互相去重。
	other := Record{Module: ModuleAPI, Action: "http-request", RefID: "run-9", State: "succeeded", Target: "x"}
	wrote, err := svc.RecordOnce(other)
	if err != nil || !wrote {
		t.Fatalf("不同模块应独立记录: %v %v", wrote, err)
	}
	store.Close()
}

func TestRecordOnceRetryAfterWriteFailure(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	// 注入持久写失败。
	store.writeFn = func(data []byte) (int, error) { return 0, errors.New("inject: disk full") }
	svc := NewService(store)
	rec := Record{Module: ModuleSQL, Action: "run-query", RefID: "run-1", State: "failed", Target: "x"}
	_, err = svc.RecordOnce(rec)
	if !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("写失败应返回 storage: %v", err)
	}
	if svc.Recorded(ModuleSQL, "run-1") {
		t.Fatal("写失败后应允许重试")
	}
	// 恢复写入后重试成功。
	store.writeFn = nil
	wrote, err := svc.RecordOnce(rec)
	if err != nil || !wrote {
		t.Fatalf("恢复后重试应成功: %v %v", wrote, err)
	}
}

func TestRestartQuery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	store, _ := Open(path)
	for i := 0; i < 3; i++ {
		if err := store.Append(Record{ID: "x", Module: ModuleSQL, Action: "run-query", RefID: "run-" + string(rune('a'+i)), State: "succeeded", Target: "t"}); err != nil {
			t.Fatal(err)
		}
	}
	store.Close()

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := reopened.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("重启后应查到历史: %d", len(got))
	}
	if got[2].RefID != "run-c" {
		t.Fatalf("顺序应保留: %s", got[2].RefID)
	}
	reopened.Close()
}

func TestCorruptLineSkipped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	store, _ := Open(path)
	store.Append(Record{Module: ModuleSQL, Action: "run-query", RefID: "r1", State: "succeeded", Target: "t"})
	store.Close()
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString("{broken json line\n")
	f.Close()

	reopened, _ := Open(path)
	got, corrupt, err := reopened.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || corrupt != 1 {
		t.Fatalf("损坏行应跳过: %d/%d", len(got), corrupt)
	}
	reopened.Close()
}

func TestRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	store, _ := Open(path)
	store.maxBytes = 512
	for i := 0; i < 40; i++ {
		rec := Record{Module: ModuleSQL, Action: "run-query", RefID: core.NewID("run"), State: "succeeded",
			Target: strings.Repeat("x", 64)}
		if err := store.Append(rec); err != nil {
			t.Fatalf("追加 %d 失败: %v", i, err)
		}
	}
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatal("应产生归档文件")
	}
	got, _, err := store.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) >= 40 || len(got) == 0 {
		t.Fatalf("活动文件应只含轮转后的记录: %d", len(got))
	}
	store.Close()
}

func TestDescribeTargetNoSecrets(t *testing.T) {
	target := DescribeTarget("svc_admin", "db.host.example", 5432, "prod_db")
	if target != "svc_admin@db.host.example:5432/prod_db" {
		t.Fatalf("目标格式错误: %s", target)
	}
	for _, banned := range []string{"password", "token", "://"} {
		if strings.Contains(strings.ToLower(target), banned) {
			t.Fatalf("目标描述不应包含 %s: %s", banned, target)
		}
	}
}

func TestSQLPreviewUTF8Boundary(t *testing.T) {
	sql := strings.Repeat("数", 30) // 每字 3 字节
	preview := SQLPreviewOf(sql, 20)
	if len(preview) > 20+3+3 { // 截断到 UTF-8 边界 + 省略号
		t.Fatalf("截断越界: %d 字节", len(preview))
	}
	if !strings.HasSuffix(preview, "…") {
		t.Fatal("应有省略号")
	}
}
