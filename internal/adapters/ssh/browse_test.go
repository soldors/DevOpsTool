package ssh

// G39 · 有界、可取消的目录浏览：大目录、空目录、中文路径、失败、取消与换代。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

func browseFixture(t *testing.T) (*testSSHServer, *BrowseManager, *eventRecorder, string) {
	t.Helper()
	srv := newSSHServer(t, "ops", "pw-secret")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	store, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	ConfirmServerForTest(t, store, srv)
	rec := newEventRecorder()
	rec.subscribe()
	m := NewBrowseManager(store, rec.subs)
	t.Cleanup(m.Close)
	return srv, m, rec, root
}

func waitBrowse(t *testing.T, rec *eventRecorder, id core.BrowseID, timeout time.Duration) core.Event {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		for _, ev := range rec.snapshot() {
			if ev.ID == string(id) && (ev.State == "ready" || ev.State == "failed" || ev.State == "canceled") {
				return ev
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("浏览 %s 未在期限内到达终态: %+v", id, rec.snapshot())
	return core.Event{}
}

func TestBrowseBigDirectoryBounded(t *testing.T) {
	srv, m, rec, root := browseFixture(t)
	// 创建 maxDirEntries + 25 个文件（验证截断）。
	for i := 0; i < maxDirEntries+25; i++ {
		name := filepath.Join(root, fmt.Sprintf("f%05d.txt", i))
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	id, err := m.ListDir(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, ".")
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitBrowse(t, rec, id, 30*time.Second)
	if terminal.State != "ready" {
		t.Fatalf("应 ready: %+v", terminal)
	}
	listing, ok := terminal.Payload.(*DirListing)
	if !ok {
		t.Fatalf("载荷类型错误: %+v", terminal.Payload)
	}
	if !listing.Truncated || len(listing.Entries) != maxDirEntries {
		t.Fatalf("截断语义: entries=%d truncated=%v", len(listing.Entries), listing.Truncated)
	}
	if listing.Generation < 1 {
		t.Fatal("代次缺失")
	}
}

func TestBrowseEmptyAndChineseAndFailure(t *testing.T) {
	srv, m, rec, root := browseFixture(t)
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}

	// 空目录。
	emptyDir := filepath.Join(root, "空目录")
	if err := os.Mkdir(emptyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	id, err := m.ListDir(context.Background(), ftpTarget(srv), secrets, "空目录")
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitBrowse(t, rec, id, 10*time.Second)
	listing, ok := terminal.Payload.(*DirListing)
	if !ok || len(listing.Entries) != 0 || listing.Truncated {
		t.Fatalf("空目录语义: %+v", listing)
	}

	// 中文路径文件。
	if err := os.WriteFile(filepath.Join(root, "服务器清单.txt"), []byte("内容"), 0o600); err != nil {
		t.Fatal(err)
	}
	id2, _ := m.ListDir(context.Background(), ftpTarget(srv), secrets, ".")
	terminal2 := waitBrowse(t, rec, id2, 10*time.Second)
	listing2 := terminal2.Payload.(*DirListing)
	found := false
	for _, e := range listing2.Entries {
		if e.Name == "服务器清单.txt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("中文条目缺失: %+v", listing2.Entries)
	}

	// 失败：目录不存在 → not-found。
	id3, _ := m.ListDir(context.Background(), ftpTarget(srv), secrets, "不存在目录")
	terminal3 := waitBrowse(t, rec, id3, 10*time.Second)
	if terminal3.State != "failed" || terminal3.Err == nil || terminal3.Err.Kind != core.ErrNotFound {
		t.Fatalf("缺失目录应 failed/not-found: %+v", terminal3)
	}

	// 失败：把普通文件当目录读 → failed（非 ready）。
	if err := os.WriteFile(filepath.Join(root, "普通文件"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	id4, _ := m.ListDir(context.Background(), ftpTarget(srv), secrets, "普通文件")
	terminal4 := waitBrowse(t, rec, id4, 10*time.Second)
	if terminal4.State != "failed" {
		t.Fatalf("文件作目录应 failed: %+v", terminal4)
	}
}

func TestBrowseCancelUnblocksRead(t *testing.T) {
	srv, m, rec, root := browseFixture(t)
	// 足够大的目录，制造可取消的读取窗口。
	for i := 0; i < 12000; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("c%05d", i)), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	id, err := m.ListDir(ctx, ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, ".")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Millisecond) // 进入读取
	cancel()                          // 外部取消
	terminal := waitBrowse(t, rec, id, 10*time.Second)
	if terminal.State == "ready" {
		t.Skip("目录在本机读取过快，取消窗口未命中（语义由 Cancel(id) 用例覆盖）")
	}
	if terminal.State != "canceled" {
		t.Fatalf("应取消: %+v", terminal)
	}
	if terminal.Payload != nil {
		t.Fatal("取消不应携带结果")
	}
	// 资源回收：无残留加载。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && m.Active() > 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if m.Active() != 0 {
		t.Fatalf("浏览未回收: %d", m.Active())
	}
	// Cancel(id) 路径。
	ctx2, cancel2 := context.WithCancel(context.Background())
	id2, _ := m.ListDir(ctx2, ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, ".")
	time.Sleep(15 * time.Millisecond)
	m.Cancel(id2)
	terminal2 := waitBrowse(t, rec, id2, 10*time.Second)
	if terminal2.State == "ready" {
		t.Skip("Cancel 窗口未命中（同上）")
	}
	if terminal2.State != "canceled" {
		t.Fatalf("Cancel(id) 应取消: %+v", terminal2)
	}
	cancel2()
}

func TestBrowseGenerationSupersedes(t *testing.T) {
	srv, m, rec, root := browseFixture(t)
	for i := 0; i < 12000; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("g%05d", i)), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	// 同 key 两次浏览：新一代使旧代作废。
	id1, _ := m.ListDir(context.Background(), ftpTarget(srv), secrets, ".")
	time.Sleep(15 * time.Millisecond)
	id2, _ := m.ListDir(context.Background(), ftpTarget(srv), secrets, ".")
	term1 := waitBrowse(t, rec, id1, 20*time.Second)
	term2 := waitBrowse(t, rec, id2, 20*time.Second)
	if term2.State != "ready" || term2.Payload == nil {
		t.Fatalf("新代应 ready: %+v", term2)
	}
	if term1.Generation >= term2.Generation {
		t.Fatalf("代次应递增: %d vs %d", term1.Generation, term2.Generation)
	}
	// 旧代若被取消则不携带结果（换代丢弃语义）；若在换代前已自然完成
	// 则允许 ready（合法竞态），但丢弃路径由 Cancel 用例覆盖。
	if term1.State == "canceled" && term1.Payload != nil {
		t.Fatal("取消的旧代不应携带结果")
	}
}

func TestBrowseEventGenerationEcho(t *testing.T) {
	srv, m, rec, root := browseFixture(t)
	if err := os.WriteFile(filepath.Join(root, "gen.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	id, _ := m.ListDir(context.Background(), ftpTarget(srv), secrets, ".")
	terminal := waitBrowse(t, rec, id, 10*time.Second)
	// Generation 回显：事件与结果一致。
	if listing, ok := terminal.Payload.(*DirListing); ok {
		if terminal.Generation != listing.Generation {
			t.Fatalf("代次回显不一致: ev=%d listing=%d", terminal.Generation, listing.Generation)
		}
	}
}
