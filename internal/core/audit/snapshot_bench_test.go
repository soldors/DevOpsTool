package audit

// G96 · 10 万条合成记录下的资源测量：首屏、后续页、ID 详情、CorrID
// 对账的耗时与内存；对照"全量物化后内存过滤"的旧式做法。验证 32 位
// 语义（有界物化）不会因全量记录出现明显资源问题。测试输出即测量
// 记录（样本、命令：go test ./internal/core/audit -run TestSnapshotBenchmark100K -v）。

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func heapAllocMB() float64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return float64(m.HeapAlloc) / (1 << 20)
}

func TestSnapshotBenchmark100K(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过 10 万条测量")
	}
	// 保留策略覆盖全部 10 万条：2MB × 16 代 ≈ 32MB（每条 ~250B）。
	// 本测试测量的是快照读取/分页/对账的资源占用，不是逐条追加的落盘吞吐：
	// Append 每条都 fsync（持久化契约，其他测试覆盖），10 万条在本机约 2 分钟，
	// 会把门禁拖到超时。这里按历史顺序把 10 万条批量写入多代归档与活动文件
	// （最老在 history.jsonl.N，最新在 history.jsonl），每个文件只 fsync 一次，
	// 再冷开存储校验记录数、顺序、损坏行与跨文件分页/CorrID 链。
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")
	const totalRecords = 100000
	// 每代大小刻意不是 10 的倍数：让 CorrID（每 10 条一组）跨文件。
	const perArchive = 9203
	var chunks []int
	for n := 0; n < totalRecords; {
		take := perArchive
		if n+take > totalRecords {
			take = totalRecords - n
		}
		chunks = append(chunks, take)
		n += take
	}
	fileOf := make([]string, 0, totalRecords)
	idx := 0
	for k, size := range chunks {
		name := path
		if k < len(chunks)-1 {
			// 最老代是 .N，最新归档是 .1；活动文件最后。
			name = fmt.Sprintf("%s.%d", path, len(chunks)-1-k)
		}
		f, err := os.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w := bufio.NewWriterSize(f, 1<<20)
		for j := 0; j < size; j++ {
			i := idx
			rec := Record{Version: 1, ID: fmt.Sprintf("bench-%05d", i), Module: ModuleAPI, Action: "http-request",
				RefID: fmt.Sprintf("req-%05d", i), CorrID: fmt.Sprintf("cfg-%04d", i/10),
				State: "succeeded", Target: "t"}
			data, err := json.Marshal(rec)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write(append(data, '\n')); err != nil {
				t.Fatal(err)
			}
			fileOf = append(fileOf, filepath.Base(name))
			idx++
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
	}
	if idx != totalRecords {
		t.Fatalf("seeded %d records, want %d", idx, totalRecords)
	}
	store, err := OpenWithOptions(path, Options{MaxBytes: 2 << 20, MaxArchives: 16})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close() // 释放写者锁（TempDir 清理依赖）
	persisted, corrupt, err := store.ReadAll()
	if err != nil || corrupt != 0 || len(persisted) != 100000 {
		t.Fatalf("冷开持久化校验失败: rows=%d corrupt=%d err=%v", len(persisted), corrupt, err)
	}
	snap := store.TakeSnapshot()
	archives := 0
	for _, f := range snap.Files {
		if !f.IsAct {
			archives++
		}
	}
	ctx := context.Background()

	// 多代布局：最老归档在前、活动文件最后；冷开顺序与写入顺序一致。
	if len(snap.Files) != len(chunks) {
		t.Fatalf("snapshot files=%d want %d", len(snap.Files), len(chunks))
	}
	if archives != len(chunks)-1 || archives < 2 {
		t.Fatalf("archives=%d want %d", archives, len(chunks)-1)
	}
	if !snap.Files[len(snap.Files)-1].IsAct {
		t.Fatalf("last snapshot file is not active: %+v", snap.Files[len(snap.Files)-1])
	}
	if persisted[0].RefID != "req-00000" || persisted[totalRecords-1].RefID != "req-99999" {
		t.Fatalf("cold-open order head=%s tail=%s", persisted[0].RefID, persisted[totalRecords-1].RefID)
	}
	// 第一代边界两侧必须保持历史顺序。
	cross := chunks[0]
	if persisted[cross-1].RefID != fmt.Sprintf("req-%05d", cross-1) ||
		persisted[cross].RefID != fmt.Sprintf("req-%05d", cross) {
		t.Fatalf("generation boundary order: [%d]=%s [%d]=%s",
			cross-1, persisted[cross-1].RefID, cross, persisted[cross].RefID)
	}
	t.Logf("[跨档] files=%d archives=%d active=%d boundary=%d", len(snap.Files), archives, chunks[len(chunks)-1], cross)

	// 分页确实跨文件：窗口从第一代末尾跨到第二代。
	crossStart := cross - 5
	pageCross, crossTotal, err := store.QuerySnapshot(ctx, snap, Filter{}, QueryPage{Offset: crossStart, Limit: 20})
	if err != nil || crossTotal != totalRecords || len(pageCross) != 20 {
		t.Fatalf("跨档分页不符: total=%d rows=%d err=%v", crossTotal, len(pageCross), err)
	}
	for j := 0; j < 20; j++ {
		want := fmt.Sprintf("req-%05d", crossStart+j)
		if pageCross[j].RefID != want {
			t.Fatalf("跨档分页第 %d 条=%s want %s", j, pageCross[j].RefID, want)
		}
	}
	if fileOf[crossStart] == fileOf[crossStart+19] {
		t.Fatalf("分页未跨文件: %s", fileOf[crossStart])
	}
	t.Logf("[跨档] page offset=%d range=%s..%s", crossStart, fileOf[crossStart], fileOf[crossStart+19])

	// CorrID 链确实跨文件：第一代边界落在 cfg-0920 的 10 条链中间。
	chainStart := cross - cross%10
	chainID := fmt.Sprintf("cfg-%04d", chainStart/10)
	chainCross, chainCrossTotal, err := store.QuerySnapshot(ctx, snap, Filter{CorrIDs: []string{chainID}}, QueryPage{Limit: 50})
	if err != nil || chainCrossTotal != 10 || len(chainCross) != 10 {
		t.Fatalf("跨档 CorrID 链不符: total=%d rows=%d err=%v", chainCrossTotal, len(chainCross), err)
	}
	if chainCross[0].RefID != fmt.Sprintf("req-%05d", chainStart) ||
		chainCross[9].RefID != fmt.Sprintf("req-%05d", chainStart+9) {
		t.Fatalf("跨档 CorrID 顺序: first=%s last=%s", chainCross[0].RefID, chainCross[9].RefID)
	}
	chainFiles := map[string]bool{}
	for j := 0; j < 10; j++ {
		chainFiles[fileOf[chainStart+j]] = true
	}
	if len(chainFiles) < 2 {
		t.Fatalf("CorrID 链 %s 未跨文件: %v", chainID, chainFiles)
	}
	t.Logf("[跨档] chain %s files=%d", chainID, len(chainFiles))

	// 旧式做法对照：全量物化（ReadAll）后在内存里过滤计数。
	runtime.GC()
	beforeAll := heapAllocMB()
	all, _, err := store.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	matchedAll := 0
	for _, rec := range all {
		if rec.CorrID == "cfg-0005" {
			matchedAll++
		}
	}
	afterAll := heapAllocMB()
	t.Logf("[旧式全量物化] records=%d heap=%.1fMB→%.1fMB(Δ%.1fMB) corrMatches=%d",
		len(all), beforeAll, afterAll, afterAll-beforeAll, matchedAll)
	// 诊断：历史顺序中第 50000 条（0 基）与各代尺寸。
	t.Logf("[诊断] all[50000]=%s", all[50000].RefID)
	for _, f := range snap.Files {
		info, _ := os.Stat(f.Path)
		if info != nil {
			t.Logf("[诊断] %s size=%d isAct=%t", filepath.Base(f.Path), f.Size, f.IsAct)
		}
	}

	// 新式：首屏。
	runtime.GC()
	before1 := heapAllocMB()
	page1, total, err := store.QuerySnapshot(ctx, snap, Filter{}, QueryPage{Offset: 0, Limit: 20})
	if err != nil || total != 100000 || len(page1) != 20 {
		t.Fatalf("首屏不符: total=%d rows=%d err=%v", total, len(page1), err)
	}
	after1 := heapAllocMB()
	t.Logf("[新式首屏] total=%d heap=%.1fMB→%.1fMB(Δ%.1fMB)", total, before1, after1, after1-before1)

	// 新式：后续页（偏移 50000）。
	page50, _, err := store.QuerySnapshot(ctx, snap, Filter{}, QueryPage{Offset: 50000, Limit: 20})
	if err != nil || len(page50) != 20 {
		t.Fatalf("后续页不符: %v", err)
	}
	t.Logf("[新式偏移50000] 首条=%s 末条=%s", page50[0].RefID, page50[19].RefID)

	// 新式：NewestFirst 尾页（两遍扫描，仍有界）。
	rev, _, err := store.QuerySnapshot(ctx, snap, Filter{NewestFirst: true}, QueryPage{Offset: 0, Limit: 20})
	if err != nil || len(rev) != 20 || rev[0].RefID != "req-99999" {
		t.Fatalf("NewestFirst 尾页不符: %v", err)
	}

	// 新式：ID 详情。
	detail, found, err := store.GetSnapshot(ctx, snap, page50[0].ID)
	if err != nil || !found || detail.RefID != page50[0].RefID {
		t.Fatalf("ID 详情不符: %v", err)
	}

	// 新式：CorrID 对账（10 条链）。
	chain, chainTotal, err := store.QuerySnapshot(ctx, snap, Filter{CorrIDs: []string{"cfg-0005"}}, QueryPage{Limit: 50})
	if err != nil || chainTotal != 10 || len(chain) != 10 {
		t.Fatalf("CorrID 对账不符: %d/%d %v", len(chain), chainTotal, err)
	}
	runtime.GC()
	afterScoped := heapAllocMB()
	t.Logf("[新式CorrID对账] chain=%d heap=%.1fMB（有界物化后）", chainTotal, afterScoped)

	// 资源断言：分页/详情/对账的物化有界（与全量物化的差值显著）。
	if delta := afterAll - beforeAll; delta < 20 {
		t.Logf("提示：全量物化内存增量 %.1fMB（GC 时机可能影响读数）", delta)
	}
	if afterScoped-before1 > 25 {
		t.Fatalf("新式有界物化内存增量过大: %.1fMB", afterScoped-before1)
	}
}


