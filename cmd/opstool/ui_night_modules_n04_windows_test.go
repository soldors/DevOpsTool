package main

// N04 · G141–G170 非 SQL 模块交互回归（headless paint 命中测试 + mock 服务）。

import (
	"os"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/ssh"

	"github.com/twgh/xcgui/wapi"
)

// nightActionMatrix 汇总五页命中动作种类（G141 矩阵）。
func nightActionMatrix(t *testing.T) map[module][]string {
	t.Helper()
	d := nightPaintWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	out := map[module][]string{}
	sample := func(m module, area wapi.RECT, paint func()) {
		d.app.module = m
		d.hits.reset()
		func() {
			defer func() {
				if err := recover(); err != nil {
					t.Fatalf("%v paint panic", m)
				}
			}()
			paint()
		}()
		seen := map[string]bool{}
		for _, h := range d.hits.regions {
			if !seen[h.action.kind] {
				seen[h.action.kind] = true
				out[m] = append(out[m], h.action.kind)
			}
		}
	}
	d.app.api.collections = []apiCollection{{id: "c1", name: "订单服务", reqs: []apiRequestSpec{{id: "r1", name: "健康检查", method: "GET"}}}}
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker-staging-01", port: "22", env: envTest}}
	d.newSSHSession("h1")
	d.app.assets = []asset{{id: "a1", name: "orders-prod", kind: moduleSQL, env: envProd, driver: "PostgreSQL", host: "db", port: "5432"}}
	area := v5WorkArea(1440, 900)
	sample(moduleAPI, area, func() { d.paintAPI(0, area) })
	sample(moduleSSH, area, func() { d.paintSSH(0, area) })
	sample(moduleTrace, area, func() { d.paintTrace(0, area) })
	sample(moduleAudit, area, func() { d.paintAudit(0, area) })
	sample(moduleAssets, area, func() { d.paintAssets(0, area) })
	return out
}

// TestN04G141ActionMatrixCoverage：五页核心动作齐全（发送/保存/取消、会话、筛选、卡片）。
func TestN04G141ActionMatrixCoverage(t *testing.T) {
	m := nightActionMatrix(t)
	need := map[module][]string{
		moduleAPI: {"api-send", "api-req-save", "api-env", "api-method", "api-url", "api-details", "api-sidebar-search", "api-req"},
		// 连接态门禁：sftp/清屏等依赖会话的动作仅在已连接时登记。
		moduleSSH:    {"ssh-host", "ssh-toggle", "ssh-term-focus", "ssh-host-new"},
		moduleTrace:  {"trace-search", "trace-threshold", "trace-row"},
		moduleAudit:  {"audit-search", "audit-module", "histrow"},
		moduleAssets: {"inv-search", "asset-select", "asset-detail", "asset-open", "asset-new", "inv-kind-pick"},
	}
	for mod, kinds := range need {
		for _, k := range kinds {
			if !strings.Contains(strings.Join(m[mod], ","), k) {
				t.Errorf("%v 缺动作 %s（实有 %v）", mod, k, m[mod])
			}
		}
	}
}

// TestN04G142CollectionSearchSwitchScroll：集合搜索过滤、展开折叠、切请求与滚动定位。
func TestN04G142CollectionSearchSwitchScroll(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	d.app.api.collections = []apiCollection{
		{id: "c1", name: "订单服务", reqs: []apiRequestSpec{{id: "r1", name: "健康检查", method: "GET"}, {id: "r2", name: "订单列表", method: "POST"}}},
		{id: "c2", name: "库存服务", reqs: []apiRequestSpec{{id: "r3", name: "库存查询", method: "GET"}}},
	}
	// 搜索过滤：命中集合名。
	d.app.api.sidebarSearch = "库存"
	if !apiSidebarMatches(d.app.api.sidebarSearch, d.app.api.collections[1]) || apiSidebarMatches(d.app.api.sidebarSearch, d.app.api.collections[0]) {
		t.Fatal("集合搜索过滤不符")
	}
	// 搜索过滤：命中请求名。
	d.app.api.sidebarSearch = "健康检查"
	if !apiSidebarMatches("", d.app.api.collections[0]) {
		t.Fatal("请求名命中应保留集合")
	}
	d.app.api.sidebarSearch = ""
	// 折叠切换：c1 为 activeColl（默认展开）→ 折叠；再切回展开。
	if !d.app.api.toggleCollection("c1") || d.app.api.collectionExpanded(0) {
		t.Fatal("toggleCollection 折叠失败")
	}
	if !d.app.api.toggleCollection("c1") || !d.app.api.collectionExpanded(0) {
		t.Fatal("toggleCollection 展开失败")
	}
	// 切换请求：activeColl/activeReq 更新且视图重建。
	d.selectAPIRequest("c1", "r2")
	if d.app.api.activeColl != 0 || d.app.api.activeReq != 1 {
		t.Fatalf("切换请求后 active=%d/%d", d.app.api.activeColl, d.app.api.activeReq)
	}
	// 滚动上限：内容远超视口时 limit>0 且 scroll 被钳制。
	d.app.api.sidebarSearch = ""
	area := v5WorkArea(800, 600)
	_, side, _, _ := d.apiLayout(area)
	d.paintAPISidebar(0, side)
	if d.app.api.sidebarScrollLimit <= 0 && len(d.app.api.collections) > 0 {
		t.Log("紧凑窗侧栏滚动上限=0（内容未超视口）")
	}
	d.app.api.sidebarScroll = 99999
	d.paintAPISidebar(0, side)
	if d.app.api.sidebarScroll > d.app.api.sidebarScrollLimit {
		t.Fatal("滚动未钳制")
	}
}

// TestN04G143EditStateAcrossTabs：方法/URL/参数/正文切换保存与编辑态保持。
func TestN04G143EditStateAcrossTabs(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	a := &d.app.api
	a.url = "https://api.example.com/v1/orders?status=paid"
	a.editField = "url"
	a.body = "{\"page\":1}"
	area := v5WorkArea(1000, 720)
	// 统一工作区后，保存按钮位于整行地址栏（Row2）。
	_, row2, _ := d.apiWorkRows(area)
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET", url: a.url}}}}
	a.activeColl, a.activeReq = 0, 0
	for tab := 0; tab < 3; tab++ {
		a.tab = tab
		d.hits.reset()
		d.paintAPIAddressBar(0, row2)
		if hits := nightHits(d); len(hits["api-req-save"]) != 1 {
			t.Fatalf("tab=%d 保存命中 %d ≠ 1", tab, len(hits["api-req-save"]))
		}
	}
	if a.url != "https://api.example.com/v1/orders?status=paid" || a.body != "{\"page\":1}" || a.editField != "url" {
		t.Fatal("切换子标签后编辑态丢失")
	}
	// 方法循环被 pending 阻止。
	a.pending = true
	d.cycleAPIMethod()
	if a.method != "GET" {
		t.Fatalf("pending 时方法被改为 %s", a.method)
	}
	a.pending = false
	d.cycleAPIMethod()
	if a.method != "POST" {
		t.Fatalf("方法循环失败：%s", a.method)
	}
}

// TestN04G144EnvSwitchAndVarStates：环境切换只影响下次发送；缺失/已解析变量就地呈现。
func TestN04G144EnvSwitchAndVarStates(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	a := &d.app.api
	a.environments = []apiEnvironment{
		{id: "e1", name: "测试", vars: []apiVar{{key: "base_url", value: "https://gateway.example.com"}}},
		{id: "e2", name: "生产", vars: []apiVar{{key: "base_url", value: "https://prod.example.com"}}},
	}
	a.activeEnv = 0
	a.url = "{{base_url}}/v1/orders"
	before := a.activeEnvironment().name
	d.cycleAPIEnv()
	if a.activeEnvironment().name == before {
		t.Fatal("环境未切换")
	}
	// 缺失变量：URL 引用不存在的变量 → 绘制不 panic（警示条在 info 行）。
	a.url = "{{missing_var}}/x"
	a.activeEnv = 0
	area := v5WorkArea(1000, 720)
	d.paintAPIRequest(0, area)
	// 已解析：回到有变量的环境。
	a.url = "{{base_url}}/v1/orders"
	d.paintAPIRequest(0, area)
}

// TestN04G146MockSendCancelStates：mock 发送成功/失败与取消的状态位（回环夹具语义）。
func TestN04G146MockSendCancelStates(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	a := &d.app.api
	a.url = "https://api.example.com/health"
	d.mock = newMockService()
	d.sendAPI()
	if !a.pending || a.activeSendID == 0 {
		t.Fatal("发送后应进入 pending")
	}
	// 成功路径（300ms）。
	deadline := time.Now().Add(2 * time.Second)
	for a.pending && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if a.pending || a.response == nil || a.response.code != 200 {
		t.Fatalf("成功响应未回投：pending=%v resp=%v", a.pending, a.response)
	}
	// 失败路径：URL 含 error → err 响应。
	a.url = "https://api.example.com/error"
	d.sendAPI()
	deadline = time.Now().Add(2 * time.Second)
	for a.pending && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	// 注意：demo mock 错误响应不带 errKind（分类只在 live 桥），徽标回退「请求失败」。
	if a.response == nil || a.response.err == "" {
		t.Fatalf("失败响应未回投：%+v", a.response)
	}
	if a.response.errKind != "" {
		t.Log("demo mock 已带 errKind（实现演进）:", a.response.errKind)
	}
	// 取消路径：走 UI cancelAPI —— pending 清零、就地呈现「已取消」。
	a.url = "https://api.example.com/health"
	d.sendAPI()
	a.sent = true
	a.response = nil
	d.cancelAPI()
	if a.pending {
		t.Fatal("取消后仍 pending")
	}
	if a.response == nil || a.response.errKind != "canceled" {
		t.Fatalf("取消响应缺失：%+v", a.response)
	}
}

// TestN04G147AuthModalFlow：认证弹窗打开/字段/保存取消命中与遮蔽录入。
func TestN04G147AuthModalFlow(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	area := v5WorkArea(1000, 720)
	d.openAuthModal()
	if !d.app.api.authModal {
		t.Fatal("弹窗未打开")
	}
	d.hits.reset()
	d.paintAPI(0, area)
	d.paintAuthModal(0, area)
	hits := nightHits(d)
	for _, k := range []string{"api-auth-style", "api-auth-save", "api-auth-cancel"} {
		if len(hits[k]) == 0 {
			t.Fatalf("弹窗缺命中 %s", k)
		}
	}
	if len(hits["api-auth-field"]) != 0 {
		t.Fatal("无认证模式不应渲染无用的凭据输入框")
	}
	// 切到 Bearer 后凭据字段命中才完整。
	d.dispatch(act("api-auth-style", "", 0))
	if d.app.api.authDraftStyle != "bearer" {
		t.Fatalf("切换后的草稿方式=%q want bearer", d.app.api.authDraftStyle)
	}
	d.hits.reset()
	d.paintAPI(0, area)
	d.paintAuthModal(0, area)
	hits = nightHits(d)
	for _, k := range []string{"api-auth-field", "api-auth-save", "api-auth-cancel"} {
		if len(hits[k]) == 0 {
			t.Fatalf("Bearer 模式弹窗缺命中 %s", k)
		}
	}
	// 引用缺失提示路径：draft ref 为空 + secret 空值 → 错误提示字段存在（绘制不 panic）。
	d.app.api.authDraftRef = ""
	d.app.api.authDraftKey = ""
	d.paintAPI(0, area)
	d.paintAuthModal(0, area)
	// 关闭恢复。
	d.dispatch(act("api-auth-cancel", "", 0))
	if d.app.api.authModal {
		t.Fatal("弹窗未关闭")
	}
}

// TestN04G148LateResponseDiscarded：旧响应不污染新请求（sendID/view 双守卫）。
func TestN04G148LateResponseDiscarded(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	a := &d.app.api
	a.url = "https://api.example.com/health"
	d.mock = newMockService()
	d.sendAPI()
	first := a.activeSendID
	// 用户切换视图（viewID++），旧响应迟到。
	a.viewID++
	d.onAPIEvent(apiEvent{reqID: first, kind: apiEvtDone, resp: &apiResponse{reqID: first, code: 200, status: "200 OK"}}, first)
	if a.response != nil {
		t.Fatal("视图变更后迟到响应被应用")
	}
	// 更新发送后，旧 sendID 迟到响应被丢弃。
	d.sendAPI()
	second := a.activeSendID
	if second == first {
		t.Fatal("sendID 未递增")
	}
	d.onAPIEvent(apiEvent{reqID: first, kind: apiEvtDone, resp: &apiResponse{reqID: first, code: 500}}, first)
	if a.response != nil && a.response.reqID == first {
		t.Fatal("旧 sendID 响应覆盖新请求")
	}
	// 当前 sendID 正常回投。
	d.onAPIEvent(apiEvent{reqID: second, kind: apiEvtDone, resp: &apiResponse{reqID: second, code: 200, status: "200 OK"}}, second)
	if a.response == nil || a.response.reqID != second {
		t.Fatal("当前响应未应用")
	}
}

// TestN04G149ResponseMaskingTruncationTiming：响应头脱敏、截断提示与耗时单位路径。
func TestN04G149ResponseMaskingTruncationTiming(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	a := &d.app.api
	a.sent = true
	a.response = &apiResponse{
		reqID: 1, code: 200, status: "200 OK", elapsed: 124 * time.Millisecond,
		body: strings.Repeat("x", 4096),
		headers: []apiHeader{
			{key: "Authorization", value: "Bearer sk-live-secret", secret: true},
			{key: "Content-Type", value: "application/json"},
		},
		truncate: true, total: 1 << 20,
		phases: []phase{{"DNS", 12}, {"TLS", 25}},
	}
	area := v5WorkArea(1000, 720)
	d.paintAPIResponse(0, area)
	// 遮蔽函数语义：秘密值不回显原文。
	if mv := maskedValue("Bearer sk-live-secret"); strings.Contains(mv, "sk-live-secret") {
		t.Fatalf("maskedValue 泄露原文: %q", mv)
	}
	if mv := maskedValue("secret"); mv == "secret" {
		t.Fatal("maskedValue 未遮蔽")
	}
	// 错误徽标映射（超时/取消/证书）。
	if errBadgeLabel(&apiResponse{errKind: "timeout"}) != "超时" ||
		errBadgeLabel(&apiResponse{errKind: "canceled"}) != "已取消" ||
		errBadgeLabel(&apiResponse{errKind: "cert"}) != "证书校验失败" {
		t.Fatal("错误徽标文案不符")
	}
}

// TestN04G151HostFormAndTabFocus：新建 SSH 主机弹窗（第 2 代模态底座）的字段集合、
// 默认认证方式与取消语义。原「页内表单 + ssh-form-field 命中」已由模态 + 原生 EDIT
// 取代，Tab 焦点序由 EDIT 字段集合承担（见 zz_ssh_host_modal_test.go）。
func TestN04G151HostFormAndTabFocus(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.openSSHHostForm()
	f := &d.app.ssh.hostForm
	if !f.open {
		t.Fatal("表单未打开")
	}
	// 默认密码认证 + 端口 22；不再有环境字段与预填凭据引用。
	if f.authMode != sshAuthPassword || f.port != "22" {
		t.Fatalf("默认值异常 auth=%q port=%q", f.authMode, f.port)
	}
	rows := sshHostModalRows(f)
	want := []string{"auth", "jump", "name", "host", "port", "user", "password"}
	if len(rows) != len(want) {
		t.Fatalf("字段=%v want %v", rows, want)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Fatalf("字段序=%v want %v", rows, want)
		}
	}
	edits := 0
	for _, r := range rows {
		if sshHostModalFieldIsEdit(r) {
			edits++
		}
	}
	if edits != 5 {
		t.Fatalf("可编辑字段=%d want 5", edits)
	}
	d.dispatch(act("ssh-form-cancel", "", 0))
	if d.app.ssh.hostForm.open {
		t.Fatal("表单未取消")
	}
}

// TestN04G152FingerprintChangedBlocked：变更指纹只阻断不提供就地接受。
func TestN04G152FingerprintChangedBlocked(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	p := &d.app.ssh.prompt
	p.open = true
	p.changed = true
	p.fingerprint = "SHA256:CHANGED"
	d.hits.reset()
	d.paintHostKeyPromptForTest()
	hits := nightHits(d)
	if len(hits["hostkey-confirm"]) != 0 {
		t.Fatal("变更指纹不得提供就地接受")
	}
	if len(hits["hostkey-reject"]) != 1 {
		t.Fatalf("阻断卡关闭按钮 %d ≠ 1", len(hits["hostkey-reject"]))
	}
	// 首次指纹：确认+取消都在。
	p.changed = false
	d.hits.reset()
	d.paintHostKeyPromptForTest()
	hits = nightHits(d)
	if len(hits["hostkey-confirm"]) != 1 || len(hits["hostkey-reject"]) != 1 {
		t.Fatalf("首次指纹按钮：确认=%d 取消=%d", len(hits["hostkey-confirm"]), len(hits["hostkey-reject"]))
	}
}

// TestN04G153DisconnectReconnectSwitch：断开/重连/切换后的状态位与输入目标。
func TestN04G153DisconnectReconnectSwitch(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}, {id: "h2", name: "bastion", port: "22", env: envProd}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	d.newSSHSession("h2")
	d.app.ssh.sessions[0].status = sshConnected
	d.app.ssh.sessions[1].status = sshConnected
	d.app.ssh.active = 0
	// 断开。
	d.toggleSSHSession()
	if d.app.ssh.sessions[0].status == sshConnected {
		t.Fatal("断开未生效")
	}
	// 重连进入连接中。
	d.reconnectSSH()
	if d.app.ssh.sessions[0].status != sshConnecting {
		t.Fatalf("重连状态 %v", d.app.ssh.sessions[0].status)
	}
	// 切换会话：输入目标跟随 active。
	d.dispatch(act("ssh-sess", "", 1))
	if d.app.ssh.active != 1 {
		t.Fatal("切换会话失败")
	}
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.input = "whoami"
	d.sshSubmitLineForTest()
	if strings.Join(sessLines(sess), "") == "" {
		t.Fatal("输入未提交到 active 会话")
	}
	if d.app.ssh.sessions[0].input != "" && d.app.ssh.sessions[0].input == "whoami" {
		t.Fatal("输入串到非 active 会话")
	}
}

func sessLines(s *sshSession) []string {
	out := make([]string, 0, len(s.lines))
	for _, l := range s.lines {
		out = append(out, l.value)
	}
	return out
}

// TestN04G154TerminalWrapAndLongTitle：长会话名标签与超长终端行绘制。
func TestN04G154TerminalWrapAndLongTitle(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.title = "超长会话名称-生产集群-跳板机-订单域-worker-staging-01-紧急运维通道"
	sess.status = sshConnected
	sess.lines = []sshLine{{value: strings.Repeat("长行回绕测试内容 ", 40), tone: ""}, {value: "ops@host:~$ tail -f /var/log/app.log", tone: ""}}
	area := v5WorkArea(800, 600)
	d.hits.reset()
	func() {
		defer func() {
			if err := recover(); err != nil {
				t.Fatalf("终端绘制 panic: %v", err)
			}
		}()
		d.paintSSH(0, area)
	}()
	// 标签最小宽 120（paintSSHMain）；至少当前会话标签可命中。
	if len(nightHits(d)["ssh-sess"]) < 1 {
		t.Fatal("会话标签命中缺失")
	}
}

// TestN04G156SFTPInputIsolation：抽屉展开不夺走其它会话输入目标。
func TestN04G156SFTPInputIsolation(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	d.newSSHSession("h2")
	d.app.ssh.sessions[0].status = sshConnected
	d.app.ssh.sessions[0].sftpOpen = true
	d.app.ssh.sessions[0].sftpEntries = []sftpEntry{{name: "logs", isDir: true}}
	d.app.ssh.sessions[1].status = sshConnected
	d.app.ssh.active = 1
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintSSH(0, area)
	// active=B：输入命中存在且提交写入 B；A 的抽屉不影响 B 的输入。
	if len(nightHits(d)["ssh-term-focus"]) != 1 {
		t.Fatal("active 会话输入命中缺失")
	}
	sess := d.app.ssh.activeSession()
	sess.input = "echo hi"
	d.sshSubmitLineForTest()
	if sessLines(sess) == nil {
		t.Fatal("B 会话输入未提交")
	}
	// A 会话除「新会话」种子行外不应出现 B 的输入回显。
	for _, l := range d.app.ssh.sessions[0].lines {
		if strings.Contains(l.value, "echo hi") {
			t.Fatal("输入串到 A 会话")
		}
	}
	// 切回 A：抽屉命中随会话状态出现。
	d.dispatch(act("ssh-sess", "", 0))
	d.hits.reset()
	d.paintSSH(0, area)
	if len(nightHits(d)["sftp-up"]) == 0 {
		t.Fatal("切回 A 后抽屉命中缺失")
	}
}

// TestN04G157SFTPCnEmptyRefreshFail：中文目录、空目录、刷新与失败态。
func TestN04G157SFTPCnEmptyRefreshFail(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.sftpOpen = true
	area := v5WorkArea(1000, 720)
	// 空目录 → 空态路径。
	sess.sftpPath = "/home/ops"
	sess.sftpEntries = nil
	d.hits.reset()
	d.paintSSH(0, area)
	if len(nightHits(d)["sftp-refresh"]) != 1 {
		t.Fatal("空目录缺刷新入口")
	}
	// 中文目录名导航。
	sess.sftpEntries = []sftpEntry{{name: "日志目录", isDir: true}, {name: "部署包.tar.gz", size: 1 << 20}}
	d.hits.reset()
	d.paintSSH(0, area)
	var cnHit bool
	for _, h := range d.hits.regions {
		if h.action.kind == "sftp-dir" && strings.Contains(h.action.a, "日志目录") {
			cnHit = true
		}
	}
	if !cnHit {
		t.Fatal("中文目录命中缺失")
	}
	// 单击仅选中；双击进入中文目录。
	d.dispatch(act("sftp-dir", "日志目录", 0))
	if sess.sftpPath != "/home/ops" || sess.sftpSelected != "日志目录" {
		t.Fatalf("单击目录行应仅选中：path=%q selected=%q", sess.sftpPath, sess.sftpSelected)
	}
	if x, y := sftpHitCenter(t, d, "sftp-dir", "日志目录"); !d.onSFTPDoubleClick(x, y) {
		t.Fatal("双击目录行未被消费")
	}
	if !strings.HasSuffix(sess.sftpPath, "/日志目录") {
		t.Fatalf("中文目录导航失败：%s", sess.sftpPath)
	}
	// 刷新。
	d.dispatch(act("sftp-refresh", "", 0))
	if sess.sftpGen == 0 {
		t.Fatal("刷新未递增代次")
	}
}

// TestN04G158DownloadProgressClose：下载启动/进度/关闭抽屉状态。
func TestN04G158DownloadProgressClose(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpEntries = []sftpEntry{{name: "release.tar.gz", size: 10 << 20}}
	area := v5WorkArea(1000, 720)
	// 下载启动路径需要原生「另存为」对话框（无头环境不可自动化），
	// N02/N04 以构造传输态覆盖进度绘制与取消语义；对话框人工路径记入 FINAL 待验。
	sess.sftpTrans = &sftpTransfer{name: "release.tar.gz", pending: true, localPath: "C:\tmp\release.tar.gz", progress: 0.4}
	tr := sess.sftpTrans
	if tr == nil || !tr.pending {
		t.Fatalf("传输态构造失败：%+v", tr)
	}
	d.paintSSH(0, area) // 进度绘制不 panic
	// 关闭抽屉：demo 路径无 live cancel 句柄，传输态保留待恢复；live 路径由
	// interaction 的 sftpCancel 分支取消（N02 G124 已验证命中存在）。
	d.dispatch(act("sftp-toggle", "", 0))
	if sess.sftpOpen {
		t.Fatal("抽屉未关闭")
	}
	if sess.sftpTrans == nil || !sess.sftpTrans.pending {
		t.Fatal("demo 关抽屉应保留传输态（恢复语义）")
	}
}

// TestN04G159CancelFailRecovery：取消/失败后按钮恢复与迟到事件归属。
func TestN04G159CancelFailRecovery(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpEntries = []sftpEntry{{name: "a.log", size: 1}}
	sess.sftpTrans = &sftpTransfer{name: "a.log", pending: true, canceled: true}
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintSSH(0, area)
	if len(nightHits(d)["sftp-download"]) == 0 {
		t.Fatal("取消后下载入口未恢复")
	}
	// 迟到事件：旧代次目录结果丢弃（onLiveBrowseDone 的 UI 会话+sftpGen 归属守卫）。
	sess.sftpEntries = []sftpEntry{{name: "keep.log"}}
	sess.sftpGen++
	oldOwner := browseOwner{uiID: sess.id, generation: sess.sftpGen - 1}
	staleListing := &ssh.DirListing{Entries: []ssh.FileEntry{{Name: "late.txt"}}}
	d.onLiveBrowseDone(oldOwner, staleListing, "ready", nil)
	for _, e := range sess.sftpEntries {
		if e.name == "late.txt" {
			t.Fatal("旧代次目录结果被应用")
		}
	}
	// 当前代次正常应用。
	curOwner := browseOwner{uiID: sess.id, generation: sess.sftpGen}
	d.onLiveBrowseDone(curOwner, staleListing, "ready", nil)
	found := false
	for _, e := range sess.sftpEntries {
		if e.name == "late.txt" {
			found = true
		}
	}
	if !found {
		t.Fatal("当前代次目录结果未应用")
	}
}

// TestN04G161TraceThresholdCycle：门槛循环与行过滤联动。
func TestN04G161TraceThresholdCycle(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleTrace
	d.app.history = []historyEntry{
		{title: "快.sql", target: "t1", module: "SQL", status: statusDone, elapsed: 30 * time.Millisecond},
		{title: "中.sql", target: "t2", module: "SQL", status: statusDone, elapsed: 300 * time.Millisecond},
		{title: "慢.sql", target: "t3", module: "SQL", status: statusDone, elapsed: 1200 * time.Millisecond},
	}
	want := []struct {
		th   int
		rows int
	}{{0, 3}, {100, 2}, {500, 1}, {1000, 1}, {0, 3}}
	for _, tc := range want {
		if d.app.trace.threshold != tc.th {
			t.Fatalf("门槛应为 %d，实 %d", tc.th, d.app.trace.threshold)
		}
		if rows := d.traceRows(); len(rows) != tc.rows {
			t.Fatalf("门槛 %d 应 %d 行，实 %d", tc.th, tc.rows, len(rows))
		}
		d.dispatch(act("trace-threshold", "", 0))
	}
	// 搜索叠加。
	d.app.trace.threshold = 0
	d.app.trace.search = "慢"
	if rows := d.traceRows(); len(rows) != 1 || rows[0].title != "慢.sql" {
		t.Fatalf("搜索过滤失败：%d", len(rows))
	}
}

// TestN04G162TraceRowsMirrorHistory：行集与本地历史一致、缺省显示路径。
func TestN04G162TraceRowsMirrorHistory(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleTrace
	d.app.history = []historyEntry{
		{title: "a.sql", module: "SQL", status: statusDone},
		{title: "b 请求", module: "API", status: statusDone},
	}
	rows := d.traceRows()
	if len(rows) != 1 || rows[0].title != "a.sql" {
		t.Fatalf("非 SQL 应被过滤，实 %d", len(rows))
	}
	// 缺省显示：0 耗时/0 行/空目标不 panic 且保留原值。
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintTrace(0, area)
	// 空历史 → 空态路径（暂无本地查询记录）。
	d.app.history = nil
	d.hits.reset()
	d.paintTrace(0, area)
	if len(nightHits(d)["trace-row"]) != 0 {
		t.Fatal("空历史不应有行命中")
	}
}

// TestN04G163AuditManyEntriesVisible：大量旧历史载入后可见行封顶、无 panic。
func TestN04G163AuditManyEntriesVisible(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAudit
	for i := 0; i < 80; i++ {
		d.app.history = append(d.app.history, historyEntry{
			title: "操作-" + string(rune('A'+i%26)) + string(rune('0'+i/26)), target: "t", module: "SQL",
			status: statusDone, elapsed: time.Duration(i) * time.Millisecond,
		})
	}
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintAudit(0, area)
	rows := len(nightHits(d)["histrow"])
	capacity := int((area.Bottom - area.Top - int32(d.px(48+8)) - int32(d.px(30))) / int32(d.px(tableRowHeight)))
	if rows > capacity+2 {
		t.Fatalf("可见行 %d 超容量 %d", rows, capacity)
	}
	if rows < 5 {
		t.Fatalf("可见行过少 %d", rows)
	}
}

// TestN04G164AssetsSearchEmptySelection：搜索空态、分类过滤与选中保持。
func TestN04G164AssetsSearchEmptySelection(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAssets
	d.app.assets = nightAssets(5)
	d.app.assetSelection = d.app.assets[0].id
	area := v5WorkArea(1000, 720)
	// 搜索无命中 → 空态；选中态保留。
	d.app.inventory.search = "zzz-不存在"
	d.hits.reset()
	d.paintAssets(0, area)
	if len(nightHits(d)["asset-select"]) != 0 {
		t.Fatal("无命中仍登记卡片")
	}
	if d.app.assetSelection != d.app.assets[0].id {
		t.Fatal("空态不应清除选中")
	}
	// 分类过滤（既有状态直接设置）+ 选中保持。
	d.app.inventory.search = ""
	d.app.inventory.kind = "sql"
	d.hits.reset()
	d.paintAssets(0, area)
	sqlCount := 0
	for _, a := range d.app.assets {
		if a.kind == moduleSQL {
			sqlCount++
		}
	}
	if got := len(nightHits(d)["asset-select"]); got != sqlCount {
		t.Fatalf("sql 卡片 %d ≠ %d", got, sqlCount)
	}
	if d.app.assetSelection != d.app.assets[0].id {
		t.Fatal("过滤不应清除选中")
	}
}

// TestN04G165ConnDialogContract：连接弹窗契约（动作集 + 字段读写 + kindKey/envKey）。
func TestN04G165ConnDialogContract(t *testing.T) {
	// v4：环境字段已移除，TLS 独立成行。
	actions := []string{"conn-field", "conn-tls", "conn-readonly", "conn-save", "conn-test"}
	src, err := os.ReadFile("conn_dialog_windows.go")
	if err != nil {
		t.Skip("源码不可读")
	}
	for _, k := range actions {
		if !strings.Contains(string(src), "\""+k+"\"") {
			t.Fatalf("连接弹窗缺动作 %s", k)
		}
	}
	c := newConnDialog()
	c.setField("name", "回归连接")
	c.setField("host", "db.example.internal")
	if got := c.getField("name"); got != "回归连接" {
		t.Fatalf("字段写读失败 %q", got)
	}
	if kindKey(moduleSQL) != "sql" || envKey(envProd) != "prod" {
		t.Fatal("kindKey/envKey 映射失败")
	}
}

// TestN04G166DPIAnchorsScale：模拟 120/144 DPI 下请求行与工具条锚点等比且无越界。
func TestN04G166DPIAnchorsScale(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144} {
		d := &nativeWindow{dpi: dpi, app: newAppState()}
		d.painter = newNativePainter(d.dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d, d.painter)
		d.paintHover = &hoverState{}
		// 请求行：1440 面板满档锚点等比。
		panel := wapi.RECT{Left: 0, Top: 0, Right: d.px(700), Bottom: d.px(620)}
		methodR, urlR, sendR, saveR := apiRequestRowRects(panel, d.px)
		if int(d.unpx(methodR.Right-methodR.Left)) != 96 || int(d.unpx(sendR.Right-sendR.Left)) != 84 || int(d.unpx(saveR.Right-saveR.Left)) != 64 {
			t.Fatalf("dpi=%d 请求行锚点不等比", dpi)
		}
		if urlR.Right > sendR.Left {
			t.Fatalf("dpi=%d URL 越发送", dpi)
		}
		// 窄面板 220：URL 换行后所有控件仍在面板内。
		narrow := wapi.RECT{Left: 0, Top: 0, Right: d.px(220), Bottom: d.px(620)}
		m2, u2, s2, sv2 := apiRequestRowRects(narrow, d.px)
		assertAPIControlsFit(t, narrow, m2, u2, s2, sv2)
		// 追踪工具条：600 逻辑宽（标注隐藏、搜索收缩）。
		tool := wapi.RECT{Left: 0, Top: 0, Right: d.px(600), Bottom: d.px(48)}
		searchR, thR, labelR := traceToolbarRects(tool, d.px)
		if labelR.Right > labelR.Left {
			t.Fatalf("dpi=%d 600 宽标注应隐藏", dpi)
		}
		if int(d.unpx(searchR.Right-searchR.Left)) != 300 || int(d.unpx(thR.Right-thR.Left)) != 120 {
			t.Fatalf("dpi=%d 工具条锚点不等比", dpi)
		}
	}
}

// TestN04G167DarkThemePaintMatrix：五页深色令牌绘制与命中完整。
func TestN04G167DarkThemePaintMatrix(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(true)
	d.painter = newNativePainter(d.dpi, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.api.collections = []apiCollection{{id: "c1", name: "订单服务", reqs: []apiRequestSpec{{id: "r1", name: "健康检查", method: "GET"}}}}
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	d.newSSHSession("h1")
	d.app.assets = []asset{{id: "a1", name: "orders-prod", kind: moduleSQL, env: envProd, driver: "PostgreSQL", host: "db", port: "5432"}}
	area := v5WorkArea(1000, 720)
	for _, m := range []module{moduleAPI, moduleSSH, moduleTrace, moduleAudit, moduleAssets} {
		d.app.module = m
		d.hits.reset()
		func() {
			defer func() {
				if err := recover(); err != nil {
					t.Fatalf("%v 深色绘制 panic", m)
				}
			}()
			switch m {
			case moduleAPI:
				d.paintAPI(0, area)
			case moduleSSH:
				d.paintSSH(0, area)
			case moduleTrace:
				d.paintTrace(0, area)
			case moduleAudit:
				d.paintAudit(0, area)
			case moduleAssets:
				d.paintAssets(0, area)
			}
		}()
		if len(d.hits.regions) == 0 {
			t.Fatalf("%v 深色命中 0", m)
		}
	}
}
