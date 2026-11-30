package audit

// G105 · 快照实例绑定、导出目标保护与 WAL 完整校验的常规套件回归
// （与 review-e197de7b overlay 等价并扩展）。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
)

// TestAuditG105SnapshotBoundToStoreInstance：同一路径关闭、轮转并重新
// 打开后，旧快照在查询、详情和导出入口均被拒绝；同代次的独立 Store
// 之间也不得互用；新快照返回正确数据；同 Store 普通追加按原冻结范围
// 读取。
func TestAuditG105SnapshotBoundToStoreInstance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	opts := Options{MaxBytes: 1, MaxArchives: 2}
	open := func() *Store {
		t.Helper()
		store, err := OpenWithOptions(path, opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { store.Close() })
		return store
	}
	closeStore := func(store *Store) {
		t.Helper()
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
	}
	seed := open()
	for i := 0; i < 2; i++ {
		if err := seed.Append(recordLine(i)); err != nil {
			t.Fatal(err)
		}
	}
	closeStore(seed)
	old := open()
	snap := old.TakeSnapshot()
	closeStore(old)
	writer := open()
	if err := writer.Append(recordLine(2)); err != nil {
		t.Fatal(err)
	}
	closeStore(writer)
	newOwner := open()
	ctx := context.Background()
	// 跨重开快照：查询/详情/导出全部拒绝。
	if _, _, err := newOwner.QuerySnapshot(ctx, snap, Filter{}, QueryPage{Limit: 10}); !core.IsKind(err, core.ErrState) {
		t.Fatalf("跨重开快照查询应拒绝: %v", err)
	}
	if _, found, err := newOwner.GetSnapshot(ctx, snap, "x"); found || !core.IsKind(err, core.ErrState) {
		t.Fatalf("跨重开快照详情应拒绝: found=%v err=%v", found, err)
	}
	if _, err := newOwner.ExportAudit(ctx, snap, Filter{},
		ExportOptions{Format: ExportJSONL, Dest: filepath.Join(t.TempDir(), "old.jsonl")}); !core.IsKind(err, core.ErrState) {
		t.Fatalf("跨重开快照导出应拒绝: %v", err)
	}
	// 同代次独立实例也不得互用：构造"同代次、不同实例归属"的快照。
	if err := newOwner.Close(); err != nil {
		t.Fatal(err)
	}
	other, err := OpenWithOptions(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	foreign := Snapshot{Owner: newInstanceID(), Generation: other.snapshotGeneration(),
		Files: snap.Files}
	// other 与 newOwner 是不同实例（即使代次恰好相同）。
	if _, _, err := other.QuerySnapshot(ctx, foreign, Filter{}, QueryPage{Limit: 10}); !core.IsKind(err, core.ErrState) {
		t.Fatalf("跨实例同代次快照应拒绝: %v", err)
	}
	// 旧实例的快照对新实例同样失效（以 other 自身新快照对照）。
	if _, _, err := other.QuerySnapshot(ctx, snap, Filter{}, QueryPage{Limit: 10}); !core.IsKind(err, core.ErrState) {
		t.Fatalf("跨重开旧快照对新实例应拒绝: %v", err)
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	newOwner, err = OpenWithOptions(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { newOwner.Close() })
	if newOwner.instance == other.instance {
		t.Fatal("实例标识应随重开变化")
	}
	// 新快照正确。
	rows, total, err := newOwner.QuerySnapshot(ctx, newOwner.TakeSnapshot(), Filter{}, QueryPage{Limit: 10})
	if err != nil || total != 3 || len(rows) != 3 ||
		rows[0].RefID != "run-000" || rows[1].RefID != "run-001" || rows[2].RefID != "run-002" {
		t.Fatalf("新快照应读回 3 条: %v total=%d err=%v", rows, total, err)
	}
	// 同 Store 普通追加（无轮转）按原冻结字节范围读取：追加不进入
	// 冻结范围，快照保持有效。
	plain, err := OpenWithOptions(filepath.Join(t.TempDir(), "history.jsonl"),
		Options{MaxBytes: 10 << 20, MaxArchives: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	for i := 0; i < 3; i++ {
		if err := plain.Append(recordLine(i)); err != nil {
			t.Fatal(err)
		}
	}
	frozen := plain.TakeSnapshot()
	if err := plain.Append(recordLine(3)); err != nil {
		t.Fatal(err)
	}
	rows2, total2, err := plain.QuerySnapshot(ctx, frozen, Filter{}, QueryPage{Limit: 10})
	if err != nil || total2 != 3 || len(rows2) != 3 || rows2[2].RefID != "run-002" {
		t.Fatalf("普通追加不应进入冻结范围: %v total=%d err=%v", rows2, total2, err)
	}
	rows3, total3, err := plain.QuerySnapshot(ctx, plain.TakeSnapshot(), Filter{}, QueryPage{Limit: 10})
	if err != nil || total3 != 4 || len(rows3) != 4 || rows3[3].RefID != "run-003" {
		t.Fatalf("新快照应包含追加记录: %d err=%v", total3, err)
	}
}

// TestAuditG105ExportProtectsStorePaths：向活动文件、数字归档、WAL、
// .pending、.retiring 与写者锁导出均返回分类错误；源文件 SHA256 逐项
// 保持一致；路径等价形式（大小写、分隔符、相对成分、尾部点）同样被
// 拒；普通目标上的成功与冲突保持既有行为。
func TestAuditG105ExportProtectsStorePaths(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.jsonl")
	store, err := OpenWithOptions(path, Options{MaxBytes: 1, MaxArchives: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for i := 0; i < 3; i++ {
		if err := store.Append(recordLine(i)); err != nil {
			t.Fatal(err)
		}
	}
	snap := store.TakeSnapshot()
	ctx := context.Background()
	archive1 := store.archiveName(1)
	targets := []string{
		path,                          // 活动文件
		archive1,                      // 数字归档
		store.archiveName(2),          // 数字归档
		store.rotateJournalPath(),     // WAL
		store.rotateJournalTmpPath(),  // WAL 临时
		store.rotatePendingPath(),     // .pending
		store.rotateRetiringPath(),    // .retiring
		store.writerLock.path,         // 写者锁
	}
	before := map[string]string{}
	for _, p := range targets {
		if p == store.writerLock.path {
			continue // 写者锁被持有（share=0），无法读取——仅校验拒绝
		}
		before[p] = g104SHA(t, p)
	}
	for _, dest := range targets {
		if _, err := store.ExportAudit(ctx, snap, Filter{},
			ExportOptions{Format: ExportJSONL, Dest: dest, Overwrite: true}); !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("受保护目标应返回分类错误: %s: %v", dest, err)
		}
	}
	// 路径等价形式：大写、正斜杠、相对成分（..）、尾部点。
	equivalents := []string{
		strings.ReplaceAll(strings.ToUpper(archive1), `\`, "/"),
		strings.ReplaceAll(archive1, `\`, "/"),
		filepath.Join(dir, "..", filepath.Base(dir), filepath.Base(archive1)),
		archive1 + ".",
	}
	for _, dest := range equivalents {
		if _, err := store.ExportAudit(ctx, snap, Filter{},
			ExportOptions{Format: ExportJSONL, Dest: dest, Overwrite: true}); !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("路径等价形式应被拒绝: %s: %v", dest, err)
		}
	}
	// 源文件逐项不变（存在状态与字节均原样；写者锁仅校验仍存在）。
	for _, p := range targets {
		if p == store.writerLock.path {
			if _, err := os.Stat(p); err != nil {
				t.Fatalf("写者锁丢失: %v", err)
			}
			continue
		}
		if got := g104SHA(t, p); got != before[p] {
			t.Fatalf("受保护目标被改动: %s", p)
		}
	}
	// 普通目标行为保持：成功、冲突（原子拒绝覆盖）。
	normal := filepath.Join(t.TempDir(), "normal.jsonl")
	if _, err := store.ExportAudit(ctx, snap, Filter{},
		ExportOptions{Format: ExportJSONL, Dest: normal}); err != nil {
		t.Fatalf("普通目标导出应成功: %v", err)
	}
	if _, err := store.ExportAudit(ctx, snap, Filter{},
		ExportOptions{Format: ExportJSONL, Dest: normal}); !core.IsKind(err, core.ErrState) {
		t.Fatalf("普通目标冲突应拒绝覆盖: %v", err)
	}
}

// TestAuditG105InvalidJournalVariantsPreserveScene：WAL 证据无效的各类
// 变体（Done 越界、RollbackDone 越界、提交步骤缺失/重复、步骤归属错误、
// 首步错误）→ ErrStorage；当前文件、归档、暂存与 WAL 的存在状态及
// SHA256 均保持原样，不创建新活动文件。
func TestAuditG105InvalidJournalVariantsPreserveScene(t *testing.T) {
	build := func(t *testing.T) (*Store, string, Options, []rotateStep) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "history.jsonl")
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
		// 制造提交前的真实中间布局（步 0、1 已执行）。
		if err := store.writeRotateJournal(&rotateJournal{
			Version: rotateJournalVersion, Phase: rotatePhaseActive, Steps: plan, Done: 2,
		}); err != nil {
			t.Fatal(err)
		}
		for _, step := range plan[:2] {
			if err := os.Rename(step.From, step.To); err != nil {
				t.Fatal(err)
			}
		}
		return store, path, opts, plan
	}
	variants := []struct {
		name   string
		mutate func(j *rotateJournal, plan []rotateStep)
	}{
		{"done-out-of-range", func(j *rotateJournal, _ []rotateStep) { j.Done = len(j.Steps) + 1 }},
		{"rollback-out-of-range", func(j *rotateJournal, _ []rotateStep) { j.RollbackDone = j.Done + 2 }},
		{"commit-missing", func(j *rotateJournal, plan []rotateStep) {
			steps := make([]rotateStep, 0, len(plan))
			for _, st := range plan {
				if !(st.Kind == rotateStepMove && st.To == plan[len(plan)-2].To && st.From == plan[len(plan)-2].From) {
					steps = append(steps, st)
				}
			}
			j.Steps = steps
			j.Done = 2
		}},
		{"commit-duplicate", func(j *rotateJournal, plan []rotateStep) {
			j.Steps = append(append([]rotateStep{}, plan[:4]...), plan[3], plan[4])
			j.Done = 4
		}},
		{"foreign-step", func(j *rotateJournal, plan []rotateStep) {
			j.Steps = append([]rotateStep{}, plan...)
			j.Steps[2] = rotateStep{Kind: rotateStepMove,
				From: filepath.Join(filepath.Dir(plan[2].From), "elsewhere.jsonl"), To: plan[2].To}
			j.Done = 2
		}},
		{"wrong-first-step", func(j *rotateJournal, plan []rotateStep) {
			j.Steps = append([]rotateStep{}, plan...)
			j.Steps[0] = plan[1]
			j.Done = 2
		}},
	}
	for _, tc := range variants {
		t.Run(tc.name, func(t *testing.T) {
			store, path, opts, plan := build(t)
			j := &rotateJournal{Version: rotateJournalVersion, Phase: rotatePhaseActive,
				Steps: append([]rotateStep{}, plan...), Done: 2}
			tc.mutate(j, plan)
			if err := store.writeRotateJournal(j); err != nil {
				t.Fatal(err)
			}
			files := []string{store.rotateJournalPath(), store.rotatePendingPath(),
				store.rotateRetiringPath(), store.archiveName(1), store.archiveName(2)}
			before := map[string]string{}
			existed := map[string]bool{}
			for _, p := range files {
				before[p] = g104SHA(t, p)
				_, statErr := os.Stat(p)
				existed[p] = statErr == nil
			}
			s, openErr := OpenWithOptions(path, opts)
			if s != nil {
				s.Close()
			}
			if !core.IsKind(openErr, core.ErrStorage) {
				t.Fatalf("无效 WAL 应返回 ErrStorage: %v", openErr)
			}
			for _, p := range files {
				if got := g104SHA(t, p); got != before[p] {
					t.Fatalf("现场被改动: %s", p)
				}
				if _, statErr := os.Stat(p); (statErr == nil) != existed[p] {
					t.Fatalf("存在状态被改动: %s", p)
				}
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("不应创建新活动文件: %v", err)
			}
		})
	}
}
