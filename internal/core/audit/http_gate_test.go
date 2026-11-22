package audit

// G60 · 审计摘要加固：敏感路径、预发送错误、重开幂等、切换 UI 保留。

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestPreSendFailureAudited(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	svc := NewService(store)
	started := time.Now()

	// 预发送失败（凭据字段缺失）：RefID 用桌面本地标识。
	const secretQuery = "presend-secret-query-11"
	rawURL := "https://api.example.com/v1/check?token=" + secretQuery
	rec := RecordForHTTPPreSend("local-42", rawURL,
		core.NewError(core.ErrInvalid, "bridge.send", "凭据缺少字段: password", nil), started)
	wrote, err := svc.RecordOnce(rec)
	if err != nil || !wrote {
		t.Fatalf("预发送失败应记录: %v %v", wrote, err)
	}
	// 摘要脱敏：查询省略、无秘密。
	if strings.Contains(rec.Target, secretQuery) || strings.Contains(rec.Target, "?token") {
		t.Fatalf("预发送摘要泄漏: %s", rec.Target)
	}
	// 状态与错误类型可追溯。
	recs, total, _ := store.Query(Filter{Modules: []Module{ModuleAPI}, States: []string{"failed"}}, QueryPage{Limit: 10})
	if total != 1 || recs[0].ErrorKind != core.ErrInvalid {
		t.Fatalf("预发送记录不可追溯: %d %+v", total, recs)
	}
	if recs[0].RefID != "local-42" {
		t.Fatalf("本地标识未保留: %+v", recs[0])
	}
}

func TestReopenDoesNotDoubleCount(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")

	// 第一会话：写入一条终态。
	store1, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	svc1 := NewService(store1)
	started := time.Now()
	ev := core.Event{
		Kind: core.EventHTTPRequest, ID: "req-reopen-1", State: "succeeded",
		Payload: statsPayload{status: 200, bytes: 128},
	}
	rec1, ok := RecordForHTTP(ev, "https://h/first", started)
	if !ok {
		t.Fatal("应映射")
	}
	if _, err := svc1.RecordOnce(rec1); err != nil {
		t.Fatal(err)
	}
	store1.Close() // 切换 UI（关闭）

	// 第二会话（重开）：同一事件重放 → 不得重复记账。
	store2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store2.Close()
	svc2 := NewService(store2)
	rec2, _ := RecordForHTTP(ev, "https://h/first", started)
	wrote, err := svc2.RecordOnce(rec2)
	if err != nil {
		t.Fatal(err)
	}
	if wrote {
		t.Fatal("重开后重复终态被再次记账")
	}
	// 已终结任务在切换 UI 后仍保留。
	recs, total, _ := store2.Query(Filter{Modules: []Module{ModuleAPI}}, QueryPage{Limit: 10})
	if total != 1 || len(recs) != 1 || recs[0].State != "succeeded" {
		t.Fatalf("已终结任务丢失: %d", total)
	}
}

// statsPayload 模拟适配器响应载荷（实现 HTTPAuditStats）。
type statsPayload struct {
	status int
	bytes  int64
}

func (p *statsPayload) HTTPAuditStats() (int, int64) { return p.status, p.bytes }

func TestSensitivePathHandling(t *testing.T) {
	// 长路径截断到 512；秘密查询省略；用户信息移除。
	longPath := "/" + strings.Repeat("p", 1000)
	summary := SanitizeHTTPURL("https://user:pw@h" + longPath + "?token=secret-path-31")
	if strings.Contains(summary, "user:pw") {
		t.Fatal("用户信息未移除")
	}
	if strings.Contains(summary, "token=secret-path-31") {
		t.Fatal("查询未省略")
	}
	if len(summary) > 600 {
		t.Fatalf("摘要未截断: %d", len(summary))
	}
	// 摘要允许保留路径主体（截断后）。
	if !strings.HasPrefix(summary, "https://h/p") {
		t.Fatalf("路径主体丢失: %s", summary)
	}
}
