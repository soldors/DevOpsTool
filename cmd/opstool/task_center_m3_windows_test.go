package main

// G-TC-M3 · 恢复操作回归（回环服务器）：取消只作用当前在途尝试、显式
// 重试保留 TaskID 且尝试递增、资产删除/身份变化/凭据不可用阻止误连、
// 目标冲突经确认后 ReconfirmOverwrite 再重试。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
)

// selectTaskAndPaint 打开任务中心、刷新列表并选中任务（返回行下标）。
func selectTaskAndPaint(t *testing.T, d *nativeWindow, taskID string) int {
	t.Helper()
	d.app.module = moduleSSH
	d.app.ssh.downloadsOpen = true
	area := v5WorkArea(1100, 720)
	d.paintSSH(0, area)
	for i, row := range d.app.ssh.downloadsRows {
		if row.TaskID == taskID {
			d.dispatch(act("dl-row", "", i))
			d.paintSSH(0, area)
			return i
		}
	}
	t.Fatalf("列表未找到任务 %s: %d 行", taskID, len(d.app.ssh.downloadsRows))
	return -1
}

func TestTaskCenterM3CancelInFlightOnly(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "big.bin"), []byte(strings.Repeat("B", 1<<20)), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	d, sl, _ := newTaskCenterWindow(t, dir)
	withTaskCenterPainter(t, d)
	defer sl.close()
	sess, h := connectTaskCenterFixture(t, d, sl, srv)

	release := make(chan struct{})
	sl.transfer.SetPhaseProbeForTest("downloading", func() { <-release })
	local := filepath.Join(t.TempDir(), "big.bin")
	sess.sftpTrans = &sftpTransfer{name: "big.bin", pending: true, localPath: local}
	id, taskID, err := sl.downloadTask(sess, h, "big.bin", local, false)
	if err != nil {
		t.Fatal(err)
	}
	sess.sftpTrans.id = id
	sess.sftpTrans.taskID = taskID
	d.app.ssh.downloadsOpen = true // 打开任务中心（视图投影才可用）
	// 等待视图暴露在途尝试。
	deadline := time.Now().Add(5 * time.Second)
	var inFlight core.TransferID
	for time.Now().Before(deadline) {
		d.paintSSH(0, v5WorkArea(1100, 720))
		if len(d.app.ssh.downloadsRows) > 0 && d.app.ssh.downloadsRows[0].InFlight != "" {
			inFlight = d.app.ssh.downloadsRows[0].InFlight
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if inFlight == "" || inFlight != id {
		t.Fatalf("在途尝试应暴露且为当前 TransferID: %q want %q", inFlight, id)
	}
	selectTaskAndPaint(t, d, taskID)
	// 重复点击取消（幂等）。
	d.dispatch(act("dl-cancel", "", 0))
	d.dispatch(act("dl-cancel", "", 0))
	close(release)
	if !drainUntil(t, d, func() bool {
		st, _, _ := sl.transfer.TaskState(taskID)
		return st == ssh.TaskCanceled
	}, 10*time.Second) {
		t.Fatal("取消后应到达 canceled 终态")
	}
	// 终态后取消按钮消失（无在途）。
	selectTaskAndPaint(t, d, taskID)
	v := d.app.ssh.downloadsRows[d.app.ssh.downloadsSel]
	if v.InFlight != "" || v.State != ssh.TaskCanceled || v.StateText != "已取消" {
		t.Fatalf("终态视图不符: %+v", v)
	}
}

func TestTaskCenterM3RetryAfterFailureKeepsTaskID(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	dir := t.TempDir()
	d, sl, _ := newTaskCenterWindow(t, dir)
	withTaskCenterPainter(t, d)
	defer sl.close()
	sess, h := connectTaskCenterFixture(t, d, sl, srv)

	// 任务 1：远端缺失 → 失败。
	local := filepath.Join(t.TempDir(), "r.bin")
	sess.sftpTrans = &sftpTransfer{name: "r.bin", pending: true, localPath: local}
	id1, taskID, err := sl.downloadTask(sess, h, "r.bin", local, false)
	if err != nil {
		t.Fatal(err)
	}
	sess.sftpTrans.id = id1
	sess.sftpTrans.taskID = taskID
	drainUntil(t, d, func() bool { return !sess.sftpTrans.pending }, 10*time.Second)
	if st, _, _ := sl.transfer.TaskState(taskID); st != ssh.TaskFailed {
		t.Fatalf("首次尝试应失败: %s", st)
	}
	// 远端就位 → 任务中心显式重试。
	if err := os.WriteFile(filepath.Join(root, "r.bin"), []byte("retry-payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	selectTaskAndPaint(t, d, taskID)
	d.dispatch(act("dl-retry", "", 0))
	if !drainUntil(t, d, func() bool {
		st, _, _ := sl.transfer.TaskState(taskID)
		return st == ssh.TaskSucceeded
	}, 15*time.Second) {
		t.Fatal("重试应成功")
	}
	// TaskID 保留、尝试序号递增、新 TransferID。
	chain := sl.transfer.TaskAttempts(taskID)
	if len(chain) != 2 || chain[0] != id1 || chain[1] == id1 {
		t.Fatalf("尝试链不符: %v (首次=%q)", chain, id1)
	}
	v, _ := sl.transfer.TaskView(taskID)
	if v.Seq != 1 || len(v.Attempts) != 2 || v.Attempts[1].Index != 2 {
		t.Fatalf("尝试序号应递增: %+v", v)
	}
	data, _ := os.ReadFile(local)
	if string(data) != "retry-payload" {
		t.Fatalf("重试交付不符: %q", data)
	}
	// 已成功任务再点重试 → 拒绝。
	selectTaskAndPaint(t, d, taskID)
	d.dispatch(act("dl-retry", "", 0))
	if !strings.Contains(d.app.toast, "已交付") {
		t.Fatalf("成功任务应拒绝重试: %q", d.app.toast)
	}
}

func TestTaskCenterM3RetryBlocksIdentityChangeAndDeletedAsset(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	dir := t.TempDir()
	d, sl, _ := newTaskCenterWindow(t, dir)
	withTaskCenterPainter(t, d)
	defer sl.close()
	sess, h := connectTaskCenterFixture(t, d, sl, srv)

	local := filepath.Join(t.TempDir(), "r.bin")
	sess.sftpTrans = &sftpTransfer{name: "r.bin", pending: true, localPath: local}
	id1, taskID, err := sl.downloadTask(sess, h, "r.bin", local, false)
	if err != nil {
		t.Fatal(err)
	}
	sess.sftpTrans.id = id1
	sess.sftpTrans.taskID = taskID
	drainUntil(t, d, func() bool { return !sess.sftpTrans.pending }, 10*time.Second)

	// 身份变化：主机记录改指向另一台服务器（端口不同）。
	other := fxtest.NewSSHServer(t, "ops", "secret")
	defer other.Close()
	ohost, oport := other.HostPort()
	d.app.ssh.hosts[0].host, d.app.ssh.hosts[0].port = ohost, itoa(oport)
	selectTaskAndPaint(t, d, taskID)
	d.dispatch(act("dl-retry", "", 0))
	if !strings.Contains(d.app.toast, "连接身份已变化") {
		t.Fatalf("身份变化应阻止重试: %q", d.app.toast)
	}
	if len(sl.transfer.TaskAttempts(taskID)) != 1 {
		t.Fatal("身份变化后不应产生新尝试")
	}
	// 资产删除：主机清单清空 → 阻止。
	d.app.ssh.hosts = nil
	selectTaskAndPaint(t, d, taskID)
	d.dispatch(act("dl-retry", "", 0))
	if !strings.Contains(d.app.toast, "资产已删除") {
		t.Fatalf("资产删除应阻止重试: %q", d.app.toast)
	}
	if len(sl.transfer.TaskAttempts(taskID)) != 1 {
		t.Fatal("资产删除后不应产生新尝试")
	}
}

func TestTaskCenterM3ConflictReconfirmThenRetry(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	dir := t.TempDir()
	d, sl, _ := newTaskCenterWindow(t, dir)
	withTaskCenterPainter(t, d)
	defer sl.close()
	sess, h := connectTaskCenterFixture(t, d, sl, srv)

	// 任务 1：远端缺失 → 失败（目标尚不存在）。
	local := filepath.Join(t.TempDir(), "c.bin")
	sess.sftpTrans = &sftpTransfer{name: "c.bin", pending: true, localPath: local}
	id1, taskID, err := sl.downloadTask(sess, h, "c.bin", local, false)
	if err != nil {
		t.Fatal(err)
	}
	sess.sftpTrans.id = id1
	sess.sftpTrans.taskID = taskID
	drainUntil(t, d, func() bool { return !sess.sftpTrans.pending }, 10*time.Second)
	// 外部创建目标 → 显式重试被冲突拒绝（任务置 target-conflict）。
	if err := os.WriteFile(local, []byte("external-local"), 0o600); err != nil {
		t.Fatal(err)
	}
	selectTaskAndPaint(t, d, taskID)
	d.dispatch(act("dl-retry", "", 0))
	if !drainUntil(t, d, func() bool {
		st, _, _ := sl.transfer.TaskState(taskID)
		return st == ssh.TaskConflict
	}, 5*time.Second) {
		t.Fatal("外部目标应导致冲突终态")
	}
	// 拒绝确认 → 保持冲突、目标原样。
	confirmed := false
	d.reconfirmOverwriteConfirm = func() bool { confirmed = true; return false }
	selectTaskAndPaint(t, d, taskID)
	d.dispatch(act("dl-reconfirm", "", 0))
	if !confirmed || !strings.Contains(d.app.toast, "未重新确认") {
		t.Fatalf("拒绝路径应保留冲突: %q", d.app.toast)
	}
	if data, _ := os.ReadFile(local); string(data) != "external-local" {
		t.Fatal("拒绝确认后目标不应被改动")
	}
	// 确认 → 重新绑定 → 远端就位 → 重试成功并完整替换。
	d.reconfirmOverwriteConfirm = func() bool { return true }
	selectTaskAndPaint(t, d, taskID)
	d.dispatch(act("dl-reconfirm", "", 0))
	if st, _, _ := sl.transfer.TaskState(taskID); st != ssh.TaskConflict {
		t.Fatalf("重新确认只绑定授权，不改任务状态: %s", st)
	}
	if err := os.WriteFile(filepath.Join(root, "c.bin"), []byte("conflict-retry-payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	selectTaskAndPaint(t, d, taskID)
	d.dispatch(act("dl-retry", "", 0))
	if !drainUntil(t, d, func() bool {
		st, _, _ := sl.transfer.TaskState(taskID)
		return st == ssh.TaskSucceeded
	}, 15*time.Second) {
		t.Fatal("重新确认后重试应成功")
	}
	if data, _ := os.ReadFile(local); string(data) != "conflict-retry-payload" {
		t.Fatalf("重试应完整替换: %q", data)
	}
	// 冲突拒绝不产生尝试：链应为 初始失败 + 重试成功 = 2。
	chain := sl.transfer.TaskAttempts(taskID)
	if len(chain) != 2 || chain[0] != id1 || chain[1] == id1 {
		t.Fatalf("尝试链不符: %v (首次=%q)", chain, id1)
	}
}
func TestTaskCenterM3RetryBlocksUnavailableCredentials(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	dir := t.TempDir()
	d, sl, _ := newTaskCenterWindow(t, dir)
	withTaskCenterPainter(t, d)
	defer sl.close()
	sess, h := connectTaskCenterFixture(t, d, sl, srv)

	local := filepath.Join(t.TempDir(), "r.bin")
	sess.sftpTrans = &sftpTransfer{name: "r.bin", pending: true, localPath: local}
	id1, taskID, err := sl.downloadTask(sess, h, "r.bin", local, false)
	if err != nil {
		t.Fatal(err)
	}
	sess.sftpTrans.id = id1
	sess.sftpTrans.taskID = taskID
	drainUntil(t, d, func() bool { return !sess.sftpTrans.pending }, 10*time.Second)
	// 凭据引用失效 → 重试被凭据守卫阻止。
	d.app.ssh.hosts[0].credRef = "cred://ssh/gone"
	selectTaskAndPaint(t, d, taskID)
	d.dispatch(act("dl-retry", "", 0))
	if !strings.Contains(d.app.toast, "凭据不可用") {
		t.Fatalf("凭据不可用应阻止重试: %q", d.app.toast)
	}
	if len(sl.transfer.TaskAttempts(taskID)) != 1 {
		t.Fatal("凭据不可用后不应产生新尝试")
	}
}
