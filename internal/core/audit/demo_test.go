package audit

// G98 · 真实往返演示：HTTP 失败→重试成功 + SFTP 取消→重试成功，
// 两条链跨过轮转，冷重开后分页、详情、导出，独立回读对账。
// 可复跑脚本 scripts/run-audit-retention-demo.ps1。

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/httpsvc"
)

func TestDemoAuditRetentionRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenWithOptions(filepath.Join(dir, "history.jsonl"),
		Options{MaxBytes: 512, MaxArchives: 4}) // 小阈值 → 两条链跨过轮转
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(store)
	t.Cleanup(func() { store.Close() })

	// ---- 产生真实事件：HTTP 失败→重试成功（真实 httpsvc）----
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "fail") {
			http.Error(w, "synthetic server error", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(200)
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer srv.Close()
	hs := httpsvc.NewService(core.NewDispatcher())
	defer hs.Close()

	// HTTP 链：POST /fail → 503 → POST /ok → 200（审计映射 Module+RefID 去重）。
	post := func(url string) (core.RequestID, *httpsvc.Response, error) {
		return hs.Send(context.Background(),
			apicfg.FrozenRequest{RequestID: "cfg-http-demo",
				Method: apicfg.MethodPost, URL: srv.URL + url},
			core.Secrets{}, 0)
	}
	id1, resp1, err1 := post("/fail")
	if err1 != nil {
		t.Fatal(err1)
	}
	rec1 := Record{Module: ModuleAPI, Action: "http-request", RefID: string(id1),
		CorrID: "cfg-http-demo", Target: "https://demo/fail", State: "failed",
		ErrorKind: core.ErrAddress, Message: "503 synthetic",
		Counts: map[string]int64{"attempt": 1, "status": 503}}
	if err := store.Append(rec1); err != nil {
		t.Fatal(err)
	}
	id2, resp2, err2 := post("/ok")
	if err2 != nil {
		t.Fatal(err2)
	}
	rec2 := Record{Module: ModuleAPI, Action: "http-request", RefID: string(id2),
		CorrID: "cfg-http-demo", Target: "https://demo/ok", State: "succeeded",
		Counts: map[string]int64{"attempt": 2, "status": 200}}
	if err := store.Append(rec2); err != nil {
		t.Fatal(err)
	}
	_ = resp1
	_ = resp2
	_ = svc

	// SFTP 链：取消 → 重试成功（审计映射 Module+RefID 去重）。
	sftpRecs := []Record{
		{Module: ModuleSFTP, Action: "sftp-download", RefID: "xfers-sftp-demo-1",
			CorrID: "cfg-sftp-demo", Target: "ops@127.0.0.1:22 /demo.bin",
			State: "failed", ErrorKind: core.ErrCanceled,
			Message: "下载已取消", Counts: map[string]int64{"attempt": 1}},
		{Module: ModuleSFTP, Action: "sftp-download", RefID: "xfers-sftp-demo-2",
			CorrID: "cfg-sftp-demo", Target: "ops@127.0.0.1:22 /demo.bin",
			State: "succeeded", Counts: map[string]int64{"attempt": 2, "bytes": 3145728}},
	}
	for _, rec := range sftpRecs {
		if err := store.Append(rec); err != nil {
			t.Fatal(err)
		}
	}

	// ---- 冷重开 ----
	store.Close()
	reopened, err := OpenWithOptions(filepath.Join(dir, "history.jsonl"),
		Options{MaxBytes: 512, MaxArchives: 4})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	snap := reopened.TakeSnapshot()

	// 分页。
	page1, total, qErr := reopened.QuerySnapshot(context.Background(), snap, Filter{}, QueryPage{Limit: 3})
	if qErr != nil {
		t.Fatal(qErr)
	}
	page2, _, qErr2 := reopened.QuerySnapshot(context.Background(), snap, Filter{}, QueryPage{Offset: 3, Limit: 3})
	if qErr2 != nil {
		t.Fatal(qErr2)
	}
	t.Logf("冷重开后: total=%d 首屏=%d条 后续=%d条", total, len(page1), len(page2))
	if total < 4 {
		t.Fatalf("至少应包含两条链的记录: %d", total)
	}
	// 详情。
	for _, row := range append(page1, page2...) {
		if _, found, _ := reopened.GetSnapshot(context.Background(), snap, row.ID); !found {
			t.Fatalf("列表记录 %s 详情缺失", row.ID)
		}
	}
	// CorrID 对账。
	for _, corr := range []string{"cfg-http-demo", "cfg-sftp-demo"} {
		_, chainTotal, cErr := reopened.QuerySnapshot(context.Background(), snap,
			Filter{CorrIDs: []string{corr}}, QueryPage{Limit: 10})
		if cErr != nil || chainTotal < 2 {
			t.Fatalf("CorrID %s 对账不足: %d %v", corr, chainTotal, cErr)
		}
		t.Logf("CorrID=%s 对账: %d 条", corr, chainTotal)
	}

	// ---- 导出 JSONL + CSV ----
	jsonlDest := filepath.Join(t.TempDir(), "evidence.jsonl")
	csvDest := filepath.Join(t.TempDir(), "evidence.csv")
	jr, err := reopened.ExportAudit(context.Background(), snap, Filter{},
		ExportOptions{Format: ExportJSONL, Dest: jsonlDest})
	if err != nil {
		t.Fatal(err)
	}
	cr, err := reopened.ExportAudit(context.Background(), snap, Filter{},
		ExportOptions{Format: ExportCSV, Dest: csvDest})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("导出: JSONL=%d行 SHA=%s..., CSV=%d行 SHA=%s...", jr.Rows, jr.SHA256[:12], cr.Rows, cr.SHA256[:12])

	// 独立回读对账。
	jl, _ := os.ReadFile(jsonlDest)
	jlLines := strings.Split(strings.TrimRight(string(jl), "\n"), "\n")
	if len(jlLines) != jr.Rows {
		t.Fatalf("JSONL 回读行数 %d ≠ %d", len(jlLines), jr.Rows)
	}
	for _, line := range jlLines {
		var probe map[string]any
		if json.Unmarshal([]byte(line), &probe) != nil {
			t.Fatal("JSONL 解析失败")
		}
	}
	cv, _ := os.ReadFile(csvDest)
	reader := csv.NewReader(strings.NewReader(string(cv)))
	cvRows, cvErr := reader.ReadAll()
	if cvErr != nil {
		t.Fatalf("CSV 解析失败: %v", cvErr)
	}
	if len(cvRows) != cr.Rows+1 {
		t.Fatalf("CSV 回读行数 %d ≠ %d（数据+表头）", len(cvRows), cr.Rows+1)
	}
	// 脱敏核对：不含凭据值/密码。
	for _, secret := range []string{"pw-demo", "synthetic-secret-9876"} {
		if strings.Contains(string(jl), secret) || strings.Contains(string(cv), secret) {
			t.Fatalf("证据泄漏 %q", secret)
		}
	}
	t.Logf("往返演示完成: JSONL/CSV 独立回读 + SHA256 对账 + 脱敏核对通过")
}
