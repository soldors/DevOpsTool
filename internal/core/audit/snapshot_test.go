package audit

// G96 · 快照检索回归：一致性、失效刷新、取消、Limit<=0、同时间戳。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func snapFixture(t *testing.T, records int, maxBytes int64) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := OpenWithOptions(filepath.Join(dir, "history.jsonl"), Options{MaxBytes: maxBytes, MaxArchives: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	for i := 0; i < records; i++ {
		rec := Record{Module: ModuleAPI, Action: "http-request",
			RefID: fmt.Sprintf("req-%05d", i), CorrID: fmt.Sprintf("cfg-%04d", i/10),
			State: "succeeded", Target: "t"}
		if err := store.Append(rec); err != nil {
			t.Fatal(err)
		}
	}
	return store, dir
}

// TestSnapshotPaginationStability：快照建立后继续追加/触发轮转，
// 同一快照的重复分页结果保持一致（不漏行、不重复行）。
func TestSnapshotPaginationStability(t *testing.T) {
	store, _ := snapFixture(t, 30, 1<<20)
	snap := store.TakeSnapshot()
	if len(snap.Files) == 0 {
		t.Fatal("快照为空")
	}
	// 快照后追加更多记录并触发轮转（超出阈值）。
	for i := 30; i < 80; i++ {
		if err := store.Append(Record{Module: ModuleAPI, Action: "http-request",
			RefID: fmt.Sprintf("req-%05d", i), State: "succeeded", Target: "t"}); err != nil {
			t.Fatal(err)
		}
	}
	// 同一快照两次分页一致。
	page1, total1, err := store.QuerySnapshot(context.Background(), snap, Filter{}, QueryPage{Offset: 0, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	page2, total2, err := store.QuerySnapshot(context.Background(), snap, Filter{}, QueryPage{Offset: 10, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if total1 != 30 || total2 != 30 {
		t.Fatalf("快照 total 应冻结在 30: %d/%d", total1, total2)
	}
	if len(page1) != 10 || len(page2) != 10 {
		t.Fatalf("当页行数不符: %d/%d", len(page1), len(page2))
	}
	if page1[0].RefID != "req-00000" || page2[0].RefID != "req-00010" {
		t.Fatalf("稳定排序不符: %s / %s", page1[0].RefID, page2[0].RefID)
	}
	// 页间无重叠、无缺失。
	if page1[9].RefID == page2[0].RefID {
		t.Fatal("页间重叠")
	}
	// NewestFirst 反转当页顺序（同快照）。
	rev, _, err := store.QuerySnapshot(context.Background(), snap, Filter{NewestFirst: true}, QueryPage{Offset: 0, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if rev[0].RefID != "req-00029" {
		t.Fatalf("NewestFirst 不符: %s", rev[0].RefID)
	}
}

// TestSnapshotInvalidationRefresh：归档被移出保留范围（清理）或被移位
// → 快照失效并明确提示刷新；不静默漏行。
func TestSnapshotInvalidationRefresh(t *testing.T) {
	store, dir := snapFixture(t, 20, 64) // 小阈值 → 快照含真实归档
	snap := store.TakeSnapshot()
	archives := 0
	for _, f := range snap.Files {
		if !f.IsAct {
			archives++
		}
	}
	if archives == 0 {
		t.Fatal("快照应包含归档代")
	}
	// 删除快照内的一个归档文件（模拟被保留清理移出）→ 两个入口都提示刷新。
	for _, f := range snap.Files {
		if !f.IsAct {
			if err := os.Remove(f.Path); err == nil {
				if _, _, qErr := store.QuerySnapshot(context.Background(), snap, Filter{}, QueryPage{Limit: 5}); qErr == nil ||
					!strings.Contains(qErr.Error(), "快照已失效") {
					t.Fatalf("归档移出应明确提示刷新: %v", qErr)
				}
				if _, _, dErr := store.GetSnapshot(context.Background(), snap, "x"); dErr == nil ||
					!strings.Contains(dErr.Error(), "快照已失效") {
					t.Fatalf("详情查询同样应提示刷新: %v", dErr)
				}
				break
			}
		}
	}
	// 刷新快照后恢复正常。
	fresh := store.TakeSnapshot()
	if _, _, err := store.QuerySnapshot(context.Background(), fresh, Filter{}, QueryPage{Limit: 5}); err != nil {
		t.Fatalf("刷新后查询应恢复: %v", err)
	}
	_ = dir
}

// TestSnapshotLimitZeroSemantics：Limit<=0 保留现有语义（仅 total）。
func TestSnapshotLimitZeroSemantics(t *testing.T) {
	store, _ := snapFixture(t, 12, 1<<20)
	snap := store.TakeSnapshot()
	rows, total, err := store.QuerySnapshot(context.Background(), snap, Filter{}, QueryPage{Limit: 0})
	if err != nil {
		t.Fatal(err)
	}
	if total != 12 || len(rows) != 0 {
		t.Fatalf("Limit=0 应仅返回 total: %d/%d", len(rows), total)
	}
}

// TestSnapshotCancel：ctx 取消在扫描边界生效。
func TestSnapshotCancel(t *testing.T) {
	store, _ := snapFixture(t, 200, 1<<20)
	snap := store.TakeSnapshot()
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 立即取消
	_, _, err := store.QuerySnapshot(ctx, snap, Filter{}, QueryPage{Limit: 10})
	if err == nil || !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("取消应生效: %v", err)
	}
	// 详情同样取消。
	if _, _, err := store.GetSnapshot(ctx, snap, "x"); err == nil {
		t.Fatal("详情取消应生效")
	}
}

// TestSnapshotListDetailConsistency：列表里出现的 ID 详情必查得到；
// CorrID 对账取回整条重试链。
func TestSnapshotListDetailConsistency(t *testing.T) {
	store, _ := snapFixture(t, 40, 1<<20)
	snap := store.TakeSnapshot()
	rows, total, err := store.QuerySnapshot(context.Background(), snap, Filter{}, QueryPage{Limit: 100})
	if err != nil || total != 40 {
		t.Fatalf("查询不符: %d/%d %v", total, len(rows), err)
	}
	for _, row := range rows {
		detail, found, err := store.GetSnapshot(context.Background(), snap, row.ID)
		if err != nil || !found || detail.ID != row.ID {
			t.Fatalf("列表记录 %s 详情缺失或不一致: %v", row.ID, err)
		}
	}
	// CorrID 对账：cfg-0000 链含 req-00000..req-00009。
	chain, totalChain, err := store.QuerySnapshot(context.Background(), snap,
		Filter{CorrIDs: []string{"cfg-0000"}}, QueryPage{Limit: 50})
	if err != nil || totalChain != 10 || len(chain) != 10 {
		t.Fatalf("CorrID 对账不符: %d/%d %v", len(chain), totalChain, err)
	}
	for i, rec := range chain {
		if rec.RefID != fmt.Sprintf("req-%05d", i) {
			t.Fatalf("链内顺序不符: [%d]=%s", i, rec.RefID)
		}
	}
	// 同时间戳：历史顺序保持（时间戳全部相同时按写入顺序）。
	now := time.Now().UTC()
	for i := 0; i < 10; i++ {
		rec := Record{Module: ModuleAPI, Action: "http-request",
			RefID: fmt.Sprintf("dup-%03d", i), CorrID: "dup-chain",
			State: "succeeded", Target: "t",
			StartedAt: now, FinishedAt: now}
		if err := store.Append(rec); err != nil {
			t.Fatal(err)
		}
	}
	snap2 := store.TakeSnapshot()
	dups, dupTotal, err := store.QuerySnapshot(context.Background(), snap2,
		Filter{CorrIDs: []string{"dup-chain"}}, QueryPage{Limit: 20})
	if err != nil || dupTotal != 10 {
		t.Fatalf("同时间戳记录数不符: %d %v", dupTotal, err)
	}
	for i, rec := range dups {
		if rec.RefID != fmt.Sprintf("dup-%03d", i) {
			t.Fatalf("同时间戳次序应保持写入序: [%d]=%s", i, rec.RefID)
		}
	}
}

// TestSnapshotActiveFileFrozen：快照封顶活动文件——追加不进入已冻结
// 快照（写入边界 = 快照时刻的尺寸）。
func TestSnapshotActiveFileFrozen(t *testing.T) {
	store, _ := snapFixture(t, 5, 1<<20)
	snap := store.TakeSnapshot()
	var active *SnapshotFile
	for i := range snap.Files {
		if snap.Files[i].IsAct {
			active = &snap.Files[i]
		}
	}
	if active == nil || active.Size == 0 {
		t.Fatalf("快照应封顶活动文件: %+v", snap.Files)
	}
	// 追加两条 → 快照 total 仍为 5。
	for i := 0; i < 2; i++ {
		if err := store.Append(Record{Module: ModuleAPI, Action: "http-request",
			RefID: fmt.Sprintf("post-%d", i), State: "succeeded", Target: "t"}); err != nil {
			t.Fatal(err)
		}
	}
	_, total, err := store.QuerySnapshot(context.Background(), snap, Filter{}, QueryPage{Limit: 0})
	if err != nil || total != 5 {
		t.Fatalf("冻结快照不应包含追加: total=%d err=%v", total, err)
	}
}
