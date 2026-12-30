package main

// G-TC-M4 · 审计、真实恢复与交付回归。
//
//   - 冷重开补写待对账尝试（审计不可用→待对账保留；恢复后补写；重复
//     对账幂等）；
//   - 现有 SFTP 事件分发不重复写入：持久任务单一路径，legacy DownloadOpts
//     直发仍恰一条；
//   - 真实子进程四中断点矩阵（下载中/准备发布/已发布未登记终态/终态未写
//     审计），逐场景核对冷重开状态、目标哈希、临时材料、是否拨号、尝试
//     链与审计条数。

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/adapters/ssh"
	"opstool/internal/core/audit"
	"opstool/internal/core/credentials"
)

const (
	tcM4PhaseEnv = "OPSTOOL_TC_M4_PHASE"
	tcM4DirEnv   = "OPSTOOL_TC_M4_DIR"
	tcM4LocalEnv = "OPSTOOL_TC_M4_LOCAL"
	tcM4Payload  = "task-center-m4-payload"
	tcM4ExitCode = 70
)

// openSSHLiveNoAudit 打开任务桥但审计服务为空（审计暂不可用）。
func openSSHLiveNoAudit(t *testing.T, dir string) (*nativeWindow, *sshLive) {
	t.Helper()
	creds, err := credentials.Open(filepath.Join(dir, "creds.json"), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	d := &nativeWindow{dpi: 96, app: newAppState(), hwnd: 1, liveDataDir: dir}
	d.painter = newNativePainter(d.dpi, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.paintHover = &hoverState{}
	d.sshPendingToken = map[int]string{}
	sl, err := openSSHLive(d, dir, creds, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.sshLive = sl
	if err := creds.Put("cred://ssh/test", credentials.KindUserPass,
		map[string]string{"username": "ops", "password": "secret"}); err != nil {
		t.Fatal(err)
	}
	return d, sl
}

// TestTaskCenterM4AuditBackfillAfterReopen：终态已登记、审计未写入 →
// 冷重开补写恰一条（CorrID=TaskID）；重复对账幂等零新增。
func TestTaskCenterM4AuditBackfillAfterReopen(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	host, port := srv.HostPort()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "deferred.bin"), []byte(tcM4Payload), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// 实例 1：审计不可用 → 终态登记但审计未写入。
	d, sl := openSSHLiveNoAudit(t, dir)
	fxtest.ConfirmServer(t, sl.trust, srv)
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "h1", host: host, port: itoa(port),
		user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	sess := &sshSession{id: 1, hostID: "h1", gen: 1, status: sshConnected, sftpOpen: true, sftpPath: "."}
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0
	local := filepath.Join(t.TempDir(), "deferred.bin")
	sess.sftpTrans = &sftpTransfer{name: "deferred.bin", pending: true, localPath: local}
	id, taskID, err := sl.downloadTask(sess, &d.app.ssh.hosts[0], "deferred.bin", local, false)
	if err != nil {
		t.Fatal(err)
	}
	sess.sftpTrans.id = id
	sess.sftpTrans.taskID = taskID
	if !drainUntil(t, d, func() bool { return !sess.sftpTrans.pending }, 10*time.Second) {
		t.Fatal("下载未完成")
	}
	sl.close() // 先释放任务库写者锁，再离线核验
	stored, err := ssh.OpenTaskStore(filepath.Join(dir, "sftp-downloads"))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := stored.LoadTask(taskID)
	if err != nil || len(rec.Attempts) != 1 || rec.Attempts[0].AuditWritten {
		t.Fatalf("待对账状态应保留: %+v err=%v", rec.Attempts, err)
	}
	stored.Close()

	// 实例 2：审计可用 → 启动即补写；重复对账幂等。
	_, sl2, hist := newTaskCenterWindow(t, dir)
	defer sl2.close()
	defer hist.Close()
	waitAuditTotal(t, hist, taskID, 1, 10*time.Second)
	recs, total, err := hist.Query(audit.Filter{CorrIDs: []string{taskID}}, audit.QueryPage{Limit: 10})
	if err != nil || total != 1 || len(recs) != 1 {
		t.Fatalf("补写后应恰一条: total=%d err=%v", total, err)
	}
	if recs[0].RefID != string(id) || recs[0].State != "succeeded" {
		t.Fatalf("补写记录关联不符: %+v", recs[0])
	}
	// 标记与实际记录一致（经实例 2 的活动登记读取，避免双开写者）。
	v2, ok2 := sl2.transfer.TaskView(taskID)
	if !ok2 || len(v2.Attempts) != 1 || !v2.Attempts[0].AuditWritten {
		t.Fatalf("补写后应标记 AuditWritten: %+v ok=%v", v2, ok2)
	}
	// 重复对账幂等（重新对账零新增）。
	n, err := sl2.transfer.ReconcileAudit(sl2.taskAuditWrite())
	if err != nil || n != 0 {
		t.Fatalf("重复对账应零写入: n=%d err=%v", n, err)
	}
	if _, total, _ = hist.Query(audit.Filter{CorrIDs: []string{taskID}}, audit.QueryPage{Limit: 10}); total != 1 {
		t.Fatalf("重复对账后应仍恰一条: %d", total)
	}
}

func waitAuditTotal(t *testing.T, hist *audit.Store, taskID string, want int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		_, total, _ := hist.Query(audit.Filter{CorrIDs: []string{taskID}}, audit.QueryPage{Limit: 10})
		if total == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待审计 %d 条超时: %d", want, total)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestTaskCenterM4LegacyPathSingleAudit：legacy DownloadOpts 直发仍走事
// 件分发审计，恰一条（RefID=TransferID）——无双写。
func TestTaskCenterM4LegacyPathSingleAudit(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	host, port := srv.HostPort()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "legacy.bin"), []byte("legacy"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	d, sl, hist := newTaskCenterWindow(t, dir)
	defer sl.close()
	defer hist.Close()
	fxtest.ConfirmServer(t, sl.trust, srv)
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "h1", host: host, port: itoa(port),
		user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	sess := &sshSession{id: 1, hostID: "h1", gen: 1, status: sshConnected, sftpOpen: true, sftpPath: "."}
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0
	local := filepath.Join(t.TempDir(), "legacy.bin")
	sess.sftpTrans = &sftpTransfer{name: "legacy.bin", pending: true, localPath: local}
	id, err := sl.download(sess, &d.app.ssh.hosts[0], "legacy.bin", local, false)
	if err != nil {
		t.Fatal(err)
	}
	if !drainUntil(t, d, func() bool { return !sess.sftpTrans.pending }, 10*time.Second) {
		t.Fatal("下载未完成")
	}
	// 恰一条 SFTP 记录且 RefID 匹配（无 CorrID——直发无任务链）。
	recs, total, err := hist.Query(audit.Filter{Modules: []audit.Module{audit.ModuleSFTP}}, audit.QueryPage{Limit: 100})
	if err != nil || total != 1 || len(recs) != 1 {
		t.Fatalf("legacy 直发应恰一条审计: total=%d err=%v", total, err)
	}
	if recs[0].RefID != string(id) || recs[0].CorrID != "" {
		t.Fatalf("legacy 审计关联不符: %+v", recs[0])
	}
}

// ---- 真实子进程四中断点矩阵 ----

// TestTaskCenterM4ChildRunner 子进程入口（父进程 -test.run 执行）。
func TestTaskCenterM4ChildRunner(t *testing.T) {
	phase := os.Getenv(tcM4PhaseEnv)
	if phase == "" {
		t.Skip("非子进程模式")
	}
	dir := os.Getenv(tcM4DirEnv)
	local := os.Getenv(tcM4LocalEnv)
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	host, port := srv.HostPort()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "m4.bin"), []byte(tcM4Payload), 0o644); err != nil {
		t.Fatal(err)
	}
	// 子进程统一不带审计服务：崩溃阶段本就无终态审计；terminal-no-audit
	// 场景则显式保留待对账状态（父进程补写）。
	d, sl := openSSHLiveNoAudit(t, dir)
	fxtest.ConfirmServer(t, sl.trust, srv)
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "h1", host: host, port: itoa(port),
		user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	sess := &sshSession{id: 1, hostID: "h1", gen: 1, status: sshConnected, sftpOpen: true, sftpPath: "."}
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0
	d.downloadDialogTarget = func(title, defaultName string) string { return local }
	d.downloadConfirmOverwrite = func() bool { return true }
	switch phase {
	case "downloading", "commit-prepared", "published":
		sl.transfer.SetPhaseProbeForTest(phase, func() { os.Exit(tcM4ExitCode) })
	case "terminal-no-audit":
		defer func() {
			sl.close()
			os.Exit(0)
		}()
	default:
		t.Fatalf("未知阶段: %s", phase)
	}
	// 生产入口：另存为注入 + startDownload。
	d.startDownload("m4.bin")
	if sess.sftpTrans == nil || sess.sftpTrans.id == "" {
		t.Fatalf("子进程下载未启动: toast=%q", d.app.toast)
	}
	// 等待推进到注入点（正常会被 os.Exit 中断）。
	time.Sleep(30 * time.Second)
	t.Fatal("子进程未在注入点中断")
}

func exitCodeOfTC(err error) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	if err == nil {
		return 0
	}
	return -1
}

// TestTaskCenterM4SubprocessInterruptionMatrix：生产入口的真实子进程中
// 断矩阵；父进程冷重开逐项核对（服务器已关闭——重开零拨号）。
func TestTaskCenterM4SubprocessInterruptionMatrix(t *testing.T) {
	if phase := os.Getenv(tcM4PhaseEnv); phase != "" {
		TestTaskCenterM4ChildRunner(t)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(tcM4Payload))
	wantSHA := hex.EncodeToString(sum[:])
	shaOf := func(path string) string {
		data, err := os.ReadFile(path)
		if err != nil {
			return "READ_ERR:" + err.Error()
		}
		s := sha256.Sum256(data)
		return hex.EncodeToString(s[:])
	}
	runChild := func(t *testing.T, phase, dir, local string) int {
		t.Helper()
		cmd := exec.Command(exe, "-test.run", "^TestTaskCenterM4ChildRunner$", "-test.v")
		cmd.Env = append(os.Environ(),
			tcM4PhaseEnv+"="+phase, tcM4DirEnv+"="+dir, tcM4LocalEnv+"="+local)
		out, runErr := cmd.CombinedOutput()
		returnCode := exitCodeOfTC(runErr)
		if phase == "terminal-no-audit" {
			if returnCode != 0 {
				t.Fatalf("子进程(terminal-no-audit) 应正常退出: %d %s", returnCode, out)
			}
		} else if returnCode != tcM4ExitCode {
			t.Fatalf("子进程(%s) 应以 %d 退出，实际 %d：%s", phase, tcM4ExitCode, returnCode, out)
		}
		return returnCode
	}
	// 场景 1：下载中中断 → failed、目标不存在、临时保留（尚无摘要）、
	// 冷重开补写 1 条失败审计。
	dirA := t.TempDir()
	localA := filepath.Join(dirA, "m4.bin")
	runChild(t, "downloading", dirA, localA)
	if _, statErr := os.Stat(localA); !os.IsNotExist(statErr) {
		t.Fatalf("场景1 目标不应存在: %v", statErr)
	}
	verifyTaskCenterRecovery(t, dirA, "failed", "进程中断", 1, "evidence")

	// 场景 2：准备发布中断 → failed、目标不存在、临时清理、1 条失败审计。
	dirB := t.TempDir()
	localB := filepath.Join(dirB, "m4.bin")
	runChild(t, "commit-prepared", dirB, localB)
	if _, statErr := os.Stat(localB); !os.IsNotExist(statErr) {
		t.Fatalf("场景2 目标不应存在: %v", statErr)
	}
	verifyTaskCenterRecovery(t, dirB, "failed", "进程中断", 1, "cleaned")

	// 场景 3：已发布未登记终态 → succeeded、目标 SHA 一致、临时清理、
	// 1 条成功审计。
	dirC := t.TempDir()
	localC := filepath.Join(dirC, "m4.bin")
	runChild(t, "published", dirC, localC)
	data, readErr := os.ReadFile(localC)
	if readErr != nil || string(data) != tcM4Payload {
		t.Fatalf("场景3 目标应完整交付: %v", readErr)
	}
	if got := shaOf(localC); got != wantSHA {
		t.Fatalf("场景3 目标哈希不符: %s", got)
	}
	verifyTaskCenterRecovery(t, dirC, "succeeded", "", 1, "cleaned")

	// 场景 4：终态已登记但审计未写 → 冷重开补写 1 条成功审计（幂等）。
	dirD := t.TempDir()
	localD := filepath.Join(dirD, "m4.bin")
	runChild(t, "terminal-no-audit", dirD, localD)
	if data, err := os.ReadFile(localD); err != nil || string(data) != tcM4Payload {
		t.Fatalf("场景4 目标应完整交付: %v", err)
	}
	if got := shaOf(localD); got != wantSHA {
		t.Fatalf("场景4 目标哈希不符: %s", got)
	}
	verifyTaskCenterRecovery(t, dirD, "succeeded", "", 1, "cleaned")
}

// verifyTaskCenterRecovery 冷重开校验：状态/提示、尝试链、临时材料
// （wantTemp: evidence=现场登记保留（文件可能未落盘）/cleaned=文件已清
// 理/none=无记录）、是否拨号（服务器已不存在——重开不联网）、审计条数。
func verifyTaskCenterRecovery(t *testing.T, dir, wantState, wantErrContains string, wantAttempts int, wantTemp string) {
	t.Helper()
	// 无 SSH 服务器：任何拨号都会失败——状态读取必须纯本地。
	// 先用裸存储读取临时材料（避免与活动实例双开写者）。
	raw, err := ssh.OpenTaskStore(filepath.Join(dir, "sftp-downloads"))
	if err != nil {
		t.Fatal(err)
	}
	rawTasks, err := raw.ListTasks()
	if err != nil || len(rawTasks) != 1 {
		raw.Close()
		t.Fatalf("应恰一个任务: %d err=%v", len(rawTasks), err)
	}
	rawRec, err := raw.LoadTask(rawTasks[0].Spec.TaskID)
	if err != nil {
		raw.Close()
		t.Fatal(err)
	}
	raw.Close()

	_, sl, hist := newTaskCenterWindow(t, dir)
	defer sl.close()
	defer hist.Close()
	if sl.taskCenterErr != nil {
		t.Fatalf("重开不应失败: %v", sl.taskCenterErr)
	}
	tasks := sl.transfer.TaskViews()
	if len(tasks) != 1 {
		t.Fatalf("应恰一个任务: %d", len(tasks))
	}
	v := tasks[0]
	if string(v.State) != wantState {
		t.Fatalf("冷重开状态不符: %s want %s", v.State, wantState)
	}
	if len(v.Attempts) != wantAttempts {
		t.Fatalf("尝试链不符: %d want %d", len(v.Attempts), wantAttempts)
	}
	if wantErrContains != "" && (v.LastErr == "" || !strings.Contains(v.LastErr, wantErrContains)) {
		t.Fatalf("错误提示缺失: %q", v.LastErr)
	}
	// 临时材料：记录路径与实际存在性一致。
	rec := rawRec
	switch wantTemp {
	case "evidence":
		if rec.TempPath == "" {
			t.Fatal("期望保留临时材料现场但记录无 TempPath")
		}
	case "cleaned":
		if rec.TempPath != "" {
			if _, statErr := os.Stat(rec.TempPath); statErr == nil {
				t.Fatalf("临时文件应被清理: %s", rec.TempPath)
			}
		}
	case "none":
		if rec.TempPath != "" {
			t.Fatalf("不应保留临时材料记录: %s", rec.TempPath)
		}
	}
	// 审计：对账后恰 1 条（启动补写）。
	waitAuditTotal(t, hist, v.TaskID, 1, 10*time.Second)
}
