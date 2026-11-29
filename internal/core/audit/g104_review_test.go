package audit

// G104 · 旧版恢复证据判定、读取接口恢复状态检查与 RecordOnce 恢复前置
// 的常规套件回归（与 review-b83e202b overlay 等价并扩展）。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"opstool/internal/core"
)

// g104SHA 读取文件 SHA256（缺失文件返回 "missing" 标记）。
func g104SHA(t *testing.T, path string) string {
	t.Helper()
	sum, err := fileSHA256Hex(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "missing"
		}
		t.Fatal(err)
	}
	return sum
}

// blockG104Rotation 注入提交与回滚双重失败，制造恢复未完成现场。
func blockG104Rotation(t *testing.T, store *Store, path string) {
	t.Helper()
	store.SetReplaceFileForTest(func(from, to string) error {
		if (from == path+".pending" && to == path+".1") ||
			(from == path+".2" && to == path+".1") {
			return errors.New("injected rotation and rollback failure")
		}
		return os.Rename(from, to)
	})
	if err := store.Append(recordLine(3)); !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("expected pending recovery, got %v", err)
	}
}

// TestAuditG104LegacyPartialRollbackPreservesRetiring：旧版部分回滚现场
// （归档撤销失败、活动文件已还原）→ Open 返回 ErrStorage，.retiring 与
// 其他文件逐字节不变；补齐可信证据（完成提交布局）后恢复继续，保留
// 清理按原定策略执行。
func TestAuditG104LegacyPartialRollbackPreservesRetiring(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")
	opts := Options{MaxBytes: 1, MaxArchives: 2}
	store, err := OpenWithOptions(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := store.Append(recordLine(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	// 旧版部分回滚现场：两条归档撤销失败、活动文件已还原。
	for _, move := range [][2]string{
		{path + ".2", path + ".retiring"},
		{path + ".1", path + ".2"},
	} {
		if err := os.Rename(move[0], move[1]); err != nil {
			t.Fatal(err)
		}
	}
	files := []string{path, path + ".2", path + ".retiring"}
	before := map[string]string{}
	for _, p := range files {
		before[p] = g104SHA(t, p)
	}
	reopened, openErr := OpenWithOptions(path, opts)
	if reopened != nil {
		reopened.Close()
	}
	if !core.IsKind(openErr, core.ErrStorage) {
		t.Fatalf("证据不足的旧版现场应返回 ErrStorage: %v", openErr)
	}
	for _, p := range files {
		if got := g104SHA(t, p); got != before[p] {
			t.Fatalf("现场被改动: %s", p)
		}
	}
	// 补齐可信证据：完成提交布局（活动文件让位 .1，归档链完整）。
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	reopened2, err := OpenWithOptions(path, opts)
	if err != nil {
		t.Fatalf("补齐证据后应继续恢复: %v", err)
	}
	defer reopened2.Close()
	if _, err := os.Stat(path + ".retiring"); !os.IsNotExist(err) {
		t.Fatalf("可信证据下的保留清理应执行: %v", err)
	}
	rows, _, err := reopened2.ReadAll()
	if err != nil || len(rows) != 2 ||
		rows[0].RefID != "run-001" || rows[1].RefID != "run-002" {
		t.Fatalf("提交后的保留布局应保留 2 条: %+v err=%v", rows, err)
	}
}

// TestAuditG104LegacyCommittedCleanupWithEvidence：无日志的旧版"已提交、
// 清理未完成"现场（活动文件缺失、归档链完整、.retiring 在）→ 证据充分，
// 正常执行保留清理并读回提交后的记录。
func TestAuditG104LegacyCommittedCleanupWithEvidence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")
	store, err := OpenWithOptions(path, Options{MaxBytes: 1, MaxArchives: 2})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := store.Append(recordLine(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	for _, move := range [][2]string{
		{path, path + ".pending"},
		{path + ".2", path + ".retiring"},
		{path + ".1", path + ".2"},
		{path + ".pending", path + ".1"},
	} {
		if err := os.Rename(move[0], move[1]); err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := OpenWithOptions(path, Options{MaxBytes: 1, MaxArchives: 2})
	if err != nil {
		t.Fatalf("证据充分的已提交现场应正常打开: %v", err)
	}
	defer reopened.Close()
	if _, err := os.Stat(path + ".retiring"); !os.IsNotExist(err) {
		t.Fatalf("保留清理应执行: %v", err)
	}
	rows, _, err := reopened.ReadAll()
	if err != nil || len(rows) != 2 ||
		rows[0].RefID != "run-001" || rows[1].RefID != "run-002" {
		t.Fatalf("提交后的保留布局应保留 2 条: %+v err=%v", rows, err)
	}
}

// TestAuditG104ReadersRejectIncompleteLayout：提交与回滚都失败后，同一
// Store 的 ReadAll / Query / Get 均返回可识别状态错误；解除故障并完成
// 恢复后，旧读接口与新快照读回完整历史（逐条核对 ID、顺序、总数）。
func TestAuditG104ReadersRejectIncompleteLayout(t *testing.T) {
	store, path, _ := seedG103(t)
	blockG104Rotation(t, store, path)
	ctx := context.Background()
	if _, _, err := store.ReadAll(); !core.IsKind(err, core.ErrState) {
		t.Fatalf("ReadAll 应返回状态错误: %v", err)
	}
	if _, _, err := store.Query(Filter{}, QueryPage{Limit: 10}); !core.IsKind(err, core.ErrState) {
		t.Fatalf("Query 应返回状态错误: %v", err)
	}
	if _, found, err := store.Get("x"); found || !core.IsKind(err, core.ErrState) {
		t.Fatalf("Get 应返回状态错误: found=%v err=%v", found, err)
	}
	// 解除故障：同一 Store 上重放已存在记录触发恢复（不写入）。
	store.SetReplaceFileForTest(os.Rename)
	if inserted, err := NewService(store).RecordOnce(recordLine(0)); inserted || err != nil {
		t.Fatalf("重放最老归档记录不应写入: inserted=%v err=%v", inserted, err)
	}
	// 旧读接口：完整历史逐条核对。
	rows, _, err := store.ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("恢复后 ReadAll 应读回 3 条: %d err=%v", len(rows), err)
	}
	for i, want := range []string{"run-000", "run-001", "run-002"} {
		if rows[i].RefID != want {
			t.Fatalf("恢复后顺序不符: [%d]=%s want %s", i, rows[i].RefID, want)
		}
	}
	qRows, qTotal, err := store.Query(Filter{}, QueryPage{Limit: 10})
	if err != nil || qTotal != 3 || len(qRows) != 3 || qRows[2].RefID != "run-002" {
		t.Fatalf("恢复后 Query 应读回 3 条: %d err=%v", qTotal, err)
	}
	if got, found, err := store.Get(rows[2].ID); err != nil || !found || got.RefID != "run-002" {
		t.Fatalf("恢复后 Get 应命中: got=%+v found=%v err=%v", got, found, err)
	}
	// 新快照：完整历史。
	snap := store.TakeSnapshot()
	sRows, sTotal, err := store.QuerySnapshot(ctx, snap, Filter{}, QueryPage{Limit: 10})
	if err != nil || sTotal != 3 || len(sRows) != 3 || sRows[0].RefID != "run-000" {
		t.Fatalf("新快照应读回完整历史: %d err=%v", sTotal, err)
	}
}

// TestAuditG104RecordOnceRechecksAfterRecovery：RecordOnce 在同一锁内
// 先完成恢复再去重——冷缓存与已预热缓存、重放最老归档/活动文件记录
// 均不重复；恢复失败时旧文件与材料保持原样；成功恢复后新 RefID 恰好
// 写入一次。
func TestAuditG104RecordOnceRechecksAfterRecovery(t *testing.T) {
	store, path, _ := seedG103(t)
	sha := func() map[string]string {
		out := map[string]string{}
		for _, p := range []string{path + ".pending", path + ".2", path + ".retiring"} {
			out[p] = g104SHA(t, p)
		}
		return out
	}
	// 预热去重键缓存（恢复前的完整布局）。
	if !NewService(store).Recorded(ModuleSQL, "run-002") {
		t.Fatal("预热 Recorded 应命中")
	}
	blockG104Rotation(t, store, path)
	// 恢复仍失败：明确错误（恢复路径分类 ErrStorage）+ 材料逐字节原样。
	before := sha()
	if inserted, err := NewService(store).RecordOnce(recordLine(2)); inserted || err == nil ||
		!core.IsKind(err, core.ErrStorage) {
		t.Fatalf("恢复失败时 RecordOnce 应返回分类错误: inserted=%v err=%v", inserted, err)
	}
	for p, want := range before {
		if got := g104SHA(t, p); got != want {
			t.Fatalf("恢复失败时现场被改动: %s", p)
		}
	}
	// 解除故障：冷缓存路径——重放 run-002（恢复材料中的原记录）。
	store.SetReplaceFileForTest(os.Rename)
	svc := NewService(store)
	inserted, err := svc.RecordOnce(recordLine(2))
	if inserted || err != nil {
		t.Fatalf("重放 run-002 不应写入: inserted=%v err=%v", inserted, err)
	}
	// 已预热缓存路径：重放活动文件与最老归档中的记录均不重复。
	if !svc.Recorded(ModuleSQL, "run-001") {
		t.Fatal("恢复后 Recorded 应命中 run-001")
	}
	if inserted, err := svc.RecordOnce(recordLine(1)); inserted || err != nil {
		t.Fatalf("重放 run-001 不应写入: inserted=%v err=%v", inserted, err)
	}
	if inserted, err := svc.RecordOnce(recordLine(0)); inserted || err != nil {
		t.Fatalf("重放最老归档 run-000 不应写入: inserted=%v err=%v", inserted, err)
	}
	// 不发生额外轮转或写入：仍是 3 条、run-002 恰好一条。
	rows, _, err := store.ReadAll()
	if err != nil || len(rows) != 3 {
		t.Fatalf("重放后应仍为 3 条: %d err=%v", len(rows), err)
	}
	count := 0
	for _, row := range rows {
		if row.RefID == "run-002" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("run-002 副本数应为 1: %d", count)
	}
	// 成功恢复后新 RefID 恰好写入一次。
	if inserted, err := svc.RecordOnce(recordLine(9)); !inserted || err != nil {
		t.Fatalf("新 RefID 应写入一次: inserted=%v err=%v", inserted, err)
	}
	if inserted, err := svc.RecordOnce(recordLine(9)); inserted || err != nil {
		t.Fatalf("新 RefID 重放不应再写入: inserted=%v err=%v", inserted, err)
	}
	rows, _, err = store.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	count = 0
	for _, row := range rows {
		if row.RefID == "run-009" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("run-009 副本数应为 1: %d", count)
	}
}
