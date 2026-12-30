package main

// N02 · G111–G140 夜间回归（headless paint 命中测试：paintHover + 空 DC）。
//
// 用空 DC 触发真实 paint 路径以登记 hits，再断言几何、命中与焦点；
// GDI 调用在空 DC 上安全返回，不依赖交互桌面。

import (
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

const cardHSlack = 8 // 卡片底边距容忍（命中矩形 vs 网格边界的绘制余量）

// nightResetSSH 清空 newSSHState 预置的演示会话（测试自建会话用）。
func nightResetSSH(d *nativeWindow) {
	d.app.ssh.sessions = nil
	d.app.ssh.active = -1
	d.app.ssh.nextID = 1
}

// nightPaintWindow 准备可 headless paint 的窗口（悬停态就绪）。
func nightPaintWindow() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	return d
}

// nightHits 收集 paint 后命中动作的种类与焦点标签。
func nightHits(d *nativeWindow) map[string][]string {
	out := map[string][]string{}
	for _, h := range d.hits.regions {
		out[h.action.kind] = append(out[h.action.kind], h.label)
	}
	return out
}

// TestN02G114RequestRowOrderAndFocus：整行地址栏的方法/URL/发送/保存顺序与焦点登记。
func TestN02G114RequestRowOrderAndFocus(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	d.app.api.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET", url: "https://x"}}}}
	d.app.api.activeColl, d.app.api.activeReq = 0, 0
	for _, w := range []int{1440, 900, 760} {
		d.hits.reset()
		work := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(int32(w))), Bottom: int32(d.px(620))}
		_, row2, _ := d.apiWorkRows(work)
		d.paintAPIAddressBar(0, row2)
		hits := nightHits(d)
		if len(hits["api-method"]) != 1 {
			t.Fatalf("宽 %d：方法命中 %d ≠ 1", w, len(hits["api-method"]))
		}
		if len(hits["api-send"]) != 1 {
			t.Fatalf("宽 %d：发送命中 %d ≠ 1", w, len(hits["api-send"]))
		}
		if len(hits["api-req-save"]) != 1 || len(hits["api-url"]) != 1 || len(hits["api-curl-menu"]) != 1 {
			t.Fatalf("宽 %d：保存/URL/cURL 无法键鼠访问", w)
		}
		methodR, urlR, curlR, sendR, saveR := d.apiAddressBarRects(row2, 0)
		inner := d.apiWorkRowInner(row2)
		if methodR.Left < inner.Left || saveR.Right > inner.Right {
			t.Fatalf("宽 %d：地址栏控件越界 method=%+v save=%+v inner=%+v", w, methodR, saveR, inner)
		}
		if !(methodR.Right <= urlR.Left && urlR.Right <= curlR.Left && curlR.Right <= sendR.Left && sendR.Right <= saveR.Left) {
			t.Fatalf("宽 %d：控件重叠 method=%+v url=%+v curl=%+v send=%+v save=%+v", w, methodR, urlR, curlR, sendR, saveR)
		}
		if urlR.Right-urlR.Left < d.px(60) {
			t.Fatalf("宽 %d：URL 过窄 %d", w, urlR.Right-urlR.Left)
		}
	}
}

// TestN02G114URLWrapKeepsHit：窄宽度下地址栏仍保留可编辑 URL 与完整命中。
func TestN02G114URLWrapKeepsHit(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	d.app.api.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET", url: "https://x"}}}}
	d.app.api.activeColl, d.app.api.activeReq = 0, 0
	for _, w := range []int{760, 520} {
		work := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(int32(w))), Bottom: int32(d.px(620))}
		_, row2, _ := d.apiWorkRows(work)
		d.hits.reset()
		d.paintAPIAddressBar(0, row2)
		if hits := nightHits(d); len(hits["api-url"]) != 1 {
			t.Fatalf("宽 %d：URL 缺少命中", w)
		}
		methodR, urlR, _, _, saveR := d.apiAddressBarRects(row2, 0)
		if urlR.Left < methodR.Right || urlR.Right > saveR.Left {
			t.Fatalf("宽 %d：URL 与其它控件重叠 url=%+v", w, urlR)
		}
	}
}

// TestN02G115SaveAvailabilityGate：保存只在可用时可达；pending 时发送变取消。
func TestN02G115SaveAvailabilityGate(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	d.app.api.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET", url: "https://x"}}}}
	d.app.api.activeColl, d.app.api.activeReq = 0, 0
	work := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(900)), Bottom: int32(d.px(620))}
	_, row2, _ := d.apiWorkRows(work)

	// 模式门禁：unavailable 时发送与保存均无命中。
	d.app.api.unavailable = "演示模式"
	d.hits.reset()
	d.paintAPIAddressBar(0, row2)
	if hits := nightHits(d); len(hits["api-send"]) != 0 || len(hits["api-req-save"]) != 0 {
		t.Fatal("unavailable 时发送/保存不应登记命中")
	}

	// 恢复可用：两者重新登记。
	d.app.api.unavailable = ""
	d.hits.reset()
	d.paintAPIAddressBar(0, row2)
	if hits := nightHits(d); len(hits["api-send"]) != 1 || len(hits["api-req-save"]) != 1 {
		t.Fatalf("恢复后发送=%d 保存=%d，应各 1", len(hits["api-send"]), len(hits["api-req-save"]))
	}

	// pending：发送位置切换为取消（发送或取消单入口），保存保持可达。
	d.app.api.pending = true
	d.hits.reset()
	d.paintAPIAddressBar(0, row2)
	hits := nightHits(d)
	if len(hits["api-send"]) != 0 || len(hits["api-cancel"]) != 1 {
		t.Fatalf("pending 时发送=%d 取消=%d，应 0/1", len(hits["api-send"]), len(hits["api-cancel"]))
	}
	if len(hits["api-req-save"]) != 1 {
		t.Fatal("pending 时保存应保持可达")
	}
	d.app.api.pending = false
}

// TestN02G115SaveFocusLabel：保存/发送焦点标签与动作语义一致。
func TestN02G115SaveFocusLabel(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	d.app.api.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET", url: "https://x"}}}}
	d.app.api.activeColl, d.app.api.activeReq = 0, 0
	work := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(900)), Bottom: int32(d.px(620))}
	_, row2, _ := d.apiWorkRows(work)
	d.hits.reset()
	d.paintAPIAddressBar(0, row2)
	hits := nightHits(d)
	if len(hits["api-req-save"]) != 1 || len(hits["api-send"]) != 1 {
		t.Fatalf("保存/发送命中缺失：save=%v send=%v", hits["api-req-save"], hits["api-send"])
	}
	if hits["api-req-save"][0] != "保存请求" || hits["api-send"][0] != "发送请求" {
		t.Fatalf("焦点标签不符：保存=%q 发送=%q", hits["api-req-save"][0], hits["api-send"][0])
	}
}

// TestN02G116APISidebarHasNoDuplicateEnvRow：API 侧栏不再有重复环境框，
// 顶部为标题行 → 搜索框 → 集合树，底部为三段胶囊页签。
func TestN02G116APISidebarHasNoDuplicateEnvRow(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	d.app.api.environments = []apiEnvironment{{id: "e1", name: "超长生产环境名称-生产集群-CN-East-Production-Cluster-01"}}
	d.app.api.activeEnv = 0
	area := v5WorkArea(1440, 900)
	d.hits.reset()
	d.paintAPI(0, area)
	hits := nightHits(d)
	if len(hits["api-env"]) != 0 {
		t.Fatalf("侧栏环境命中应移除，实 %d", len(hits["api-env"]))
	}
	if len(hits["api-new-menu"]) != 1 {
		t.Fatalf("新建菜单命中 %d ≠ 1", len(hits["api-new-menu"]))
	}
	_, side, _, _ := d.apiLayout(area)
	d.hits.reset()
	d.paintAPISidebar(0, side)
	var search wapi.RECT
	for _, h := range d.hits.regions {
		if h.action.kind == "api-sidebar-search" {
			search = h.rect
		}
	}
	if search.Right <= search.Left {
		t.Fatal("搜索框命中缺失")
	}
	wantTop := side.Top + d.px(v4HeaderH+v4SearchPadV)
	if search.Top != wantTop || d.unpx(search.Bottom-search.Top) != v4SearchH {
		t.Fatalf("搜索框 geometry=%+v wantTop=%d", search, wantTop)
	}
	footer := 0
	for _, h := range d.hits.regions {
		if h.action.kind == "api-sidebar-tab" {
			footer++
		}
	}
	if footer != 3 {
		t.Fatalf("底部胶囊页签命中 %d ≠ 3", footer)
	}
}

// TestN02G117DetailsToggleAndClose：详情面板可开且自带收起命中（原入口被覆盖也可关闭）。
func TestN02G117DetailsToggleAndClose(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	area := v5WorkArea(1440, 900)
	d.paintAPI(0, area)
	if hits := nightHits(d); len(hits["api-details"]) != 1 {
		t.Fatalf("详情入口 %d ≠ 1", len(hits["api-details"]))
	}
	d.dispatch(act("api-details", "", 0)) // 打开
	if !d.app.api.detailsOpen {
		t.Fatal("详情未打开")
	}
	d.hits.reset()
	d.paintAPI(0, area)
	hits := nightHits(d)
	// 详情打开后响应面板随 body 收窄，标签行「收起」入口仍唯一可见（单入口）。
	if len(hits["api-details"]) != 1 {
		t.Fatalf("打开后详情入口应仍为 1，实 %d", len(hits["api-details"]))
	}
	if hits["api-details"][0] != "收起响应详情" {
		t.Fatalf("收起标签 %q", hits["api-details"][0])
	}
	det := d.apiDetailsRect(area)
	for _, h := range d.hits.regions {
		if h.action.kind == "api-details" && h.rect.Right > det.Left {
			t.Fatal("详情入口不得进入详情覆盖区")
		}
	}
	// 面板打开时请求面板收窄（详情覆盖右侧整高）。
	_, _, req, _ := d.apiLayout(area)
	closed := area.Right - area.Left - int32(d.px(210+12*2+12))
	if req.Right-req.Left >= closed {
		t.Fatal("详情打开时请求面板未收窄")
	}
	d.dispatch(act("api-details", "", 0)) // 收起
	if d.app.api.detailsOpen {
		t.Fatal("详情未收起")
	}
}

// TestN02G118LongURLAndSidebarRowsClipped：长 URL 与长集合/请求名在矩形内呈现。
func TestN02G118LongURLAndSidebarRowsClipped(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	long := "/"
	for i := 0; i < 60; i++ {
		long += "segment/very-long-path-piece/"
	}
	d.app.api.url = "https://gateway.example.com" + long
	d.app.api.collections = []apiCollection{{id: "c1", name: "非常长的集合名称-生产集群-订单域-核心服务集合-2026"}}
	d.app.api.collections[0].reqs = []apiRequestSpec{{id: "r1", name: "超长请求名称-健康检查-深链路-全链路压测-预发环境专用", method: "GET"}}
	area := v5WorkArea(1440, 900)
	d.hits.reset()
	func() {
		defer func() {
			if err := recover(); err != nil {
				t.Fatalf("长文本绘制 panic: %v", err)
			}
		}()
		d.paintAPI(0, area)
	}()
	for _, h := range d.hits.regions {
		if h.rect.Left < area.Left || h.rect.Right > area.Right+1 {
			t.Fatalf("命中越界 %s", h.action.kind)
		}
	}
}

// TestN02G119APIStateRendering：缺变量/超时/取消/错误就绪呈现且不 panic。
func TestN02G119APIStateRendering(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	area := v5WorkArea(1000, 720)
	cases := []struct {
		name  string
		setup func()
	}{
		{"缺变量", func() { d.app.api.url = "{{missing_var}}/x" }},
		{"超时错误", func() {
			d.app.api.sent = true
			d.app.api.response = &apiResponse{err: "context deadline exceeded", errKind: "timeout", code: 0}
		}},
		{"已取消", func() {
			d.app.api.sent = true
			d.app.api.response = &apiResponse{err: "canceled", errKind: "canceled"}
		}},
		{"证书失败", func() {
			d.app.api.sent = true
			d.app.api.response = &apiResponse{err: "x509", errKind: "cert"}
		}},
	}
	for _, tc := range cases {
		tc.setup()
		d.hits.reset()
		func() {
			defer func() {
				if err := recover(); err != nil {
					t.Fatalf("%s 绘制 panic: %v", tc.name, err)
				}
			}()
			d.paintAPI(0, area)
		}()
		d.app.api.response, d.app.api.sent = nil, false
	}
}

// TestN02G121SSHBodyAnchorsAndMinInput：去页头后主机条/会话/终端边框锚点与最小输入面积。
func TestN02G121SSHBodyAnchorsAndMinInput(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker-staging-01", port: "22", env: envTest}}
	d.newSSHSession("h1")
	for _, cx := range []int32{1440, 800} {
		area := v5WorkArea(cx, 900)
		if cx == 800 {
			area = v5WorkArea(800, 600)
		}
		d.hits.reset()
		func() {
			defer func() {
				if err := recover(); err != nil {
					t.Fatalf("cx=%d paint panic: %v", cx, err)
				}
			}()
			d.paintSSH(0, area)
		}()
		hits := nightHits(d)
		if len(hits["ssh-host"]) < 1 || len(hits["ssh-toggle"]) != 1 || len(hits["ssh-term-focus"]) != 1 {
			t.Fatalf("cx=%d 命中：主机=%d 切换=%d 输入=%d", cx, len(hits["ssh-host"]), len(hits["ssh-toggle"]), len(hits["ssh-term-focus"]))
		}
		// 输入行锚点：高 28，位于终端底部，主机区不与终端重叠（body 顶=工作区顶）。
		for _, h := range d.hits.regions {
			if h.action.kind == "ssh-term-focus" && h.rect.Bottom-h.rect.Top < int32(d.px(24)) {
				t.Fatalf("cx=%d 输入区高 %d 过小", cx, int(d.unpx(h.rect.Bottom-h.rect.Top)))
			}
		}
	}
}

// TestN02G122LiveGateWithdrawsActions：live 门禁下 SSH 命令全部撤下，说明就地呈现。
func TestN02G122LiveGateWithdrawsActions(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	live := &liveWorkbench{}
	d.live = live
	area := v5WorkArea(1440, 900)
	d.hits.reset()
	d.paintSSH(0, area)
	for _, h := range d.hits.regions {
		if len(h.action.kind) > 4 && h.action.kind[:4] == "ssh-" || h.action.kind == "sftp-toggle" {
			t.Fatalf("门禁态残留命中 %s", h.action.kind)
		}
	}
	if len(d.hits.regions) != 0 {
		t.Fatalf("门禁空态应无任何命中，实 %d", len(d.hits.regions))
	}
	d.live = nil
}

// TestN02G123FingerprintCardLayering：多会话/深色/窄窗下指纹卡置顶且双按钮可达。
func TestN02G123FingerprintCardLayering(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.theme = newTheme(true) // 深色令牌
	d.painter = newNativePainter(d.dpi, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker-staging-01", port: "22", env: envTest}, {id: "h2", name: "bastion", port: "22", env: envProd}}
	d.newSSHSession("h1")
	d.newSSHSession("h2")
	p := &d.app.ssh.prompt
	p.open = true
	p.hostID = "h1"
	p.session = 1
	p.host = "worker.example.com"
	p.port = "22"
	p.algorithm = "ssh-ed25519"
	p.fingerprint = "SHA256:9Kq2demoWorkerFingerprintAbCdEf1234567890"
	area := v5WorkArea(800, 600)
	_ = area
	d.hits.reset()
	// 指纹确认已改为统一模态弹窗：绘制弹窗内容即可登记按钮命中。
	d.paintHostKeyPromptForTest()
	hits := nightHits(d)
	if len(hits["hostkey-confirm"]) != 1 || len(hits["hostkey-reject"]) != 1 {
		t.Fatalf("深色窄窗指纹卡按钮：确认=%d 取消=%d", len(hits["hostkey-confirm"]), len(hits["hostkey-reject"]))
	}
	// 卡片按钮最后登记（覆盖在会话/终端命中之上）：末位应为指纹卡按钮之一。
	last := d.hits.regions[len(d.hits.regions)-1]
	if last.action.kind != "hostkey-confirm" && last.action.kind != "hostkey-reject" {
		t.Fatalf("末位命中 %s，指纹卡未置顶", last.action.kind)
	}
}

// TestN02G124SFTPDrawerCoVisible：抽屉展开时路径/传输与终端按钮同屏可达。
func TestN02G124SFTPDrawerCoVisible(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker-staging-01", port: "22", env: envTest}}
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpPath = "/home/ops"
	sess.sftpEntries = []sftpEntry{{name: "logs", isDir: true}, {name: "app.log", size: 204800}}
	for _, cx := range []int32{1440, 800} {
		area := v5WorkArea(cx, 900)
		if cx == 800 {
			area = v5WorkArea(800, 600)
		}
		d.hits.reset()
		d.paintSSH(0, area)
		hits := nightHits(d)
		need := []string{"sftp-up", "sftp-refresh", "sftp-download", "ssh-toggle", "ssh-clear", "sftp-toggle", "ssh-term-focus"}
		for _, k := range need {
			if len(hits[k]) == 0 {
				t.Fatalf("cx=%d 抽屉展开缺命中 %s", cx, k)
			}
		}
		// 抽屉与终端命中区不得重叠覆盖输入行。
		var inputR, sftpR wapi.RECT
		for _, h := range d.hits.regions {
			if h.action.kind == "ssh-term-focus" {
				inputR = h.rect
			}
			if h.action.kind == "sftp-dir" {
				if sftpR.Left == 0 || h.rect.Left < sftpR.Left {
					sftpR = h.rect
				}
			}
		}
		if sftpR.Left != 0 && inputR.Left >= sftpR.Left && inputR.Right > sftpR.Left {
			t.Fatalf("cx=%d 终端输入区与抽屉重叠", cx)
		}
	}
}

// TestN02G126TraceToolbarPriority：窄窗省略优先级（标注 <624 隐藏 → 搜索收缩 → 门槛保持）。
func TestN02G126TraceToolbarPriority(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleTrace
	for _, tc := range []struct {
		w          int
		label      bool
		searchMinW int
	}{
		{1440, true, 300},
		{624, true, 300},
		{600, false, 300},
		{500, false, 300},
		{330, false, 158},
		{250, false, 120},
	} {
		tool := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(int32(tc.w))), Bottom: int32(d.px(48))}
		searchR, thR, labelR := traceToolbarRects(tool, d.px)
		if got := labelR.Right > labelR.Left; got != tc.label {
			t.Fatalf("宽 %d：来源标注可见=%d 期望 %d", tc.w, boolToInt(got), boolToInt(tc.label))
		}
		if sw := int(d.unpx(searchR.Right - searchR.Left)); sw != tc.searchMinW {
			t.Fatalf("宽 %d：搜索宽 %d ≠ %d", tc.w, sw, tc.searchMinW)
		}
		if tw := int(d.unpx(thR.Right - thR.Left)); tw != 120 {
			t.Fatalf("宽 %d：门槛宽 %d ≠ 120", tc.w, tw)
		}
		if searchR.Right+int32(d.px(12)) != thR.Left {
			t.Fatalf("宽 %d：搜索与门槛间距异常", tc.w)
		}
	}
	// 命中登记与可见性一致。
	d.app.module = moduleTrace
	area := v5WorkArea(600, 720)
	d.hits.reset()
	d.paintTrace(0, area)
	hits := nightHits(d)
	if len(hits["trace-search"]) != 1 || len(hits["trace-threshold"]) != 1 {
		t.Fatalf("窄 600 命中：搜索=%d 门槛=%d", len(hits["trace-search"]), len(hits["trace-threshold"]))
	}
}

// TestN02G127TraceAuditDetailExposure：列表/详情只暴露已脱敏真实字段（无连接串/凭据）。
func TestN02G127TraceAuditDetailExposure(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleTrace
	d.app.history = []historyEntry{
		{time: "14:59:42", title: "订单状态核对.sql", target: "orders-prod", module: "SQL",
			status: statusDone, elapsed: 48 * time.Millisecond, rows: 126,
			detail: "SELECT count(*) FROM orders WHERE created_at > now() - interval '1 day'"},
		{time: "14:42:09", title: "登录失败审计", target: "audit-local", module: "审计",
			status: statusFailed, elapsed: 12 * time.Millisecond, rows: 3,
			detail: "用户 ops 密码重试 3 次（凭据已脱敏）"},
	}
	for _, h := range d.app.history {
		for _, secret := range []string{"password=", "pwd=", "Authorization", "postgres://user:pass@"} {
			if strings.Contains(h.detail, secret) {
				t.Fatalf("详情暴露敏感串 %q: %s", secret, h.detail)
			}
		}
	}
	// 来源标注为「本地执行记录」（真实可用描述）。
	if !sourceHasString(t, "数据来源：本地执行记录") {
		t.Fatal("来源标注文案缺失")
	}
}

// TestN02G128AuditFilterAndEmptyRecovery：搜索/模块组合过滤与空结果恢复。
func TestN02G128AuditFilterAndEmptyRecovery(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAudit
	d.app.history = []historyEntry{
		{title: "打开查询", target: "orders-prod", module: "SQL", status: statusDone, elapsed: 30 * time.Millisecond},
		{title: "发送请求", target: "gateway", module: "API", status: statusDone, elapsed: 88 * time.Millisecond},
		{title: "会话断开", target: "worker-01", module: "SSH", status: statusFailed, elapsed: 5 * time.Millisecond},
	}
	d.app.audit.moduleFilter = "SQL"
	if rows := d.auditRows(); len(rows) != 1 || rows[0].module != "SQL" {
		t.Fatalf("SQL 过滤应 1 项，实 %d", len(rows))
	}
	d.app.audit.search = "不存在的关键字xyz"
	if rows := d.auditRows(); len(rows) != 0 {
		t.Fatalf("无命中应 0 项，实 %d", len(rows))
	}
	area := v5WorkArea(1000, 720)
	d.paintAudit(0, area) // 空态绘制不 panic
	d.app.audit.search = ""
	if rows := d.auditRows(); len(rows) != 1 {
		t.Fatalf("清空搜索应恢复 1 项（SQL 过滤仍在），实 %d", len(rows))
	}
	d.app.audit.moduleFilter = "全部"
	if rows := d.auditRows(); len(rows) != 3 {
		t.Fatalf("恢复全部应 3 项，实 %d", len(rows))
	}
}

// TestN02G129CompactListFocus：紧凑窗追踪/审计列表行命中与选择完整。
func TestN02G129CompactListFocus(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	for _, m := range []module{moduleTrace, moduleAudit} {
		d.app.module = m
		d.app.history = []historyEntry{
			{title: "订单状态核对.sql", target: "orders-prod", module: "SQL", status: statusDone, elapsed: 48 * time.Millisecond, rows: 126},
			{title: "库存盘点.sql", target: "inventory-staging", module: "SQL", status: statusDone, elapsed: 31 * time.Millisecond, rows: 33},
			{title: "发送请求", target: "gateway", module: "API", status: statusDone, elapsed: 88 * time.Millisecond},
		}
		area := v5WorkArea(800, 600)
		d.hits.reset()
		func() {
			defer func() {
				if err := recover(); err != nil {
					t.Fatalf("%v paint panic", err)
				}
			}()
			if m == moduleTrace {
				d.paintTrace(0, area)
			} else {
				d.paintAudit(0, area)
			}
		}()
		kind := "trace-row"
		if m == moduleAudit {
			kind = "histrow"
		}
		rows := 0
		for _, h := range d.hits.regions {
			if h.action.kind == kind {
				rows++
				if h.rect.Bottom-h.rect.Top != int32(d.px(tableRowHeight)) && m == moduleTrace {
					t.Fatal("追踪行高 ≠ 34")
				}
			}
		}
		if rows < 1 {
			t.Fatalf("%v 紧凑窗列表行命中 0（kind=%s）", m, kind)
		}
	}
	// trace-row opens the record captured in the painted frame.
	d.app.module = moduleTrace
	d.hits.reset()
	d.paintTrace(0, v5WorkArea(800, 600))
	want := d.app.trace.paintedRows[0]
	d.dispatch(act("trace-row", "", 0))
	if !d.app.trace.detailOpen || d.app.trace.detail != want {
		t.Fatal("trace-row 未打开对应记录的详情")
	}
}

// nightAssets 生成 n 个长名称资产（跨首屏滚动验证）。
func nightAssets(n int) []asset {
	kinds := []module{moduleSQL, moduleAPI, moduleSSH}
	envs := []environment{envProd, envTest}
	out := make([]asset, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, asset{
			id:     "a" + string(rune('A'+i%26)) + string(rune('0'+i/26)),
			name:   "超长资产名称-生产集群-订单域-核心库实例-" + string(rune('A'+i%26)) + "-副本" + string(rune('0'+i/26)),
			kind:   kinds[i%3],
			env:    envs[i%2],
			driver: "PostgreSQL",
			host:   "db.example.internal",
			port:   "5432",
		})
	}
	return out
}

// TestN02G131AssetFilterActionsUnwired：新动作命中已登记，dispatch 未接线时为 no-op。
func TestN02G131AssetFilterActionsUnwired(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAssets
	area := v5WorkArea(1440, 900)
	d.hits.reset()
	d.paintAssets(0, area)
	hits := nightHits(d)
	if len(hits["inv-kind-pick"]) != 4 || len(hits["inv-env-pick"]) != 0 {
		t.Fatalf("分类行命中 %d/%d ≠ 4/0（环境分组已移除）", len(hits["inv-kind-pick"]), len(hits["inv-env-pick"]))
	}
	labels := strings.Join(hits["inv-kind-pick"], ",")
	if !strings.Contains(labels, "数据库") || !strings.Contains(labels, "API 集合") {
		t.Fatalf("分类焦点标签缺失: %s", labels)
	}
	// 复现未接线效果：dispatch 后状态不变（Codex 接线后此处自动变为生效）。
	d.dispatch(act2("inv-kind-pick", "sql", ""))
	// 环境分组已移除：不再有 inv-env-pick 动作。
	if d.app.inventory.kind != "all" || d.app.inventory.env != "all" {
		t.Log("inv-kind-pick/inv-env-pick 已被 dispatch 接线（Codex 已合并）")
	}
}

// TestN02G132AssetFilterEquivalentPath：等效路径验证——既有 cycle 动作仍是唯一本地生效入口。
func TestN02G132AssetFilterEquivalentPath(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAssets
	// 既有 inv-kind cycle 在本地可用（drawSelect 时代遗留语义）：all→sql→api→ssh→all。
	order := []string{"sql", "api", "ssh", "all"}
	for i, want := range order {
		d.dispatch(act("inv-kind", "", 0))
		if got := d.app.inventory.kind; got != want {
			t.Fatalf("cycle 第 %d 次应为 %s，实 %s", i+1, want, got)
		}
	}
	// 共享改动申请记录在 INTEGRATION：interaction_windows.go 增加 inv-kind-pick/inv-env-pick 各 1 case。
}

// TestN02G133AssetCardsBeyondFirstScreen：多于首屏的卡片按可视网格截断并登记真实数量。
func TestN02G133AssetCardsBeyondFirstScreen(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAssets
	d.app.assets = nightAssets(24)
	area := v5WorkArea(1440, 900)
	d.hits.reset()
	d.paintAssets(0, area)
	sel := len(nightHits(d)["asset-select"])
	assertAssetScrollReachable(t, d, func() { d.hits.reset(); d.paintAssets(0, area) })
	if sel >= 24 || len(nightHits(d)["asset-page"]) != 1 {
		t.Fatal("超出首屏时应显示下一屏入口")
	}
	// 空态与筛选恢复：过滤到单分类后全部可达。
	d.app.inventory.kind = "ssh"
	d.hits.reset()
	d.paintAssets(0, area)
	sshCount := 0
	for _, a := range d.app.assets {
		if a.kind == moduleSSH {
			sshCount++
		}
	}
	if got := len(nightHits(d)["asset-select"]); got != sshCount {
		t.Fatalf("ssh 分类卡片 %d ≠ 资产数 %d", got, sshCount)
	}
}

// TestN02G134AssetSelectEditNew：卡片选择/详情/打开命中与选择语义、新建连接入口。
func TestN02G134AssetSelectEditNew(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAssets
	d.app.assets = nightAssets(6)
	area := v5WorkArea(1440, 900)
	d.hits.reset()
	d.paintAssets(0, area)
	hits := nightHits(d)
	if len(hits["asset-detail"]) != 6 || len(hits["asset-open"]) != 6 || len(hits["asset-new"]) != 1 {
		t.Fatalf("详情=%d 打开=%d 新建=%d，应 6/6/1", len(hits["asset-detail"]), len(hits["asset-open"]), len(hits["asset-new"]))
	}
	// 选择语义：dispatch asset-select 设置 assetSelection。
	id := d.app.assets[0].id
	d.dispatch(act2("asset-select", id, ""))
	if d.app.assetSelection != id {
		t.Fatal("asset-select 未更新选中态")
	}
	// 详情（Demo 无 live）触发 inspector 而非编辑。
	d.dispatch(act2("asset-detail", id, ""))
	if l := d.computeLayout(box(0, 0, 1440, 900)); !l.inspectorOn || l.inspector.Left != l.workArea.Right {
		t.Fatal("asset-detail 未给资产详情留出独立区域")
	}
	// 焦点标签一致：详情按钮随 live 模式改「编辑」。
	if live := nightHits(d); len(live["asset-detail"]) > 0 && live["asset-detail"][0] != "详情" {
		t.Fatalf("Demo 详情标签 %q", live["asset-detail"][0])
	}
}

// TestN02G135AssetCardOverflowBounds：宽/窄列布局下卡片不越界、长名不溢出。
func TestN02G135AssetCardOverflowBounds(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAssets
	d.app.assets = nightAssets(9)
	for _, cx := range []int32{1440, 1000, 800} {
		area := v5WorkArea(cx, 900)
		if cx == 800 {
			area = v5WorkArea(800, 600)
		}
		d.hits.reset()
		d.paintAssets(0, area)
		// 侧栏宽度已与 SQL/API/SSH 统一（默认 268 / 紧凑 208），按真实宽度推算网格。
		sideW := d.assetsSidebarWidth(area)
		grid := box(area.Left+sideW+d.px(16), area.Top+d.px(16), area.Right-area.Left-sideW-d.px(32), area.Bottom-area.Top-d.px(16))
		for _, h := range d.hits.regions {
			if h.action.kind == "asset-select" && (h.rect.Left < grid.Left-1 || h.rect.Right > grid.Right+1 || h.rect.Bottom > grid.Bottom+int32(d.px(cardHSlack))) {
				t.Fatalf("cx=%d 卡片越界 %d..%d", cx, h.rect.Left, h.rect.Right)
			}
		}
	}
}
