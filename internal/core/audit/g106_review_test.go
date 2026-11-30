package audit

// G106 · 三代满保留 WAL 恢复、错误移位顺序负例与 aborted 回滚证据
// 核验的常规套件回归（与 review-bf14c0ec overlay 等价并扩展）。

import (
	"os"
	"path/filepath"
	"testing"

	"opstool/internal/core"
)

// g106Seed3Archives 写入 4 条记录（默认三代满保留布局：
// current=[r3]、.1=[r2]、.2=[r1]、.3=[r0]），返回各代中断前 SHA256。
func g106Seed3Archives(t *testing.T, dir string) (string, Options, map[string]string) {
	t.Helper()
	path := filepath.Join(dir, "history.jsonl")
	opts := Options{MaxBytes: 1} // MaxArchives = 默认 3
	store, err := OpenWithOptions(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if err := store.Append(recordLine(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	sha := func(p string) string { return g104SHA(t, p) }
	expected := map[string]string{
		"run-000": sha(path + ".3"),
		"run-001": sha(path + ".2"),
		"run-002": sha(path + ".1"),
		"run-003": sha(path),
	}
	return path, opts, expected
}

// TestAuditG106DefaultThreeArchivesRecoverValidWAL：默认三代满保留场景，
// 生产计划（.2→.3、.1→.2 严格降序）生成的 WAL 在首次移位前、完成部分
// 移位后、提交后清理前均可恢复；提交前核对全部原记录顺序及逐代
// SHA256；提交后只执行原定保留淘汰；错误移位顺序的 WAL 被拒绝且现场
// 逐字节不变。
func TestAuditG106DefaultThreeArchivesRecoverValidWAL(t *testing.T) {
	// 阶段 A：完成部分移位后中断 → 回滚零丢失。
	dirA := t.TempDir()
	path, opts, expected := g106Seed3Archives(t, dirA)
	store, err := OpenWithOptions(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := store.rotatePlanLocked()
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != 6 {
		t.Fatalf("三代满保留计划应为 6 步: %+v", plan)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	j := &rotateJournal{Version: rotateJournalVersion, Phase: rotatePhaseActive, Steps: plan}
	if err := store.writeRotateJournal(j); err != nil {
		t.Fatal(err)
	}
	for i, step := range plan[:3] {
		if err := os.Rename(step.From, step.To); err != nil {
			t.Fatal(err)
		}
		j.Done = i + 1
		if err := store.writeRotateJournal(j); err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := OpenWithOptions(path, opts)
	if err != nil {
		t.Fatalf("合法三代轮转应可恢复: %v", err)
	}
	rows, _, err := reopened.ReadAll()
	if err != nil || len(rows) != 4 {
		t.Fatalf("恢复后应读回 4 条: %d err=%v", len(rows), err)
	}
	for i, row := range rows {
		if row.RefID != recordLine(i).RefID {
			t.Fatalf("顺序不符: [%d]=%s", i, row.RefID)
		}
	}
	// 逐代 SHA256：回滚后布局 current=[r3]、.1=[r2]、.2=[r1]、.3=[r0]。
	for p, ref := range map[string]string{
		path:        "run-003",
		path + ".1": "run-002",
		path + ".2": "run-001",
		path + ".3": "run-000",
	} {
		if got := g104SHA(t, p); got != expected[ref] {
			t.Fatalf("恢复后 %s 代 SHA256 不一致: %s != %s", ref, got, expected[ref])
		}
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}

	// 阶段 B：首次移位前中断（仅 WAL 存在）→ 布局原样、日志补删。
	dirB := t.TempDir()
	pathB, optsB, _ := g106Seed3Archives(t, dirB)
	storeB, err := OpenWithOptions(pathB, optsB)
	if err != nil {
		t.Fatal(err)
	}
	planB, err := storeB.rotatePlanLocked()
	if err != nil {
		t.Fatal(err)
	}
	if err := storeB.Close(); err != nil {
		t.Fatal(err)
	}
	if err := storeB.writeRotateJournal(&rotateJournal{
		Version: rotateJournalVersion, Phase: rotatePhaseActive, Steps: planB,
	}); err != nil {
		t.Fatal(err)
	}
	reopenedB, err := OpenWithOptions(pathB, optsB)
	if err != nil {
		t.Fatalf("首次移位前的 WAL 应可恢复: %v", err)
	}
	rowsB, _, err := reopenedB.ReadAll()
	if err != nil || len(rowsB) != 4 || rowsB[0].RefID != "run-000" {
		t.Fatalf("布局应原样: %d err=%v", len(rowsB), err)
	}
	if _, err := os.Stat(storeB.rotateJournalPath()); !os.IsNotExist(err) {
		t.Fatalf("空转 WAL 应补删: %v", err)
	}
	reopenedB.Close()

	// 阶段 C：提交后清理前中断 → 只执行原定保留淘汰。
	dirC := t.TempDir()
	pathC, optsC, _ := g106Seed3Archives(t, dirC)
	storeC, err := OpenWithOptions(pathC, optsC)
	if err != nil {
		t.Fatal(err)
	}
	planC, err := storeC.rotatePlanLocked()
	if err != nil {
		t.Fatal(err)
	}
	if err := storeC.Close(); err != nil {
		t.Fatal(err)
	}
	if err := storeC.writeRotateJournal(&rotateJournal{
		Version: rotateJournalVersion, Phase: rotatePhaseActive, Steps: planC, Done: 5,
	}); err != nil {
		t.Fatal(err)
	}
	for _, step := range planC[:5] {
		if err := os.Rename(step.From, step.To); err != nil {
			t.Fatal(err)
		}
	}
	reopenedC, err := OpenWithOptions(pathC, optsC)
	if err != nil {
		t.Fatalf("提交后中断应只执行保留清理: %v", err)
	}
	defer reopenedC.Close()
	if _, err := os.Stat(pathC + ".retiring"); !os.IsNotExist(err) {
		t.Fatalf("保留清理应执行: %v", err)
	}
	rowsC, _, err := reopenedC.ReadAll()
	if err != nil || len(rowsC) != 3 ||
		rowsC[0].RefID != "run-001" || rowsC[1].RefID != "run-002" || rowsC[2].RefID != "run-003" {
		t.Fatalf("提交后应按保留策略保留 3 条: %+v err=%v", rowsC, err)
	}

	// 负例：错误移位顺序（升序）→ 拒绝且现场逐字节不变。
	dirN := t.TempDir()
	pathN, optsN, _ := g106Seed3Archives(t, dirN)
	storeN, err := OpenWithOptions(pathN, optsN)
	if err != nil {
		t.Fatal(err)
	}
	planN, err := storeN.rotatePlanLocked()
	if err != nil {
		t.Fatal(err)
	}
	if err := storeN.Close(); err != nil {
		t.Fatal(err)
	}
	bad := append([]rotateStep{}, planN...)
	bad[2], bad[3] = bad[3], bad[2] // 升序：.1→.2 先于 .2→.3
	if err := storeN.writeRotateJournal(&rotateJournal{
		Version: rotateJournalVersion, Phase: rotatePhaseActive, Steps: bad, Done: 3,
	}); err != nil {
		t.Fatal(err)
	}
	for _, step := range bad[:3] {
		if err := os.Rename(step.From, step.To); err != nil {
			t.Fatal(err)
		}
	}
	files := []string{storeN.rotateJournalPath(), storeN.rotatePendingPath(),
		storeN.rotateRetiringPath(), pathN + ".2", pathN + ".1"}
	before := map[string]string{}
	for _, p := range files {
		before[p] = g104SHA(t, p)
	}
	sN, openErr := OpenWithOptions(pathN, optsN)
	if sN != nil {
		sN.Close()
	}
	if !core.IsKind(openErr, core.ErrStorage) {
		t.Fatalf("错误移位顺序应返回 ErrStorage: %v", openErr)
	}
	for _, p := range files {
		if got := g104SHA(t, p); got != before[p] {
			t.Fatalf("负例现场被改动: %s", p)
		}
	}
}

// TestAuditG106AbortedJournalEvidence：aborted WAL 仅在回滚证据一致时
// 清理——未还原活动文件、残留归档材料或回滚进度矛盾 → ErrStorage 且
// 逐文件 SHA256 不变；合法"回滚已完成但日志未删"冷重开补删且幂等。
func TestAuditG106AbortedJournalEvidence(t *testing.T) {
	build2 := func(t *testing.T, dir string) (*Store, string, Options, []rotateStep, map[string]string) {
		t.Helper()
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
		plan, err := store.rotatePlanLocked()
		if err != nil {
			t.Fatal(err)
		}
		sha := func(p string) string { return g104SHA(t, p) }
		expected := map[string]string{
			"run-000": sha(path + ".2"),
			"run-001": sha(path + ".1"),
			"run-002": sha(path),
		}
		return store, path, opts, plan, expected
	}

	// 场景 a：aborted 但活动文件未还原（overlay 等价）。
	store, path, opts, plan, _ := build2(t, t.TempDir())
	if err := store.writeRotateJournal(&rotateJournal{
		Version: rotateJournalVersion, Phase: rotatePhaseAborted, Steps: plan, Done: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, store.rotatePendingPath()); err != nil {
		t.Fatal(err)
	}
	journalBefore := g104SHA(t, store.rotateJournalPath())
	s0, openErr := OpenWithOptions(path, opts)
	if s0 != nil {
		s0.Close()
	}
	if !core.IsKind(openErr, core.ErrStorage) {
		t.Fatalf("aborted 与未还原活动文件矛盾应返回 ErrStorage: %v", openErr)
	}
	if got := g104SHA(t, store.rotateJournalPath()); got != journalBefore {
		t.Fatal("WAL 被改动")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("不应创建新活动文件: %v", err)
	}

	// 场景 b：aborted 且 .retiring 残留。
	store2, path2, opts2, plan2, _ := build2(t, t.TempDir())
	if err := store2.writeRotateJournal(&rotateJournal{
		Version: rotateJournalVersion, Phase: rotatePhaseAborted, Steps: plan2, Done: 2,
	}); err != nil {
		t.Fatal(err)
	}
	for _, step := range plan2[:2] {
		if err := os.Rename(step.From, step.To); err != nil {
			t.Fatal(err)
		}
	}
	s2, err2 := OpenWithOptions(path2, opts2)
	if s2 != nil {
		s2.Close()
	}
	if !core.IsKind(err2, core.ErrStorage) {
		t.Fatalf("aborted 与 .retiring 残留矛盾应返回 ErrStorage: %v", err2)
	}
	if _, err := os.Stat(path2 + ".retiring"); err != nil {
		t.Fatalf("恢复材料应保留: %v", err)
	}

	// 场景 c：回滚进度矛盾（aborted 但 RD 未达全部处理）。
	store3, path3, opts3, plan3, _ := build2(t, t.TempDir())
	if err := store3.writeRotateJournal(&rotateJournal{
		Version: rotateJournalVersion, Phase: rotatePhaseAborted, Steps: plan3, Done: 2, RollbackDone: 1,
	}); err != nil {
		t.Fatal(err)
	}
	s3, err3 := OpenWithOptions(path3, opts3)
	if s3 != nil {
		s3.Close()
	}
	if !core.IsKind(err3, core.ErrStorage) {
		t.Fatalf("aborted 回滚进度矛盾应返回 ErrStorage: %v", err3)
	}

	// 场景 d：合法"回滚已完成但日志未删"→ 冷重开补删并幂等。
	store4, path4, opts4, plan4, expected4 := build2(t, t.TempDir())
	if err := store4.writeRotateJournal(&rotateJournal{
		Version: rotateJournalVersion, Phase: rotatePhaseAborted, Steps: plan4, Done: 2, RollbackDone: 3,
	}); err != nil {
		t.Fatal(err)
	}
	// 先执行步 0、1（与提交前中断一致），再手工完成回滚（撤销步 1、步 0）。
	for _, step := range plan4[:2] {
		if err := os.Rename(step.From, step.To); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(store4.rotateRetiringPath(), path4+".2"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(store4.rotatePendingPath(), path4); err != nil {
		t.Fatal(err)
	}
	reopened4, err := OpenWithOptions(path4, opts4)
	if err != nil {
		t.Fatalf("合法 aborted 应补删日志并打开: %v", err)
	}
	if _, err := os.Stat(store4.rotateJournalPath()); !os.IsNotExist(err) {
		t.Fatalf("aborted 日志应被补删: %v", err)
	}
	rows4, _, err := reopened4.ReadAll()
	if err != nil || len(rows4) != 3 || rows4[0].RefID != "run-000" {
		t.Fatalf("回滚后应读回 3 条: %+v err=%v", rows4, err)
	}
	for p, ref := range map[string]string{
		path4:        "run-002",
		path4 + ".1": "run-001",
		path4 + ".2": "run-000",
	} {
		if got := g104SHA(t, p); got != expected4[ref] {
			t.Fatalf("恢复后 %s 代 SHA256 不一致", ref)
		}
	}
	if err := reopened4.Close(); err != nil {
		t.Fatal(err)
	}
	// 重复打开幂等。
	again, err := OpenWithOptions(path4, opts4)
	if err != nil {
		t.Fatalf("重复打开应成功: %v", err)
	}
	if err := again.Close(); err != nil {
		t.Fatal(err)
	}
}
