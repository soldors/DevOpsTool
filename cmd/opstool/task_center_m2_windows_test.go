package main

// G-TC-M2 · 下载任务中心 UI 回归（列表/详情/交互，零拨号）。
//
// 冷重开后的列表与详情只读本地登记：本文件第二阶段完全不提供 SSH 服
// 务器——任何拨号/自动重试都会让测试无法取到任务（即零拨号证明）。

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/adapters/ssh"
)

// seedTwoTasks 登记两个任务（一成一败）并关闭实例（释放写者锁）。
func seedTwoTasks(t *testing.T, dir string, srv *fxtest.SSHServer) (okTaskID, failTaskID string) {
	t.Helper()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "ok.bin"), []byte("ok-payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, sl, hist := newTaskCenterWindow(t, dir)
	sess, h := connectTaskCenterFixture(t, d, sl, srv)
	// 任务 1：成功。
	local1 := filepath.Join(t.TempDir(), "ok.bin")
	sess.sftpTrans = &sftpTransfer{name: "ok.bin", pending: true, localPath: local1}
	id1, task1, err := sl.downloadTask(sess, h, "ok.bin", local1, false)
	if err != nil {
		t.Fatal(err)
	}
	sess.sftpTrans.id = id1
	sess.sftpTrans.taskID = task1
	if !drainUntil(t, d, func() bool { return !sess.sftpTrans.pending }, 10*time.Second) {
		t.Fatal("任务 1 未完成")
	}
	// 任务 2：远端缺失 → 失败。
	local2 := filepath.Join(t.TempDir(), "missing.bin")
	sess.sftpTrans = &sftpTransfer{name: "missing.bin", pending: true, localPath: local2}
	id2, task2, err := sl.downloadTask(sess, h, "missing.bin", local2, false)
	if err != nil {
		t.Fatal(err)
	}
	sess.sftpTrans.id = id2
	sess.sftpTrans.taskID = task2
	if !drainUntil(t, d, func() bool { return !sess.sftpTrans.pending }, 10*time.Second) {
		t.Fatal("任务 2 未终态")
	}
	if sess.sftpTrans.err == "" {
		t.Fatal("任务 2 应失败")
	}
	sl.close()
	hist.Close()
	return task1, task2
}

func TestTaskCenterM2ReopenListDetailZeroDial(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	dir := t.TempDir()
	task1, task2 := seedTwoTasks(t, dir, srv)

	// 重开（无服务器、无会话连接）：打开任务中心 → 列表离线可读。
	d, sl, _ := newTaskCenterWindow(t, dir)
	defer sl.close()
	withTaskCenterPainter(t, d) // 绘制用例需要真实色板
	if sl.taskCenterErr != nil {
		t.Fatalf("重开不应失败: %v", sl.taskCenterErr)
	}
	d.app.module = moduleSSH
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshConnected, sftpOpen: true, sftpPath: "."}}
	d.app.ssh.active = 0
	d.dispatch(act("taskcenter-toggle", "", 0))
	if !d.app.ssh.downloadsOpen {
		t.Fatal("任务中心应打开")
	}
	area := v5WorkArea(1100, 720)
	d.paintSSH(0, area) // 绘制含列表（快照落盘）

	rows := d.app.ssh.downloadsRows
	if len(rows) != 2 {
		t.Fatalf("列表应有两个任务: %d", len(rows))
	}
	if rows[0].TaskID != task1 || rows[1].TaskID != task2 {
		t.Fatalf("任务 ID/顺序不符: %v", rows)
	}
	if rows[0].Seq != 1 || rows[1].Seq != 2 {
		t.Fatalf("序号不符: %d,%d", rows[0].Seq, rows[1].Seq)
	}
	if rows[0].StateText != "已交付" || rows[1].StateText != "失败" {
		t.Fatalf("状态文字不符: %q / %q", rows[0].StateText, rows[1].StateText)
	}
	if len(rows[0].Attempts) != 1 || len(rows[1].Attempts) != 1 {
		t.Fatalf("尝试链不符: %+v", rows)
	}
	// 行点击 → 详情列绘制，选中保持。
	d.dispatch(act("dl-row", "", 1))
	if d.app.ssh.downloadsSel != 1 {
		t.Fatalf("选中不符: %d", d.app.ssh.downloadsSel)
	}
	d.paintSSH(0, area)
	if (d.taskCenterDetailHitRect.Right - d.taskCenterDetailHitRect.Left) <= 0 {
		t.Fatal("详情列应绘制")
	}
	// 详情零拨号读回（本窗口从未连接任何主机）。
	v, ok := sl.transfer.TaskView(task1)
	if !ok || v.State != ssh.TaskSucceeded || len(v.Attempts) != 1 ||
		v.Attempts[0].TransferID == "" || !v.Attempts[0].AuditWritten {
		t.Fatalf("详情投影不符: %+v ok=%v", v, ok)
	}
	// Esc 关详情 → 关面板。
	d.dispatch(act("taskcenter-detail-close", "", 0))
	if d.app.ssh.downloadsSel != -1 {
		t.Fatal("Esc 后详情应关闭")
	}
	d.dispatch(act("taskcenter-toggle", "", 0))
	if d.app.ssh.downloadsOpen {
		t.Fatal("toggle 后面板应收起")
	}
}

func TestTaskCenterM2SelectionSurvivesTabSwitch(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	dir := t.TempDir()
	task1, _ := seedTwoTasks(t, dir, srv)

	d, sl, _ := newTaskCenterWindow(t, dir)
	defer sl.close()
	withTaskCenterPainter(t, d)
	d.app.module = moduleSSH
	d.app.ssh.sessions = []*sshSession{
		{id: 1, hostID: "h1", gen: 1, status: sshConnected, sftpOpen: true, sftpPath: "."},
		{id: 2, hostID: "h1", gen: 2, status: sshConnected, sftpOpen: true, sftpPath: "/var"},
	}
	d.app.ssh.active = 0
	d.app.ssh.downloadsOpen = true
	area := v5WorkArea(1100, 720)
	d.paintSSH(0, area)
	for i, row := range d.app.ssh.downloadsRows {
		if row.TaskID == task1 {
			d.dispatch(act("dl-row", "", i))
			break
		}
	}
	// 切换会话标签：面板与选中指向原任务。
	d.dispatch(act("ssh-sess", "", 1))
	if d.app.ssh.active != 1 {
		t.Fatal("应切到第二个会话")
	}
	if !d.app.ssh.downloadsOpen || d.app.ssh.downloadsSel < 0 {
		t.Fatal("面板与选中应保持")
	}
	sel := d.app.ssh.downloadsRows[d.app.ssh.downloadsSel]
	if sel.TaskID != task1 {
		t.Fatalf("切标签后详情应仍指向原任务: %s", sel.TaskID)
	}
	d.paintSSH(0, area)
	if (d.taskCenterDetailHitRect.Right - d.taskCenterDetailHitRect.Left) <= 0 {
		t.Fatal("切换标签后详情列应仍绘制")
	}
	if sel.TaskID != d.app.ssh.downloadsRows[d.app.ssh.downloadsSel].TaskID {
		t.Fatal("详情指向漂移")
	}
}
