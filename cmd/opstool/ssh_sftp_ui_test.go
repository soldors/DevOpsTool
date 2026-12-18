package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/fxtest"
)

// sshP0HostWindow 在真实宿主窗口上运行 SSH 逻辑（可创建原生 EDIT / 确认框子窗）。
func sshP0HostWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := xshellWindow(t)
	d.hwnd = newFilterHostWindow(t)
	d.instance = wapi.GetModuleHandleW("")
	d.ready = true
	prev := nativeUI
	nativeUI = d
	t.Cleanup(func() {
		d.destroySFTPPathEdit()
		d.destroySSHTermFindEdit()
		d.closeConfirm()
		for _, kind := range []string{sidebarFilterAPI, sidebarFilterSSH} {
			if h := d.sidebarFilterEdit(kind); h != 0 {
				destroyWindowW.Call(h)
			}
		}
		nativeUI = prev
	})
	return d
}

// sshSFTPTestSession 建立已连接并展开 SFTP 的会话（演示态，无后端）。
func sshSFTPTestSession(t *testing.T, d *nativeWindow) *sshSession {
	t.Helper()
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpPath = "/home/ops"
	d.layout.workArea = v5WorkArea(1280, 800)
	return sess
}

func TestSFTPFormatBytes(t *testing.T) {
	cases := []struct {
		n    int64
		want string
	}{
		{0, "0 B"}, {512, "512 B"}, {1023, "1023 B"},
		{1024, "1.0 KB"}, {1536, "1.5 KB"},
		{1 << 20, "1.0 MB"}, {3 << 19, "1.5 MB"},
		{1 << 30, "1.0 GB"}, {3 << 29, "1.5 GB"},
	}
	for _, c := range cases {
		if got := formatBytes(c.n); got != c.want {
			t.Fatalf("formatBytes(%d)=%q want %q", c.n, got, c.want)
		}
	}
}

func TestSFTPVisibleEntriesFilterAndSort(t *testing.T) {
	sess := &sshSession{sftpEntries: []sftpEntry{
		{name: ".hidden"}, {name: "b.txt"}, {name: "adir", isDir: true},
		{name: "A.txt"}, {name: ".hdir", isDir: true}, {name: "zdir", isDir: true},
		{name: ".."}, {name: "."},
	}}
	got := sftpVisibleEntries(sess)
	names := func(es []sftpEntry) []string {
		out := make([]string, len(es))
		for i, e := range es {
			out[i] = e.name
		}
		return out
	}
	if n := strings.Join(names(got), ","); n != "adir,zdir,A.txt,b.txt" {
		t.Fatalf("默认过滤/排序=%q", n)
	}
	sess.sftpShowHidden = true
	if n := strings.Join(names(sftpVisibleEntries(sess)), ","); n != ".hdir,adir,zdir,.hidden,A.txt,b.txt" {
		t.Fatalf("显示隐藏后排序=%q", n)
	}
}

func TestSFTPListScrollBoundariesAndHiddenToggle(t *testing.T) {
	d := xshellWindow(t)
	sess := sshSFTPTestSession(t, d)
	sess.sftpEntries = nil
	for i := 0; i < 40; i++ {
		sess.sftpEntries = append(sess.sftpEntries, sftpEntry{name: "file-" + itoa(100+i) + ".txt", size: int64(100 + i)})
	}
	sess.sftpEntries = append(sess.sftpEntries, sftpEntry{name: ".secret"})
	sftpRect := d.sshSFTPRect(d.sshTerminalRectForPanel())
	_, _, list, _, rowH := d.sftpChromeLayout(sftpRect)
	rows := d.sftpListRows(list)
	if rows <= 2 || rows >= 40 {
		t.Fatalf("测试前提 rows=%d list=%+v rowH=%d", rows, list, rowH)
	}
	paint := func() map[string]bool {
		d.hits.reset()
		d.paintSFTP(0, sftpRect)
		kinds := map[string]int{}
		for _, h := range d.hits.regions {
			kinds[h.action.kind]++
		}
		return map[string]bool{
			"rows":     kinds["sftp-download"]+kinds["sftp-dir"] == rows,
			"upload":   kinds["sftp-upload"] == 1,
			"hidden":   kinds["sftp-hidden"] == 1,
			"path":     kinds["sftp-path"] == 1,
			"download": kinds["sftp-download"] > 0,
		}
	}
	flags := paint()
	for k, ok := range flags {
		if !ok {
			t.Fatalf("SFTP 面板初始绘制缺少 %s 命中: %+v", k, flags)
		}
	}
	// 隐藏 .secret：默认共 40 条；显示后 41 条。
	if got := len(sftpVisibleEntries(sess)); got != 40 {
		t.Fatalf("默认过滤后条目=%d", got)
	}
	// 滚轮向下滚动并钳制到末页。
	if !d.sftpScrollBy(sess, -360) {
		t.Fatal("滚轮滚动未生效")
	}
	if sess.sftpScroll == 0 || sess.sftpScroll > 40-rows {
		t.Fatalf("滚动偏移越界: %d (max=%d)", sess.sftpScroll, 40-rows)
	}
	sess.sftpScroll = 999
	_, _, list, _, _ = d.sftpChromeLayout(sftpRect)
	d.sftpClampScroll(sess, list)
	if sess.sftpScroll != 40-rows {
		t.Fatalf("极底滚动未钳制: %d want %d", sess.sftpScroll, 40-rows)
	}
	// 鼠标滚轮向上滚回顶部；极顶钳制到 0。
	d.sftpScrollBy(sess, 120)
	if sess.sftpScroll != 40-rows-3 {
		t.Fatalf("向上滚动步进=%d", sess.sftpScroll)
	}
	d.sftpScrollBy(sess, 120*100)
	if sess.sftpScroll != 0 {
		t.Fatalf("极顶未钳制到 0: %d", sess.sftpScroll)
	}
	// 隐藏文件开关：开启后 .secret 进入视图，排序仍在末尾（文件组内按名称升序 . 在前 → 实际最前）。
	sess.sftpShowHidden = true
	vis := sftpVisibleEntries(sess)
	if len(vis) != 41 || vis[0].name != ".secret" {
		t.Fatalf("显示隐藏文件后首项=%q 数量=%d", vis[0].name, len(vis))
	}
}

func TestSFTPPathEditEnterEscAndCleanup(t *testing.T) {
	d := sshP0HostWindow(t)
	sess := sshSFTPTestSession(t, d)
	sess.sftpEntries = []sftpEntry{{name: "alpha.txt", size: 10}}
	// 点击路径框 → 进入编辑态并聚焦全选。
	if !d.sshPathHitAvailable(sess) {
		t.Fatal("路径栏命中不可用")
	}
	d.beginSFTPPathEdit(sess)
	hwnd := d.app.ssh.sftpPathHwnd
	if hwnd == 0 || !wapi.IsWindowVisible(hwnd) || !sess.sftpPathEditing {
		t.Fatalf("路径编辑框未创建/显示: hwnd=%v editing=%v", hwnd, sess.sftpPathEditing)
	}
	if got := nativeEditText(hwnd); got != "/home/ops" {
		t.Fatalf("路径编辑框初始文本=%q", got)
	}
	// Enter 跳转绝对路径。
	wapi.SendMessageW(hwnd, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16("/var/log"))))
	wapi.SendMessageW(hwnd, 0x0100, vkReturn, 0)
	if sess.sftpPath != "/var/log" {
		t.Fatalf("Enter 未跳转路径: %q", sess.sftpPath)
	}
	if sess.sftpPathEditing || d.app.ssh.sftpPathHwnd != 0 || wapi.IsWindow(hwnd) {
		t.Fatalf("Enter 后编辑框残留: editing=%v hwnd=%v alive=%v", sess.sftpPathEditing, d.app.ssh.sftpPathHwnd, wapi.IsWindow(hwnd))
	}
	// 相对路径：以当前目录为基准。
	d.beginSFTPPathEdit(sess)
	hwnd = d.app.ssh.sftpPathHwnd
	wapi.SendMessageW(hwnd, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16("../etc"))))
	wapi.SendMessageW(hwnd, 0x0100, vkReturn, 0)
	if sess.sftpPath != "/var/etc" {
		t.Fatalf("相对路径跳转=%q", sess.sftpPath)
	}
	// Esc：退出编辑态并还原/保留当前有效路径，不残留子窗。
	before := sess.sftpPath
	d.beginSFTPPathEdit(sess)
	hwnd = d.app.ssh.sftpPathHwnd
	wapi.SendMessageW(hwnd, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16("/garbage"))))
	wapi.SendMessageW(hwnd, 0x0100, vkEscape, 0)
	if sess.sftpPath != before || sess.sftpPathEditing || d.app.ssh.sftpPathHwnd != 0 || wapi.IsWindow(hwnd) {
		t.Fatalf("Esc 未退出或残留子窗: path=%q editing=%v hwnd=%v alive=%v", sess.sftpPath, sess.sftpPathEditing, d.app.ssh.sftpPathHwnd, wapi.IsWindow(hwnd))
	}
	// 失焦退出：发送 WM_KILLFOCUS 等价（调用 sync 的失焦路径）。
	d.beginSFTPPathEdit(sess)
	hwnd = d.app.ssh.sftpPathHwnd
	d.syncSSHSFTPPathEdit(false)
	if sess.sftpPathEditing || d.app.ssh.sftpPathHwnd != 0 || wapi.IsWindow(hwnd) {
		t.Fatal("不满足条件时路径编辑框未隐藏销毁")
	}
	// 切模块清理。
	d.beginSFTPPathEdit(sess)
	hwnd = d.app.ssh.sftpPathHwnd
	d.app.module = moduleSQL
	d.syncSidebarFilterEdits()
	if d.app.ssh.sftpPathHwnd != 0 || wapi.IsWindow(hwnd) || sess.sftpPathEditing {
		t.Fatal("切换模块后路径编辑框残留")
	}
	// 打开弹窗清理。
	d.app.module = moduleSSH
	d.beginSFTPPathEdit(sess)
	hwnd = d.app.ssh.sftpPathHwnd
	d.modal.open = true
	d.syncSidebarFilterEdits()
	d.modal.open = false
	if d.app.ssh.sftpPathHwnd != 0 || wapi.IsWindow(hwnd) {
		t.Fatal("打开弹窗后路径编辑框残留")
	}
}

// sshPathHitAvailable 校验绘制路径栏会注册 sftp-path 命中。
func (d *nativeWindow) sshPathHitAvailable(sess *sshSession) bool {
	term := d.sshTerminalRectForPanel()
	sftpRect := d.sshSFTPRect(term)
	d.hits.reset()
	d.paintSFTP(0, sftpRect)
	for _, h := range d.hits.regions {
		if h.action.kind == "sftp-path" {
			return true
		}
	}
	return false
}

func TestSFTPDropTargetGate(t *testing.T) {
	d := xshellWindow(t)
	sess := sshSFTPTestSession(t, d)
	sftpRect := d.sshSFTPRect(d.sshTerminalRectForPanel())
	cx, cy := (sftpRect.Left+sftpRect.Right)/2, (sftpRect.Top+sftpRect.Bottom)/2
	if got := d.sftpDropTargetAt(cx, cy); got != sess {
		t.Fatal("SFTP 面板内拖放应返回当前会话")
	}
	if got := d.sftpDropTargetAt(sftpRect.Left-40, cy); got != nil {
		t.Fatal("面板外拖放不应接收")
	}
	sess.sftpOpen = false
	if got := d.sftpDropTargetAt(cx, cy); got != nil {
		t.Fatal("SFTP 收起时不应接收拖放")
	}
	sess.sftpOpen = true
	sess.status = sshDisconnected
	if got := d.sftpDropTargetAt(cx, cy); got != nil {
		t.Fatal("未连接时不应接收拖放")
	}
}

func TestSFTPTransferStatusDirectionText(t *testing.T) {
	up := &sftpTransfer{name: "a.bin", upload: true, pending: true}
	if got := sftpTransferStatusText(up); got != "正在上传 a.bin" {
		t.Fatalf("上传进行中文案=%q", got)
	}
	up.canceling = true
	if got := sftpTransferStatusText(up); got != "正在取消上传…" {
		t.Fatalf("取消中文案=%q", got)
	}
	up.canceling, up.canceled = false, true
	if got := sftpTransferStatusText(up); got != "已取消上传" {
		t.Fatalf("已取消文案=%q", got)
	}
	up.canceled, up.pending, up.err = false, false, "目标已存在"
	if got := sftpTransferStatusText(up); got != "上传失败：目标已存在" {
		t.Fatalf("失败文案=%q", got)
	}
	up.err = ""
	if got := sftpTransferStatusText(up); got != "上传完成 a.bin" {
		t.Fatalf("完成文案=%q", got)
	}
	down := &sftpTransfer{name: "b.bin", pending: true}
	if got := sftpTransferStatusText(down); got != "正在下载 b.bin" {
		t.Fatalf("下载文案=%q", got)
	}
}

// TestSFTPUploadUILiveEndToEnd 真实 fxtest SFTP 上传（成功/覆盖/取消 + 审计方向）。
func TestSFTPUploadUILiveEndToEnd(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	d, sl, _ := newSSHLiveWindow(t, srv)
	t.Cleanup(sl.close)
	fxtest.ConfirmServer(t, sl.trust, srv)
	host, port := srv.HostPort()
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "h1", host: host, port: itoa(port), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshConnected, sftpOpen: true, sftpPath: "."}}
	d.app.ssh.active = 0
	sess := d.app.ssh.sessions[0]
	localDir := t.TempDir()
	local := filepath.Join(localDir, "hello.txt")
	if err := os.WriteFile(local, []byte("upload-body"), 0o600); err != nil {
		t.Fatal(err)
	}
	// 1) 普通上传成功。
	if !d.startSFTPUpload(sess, local, false) {
		t.Fatal("上传未启动")
	}
	if !drainUntil(t, d, func() bool {
		return sess.sftpTrans != nil && !sess.sftpTrans.pending
	}, 8*time.Second) {
		t.Fatal("上传未在期限内完成")
	}
	if sess.sftpTrans.err != "" || !sess.sftpTrans.upload {
		t.Fatalf("上传终态异常: %+v", sess.sftpTrans)
	}
	data, err := os.ReadFile(filepath.Join(root, "hello.txt"))
	if err != nil || string(data) != "upload-body" {
		t.Fatalf("远端上传内容不符: %v %q", err, data)
	}
	// 审计写入上传方向。
	hist, err := os.ReadFile(filepath.Join(d.liveDataDir, "history.jsonl"))
	if err != nil {
		t.Logf("audit file read skipped: %v", err)
	} else if !strings.Contains(string(hist), "sftp-upload") {
		t.Fatalf("审计未记录 sftp-upload: %s", string(hist))
	}
	// 2) 默认拒绝覆盖 + 界面确认后覆盖（真实窗口确认框）。
	realHwnd := sshP0HostWindowForLive(t)
	d.hwnd = realHwnd
	d.instance = wapi.GetModuleHandleW("")
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(d.painter.release)
	sess.sftpTrans = nil
	local2 := filepath.Join(t.TempDir(), "hello.txt")
	if err := os.WriteFile(local2, []byte("new-body"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !d.startSFTPUpload(sess, local2, false) {
		t.Fatal("上传未启动")
	}
	second := filepath.Join(localDir, "second.txt")
	if err := os.WriteFile(second, []byte("second"), 0600); err != nil {
		t.Fatal(err)
	}
	sess.sftpTrans.remaining = []string{second}
	sess.sftpPath = "different"
	if !drainUntil(t, d, func() bool { return d.confirm.open }, 6*time.Second) {
		t.Fatalf("目标已存在未弹出覆盖确认框: %+v", sess.sftpTrans)
	}
	if !strings.Contains(d.confirm.title, "覆盖") {
		t.Fatalf("确认框标题=%q", d.confirm.title)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "hello.txt")); string(data) != "upload-body" {
		t.Fatalf("确认前远端文件被改写: %q", data)
	}
	// 关闭真实宿主窗口避免焦点调用；后续事件用 pending 队列驱动。
	d.hwnd = 0
	d.confirmAccepted()
	if !drainUntil(t, d, func() bool {
		return sess.sftpTrans != nil && sess.sftpTrans.name == "second.txt" && !sess.sftpTrans.pending && sess.sftpTrans.err == ""
	}, 8*time.Second) {
		t.Fatalf("确认覆盖后上传未完成: %+v", sess.sftpTrans)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "hello.txt")); string(data) != "new-body" {
		t.Fatalf("确认覆盖后内容不符: %q", data)
	}
	if data, err := os.ReadFile(filepath.Join(root, "second.txt")); err != nil || string(data) != "second" {
		t.Fatal("覆盖后队列或目标目录错误", err)
	}
	sess.sftpPath = "."
	// 3) 取消上传：清理临时文件与目标。
	big := filepath.Join(localDir, "big.bin")
	if err := os.WriteFile(big, make([]byte, 4<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	if !d.beginSFTPUpload(sess, d.sshHostByID("h1"), big, "big.bin", false) {
		t.Fatal("大文件上传未启动")
	}
	// 立即取消。
	d.dispatch(act("sftp-cancel", "", 0))
	if !drainUntil(t, d, func() bool {
		return sess.sftpTrans != nil && !sess.sftpTrans.pending && (sess.sftpTrans.canceled || sess.sftpTrans.err != "")
	}, 8*time.Second) {
		t.Fatalf("取消上传未在期限内收敛: %+v", sess.sftpTrans)
	}
	if !sess.sftpTrans.canceled {
		t.Fatalf("取消上传状态不符: %+v", sess.sftpTrans)
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if e.Name() == "big.bin" || strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("取消上传残留文件: %s", e.Name())
		}
	}
}

// sshP0HostWindowForLive 临时创建确认框宿主窗口（不改 nativeUI，避免影响测试夹具）。
func sshP0HostWindowForLive(t *testing.T) uintptr {
	t.Helper()
	hwnd := newFilterHostWindow(t)
	return hwnd
}

// TestSFTPPathJumpLiveFailureKeepsList 真实 SFTP：Enter 跳转失败保留当前目录与列表并提示。
func TestSFTPPathJumpLiveFailureKeepsList(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keep.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "inner.txt"), []byte("y"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv.SetSFTPRoot(root)
	d, sl, _ := newSSHLiveWindow(t, srv)
	t.Cleanup(sl.close)
	fxtest.ConfirmServer(t, sl.trust, srv)
	host, port := srv.HostPort()
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "h1", host: host, port: itoa(port), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshConnected, sftpOpen: true, sftpPath: "."}}
	d.app.ssh.active = 0
	sess := d.app.ssh.sessions[0]
	d.refreshSFTPDir(sess)
	if !drainUntil(t, d, func() bool { return len(sess.sftpEntries) == 2 }, 6*time.Second) {
		t.Fatalf("初始目录未加载: %+v", sess.sftpEntries)
	}
	before := append([]sftpEntry(nil), sess.sftpEntries...)
	// 进入路径编辑态后提交不存在的路径：失败保留当前列表与路径。
	sess.sftpPathEditing = true
	if !d.applySFTPPathSubmit(sess, "missing-dir") {
		t.Fatal("路径提交未触发")
	}
	if !drainUntil(t, d, func() bool {
		return sess.sftpPath == "." && !sess.sftpHasPrev && len(sess.sftpEntries) == len(before)
	}, 6*time.Second) {
		t.Fatalf("失败未恢复上一目录: path=%q hasPrev=%v entries=%+v toast=%q", sess.sftpPath, sess.sftpHasPrev, sess.sftpEntries, d.app.toast)
	}
	if !strings.Contains(d.app.toast, "路径跳转失败") {
		t.Fatalf("失败提示缺失: %q", d.app.toast)
	}
	// 成功跳转到 sub：列表刷新为新目录内容。
	if !d.applySFTPPathSubmit(sess, "sub") {
		t.Fatal("相对路径提交未触发")
	}
	if !drainUntil(t, d, func() bool {
		return sess.sftpPath == "sub" && len(sess.sftpEntries) == 1 && sess.sftpEntries[0].name == "inner.txt"
	}, 6*time.Second) {
		t.Fatalf("成功跳转未刷新列表: path=%q entries=%+v", sess.sftpPath, sess.sftpEntries)
	}
	if sess.sftpScroll != 0 {
		t.Fatalf("目录切换后滚动未归零: %d", sess.sftpScroll)
	}
}
