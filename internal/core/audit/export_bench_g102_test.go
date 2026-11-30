package audit

// G102 · 倒序导出（分块倒读）正确性回归与 10 万条双序导出实测。
//
// 契约：
//   - NewestFirst 导出 = QuerySnapshot（同 Filter、同快照冻结范围）的
//     NewestFirst 顺序：跨代顺序、代内倒序、同时间戳按历史序反转；
//   - 分块倒读每条记录恰好发出一次且完整（跨块记录由窗口扩展覆盖）；
//   - JSONL/CSV、CSV 表头、白名单脱敏、取消、原子拒绝覆盖契约保持；
//   - 测量（-v 输出即记录）：正序/倒序 10 万条导出的耗时、峰值堆、
//     累计分配、行数与独立读回哈希；不同规模对比峰值内存。

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

// TestAuditG102NewestFirstExportChunkedReverse：注入远小于记录尺寸的
// 分块（强制跨块记录边界 + 多代），核对 NewestFirst 导出与查询同源
// （顺序/行数/内容）、CSV 表头与公式防护、白名单脱敏、取消与旧目标保留。
func TestAuditG102NewestFirstExportChunkedReverse(t *testing.T) {
	origChunk := exportChunkBytes
	exportChunkBytes = 512 // 强制频繁跨块（记录 ~250B）
	defer func() { exportChunkBytes = origChunk }()

	dir := t.TempDir()
	store, err := OpenWithOptions(filepath.Join(dir, "history.jsonl"), Options{MaxBytes: 700, MaxArchives: 16})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	stamp := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	const n = 40
	for i := 0; i < n; i++ {
		rec := Record{
			Module: ModuleSQL, Action: "run-query",
			RefID:     fmt.Sprintf("run-%03d", i),
			Target:    fmt.Sprintf("db@prod-%d", i),
			State:     "succeeded",
			StartedAt: stamp, FinishedAt: stamp, // 同一时间戳：稳定序不重排
			Message: fmt.Sprintf("padding-%d %s", i, strings.Repeat("p", i%37)),
		}
		if i == 7 {
			rec.SQLPreview = "SELECT * FROM secrets -- 不得导出"
			rec.Message = "=INDIRECT(\"danger\")" // 公式注入形态
		}
		if err := store.Append(rec); err != nil {
			t.Fatal(err)
		}
	}
	snap := store.TakeSnapshot()
	gens := 0
	for _, sf := range snap.Files {
		if !sf.IsAct {
			gens++
		}
	}
	if gens < 3 {
		t.Fatalf("夹具应跨多代（实际 %d 代归档）", gens)
	}
	ctx := context.Background()

	// 与查询同源：顺序逐条一致（含同时间戳的历史序反转）。
	flt := Filter{NewestFirst: true}
	wantRows, wantTotal, err := store.QuerySnapshot(ctx, snap, flt, QueryPage{Limit: n})
	if err != nil || wantTotal != n {
		t.Fatalf("查询基准失败: total=%d err=%v", wantTotal, err)
	}
	dest := filepath.Join(t.TempDir(), "newest.jsonl")
	result, err := store.ExportAudit(ctx, snap, flt, ExportOptions{Format: ExportJSONL, Dest: dest})
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != wantTotal {
		t.Fatalf("导出行数与查询不一致: %d != %d", result.Rows, wantTotal)
	}
	got, _, err := readRecords(dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(wantRows) {
		t.Fatalf("读回行数不一致: %d != %d", len(got), len(wantRows))
	}
	for i := range got {
		if got[i].RefID != wantRows[i].RefID {
			t.Fatalf("NewestFirst 顺序不一致（跨块/跨代）: [%d] %s != %s", i, got[i].RefID, wantRows[i].RefID)
		}
	}
	if got[0].RefID != fmt.Sprintf("run-%03d", n-1) || got[len(got)-1].RefID != "run-000" {
		t.Fatalf("首尾记录不符: %s / %s", got[0].RefID, got[len(got)-1].RefID)
	}
	// 白名单：原始 SQL 不落盘。
	data, _ := os.ReadFile(dest)
	if strings.Contains(string(data), "secrets") || strings.Contains(string(data), "sqlPreview") {
		t.Fatal("白名单字段泄漏")
	}

	// 过滤一致：FreeText 子集。
	fltText := Filter{NewestFirst: true, FreeText: "prod-1"}
	qRows, qTotal, err := store.QuerySnapshot(ctx, snap, fltText, QueryPage{Limit: n})
	if err != nil || qTotal == 0 {
		t.Fatalf("过滤查询失败: total=%d err=%v", qTotal, err)
	}
	destF := filepath.Join(t.TempDir(), "filtered.jsonl")
	resF, err := store.ExportAudit(ctx, snap, fltText, ExportOptions{Format: ExportJSONL, Dest: destF})
	if err != nil {
		t.Fatal(err)
	}
	if resF.Rows != qTotal {
		t.Fatalf("过滤导出行数与查询不一致: %d != %d", resF.Rows, qTotal)
	}
	gotF, _, err := readRecords(destF)
	if err != nil {
		t.Fatal(err)
	}
	for i := range gotF {
		if gotF[i].RefID != qRows[i].RefID {
			t.Fatalf("过滤导出顺序不一致: [%d] %s != %s", i, gotF[i].RefID, qRows[i].RefID)
		}
	}

	// CSV：表头 + 公式防护。
	destCSV := filepath.Join(t.TempDir(), "newest.csv")
	if _, err := store.ExportAudit(ctx, snap, flt, ExportOptions{Format: ExportCSV, Dest: destCSV}); err != nil {
		t.Fatal(err)
	}
	fCSV, err := os.Open(destCSV)
	if err != nil {
		t.Fatal(err)
	}
	parsed, pErr := csv.NewReader(fCSV).ReadAll()
	fCSV.Close()
	if pErr != nil {
		t.Fatal(pErr)
	}
	if len(parsed) != 1+n {
		t.Fatalf("CSV 行数应含表头: %d（期望 %d）", len(parsed), 1+n)
	}
	csvData, _ := os.ReadFile(destCSV)
	if !strings.HasPrefix(string(csvData), strings.Join(csvEvidenceHeader, ",")+"\n") {
		t.Fatal("NewestFirst CSV 缺少表头")
	}
	if !strings.Contains(string(csvData), "'=INDIRECT") {
		t.Fatal("CSV 公式防护缺失")
	}

	// 取消：预取消 ctx → ErrCanceled、无产物、无临时残留。
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	cDest := filepath.Join(t.TempDir(), "canceled.jsonl")
	if _, err := store.ExportAudit(canceled, snap, flt, ExportOptions{Format: ExportJSONL, Dest: cDest}); !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("取消应返回 ErrCanceled: %v", err)
	}
	if _, err := os.Stat(cDest); !os.IsNotExist(err) {
		t.Fatalf("取消后不应有产物: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Dir(cDest))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".audit-export-") {
			t.Fatalf("临时产物残留: %s", e.Name())
		}
	}

	// 原子拒绝覆盖：目标已存在且未声明覆盖 → ErrState，旧文件保留。
	oldDest := filepath.Join(t.TempDir(), "existing.jsonl")
	if err := os.WriteFile(oldDest, []byte("keep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ExportAudit(ctx, snap, flt, ExportOptions{Format: ExportJSONL, Dest: oldDest}); !core.IsKind(err, core.ErrState) {
		t.Fatalf("拒绝覆盖应返回 ErrState: %v", err)
	}
	if b, _ := os.ReadFile(oldDest); string(b) != "keep\n" {
		t.Fatal("拒绝覆盖改动旧目标")
	}
}

// independentSHA256 独立于 fileSHA256Hex 的读回哈希（小缓冲逐块）。
func independentSHA256(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, struct{ io.Reader }{bufio.NewReaderSize(f, 8192)}); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// writeRawAuditFiles 直接以落盘格式写入 n 条记录（单活动文件，绕过
// 逐条 fsync 以便测量聚焦导出路径），返回已打开的存储与快照。
func writeRawAuditFiles(t *testing.T, dir string, n int) (*Store, Snapshot) {
	t.Helper()
	path := filepath.Join(dir, "history.jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	w := bufio.NewWriterSize(f, 1<<20)
	for i := 0; i < n; i++ {
		rec := Record{
			Version: 1, ID: fmt.Sprintf("audit-bench-%08d", i),
			Module: ModuleAPI, Action: "http-request",
			RefID:  fmt.Sprintf("req-%05d", i),
			CorrID: fmt.Sprintf("cfg-%04d", i/10),
			State:  "succeeded", Target: "t",
			Message: fmt.Sprintf("payload-%d %s", i, strings.Repeat("x", i%17)),
		}
		data, err := json.Marshal(rec)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(append(data, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := OpenWithOptions(path, Options{MaxBytes: 64 << 20, MaxArchives: 16})
	if err != nil {
		t.Fatal(err)
	}
	return store, store.TakeSnapshot()
}

// measureExport 测量一次导出：耗时 / 峰值堆（操作后未 GC 的 HeapAlloc
// 上界）/ 存活增量 / 累计分配，并做独立读回哈希校验。
func measureExport(t *testing.T, store *Store, snap Snapshot, flt Filter, format ExportFormat, label string) {
	t.Helper()
	dest := filepath.Join(t.TempDir(), strings.ToLower(label)+".export."+string(format))
	runtime.GC()
	var m0 runtime.MemStats
	runtime.ReadMemStats(&m0)
	start := time.Now()
	result, err := store.ExportAudit(context.Background(), snap, flt,
		ExportOptions{Format: format, Dest: dest})
	elapsed := time.Since(start)
	var m1 runtime.MemStats
	runtime.ReadMemStats(&m1) // 未 GC：HeapAlloc 为存活+未回收垃圾 ≈ 峰值上界
	runtime.GC()
	var m2 runtime.MemStats
	runtime.ReadMemStats(&m2)
	if err != nil {
		t.Fatal(err)
	}
	readBack := independentSHA256(t, dest)
	if readBack != result.SHA256 {
		t.Fatalf("%s: 独立读回哈希与导出摘要不一致: %s != %s", label, readBack, result.SHA256)
	}
	t.Logf("[%s] rows=%d elapsed=%s peakHeap≈%.1fMB(liveΔ%.2fMB) totalAllocΔ=%.1fMB sha256=%.12s",
		label, result.Rows, elapsed.Round(time.Millisecond),
		float64(m1.HeapAlloc)/(1<<20),
		float64(int64(m2.HeapAlloc)-int64(m0.HeapAlloc))/(1<<20),
		float64(m1.TotalAlloc-m0.TotalAlloc)/(1<<20), result.SHA256)
}

// TestAuditG102ExportBenchmark100K：正序与倒序各导出 10 万条记录，输出
// 耗时 / 峰值堆 / 累计分配 / 行数 / 独立读回哈希；另以 1 万条规模对比
// 峰值内存（倒序分块导出的峰值不应随规模增长）。
func TestAuditG102ExportBenchmark100K(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过导出测量")
	}
	for _, scale := range []int{100000, 10000} {
		store, snap := writeRawAuditFiles(t, t.TempDir(), scale)
		t.Logf("=== 规模 %d 条（跨 %d 个文件）===", scale, len(snap.Files))
		measureExport(t, store, snap, Filter{}, ExportJSONL, fmt.Sprintf("forward-jsonl-%d", scale))
		measureExport(t, store, snap, Filter{NewestFirst: true}, ExportJSONL, fmt.Sprintf("reverse-jsonl-%d", scale))
		measureExport(t, store, snap, Filter{}, ExportCSV, fmt.Sprintf("forward-csv-%d", scale))
		measureExport(t, store, snap, Filter{NewestFirst: true}, ExportCSV, fmt.Sprintf("reverse-csv-%d", scale))
		if scale == 100000 {
			// 倒序导出内容抽验：首行为最新记录，末行为最老记录。
			dest := filepath.Join(t.TempDir(), "spot.jsonl")
			result, err := store.ExportAudit(context.Background(), snap, Filter{NewestFirst: true},
				ExportOptions{Format: ExportJSONL, Dest: dest})
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := readRecords(dest)
			if err != nil || result.Rows != scale || len(got) != scale {
				t.Fatalf("倒序导出行数异常: %d/%d err=%v", result.Rows, len(got), err)
			}
			if got[0].RefID != "req-99999" || got[scale-1].RefID != "req-00000" {
				t.Fatalf("倒序导出首尾记录不符: %s / %s", got[0].RefID, got[scale-1].RefID)
			}
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
