package main

// G-TC-M1 · 生产下载接入持久任务中心（回环 fxtest 服务器集成测试）。
//
// 覆盖：正常下载登记任务并落盘、初始化失败/单写者冲突在下载入口明确
// 阻止（SSH 终端与目录浏览独立可用）、关闭后释放锁并可重开离线读回、
// TaskID/TransferID 事件关联与迟到事件不误报。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/audit"
	"opstool/internal/core/credentials"
)

// newTaskCenterWindow 构造带持久任务库的窗口与桥（返回审计存储供查询）。
// painter 仅在需要绘制的测试中构造（withTaskCenterPainter），避免为纯状
// 态测试创建 GDI 字体族（全套件下降低顶栏像素采样用例的资源压力）。
func newTaskCenterWindow(t *testing.T, dir string) (*nativeWindow, *sshLive, *audit.Store) {
	t.Helper()
	creds, err := credentials.Open(filepath.Join(dir, "creds.json"), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	hist, err := audit.Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hist.Close() })
	d := &nativeWindow{dpi: 96, app: newAppState(), hwnd: 1, liveDataDir: dir}
	d.sshPendingToken = map[int]string{}
	sl, err := openSSHLive(d, dir, creds, audit.NewService(hist))
	if err != nil {
		t.Fatal(err)
	}
	d.sshLive = sl
	if err := creds.Put("cred://ssh/test", credentials.KindUserPass,
		map[string]string{"username": "ops", "password": "secret"}); err != nil {
		t.Fatal(err)
	}
	return d, sl, hist
}

// withTaskCenterPainter 为需要绘制的测试构造真实色板（用后释放）。
func withTaskCenterPainter(t *testing.T, d *nativeWindow) {
	t.Helper()
	d.painter = newNativePainter(d.dpi, d.app.theme)
	d.paintHover = &hoverState{} // hoverIn 需要（锚点窗口同款）
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
}

// connectTaskCenterFixture 预置已连接会话与已确认指纹。
func connectTaskCenterFixture(t *testing.T, d *nativeWindow, sl *sshLive, srv *fxtest.SSHServer) (*sshSession, *sshHost) {
	t.Helper()
	fxtest.ConfirmServer(t, sl.trust, srv)
	host, port := srv.HostPort()
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "h1", host: host, port: itoa(port),
		user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshConnected, sftpOpen: true, sftpPath: "."}}
	d.app.ssh.active = 0
	return d.app.ssh.sessions[0], &d.app.ssh.hosts[0]
}

func TestTaskCenterM1DownloadPersistsTask(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	payload := "task-center-payload-中文"
	if err := os.WriteFile(filepath.Join(root, "report.txt"), []byte(payload), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	d, sl, hist := newTaskCenterWindow(t, dir)
	defer sl.close()
	sess, h := connectTaskCenterFixture(t, d, sl, srv)

	local := filepath.Join(t.TempDir(), "out.txt")
	sess.sftpTrans = &sftpTransfer{name: "report.txt", pending: true, localPath: local}
	id, taskID, err := sl.downloadTask(sess, h, "report.txt", local, false)
	sess.sftpTrans.id = id // 与生产 startDownload 一致：TaskID/TransferID 关联
	sess.sftpTrans.taskID = taskID
	if err != nil {
		t.Fatalf("downloadTask start failed: %v", err)
	}
	if id == "" || taskID == "" || id == core.TransferID(taskID) || sess.sftpTrans.taskID != taskID {
		t.Fatalf("TaskID/TransferID 关联不符: id=%q taskID=%q trans=%+v", id, taskID, sess.sftpTrans)
	}
	if !drainUntil(t, d, func() bool {
		return sess.sftpTrans != nil && !sess.sftpTrans.pending && sess.sftpTrans.err == ""
	}, 10*time.Second) {
		t.Fatalf("下载未完成: %+v", sess.sftpTrans)
	}
	data, _ := os.ReadFile(local)
	if string(data) != payload {
		t.Fatalf("content=%q want %q", data, payload)
	}
	// 任务登记与终态离线可读（零拨号）。
	state, attempts, lastErr := sl.transfer.TaskState(taskID)
	if state != ssh.TaskSucceeded || attempts != 1 || lastErr != nil {
		t.Fatalf("任务状态不符: %s/%d err=%v", state, attempts, lastErr)
	}
	if _, ok := sl.transfer.TaskSpec(taskID); !ok {
		t.Fatal("冻结 spec 应可读")
	}
	// 单一终态审计路径：恰一条记录，CorrID=TaskID、RefID=TransferID。
	recs, total, err := hist.Query(audit.Filter{CorrIDs: []string{taskID}}, audit.QueryPage{Limit: 10})
	if err != nil || total != 1 || len(recs) != 1 {
		t.Fatalf("审计应恰一条: total=%d err=%v", total, err)
	}
	if recs[0].RefID != string(id) || recs[0].CorrID != taskID || recs[0].State != "succeeded" {
		t.Fatalf("审计关联不符: %+v", recs[0])
	}
	if strings.Contains(recs[0].Target, "secret") || strings.Contains(recs[0].Message, "secret") {
		t.Fatal("审计含凭据")
	}
}

func TestTaskCenterM1InitFailureBlocksDownloadKeepsBrowse(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "f.bin"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// 先占住 sftp-downloads 写者锁（模拟已有实例）。
	blocker, err := ssh.OpenTaskStore(filepath.Join(dir, "sftp-downloads"))
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	d, sl, _ := newTaskCenterWindow(t, dir)
	defer sl.close()
	if sl.taskCenterErr == nil || !core.IsKind(sl.taskCenterErr, core.ErrState) {
		t.Fatalf("单写者冲突应置 taskCenterErr: %v", sl.taskCenterErr)
	}
	sess, _ := connectTaskCenterFixture(t, d, sl, srv)
	// 下载入口阻止：另存为对话框不弹出。
	dialogOpened := false
	d.downloadDialogTarget = func(title, defaultName string) string {
		dialogOpened = true
		return filepath.Join(t.TempDir(), "out.bin")
	}
	d.startDownload("f.bin")
	if dialogOpened {
		t.Fatal("初始化失败时不应弹出另存为对话框")
	}
	if !strings.Contains(d.app.toast, "下载任务存储不可用") {
		t.Fatalf("应明确提示阻止: %q", d.app.toast)
	}
	if sess.sftpTrans != nil {
		t.Fatalf("不应创建传输: %+v", sess.sftpTrans)
	}
	// SSH 终端与目录浏览独立可用（零任务库拨号路径）。
	sl.listDir(sess, &d.app.ssh.hosts[0], ".")
	if !drainUntil(t, d, func() bool { return len(sess.sftpEntries) > 0 }, 5*time.Second) {
		t.Fatalf("目录浏览应独立可用: toast=%q", d.app.toast)
	}
}

func TestTaskCenterM1ReopenAfterCloseReadsOffline(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "r.bin"), []byte("reopen"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	d, sl, hist := newTaskCenterWindow(t, dir)
	sess, h := connectTaskCenterFixture(t, d, sl, srv)
	local := filepath.Join(t.TempDir(), "out.bin")
	sess.sftpTrans = &sftpTransfer{name: "r.bin", pending: true, localPath: local}
	id, taskID, err := sl.downloadTask(sess, h, "r.bin", local, false)
	sess.sftpTrans.id = id
	sess.sftpTrans.taskID = taskID
	if err != nil {
		t.Fatal(err)
	}
	if !drainUntil(t, d, func() bool {
		return sess.sftpTrans != nil && !sess.sftpTrans.pending
	}, 10*time.Second) {
		t.Fatal("下载未完成")
	}
	sl.close()   // 释放单写者锁
	hist.Close() // 审计单写者：重开前释放

	// 重开：离线读回原任务（零拨号、状态与尝试链一致）。
	_, sl2, _ := newTaskCenterWindow(t, dir)
	defer sl2.close()
	if sl2.taskCenterErr != nil {
		t.Fatalf("关闭后应可重开: %v", sl2.taskCenterErr)
	}
	state, attempts, _ := sl2.transfer.TaskState(taskID)
	if state != ssh.TaskSucceeded || attempts != 1 {
		t.Fatalf("冷重开状态不符: %s/%d", state, attempts)
	}
	chain := sl2.transfer.TaskAttempts(taskID)
	if len(chain) != 1 || chain[0] == "" {
		t.Fatalf("尝试链不符: %v", chain)
	}
}

func TestTaskCenterM1LateEventsDoNotResurrectTransfer(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "late.bin"), []byte("late"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	d, sl, _ := newTaskCenterWindow(t, dir)
	defer sl.close()
	sess, h := connectTaskCenterFixture(t, d, sl, srv)
	local := filepath.Join(t.TempDir(), "out.bin")
	sess.sftpTrans = &sftpTransfer{name: "late.bin", pending: true, localPath: local}
	id, taskID, err := sl.downloadTask(sess, h, "late.bin", local, false)
	sess.sftpTrans.id = id
	sess.sftpTrans.taskID = taskID
	if err != nil {
		t.Fatal(err)
	}
	if !drainUntil(t, d, func() bool {
		return sess.sftpTrans != nil && !sess.sftpTrans.pending
	}, 10*time.Second) {
		t.Fatal("下载未完成")
	}
	// 迟到的 running 事件不应复活终态卡片。
	d.onLiveTransferState(sess.id, id, "running", nil, &ssh.TransferProgress{TransferID: id, TaskID: taskID, Bytes: 1, Total: 4}, nil)
	if sess.sftpTrans.pending || sess.sftpTrans.canceled || sess.sftpTrans.err != "" {
		t.Fatalf("迟到事件不应改写终态: %+v", sess.sftpTrans)
	}
	// 切换会话标签：另一会话不受原任务事件影响。
	d.app.ssh.sessions = append(d.app.ssh.sessions, &sshSession{id: 2, hostID: "h1", gen: 2, status: sshConnected, sftpOpen: true, sftpPath: "."})
	d.app.ssh.active = 1
	d.onLiveTransferState(2, id, "running", nil, nil, nil)
	if d.app.ssh.sessions[1].sftpTrans != nil {
		t.Fatal("迟到事件不应归属到其他会话")
	}
}
