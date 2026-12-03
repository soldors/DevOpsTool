package ssh

// G-TC-M2 · 下载任务中心只读 DTO 回归：脱敏投影、序号排序、在途尝试
// 暴露与冷重开离线一致性（零拨号）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

// TestSFTPTaskViewProjection：冷重开场景的任务视图与磁盘登记一致，
// 状态文字与尝试链对齐，脱敏无凭据。
func TestSFTPTaskViewProjection(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "proj.bin")
	temp := filepath.Join(dir, strings.Replace(tempPatternFor("xfer-view-1"), "*", "0001", 1))
	writeM2Scene(t, dir, m2Scene{
		attemptID: "xfer-view-1",
		target:    target,
		temp:      temp,
		tempData:  []byte("prepared"),
	})
	_, m, err := reopenPersistent(t, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	id := taskIDOfScene(t, dir)
	view, ok := m.TaskView(id)
	if !ok {
		t.Fatal("任务视图应可读")
	}
	if view.TaskID != id || view.Seq != 1 {
		t.Fatalf("身份/序号不符: %+v", view)
	}
	if view.State != TaskFailed || view.StateText != "失败" {
		t.Fatalf("状态投影不符: %s/%s", view.State, view.StateText)
	}
	if view.LastErr == "" || !strings.Contains(view.LastErr, "进程中断") {
		t.Fatalf("结束原因缺失: %q", view.LastErr)
	}
	if len(view.Attempts) != 1 || view.Attempts[0].TransferID != "xfer-view-1" ||
		view.Attempts[0].State != TaskFailed || view.Attempts[0].Index != 1 {
		t.Fatalf("尝试链投影不符: %+v", view.Attempts)
	}
	if view.InFlight != "" {
		t.Fatalf("终态任务不应有在途尝试: %s", view.InFlight)
	}
	if strings.Contains(view.HostDisplay, "secret") || strings.Contains(view.LastErr, "secret") {
		t.Fatal("视图含凭据")
	}
}

// TestSFTPTaskViewsOrderAndInFlight：多个任务按登记序号升序；在途尝试
// 经 InFlight 暴露（取消作用于它），终态后清空。
func TestSFTPTaskViewsOrderAndInFlight(t *testing.T) {
	dir := t.TempDir()
	srv, _, _, root := sftpFixture(t)
	trust := m2TrustFor(t, srv)
	if err := os.WriteFile(filepath.Join(root, "a.bin"), []byte("aaa"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeTargetSpec := ftpTarget(srv)
	store, err := OpenTaskStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	mgr, err := NewTransferManagerWithStore(trust, core.NewDispatcher(), store)
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	// 任务 1：远端缺失 → 失败终态（先登记，序号 1）。
	spec1 := NewTransferTaskSpec(core.NewAssetID(), writeTargetSpec, "missing.bin", filepath.Join(dir, "m.bin"), false)
	if _, err := mgr.DownloadTask(ctxBackground(), spec1,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatal(err)
	}
	waitForTaskTerminal(t, mgr, spec1.TaskID, 30*time.Second)

	// 任务 2：阶段探针停在 downloading → 视图暴露 InFlight（序号 2）。
	release := make(chan struct{})
	mgr.SetPhaseProbeForTest("downloading", func() { <-release })
	spec2 := NewTransferTaskSpec(core.NewAssetID(), writeTargetSpec, "a.bin", filepath.Join(dir, "a.bin"), false)
	if _, err := mgr.DownloadTask(ctxBackground(), spec2,
		core.Secrets{"username": "ops", "password": "pw-secret"}, nil); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var view2 TaskView
	var ok2 bool
	for time.Now().Before(deadline) {
		if view2, ok2 = mgr.TaskView(spec2.TaskID); ok2 && view2.InFlight != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !ok2 || view2.InFlight == "" || view2.State != TaskInFlight || view2.StateText != "下载中" {
		t.Fatalf("在途视图不符: %+v", view2)
	}
	close(release)
	waitForTaskTerminal(t, mgr, spec2.TaskID, 30*time.Second)

	// 排序：按序号 1、2；终态后 InFlight 清空。
	views := mgr.TaskViews()
	if len(views) != 2 || views[0].Seq != 1 || views[1].Seq != 2 ||
		views[0].TaskID != spec1.TaskID || views[1].TaskID != spec2.TaskID {
		t.Fatalf("视图排序不符: %+v", views)
	}
	if views[1].InFlight != "" || views[1].State != TaskSucceeded {
		t.Fatalf("终态视图不符: %+v", views[1])
	}
}
