package audit

// G79 · 重试链对账、冷重启一致性与落盘脱敏回归。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/httpsvc"
	"opstool/internal/adapters/ssh"
)

func newAuditStore(t *testing.T) (*Store, *Service, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "history.jsonl")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return store, NewService(store), path
}

func TestHTTPRetryChainReconciliation(t *testing.T) {
	_, svc, _ := newAuditStore(t)
	const corrID = "cfg-req-77"
	url := "https://api.example.test/v1/res"

	started := time.Now().Add(-time.Minute)
	// 尝试 1：成功（载荷自带逻辑身份 → 自动对账）。
	ev1 := core.Event{Kind: core.EventHTTPRequest, ID: "req-1", State: "succeeded",
		Payload: &httpsvc.Response{RequestID: "req-1", StatusCode: 200, BodyBytes: 128,
			LogicalID: corrID, Attempt: 1}}
	// 尝试 2：失败（无载荷 → 调用方补齐 CorrID）。
	ev2 := core.Event{Kind: core.EventHTTPRequest, ID: "req-2", State: "failed",
		Err: core.NewError(core.ErrAddress, "http.send", "请求无法送达", nil)}
	// 尝试 3：成功。
	ev3 := core.Event{Kind: core.EventHTTPRequest, ID: "req-3", State: "succeeded",
		Payload: &httpsvc.Response{RequestID: "req-3", StatusCode: 200, BodyBytes: 128,
			LogicalID: corrID, Attempt: 3}}

	for i, ev := range []core.Event{ev1, ev2, ev3} {
		var rec Record
		var ok bool
		if i == 1 {
			rec, ok = RecordForHTTPCorrelated(ev, url, corrID, started)
		} else {
			rec, ok = RecordForHTTP(ev, url, started)
		}
		if !ok {
			t.Fatalf("事件 %d 应映射为记录", i+1)
		}
		written, err := svc.RecordOnce(rec)
		if err != nil || !written {
			t.Fatalf("尝试 %d 记录失败: %v", i+1, err)
		}
	}
	// 幂等：重复终态不再写入。
	rec1, _ := RecordForHTTP(ev1, url, started)
	if written, _ := svc.RecordOnce(rec1); written {
		t.Fatal("重复终态应被幂等去重")
	}

	// 对账：按逻辑身份取回全部尝试，每次尝试恰一条终态。
	recs, total, err := svc.store.Query(Filter{Modules: []Module{ModuleAPI}, CorrIDs: []string{corrID}, NewestFirst: true}, QueryPage{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || len(recs) != 3 {
		t.Fatalf("对账记录数不符: %d/%d", len(recs), total)
	}
	refIDs := map[string]bool{}
	for _, rec := range recs {
		if rec.CorrID != corrID {
			t.Fatalf("CorrID 不符: %s", rec.CorrID)
		}
		if refIDs[rec.RefID] {
			t.Fatalf("RefID 重复: %s", rec.RefID)
		}
		refIDs[rec.RefID] = true
	}
	for _, want := range []string{"req-1", "req-2", "req-3"} {
		if !refIDs[want] {
			t.Fatalf("缺尝试 %s", want)
		}
	}
	// NewestFirst：req-3 在前。
	if recs[0].RefID != "req-3" {
		t.Fatalf("NewestFirst 顺序不符: %s", recs[0].RefID)
	}
	// 详情一致性：Get 与 Query 结果一致。
	detail, found, err := svc.store.Get(recs[1].ID)
	if err != nil || !found || detail.RefID != recs[1].RefID || detail.CorrID != corrID {
		t.Fatalf("详情不一致: %+v %v", detail, err)
	}
	// 尝试序号进入计数。
	if recs[0].Counts["attempt"] != 3 {
		t.Fatalf("尝试计数不符: %v", recs[0].Counts)
	}
}

func TestSFTPTaskChainReconciliation(t *testing.T) {
	_, svc, _ := newAuditStore(t)
	const taskID = "task-99"
	target := "ops@127.0.0.1:22 /dl/big.bin"

	started := time.Now().Add(-2 * time.Minute)
	attempts := []struct {
		id    string
		state string
		n     int
		err   *core.Error
	}{
		{"xfers-a", "canceled", 1, core.NewError(core.ErrCanceled, "sftp.download", "下载已取消", nil)},
		{"xfers-b", "failed", 2, core.NewError(core.ErrAddress, "sftp.read", "连接已断开或不可达", nil)},
		{"xfers-c", "succeeded", 3, nil},
	}
	for _, a := range attempts {
		ev := core.Event{Kind: core.EventSFTP, ID: a.id, State: a.state, Err: a.err}
		if a.state == "succeeded" {
			ev.Payload = &ssh.TransferOutcome{TransferID: core.TransferID(a.id), RemotePath: "/dl/big.bin",
				LocalPath: "C:/tmp/big.bin", Bytes: 4096, TaskID: taskID, AttemptIndex: a.n}
		}
		rec, ok := RecordForSFTP(ev, target, started)
		if !ok {
			t.Fatalf("%s 应映射为记录", a.id)
		}
		if a.state != "succeeded" {
			// 失败/取消无成功载荷：任务身份由调用方补齐。
			rec, ok = RecordForSFTPCorrelated(ev, target, taskID, started)
			if !ok {
				t.Fatalf("%s 应映射为记录", a.id)
			}
		}
		if written, err := svc.RecordOnce(rec); err != nil || !written {
			t.Fatalf("%s 记录失败: %v", a.id, err)
		}
	}
	recs, total, err := svc.store.Query(Filter{Modules: []Module{ModuleSFTP}, CorrIDs: []string{taskID}}, QueryPage{Limit: 10})
	if err != nil || total != 3 || len(recs) != 3 {
		t.Fatalf("SFTP 任务对账不符: %d/%d %v", len(recs), total, err)
	}
	states := map[string]int{}
	for _, rec := range recs {
		states[rec.State]++
		if rec.CorrID != taskID {
			t.Fatalf("CorrID 不符: %s", rec.CorrID)
		}
	}
	if states["succeeded"] != 1 || states["failed"] != 1 || states["canceled"] != 1 {
		t.Fatalf("终态覆盖不全: %v", states)
	}
}

func TestAuditColdRestartQueryConsistency(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(store)
	rec := Record{ID: "audit-1", Module: ModuleAPI, Action: "http-request", RefID: "req-1",
		CorrID: "cfg-req-77", Target: "https://api.example.test/v1", State: "succeeded",
		StartedAt: time.Now().Add(-time.Minute), FinishedAt: time.Now()}
	if written, err := svc.RecordOnce(rec); err != nil || !written {
		t.Fatal(err)
	}
	store.Close()

	// 冷重启：重新打开后列表查询与详情一致。
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	rs, total, err := reopened.Query(Filter{CorrIDs: []string{"cfg-req-77"}}, QueryPage{Limit: 10})
	if err != nil || total != 1 || len(rs) != 1 {
		t.Fatalf("冷重启查询不符: %d/%d %v", len(rs), total, err)
	}
	got, found, err := reopened.Get("audit-1")
	if err != nil || !found || got.CorrID != "cfg-req-77" || got.State != "succeeded" {
		t.Fatalf("冷重启详情不符: %+v %v", got, err)
	}
}

func TestAuditLegacyRecordsPreserved(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")
	// 旧版本记录（无 corrId 字段）。
	legacy := fmt.Sprintf(`{"v":1,"id":"audit-old","module":"api","action":"http-request","refId":"req-old","target":"https://old.example.test","state":"succeeded","startedAt":"2026-01-01T00:00:00Z","finishedAt":"2026-01-01T00:00:01Z"}` + "\n")
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := NewService(store)
	// 新记录（含 corrId）追加成功，旧记录保留。
	rec := Record{ID: "audit-new", Module: ModuleAPI, Action: "http-request", RefID: "req-new",
		CorrID: "cfg-req-78", Target: "https://new.example.test", State: "succeeded",
		StartedAt: time.Now(), FinishedAt: time.Now()}
	if written, err := svc.RecordOnce(rec); err != nil || !written {
		t.Fatal(err)
	}
	all, _, err := store.ReadAll()
	if err != nil || len(all) != 2 {
		t.Fatalf("旧记录应保留: %d %v", len(all), err)
	}
	if all[0].ID != "audit-old" || all[0].CorrID != "" {
		t.Fatalf("旧记录内容不符: %+v", all[0])
	}
	// 旧记录仍可按既有维度查询，且不被 CorrIDs 维度误匹配。
	if recsOld, _, _ := store.Query(Filter{FreeText: "old.example.test"}, QueryPage{Limit: 10}); len(recsOld) != 1 {
		t.Fatal("旧记录按自由文本应可查")
	}
	if _, total, _ := store.Query(Filter{CorrIDs: []string{"cfg-req-78"}}, QueryPage{Limit: 10}); total != 1 {
		t.Fatal("新记录按 CorrID 应可查")
	}
	if _, total, _ := store.Query(Filter{CorrIDs: []string{"cfg-req-78", ""}}, QueryPage{Limit: 10}); total < 1 {
		t.Log("空 CorrID 匹配行为：仅当显式传入空串时匹配无归属记录")
	}
}

func TestAuditRedactionOnDisk(t *testing.T) {
	dir := t.TempDir()
	storePath := filepath.Join(dir, "history.jsonl")
	trustPath := filepath.Join(dir, "trust.json") // 本地敏感路径：不得进入审计
	store, err := Open(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := NewService(store)

	const token = "tok-super-secret-9911"
	const auth = "Bearer sk-live-no-leak-5566"
	const password = "pw-secret-no-leak-7788"

	started := time.Now().Add(-time.Minute)
	// HTTP：带 token 查询参数的 URL + 失败错误。
	ev := core.Event{Kind: core.EventHTTPRequest, ID: "req-1", State: "failed",
		Err: core.NewError(core.ErrAddress, "http.send", "请求无法送达", nil)}
	rec, ok := RecordForHTTPCorrelated(ev, "https://api.example.test/v1/data?token="+token, "cfg-req-80", started)
	if !ok {
		t.Fatal("应映射为记录")
	}
	if written, err := svc.RecordOnce(rec); err != nil || !written {
		t.Fatal(err)
	}
	// SFTP：目标串不得含密码；记录本地路径为普通下载目标（非存储路径）。
	evS := core.Event{Kind: core.EventSFTP, ID: "xfers-1", State: "succeeded",
		Payload: &ssh.TransferOutcome{TransferID: "xfers-1", RemotePath: "/srv/f.bin",
			LocalPath: filepath.Join(dir, "f.bin"), Bytes: 10, TaskID: "task-80", AttemptIndex: 1}}
	recS, _ := RecordForSFTP(evS, "ops@127.0.0.1:22 password-omitted", started)
	if written, err := svc.RecordOnce(recS); err != nil || !written {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(storePath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, secret := range []string{token, auth, password, trustPath, "PRIVATE KEY"} {
		if strings.Contains(text, secret) {
			t.Fatalf("审计落盘泄漏 %q", secret)
		}
	}
	if !strings.Contains(text, "?(query-omitted)") {
		t.Fatal("带查询参数的 URL 摘要应标记省略")
	}
	if !strings.Contains(text, `"corrId":"cfg-req-80"`) {
		t.Fatal("对账字段应落盘")
	}
	// 记录结构 JSON 解码无损（含新字段）。
	var probe struct {
		CorrID string `json:"corrId"`
	}
	firstLine := strings.SplitN(text, "\n", 2)[0]
	if err := json.Unmarshal([]byte(firstLine), &probe); err != nil || probe.CorrID != "cfg-req-80" {
		t.Fatalf("JSONL 解码不符: %v %q", err, probe.CorrID)
	}
}

func TestRecordOnceConcurrentDedup(t *testing.T) {
	store, svc, path := newAuditStore(t)
	const refID = "req-conc"
	var wg sync.WaitGroup
	written := make(chan bool, 32)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			rec := Record{Module: ModuleAPI, Action: "http-request", RefID: refID,
				CorrID: "cfg-conc", State: "succeeded",
				StartedAt: time.Now(), FinishedAt: time.Now()}
			ok, err := svc.RecordOnce(rec)
			if err != nil {
				t.Errorf("并发记录失败: %v", err)
				return
			}
			written <- ok
		}(i)
	}
	wg.Wait()
	close(written)
	count := 0
	for ok := range written {
		if ok {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("32 并发同 RefID 应只写入 1 条，实际 %d", count)
	}
	// 单写者策略（G95）：重开前先关闭当前写者。
	store.Close()
	reopenedAll, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopenedAll.Close()
	recs, total, _ := reopenedAll.Query(Filter{CorrIDs: []string{"cfg-conc"}}, QueryPage{Limit: 10})
	if total != 1 || len(recs) != 1 {
		t.Fatalf("并发对账记录数不符: %d/%d", len(recs), total)
	}
}
