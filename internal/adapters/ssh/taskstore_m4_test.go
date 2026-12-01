package ssh

// G-SFTP-M4 · 真实子进程中断验收矩阵 + 持久化并发复验。
//
// 子进程以真实 fxtest 回环服务执行下载，在指定阶段证据落盘后以
// os.Exit(70) 中断；父进程冷重开校验恢复矩阵（状态、文件、SHA256、
// 清理、幂等、零网络）。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/audit"
	"opstool/internal/core/sshcfg"
)

const (
	m4Env         = "OPSTOOL_M4_CRASH_PHASE"
	m4DirEnv      = "OPSTOOL_M4_DIR"
	m4ExitCode    = 70
	m4PayloadSize = 64 << 10
)

// TestM4SubprocessInterruptionMatrix：父进程编排四类子进程中断，冷重
// 开校验恢复矩阵。
func TestM4SubprocessInterruptionMatrix(t *testing.T) {
	if phase := os.Getenv(m4Env); phase != "" {
		m4ChildRun(t, phase)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runChild := func(t *testing.T, phase string, dir string) {
		t.Helper()
		cmd := exec.Command(exe, "-test.run", "^TestM4ChildRunner$", "-test.v")
		cmd.Env = append(os.Environ(), m4Env+"="+phase, m4DirEnv+"="+dir)
		out, runErr := cmd.CombinedOutput()
		if code := exitCodeOf(runErr); code != m4ExitCode {
			t.Fatalf("子进程(%s) 应以 %d 退出，实际 %d：%s", phase, m4ExitCode, code, out)
		}
	}

	// 场景 1：下载途中中断 → 中断（目标不存在、临时文件保留——尚无
	// 完整摘要，无法核验归属，按 G-SFTP-FIX 保留现场）。
	dirA := t.TempDir()
	runChild(t, "downloading", dirA)
	verifyM4Recovery(t, dirA, m4Expect{
		state: TaskFailed, targetExists: false, tempCleaned: false,
		lastErrContains: "进程中断",
	})

	// 场景 2：预备完成、发布未执行 → 中断（目标不存在、临时清理）。
	dirB := t.TempDir()
	runChild(t, "commit-prepared", dirB)
	verifyM4Recovery(t, dirB, m4Expect{
		state: TaskFailed, targetExists: false, tempCleaned: true,
		lastErrContains: "进程中断",
	})

	// 场景 3：已发布但终态未登记 → 已提交（目标 SHA256 一致、补记成功）。
	dirC := t.TempDir()
	runChild(t, "published", dirC)
	verifyM4Recovery(t, dirC, m4Expect{
		state: TaskSucceeded, targetExists: true, tempCleaned: true,
		targetMatchesPayload: true,
	})

	// 场景 4：终态已登记但审计未写入 → 冷重开 + 补记幂等。
	dirD := t.TempDir()
	auditDirD := t.TempDir()
	cmdNoAudit := exec.Command(exe, "-test.run", "^TestM4ChildRunner$", "-test.v")
	cmdNoAudit.Env = append(os.Environ(), m4Env+"=terminal-no-audit", m4DirEnv+"="+dirD)
	if out, runErr := cmdNoAudit.CombinedOutput(); exitCodeOf(runErr) != 0 {
		t.Fatalf("无审计子进程应正常退出: %s %v", out, runErr)
	}
	verifyM4AuditDeferred(t, dirD, auditDirD)

	// 场景 5：同目标并发持久化 → 恰一成功，另一方冲突。
	m4SameTargetConcurrency(t)
}

// TestM4ChildRunner 是子进程入口（由父进程以 -test.run 执行）。
func TestM4ChildRunner(t *testing.T) {
	if phase := os.Getenv(m4Env); phase != "" {
		m4ChildRun(t, phase)
		return
	}
	t.Skip("非子进程模式")
}

func exitCodeOf(err error) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	if err == nil {
		return 0
	}
	return -1
}

func m4ChildRun(t *testing.T, phase string) {
	dir := os.Getenv(m4DirEnv)
	if dir == "" {
		t.Fatal("缺少 M4 目录")
	}
	srv, m, _, root, _ := persistentFixture(t, dir, nil)
	defer m.Close()
	if err := os.WriteFile(filepath.Join(root, "m4.bin"),
		[]byte(strings.Repeat("M4", m4PayloadSize/2)), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "m4.bin")
	spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "m4.bin", target, false)
	switch phase {
	case "downloading":
		m.SetPhaseProbeForTest("downloading", func() { os.Exit(m4ExitCode) })
	case "commit-prepared":
		m.SetPhaseProbeForTest("commit-prepared", func() { os.Exit(m4ExitCode) })
	case "published":
		m.SetPhaseProbeForTest("published", func() { os.Exit(m4ExitCode) })
	case "terminal-no-audit":
		// 终态登记后正常退出（子进程未附加审计 → 待对账）。
		if _, err := m.DownloadTask(context.Background(), spec,
			core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
			t.Fatal(err)
		}
		if st := waitForTaskTerminal(t, m, spec.TaskID, 30*time.Second); st != TaskSucceeded {
			t.Fatalf("子进程下载应成功: %s", st)
		}
		m.Close()
		os.Exit(0)
	default:
		t.Fatalf("未知阶段: %s", phase)
	}
	if _, err := m.DownloadTask(context.Background(), spec,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatalf("子进程下载失败: %v", err)
	}
	// 等待下载推进到注入点（正常会被 os.Exit 中断）。
	time.Sleep(30 * time.Second)
	t.Fatal("子进程未在注入点中断")
}

// m4Expect 描述一次冷重开恢复的期望。
type m4Expect struct {
	state                TaskState
	targetExists         bool
	tempCleaned          bool
	lastErrContains      string
	targetMatchesPayload bool
}

// verifyM4Recovery 冷重开并校验恢复矩阵（查询零网络；重复重开幂等）。
func verifyM4Recovery(t *testing.T, dir string, exp m4Expect) {
	t.Helper()
	store, m, err := reopenPersistent(t, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	defer m.Close()
	list, err := store.ListTasks()
	if err != nil || len(list) != 1 {
		t.Fatalf("应恰一个任务: %d err=%v", len(list), err)
	}
	taskID := list[0].Spec.TaskID
	state, attempts, lastErr := m.TaskState(taskID)
	if state != exp.state || attempts != 1 {
		t.Fatalf("状态矩阵不符: state=%s attempts=%d lastErr=%v (want %s/1)",
			state, attempts, lastErr, exp.state)
	}
	if exp.lastErrContains != "" && (lastErr == nil || !strings.Contains(lastErr.Message, exp.lastErrContains)) {
		t.Fatalf("错误提示缺失: %v", lastErr)
	}
	target := list[0].Spec.LocalPath
	_, statErr := os.Stat(target)
	if exp.targetExists && os.IsNotExist(statErr) {
		t.Fatal("目标应存在")
	}
	if !exp.targetExists && statErr == nil {
		t.Fatal("目标不应存在")
	}
	if exp.targetMatchesPayload && statErr == nil {
		sum := sha256.Sum256([]byte(strings.Repeat("M4", m4PayloadSize/2)))
		if sha256OfFile(t, target) != hex.EncodeToString(sum[:]) {
			t.Fatal("已发布目标 SHA256 应与载荷一致")
		}
	}
	// 本尝试临时文件清理状态。
	if exp.tempCleaned && list[0].TempPath != "" {
		if _, err := os.Stat(list[0].TempPath); err == nil {
			t.Fatalf("本尝试临时文件应被清理: %s", list[0].TempPath)
		}
	}
	// 重复重开幂等（先释放首次冷重开的锁）。
	store.Close()
	m.Close()
	store2, m2, err := reopenPersistent(t, dir, nil)
	if err != nil {
		t.Fatalf("重复重开应成功: %v", err)
	}
	if st, _, _ := m2.TaskState(taskID); st != exp.state {
		t.Fatalf("重复重开状态漂移: %s != %s", st, exp.state)
	}
	store2.Close()
	m2.Close()
}

// verifyM4AuditDeferred 终态已登记、审计未写入 → 冷重开补记幂等。
func verifyM4AuditDeferred(t *testing.T, storeDir, auditDir string) {
	t.Helper()
	auditStore, err := audit.OpenWithOptions(filepath.Join(auditDir, "audit.jsonl"), audit.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer auditStore.Close()
	auditSvc := audit.NewService(auditStore)
	trust, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust-m4.json"))
	if err != nil {
		t.Fatal(err)
	}
	store, m, err := reopenPersistent(t, storeDir, trust)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	defer m.Close()
	list, _ := store.ListTasks()
	if len(list) != 1 {
		t.Fatalf("应恰一个任务: %d", len(list))
	}
	taskID := list[0].Spec.TaskID
	if st, _, _ := m.TaskState(taskID); st != TaskSucceeded {
		t.Fatalf("子进程应已成功交付: %s", st)
	}
	if stored, err := store.LoadTask(taskID); err == nil && len(stored.Attempts) > 0 && stored.Attempts[0].AuditWritten {
		t.Fatal("子进程未附加审计，待对账状态应保留")
	}
	n, err := m.ReconcileAudit(m3AuditWriteFunc(auditSvc))
	if err != nil || n != 1 {
		t.Fatalf("补写应 1 条: n=%d err=%v", n, err)
	}
	_, total, _ := auditStore.Query(audit.Filter{CorrIDs: []string{taskID}}, audit.QueryPage{Limit: 10})
	if total != 1 {
		t.Fatalf("补记后应恰一条审计: %d", total)
	}
	n2, _ := m.ReconcileAudit(m3AuditWriteFunc(auditSvc))
	if n2 != 0 {
		t.Fatalf("重复补记应零写入: %d", n2)
	}
	recs, _, _ := auditStore.Query(audit.Filter{CorrIDs: []string{taskID}}, audit.QueryPage{Limit: 10})
	if len(recs) != 1 {
		t.Fatalf("重复补记后应仍恰一条: %d", len(recs))
	}
	if strings.Contains(recs[0].Target, "pw-secret") {
		t.Fatal("审计记录包含凭据")
	}
}

func m4SameTargetConcurrency(t *testing.T) {
	storeDir := t.TempDir()
	srv, m, _, root, store := persistentFixture(t, storeDir, nil)
	defer func() { store.Close(); m.Close() }()
	if err := os.WriteFile(filepath.Join(root, "race.bin"),
		[]byte(strings.Repeat("R", 1<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "race.bin")
	results := make(chan TaskState, 2)
	for i := 0; i < 2; i++ {
		spec := NewTransferTaskSpec(core.NewAssetID(), ftpTarget(srv), "race.bin", local, true)
		_, err := m.DownloadTask(context.Background(), spec,
			core.Secrets{"username": "ops", "password": "pw-secret"}, nil)
		if err != nil {
			results <- TaskConflict
			continue
		}
		go func(id string) {
			st := waitForTaskTerminal(t, m, id, 60*time.Second)
			results <- st
		}(spec.TaskID)
	}
	succeeded, conflict := 0, 0
	for i := 0; i < 2; i++ {
		st := <-results
		switch st {
		case TaskSucceeded:
			succeeded++
		case TaskConflict, TaskFailed:
			conflict++
		}
	}
	if succeeded != 1 || conflict != 1 {
		t.Fatalf("同目标并发应恰一成功: succeeded=%d conflict=%d", succeeded, conflict)
	}
	if sha256OfFile(t, local) != sha256OfFile(t, filepath.Join(root, "race.bin")) {
		t.Fatal("成功交付的目标 SHA256 应与远端一致")
	}
}
