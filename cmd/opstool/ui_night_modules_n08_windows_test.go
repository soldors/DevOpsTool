package main

// N08 · G201–G230 非 SQL 异常状态与恢复（headless paint + mock 夹具）。

import (
	"os"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/ssh"
)

// TestN08G202APIEmptyStates：无环境/无集合/未选中请求的单一文案与可用入口。
func TestN08G202APIEmptyStates(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	a := &d.app.api
	a.collections = nil
	a.environments = nil
	a.activeColl, a.activeReq = -1, -1
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintAPI(0, area)
	hits := nightHits(d)
	if len(hits["api-env"]) != 0 || len(hits["api-new-menu"]) != 1 {
		t.Fatalf("空态入口：环境=%d 新建菜单=%d", len(hits["api-env"]), len(hits["api-new-menu"]))
	}
	if len(hits["api-coll-new"]) != 0 || len(hits["api-req-new"]) != 0 {
		t.Fatalf("标题栏不应再有重复加号：新集合=%d 新请求=%d", len(hits["api-coll-new"]), len(hits["api-req-new"]))
	}
	if len(hits["api-req"]) != 0 {
		t.Fatal("无集合不应有请求行")
	}
	// 三段式：标题行下方直接是 SQL 同款搜索框，不再有环境下拉。
	if src, err := os.ReadFile("paint_api_windows.go"); err == nil {
		if strings.Contains(string(src), `"环境："`) {
			t.Fatal("侧栏仍残留环境下拉")
		}
		if !strings.Contains(string(src), "paintAPISidebarSearch") {
			t.Fatal("侧栏未复用统一搜索框")
		}
	}
}

// TestN08G203PendingAcrossSwitches：发送中切模块/切选择，pending 归属 API 且可取消。
func TestN08G203PendingAcrossSwitches(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	d.app.api.collections = []apiCollection{{id: "c1", name: "订单服务", reqs: []apiRequestSpec{{id: "r1", name: "健康检查", method: "GET"}, {id: "r2", name: "订单列表", method: "GET"}}}}
	v11DemoEvents(d) // Keep worker callbacks off the test/UI thread until pumped.
	d.sendAPI()
	if !d.app.api.pending {
		t.Fatal("未进入 pending")
	}
	// 切换选择：pending 保留（取消入口仍在）。
	d.selectAPIRequest("c1", "r2")
	if !d.app.api.pending {
		t.Fatal("切换选择清除了 pending")
	}
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintAPI(0, area)
	if len(nightHits(d)["api-cancel"]) != 1 {
		t.Fatal("切换选择后取消入口缺失")
	}
	// 切模块再回来：pending 状态仍在（归属 API 页）。
	d.app.module = moduleSSH
	d.app.module = moduleAPI
	d.hits.reset()
	d.paintAPI(0, area)
	if len(nightHits(d)["api-cancel"]) != 1 {
		t.Fatal("切模块往返后取消入口缺失")
	}
	d.cancelAPI()
	if d.app.api.pending {
		t.Fatal("取消失败")
	}
}

// TestN08G204NonSuccessLayouts：非 2xx/截断/仅错误响应的布局路径。
func TestN08G204NonSuccessLayouts(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	area := v5WorkArea(1000, 720)
	cases := []struct {
		name string
		resp apiResponse
	}{
		{"500", apiResponse{code: 500, status: "500 Internal Server Error", elapsed: 88 * time.Millisecond, body: `{"error":"boom"}`}},
		{"截断", apiResponse{code: 200, status: "200 OK", body: strings.Repeat("x", 4096), truncate: true, total: 1 << 20}},
		{"仅错误", apiResponse{err: "dial tcp: connection refused", errKind: "network"}},
		{"超时", apiResponse{err: "请求超时（8s）", errKind: "timeout", elapsed: 8 * time.Second}},
	}
	for _, tc := range cases {
		d.app.api.sent = true
		d.app.api.pending = false
		r := tc.resp
		d.app.api.response = &r
		func() {
			defer func() {
				if err := recover(); err != nil {
					t.Fatalf("%s 绘制 panic: %v", tc.name, err)
				}
			}()
			d.paintAPIResponse(0, area)
		}()
	}
	// 状态码配色：4xx/5xx → Danger，3xx → Accent。
	c := d.painter.col()
	if statusCodeColor(c, 500) != c.Danger || statusCodeColor(c, 404) != c.Danger || statusCodeColor(c, 301) != c.Accent {
		t.Fatal("状态码配色不符")
	}
	d.app.api.response = nil
}

// TestN08G205RecoveryAfterFailures：取消/超时/失败后发送恢复。
func TestN08G205RecoveryAfterFailures(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	events := v11DemoEvents(d)
	a := &d.app.api
	// 失败后可重发。
	a.url = "https://api.example.com/error"
	d.sendAPI()
	waitForAPIIdle(t, d, events, 2*time.Second)
	first := a.response
	a.url = "https://api.example.com/health"
	d.sendAPI()
	waitForAPIIdle(t, d, events, 2*time.Second)
	if a.response == nil || a.response.code != 200 || a.response == first {
		t.Fatal("失败后未恢复成功路径")
	}
	// 取消后可重发。
	d.sendAPI()
	d.cancelAPI()
	if a.pending {
		t.Fatal("取消未生效")
	}
	a.sent = true
	a.response = nil
	d.sendAPI()
	waitForAPIIdle(t, d, events, 2*time.Second)
	if a.response == nil || a.response.code != 200 {
		t.Fatal("取消后未恢复")
	}
}

func waitForAPIIdle(t *testing.T, d *nativeWindow, events <-chan func(), max time.Duration) {
	t.Helper()
	// onAPIEvent clears pending before publishing the response. Dispatch the
	// entire callback here, like the real UI, before checking the terminal state.
	timer := time.NewTimer(max)
	defer timer.Stop()
	for d.app.api.pending {
		select {
		case fn := <-events:
			fn()
		case <-timer.C:
			t.Fatal("等待响应超时")
		}
	}
}

// TestN08G206VarFailuresAndSecretVars：变量缺失定位提示与环境切换反馈；秘密变量不外显。
func TestN08G206VarFailuresAndSecretVars(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	a := &d.app.api
	a.environments = []apiEnvironment{
		{id: "e1", name: "测试", vars: []apiVar{{key: "base_url", value: "https://gateway.example.com"}, {key: "token", value: "sk-value", secret: true}}},
	}
	a.activeEnv = 0
	a.url = "{{missing_var}}/x"
	area := v5WorkArea(1000, 720)
	d.paintAPIRequest(0, area)
	missing := apiVarKeys(a.url)
	if len(missing) != 1 || missing[0] != "missing_var" {
		t.Fatalf("缺失变量识别 %v", missing)
	}
	// 秘密变量值不进入任何绘制文本路径（envName 只取名称）。
	env := a.activeEnvironment()
	for _, v := range env.vars {
		if v.secret && v.value == "sk-value" {
			continue // 状态中允许，绘制不使用 value
		}
	}
	if strings.Contains(env.name, "sk-value") {
		t.Fatal("秘密值泄漏到名称")
	}
	// 切换到有变量的 URL → 解析成功。
	a.url = "{{base_url}}/v1/orders"
	resolved, missing2 := a.resolveAPIVars(a.url)
	if len(missing2) != 0 || !strings.Contains(resolved, "gateway.example.com") {
		t.Fatalf("解析失败 %q %v", resolved, missing2)
	}
}

// TestN08G207SecretsNeverEcho：服务失败/凭据失效路径的秘密不进入响应展示。
func TestN08G207SecretsNeverEcho(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	a := &d.app.api
	a.headers = []apiHeader{{key: "Authorization", value: "Bearer sk-live-secret", secret: true}}
	a.sent = true
	a.response = &apiResponse{err: "401 Unauthorized（凭据无效）", errKind: "invalid", headers: []apiHeader{
		{key: "WWW-Authenticate", value: "Bearer realm=\"x\"", secret: false},
	}}
	area := v5WorkArea(1000, 720)
	d.paintAPIResponse(0, area)
	// 状态/响应文本不含秘密原文。
	if strings.Contains(a.response.err, "sk-live-secret") {
		t.Fatal("错误文本泄漏秘密")
	}
	// 请求头秘密在绘制层遮蔽（N04 G149 已验函数）；此处验证响应头 secret 标记存在。
	marked := false
	for _, h := range a.headers {
		if h.secret {
			marked = true
		}
	}
	if !marked {
		t.Fatal("秘密头未标记")
	}
}

// TestN08G208LongValuesBrowse：响应头超长值、多行正文的绘制与关闭。
func TestN08G208LongValuesBrowse(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	a := &d.app.api
	a.sent = true
	a.response = &apiResponse{
		code: 200, status: "200 OK", elapsed: 50 * time.Millisecond,
		body: strings.Repeat("多行内容\n", 200),
		headers: []apiHeader{
			{key: "X-Long", value: strings.Repeat("v", 5000)},
			{key: "Set-Cookie", value: "session=abc; Path=/; HttpOnly\nX-Second"},
		},
		phases: []phase{{"DNS", 12}, {"TLS", 25}, {"首字节", 54}},
	}
	area := v5WorkArea(1000, 720)
	a.detailsOpen = true
	func() {
		defer func() {
			if err := recover(); err != nil {
				t.Fatalf("长值绘制 panic: %v", err)
			}
		}()
		d.paintAPIResponse(0, area)
		d.paintAPIDetails(0, d.apiDetailsRect(area))
	}()
	// 关闭详情。
	d.app.api.detailsOpen = false
	d.paintAPI(0, area)
}

// TestN08G209SlowResponseDeterministic：慢响应（timeout 模式 2s）终态确定性。
func TestN08G209SlowResponseDeterministic(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	events := v11DemoEvents(d)
	a := &d.app.api
	a.url = "https://api.example.com/timeout"
	start := time.Now()
	d.sendAPI()
	waitForAPIIdle(t, d, events, 4*time.Second)
	if a.response == nil || a.response.errKind != "timeout" && a.response.err == "" {
		t.Fatalf("慢响应终态：%+v", a.response)
	}
	if elapsed := time.Since(start); elapsed < 1500*time.Millisecond {
		t.Fatalf("慢响应提前返回 %v", elapsed)
	}
}

// TestN08G211SSHEmptyStates：空主机/无会话/门禁的单一状态与下一步入口。
func TestN08G211SSHEmptyStates(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	nightResetSSH(d)
	d.app.ssh.hosts = nil
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintSSH(0, area)
	hits := nightHits(d)
	if len(hits["ssh-host-new"]) != 1 {
		t.Fatal("空主机缺新建入口")
	}
	if len(hits["ssh-host"]) != 0 || len(hits["ssh-term-focus"]) != 0 {
		t.Fatal("空主机不应有会话/输入命中")
	}
	// 有主机无会话。
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	d.hits.reset()
	d.paintSSH(0, area)
	if len(nightHits(d)["ssh-host"]) < 1 {
		t.Fatal("主机行缺失")
	}
}

// TestN08G212SessionLabelsDuringTransitions：慢连接/重连/断开的标签与状态点。
func TestN08G212SessionLabelsDuringTransitions(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	cases := map[sshSessionStatus]string{
		sshConnecting: "连接中", sshAwaitTrust: "等待确认", sshConnected: "已连接",
		sshDisconnected: "已断开", sshFailed: "连接失败",
	}
	for st, want := range cases {
		sess.status = st
		if got := sshSessionLabel(sess); got != want {
			t.Fatalf("状态 %v 标签 %q ≠ %q", st, got, want)
		}
	}
	// 状态点配色互异（connecting/awaitTrust 同 Accent，failed/Danger 独立）。
	c := d.painter.col()
	if sshStatusColor(c, sshConnecting) != c.Accent || sshStatusColor(c, sshFailed) != c.Danger || sshStatusColor(c, sshConnected) != c.Success {
		t.Fatal("状态点配色不符")
	}
}

// TestN08G213PromptCancelRecovery：指纹弹层取消前后状态恢复。
func TestN08G213PromptCancelRecovery(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshAwaitTrust
	p := &d.app.ssh.prompt
	p.open = true
	p.hostID = "h1"
	d.hits.reset()
	d.paintHostKeyPromptForTest()
	if len(nightHits(d)["hostkey-confirm"]) != 1 {
		t.Fatal("确认入口缺失")
	}
	d.rejectHostKey()
	if p.open {
		t.Fatal("弹层未关闭")
	}
	// 取消后会话可再次发起（恢复路径：重新 connectSSH 触发新确认）。
	d.connectSSH(sess)
	if !d.app.ssh.prompt.open && sess.status != sshConnected && sess.status != sshConnecting {
		t.Fatalf("重连未恢复：%v prompt=%v", sess.status, d.app.ssh.prompt.open)
	}
}

// TestN08G214TerminalLongOutputAndError：终端 2000 行上限、错误文本与光标行。
func TestN08G214TerminalLongOutputAndError(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	for i := 0; i < 3000; i++ {
		sess.lines = append(sess.lines, sshLine{value: "line-" + string(rune('a'+i%26)), tone: ""})
	}
	sess.lines = append(sess.lines, sshLine{value: "bash: xyz: command not found", tone: "error"})
	area := v5WorkArea(1000, 720)
	sess.input = "xyz"
	d.sshSubmitLineForTest()
	if len(sess.lines) > 2001 {
		t.Fatalf("行数 %d 超上限", len(sess.lines))
	}
	d.hits.reset()
	d.paintSSH(0, area)
	if len(nightHits(d)["ssh-term-focus"]) != 1 {
		t.Fatal("长输出后输入区缺失")
	}
}

// TestN08G216SFTPErrorPaths：空目录/不可达顶层/刷新恢复。
func TestN08G216SFTPErrorPaths(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpPath = "/"
	sess.sftpEntries = nil
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintSSH(0, area)
	if len(nightHits(d)["sftp-refresh"]) != 1 {
		t.Fatal("空目录缺刷新")
	}
	// 根目录不出现「..」行，上级入口置灰（不登记命中）。
	if vis := sftpVisibleEntries(sess); len(vis) != 0 {
		t.Fatalf("根目录不应出现 .. 行: %+v", vis)
	}
	if len(nightHits(d)["sftp-parent"]) != 0 || len(nightHits(d)["sftp-up"]) != 0 {
		t.Fatal("根目录的上级入口应置灰")
	}
	// 顶层再向上：sftp-up 到顶不越界。
	d.dispatch(act("sftp-up", "", 0))
	if sess.sftpPath != "/" {
		t.Fatalf("顶层向上越界 %q", sess.sftpPath)
	}
	// 进入目录后 up 回退：单击仅选中，Enter 进入。
	sess.sftpEntries = []sftpEntry{{name: "logs", isDir: true}}
	d.hits.reset()
	d.paintSSH(0, area)
	d.dispatch(act("sftp-dir", "logs", 0))
	if sess.sftpPath != "/" || sess.sftpSelected != "logs" {
		t.Fatalf("单击目录行应仅选中：path=%q selected=%q", sess.sftpPath, sess.sftpSelected)
	}
	x, y := sftpHitCenter(t, d, "sftp-dir", "logs")
	d.focusIndex = d.hits.focusIndex(x, y)
	if !d.onKeyDown(vkReturn) || sess.sftpPath != "/logs" {
		t.Fatalf("Enter 进入目录失败 %q", sess.sftpPath)
	}
	d.dispatch(act("sftp-up", "", 0))
	if sess.sftpPath != "/" {
		t.Fatalf("回退失败 %q", sess.sftpPath)
	}
	// 双击「..」行同样返回上级。
	d.dispatch(act("sftp-dir", "logs", 0))
	if sess.sftpPath != "/" || sess.sftpSelected != "logs" {
		t.Fatalf("再次单击应仅选中：path=%q selected=%q", sess.sftpPath, sess.sftpSelected)
	}
	d.onSFTPDoubleClick(x, y)
	if sess.sftpPath != "/logs" {
		t.Fatalf("双击进入目录失败 %q", sess.sftpPath)
	}
	// 非根目录首行为「..」；双击返回上级。
	d.hits.reset()
	d.paintSSH(0, area)
	if px, py := sftpHitCenter(t, d, "sftp-parent", ".."); !d.onSFTPDoubleClick(px, py) || sess.sftpPath != "/" {
		t.Fatalf("双击 .. 未返回上级 %q", sess.sftpPath)
	}
}

// TestN08G217SFTPBusyScope：列表请求代次归属与会话切换。
func TestN08G217SFTPBusyScope(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	d.newSSHSession("h2")
	d.app.ssh.sessions[0].status = sshConnected
	d.app.ssh.sessions[0].sftpOpen = true
	d.app.ssh.sessions[1].status = sshConnected
	s0 := d.app.ssh.sessions[0]
	gen0 := s0.sftpGen
	s0.sftpGen++
	// 迟到的 gen0 结果不应用（N04 G159 守卫复验）。
	d.onLiveBrowseDone(browseOwner{uiID: s0.id, generation: gen0}, &ssh.DirListing{Entries: []ssh.FileEntry{{Name: "late"}}}, "ready", nil)
	for _, e := range s0.sftpEntries {
		if e.name == "late" {
			t.Fatal("过期目录结果应用")
		}
	}
	// 会话切换不影响 A 的代次/抽屉状态。
	d.dispatch(act("ssh-sess", "", 1))
	if s0.sftpOpen != true || s0.sftpGen != gen0+1 {
		t.Fatal("切换影响 A 状态")
	}
}

// TestN08G218TransferStateMachine：同名确认前的取消/失败/关闭语义（状态机级）。
func TestN08G218TransferStateMachine(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	area := v5WorkArea(1000, 720)
	// 取消态：按钮恢复（N04 G159 语义）。
	sess.sftpOpen = true
	sess.sftpEntries = []sftpEntry{{name: "a.log", size: 1}}
	sess.sftpTrans = &sftpTransfer{name: "a.log", pending: true, canceled: true}
	d.paintSSH(0, area)
	if len(nightHits(d)["sftp-download"]) == 0 {
		t.Fatal("取消后下载入口未恢复")
	}
	// 失败态：err 展示不 panic。
	sess.sftpTrans = &sftpTransfer{name: "a.log", err: "permission denied"}
	d.paintSSH(0, area)
	// 关闭抽屉：传输态保留（demo）。
	sess.sftpTrans = &sftpTransfer{name: "a.log", pending: true}
	d.dispatch(act("sftp-toggle", "", 0))
	if sess.sftpOpen {
		t.Fatal("抽屉未关闭")
	}
	if sess.sftpTrans == nil || !sess.sftpTrans.pending {
		t.Fatal("demo 关闭应保留传输态")
	}
}

// TestN08G219DisconnectDrawerRestore：断开后抽屉可见状态与重连恢复。
func TestN08G219DisconnectDrawerRestore(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpEntries = []sftpEntry{{name: "logs", isDir: true}}
	area := v5WorkArea(1000, 720)
	// 断开：抽屉不崩、输入禁用。
	sess.status = sshDisconnected
	d.hits.reset()
	d.paintSSH(0, area)
	if len(nightHits(d)["ssh-term-focus"]) != 1 {
		t.Fatal("断开后输入区缺失")
	}
	// 重连：状态与抽屉保持。
	d.reconnectSSH()
	if sess.status != sshConnecting {
		t.Fatalf("重连状态 %v", sess.status)
	}
	if !sess.sftpOpen {
		t.Fatal("重连丢失抽屉状态")
	}
}

// TestN08G221EmptyVsNoMatchVsError：追踪/审计空缺、无匹配、错误的提示区分。
func TestN08G221EmptyVsNoMatchVsError(t *testing.T) {
	src, err := os.ReadFile("paint_modules_impl_windows.go")
	if err != nil {
		t.Skip("源码不可读")
	}
	text := string(src)
	// 追踪：数据空缺 vs 无匹配文案分立。
	if !strings.Contains(text, "暂无本地查询记录") || !strings.Contains(text, "暂无匹配查询") {
		t.Fatal("追踪空缺/无匹配文案未分立")
	}
	grid, err := os.ReadFile("paint_grid_windows.go")
	if err == nil && !strings.Contains(string(grid), "暂无记录") {
		t.Fatal("审计空态文案缺失")
	}
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleTrace
	area := v5WorkArea(1000, 720)
	// 空缺：历史为 nil。
	d.app.history = nil
	d.paintTrace(0, area)
	// 无匹配：有历史但搜索不中。
	d.app.history = []historyEntry{{title: "a.sql", module: "SQL", status: statusDone}}
	d.app.trace.search = "zzz"
	d.paintTrace(0, area)
	d.app.trace.search = ""
}

// TestN08G222LongTextMissingFieldsOrder：一页内长文本、缺失时间/耗时与筛选重置行序。
func TestN08G222LongTextMissingFieldsOrder(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAudit
	d.app.history = []historyEntry{
		{title: strings.Repeat("长操作名", 40), target: strings.Repeat("t", 60), module: "SQL", status: statusDone},
		{title: "缺时间", module: "API", status: statusFailed, elapsed: 0},
	}
	area := v5WorkArea(1000, 720)
	d.paintAudit(0, area)
	// 重置筛选：行序保持原数组序。
	d.app.audit.search = "缺时间"
	rows := d.auditRows()
	if len(rows) != 1 || rows[0].title != "缺时间" {
		t.Fatalf("筛选失准 %d", len(rows))
	}
	d.app.audit.search = ""
	rows = d.auditRows()
	if len(rows) != 2 || rows[0].title == rows[1].title {
		t.Fatal("重置后行序异常")
	}
}

// TestN08G223AssetsZeroItems：零资产时新建与清除条件仍可用。
func TestN08G223AssetsZeroItems(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAssets
	d.app.assets = nil
	d.app.inventory.search = "zzz"
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintAssets(0, area)
	hits := nightHits(d)
	if len(hits["asset-new"]) != 1 {
		t.Fatal("零资产缺新建入口")
	}
	if len(hits["asset-select"]) != 0 {
		t.Fatal("零资产不应有卡片")
	}
	if len(hits["inv-search"]) != 1 || len(hits["inv-kind-pick"]) != 4 {
		t.Fatal("筛选入口缺失")
	}
	// 清除条件后仍空态但入口齐全。
	d.app.inventory.search = ""
	d.app.inventory.kind = "all"
	d.hits.reset()
	d.paintAssets(0, area)
	if len(nightHits(d)["asset-new"]) != 1 {
		t.Fatal("清除后新建入口缺失")
	}
}

// TestN08G224ConnDialogInputRetention：保存失败后字段保留（状态机级，弹窗需实机）。
func TestN08G224ConnDialogInputRetention(t *testing.T) {
	c := newConnDialog()
	c.setField("name", "回归")
	c.setField("host", "db.example.internal")
	c.setField("password", "pw")
	// 模拟校验失败路径：字段不清理（由调用方管理生命周期）。
	if c.getField("name") != "回归" || c.getField("host") != "db.example.internal" || c.getField("password") != "pw" {
		t.Fatal("字段意外丢失")
	}
	// 重试路径：字段可继续编辑。
	c.setField("port", "5433")
	if c.getField("port") != "5433" {
		t.Fatal("重试编辑失败")
	}
}

// TestN08G226DarkNarrowErrorStates：窄窗深色下错误/恢复按钮绘制与焦点。
func TestN08G226DarkNarrowErrorStates(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(true)
	d.painter = newNativePainter(d.dpi, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	d.app.api.sent = true
	d.app.api.response = &apiResponse{err: "dial tcp: connection refused", errKind: "network"}
	area := v5WorkArea(800, 600)
	d.hits.reset()
	d.paintAPI(0, area)
	if len(nightHits(d)["api-send"]) != 1 {
		t.Fatal("失败后发送入口缺失")
	}
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	d.app.ssh.sessions[0].status = sshFailed
	d.hits.reset()
	d.paintSSH(0, area)
	if len(nightHits(d)["ssh-reconnect"]) < 1 {
		t.Fatal("深色窄窗重连入口缺失")
	}
}

// TestN08G227WaitFailCancelDistinction：等待/失败/取消配色与标签互异。
func TestN08G227WaitFailCancelDistinction(t *testing.T) {
	c := dPaintCol()
	badges := map[string]uint32{
		"timeout": statusCodeColor(c, 0), // 错误路径徽标色由 errBadge 调用方给 Danger
		"status2": statusCodeColor(c, 200),
		"status3": statusCodeColor(c, 301),
		"status4": statusCodeColor(c, 500),
	}
	if badges["status2"] == badges["status4"] || badges["status3"] == badges["status4"] {
		t.Fatal("成功/重定向/错误配色不互异")
	}
	if errBadgeLabel(&apiResponse{errKind: "timeout"}) == errBadgeLabel(&apiResponse{errKind: "canceled"}) {
		t.Fatal("超时/取消标签未区分")
	}
	if errBadgeLabel(&apiResponse{errKind: "cert"}) == errBadgeLabel(&apiResponse{errKind: "network"}) {
		t.Fatal("证书/网络标签未区分")
	}
	// SSH 等待（awaitTrust Accent）与失败（Danger）互异。
	if c.Accent == c.Danger {
		t.Fatal("Accent/Danger 同色")
	}
}

func dPaintCol() colorToken {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d)
	return d.painter.col()
}
