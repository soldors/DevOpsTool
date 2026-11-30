package audit

// G103 · 回滚可续作、恢复未完成快照拒绝与行边界统一的常规套件回归
// （与 review-eec6a9ae overlay 等价，并扩展子进程中断点与逐条对账）。

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/core"
)

// TestAuditG103RollbackResumeAfterFinalRestoreBlocked：回滚已还原全部
// 归档、最后一步 .pending → 活动文件失败 → 首次 Open 返回 ErrStorage；
// 解除故障后冷重开续作恢复，3 条原记录按原序齐全且逐代 SHA256 一致
// （回滚进度持久化：续作不再重扫已确认撤销的步骤）。
func TestAuditG103RollbackResumeAfterFinalRestoreBlocked(t *testing.T) {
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
	// 构造"三条正向移位已完成、提交未执行"的现场（日志 Done=3）。
	plan, err := store.rotatePlanLocked()
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != 5 {
		t.Fatalf("满保留计划应为 5 步: %+v", plan)
	}
	if err := store.writeRotateJournal(&rotateJournal{
		Version: rotateJournalVersion, Phase: rotatePhaseActive, Steps: plan, Done: 3,
	}); err != nil {
		t.Fatal(err)
	}
	for _, step := range plan[:3] {
		if err := os.Rename(step.From, step.To); err != nil {
			t.Fatal(err)
		}
	}
	// 注入：回滚最后一步（.pending → 活动文件）失败。
	blocked := false
	openReplaceFileHook = func() func(string, string) error {
		return func(from, to string) error {
			if from == path+".pending" && to == path {
				blocked = true
				return errors.New("injected failure restoring current after archives recovered")
			}
			return os.Rename(from, to)
		}
	}
	first, firstErr := OpenWithOptions(path, opts)
	if first != nil {
		first.Close()
	}
	openReplaceFileHook = nil
	if !blocked || !core.IsKind(firstErr, core.ErrStorage) {
		t.Fatalf("最后一步还原失败应返回 ErrStorage: blocked=%v err=%v", blocked, firstErr)
	}
	// 解除后重开：按持久化的回滚进度续作，全部还原。
	reopened, err := OpenWithOptions(path, opts)
	if err != nil {
		t.Fatalf("冷重开应续作回滚: %v", err)
	}
	defer reopened.Close()
	rows, _, err := reopened.ReadAll()
	if err != nil || len(rows) != 3 ||
		rows[0].RefID != "run-000" || rows[1].RefID != "run-001" || rows[2].RefID != "run-002" {
		t.Fatalf("恢复后应按原序返回 3 条: %+v err=%v", rows, err)
	}
	for name, want := range expected {
		p := path
		if name != "current" {
			p = path + name
		}
		if got := sha(p); got != want {
			t.Fatalf("恢复后 %s 代 SHA256 不一致: %s != %s", name, got, want)
		}
	}
}

// TestAuditG103SnapshotRejectedDuringIncompleteRecovery：注入提交失败
// 且回滚失败后，同一 Store 的快照族（普通查询/仅计数/详情/导出）全部
// 返回明确状态错误，不产出部分成功结果；导出保旧、零临时残留；解除
// 故障完成恢复后新快照完整可读，恢复前的快照保持失效。
func TestAuditG103SnapshotRejectedDuringIncompleteRecovery(t *testing.T) {
	s, path, _ := seedG103(t)
	sha := func(p string) string {
		sum, err := fileSHA256Hex(p)
		if err != nil {
			t.Fatal(err)
		}
		return sum
	}
	oldDest := filepath.Join(t.TempDir(), "old.jsonl")
	if err := os.WriteFile(oldDest, []byte("keep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	destBefore := sha(oldDest)
	s.SetReplaceFileForTest(func(from, to string) error {
		if (from == path+".pending" && to == path+".1") ||
			(from == path+".2" && to == path+".1") {
			return errors.New("injected failure of commit and rollback")
		}
		return os.Rename(from, to)
	})
	if err := s.Append(recordLine(3)); !core.IsKind(err, core.ErrStorage) {
		t.Fatalf("恢复未完成时应阻止追加: %v", err)
	}
	ctx := context.Background()
	// 快照采集：恢复未完成 → 代次哨兵（永不匹配真实代次）。
	snap := s.TakeSnapshot()
	if snap.Generation != recoveryGenSentinel {
		t.Fatalf("恢复未完成的快照应携带哨兵代次: %d", snap.Generation)
	}
	// 普通查询 / 仅计数 / 详情 / 导出：全部明确失败。
	if _, total, err := s.QuerySnapshot(ctx, snap, Filter{}, QueryPage{Limit: 10}); !core.IsKind(err, core.ErrState) {
		t.Fatalf("普通查询应返回状态错误: total=%d err=%v", total, err)
	}
	if _, total, err := s.QuerySnapshot(ctx, snap, Filter{NewestFirst: true, FreeText: "x"}, QueryPage{Limit: 0}); !core.IsKind(err, core.ErrState) {
		t.Fatalf("仅计数查询应返回状态错误: total=%d err=%v", total, err)
	}
	if _, found, err := s.GetSnapshot(ctx, snap, "x"); found || !core.IsKind(err, core.ErrState) {
		t.Fatalf("详情应返回状态错误: found=%v err=%v", found, err)
	}
	if _, err := s.ExportAudit(ctx, snap, Filter{}, ExportOptions{Format: ExportJSONL, Dest: oldDest, Overwrite: true}); !core.IsKind(err, core.ErrState) {
		t.Fatalf("导出应返回状态错误: %v", err)
	}
	if after := sha(oldDest); after != destBefore {
		t.Fatal("导出被拒绝后旧目标被改动")
	}
	entries, _ := os.ReadDir(filepath.Dir(oldDest))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".audit-export-") {
			t.Fatalf("临时产物残留: %s", e.Name())
		}
	}
	// 解除故障：完成恢复（新实例重开触发续作），新快照完整可读。
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenWithOptions(path, Options{MaxBytes: 1, MaxArchives: 2})
	if err != nil {
		t.Fatalf("解除故障后应完成恢复: %v", err)
	}
	defer reopened.Close()
	// 恢复前的旧快照：仍为明确失效（不静默变成有效快照）。
	if _, total, err := reopened.QuerySnapshot(ctx, snap, Filter{}, QueryPage{Limit: 10}); !core.IsKind(err, core.ErrState) {
		t.Fatalf("恢复前取得的快照在恢复后应保持失效: total=%d err=%v", total, err)
	}
	newSnap := reopened.TakeSnapshot()
	rows, total, err := reopened.QuerySnapshot(ctx, newSnap, Filter{}, QueryPage{Limit: 10})
	if err != nil || total != 3 || len(rows) != 3 ||
		rows[0].RefID != "run-000" || rows[1].RefID != "run-001" || rows[2].RefID != "run-002" {
		t.Fatalf("恢复完成后的新快照应包含完整记录: %v total=%d err=%v", rows, total, err)
	}
}

// TestAuditG103ReverseExportLineBoundaryParity：小分块强制跨块，覆盖
// LF/CRLF、恰好达限、超限一字节、合法无换行末行与快照截断半行；
// JSONL 与 CSV 分别独立回读，与同快照、同筛选、同排序的查询逐条
// 比较 ID、顺序和总数。
func TestAuditG103ReverseExportLineBoundaryParity(t *testing.T) {
	origChunk := exportChunkBytes
	exportChunkBytes = 512
	defer func() { exportChunkBytes = origChunk }()

	pad := func(id string, target int) string {
		base := fmt.Sprintf(`{"v":1,"id":%q,"refId":%q,"module":"sql","action":"run-query","state":"succeeded"}`, id, id)
		if len(base) >= target {
			return base
		}
		return base + strings.Repeat(" ", target-len(base)) // JSON 容忍尾随空白
	}
	small := func(id string) string {
		return fmt.Sprintf(`{"v":1,"id":%q,"refId":%q,"module":"sql","action":"run-query","state":"succeeded"}`, id, id)
	}
	cases := []struct {
		name  string
		lines []string // 文件字节布局（含行尾）
	}{
		{"crlf-exact", []string{pad("big", maxRecordLineBytes) + "\r\n", small("other") + "\r\n"}},
		{"lf-exact", []string{pad("big", maxRecordLineBytes) + "\n", small("other") + "\n"}},
		{"over-by-one", []string{pad("big", maxRecordLineBytes+1) + "\n", small("other") + "\n"}},
		{"no-final-newline", []string{small("a") + "\n", small("b")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "history.jsonl")
			if err := os.WriteFile(path, []byte(strings.Join(tc.lines, "")), 0o600); err != nil {
				t.Fatal(err)
			}
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			snap := s.TakeSnapshot()
			g103Parity(t, s, snap)
		})
	}
	// 快照截断半行：快照冻结尺寸切在最后一行中间 → 两条路径都按损坏
	// 行跳过半行（查询与导出逐条一致）。
	path := filepath.Join(t.TempDir(), "history.jsonl")
	rec := func(id string) string { return small(id) + "\n" }
	file := rec("a") + rec("b") + rec("c-with-tail")
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cut := len(rec("a")) + len(rec("b")) + len(rec("c-with-tail"))/2
	snap := Snapshot{Owner: s.instance, Generation: s.snapshotGeneration(),
		Files: []SnapshotFile{{Path: path, Size: int64(cut), IsAct: true}}}
	g103Parity(t, s, snap)
}

// g103Parity 对给定快照做查询↔导出逐条对账（NewestFirst，JSONL+CSV）。
func g103Parity(t *testing.T, s *Store, snap Snapshot) {
	t.Helper()
	ctx := context.Background()
	flt := Filter{NewestFirst: true}
	rows, total, err := s.QuerySnapshot(ctx, snap, flt, QueryPage{Limit: 1000})
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	// JSONL 独立回读。
	dest := filepath.Join(t.TempDir(), "out.jsonl")
	result, err := s.ExportAudit(ctx, snap, flt, ExportOptions{Format: ExportJSONL, Dest: dest})
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != total {
		t.Fatalf("JSONL 导出行数与查询不一致: %d != %d", result.Rows, total)
	}
	f, err := os.Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), maxRecordLineBytes+16)
	var ids []string
	for sc.Scan() {
		var rec Record
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			t.Fatalf("导出行解析失败: %v", err)
		}
		ids = append(ids, rec.ID)
	}
	f.Close()
	if len(ids) != len(rows) {
		t.Fatalf("JSONL 读回行数不一致: %d != %d", len(ids), len(rows))
	}
	for i := range rows {
		if ids[i] != rows[i].ID {
			t.Fatalf("导出与查询第 %d 条不一致: %s != %s", i, ids[i], rows[i].ID)
		}
	}
	// CSV 独立回读（含表头）。
	destCSV := filepath.Join(t.TempDir(), "out.csv")
	resultCSV, err := s.ExportAudit(ctx, snap, flt, ExportOptions{Format: ExportCSV, Dest: destCSV})
	if err != nil {
		t.Fatal(err)
	}
	if resultCSV.Rows != total {
		t.Fatalf("CSV 导出行数与查询不一致: %d != %d", resultCSV.Rows, total)
	}
	fc, err := os.Open(destCSV)
	if err != nil {
		t.Fatal(err)
	}
	parsed, pErr := csv.NewReader(fc).ReadAll()
	fc.Close()
	if pErr != nil {
		t.Fatal(pErr)
	}
	if len(parsed) != 1+total {
		t.Fatalf("CSV 行数应含表头: %d（期望 %d）", len(parsed), 1+total)
	}
	if strings.Join(parsed[0], ",") != strings.Join(csvEvidenceHeader, ",") {
		t.Fatalf("CSV 表头不一致: %q", parsed[0])
	}
	for i := range rows {
		if parsed[1+i][1] != rows[i].ID {
			t.Fatalf("CSV 导出与查询第 %d 条不一致: %s != %s", i, parsed[1+i][1], rows[i].ID)
		}
	}
}

// seedG103 与 G102 followup 夹具一致：3 条记录（current=r2、.1=r1、.2=r0）。
func seedG103(t *testing.T) (*Store, string, Options) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	opts := Options{MaxBytes: 1, MaxArchives: 2}
	s, err := OpenWithOptions(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for n := 0; n < 3; n++ {
		if err := s.Append(recordLine(n)); err != nil {
			t.Fatal(err)
		}
	}
	return s, path, opts
}

// TestAuditG103RollbackSubprocessResume：真实子进程覆盖回滚的最后两步
// 撤销之间（进度已落盘）以及撤销改名成功后、进度落盘前——两处中断后
// 冷重开都续作恢复，3 条原记录按原序与逐代 SHA256 还原。
func TestAuditG103RollbackSubprocessResume(t *testing.T) {
	const envPhase = "OPSTOOL_G103_ROLLBACK_CRASH"
	if phase := os.Getenv(envPhase); phase != "" {
		g103RollbackHelper(phase)
		return
	}
	opts := Options{MaxBytes: 1, MaxArchives: 2}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// prepareScene 构造"移位后中断"现场：正向步骤 0..2 已改名、日志
	// Done=2（最后一步改名成功但进度未落盘——与真实子进程崩溃一致）。
	prepareScene := func(t *testing.T, dir string) map[string]string {
		t.Helper()
		path := filepath.Join(dir, "history.jsonl")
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
			"run-000": sha(path + ".2"),
			"run-001": sha(path + ".1"),
			"run-002": sha(path),
		}
		plan, err := store.rotatePlanLocked()
		if err != nil {
			t.Fatal(err)
		}
		if err := store.writeRotateJournal(&rotateJournal{
			Version: rotateJournalVersion, Phase: rotatePhaseActive, Steps: plan, Done: 2,
		}); err != nil {
			t.Fatal(err)
		}
		for _, step := range plan[:3] {
			if err := os.Rename(step.From, step.To); err != nil {
				t.Fatal(err)
			}
		}
		return expected
	}
	runChild := func(phase string, dir string) {
		t.Helper()
		child := exec.Command(exe, "-test.run", "^TestAuditG103RollbackSubprocessResume$", "-test.v")
		child.Env = append(os.Environ(), envPhase+"="+phase, "OPSTOOL_G103_DIR="+dir)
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
	}
	verify := func(t *testing.T, dir string, expected map[string]string) {
		t.Helper()
		path := filepath.Join(dir, "history.jsonl")
		reopened, err := OpenWithOptions(path, opts)
		if err != nil {
			t.Fatalf("续作恢复后重开失败: %v", err)
		}
		defer reopened.Close()
		rows, total, err := reopened.QuerySnapshot(context.Background(), reopened.TakeSnapshot(), Filter{}, QueryPage{Limit: 10})
		if err != nil || total != 3 || len(rows) != 3 ||
			rows[0].RefID != "run-000" || rows[1].RefID != "run-001" || rows[2].RefID != "run-002" {
			t.Fatalf("恢复后应按原序返回 3 条: %v total=%d err=%v", rows, total, err)
		}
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
		// 去重与后续追加。
		svc := NewService(reopened)
		if inserted, err := svc.RecordOnce(recordLine(1)); err != nil || inserted {
			t.Fatalf("恢复后去重失效: inserted=%v err=%v", inserted, err)
		}
		if inserted, err := svc.RecordOnce(recordLine(7)); err != nil || !inserted {
			t.Fatalf("恢复后追加失败: %v", err)
		}
	}

	// 中断点 A：回滚最后两步撤销之间（.retiring→.2 撤销与进度已落盘，
	// .pending→活动文件撤销未开始）。
	dirA := t.TempDir()
	wantA := prepareScene(t, dirA)
	runChild("rollback-gap", dirA)
	verify(t, dirA, wantA)

	// 中断点 B：撤销改名成功后、进度落盘前。
	dirB := t.TempDir()
	wantB := prepareScene(t, dirB)
	runChild("rollback-noprogress", dirB)
	verify(t, dirB, wantB)
}

// g103RollbackHelper 是子进程入口：先制造未提交中断现场，再在回滚的
// 指定中断点以真实 os.Exit(70) 中断恢复。
func g103RollbackHelper(phase string) {
	dir := os.Getenv("OPSTOOL_G103_DIR")
	if dir == "" {
		return
	}
	path := filepath.Join(dir, "history.jsonl")
	switch phase {
	case "rollback-gap":
		// 撤销 .pending → 活动文件之前退出（前序撤销与进度已落盘）。
		openReplaceFileHook = func() func(string, string) error {
			return func(from, to string) error {
				if from == path+".pending" && to == path {
					fmt.Fprintln(os.Stderr, "crash before final restore")
					os.Exit(70)
				}
				return os.Rename(from, to)
			}
		}
	case "rollback-noprogress":
		// 撤销 .retiring → .2 成功后、进度落盘前退出。
		openReplaceFileHook = func() func(string, string) error {
			return func(from, to string) error {
				err := os.Rename(from, to)
				if err != nil {
					return err
				}
				if strings.HasSuffix(from, ".retiring") && strings.HasSuffix(to, ".2") {
					fmt.Fprintln(os.Stderr, "crash after undo rename before progress write")
					os.Exit(70)
				}
				return nil
			}
		}
	default:
		fmt.Fprintln(os.Stderr, "unknown phase:", phase)
		os.Exit(7)
	}
	if s, err := OpenWithOptions(path, opts3()); err == nil {
		s.Close()
		fmt.Fprintln(os.Stderr, "recovery was not interrupted")
		os.Exit(6)
	} else {
		fmt.Fprintln(os.Stderr, "recovery failed before hook:", err)
	}
	os.Exit(3)
}

func opts3() Options { return Options{MaxBytes: 1, MaxArchives: 2} }
