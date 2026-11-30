package audit

// G107 · aborted 清理前计划内归档还原核验的常规套件回归
// （与 review-2d49e92f overlay 等价并扩展缺口链与矛盾进度场景）。

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"opstool/internal/core"
)

// TestAuditG107AbortedRequiresPlannedArchives：aborted WAL 清理前必须
// 确认计划能证明原先存在的归档（移位源 + 移入 .retiring 的最老归档）
// 已还原——缺失 → ErrStorage 且逐文件不变；有缺口的合法链仅要求计划
// 能证明的归档；合法回滚完成后补删并幂等。
func TestAuditG107AbortedRequiresPlannedArchives(t *testing.T) {
	build := func(t *testing.T, dir string, maxArchives int, records int) (*Store, string, Options, []rotateStep, map[string]string) {
		t.Helper()
		path := filepath.Join(dir, "history.jsonl")
		opts := Options{MaxBytes: 1, MaxArchives: maxArchives}
		store, err := OpenWithOptions(path, opts)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < records; i++ {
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
		expected := map[string]string{}
		for i := 0; i < records; i++ {
			p := path
			if i < records-1 {
				p = path + "." + fmt.Sprintf("%d", records-1-i)
			}
			expected[fmt.Sprintf("run-%03d", i)] = sha(p)
		}
		return store, path, opts, plan, expected
	}

	// 场景 a（overlay 等价）：两代满保留，.1（移位源）缺失 → 拒绝。
	store, path, opts, plan, _ := build(t, t.TempDir(), 2, 3)
	if len(plan) != 5 || plan[2].From != store.archiveName(1) {
		t.Fatalf("计划应标明原 .1 归档: %+v", plan)
	}
	if err := store.writeRotateJournal(&rotateJournal{
		Version: rotateJournalVersion, Phase: rotatePhaseAborted,
		Steps: plan, Done: 3, RollbackDone: 4,
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(store.archiveName(1)); err != nil {
		t.Fatal(err)
	}
	journalBefore := g104SHA(t, store.rotateJournalPath())
	s0, openErr := OpenWithOptions(path, opts)
	if s0 != nil {
		s0.Close()
	}
	if !core.IsKind(openErr, core.ErrStorage) {
		t.Fatalf("计划内归档缺失应返回 ErrStorage: %v", openErr)
	}
	if got := g104SHA(t, store.rotateJournalPath()); got != journalBefore {
		t.Fatal("WAL 被改动")
	}
	if _, err := os.Stat(path + ".2"); err != nil {
		t.Fatalf("现存归档应保留: %v", err)
	}

	// 场景 b：全部计划内归档已还原 → 补删并幂等，读回全部保留记录。
	store2, path2, opts2, plan2, expected2 := build(t, t.TempDir(), 2, 3)
	if err := store2.writeRotateJournal(&rotateJournal{
		Version: rotateJournalVersion, Phase: rotatePhaseAborted,
		Steps: plan2, Done: 3, RollbackDone: 4,
	}); err != nil {
		t.Fatal(err)
	}
	// 先执行步 0..2（中断一致），再完成回滚（撤销步 2、1、0）。
	for _, step := range plan2[:3] {
		if err := os.Rename(step.From, step.To); err != nil {
			t.Fatal(err)
		}
	}
	for i := 2; i >= 0; i-- {
		if err := os.Rename(plan2[i].To, plan2[i].From); err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := OpenWithOptions(path2, opts2)
	if err != nil {
		t.Fatalf("回滚一致的 aborted 应补删并打开: %v", err)
	}
	if _, err := os.Stat(store2.rotateJournalPath()); !os.IsNotExist(err) {
		t.Fatalf("aborted 日志应补删: %v", err)
	}
	rows, _, err := reopened.ReadAll()
	if err != nil || len(rows) != 3 || rows[0].RefID != "run-000" {
		t.Fatalf("应读回全部保留记录: %+v err=%v", rows, err)
	}
	for p, ref := range map[string]string{
		path2:        "run-002",
		path2 + ".1": "run-001",
		path2 + ".2": "run-000",
	} {
		if got := g104SHA(t, p); got != expected2[ref] {
			t.Fatalf("恢复后 %s 代 SHA256 不一致", ref)
		}
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	if again, err := OpenWithOptions(path2, opts2); err != nil {
		t.Fatalf("重复打开应幂等: %v", err)
	} else {
		if err := again.Close(); err != nil {
			t.Fatal(err)
		}
	}

	// 场景 c：有缺口的合法链（三代保留、仅 .1 存在）——计划只证明 .1；
	// .1 缺失 → 拒绝。
	store3, path3, opts3, plan3, expected3 := build(t, t.TempDir(), 3, 2)
	if len(plan3) != 3 {
		t.Fatalf("缺口链计划应为 3 步: %+v", plan3)
	}
	if err := store3.writeRotateJournal(&rotateJournal{
		Version: rotateJournalVersion, Phase: rotatePhaseAborted,
		Steps: plan3, Done: 1, RollbackDone: 2,
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(store3.archiveName(1)); err != nil {
		t.Fatal(err)
	}
	if s3, openErr3 := OpenWithOptions(path3, opts3); s3 != nil {
		s3.Close()
		if !core.IsKind(openErr3, core.ErrStorage) {
			t.Fatalf("缺口链计划内归档缺失应返回 ErrStorage: %v", openErr3)
		}
	} else if !core.IsKind(openErr3, core.ErrStorage) {
		t.Fatalf("缺口链计划内归档缺失应返回 ErrStorage: %v", openErr3)
	}
	if _, err := os.Stat(path3); err != nil {
		t.Fatalf("活动文件应保留: %v", err)
	}
	_ = expected3

	// 场景 d：缺口链且计划内归档在（独立场景）→ 补删并幂等。
	store4, path4, opts4, plan4, _ := build(t, t.TempDir(), 3, 2)
	if err := store4.writeRotateJournal(&rotateJournal{
		Version: rotateJournalVersion, Phase: rotatePhaseAborted,
		Steps: plan4, Done: 1, RollbackDone: 2,
	}); err != nil {
		t.Fatal(err)
	}
	reopened3, err := OpenWithOptions(path4, opts4)
	if err != nil {
		t.Fatalf("计划内归档在时应正常打开: %v", err)
	}
	rows3, _, err := reopened3.ReadAll()
	if err != nil || len(rows3) != 2 || rows3[0].RefID != "run-000" {
		t.Fatalf("应读回保留记录: %+v err=%v", rows3, err)
	}
	if _, err := os.Stat(store4.rotateJournalPath()); !os.IsNotExist(err) {
		t.Fatalf("aborted 日志应补删: %v", err)
	}
	if err := reopened3.Close(); err != nil {
		t.Fatal(err)
	}
	// 重复打开幂等。
	if again, err := OpenWithOptions(path4, opts4); err != nil {
		t.Fatalf("重复打开应幂等: %v", err)
	} else {
		if err := again.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// TestAuditG107AbortedRequiresRegularRestoredFiles：aborted WAL 清理前
// 活动文件与计划要求归位的归档必须是普通文件——目录占位（真实内容
// 被移走）不能证明已还原 → Open 返回 ErrStorage、WAL 字节不变；合法
// 回滚完成后的补删与重复打开幂等由 TestAuditG107AbortedRequires
// PlannedArchives 场景 b/d 覆盖。
func TestAuditG107AbortedRequiresRegularRestoredFiles(t *testing.T) {
	for _, entry := range []string{"archive", "active"} {
		t.Run(entry, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "history.jsonl")
			opts := Options{MaxBytes: 1, MaxArchives: 2}
			s, err := OpenWithOptions(path, opts)
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 3; i++ {
				if err := s.Append(recordLine(i)); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			steps, err := s.rotatePlanLocked()
			if err != nil {
				t.Fatal(err)
			}
			if err := s.writeRotateJournal(&rotateJournal{
				Version: rotateJournalVersion, Phase: rotatePhaseAborted,
				Steps: steps, Done: 3, RollbackDone: 4,
			}); err != nil {
				t.Fatal(err)
			}
			wal := s.rotateJournalPath()
			before, err := os.ReadFile(wal)
			if err != nil {
				t.Fatal(err)
			}
			restored := path
			if entry == "archive" {
				restored = s.archiveName(1)
			}
			displaced := filepath.Join(dir, "retained-records.jsonl")
			if err := os.Rename(restored, displaced); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(restored, 0o700); err != nil {
				t.Fatal(err)
			}
			opened, openErr := OpenWithOptions(path, opts)
			if opened != nil {
				opened.Close()
			}
			after, readErr := os.ReadFile(wal)
			if !core.IsKind(openErr, core.ErrStorage) || readErr != nil || !bytes.Equal(before, after) {
				t.Fatalf("目录不能证明已还原: openErr=%v walReadErr=%v walUnchanged=%v",
					openErr, readErr, bytes.Equal(before, after))
			}
			// 真实内容仍在（被移位的记录文件原样保留）。
			if _, err := os.Stat(displaced); err != nil {
				t.Fatalf("被移位的真实内容应保留: %v", err)
			}
		})
	}
}
