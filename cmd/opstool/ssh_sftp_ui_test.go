package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/fxtest"
	sshadapter "opstool/internal/adapters/ssh"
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
				procDestroyWindow.Call(h)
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
		// 每个可视行恰登记一个行命中（首行「..」为 sftp-parent，其后为目录或文件）。
		return map[string]bool{
			"rows":     kinds["sftp-download"]+kinds["sftp-dir"]+kinds["sftp-parent"] == rows,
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
	// 隐藏 .secret：默认共 40 个文件；非根目录首行固定为「..」→ 共 41 条。
	const total = 41
	if got := sftpVisibleEntries(sess); got[0].name != ".." || len(got) != total {
		t.Fatalf("默认过滤后条目=%d 首行=%q", len(got), got[0].name)
	}
	// 滚轮向下滚动并钳制到末页。
	if !d.sftpScrollBy(sess, -360) {
		t.Fatal("滚轮滚动未生效")
	}
	if sess.sftpScroll == 0 || sess.sftpScroll > total-rows {
		t.Fatalf("滚动偏移越界: %d (max=%d)", sess.sftpScroll, total-rows)
	}
	sess.sftpScroll = 999
	_, _, list, _, _ = d.sftpChromeLayout(sftpRect)
	d.sftpClampScroll(sess, list)
	if sess.sftpScroll != total-rows {
		t.Fatalf("极底滚动未钳制: %d want %d", sess.sftpScroll, total-rows)
	}
	// 鼠标滚轮向上滚回顶部；极顶钳制到 0。
	d.sftpScrollBy(sess, 120)
	if sess.sftpScroll != total-rows-3 {
		t.Fatalf("向上滚动步进=%d", sess.sftpScroll)
	}
	d.sftpScrollBy(sess, 120*100)
	if sess.sftpScroll != 0 {
		t.Fatalf("极顶未钳制到 0: %d", sess.sftpScroll)
	}
	// 隐藏文件开关：开启后 .secret 进入视图；「..」不受开关影响仍居首。
	sess.sftpShowHidden = true
	vis := sftpVisibleEntries(sess)
	if len(vis) != total+1 || vis[0].name != ".." || vis[1].name != ".secret" {
		t.Fatalf("显示隐藏文件后首项=%q 次项=%q 数量=%d", vis[0].name, vis[1].name, len(vis))
	}
}

// sftpHitCenter 返回最近一次绘制中指定动作命中矩形的中心点。
func sftpHitCenter(t *testing.T, d *nativeWindow, kind, name string) (int32, int32) {
	t.Helper()
	for _, h := range d.hits.regions {
		if h.action.kind == kind && h.action.a == name {
			return (h.rect.Left + h.rect.Right) / 2, (h.rect.Top + h.rect.Bottom) / 2
		}
	}
	t.Fatalf("未找到命中 %s/%q", kind, name)
	return 0, 0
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
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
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
	if !sess.sftpLoading {
		t.Fatal("列目录在途期间应处于加载态")
	}
	if !drainUntil(t, d, func() bool { return len(sess.sftpEntries) == 2 && !sess.sftpLoading }, 6*time.Second) {
		t.Fatalf("初始目录未加载: %+v", sess.sftpEntries)
	}
	// 首次以 "." 打开：路径回填为服务器解析的真实绝对路径。
	resolved := sess.sftpPath
	if resolved == "." || !strings.HasPrefix(resolved, "/") {
		t.Fatalf("初始路径未解析为真实绝对路径: %q", resolved)
	}
	before := append([]sftpEntry(nil), sess.sftpEntries...)
	// 进入路径编辑态后提交不存在的路径：失败保留当前列表与路径。
	sess.sftpPathEditing = true
	if !d.applySFTPPathSubmit(sess, "missing-dir") {
		t.Fatal("路径提交未触发")
	}
	if !drainUntil(t, d, func() bool {
		return sess.sftpPath == resolved && !sess.sftpHasPrev && len(sess.sftpEntries) == len(before)
	}, 6*time.Second) {
		t.Fatalf("失败未恢复上一目录: path=%q hasPrev=%v entries=%+v toast=%q", sess.sftpPath, sess.sftpHasPrev, sess.sftpEntries, d.app.toast)
	}
	if !strings.Contains(d.app.toast, "路径跳转失败") {
		t.Fatalf("失败提示缺失: %q", d.app.toast)
	}
	// 成功跳转到 sub：列表刷新为新目录内容，路径为解析后的绝对路径。
	if !d.applySFTPPathSubmit(sess, "sub") {
		t.Fatal("相对路径提交未触发")
	}
	if !drainUntil(t, d, func() bool {
		return sess.sftpPath == resolved+"/sub" && !sess.sftpLoading &&
			len(sess.sftpEntries) == 1 && sess.sftpEntries[0].name == "inner.txt"
	}, 6*time.Second) {
		t.Fatalf("成功跳转未刷新列表: path=%q entries=%+v", sess.sftpPath, sess.sftpEntries)
	}
	if sess.sftpScroll != 0 {
		t.Fatalf("目录切换后滚动未归零: %d", sess.sftpScroll)
	}
}

// ---------- SFTP 抽屉：上级目录行、单击选中/双击进入、图标栏与提示 ----------

// sftpDrawerWindow 构造指定 DPI/主题的无窗口句柄：已连接会话 + 展开的抽屉。
func sftpDrawerWindow(dpi int32, dark bool) *nativeWindow {
	app := newAppState()
	app.theme = newTheme(dark)
	app.sessions = nil
	d := &nativeWindow{app: app, dpi: dpi, painter: newNativePainter(dpi, app.theme)}
	d.paintHover = &hoverState{}
	d.app.module = moduleSSH
	nightResetSSH(d)
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "10.0.0.1", port: "22", user: "root", authKind: sshAuthPassword}}
	d.app.ssh.hostSel = 0
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.sftpOpen = true
	return d
}

// sftpHitsOf 返回最近一次绘制中指定动作的全部命中（按登记顺序）。
func sftpHitsOf(d *nativeWindow, kind string) []hitRegion {
	var out []hitRegion
	for _, h := range d.hits.regions {
		if h.action.kind == kind {
			out = append(out, h)
		}
	}
	return out
}

// sftpHasCJK 报告文案是否含汉字（提示必须是中文名称而非英文内部名）。
func sftpHasCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// sftpPixel 读取离屏帧 (x,y) 的 COLORREF。
func sftpPixel(dc uintptr, x, y int32) uintptr {
	c, _, _ := gdi32.NewProc("GetPixel").Call(dc, uintptr(x), uintptr(y))
	return c
}

// sftpColorDist 返回两个 COLORREF 的欧氏距离平方。
func sftpColorDist(a, b uintptr) int64 {
	dr := int64(a&0xff) - int64(b&0xff)
	dg := int64((a>>8)&0xff) - int64((b>>8)&0xff)
	db := int64((a>>16)&0xff) - int64((b>>16)&0xff)
	return dr*dr + dg*dg + db*db
}

// sftpInkEstimate 估计矩形内叠在底色 bg 上的图形墨色：抗锯齿边缘按覆盖率与
// 底色混合，离底色最远的像素最接近真实墨色（各 DPI 下都有完全覆盖的像素）。
func sftpInkEstimate(dc uintptr, r wapi.RECT, bg uintptr) uintptr {
	var best uintptr
	var bestDist int64 = -1
	for y := r.Top; y < r.Bottom; y++ {
		for x := r.Left; x < r.Right; x++ {
			c := sftpPixel(dc, x, y)
			if dist := sftpColorDist(c, bg); dist > bestDist {
				best, bestDist = c, dist
			}
		}
	}
	return best
}

// TestSFTPParentRowFirstAndRootBoundary：「..」是固定首行（非根目录），不参与
// 排序、不受隐藏开关影响，远端的 "."/".." 条目不重复进入列表；根目录与空
// 路径不出现；sftpParentPath 正确处理末尾斜杠与根边界。
func TestSFTPParentRowFirstAndRootBoundary(t *testing.T) {
	sess := &sshSession{sftpPath: "/home/ops", sftpEntries: []sftpEntry{
		{name: "!sorted-first.txt"}, {name: "0dir", isDir: true}, {name: ".aaa"},
		{name: "..", isDir: true}, {name: "."}, {name: "zdir", isDir: true},
	}}
	for _, showHidden := range []bool{false, true} {
		sess.sftpShowHidden = showHidden
		vis := sftpVisibleEntries(sess)
		if len(vis) < 2 || vis[0].name != sftpParentName || !vis[0].isDir || !vis[0].isParent {
			t.Fatalf("showHidden=%v 首行不是「..」: %+v", showHidden, vis)
		}
		parents, dirs := 0, true
		for _, e := range vis {
			if e.name == sftpParentName {
				parents++
			}
			if e.name == "." {
				t.Fatal("远端 . 条目不应进入列表")
			}
			if !e.isDir {
				dirs = false
			} else if !dirs {
				t.Fatalf("目录未排在文件之前: %+v", vis)
			}
		}
		if parents != 1 {
			t.Fatalf("「..」出现 %d 次", parents)
		}
		want := 4
		if showHidden {
			want = 5
		}
		if len(vis) != want {
			t.Fatalf("showHidden=%v 条目数 %d want %d: %+v", showHidden, len(vis), want, vis)
		}
	}
	for _, root := range []string{"/", "", "///"} {
		sess.sftpPath = root
		if sftpHasParent(root) {
			t.Fatalf("路径 %q 不应有上级", root)
		}
		for _, showHidden := range []bool{false, true} {
			sess.sftpShowHidden = showHidden
			for _, e := range sftpVisibleEntries(sess) {
				if e.isParent {
					t.Fatalf("路径 %q 不应出现「..」行", root)
				}
			}
		}
	}
	for _, tc := range []struct {
		in, want  string
		hasParent bool
	}{
		{"/", "/", false}, {"//", "/", false}, {"///srv///", "/", true},
		{"/home", "/", true}, {"/home/ops", "/home", true}, {"/home/ops/", "/home", true},
		{"/home//ops", "/home", true}, {".", "..", true}, {"..", "../..", true},
		{"a", ".", true}, {"srv/log", "srv", true},
	} {
		if got := sftpParentPath(tc.in); got != tc.want {
			t.Fatalf("sftpParentPath(%q)=%q want %q", tc.in, got, tc.want)
		}
		if sftpHasParent(tc.in) != tc.hasParent {
			t.Fatalf("路径 %q hasParent=%v want %v", tc.in, sftpHasParent(tc.in), tc.hasParent)
		}
	}
}

// TestSFTPParentRowPaintNavigateAndContextMenu：「..」行绘制在列表首行并进入
// 键盘焦点链；双击返回上级并清除选中；右键「..」按空白区处理，没有重命名/
// 权限/删除等针对条目的操作；根目录不再出现「..」行与「上级目录」按钮。
func TestSFTPParentRowPaintNavigateAndContextMenu(t *testing.T) {
	d := xshellWindow(t)
	sess := sshSFTPTestSession(t, d)
	sess.sftpPath = "/home/ops/logs"
	sess.sftpEntries = []sftpEntry{{name: "app.log", size: 204800}}
	area := v5WorkArea(1280, 800)
	paint := func() {
		d.hits.reset()
		d.paintSSH(0, area)
	}
	paint()
	parents, files := sftpHitsOf(d, "sftp-parent"), sftpHitsOf(d, "sftp-file")
	if len(parents) != 1 || len(files) != 1 {
		t.Fatalf("sftp-parent=%d sftp-file=%d", len(parents), len(files))
	}
	parent := parents[0]
	if parent.action.a != sftpParentName || !parent.focus || parent.label == "" {
		t.Fatalf("「..」命中不符: %+v", parent)
	}
	if parent.rect.Top >= files[0].rect.Top || parent.rect.Left != files[0].rect.Left || parent.rect.Right != files[0].rect.Right {
		t.Fatalf("「..」不在列表首行: parent=%+v file=%+v", parent.rect, files[0].rect)
	}
	if n := len(sftpHitsOf(d, "sftp-up")); n != 1 {
		t.Fatalf("「上级目录」按钮命中数 %d", n)
	}
	cx, cy := (parent.rect.Left+parent.rect.Right)/2, (parent.rect.Top+parent.rect.Bottom)/2
	// 右键「..」：菜单标题为当前目录，只有空白区操作。
	d.explorerMenu = explorerMenuState{}
	if !d.openSFTPContextMenu(cx, cy) {
		t.Fatal("右键「..」未打开菜单")
	}
	menu := d.explorerMenu
	if !menu.open || menu.header != "/home/ops/logs" {
		t.Fatalf("右键「..」菜单不符: open=%v header=%q", menu.open, menu.header)
	}
	var kinds []string
	for _, it := range menu.items {
		if !it.sep && !it.section {
			kinds = append(kinds, it.kind)
		}
	}
	has := func(kind string) bool {
		for _, k := range kinds {
			if k == kind {
				return true
			}
		}
		return false
	}
	for _, entryOp := range []string{"delete", "rename", "chmod", "copy-path", "open", "download", "edit"} {
		if has(entryOp) {
			t.Fatalf("右键「..」出现条目级操作 %q: %v", entryOp, kinds)
		}
	}
	if !has("refresh") || !has("toggle-hidden") || !has("mkdir") {
		t.Fatalf("右键「..」应为空白区菜单: %v", kinds)
	}
	d.explorerMenu = explorerMenuState{}
	// 双击「..」返回上级；连续返回到根后不再出现「..」与「上级目录」按钮。
	sess.sftpSelected = "app.log"
	for _, want := range []string{"/home/ops", "/home", "/"} {
		paint()
		if !d.onSFTPDoubleClick(cx, cy) {
			t.Fatalf("双击「..」未消费（目标 %s）", want)
		}
		if sess.sftpPath != want || sess.sftpSelected != "" {
			t.Fatalf("双击「..」后 path=%q selected=%q want %q", sess.sftpPath, sess.sftpSelected, want)
		}
	}
	paint()
	if n := len(sftpHitsOf(d, "sftp-parent")); n != 0 {
		t.Fatalf("根目录出现「..」行 %d 个", n)
	}
	if n := len(sftpHitsOf(d, "sftp-up")); n != 0 {
		t.Fatalf("根目录出现「上级目录」按钮 %d 个", n)
	}
	d.sftpGoParent(sess)
	if sess.sftpPath != "/" {
		t.Fatalf("根目录再返回上级越界: %q", sess.sftpPath)
	}
}

// TestSFTPClickSelectsDoubleClickEnters：单击任何列表行只选中不导航、不下载；
// 双击目录行（含指向目录的软链）进入；双击文件行保持选中且不静默打开；
// Enter 在目录行/「..」行上进入/返回；目录请求在途时双击与 Enter 被忽略，
// 旧行不再绘制或登记命中。
func TestSFTPClickSelectsDoubleClickEnters(t *testing.T) {
	d := xshellWindow(t)
	sess := sshSFTPTestSession(t, d)
	base := []sftpEntry{
		{name: "logs", isDir: true},
		{name: "current", isDir: true, isSymlink: true},
		{name: "app.log", size: 204800},
	}
	show := func() {
		sess.sftpEntries = append(sess.sftpEntries[:0], base...)
		d.hits.reset()
		d.paintSSH(0, v5WorkArea(1280, 800))
	}
	show()
	home := sess.sftpPath
	for _, click := range []action{act2("sftp-dir", "logs", ""), act2("sftp-file", "app.log", ""), act("sftp-parent", sftpParentName, 0)} {
		d.dispatch(click)
		if sess.sftpPath != home || sess.sftpSelected != click.a || sess.sftpTrans != nil {
			t.Fatalf("单击 %s 应仅选中: path=%q selected=%q", click.kind, sess.sftpPath, sess.sftpSelected)
		}
	}
	if n := len(sftpHitsOf(d, "sftp-dir")); n != 2 {
		t.Fatalf("目录行命中 %d want 2（含软链目录）", n)
	}
	// 双击目录行进入，选中态清除。
	lx, ly := sftpHitCenter(t, d, "sftp-dir", "logs")
	if !d.onSFTPDoubleClick(lx, ly) {
		t.Fatal("双击目录行未被消费")
	}
	if sess.sftpPath != home+"/logs" || sess.sftpSelected != "" {
		t.Fatalf("双击进入失败: path=%q selected=%q", sess.sftpPath, sess.sftpSelected)
	}
	d.sftpGoParent(sess)
	show()
	cx, cy := sftpHitCenter(t, d, "sftp-dir", "current")
	if !d.onSFTPDoubleClick(cx, cy) || sess.sftpPath != home+"/current" {
		t.Fatalf("双击软链目录未进入: %q", sess.sftpPath)
	}
	// 双击文件行：保持选中，不静默打开、不下载。
	d.sftpGoParent(sess)
	show()
	fx, fy := sftpHitCenter(t, d, "sftp-file", "app.log")
	if !d.onSFTPDoubleClick(fx, fy) {
		t.Fatal("双击文件行未被消费")
	}
	if sess.sftpPath != home || sess.sftpSelected != "app.log" || sess.sftpTrans != nil {
		t.Fatalf("双击文件行不应打开: path=%q selected=%q trans=%+v", sess.sftpPath, sess.sftpSelected, sess.sftpTrans)
	}
	// Enter：焦点在目录行进入，焦点在「..」行返回上级。
	show()
	lx, ly = sftpHitCenter(t, d, "sftp-dir", "logs")
	d.focusIndex = d.hits.focusIndex(lx, ly)
	if d.focusIndex < 0 || !d.onKeyDown(vkReturn) || sess.sftpPath != home+"/logs" {
		t.Fatalf("Enter 进入目录失败: focus=%d path=%q", d.focusIndex, sess.sftpPath)
	}
	show()
	mx, my := sftpHitCenter(t, d, "sftp-parent", sftpParentName)
	d.focusIndex = d.hits.focusIndex(mx, my)
	if d.focusIndex < 0 || !d.onKeyDown(vkReturn) || sess.sftpPath != home {
		t.Fatalf("Enter 返回上级失败: focus=%d path=%q", d.focusIndex, sess.sftpPath)
	}
	// 目录请求在途：双击被吞掉、Enter 无效，不穿透到新目录。
	show()
	sess.sftpLoading = true
	if !d.onSFTPDoubleClick(lx, ly) || sess.sftpPath != home {
		t.Fatalf("加载期间双击未被忽略: %q", sess.sftpPath)
	}
	d.focusIndex = d.hits.focusIndex(lx, ly)
	d.onKeyDown(vkReturn)
	if sess.sftpPath != home {
		t.Fatalf("加载期间 Enter 未被忽略: %q", sess.sftpPath)
	}
	// 加载期间不绘制、不登记旧行（避免新路径 + 旧列表混点），滚动不生效。
	show()
	for _, kind := range []string{"sftp-parent", "sftp-dir", "sftp-file", "sftp-download"} {
		if n := len(sftpHitsOf(d, kind)); n != 0 {
			t.Fatalf("加载期间登记了旧行命中 %s×%d", kind, n)
		}
	}
	if d.sftpScrollBy(sess, 120) {
		t.Fatal("加载期间滚动生效")
	}
	if len(sftpHitsOf(d, "sftp-up")) != 1 || len(sftpHitsOf(d, "sftp-refresh")) != 1 {
		t.Fatal("加载期间工具按钮应保持可用")
	}
	sess.sftpLoading = false
}

// TestSFTPIconButtonsAndTooltips：抽屉按钮全部为 24×24 图标（行内下载 24×22），
// 带非空中文悬停提示并进入键盘焦点链；悬停提示框完整落在抽屉内且实际绘制
// （含最后一行的下载图标）；开关状态切换提示文案；根目录置灰「上级目录」；
// 下载图标常态 Muted、悬停 Accent，跟随开关开启态 AccentSoft 底 + Accent。
func TestSFTPIconButtonsAndTooltips(t *testing.T) {
	d := xshellWindow(t)
	sess := sshSFTPTestSession(t, d)
	sess.sftpEntries = []sftpEntry{{name: "app.log", size: 204800}}
	// 新会话默认开启跟随；先从关闭态开始逐态核对提示文案。
	sess.sftpFollow, sess.sftpShowHidden = false, false
	area := v5WorkArea(1280, 800)
	paint := func() {
		d.hits.reset()
		d.paintSSH(0, area)
	}
	check := func(kind, tip string) hitRegion {
		t.Helper()
		regions := sftpHitsOf(d, kind)
		if len(regions) != 1 {
			t.Fatalf("%s 命中数 %d", kind, len(regions))
		}
		if regions[0].label != tip || !sftpHasCJK(regions[0].label) {
			t.Fatalf("%s 提示=%q want %q", kind, regions[0].label, tip)
		}
		if !regions[0].focus {
			t.Fatalf("%s 未进入键盘焦点链", kind)
		}
		return regions[0]
	}
	paint()
	for kind, tip := range map[string]string{
		"sftp-follow":   "跟随终端目录",
		"sftp-upload":   "上传文件",
		"sftp-hidden":   "显示隐藏文件",
		"sftp-up":       "上级目录",
		"sftp-refresh":  "刷新目录",
		"sftp-download": "下载 app.log",
	} {
		h := check(kind, tip)
		w, ht := h.rect.Right-h.rect.Left, h.rect.Bottom-h.rect.Top
		ew, eh := d.px(24), d.px(24)
		if kind == "sftp-download" {
			eh = d.px(22)
		}
		if w != ew || ht != eh {
			t.Fatalf("%s 尺寸 %dx%d want %dx%d", kind, w, ht, ew, eh)
		}
	}
	panel := d.sshSFTPRect(d.sshTerminalRectForPanel())
	follow, upload, hidden := check("sftp-follow", "跟随终端目录"), check("sftp-upload", "上传文件"), check("sftp-hidden", "显示隐藏文件")
	up, refresh := check("sftp-up", "上级目录"), check("sftp-refresh", "刷新目录")
	if !(follow.rect.Left < upload.rect.Left && upload.rect.Right < hidden.rect.Left && hidden.rect.Right == panel.Right-d.px(12)) {
		t.Fatalf("标题行图标顺序不符: %+v %+v %+v", follow.rect, upload.rect, hidden.rect)
	}
	if !(up.rect.Right < refresh.rect.Left && refresh.rect.Right == panel.Right-d.px(14)) {
		t.Fatalf("路径行图标顺序不符: %+v %+v", up.rect, refresh.rect)
	}
	// Tab 焦点链覆盖全部图标按钮。
	inChain := map[string]bool{}
	for i := 0; i < d.hits.focusCount(); i++ {
		if h, ok := d.hits.focusRect(i); ok {
			inChain[h.action.kind] = true
		}
	}
	for _, kind := range []string{"sftp-follow", "sftp-upload", "sftp-hidden", "sftp-up", "sftp-refresh", "sftp-download"} {
		if !inChain[kind] {
			t.Fatalf("%s 不在 Tab 焦点链", kind)
		}
	}
	// 开关状态切换提示文案。
	sess.sftpFollow, sess.sftpShowHidden = true, true
	paint()
	check("sftp-follow", "停止跟随终端目录")
	check("sftp-hidden", "隐藏以 . 开头的文件")
	sess.sftpFollow, sess.sftpShowHidden = false, false
	// 根目录：「上级目录」置灰不可点；加载期间行内下载图标不登记。
	sess.sftpPath = "/"
	paint()
	if n := len(sftpHitsOf(d, "sftp-up")); n != 0 {
		t.Fatalf("根目录出现可点击的「上级目录」%d 个", n)
	}
	sess.sftpPath = "/home/ops"
	sess.sftpLoading = true
	paint()
	if n := len(sftpHitsOf(d, "sftp-download")); n != 0 {
		t.Fatalf("加载期间登记了下载图标 %d 个", n)
	}
	sess.sftpLoading = false

	// 像素级：双主题 × 96/144/192 DPI，逐个图标悬停。
	for _, dark := range []bool{false, true} {
		for _, dpi := range []int32{96, 144, 192} {
			t.Run(fmt.Sprintf("%ddpi/dark=%v", dpi, dark), func(t *testing.T) {
				dw := sftpDrawerWindow(dpi, dark)
				defer p17ReleaseWindowGDI(dw, dw.painter)
				s := dw.app.ssh.activeSession()
				s.sftpFollow = false // 新会话默认跟随开启；先验证关闭态再打开
				for i := 0; i < 40; i++ {
					s.sftpEntries = append(s.sftpEntries, sftpEntry{name: fmt.Sprintf("file-%02d.log", i), size: 1 << 20})
				}
				dw.layout.workArea = v5WorkArea(dw.px(1280), dw.px(760))
				buf := testOffscreenSurface(t, dw.px(1280))
				c := dw.painter.col()
				paintTo := func(hover *hitRegion) {
					dw.hits.reset()
					dw.paintHover.regions = nil
					dw.paintHover.active = hover != nil
					if hover != nil {
						dw.paintHover.x = (hover.rect.Left + hover.rect.Right) / 2
						dw.paintHover.y = (hover.rect.Top + hover.rect.Bottom) / 2
					}
					dw.paintSSH(buf.dc, dw.layout.workArea)
				}
				paintTo(nil)
				panel := dw.sshSFTPRect(dw.sshTerminalRectForPanel())
				_, _, list, _, _ := dw.sftpChromeLayout(panel)
				var icons []hitRegion
				for _, h := range dw.hits.regions {
					switch h.action.kind {
					case "sftp-follow", "sftp-upload", "sftp-hidden", "sftp-up", "sftp-refresh", "sftp-download":
						icons = append(icons, h)
					}
				}
				// 5 个工具图标 + 每个可视文件行一个下载图标，最后一个位于列表最后一行。
				if len(icons) < 7 || icons[len(icons)-1].action.kind != "sftp-download" {
					t.Fatalf("图标命中不足或顺序不符: %d", len(icons))
				}
				if gap := list.Bottom - icons[len(icons)-1].rect.Bottom; gap > dw.px(37) {
					t.Fatalf("最后一个下载图标不在列表末行: gap=%d", gap)
				}
				for _, h := range icons {
					paintTo(&h)
					anchor, ok := dw.sftpTooltipAnchor()
					if !ok || anchor.rect != h.rect || anchor.label != h.label {
						t.Fatalf("%s 悬停提示锚点不符", h.action.kind)
					}
					tip := dw.sftpTooltipRectFor(buf.dc, panel, anchor.rect, anchor.label)
					if tip.Left < panel.Left+dw.px(4) || tip.Right > panel.Right-dw.px(4) ||
						tip.Top < panel.Top+dw.px(4) || tip.Bottom > panel.Bottom-dw.px(4) {
						t.Fatalf("%s 提示框越出抽屉: tip=%+v panel=%+v", h.action.kind, tip, panel)
					}
					if tip.Top < anchor.rect.Bottom && tip.Bottom > anchor.rect.Top {
						t.Fatalf("%s 提示框遮挡按钮: tip=%+v btn=%+v", h.action.kind, tip, anchor.rect)
					}
					// 提示框已实际绘制：左右内边距处为提示框底色。
					want := colorRef(dw.ws().Surface2)
					for _, sx := range []int32{tip.Left + dw.px(3), tip.Right - dw.px(4)} {
						if got := sftpPixel(buf.dc, sx, (tip.Top+tip.Bottom)/2); got != want {
							t.Fatalf("%s 提示框未绘制于 %+v: x=%d got=%#x want=%#x", h.action.kind, tip, sx, got, want)
						}
					}
				}
				// 下载图标：常态 Muted 墨色，悬停 Accent；跟随开启态 AccentSoft 底。
				muted, accent, soft := colorRef(c.Muted), colorRef(c.Accent), colorRef(c.AccentSoft)
				dl := icons[len(icons)-1]
				paintTo(nil)
				if ink := sftpInkEstimate(buf.dc, dl.rect, colorRef(c.Panel)); !sftpNearer(ink, muted, accent) {
					t.Fatalf("下载图标常态墨色 %#x 应接近 Muted %#x", ink, muted)
				}
				paintTo(&dl)
				if ink := sftpInkEstimate(buf.dc, dl.rect, colorRef(c.Hover)); !sftpNearer(ink, accent, muted) {
					t.Fatalf("下载图标悬停墨色 %#x 应接近 Accent %#x", ink, accent)
				}
				sw := icons[0]
				paintTo(nil)
				if n := sftpDominantCount(buf.dc, sw.rect, soft); n != 0 {
					t.Fatalf("跟随关闭态出现 AccentSoft 底 %d px", n)
				}
				s.sftpFollow = true
				paintTo(nil)
				if n := sftpDominantCount(buf.dc, sw.rect, soft); n == 0 {
					t.Fatal("跟随开启态缺少 AccentSoft 底")
				}
				if ink := sftpInkEstimate(buf.dc, sw.rect, soft); !sftpNearer(ink, accent, muted) {
					t.Fatalf("跟随开启态墨色 %#x 应接近 Accent %#x", ink, accent)
				}
				// 纯函数：贴近面板底边的按钮把提示翻转到上方，左右贴边时夹紧在面板内。
				edge := box(panel.Right-dw.px(12)-dw.px(24), panel.Bottom-dw.px(6)-dw.px(24), dw.px(24), dw.px(24))
				tip := sftpTooltipRect(panel, edge, dw.px(80), dw.px(22), dw.px)
				if tip.Bottom > edge.Top-dw.px(4) || tip.Top < panel.Top+dw.px(4) ||
					tip.Left < panel.Left+dw.px(4) || tip.Right > panel.Right-dw.px(4) {
					t.Fatalf("底边按钮提示未上翻或越界: tip=%+v edge=%+v", tip, edge)
				}
				top := box(panel.Left+dw.px(2), panel.Top+dw.px(7), dw.px(24), dw.px(24))
				tip = sftpTooltipRect(panel, top, dw.px(80), dw.px(22), dw.px)
				if tip.Top != top.Bottom+dw.px(4) || tip.Left != panel.Left+dw.px(4) || tip.Right-tip.Left != dw.px(80) {
					t.Fatalf("顶部按钮提示未居中夹紧: tip=%+v", tip)
				}
			})
		}
	}
}

// sftpNearer 报告像素颜色 c 是否更接近 a 而不是 b。
func sftpNearer(c, a, b uintptr) bool { return sftpColorDist(c, a) <= sftpColorDist(c, b) }

// sftpDominantCount 统计矩形内等于指定 COLORREF 的像素数。
func sftpDominantCount(dc uintptr, r wapi.RECT, want uintptr) int {
	n := 0
	for y := r.Top; y < r.Bottom; y++ {
		for x := r.Left; x < r.Right; x++ {
			if sftpPixel(dc, x, y) == want {
				n++
			}
		}
	}
	return n
}

// TestSFTPRowColumnsNeverOverlap：长文件名不再压到大小列/下载图标。纯几何覆盖
// 抽屉 220–460 逻辑宽度 × 96/144/192 DPI；实际绘制登记的命中与几何函数一致。
func TestSFTPRowColumnsNeverOverlap(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		pxOf := func(v int32) int32 { return (v*dpi + 48) / 96 }
		for _, width := range []int32{220, 240, 320, 460} {
			row := box(0, 0, pxOf(width), pxOf(32))
			cols := sftpRowLayout(row, pxOf(32), false, pxOf)
			if cols.name.Left != pxOf(30) || cols.name.Right <= cols.name.Left {
				t.Fatalf("%ddpi/%d 名称列塌缩: %+v", dpi, width, cols.name)
			}
			if cols.name.Right > cols.size.Left-pxOf(8) {
				t.Fatalf("%ddpi/%d 名称压到大小列: %+v", dpi, width, cols)
			}
			if cols.size.Right > cols.download.Left-pxOf(6) {
				t.Fatalf("%ddpi/%d 大小压到下载图标: %+v", dpi, width, cols)
			}
			if w, h := cols.download.Right-cols.download.Left, cols.download.Bottom-cols.download.Top; w != pxOf(24) || h != pxOf(22) || cols.download.Right != row.Right-pxOf(6) {
				t.Fatalf("%ddpi/%d 下载图标尺寸不符: %+v", dpi, width, cols.download)
			}
			if cols.size.Top != row.Top || cols.size.Bottom != row.Bottom {
				t.Fatalf("%ddpi/%d 大小列未占满行高: %+v", dpi, width, cols.size)
			}
			dir := sftpRowLayout(row, pxOf(32), true, pxOf)
			if dir.size != (wapi.RECT{}) || dir.download != (wapi.RECT{}) || dir.name.Right != row.Right-pxOf(10) {
				t.Fatalf("%ddpi/%d 目录行分段不符: %+v", dpi, width, dir)
			}
		}
	}
	long := strings.Repeat("long-name-", 12) + ".log"
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			d := sftpDrawerWindow(dpi, dark)
			d.layout.workArea = v5WorkArea(d.px(1440), d.px(900))
			sess := d.app.ssh.activeSession()
			sess.sftpEntries = []sftpEntry{{name: long, size: 204800}, {name: "logs", isDir: true}, {name: "zz.txt", size: 1 << 40}}
			for _, width := range []int32{240, 320, 460} {
				d.app.ssh.sftpW = width
				d.hits.reset()
				d.paintSSH(0, d.layout.workArea)
				panel := d.sshSFTPRect(d.sshTerminalRectForPanel())
				if got := d.unpx(panel.Right - panel.Left); got < width-1 || got > width+1 {
					t.Fatalf("%ddpi/dark=%v 抽屉宽度 %d want %d", dpi, dark, got, width)
				}
				if n := len(sftpHitsOf(d, "sftp-parent")); n != 1 {
					t.Fatalf("%ddpi/%d 「..」行命中 %d", dpi, width, n)
				}
				for _, name := range []string{long, "zz.txt"} {
					var row, dl hitRegion
					for _, h := range sftpHitsOf(d, "sftp-file") {
						if h.action.a == name {
							row = h
						}
					}
					for _, h := range sftpHitsOf(d, "sftp-download") {
						if h.action.a == name {
							dl = h
						}
					}
					if row.rect == (wapi.RECT{}) || dl.rect == (wapi.RECT{}) {
						t.Fatalf("%ddpi/%d 缺少 %q 的行/下载命中", dpi, width, name)
					}
					cols := sftpRowLayout(row.rect, d.sftpRowHeight(row.rect.Right-row.rect.Left), false, d.px)
					if cols.download != dl.rect {
						t.Fatalf("%ddpi/%d 下载图标命中与几何不符: %+v vs %+v", dpi, width, dl.rect, cols.download)
					}
					if cols.name.Right <= cols.name.Left || cols.name.Right > cols.size.Left-d.px(8) || cols.size.Right > cols.download.Left-d.px(6) {
						t.Fatalf("%ddpi/%d 分段重叠: %+v", dpi, width, cols)
					}
				}
				dirs := sftpHitsOf(d, "sftp-dir")
				if len(dirs) != 1 {
					t.Fatalf("%ddpi/%d 目录行命中 %d", dpi, width, len(dirs))
				}
				if cols := sftpRowLayout(dirs[0].rect, d.sftpRowHeight(dirs[0].rect.Right-dirs[0].rect.Left), true, d.px); cols.size != (wapi.RECT{}) || cols.download != (wapi.RECT{}) {
					t.Fatalf("%ddpi/%d 目录行不应有大小/下载列: %+v", dpi, width, cols)
				}
			}
			p17ReleaseWindowGDI(d)
		}
	}
}

// TestSFTPLoadingAndHiddenOnlyHints：目录请求在途只显示加载提示（即使尚无条目
// 或保留旧条目也绝不提示「（空目录）」）；目录仅有隐藏项时给出带数量的提示；
// 收起抽屉结束加载态。
func TestSFTPLoadingAndHiddenOnlyHints(t *testing.T) {
	sess := &sshSession{sftpPath: "/srv/data"}
	if got := sftpListHint(sess); got != "（空目录）" {
		t.Fatalf("空目录提示 %q", got)
	}
	sess.sftpLoading = true
	sess.sftpEntries = nil
	if got := sftpListHint(sess); got != "正在加载目录…" {
		t.Fatalf("加载提示 %q", got)
	}
	sess.sftpEntries = []sftpEntry{{name: "old.txt"}}
	if got := sftpListHint(sess); got != "正在加载目录…" {
		t.Fatalf("加载期间（保留旧条目）提示 %q", got)
	}
	sess.sftpLoading = false
	if got := sftpListHint(sess); got != "" {
		t.Fatalf("有可见条目时不应提示 %q", got)
	}
	sess.sftpEntries = []sftpEntry{{name: ".cache"}, {name: ".profile"}}
	hint := sftpListHint(sess)
	if !strings.Contains(hint, "2 个隐藏项") || strings.Contains(hint, "空目录") || strings.Contains(hint, "正在加载") {
		t.Fatalf("仅有隐藏项提示 %q", hint)
	}
	sess.sftpShowHidden = true
	if got := sftpListHint(sess); got != "" {
		t.Fatalf("显示隐藏后不应提示 %q", got)
	}
	// 根目录（无「..」行）同样处理。
	root := &sshSession{sftpPath: "/"}
	if got := sftpListHint(root); got != "（空目录）" {
		t.Fatalf("根空目录提示 %q", got)
	}
	root.sftpEntries = []sftpEntry{{name: ".hidden", isDir: true}}
	if got := sftpListHint(root); !strings.Contains(got, "1 个隐藏项") {
		t.Fatalf("根目录仅有隐藏项提示 %q", got)
	}
	// 收起抽屉结束加载态。
	d := xshellWindow(t)
	s := sshSFTPTestSession(t, d)
	s.sftpLoading = true
	d.dispatch(act("sftp-toggle", "", 0))
	if s.sftpOpen || s.sftpLoading {
		t.Fatalf("收起后 open=%v loading=%v", s.sftpOpen, s.sftpLoading)
	}
}

// TestSFTPDrawerPaintStates：双主题 × 96/144/192 DPI 的抽屉像素状态——选中行
// 使用 Selected 高亮、悬停行 Hover 底色；最窄抽屉下长文件名与大小列、下载图标
// 之间的间隙无墨迹；加载提示与「仅有隐藏项」提示实际绘制，加载期间列表其余
// 区域保持空白。
func TestSFTPDrawerPaintStates(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, dpi := range []int32{96, 144, 192} {
			t.Run(fmt.Sprintf("%ddpi/dark=%v", dpi, dark), func(t *testing.T) {
				d := sftpDrawerWindow(dpi, dark)
				defer p17ReleaseWindowGDI(d, d.painter)
				s := d.app.ssh.activeSession()
				d.app.ssh.sftpW = 240
				d.layout.workArea = v5WorkArea(d.px(1280), d.px(640))
				buf := testOffscreenSurface(t, d.px(1280))
				c := d.painter.col()
				paintTo := func(hover *hitRegion) {
					d.hits.reset()
					d.paintHover.regions = nil
					d.paintHover.active = hover != nil
					if hover != nil {
						d.paintHover.x = (hover.rect.Left + hover.rect.Right) / 2
						d.paintHover.y = (hover.rect.Top + hover.rect.Bottom) / 2
					}
					d.paintSSH(buf.dc, d.layout.workArea)
				}
				hit := func(kind, name string) hitRegion {
					t.Helper()
					for _, h := range sftpHitsOf(d, kind) {
						if h.action.a == name {
							return h
						}
					}
					t.Fatalf("未找到命中 %s/%q", kind, name)
					return hitRegion{}
				}
				panel := d.sshSFTPRect(d.sshTerminalRectForPanel())
				_, _, list, _, _ := d.sftpChromeLayout(panel)
				if got := d.unpx(panel.Right - panel.Left); got != 240 {
					t.Fatalf("抽屉宽度 %d want 240", got)
				}
				// 空白（未绘制）像素 = 面板底色。
				long := strings.Repeat("很长文件名-", 10) + ".log"
				s.sftpEntries = []sftpEntry{{name: "logs", isDir: true}, {name: long, size: 1 << 40}, {name: "b.log", size: 10}}
				paintTo(nil)
				dir, file := hit("sftp-dir", "logs"), hit("sftp-file", "b.log")
				sample := func(r wapi.RECT) uintptr { return sftpPixel(buf.dc, r.Right-d.px(9), r.Top+d.px(3)) }
				if got := sample(dir.rect); got != colorRef(c.Panel) {
					t.Fatalf("未选中行底色 %#x want Panel", got)
				}
				bar := func(r wapi.RECT) uintptr { return sftpPixel(buf.dc, r.Left+d.px(1), (r.Top+r.Bottom)/2) }
				if got := bar(dir.rect); got != colorRef(c.Panel) {
					t.Fatalf("未选中行出现指示条 %#x", got)
				}
				s.sftpSelected = "logs"
				paintTo(nil)
				if got := sample(dir.rect); got != colorRef(c.Selected) {
					t.Fatalf("选中行底色 %#x want Selected %#x", got, colorRef(c.Selected))
				}
				// 左缘选中指示条叠在行底色之上（不被行填充盖住）。
				if got := bar(dir.rect); got != colorRef(c.Accent) {
					t.Fatalf("选中指示条 %#x want Accent %#x", got, colorRef(c.Accent))
				}
				if got := sample(file.rect); got != colorRef(c.Panel) {
					t.Fatalf("相邻行被连带高亮 %#x", got)
				}
				s.sftpSelected = ""
				hovered := file
				paintTo(&hovered)
				if got := sample(file.rect); got != colorRef(c.Hover) {
					t.Fatalf("悬停行底色 %#x want Hover %#x", got, colorRef(c.Hover))
				}
				// 最窄抽屉：长名称/大小/下载图标两两之间的间隙无墨迹。
				s.sftpEntries = []sftpEntry{{name: long, size: 1 << 40}}
				paintTo(nil)
				fileRect := hit("sftp-file", long).rect
				cols := sftpRowLayout(fileRect, d.sftpRowHeight(fileRect.Right-fileRect.Left), false, d.px)
				for _, gap := range []wapi.RECT{
					box(cols.name.Right+d.px(2), cols.name.Top+d.px(2), cols.size.Left-d.px(2)-cols.name.Right-d.px(2), cols.size.Bottom-cols.name.Top-d.px(4)),
					box(cols.size.Right+d.px(2), cols.size.Top+d.px(2), cols.download.Left-d.px(2)-cols.size.Right-d.px(2), cols.size.Bottom-cols.size.Top-d.px(4)),
				} {
					if n := sftpInkPixels(buf.dc, gap, colorRef(c.Panel)); n != 0 {
						t.Fatalf("列间出现墨迹 %d px: gap=%+v cols=%+v", n, gap, cols)
					}
				}
				// 加载提示：只绘制提示文字，列表其余区域空白。
				s.sftpEntries = []sftpEntry{{name: "old.txt"}}
				s.sftpLoading = true
				paintTo(nil)
				hintR := box(panel.Left+d.px(14), list.Top, panel.Right-panel.Left-d.px(28), d.px(22))
				if n := sftpInkPixels(buf.dc, hintR, colorRef(c.Panel)); n < 8 {
					t.Fatalf("加载提示未绘制: ink=%d", n)
				}
				below := box(list.Left, hintR.Bottom+d.px(4), list.Right-list.Left, list.Bottom-hintR.Bottom-d.px(4))
				if n := sftpInkPixels(buf.dc, below, colorRef(c.Panel)); n != 0 {
					t.Fatalf("加载期间绘制了旧条目: ink=%d", n)
				}
				// 仅有隐藏项：「..」行保持首行且完整可辨，提示画在其下方（不重叠），
				// 其后没有普通行。
				s.sftpLoading = false
				s.sftpEntries = []sftpEntry{{name: ".cache"}, {name: ".profile"}}
				paintTo(nil)
				parents := sftpHitsOf(d, "sftp-parent")
				if len(parents) != 1 || parents[0].rect.Top != list.Top {
					t.Fatalf("仅有隐藏项时「..」行应保留在首行: %+v", parents)
				}
				parentR := parents[0].rect
				iconBox := box(parentR.Left+d.px(8), parentR.Top+d.px(8), d.px(20), parentR.Bottom-parentR.Top-d.px(16))
				if n := sftpInkPixels(buf.dc, iconBox, colorRef(c.Panel)); n == 0 {
					t.Fatal("「..」行图标缺失或被提示覆盖")
				}
				// 提示分两行（数量 / 如何显示），最窄抽屉下也不被省略号截断。
				hintR = box(panel.Left+d.px(14), parentR.Bottom, panel.Right-panel.Left-d.px(28), d.px(38))
				if n := sftpInkPixels(buf.dc, hintR, colorRef(c.Panel)); n < 8 {
					t.Fatalf("隐藏项提示未绘制: ink=%d", n)
				}
				for _, line := range []wapi.RECT{
					box(hintR.Left, hintR.Top, hintR.Right-hintR.Left, d.px(18)),
					box(hintR.Left, hintR.Top+d.px(20), hintR.Right-hintR.Left, d.px(18)),
				} {
					if n := sftpInkPixels(buf.dc, line, colorRef(c.Panel)); n < 8 {
						t.Fatalf("隐藏项提示缺少一行: line=%+v ink=%d", line, n)
					}
				}
				rest := box(list.Left, hintR.Bottom+d.px(2), list.Right-list.Left, list.Bottom-hintR.Bottom-d.px(2))
				if n := sftpInkPixels(buf.dc, rest, colorRef(c.Panel)); n != 0 {
					t.Fatalf("隐藏项不应绘制为普通行: ink=%d", n)
				}
			})
		}
	}
}

// sftpInkPixels 统计矩形内不等于底色的像素数。
func sftpInkPixels(dc uintptr, r wapi.RECT, bg uintptr) int {
	n := 0
	for y := r.Top; y < r.Bottom; y++ {
		for x := r.Left; x < r.Right; x++ {
			if sftpPixel(dc, x, y) != bg {
				n++
			}
		}
	}
	return n
}

// TestSFTPLiveBrowseDoneBackfillsResolvedPath：目录结果以服务器解析的真实绝对
// 路径回填，请求时的写法保留给在途动作比对；软链标记映射到条目；加载态与
// 选中态清除；过期代次的回调被忽略。
func TestSFTPLiveBrowseDoneBackfillsResolvedPath(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	d, sl, _ := newSSHLiveWindow(t, srv)
	t.Cleanup(sl.close)
	d.app.module = moduleSSH
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshConnected, sftpOpen: true,
		sftpPath: ".", sftpGen: 4, sftpLoading: true, sftpSelected: "stale", sftpEntries: []sftpEntry{{name: "old"}}}}
	d.app.ssh.active = 0
	sess := d.app.ssh.sessions[0]
	d.onLiveBrowseDone(browseOwner{uiID: 1, generation: 4}, &sshadapter.DirListing{
		Path: "/srv/real",
		Entries: []sshadapter.FileEntry{
			{Name: "current", IsDir: true, IsSymlink: true},
			{Name: "a.txt", Size: 3, Mode: 0o644},
		},
	}, "ready", nil)
	if sess.sftpLoading || sess.sftpPath != "/srv/real" || sess.sftpShownFrom != "." {
		t.Fatalf("真实路径未回填: path=%q shownFrom=%q loading=%v", sess.sftpPath, sess.sftpShownFrom, sess.sftpLoading)
	}
	if len(sess.sftpEntries) != 2 || !sess.sftpEntries[0].isDir || !sess.sftpEntries[0].isSymlink ||
		sess.sftpEntries[1].isDir || sess.sftpEntries[1].isSymlink || sess.sftpEntries[1].size != 3 || sess.sftpEntries[1].mode != 0o644 {
		t.Fatalf("条目映射不符: %+v", sess.sftpEntries)
	}
	if sess.sftpSelected != "" {
		t.Fatalf("选中态未清除: %q", sess.sftpSelected)
	}
	if !sess.sftpSameDir(".") || !sess.sftpSameDir("/srv/real") || sess.sftpSameDir("/other") {
		t.Fatal("在途动作的目录比对失效")
	}
	// 过期代次的回调被忽略（导航后目录代次已前移）。
	sess.sftpGen++
	sess.sftpLoading = true
	sess.sftpPath = "/next"
	d.onLiveBrowseDone(browseOwner{uiID: 1, generation: 4}, &sshadapter.DirListing{Path: "/stale"}, "ready", nil)
	if sess.sftpPath != "/next" || len(sess.sftpEntries) != 2 || !sess.sftpLoading {
		t.Fatalf("过期回调未被忽略: path=%q entries=%d loading=%v", sess.sftpPath, len(sess.sftpEntries), sess.sftpLoading)
	}
	// 当前代次读取失败：结束加载态并提示，不残留加载提示。
	d.onLiveBrowseDone(browseOwner{uiID: 1, generation: sess.sftpGen}, nil, "failed", errors.New("boom"))
	if sess.sftpLoading || !strings.Contains(d.app.toast, "目录读取失败") {
		t.Fatalf("失败未收敛: loading=%v toast=%q", sess.sftpLoading, d.app.toast)
	}
}

// TestSFTPLiveBrowsingReusesTerminalConnection：真实 SSH 服务——已连接终端的
// 会话列目录不重新握手（认证数与连接数不变），只开 1 个 SFTP 通道并复用；
// 断开释放缓存通道，重连后浏览复用新连接。
func TestSFTPLiveBrowsingReusesTerminalConnection(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keep.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv.SetSFTPRoot(root)
	d, sl, _ := newSSHLiveWindow(t, srv)
	t.Cleanup(sl.close)
	fxtest.ConfirmServer(t, sl.trust, srv)
	host, port := srv.HostPort()
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "h1", host: host, port: itoa(port), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshConnecting, sftpPath: "."}}
	d.app.ssh.active = 0
	sess := d.app.ssh.sessions[0]
	connected := func() bool {
		sl.mu.Lock()
		defer sl.mu.Unlock()
		return sl.uiToSSH[sess.id] != "" && sess.status == sshConnected
	}
	sl.startSession(sess, &d.app.ssh.hosts[0])
	if !drainUntil(t, d, connected, 10*time.Second) {
		t.Fatalf("终端会话未建立: status=%v", sess.status)
	}
	sess.sftpOpen = true
	settled := func(entries int) func() bool {
		return func() bool { return !sess.sftpLoading && len(sess.sftpEntries) == entries }
	}
	list := func() {
		t.Helper()
		d.refreshSFTPDir(sess)
		if !sess.sftpLoading {
			t.Fatal("列目录在途期间应处于加载态")
		}
		if !drainUntil(t, d, settled(2), 8*time.Second) {
			t.Fatalf("目录未加载: path=%q entries=%+v", sess.sftpPath, sess.sftpEntries)
		}
	}
	auth, conns, reqs := srv.AuthAttempts(), srv.ConnCount(), srv.SFTPRequests()
	for i := 0; i < 4; i++ {
		list()
	}
	// 进入子目录再经「..」返回，同样只复用那一个通道。
	resolved := sess.sftpPath
	if !d.applySFTPPathSubmit(sess, "sub") {
		t.Fatal("路径提交未触发")
	}
	if !drainUntil(t, d, settled(0), 8*time.Second) || sess.sftpPath != resolved+"/sub" {
		t.Fatalf("进入子目录失败: path=%q", sess.sftpPath)
	}
	d.sftpGoParent(sess)
	if !drainUntil(t, d, settled(2), 8*time.Second) || sess.sftpPath != resolved {
		t.Fatalf("返回上级失败: path=%q", sess.sftpPath)
	}
	if got := srv.AuthAttempts(); got != auth {
		t.Fatalf("目录浏览重新握手: 认证 %d → %d", auth, got)
	}
	if got := srv.ConnCount(); got != conns {
		t.Fatalf("目录浏览新建连接: %d → %d", conns, got)
	}
	if got := srv.SFTPRequests() - reqs; got != 1 {
		t.Fatalf("应只开 1 个 SFTP 通道复用，实际 %d", got)
	}
	// 断开：缓存通道随终端连接释放；重连后浏览复用新连接，仍不额外握手。
	d.dispatch(act("ssh-toggle", "", 0))
	if !drainUntil(t, d, func() bool { return sess.status == sshDisconnected }, 8*time.Second) {
		t.Fatalf("断开未生效: status=%v", sess.status)
	}
	if sess.sftpLoading {
		t.Fatal("断开后仍处于加载态")
	}
	reqs = srv.SFTPRequests() // 断开后的基线：重连后的自动刷新 + 显式刷新合计只应开 1 个新通道
	d.reconnectSSH()
	if !drainUntil(t, d, connected, 10*time.Second) {
		t.Fatalf("重连失败: status=%v", sess.status)
	}
	// 连接就绪会自动刷新已展开的抽屉：等这次在途列目录收敛后再计数，避免
	// 与下面显式刷新的两个在途请求各占一个通道。
	if !drainUntil(t, d, settled(2), 8*time.Second) {
		t.Fatalf("重连后抽屉未自动刷新: path=%q entries=%+v", sess.sftpPath, sess.sftpEntries)
	}
	auth = srv.AuthAttempts()
	list()
	if got := srv.AuthAttempts(); got != auth {
		t.Fatalf("重连后的浏览重新握手: 认证 %d → %d", auth, got)
	}
	if got := srv.SFTPRequests() - reqs; got != 1 {
		t.Fatalf("重连后应只开 1 个新 SFTP 通道，实际 %d", got)
	}
}

func TestSFTPTargetChangedRequiresReconnect(t *testing.T) {
	d := xshellWindow(t)
	sess := sshSFTPTestSession(t, d)
	h := d.sshHostByID(sess.hostID)
	if h == nil {
		t.Fatal("missing host")
	}
	original := *h
	sess.connectedHost = original
	d.sshLive = &sshLive{}
	defer func() { d.sshLive = nil }()
	for _, change := range []func(*sshHost){
		func(h *sshHost) { h.host += ".changed" },
		func(h *sshHost) { h.port = "22345" },
		func(h *sshHost) { h.user += "2" },
		func(h *sshHost) { h.JumpHostID = "different-jump" },
	} {
		*h = original
		change(h)
		if _, ok := d.sftpLiveReady(sess, "删除"); ok {
			t.Fatal("stale session allowed file mutation")
		}
		sess.sftpLoading = true
		d.refreshSFTPDir(sess)
		if sess.sftpLoading {
			t.Fatal("stale directory refresh started")
		}
	}
	*h = original
	if _, ok := d.sftpLiveReady(sess, "删除"); !ok {
		t.Fatal("current session rejected")
	}
}
