package audit

// G102 · 轮转事务恢复、快照出口代次校验与扫描故障分类的常规套件回归
// （与 review-4415bd06 overlay 等价；Windows 真实共享锁等价见
// g102_review_windows_test.go）。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"opstool/internal/core"
)

// g102HookContext 在首次 Err() 时执行注入动作（模拟轮转交错）。
type g102HookContext struct {
	context.Context
	once   sync.Once
	before func()
}

func (c *g102HookContext) Err() error {
	c.once.Do(c.before)
	return c.Context.Err()
}

// TestAuditG102RecoveryBlockedThenRecovers：撤销移位被阻止（跨平台：
// 以目录占位 .2 模拟外部占用——对目录改名必然失败）→ Open 返回
// ErrStorage 分类错误、现场与材料原样保留；解除后重开恢复完成，
// 三代记录按原顺序齐全且逐代 SHA256 一致；重复重开幂等、去重与
// 后续追加正常。
func TestAuditG102RecoveryBlockedThenRecovers(t *testing.T) {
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
	sha := func(p string) string {
		sum, err := fileSHA256Hex(p)
		if err != nil {
			t.Fatal(err)
		}
		return sum
	}
	expected := map[string]string{
		"current": sha(path),        // run-002
		".1":      sha(path + ".1"), // run-001
		".2":      sha(path + ".2"), // run-000
	}

	// 重建"轮转 .1→.2 移位后中断"的现场（无日志的旧版布局）。
	for _, move := range [][2]string{
		{path, path + ".pending"},
		{path + ".2", path + ".retiring"},
		{path + ".1", path + ".2"},
	} {
		if err := os.Rename(move[0], move[1]); err != nil {
			t.Fatal(err)
		}
	}
	// 阻止撤销移位（跨平台确定性注入）：openReplaceFileHook 让 .2 → .1
	// 的撤销改名失败，等效于真实共享锁占用（Windows 真锁等价见
	// g102_review_windows_test.go）。
	hookFired := 0
	openReplaceFileHook = func() func(from, to string) error {
		return func(from, to string) error {
			if strings.HasSuffix(from, ".2") && strings.HasSuffix(to, ".1") {
				hookFired++
				return fmt.Errorf("inject: undo shift blocked (simulated external lock)")
			}
			return os.Rename(from, to)
		}
	}
	blocked, blockedErr := OpenWithOptions(path, opts)
	openReplaceFileHook = nil
	if blocked != nil {
		if err := blocked.Close(); err != nil {
			t.Error(err)
		}
	}
	if hookFired == 0 {
		t.Fatal("撤销移位未被尝试（注入钩子未触发）")
	}
	if !core.IsKind(blockedErr, core.ErrStorage) {
		t.Fatalf("撤销移位被阻止时 Open 应返回 ErrStorage: %v", blockedErr)
	}
	// 材料保留：.pending/.retiring/.2 仍在，未被后续步骤消费。
	for _, p := range []string{path + ".pending", path + ".retiring", path + ".2"} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("恢复材料被改动: %s: %v", p, err)
		}
	}

	// 解除占用后重开：恢复应完成。
	reopened, err := OpenWithOptions(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	rows, total, err := reopened.QuerySnapshot(context.Background(), reopened.TakeSnapshot(), Filter{}, QueryPage{Limit: 10})
	if err != nil || total != 3 || len(rows) != 3 ||
		rows[0].RefID != "run-000" || rows[1].RefID != "run-001" || rows[2].RefID != "run-002" {
		reopened.Close()
		t.Fatalf("恢复后应按原顺序返回 3 条: %v total=%d err=%v", rows, total, err)
	}
	// 逐代 SHA256 与中断前一致。
	for name, want := range expected {
		p := path
		if name != "current" {
			p = path + name
		}
		if got := sha(p); got != want {
			reopened.Close()
			t.Fatalf("恢复后 %s 代内容不一致: %s != %s", name, got, want)
		}
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	// 重复重开幂等。
	again, err := OpenWithOptions(path, opts)
	if err != nil {
		t.Fatalf("重复重开应成功: %v", err)
	}
	rows2, total2, _ := again.QuerySnapshot(context.Background(), again.TakeSnapshot(), Filter{}, QueryPage{Limit: 10})
	if total2 != 3 || len(rows2) != 3 || rows2[0].RefID != "run-000" {
		again.Close()
		t.Fatalf("重复重开结果不一致: %d", total2)
	}
	// 去重与后续追加正常（在重复重开的实例上）。
	svc := NewService(again)
	if inserted, err := svc.RecordOnce(recordLine(0)); err != nil || inserted {
		again.Close()
		t.Fatalf("恢复后去重失效: inserted=%v err=%v", inserted, err)
	}
	if inserted, err := svc.RecordOnce(recordLine(3)); err != nil || !inserted {
		again.Close()
		t.Fatalf("恢复后追加失败: %v", err)
	}
	// 追加触发轮转（MaxBytes=1）：最老代按保留策略让位，新记录可读。
	recs, damaged, err := again.ReadAll()
	if err != nil || damaged != 0 || len(recs) != 3 ||
		recs[0].RefID != "run-001" || recs[1].RefID != "run-002" || recs[2].RefID != "run-003" {
		t.Fatalf("恢复后追加应可读（保留策略内）: %d damaged=%d err=%v", len(recs), damaged, err)
	}
	if err := again.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestAuditG102CountOnlyQueryRejectsChangedGeneration：等尺寸轮转交错在
// 仅计数查询中（Limit=0）→ 必须返回可识别的失效错误，不返回跨代 total。
func TestAuditG102CountOnlyQueryRejectsChangedGeneration(t *testing.T) {
	store, err := OpenWithOptions(filepath.Join(t.TempDir(), "history.jsonl"), Options{MaxBytes: 1, MaxArchives: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for i := 0; i < 2; i++ {
		if err := store.Append(recordLine(i)); err != nil {
			t.Fatal(err)
		}
	}
	snap := store.TakeSnapshot()
	filter := Filter{NewestFirst: true, FreeText: "x"}
	if _, total, err := store.QuerySnapshot(context.Background(), snap, filter, QueryPage{Limit: 0}); err != nil || total != 0 {
		t.Fatalf("baseline total=%d err=%v", total, err)
	}
	ctx := &g102HookContext{Context: context.Background(), before: func() {
		rec := recordLine(2)
		rec.Target = "x"
		if err := store.Append(rec); err != nil {
			t.Fatal(err)
		}
	}}
	_, total, err := store.QuerySnapshot(ctx, snap, filter, QueryPage{Limit: 0})
	if !core.IsKind(err, core.ErrState) {
		t.Fatalf("仅计数查询在轮转交错后应返回失效错误: total=%d err=%v", total, err)
	}
}

// TestAuditG102ScannerReturnsReadFailure：目录读取故障必须作为错误
// 返回（不再吞成 EOF）。
func TestAuditG102ScannerReturnsReadFailure(t *testing.T) {
	if _, err := scanSnapshotFile(t.TempDir(), 256, context.Background(), func(Record) bool { return true }); err == nil {
		t.Fatal("scanner returned success after a directory read error")
	}
}

// TestAuditG102ExportReadFailureClassified：导出遇到读取故障 → 分类
// ErrStorage"读取失败"；旧目标保留、零临时残留。
func TestAuditG102ExportReadFailureClassified(t *testing.T) {
	store, snap := exportFixture(t)
	// 快照指向一个目录：os.Open 成功、读取必然失败（读取故障场景）。
	broken := Snapshot{Owner: snap.Owner, Generation: snap.Generation, TakenAt: snap.TakenAt,
		Files: []SnapshotFile{{Path: t.TempDir(), Size: 256, IsAct: true}}}
	dest := filepath.Join(t.TempDir(), "old.jsonl")
	if err := os.WriteFile(dest, []byte(`{"existing":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := fileSHA256Hex(dest)
	_, err := store.ExportAudit(context.Background(), broken, Filter{},
		ExportOptions{Format: ExportJSONL, Dest: dest, Overwrite: true})
	if !core.IsKind(err, core.ErrStorage) || !strings.Contains(err.Error(), "读取失败") {
		t.Fatalf("读取故障应返回分类 ErrStorage 读取失败: %v", err)
	}
	if after, _ := fileSHA256Hex(dest); after != before {
		t.Fatal("读取故障后旧导出文件被改动")
	}
	entries, _ := os.ReadDir(filepath.Dir(dest))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".audit-export-") {
			t.Fatalf("临时产物残留: %s", e.Name())
		}
	}
}

// TestAuditG102LegacyAmbiguousScenePreserved：旧版恢复证据不足（.1/.2
// 与 .retiring 并存，无法唯一判定归属）→ 明确报错且现场逐字节保留。
func TestAuditG102LegacyAmbiguousScenePreserved(t *testing.T) {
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
	} {
		if err := os.Rename(move[0], move[1]); err != nil {
			t.Fatal(err)
		}
	}
	// .1 与 .2 并存 + .retiring：旧版轮转不可达布局 → 证据不足。
	if err := os.WriteFile(path+".1", []byte("foreign\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".2", []byte("foreign\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	files := []string{path + ".pending", path + ".retiring", path + ".1", path + ".2"}
	before := map[string]string{}
	for _, p := range files {
		sum, err := fileSHA256Hex(p)
		if err != nil {
			t.Fatal(err)
		}
		before[p] = sum
	}
	if _, err := OpenWithOptions(path, Options{MaxBytes: 1, MaxArchives: 2}); !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("证据不足的旧版现场应返回 ErrStorage: %v", err)
	}
	for _, p := range files {
		if got, _ := fileSHA256Hex(p); got != before[p] {
			t.Fatalf("现场被改动: %s", p)
		}
	}
}

// TestAuditG102RotationRecoveryPhasesSubprocess：真实子进程覆盖准备阶段、
// 移位后、提交后清理前，以及恢复过程中再次中断。已提交轮转只执行原定
// 保留策略；未提交中断全部回滚零丢失。
func TestAuditG102RotationRecoveryPhasesSubprocess(t *testing.T) {
	const crashPhaseEnv = "OPSTOOL_G102_CRASH_PHASE"
	if phase := os.Getenv(crashPhaseEnv); phase != "" {
		g102SubprocessHelper(phase)
		return
	}
	opts := Options{MaxBytes: 1, MaxArchives: 2}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runChild := func(phase string, dir string) {
		t.Helper()
		child := exec.Command(exe, "-test.run", "^TestAuditG102RotationRecoveryPhasesSubprocess$", "-test.v")
		child.Env = append(os.Environ(), crashPhaseEnv+"="+phase, "OPSTOOL_G102_CRASH_DIR="+dir)
		out, runErr := child.CombinedOutput()
		code := 0
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			code = exitErr.ExitCode()
		} else if runErr != nil {
			t.Fatalf("helper %s 启动失败: %v", phase, runErr)
		}
		if code != 70 {
			t.Fatalf("helper(%s) 应以 70 退出，实际 %d：%s", phase, code, out)
		}
		t.Logf("helper(%s): %s", phase, strings.ReplaceAll(string(out), "\n", " | "))
	}
	expected := func(t *testing.T, dir string) map[string]string {
		t.Helper()
		read := func(p string) string {
			sum, err := fileSHA256Hex(p)
			if err != nil {
				t.Fatal(err)
			}
			return sum
		}
		return map[string]string{
			"run-000": read(filepath.Join(dir, "history.jsonl.2")),
			"run-001": read(filepath.Join(dir, "history.jsonl.1")),
			"run-002": read(filepath.Join(dir, "history.jsonl")),
		}
	}

	// 阶段一：准备阶段（current→.pending 后中断）→ 冷重开回滚零丢失。
	dir1 := t.TempDir()
	g102SeedStore(t, dir1)
	want1 := expected(t, dir1)
	runChild("prepare", dir1)
	g102VerifyRecovered(t, filepath.Join(dir1, "history.jsonl"), want1, opts)

	// 阶段二：移位后（.1→.2 已改名、提交未执行）→ 冷重开回滚零丢失。
	dir2 := t.TempDir()
	g102SeedStore(t, dir2)
	want2 := expected(t, dir2)
	runChild("shift", dir2)
	g102VerifyRecovered(t, filepath.Join(dir2, "history.jsonl"), want2, opts)

	// 阶段三：提交后清理前 → 冷重开只执行原定保留策略（补删 .retiring，
	// 最老代按策略让位），不重跑轮转。
	dir3 := t.TempDir()
	g102SeedStore(t, dir3)
	runChild("cleanup", dir3)
	reopened, err := OpenWithOptions(filepath.Join(dir3, "history.jsonl"), opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir3, "history.jsonl.retiring")); !os.IsNotExist(err) {
		reopened.Close()
		t.Fatalf("已提交轮转的恢复应完成原定保留清理: %v", err)
	}
	recs, damaged, err := reopened.ReadAll()
	if err != nil || damaged != 0 || len(recs) != 2 ||
		recs[0].RefID != "run-001" || recs[1].RefID != "run-002" {
		reopened.Close()
		t.Fatalf("已提交轮转恢复后应按保留策略保留 2 条: %+v damaged=%d err=%v", recs, damaged, err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}

	// 阶段四：恢复过程中再次中断 → 下一次重开续作恢复，零丢失。
	dir4 := t.TempDir()
	g102SeedStore(t, dir4)
	want4 := expected(t, dir4)
	runChild("prepare", dir4)
	runChild("recovery-interrupt", dir4)
	g102VerifyRecovered(t, filepath.Join(dir4, "history.jsonl"), want4, opts)
}

// g102SeedStore 写入 run-000..run-002 三条记录（自然轮转布局
// current=[r2]、.1=[r1]、.2=[r0]）。
func g102SeedStore(t *testing.T, dir string) {
	t.Helper()
	store, err := OpenWithOptions(filepath.Join(dir, "history.jsonl"), Options{MaxBytes: 1, MaxArchives: 2})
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
}

// g102VerifyRecovered 冷重开并核对：三代按原顺序齐全、逐代 SHA256
// 与中断前一致、去重与追加正常。
func g102VerifyRecovered(t *testing.T, path string, expected map[string]string, opts Options) {
	t.Helper()
	reopened, err := OpenWithOptions(path, opts)
	if err != nil {
		t.Fatalf("恢复后重开失败: %v", err)
	}
	defer reopened.Close()
	rows, total, err := reopened.QuerySnapshot(context.Background(), reopened.TakeSnapshot(), Filter{}, QueryPage{Limit: 10})
	if err != nil || total != 3 || len(rows) != 3 ||
		rows[0].RefID != "run-000" || rows[1].RefID != "run-001" || rows[2].RefID != "run-002" {
		t.Fatalf("恢复后应按原顺序返回 3 条: %v total=%d err=%v", rows, total, err)
	}
	// 逐代 SHA256：恢复布局 current=[r2]、.1=[r1]、.2=[r0]。
	for p, ref := range map[string]string{
		path:        "run-002",
		path + ".1": "run-001",
		path + ".2": "run-000",
	} {
		got, err := fileSHA256Hex(p)
		if err != nil {
			t.Fatal(err)
		}
		if got != expected[ref] {
			t.Fatalf("恢复后 %s 代 SHA256 不一致: %s != %s", ref, got, expected[ref])
		}
	}
	// 去重与追加。
	svc := NewService(reopened)
	if inserted, err := svc.RecordOnce(recordLine(1)); err != nil || inserted {
		t.Fatalf("恢复后去重失效: inserted=%v err=%v", inserted, err)
	}
	if inserted, err := svc.RecordOnce(recordLine(9)); err != nil || !inserted {
		t.Fatalf("恢复后追加失败: %v", err)
	}
}

// g102SubprocessHelper 是子进程入口：按 phase 在轮转/恢复的指定点以
// 真实 os.Exit(70) 中断。
func g102SubprocessHelper(phase string) {
	dir := os.Getenv("OPSTOOL_G102_CRASH_DIR")
	if dir == "" {
		return // 无目录参数：父进程自身的测试执行路径
	}
	path := filepath.Join(dir, "history.jsonl")
	if phase == "recovery-interrupt" {
		// 打开即触发恢复；在第一个恢复改名成功后退出。
		openReplaceFileHook = func() func(from, to string) error {
			return func(from, to string) error {
				if err := os.Rename(from, to); err != nil {
					return err
				}
				fmt.Fprintln(os.Stderr, "crash during recovery:", from, "->", to)
				os.Exit(70)
				return nil
			}
		}
		if s, err := OpenWithOptions(path, Options{MaxBytes: 1, MaxArchives: 2}); err == nil {
			s.Close()
			fmt.Fprintln(os.Stderr, "recovery-interrupt: recovery was not interrupted")
			os.Exit(6)
		}
		os.Exit(3)
	}
	store, err := OpenWithOptions(path, Options{MaxBytes: 1, MaxArchives: 2})
	if err != nil {
		fmt.Fprintln(os.Stderr, "helper open:", err)
		os.Exit(3)
	}
	store.SetReplaceFileForTest(func(from, to string) error {
		if err := os.Rename(from, to); err != nil {
			return err
		}
		switch phase {
		case "prepare":
			if strings.HasSuffix(to, ".pending") {
				fmt.Fprintln(os.Stderr, "crash after prepare")
				os.Exit(70)
			}
		case "shift":
			if strings.HasSuffix(from, ".1") && strings.HasSuffix(to, ".2") {
				fmt.Fprintln(os.Stderr, "crash after shift")
				os.Exit(70)
			}
		case "cleanup":
			if strings.HasSuffix(from, ".pending") && strings.HasSuffix(to, ".1") {
				fmt.Fprintln(os.Stderr, "crash after commit")
				os.Exit(70)
			}
		}
		return nil
	})
	// 触发轮转（追加第 4 条记录）。
	if err := store.Append(recordLine(3)); err != nil {
		fmt.Fprintln(os.Stderr, "helper append:", err)
		os.Exit(4)
	}
	fmt.Fprintln(os.Stderr, "helper finished without crash")
	os.Exit(5)
}

// jsonMarshalRecord 与 appendLocked 的落盘格式一致（v=1 + JSON）。
func jsonMarshalRecord(rec Record) ([]byte, error) {
	rec.Version = 1
	return json.Marshal(rec)
}
