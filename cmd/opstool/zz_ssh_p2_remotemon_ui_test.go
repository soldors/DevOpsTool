package main

// zz_ssh_p2_remotemon_ui_test.go · P2-2 远程主机资源监控 UI 回归。
//
// 覆盖：设置默认/校验/持久化、工具栏开关启动监控、监控条格式化与阈值、
// 窄宽折叠、不可用自动停止、会话切换/关闭/模块切换/覆盖层停止并取消、
// 监控条导致的终端正文缩减与 PTY 重算。

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/adapters/ssh"
)

// p2RemoteFakeMonitor 是 sshRemoteMonitor 的测试桩：记录 Start/Stop，
// Start 派生一个等待 ctx 取消的 goroutine，用于验证停止后无泄漏。
type p2RemoteFakeMonitor struct {
	mu        sync.Mutex
	sessionID int
	interval  time.Duration
	starts    int
	stops     int
	pauses    int
	ctx       context.Context
	emitFn    func(ssh.RemoteMetrics)
	done      chan struct{}
}

func (f *p2RemoteFakeMonitor) Start(ctx context.Context, emit func(ssh.RemoteMetrics)) {
	f.mu.Lock()
	f.starts++
	f.ctx = ctx
	f.emitFn = emit
	done := make(chan struct{})
	f.done = done
	f.mu.Unlock()
	go func() {
		defer close(done)
		<-ctx.Done()
	}()
}

func (f *p2RemoteFakeMonitor) Stop() {
	f.mu.Lock()
	f.stops++
	f.mu.Unlock()
}

func (f *p2RemoteFakeMonitor) SetPaused(paused bool) {
	f.mu.Lock()
	f.pauses++
	f.mu.Unlock()
}

func (f *p2RemoteFakeMonitor) SampleOnce(ctx context.Context) (ssh.RemoteMetrics, error) {
	return ssh.RemoteMetrics{}, nil
}

func (f *p2RemoteFakeMonitor) snapshot() (starts, stops int, ctx context.Context, emit func(ssh.RemoteMetrics), done chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.starts, f.stops, f.ctx, f.emitFn, f.done
}

func (f *p2RemoteFakeMonitor) emitMetrics(m ssh.RemoteMetrics) {
	f.mu.Lock()
	emit := f.emitFn
	f.mu.Unlock()
	if emit != nil {
		emit(m)
	}
}

type p2RemoteMonitorFactory struct {
	mu      sync.Mutex
	created []*p2RemoteFakeMonitor
}

func (f *p2RemoteMonitorFactory) newMonitor(_ *nativeWindow, sess *sshSession, interval time.Duration) sshRemoteMonitor {
	m := &p2RemoteFakeMonitor{sessionID: sess.id, interval: interval}
	f.mu.Lock()
	f.created = append(f.created, m)
	f.mu.Unlock()
	return m
}

func (f *p2RemoteMonitorFactory) install(t *testing.T) {
	t.Helper()
	old := sshRemoteMonitorFactory
	sshRemoteMonitorFactory = f.newMonitor
	t.Cleanup(func() { sshRemoteMonitorFactory = old })
}

func (f *p2RemoteMonitorFactory) list() []*p2RemoteFakeMonitor {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*p2RemoteFakeMonitor(nil), f.created...)
}

func p2RemoteMonitorWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := nightPaintWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	t.Cleanup(d.releaseSSHPreferenceFont)
	d.app.module = moduleSSH
	d.app.settings = defaultSettings()
	d.sshLive = &sshLive{}
	t.Cleanup(d.stopAllSSHRemoteMonitors)
	return d
}

func p2RemoteMonitorSession(id int) *sshSession {
	return &sshSession{id: id, hostID: "h1", title: "h1", status: sshConnected, gen: 1, cols: 80, rows: 24}
}

func p2FindHit(d *nativeWindow, kind string) (hitRegion, bool) {
	for _, h := range d.hits.regions {
		if h.action.kind == kind {
			return h, true
		}
	}
	return hitRegion{}, false
}

func p2WaitMonitorDone(t *testing.T, done <-chan struct{}) {
	t.Helper()
	if done == nil {
		t.Fatal("monitor was not started")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("monitor goroutine did not exit after stop/cancel")
	}
}

func TestSSHP2RemoteMonitorSettingsDefaultsAndMigration(t *testing.T) {
	def := defaultSettings()
	if def.SSHRemoteMonitor {
		t.Fatal("SSHRemoteMonitor must default to false")
	}
	if def.SSHRemoteMonitorIntervalSec != 3 {
		t.Fatalf("default interval = %d, want 3", def.SSHRemoteMonitorIntervalSec)
	}
	// 默认配置携带当前版本号（v4 起含终端文本色彩开关）。
	if def.Version != settingsVersion {
		t.Fatalf("settings version = %d, want %d", def.Version, settingsVersion)
	}

	// 旧版 v2 配置缺少新字段：必须迁移为关闭 + 3 秒，并保留已有设置。
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":2,"theme":"dark","sshAutoReconnect":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got := loadSettingsFile(path)
	if got.SSHRemoteMonitor {
		t.Fatal("v2 settings must migrate SSHRemoteMonitor=false")
	}
	if got.SSHRemoteMonitorIntervalSec != 3 {
		t.Fatalf("v2 migrated interval = %d, want 3", got.SSHRemoteMonitorIntervalSec)
	}
	if got.SSHAutoReconnect {
		t.Fatal("v2 explicit sshAutoReconnect=false must be preserved")
	}

	// 保存并重新加载：开关与间隔都必须持久化。
	save := defaultSettings()
	save.SSHRemoteMonitor = true
	save.SSHRemoteMonitorIntervalSec = 10
	if err := saveSettingsFile(path, save); err != nil {
		t.Fatal(err)
	}
	reloaded := loadSettingsFile(path)
	if !reloaded.SSHRemoteMonitor || reloaded.SSHRemoteMonitorIntervalSec != 10 {
		t.Fatalf("reloaded monitor=%v interval=%d", reloaded.SSHRemoteMonitor, reloaded.SSHRemoteMonitorIntervalSec)
	}

	// 间隔只允许 3/5/10；非法值归一为 3。
	for _, valid := range []int{3, 5, 10} {
		s := defaultSettings()
		s.SSHRemoteMonitorIntervalSec = valid
		if got := s.normalized().SSHRemoteMonitorIntervalSec; got != valid {
			t.Fatalf("valid interval %d normalized to %d", valid, got)
		}
	}
	for _, bad := range []int{-1, 0, 1, 4, 7, 11, 60} {
		s := defaultSettings()
		s.SSHRemoteMonitorIntervalSec = bad
		if got := s.normalized().SSHRemoteMonitorIntervalSec; got != 3 {
			t.Fatalf("invalid interval %d normalized to %d, want 3", bad, got)
		}
	}

	// 脏检查必须覆盖新增字段（否则设置弹窗不会触发保存）。
	snapshot := defaultSettings()
	draft := snapshot
	draft.SSHRemoteMonitor = true
	if !SettingsDirtyDiff(draft, snapshot) {
		t.Fatal("SSHRemoteMonitor change not detected by SettingsDirtyDiff")
	}
	draft = snapshot
	draft.SSHRemoteMonitorIntervalSec = 5
	if !SettingsDirtyDiff(draft, snapshot) {
		t.Fatal("SSHRemoteMonitorIntervalSec change not detected by SettingsDirtyDiff")
	}

	// 恢复本页默认应同时恢复远程监控设置。
	page := defaultSettingsForPage(3, draft)
	if page.SSHRemoteMonitor || page.SSHRemoteMonitorIntervalSec != 3 {
		t.Fatalf("page reset monitor=%v interval=%d", page.SSHRemoteMonitor, page.SSHRemoteMonitorIntervalSec)
	}
}

func TestSSHP2RemoteMonitorSettingsUIPersists(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.settings = defaultSettings()
	d.settingsDlg = settingsModalState{open: true, working: d.app.settings, page: 3, width: 900, height: 700}

	buf := popupBackBuffer(0, 900, 700)
	if buf == nil {
		t.Skip("no memory DIB")
	}
	defer releasePopupBuffer(0)
	d.settingsModalPaint(buf.mem, 900, 700)
	found := map[string]bool{}
	for _, h := range d.settingsDlg.hits {
		switch h.id {
		case "toggle:sshremotemonitor", "seg:sshmonitor:3", "seg:sshmonitor:5", "seg:sshmonitor:10":
			found[h.id] = true
		}
	}
	for _, id := range []string{"toggle:sshremotemonitor", "seg:sshmonitor:3", "seg:sshmonitor:5", "seg:sshmonitor:10"} {
		if !found[id] {
			t.Fatalf("settings SSH page missing hit %s", id)
		}
	}

	d.settingsModalToggle("sshremotemonitor")
	if !d.app.settings.SSHRemoteMonitor || !d.settingsDlg.working.SSHRemoteMonitor {
		t.Fatal("toggle did not enable SSHRemoteMonitor")
	}
	if got := loadSettingsFile(settingsPath()); !got.SSHRemoteMonitor {
		t.Fatal("SSHRemoteMonitor toggle was not persisted")
	}

	d.settingsModalSegment(settingsHit{id: "seg:sshmonitor:5"})
	if d.app.settings.SSHRemoteMonitorIntervalSec != 5 {
		t.Fatalf("interval = %d, want 5", d.app.settings.SSHRemoteMonitorIntervalSec)
	}
	if got := loadSettingsFile(settingsPath()); got.SSHRemoteMonitorIntervalSec != 5 {
		t.Fatalf("persisted interval = %d, want 5", got.SSHRemoteMonitorIntervalSec)
	}
}

func TestSSHP2RemoteMonitorStripFormattingAndThresholds(t *testing.T) {
	c := newTheme(false).color
	m := ssh.RemoteMetrics{
		CPUPercent: 50, MemUsedBytes: 8 << 30, MemTotalBytes: 16 << 30,
		Load1: 0.75, DiskUsedPercent: 40,
		NetRxBytesPerSec: 1024, NetTxBytesPerSec: 2048,
	}
	segs := sshRemoteMonitorSegments(c, m)
	want := []struct {
		key  string
		text string
	}{
		{"cpu", "CPU 50%"},
		{"mem", "内存 8.0 GB / 16.0 GB (50%)"},
		{"disk", "磁盘 / 40%"},
		{"load", "负载 0.75"},
		{"net", "↓ 1.0 KB/s ↑ 2.0 KB/s"},
	}
	if len(segs) != len(want) {
		t.Fatalf("segments = %d, want %d", len(segs), len(want))
	}
	for i, w := range want {
		if segs[i].key != w.key || segs[i].text != w.text {
			t.Fatalf("segment[%d] = %q/%q, want %q/%q", i, segs[i].key, segs[i].text, w.key, w.text)
		}
	}
	if segs[0].color != c.Text || segs[1].color != c.Text || segs[2].color != c.Text {
		t.Fatal("normal CPU/mem/disk must use regular text color")
	}
	if segs[3].color != c.Muted || segs[4].color != c.Muted {
		t.Fatal("load/net must use muted secondary color")
	}

	// CPU >= 85 使用 Warning；84 仍为正文色。
	high := m
	high.CPUPercent = 85
	if got := sshRemoteMonitorSegments(c, high)[0].color; got != c.Warning {
		t.Fatal("CPU >= 85 must use Warning color")
	}
	high.CPUPercent = 84
	if got := sshRemoteMonitorSegments(c, high)[0].color; got != c.Text {
		t.Fatal("CPU < 85 must stay regular text color")
	}
	// 内存 >= 90%、磁盘 >= 90% 使用 Danger。
	high = m
	high.MemUsedBytes, high.MemTotalBytes = 90, 100
	if got := sshRemoteMonitorSegments(c, high)[1].color; got != c.Danger {
		t.Fatal("memory >= 90% must use Danger color")
	}
	high.MemUsedBytes, high.MemTotalBytes = 89, 100
	if got := sshRemoteMonitorSegments(c, high)[1].color; got != c.Text {
		t.Fatal("memory < 90% must stay regular text color")
	}
	high = m
	high.DiskUsedPercent = 90
	if got := sshRemoteMonitorSegments(c, high)[2].color; got != c.Danger {
		t.Fatal("disk >= 90% must use Danger color")
	}
	high.DiskUsedPercent = 89.9
	if got := sshRemoteMonitorSegments(c, high)[2].color; got != c.Text {
		t.Fatal("disk < 90% must stay regular text color")
	}

	// 人类可读字节与速率格式。
	bytesCases := []struct {
		in   uint64
		want string
	}{
		{0, "0 B"}, {1023, "1023 B"}, {1024, "1.0 KB"}, {1536, "1.5 KB"},
		{1 << 30, "1.0 GB"}, {15 << 30, "15.0 GB"}, {16384000 * 1024, "15.6 GB"},
	}
	for _, tc := range bytesCases {
		if got := formatSSHRemoteBytes(tc.in); got != tc.want {
			t.Fatalf("formatSSHRemoteBytes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := formatSSHRemoteRate(0); got != "0 B/s" {
		t.Fatalf("rate 0 = %q", got)
	}
	if got := formatSSHRemoteRate(2048); got != "2.0 KB/s" {
		t.Fatalf("rate 2048 = %q", got)
	}
}

func TestSSHP2RemoteMonitorStripNarrowFold(t *testing.T) {
	c := newTheme(false).color
	segs := sshRemoteMonitorSegments(c, ssh.RemoteMetrics{
		CPUPercent: 50, MemUsedBytes: 8 << 30, MemTotalBytes: 16 << 30,
		Load1: 0.75, DiskUsedPercent: 40,
		NetRxBytesPerSec: 1024, NetTxBytesPerSec: 2048,
	})
	measure := func(s string) int32 { return int32(len([]rune(s))) * 8 }
	const gap = int32(14)
	width := func(list []sshMonitorSegment) int32 {
		var w int32
		for i, seg := range list {
			if i > 0 {
				w += gap
			}
			w += measure(seg.text)
		}
		return w
	}
	keys := func(list []sshMonitorSegment) string {
		var b strings.Builder
		for i, seg := range list {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(seg.key)
		}
		return b.String()
	}

	// 全宽：全部显示。
	if got := keys(foldSSHMonitorSegments(segs, width(segs)+1, gap, measure)); got != "cpu,mem,disk,load,net" {
		t.Fatalf("full width keys = %q", got)
	}
	// 仅够 CPU+内存+磁盘：先折叠网络与负载。
	three := width(segs[:3])
	if got := keys(foldSSHMonitorSegments(segs, three, gap, measure)); got != "cpu,mem,disk" {
		t.Fatalf("narrow (3) keys = %q", got)
	}
	// 再窄：只保留 CPU+内存。
	two := width(segs[:2])
	if got := keys(foldSSHMonitorSegments(segs, two, gap, measure)); got != "cpu,mem" {
		t.Fatalf("narrow (2) keys = %q", got)
	}
	// 仅够 CPU：只保留 CPU。
	if got := keys(foldSSHMonitorSegments(segs, measure(segs[0].text), gap, measure)); got != "cpu" {
		t.Fatalf("narrow (1) keys = %q", got)
	}
	// 连 CPU 都放不下：返回空（不绘制被裁切的文本）。
	if got := foldSSHMonitorSegments(segs, measure(segs[0].text)-1, gap, measure); len(got) != 0 {
		t.Fatalf("too narrow must return nil, got %q", keys(got))
	}
	// 折叠结果宽度不得超过可用宽度。
	for _, avail := range []int32{width(segs), three, two, measure(segs[0].text)} {
		visible := foldSSHMonitorSegments(segs, avail, gap, measure)
		if w := width(visible); w > avail {
			t.Fatalf("folded width %d exceeds avail %d", w, avail)
		}
	}
}

func TestSSHP2RemoteMonitorToolbarStartsAndUpdates(t *testing.T) {
	factory := &p2RemoteMonitorFactory{}
	factory.install(t)
	d := p2RemoteMonitorWindow(t)
	sess := p2RemoteMonitorSession(1)
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0

	// 真实绘制登记工具栏命中；「监控」按钮在连接态可用。
	d.hits.reset()
	area := v5WorkArea(1200, 800)
	d.paintSSH(0, area)
	hit, ok := p2FindHit(d, "ssh-monitor")
	if !ok {
		t.Fatal("SSH toolbar did not register the monitor toggle hit")
	}
	d.dispatch(hit.action)

	created := factory.list()
	if len(created) != 1 {
		t.Fatalf("monitor starts = %d, want 1", len(created))
	}
	fm := created[0]
	if fm.sessionID != 1 || fm.interval != 3*time.Second {
		t.Fatalf("monitor bound to session=%d interval=%v", fm.sessionID, fm.interval)
	}
	starts, _, ctx, _, done := fm.snapshot()
	if starts != 1 || ctx == nil || ctx.Err() != nil {
		t.Fatalf("monitor not running: starts=%d ctx=%v", starts, ctx)
	}
	if !sess.monitor.on || sess.monitor.run == nil {
		t.Fatal("session monitor state not enabled")
	}

	// 模拟一帧指标：回调经 postToUI 回到 UI 线程后应用。
	fm.emitMetrics(ssh.RemoteMetrics{
		CPUPercent: 50, MemUsedBytes: 8 << 30, MemTotalBytes: 16 << 30,
		Load1: 0.75, DiskUsedPercent: 40,
		NetRxBytesPerSec: 1024, NetTxBytesPerSec: 2048, OSKind: "linux",
	})
	d.drainPending()
	if !sess.monitor.hasMetrics || sess.monitor.metrics.CPUPercent != 50 {
		t.Fatalf("metrics not applied: has=%v cpu=%v", sess.monitor.hasMetrics, sess.monitor.metrics.CPUPercent)
	}

	// 关闭：停止并取消 context，goroutine 退出；随后迟到帧不得更新状态。
	d.toggleSSHRemoteMonitor()
	_, stops, _, _, _ := fm.snapshot()
	if stops == 0 || ctx.Err() == nil {
		t.Fatalf("toggle off did not stop/cancel: stops=%d ctxErr=%v", stops, ctx.Err())
	}
	p2WaitMonitorDone(t, done)
	if sess.monitor.run != nil || sess.monitor.on || sess.monitor.hasMetrics {
		t.Fatal("toggle off did not clear monitor state")
	}
	fm.emitMetrics(ssh.RemoteMetrics{CPUPercent: 99, MemUsedBytes: 8 << 30, MemTotalBytes: 16 << 30})
	d.drainPending()
	if sess.monitor.hasMetrics || sess.monitor.metrics.CPUPercent != 0 {
		t.Fatal("late metrics updated state after stop")
	}
}

func TestSSHP2RemoteMonitorDemoShowsUnavailable(t *testing.T) {
	factory := &p2RemoteMonitorFactory{}
	factory.install(t)
	d := p2RemoteMonitorWindow(t)
	d.sshLive = nil
	sess := p2RemoteMonitorSession(1)
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0

	d.toggleSSHRemoteMonitor()
	if sess.monitor.on || len(factory.list()) != 0 {
		t.Fatal("demo mode must not start a remote monitor")
	}
	if !strings.Contains(d.app.toast, "远程监控") {
		t.Fatalf("demo monitor toggle toast = %q", d.app.toast)
	}
}

func TestSSHP2RemoteMonitorUnavailableStopsAndKeepsReason(t *testing.T) {
	factory := &p2RemoteMonitorFactory{}
	factory.install(t)
	d := p2RemoteMonitorWindow(t)
	sess := p2RemoteMonitorSession(1)
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0
	d.toggleSSHRemoteMonitor()
	created := factory.list()
	if len(created) != 1 {
		t.Fatalf("monitor starts = %d, want 1", len(created))
	}
	fm := created[0]
	_, _, ctx, _, done := fm.snapshot()
	reason := "远端系统不是 Linux，或 /proc 指标不可读"
	fm.emitMetrics(ssh.RemoteMetrics{OSKind: "unknown", UnavailableReason: reason})
	d.drainPending()

	if sess.monitor.run != nil || !sess.monitor.failed {
		t.Fatal("unavailable metrics must auto-stop and mark failed")
	}
	if sess.monitor.reason != reason || sess.monitor.hasMetrics {
		t.Fatalf("unavailable state reason=%q has=%v", sess.monitor.reason, sess.monitor.hasMetrics)
	}
	if ctx.Err() == nil {
		t.Fatal("unavailable stop did not cancel monitor context")
	}
	p2WaitMonitorDone(t, done)
	_, stops, _, _, _ := fm.snapshot()
	if stops == 0 {
		t.Fatal("unavailable stop did not call Stop")
	}
	msg, warn := sshRemoteMonitorUnavailableText(sess)
	if !warn || !strings.Contains(msg, "远程监控不可用") || !strings.Contains(msg, reason) {
		t.Fatalf("unavailable strip text = %q warn=%v", msg, warn)
	}

	// 再次同步不得自动重启失败会话。
	d.syncSSHRemoteMonitors()
	if len(factory.list()) != 1 || sess.monitor.run != nil {
		t.Fatal("failed monitor must not auto-restart")
	}
	// 用户关闭再开启才重试。
	d.toggleSSHRemoteMonitor()
	if sess.monitor.on || sess.monitor.failed {
		t.Fatal("toggle off must reset unavailable state")
	}
	d.toggleSSHRemoteMonitor()
	if sess.monitor.on != true || sess.monitor.failed || len(factory.list()) != 2 {
		t.Fatalf("toggle on did not retry: on=%v failed=%v created=%d", sess.monitor.on, sess.monitor.failed, len(factory.list()))
	}
}

func TestSSHP2RemoteMonitorSessionSwitchAndCloseCancel(t *testing.T) {
	factory := &p2RemoteMonitorFactory{}
	factory.install(t)
	d := p2RemoteMonitorWindow(t)
	s0 := p2RemoteMonitorSession(1)
	s1 := p2RemoteMonitorSession(2)
	s0.monitor.on = true
	d.app.ssh.sessions = []*sshSession{s0, s1}
	d.app.ssh.active = 0
	d.syncSSHRemoteMonitors()
	created := factory.list()
	if len(created) != 1 || created[0].sessionID != 1 {
		t.Fatalf("initial monitor session = %v", created)
	}
	first := created[0]
	_, _, ctx0, _, done0 := first.snapshot()

	// 切换到会话 1：会话 0 的监控必须停止、取消并清理。
	d.dispatch(act("ssh-sess", "", 1))
	if s0.monitor.run != nil || s0.monitor.hasMetrics {
		t.Fatal("inactive session kept its monitor running")
	}
	if ctx0.Err() == nil {
		t.Fatal("switching session did not cancel old monitor context")
	}
	p2WaitMonitorDone(t, done0)
	if _, stops, _, _, _ := first.snapshot(); stops == 0 {
		t.Fatal("switching session did not call Stop")
	}
	if len(factory.list()) != 1 {
		t.Fatal("inactive session must not start a new monitor")
	}

	// 会话 1 开启监控，再切回会话 0：会话 1 停止，会话 0 重新启动。
	d.toggleSSHRemoteMonitor()
	created = factory.list()
	if len(created) != 2 || created[1].sessionID != 2 {
		t.Fatalf("session 1 monitor not started: %v", created)
	}
	second := created[1]
	_, _, ctx1, _, done1 := second.snapshot()
	d.dispatch(act("ssh-sess", "", 0))
	if ctx1.Err() == nil {
		t.Fatal("switching away from session 1 did not cancel its monitor")
	}
	p2WaitMonitorDone(t, done1)
	created = factory.list()
	if len(created) != 3 || created[2].sessionID != 1 {
		t.Fatalf("session 0 monitor not restarted: %v", created)
	}
	third := created[2]
	_, _, ctx2, _, done2 := third.snapshot()

	// 关闭活动会话：停止并取消，不能留下 goroutine。
	d.closeSSHSession(0)
	if ctx2.Err() == nil {
		t.Fatal("closing session did not cancel monitor context")
	}
	p2WaitMonitorDone(t, done2)
	if _, stops, _, _, _ := third.snapshot(); stops == 0 {
		t.Fatal("closing session did not call Stop")
	}
	if s0.monitor.run != nil {
		t.Fatal("closed session retained monitor run")
	}
}

func TestSSHP2RemoteMonitorModuleAndOverlayStopRestart(t *testing.T) {
	factory := &p2RemoteMonitorFactory{}
	factory.install(t)
	d := p2RemoteMonitorWindow(t)
	sess := p2RemoteMonitorSession(1)
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0
	d.toggleSSHRemoteMonitor()
	created := factory.list()
	if len(created) != 1 {
		t.Fatalf("monitor starts = %d, want 1", len(created))
	}
	first := created[0]
	_, _, ctx0, _, done0 := first.snapshot()

	// 打开下载任务中心覆盖层：暂停监控。
	d.dispatch(act("taskcenter-toggle", "", 0))
	if sess.monitor.run != nil || ctx0.Err() == nil {
		t.Fatal("downloads overlay did not stop monitor")
	}
	p2WaitMonitorDone(t, done0)

	// 关闭覆盖层：恢复监控。
	d.dispatch(act("taskcenter-toggle", "", 0))
	created = factory.list()
	if len(created) != 2 || sess.monitor.run == nil {
		t.Fatalf("closing downloads overlay did not restart monitor: %v", created)
	}
	second := created[1]
	_, _, ctx1, _, done1 := second.snapshot()

	// 离开 SSH 模块：停止；返回 SSH：恢复。
	d.dispatch(act("module", "", int(moduleSQL)))
	if sess.monitor.run != nil || ctx1.Err() == nil {
		t.Fatal("leaving SSH module did not stop monitor")
	}
	p2WaitMonitorDone(t, done1)
	d.dispatch(act("module", "", int(moduleSSH)))
	created = factory.list()
	if len(created) != 3 || sess.monitor.run == nil {
		t.Fatalf("returning to SSH module did not restart monitor: %v", created)
	}
}

func TestSSHP2RemoteMonitorAutoEnableForNewSession(t *testing.T) {
	factory := &p2RemoteMonitorFactory{}
	factory.install(t)
	d := p2RemoteMonitorWindow(t)
	d.app.settings.SSHRemoteMonitor = true
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	if sess == nil {
		t.Fatal("new session not created")
	}
	if !sess.monitor.on {
		t.Fatal("SSHRemoteMonitor=true must auto-enable monitoring for a new session")
	}
	if len(factory.list()) != 0 {
		t.Fatal("monitor must wait until the new session is connected")
	}
	sess.status = sshConnected
	d.syncSSHRemoteMonitors()
	if len(factory.list()) != 1 || sess.monitor.run == nil {
		t.Fatalf("connected auto-enabled session did not start monitor: %v", factory.list())
	}
}

func TestSSHP2RemoteMonitorStripShrinksTerminal(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		d := nightPaintWindow()
		d.dpi = dpi
		d.app.module = moduleSSH
		d.app.settings = defaultSettings()
		d.sshLive = &sshLive{}
		sess := p2RemoteMonitorSession(1)
		d.app.ssh.sessions = []*sshSession{sess}
		d.app.ssh.active = 0
		d.layout.workArea = v5WorkArea(d.px(1200), d.px(800))
		t.Cleanup(func() { p17ReleaseWindowGDI(d) })
		t.Cleanup(d.releaseSSHPreferenceFont)
		t.Cleanup(d.stopAllSSHRemoteMonitors)

		term := d.sshTerminalBody(d.layout.workArea)
		if off := d.sshTerminalContentRect(term, sess); off != term {
			t.Fatalf("dpi=%d monitor off changed terminal rect: %+v", dpi, off)
		}
		sess.monitor.on = true
		strip := d.sshRemoteMonitorStripRect(term, sess)
		wantH := d.px(SSHRemoteMonitorStripHeight)
		if got := strip.Bottom - strip.Top; got != wantH {
			t.Fatalf("dpi=%d strip height = %d, want %d", dpi, got, wantH)
		}
		if strip.Top != term.Top || strip.Left != term.Left || strip.Right != term.Right {
			t.Fatalf("dpi=%d strip not at top of terminal: strip=%+v term=%+v", dpi, strip, term)
		}
		content := d.sshTerminalContentRect(term, sess)
		if content.Top != term.Top+wantH {
			t.Fatalf("dpi=%d content top = %d, want %d", dpi, content.Top, term.Top+wantH)
		}
		if content.Bottom != term.Bottom {
			t.Fatalf("dpi=%d content bottom moved: %d vs %d", dpi, content.Bottom, term.Bottom)
		}
		if got := term.Bottom - content.Bottom + content.Top - term.Top; got != wantH {
			t.Fatalf("dpi=%d terminal height did not shrink by strip height: %d vs %d", dpi, got, wantH)
		}
		if panel := d.sshTerminalRectForPanel(); panel.Top != content.Top || panel.Bottom != content.Bottom {
			t.Fatalf("dpi=%d panel rect not using content rect: panel=%+v content=%+v", dpi, panel, content)
		}

		// 监控开关变化必须触发 syncSSHActivePTY 重新计算行数（正文区变矮 → 行数减少）。
		sess.monitor.on = false
		d.syncSSHActivePTY()
		rowsOff := sess.rows
		sess.monitor.on = true
		d.syncSSHActivePTY()
		rowsOn := sess.rows
		if rowsOff <= 0 || rowsOn >= rowsOff {
			t.Fatalf("dpi=%d rows off=%d on=%d, strip must shrink terminal rows", dpi, rowsOff, rowsOn)
		}
	}
}

func TestSSHP2RemoteMonitorStripPaintNoGDILeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := p2RemoteMonitorWindow(t)
	sess := p2RemoteMonitorSession(1)
	sess.monitor.on = true
	sess.monitor.hasMetrics = true
	sess.monitor.metrics = ssh.RemoteMetrics{
		CPUPercent: 91, MemUsedBytes: 95, MemTotalBytes: 100, Load1: 1.25,
		DiskUsedPercent: 93, NetRxBytesPerSec: 2048, NetTxBytesPerSec: 4096, OSKind: "linux",
	}
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0
	area := v5WorkArea(1200, 800)
	surface, _, ok := newIconBitmap(0, area.Right)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	for i := 0; i < 3; i++ {
		d.paintSSH(surface.dc, area)
	}
	before := gdiHandleCount()
	for i := 0; i < 30; i++ {
		d.paintSSH(surface.dc, area)
	}
	after := gdiHandleCount()
	if after > before+40 {
		t.Fatalf("SSH monitor strip GDI leak: before=%d after=%d", before, after)
	}
	if sess.monitor.strip.Bottom <= sess.monitor.strip.Top {
		t.Fatal("strip paint did not record its rect")
	}
}
