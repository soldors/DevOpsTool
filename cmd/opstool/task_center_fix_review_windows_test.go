package main

// G-TC-FIX · 联审修复回归（在独立评审 overlay 之上的深化验收）。
//
//   - FIX1：删除原资产后，同地址同用户名的新资产不得接管——显式重试在
//     解析凭据、拨号和新尝试登记之前拒绝（0 凭据解析、0 拨号、0 新尝试）；
//     相同 ID 的正常重试仍保留 TaskID、生成新 TransferID；
//   - FIX2：覆盖授权绑定用户确认时看到的文件——确认弹框停留期间目标被
//     替换，点确认后不得产生新覆盖授权；对新目标再次明确确认后才允许
//     重试（首次下载覆盖确认入口与重新确认入口同等约束）；
//   - FIX3：缺少环境证据的旧记录保留待对账并明确原因（不默认测试环境）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/adapters/ssh"
	"opstool/internal/core/audit"
)

// TestTaskCenterFix1DeletedAssetRetryBlockedBeforeDial：删除原资产并新
// 建同地址同用户名资产后，显式重试被拒绝且不产生任何新尝试。
func TestTaskCenterFix1DeletedAssetRetryBlockedBeforeDial(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	dir := t.TempDir()
	d, sl, _ := newTaskCenterWindow(t, dir)
	defer sl.close()
	withTaskCenterPainter(t, d) // selectTaskAndPaint 绘制需要色板
	sess, h := connectTaskCenterFixture(t, d, sl, srv)

	local := filepath.Join(t.TempDir(), "r.bin")
	sess.sftpTrans = &sftpTransfer{name: "r.bin", pending: true, localPath: local}
	id, taskID, err := sl.downloadTask(sess, h, "r.bin", local, false)
	if err != nil {
		t.Fatal(err)
	}
	sess.sftpTrans.id = id
	sess.sftpTrans.taskID = taskID
	drainUntil(t, d, func() bool { return !sess.sftpTrans.pending }, 10*time.Second)
	if st, _, _ := sl.transfer.TaskState(taskID); st != ssh.TaskFailed {
		t.Fatalf("首次尝试应失败: %s", st)
	}

	// 删除原资产，另建同地址同用户名的新资产（不同 ID）。
	d.app.ssh.hosts = []sshHost{{id: "replacement", name: "replacement",
		host: h.host, port: h.port, user: h.user, credRef: h.credRef, env: h.env, live: true}}
	selectTaskAndPaint(t, d, taskID)
	d.dispatch(act("dl-retry", "", 0))
	if !strings.Contains(d.app.toast, "资产已删除") {
		t.Fatalf("同地址接管应被拒绝: %q", d.app.toast)
	}
	// 0 新尝试（=> 0 凭据解析、0 拨号——RetryTask 是唯一拨号入口）。
	if chain := sl.transfer.TaskAttempts(taskID); len(chain) != 1 {
		t.Fatalf("接管被拒后不应产生新尝试: %v", chain)
	}

	// 相同 ID 恢复资产后，显式重试保留 TaskID 并生成新 TransferID。
	d.app.ssh.hosts[0].id = h.id
	selectTaskAndPaint(t, d, taskID)
	if err := os.WriteFile(filepath.Join(root, "r.bin"), []byte("fix1-payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.dispatch(act("dl-retry", "", 0))
	if !drainUntil(t, d, func() bool {
		st, _, _ := sl.transfer.TaskState(taskID)
		return st == ssh.TaskSucceeded
	}, 15*time.Second) {
		t.Fatal("同 ID 恢复后重试应成功")
	}
	chain := sl.transfer.TaskAttempts(taskID)
	if len(chain) != 2 || chain[0] != id || chain[1] == id {
		t.Fatalf("尝试链不符: %v (首次=%q)", chain, id)
	}
}

// TestTaskCenterFix2FirstDownloadOverwriteBindsConfirmedFile：首次下载的
// 覆盖确认入口——确认弹框停留期间目标被替换，点确认后内核提交前复核拒
// 绝（任务冲突、原文件保留、无尝试）；对新目标再次明确确认后重试成功。
func TestTaskCenterFix2FirstDownloadOverwriteBindsConfirmedFile(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "ov.bin"), []byte("remote-payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	d, sl, _ := newTaskCenterWindow(t, dir)
	defer sl.close()
	withTaskCenterPainter(t, d)
	sess, _ := connectTaskCenterFixture(t, d, sl, srv)
	d.app.ssh.sessions[0].sftpPath = "."

	local := filepath.Join(t.TempDir(), "ov.bin")
	if err := os.WriteFile(local, []byte("displayed-at-confirm"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.downloadDialogTarget = func(title, defaultName string) string { return local }
	// 确认弹框停留期间目标被外部替换。
	d.downloadConfirmOverwrite = func() bool {
		if err := os.WriteFile(local, []byte("replacement-during-confirm"), 0o600); err != nil {
			t.Fatal(err)
		}
		return true
	}
	d.startDownload("ov.bin")
	if sess.sftpTrans == nil || sess.sftpTrans.err == "" {
		t.Fatalf("确认后替换应被内核复核拒绝: %+v", sess.sftpTrans)
	}
	if !strings.Contains(sess.sftpTrans.err, "已变化") {
		t.Fatalf("错误应说明目标已变化: %q", sess.sftpTrans.err)
	}
	// 原文件保留、无尝试产生（冲突拒绝发生在首次提交——任务已登记）。
	if data, _ := os.ReadFile(local); string(data) != "replacement-during-confirm" {
		t.Fatal("确认后替换的内容不应被覆盖")
	}
	tasks := sl.transfer.TaskViews()
	if len(tasks) != 1 {
		t.Fatalf("应恰一个任务: %d", len(tasks))
	}
	taskID := tasks[0].TaskID
	if chain := sl.transfer.TaskAttempts(taskID); len(chain) != 0 {
		t.Fatalf("冲突拒绝不应产生尝试: %v", chain)
	}
	if st, _, _ := sl.transfer.TaskState(taskID); st != ssh.TaskConflict {
		t.Fatalf("任务应为冲突终态: %s", st)
	}
	// 对新目标再次明确确认（重新确认入口，指纹在弹框前读取）→ 重试成功。
	d.reconfirmOverwriteConfirm = func() bool { return true }
	d.app.ssh.downloadsRows = nil
	selectTaskAndPaint(t, d, taskID)
	d.dispatch(act("dl-reconfirm", "", 0))
	if st, _, _ := sl.transfer.TaskState(taskID); st != ssh.TaskConflict {
		t.Fatalf("重新确认只绑定授权: %s", st)
	}
	selectTaskAndPaint(t, d, taskID)
	d.dispatch(act("dl-retry", "", 0))
	if !drainUntil(t, d, func() bool {
		st, _, _ := sl.transfer.TaskState(taskID)
		return st == ssh.TaskSucceeded
	}, 15*time.Second) {
		t.Fatal("对新目标明确确认后重试应成功")
	}
	if data, _ := os.ReadFile(local); string(data) != "remote-payload" {
		t.Fatalf("重试应完整替换: %q", data)
	}
}

// TestTaskCenterFix3EnvlessLegacyRecordStaysPending：缺少环境证据的旧记
// 录——对账保留待对账并返回明确原因（不默认测试环境）。
func TestTaskCenterFix3EnvlessLegacyRecordStaysPending(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	host, port := srv.HostPort()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "legacy.bin"), []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// 实例 1：审计不可用 → 尝试未标记（模拟待对账的旧记录）。
	d, sl := openSSHLiveNoAudit(t, dir)
	fxtest.ConfirmServer(t, sl.trust, srv)
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "h1", host: host, port: itoa(port),
		user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	sess := &sshSession{id: 1, hostID: "h1", gen: 1, status: sshConnected, sftpOpen: true, sftpPath: "."}
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0
	h := &d.app.ssh.hosts[0]
	local := filepath.Join(t.TempDir(), "legacy.bin")
	sess.sftpTrans = &sftpTransfer{name: "legacy.bin", pending: true, localPath: local}
	id, taskID, err := sl.downloadTask(sess, h, "legacy.bin", local, false)
	if err != nil {
		t.Fatal(err)
	}
	sess.sftpTrans.id = id
	sess.sftpTrans.taskID = taskID
	if !drainUntil(t, d, func() bool { return !sess.sftpTrans.pending }, 10*time.Second) {
		t.Fatal("下载未完成")
	}
	// 改造为旧格式记录：清空冻结环境归属。
	sl.close()
	store, err := ssh.OpenTaskStore(filepath.Join(dir, "sftp-downloads"))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := store.LoadTask(taskID)
	if err != nil {
		store.Close()
		t.Fatal(err)
	}
	rec.Spec.Environment = ""
	if err := store.SaveTask(taskID, rec); err != nil {
		store.Close()
		t.Fatal(err)
	}
	store.Close()

	// 离线重开：对账不产生记录（保留待对账），错误说明原因。
	_, sl2, hist2 := newTaskCenterWindow(t, dir)
	defer sl2.close()
	defer hist2.Close()
	n, err := sl2.transfer.ReconcileAudit(sl2.taskAuditWrite())
	if n != 0 || err == nil || !strings.Contains(sshErrText(err), "缺少环境归属证据") {
		t.Fatalf("旧记录应保留待对账并说明原因: n=%d err=%v", n, err)
	}
	if _, total, _ := hist2.Query(audit.Filter{CorrIDs: []string{taskID}}, audit.QueryPage{Limit: 10}); total != 0 {
		t.Fatal("缺少环境证据的旧记录不应补写")
	}
	// 任务记录标记未预置（经活动实例的登记读取，避免双开写者）。
	v3, ok3 := sl2.transfer.TaskView(taskID)
	if !ok3 || len(v3.Attempts) != 1 || v3.Attempts[0].AuditWritten {
		t.Fatalf("待对账状态应保留: %+v ok=%v", v3, ok3)
	}
}
