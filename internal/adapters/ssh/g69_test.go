package ssh

// G69 · 目录浏览：握手后阻塞（子系统建立/读取）的取消与释放。

import (
	"context"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

// browseStallFixture 启用握手后阻塞夹具。
func browseStallFixture(t *testing.T) (*testSSHServer, *BrowseManager, *eventRecorder) {
	t.Helper()
	srv := newSSHServer(t, "ops", "pw-secret")
	srv.SetStallSFTP(true)
	store, err := sshcfg.Open(t.TempDir() + "/trust.json")
	if err != nil {
		t.Fatal(err)
	}
	ConfirmServerForTest(t, store, srv)
	rec := newEventRecorder()
	rec.subscribe()
	m := NewBrowseManager(store, rec.subs)
	t.Cleanup(m.Close)
	return srv, m, rec
}

func TestBrowseCancelDuringSubsystemStall(t *testing.T) {
	srv, m, rec := browseStallFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	id, err := m.ListDir(ctx, ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, ".")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // 进入子系统建立（阻塞）
	// context 取消：阻塞的建立阶段被解除。
	cancel()
	deadline := time.Now().Add(3 * time.Second)
	terminalFound := false
	for time.Now().Before(deadline) {
		for _, ev := range rec.snapshot() {
			if ev.ID == string(id) && ev.State == "canceled" {
				terminalFound = true
			}
		}
		if terminalFound {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !terminalFound {
		t.Fatalf("子系统阻塞取消应有 canceled 终态: %+v", rec.snapshot())
	}
	// 连接回收。
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && m.Active() != 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if m.Active() != 0 {
		t.Fatalf("浏览未回收: %d", m.Active())
	}
}

func TestBrowseCancelByIDDuringSubsystemStall(t *testing.T) {
	srv, m, rec := browseStallFixture(t)
	id, err := m.ListDir(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, ".")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	// 按请求 ID 取消。
	m.Cancel(id)
	deadline := time.Now().Add(3 * time.Second)
	found := false
	for time.Now().Before(deadline) && !found {
		for _, ev := range rec.snapshot() {
			if ev.ID == string(id) && ev.State == "canceled" {
				found = true
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !found {
		t.Fatalf("按 ID 取消应生效: %+v", rec.snapshot())
	}
	if m.Active() != 0 {
		t.Fatalf("回收失败: %d", m.Active())
	}
}

func TestBrowseCloseDuringSubsystemStall(t *testing.T) {
	srv, m, _ := browseStallFixture(t)
	if _, err := m.ListDir(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, "."); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	// Close：全部取消并等待退出（不永久阻塞）。
	done := make(chan struct{})
	go func() { m.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close 在阻塞夹具下未返回")
	}
	if m.Active() != 0 {
		t.Fatalf("Close 后残留: %d", m.Active())
	}
}

func TestOldBrowseResultsNotDeliveredAfterNew(t *testing.T) {
	srv, m, rec, root := browseFixture(t)
	_ = root
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	// 第一代浏览完成。
	id1, _ := m.ListDir(context.Background(), ftpTarget(srv), secrets, ".")
	terminal1 := waitBrowse(t, rec, id1, 10*time.Second)
	if terminal1.State != "ready" {
		t.Fatalf("第一代应 ready: %+v", terminal1)
	}
	// 新一代完成后：旧代事件数不变（旧代已终态，不会再发布）。
	before := 0
	for _, ev := range rec.snapshot() {
		if ev.ID == string(id1) {
			before++
		}
	}
	id2, _ := m.ListDir(context.Background(), ftpTarget(srv), secrets, ".")
	waitBrowse(t, rec, id2, 10*time.Second)
	after := 0
	for _, ev := range rec.snapshot() {
		if ev.ID == string(id1) {
			after++
		}
	}
	if before != after {
		t.Fatalf("旧代事件在终止后仍增长: %d → %d", before, after)
	}
}
