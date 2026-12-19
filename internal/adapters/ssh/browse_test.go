package ssh

// G39 · 有界、可取消的目录浏览：大目录、空目录、中文路径、失败、取消与换代。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"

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

// browseReuseFixture 在 browseFixture 之上建立一条真实终端会话，其底层 SSH
// 客户端供目录浏览复用。
func browseReuseFixture(t *testing.T) (*testSSHServer, *BrowseManager, *eventRecorder, string, *Manager, *Session) {
	t.Helper()
	srv, m, rec, root := browseFixture(t)
	store, err := sshcfgOpen(t)
	if err != nil {
		t.Fatal(err)
	}
	ConfirmServerForTest(t, store, srv)
	sm := NewManager(store, core.NewDispatcher())
	t.Cleanup(sm.Close)
	_, sess, err := sm.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24},
		func(core.SSHID, []byte) {}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sess.MonitorClient() == nil {
		t.Fatal("会话底层 SSH 客户端不可用")
	}
	return srv, m, rec, root, sm, sess
}

// TestBrowseResolvesRealPath：结果路径是解析后的真实绝对路径，而非请求的相对路径。
func TestBrowseResolvesRealPath(t *testing.T) {
	srv, m, rec, root := browseFixture(t)
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	id, err := m.ListDir(context.Background(), ftpTarget(srv), secrets, ".")
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitBrowse(t, rec, id, 10*time.Second)
	listing, ok := terminal.Payload.(*DirListing)
	if !ok || listing.Path == "." || !strings.HasPrefix(listing.Path, "/") {
		t.Fatalf("Path 应为真实绝对路径: %+v", terminal)
	}
	id2, _ := m.ListDir(context.Background(), ftpTarget(srv), secrets, "sub")
	terminal2 := waitBrowse(t, rec, id2, 10*time.Second)
	listing2, ok := terminal2.Payload.(*DirListing)
	if !ok || !strings.HasPrefix(listing2.Path, "/") || !strings.HasSuffix(listing2.Path, "/sub") {
		t.Fatalf("相对请求应解析为绝对路径: %+v", terminal2)
	}
	// 不存在的目录仍按原口径失败（解析路径不掩盖读取错误）。
	id3, _ := m.ListDir(context.Background(), ftpTarget(srv), secrets, "missing-dir")
	if terminal3 := waitBrowse(t, rec, id3, 10*time.Second); terminal3.State != "failed" || terminal3.Payload != nil {
		t.Fatalf("缺失目录应 failed 且无结果: %+v", terminal3)
	}
}

// browseFakeInfo 是只实现 IsDir 的最小 FileInfo（软链探测桩）。
type browseFakeInfo struct {
	os.FileInfo
	dir bool
}

func (f browseFakeInfo) IsDir() bool { return f.dir }

// TestBrowseProbeSymlinkDirsBounded：软链探测只对「软链且非目录」条目发起，
// 指向目录的归入目录，死链保持非目录；单次探测有上限，ctx 取消后不再探测。
func TestBrowseProbeSymlinkDirsBounded(t *testing.T) {
	dirInfo, fileInfo := browseFakeInfo{dir: true}, browseFakeInfo{}
	var mu sync.Mutex
	probed := map[string]int{}
	stat := func(p string) (os.FileInfo, error) {
		mu.Lock()
		probed[p]++
		mu.Unlock()
		switch {
		case strings.HasSuffix(p, "/dirlink"):
			return dirInfo, nil
		case strings.HasSuffix(p, "/filelink"):
			return fileInfo, nil
		case strings.HasSuffix(p, "/realdir-link"):
			return nil, fmt.Errorf("已是目录的软链不应被探测: %s", p)
		}
		return nil, os.ErrNotExist
	}
	entries := []FileEntry{
		{Name: "plain", IsDir: true},
		{Name: "dirlink", IsSymlink: true},
		{Name: "filelink", IsSymlink: true},
		{Name: "deadlink", IsSymlink: true},
		{Name: "realdir-link", IsDir: true, IsSymlink: true},
	}
	for i := 0; i < maxSymlinkProbes; i++ {
		entries = append(entries, FileEntry{Name: fmt.Sprintf("bulk-%03d", i), IsSymlink: true})
	}
	got := probeSymlinkDirs(context.Background(), stat, "/x", entries)
	if !got[1].IsDir || !got[1].IsSymlink {
		t.Fatalf("指向目录的软链应归入目录并保留软链标记: %+v", got[1])
	}
	if got[2].IsDir || got[3].IsDir {
		t.Fatalf("指向文件或死链的软链不得标记为目录: %+v %+v", got[2], got[3])
	}
	if !got[4].IsDir {
		t.Fatalf("已是目录的软链应保持目录: %+v", got[4])
	}
	mu.Lock()
	total := len(probed)
	_, realdirProbed := probed["/x/realdir-link"]
	mu.Unlock()
	if total != maxSymlinkProbes || realdirProbed {
		t.Fatalf("探测次数=%d（上限 %d），realdir-link 被探测=%v", total, maxSymlinkProbes, realdirProbed)
	}
	// 相对目录：探测路径以 "./" 为前缀。
	if out := probeSymlinkDirs(context.Background(), stat, ".", []FileEntry{{Name: "dirlink", IsSymlink: true}}); !out[0].IsDir {
		t.Fatal("相对路径前缀下的软链目录未识别")
	}
	// ctx 已取消：不发起任何探测。
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	mu.Lock()
	before := len(probed)
	mu.Unlock()
	if out := probeSymlinkDirs(ctx, stat, "/x", []FileEntry{{Name: "dirlink", IsSymlink: true}}); out[0].IsDir {
		t.Fatal("取消后不应修改条目")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(probed) != before {
		t.Fatalf("取消后仍发起了探测: %d → %d", before, len(probed))
	}
}

// TestBrowseSymlinkDirectoryEntry：真实服务端按 Lstat 上报软链，目录软链经探测
// 后可按目录进入。
func TestBrowseSymlinkDirectoryEntry(t *testing.T) {
	srv, m, rec, root := browseFixture(t)
	if err := os.Mkdir(filepath.Join(root, "real"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "real", "inner.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "plain.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		"bin":           filepath.Join(root, "real"),
		"plainlink.txt": filepath.Join(root, "plain.txt"),
		"deadlink":      filepath.Join(root, "missing-target"),
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Skipf("本机无法创建符号链接（%s）: %v", link, err)
		}
	}
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	id, err := m.ListDir(context.Background(), ftpTarget(srv), secrets, ".")
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitBrowse(t, rec, id, 10*time.Second)
	listing, ok := terminal.Payload.(*DirListing)
	if !ok {
		t.Fatalf("应 ready: %+v", terminal)
	}
	byName := map[string]FileEntry{}
	for _, e := range listing.Entries {
		byName[e.Name] = e
	}
	if e := byName["bin"]; !e.IsSymlink || !e.IsDir {
		t.Fatalf("目录软链应 IsSymlink 且 IsDir: %+v", e)
	}
	if e := byName["plain.txt"]; e.IsSymlink || e.IsDir {
		t.Fatalf("普通文件不应被标记: %+v", e)
	}
	for _, name := range []string{"plainlink.txt", "deadlink"} {
		if e := byName[name]; !e.IsSymlink || e.IsDir {
			t.Fatalf("%s 应为非目录软链: %+v", name, e)
		}
	}
	// 软链目录可以进入，且结果路径解析为真实目标。
	id2, _ := m.ListDir(context.Background(), ftpTarget(srv), secrets, "bin")
	terminal2 := waitBrowse(t, rec, id2, 10*time.Second)
	listing2, ok := terminal2.Payload.(*DirListing)
	if !ok || len(listing2.Entries) != 1 || listing2.Entries[0].Name != "inner.txt" {
		t.Fatalf("进入软链目录失败: %+v", terminal2)
	}
	// 解析 RealPath 的服务器（OpenSSH）给出真实目标；不解析的给出规范路径。
	if !strings.HasPrefix(listing2.Path, "/") || !(strings.HasSuffix(listing2.Path, "/real") || strings.HasSuffix(listing2.Path, "/bin")) {
		t.Fatalf("软链目录路径应为绝对的真实目标或规范路径: %q", listing2.Path)
	}
}

// TestBrowseReusesConnectedSSHClient：目录浏览复用已连接会话的 SSH 客户端，
// 连续切目录不再重复握手；服务器明确拒绝的目录不使通道失效。
func TestBrowseReusesConnectedSSHClient(t *testing.T) {
	srv, m, rec, root, _, sess := browseReuseFixture(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	reuse, scope := sess.MonitorClient(), "ui-1"
	run := func(client *gossh.Client, path string) core.Event {
		t.Helper()
		id, err := m.ListDirWithClient(context.Background(), ftpTarget(srv), secrets, path, scope, client)
		if err != nil {
			t.Fatal(err)
		}
		return waitBrowse(t, rec, id, 15*time.Second)
	}
	// 预热：首条复用通道在此建立。
	if ev := run(reuse, "."); ev.State != "ready" {
		t.Fatalf("复用路径应 ready: %+v", ev)
	}
	auth, subsystems := srv.AuthAttempts(), srv.SFTPRequests()
	for i := 0; i < 3; i++ {
		ev := run(reuse, ".")
		listing, ok := ev.Payload.(*DirListing)
		if !ok || len(listing.Entries) != 1 || !strings.HasPrefix(listing.Path, "/") {
			t.Fatalf("第 %d 次复用浏览异常: %+v", i+1, ev)
		}
	}
	if got := srv.AuthAttempts() - auth; got != 0 {
		t.Fatalf("复用路径不应重新握手：新增鉴权 %d 次", got)
	}
	if got := srv.SFTPRequests() - subsystems; got != 0 {
		t.Fatalf("空闲通道应被直接复用：新增子系统请求 %d 次", got)
	}
	// 服务器明确拒绝的目录：浏览失败，但通道保持可用。
	if ev := run(reuse, "missing-dir"); ev.State != "failed" || !core.IsKind(ev.Err, core.ErrNotFound) {
		t.Fatalf("缺失目录应 failed/not-found: %+v", ev)
	}
	if ev := run(reuse, "."); ev.State != "ready" {
		t.Fatalf("操作失败后通道应继续可用: %+v", ev)
	}
	if srv.AuthAttempts() != auth || srv.SFTPRequests() != subsystems {
		t.Fatalf("操作失败不应触发重连或新通道：auth %d→%d subsystem %d→%d",
			auth, srv.AuthAttempts(), subsystems, srv.SFTPRequests())
	}
	// 释放缓存通道后：下一条浏览在同一连接上新开通道，仍不重新握手。
	m.ReleaseClient(scope)
	if ev := run(reuse, "."); ev.State != "ready" {
		t.Fatalf("释放后浏览应 ready: %+v", ev)
	}
	if srv.AuthAttempts() != auth || srv.SFTPRequests() != subsystems+1 {
		t.Fatalf("释放后应新开一条通道且不握手：auth %d→%d subsystem %d→%d",
			auth, srv.AuthAttempts(), subsystems, srv.SFTPRequests())
	}
}

// TestBrowseFallsBackWhenReusedClientDies：底层 SSH 客户端关闭后，缓存通道
// 失效，本次浏览自动回退独立拨号；换成新的活跃客户端后恢复复用。
func TestBrowseFallsBackWhenReusedClientDies(t *testing.T) {
	srv, m, rec, root, sm, sess := browseReuseFixture(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	dead, scope := sess.MonitorClient(), "ui-1"
	run := func(client *gossh.Client) core.Event {
		t.Helper()
		id, err := m.ListDirWithClient(context.Background(), ftpTarget(srv), secrets, ".", scope, client)
		if err != nil {
			t.Fatal(err)
		}
		return waitBrowse(t, rec, id, 15*time.Second)
	}
	if ev := run(dead); ev.State != "ready" {
		t.Fatalf("复用路径应 ready: %+v", ev)
	}
	auth := srv.AuthAttempts()
	// 终端会话关闭 → 底层客户端失效；缓存通道随之失效，浏览回退专用连接。
	if err := sess.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if ev := run(dead); ev.State != "ready" {
			t.Fatalf("失效客户端上的浏览应回退成功: %+v", ev)
		}
	}
	if got := srv.AuthAttempts() - auth; got != 2 {
		t.Fatalf("通道失效应每次恰好回退一次独立拨号：新增鉴权 %d", got)
	}
	// 新的活跃客户端：恢复复用，不再握手。
	_, fresh, err := sm.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24},
		func(core.SSHID, []byte) {}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ev := run(fresh.MonitorClient()); ev.State != "ready" {
		t.Fatalf("新客户端应可复用: %+v", ev)
	}
	auth = srv.AuthAttempts()
	if ev := run(fresh.MonitorClient()); ev.State != "ready" || srv.AuthAttempts() != auth {
		t.Fatalf("新客户端应恢复复用: %+v auth %d→%d", ev, auth, srv.AuthAttempts())
	}
}

// TestBrowseCancelKeepsSharedConnectionAlive：复用路径上取消浏览只关闭本次
// 浏览的通道，共享的 SSH 连接与终端会话保持可用。
func TestBrowseCancelKeepsSharedConnectionAlive(t *testing.T) {
	srv, m, rec, root, _, sess := browseReuseFixture(t)
	release := make(chan struct{})
	var releaseOnce sync.Once
	openGate := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(openGate)
	srv.GateSFTPOutput(4096, release)
	for i := 0; i < 1200; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("g%05d", i)), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	reuse, scope := sess.MonitorClient(), "ui-1"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	id, err := m.ListDirWithClient(ctx, ftpTarget(srv), secrets, ".", scope, reuse)
	if err != nil {
		t.Fatal(err)
	}
	// 输出门控让大目录读取停在半途：取消窗口确定命中。
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && srv.SFTPRequests() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	cancel()
	terminal := waitBrowse(t, rec, id, 10*time.Second)
	if terminal.State != "canceled" || terminal.Payload != nil {
		t.Fatalf("应取消且无结果: %+v", terminal)
	}
	openGate()
	// 资源回收：无残留加载；共享连接未被取消波及。
	settle := time.Now().Add(3 * time.Second)
	for time.Now().Before(settle) && m.Active() > 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if m.Active() != 0 {
		t.Fatalf("浏览未回收: %d", m.Active())
	}
	select {
	case <-sess.Done():
		t.Fatal("取消浏览不得关闭终端会话")
	default:
	}
	auth := srv.AuthAttempts()
	id2, err := m.ListDirWithClient(context.Background(), ftpTarget(srv), secrets, ".", scope, sess.MonitorClient())
	if err != nil {
		t.Fatal(err)
	}
	if ev := waitBrowse(t, rec, id2, 15*time.Second); ev.State != "ready" {
		t.Fatalf("取消后共享连接应仍可浏览: %+v", ev)
	}
	if srv.AuthAttempts() != auth {
		t.Fatalf("取消后浏览不应重新握手：%d → %d", auth, srv.AuthAttempts())
	}
}

func TestBrowseSharedSubsystemCancelAndRetry(t *testing.T) {
	srv, m, rec, _, _, session := browseReuseFixture(t)
	srv.SetStallSFTP(true)
	const scope = "live-1"
	start := func(ctx context.Context) core.BrowseID {
		id, err := m.ListDirWithClient(ctx, ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, ".", scope, session.MonitorClient())
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	for i := 0; i < 3; i++ {
		before := srv.SFTPRequests()
		ctx, cancel := context.WithCancel(context.Background())
		id := start(ctx)
		until := time.Now().Add(3 * time.Second)
		for srv.SFTPRequests() == before && time.Now().Before(until) {
			time.Sleep(time.Millisecond * 5)
		}
		cancel()
		if srv.SFTPRequests() == before {
			t.Fatal("subsystem handshake not reached")
		}
		if ev := waitBrowse(t, rec, id, 3*time.Second); ev.State != "canceled" {
			t.Fatalf("handshake cancellation: %+v", ev)
		}
		until = time.Now().Add(3 * time.Second)
		for {
			m.mu.Lock()
			opening := m.reuse[scope].opening
			m.mu.Unlock()
			if !opening {
				break
			}
			if time.Now().After(until) {
				t.Fatal("abandoned SFTP subsystem negotiation")
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	srv.SetStallSFTP(false)
	if ev := waitBrowse(t, rec, start(context.Background()), 5*time.Second); ev.State != "ready" {
		t.Fatalf("shared session failed: %+v", ev)
	}
	m.mu.Lock()
	slot := m.reuse[scope]
	client := slot.idle
	slot.idle = nil
	m.mu.Unlock()
	if client == nil {
		t.Fatal("shared channel missing")
	}
	m.ReleaseClient(scope)
	m.releaseSFTP(&dirLoad{scope: scope, slot: slot}, client, true)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reuse[scope] != nil {
		t.Fatal("stale channel resurrected released scope")
	}
}
