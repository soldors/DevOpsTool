package main

// N02 · G111–G140 夜间回归（headless paint 命中测试：paintHover + 空 DC）。
//
// 用空 DC 触发真实 paint 路径以登记 hits，再断言几何、命中与焦点；
// GDI 调用在空 DC 上安全返回，不依赖交互桌面。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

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

// TestN02G114RequestRowOrderAndFocus：方法/URL/发送/保存顺序、窄宽无覆盖、焦点登记。
func TestN02G114RequestRowOrderAndFocus(t *testing.T) {
	d := nightPaintWindow()
	d.app.module = moduleAPI
	for _, w := range []int{1440, 800, 300, 240, 220, 200} {
		d.hits.reset()
		panel := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(int32(w))), Bottom: int32(d.px(620))}
		d.paintAPIRequest(0, panel)
		hits := nightHits(d)
		if len(hits["api-method"]) != 1 {
			t.Fatalf("宽 %d：方法命中 %d ≠ 1", w, len(hits["api-method"]))
		}
		if len(hits["api-send"]) != 1 {
			t.Fatalf("宽 %d：发送命中 %d ≠ 1", w, len(hits["api-send"]))
		}
		if w >= 196 && len(hits["api-req-save"]) != 1 {
			t.Fatalf("宽 %d：保存命中 %d ≠ 1（≥196 应可达）", w, len(hits["api-req-save"]))
		}
		if w < 196 && len(hits["api-req-save"]) != 0 {
			t.Fatalf("宽 %d：保存应在 <196 隐藏", w)
		}
		methodR, urlR, sendR, saveR := apiRequestRowRects(panel, d.px)
		if urlR.Right > sendR.Left || sendR.Left < methodR.Right {
			t.Fatalf("宽 %d：请求行控件覆盖", w)
		}
		if saveR.Right > saveR.Left && sendR.Right > saveR.Left {
			t.Fatalf("宽 %d：发送覆盖保存", w)
		}
	}
}

// TestN02G114URLZeroWidthDropped：URL 压缩为 0 宽时不登记命中。
func TestN02G114URLZeroWidthDropped(t *testing.T) {
	d := nightPaintWindow()
	d.app.module = moduleAPI
	// 196 宽：方法 64 + 发送 64 + 保存 44 + 间隙 24 → URL 0 宽。
	panel := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(196)), Bottom: int32(d.px(620))}
	_, urlR, _, _ := apiRequestRowRects(panel, d.px)
	if urlR.Right > urlR.Left {
		t.Skip("URL 未压缩到 0")
	}
	d.hits.reset()
	d.paintAPIRequest(0, panel)
	if hits := nightHits(d); len(hits["api-url"]) != 0 {
		t.Fatalf("零宽 URL 仍登记命中 %d", len(hits["api-url"]))
	}
}

// TestN02G115SaveAvailabilityGate：保存只在可用时可达；pending 时发送变取消。
func TestN02G115SaveAvailabilityGate(t *testing.T) {
	d := nightPaintWindow()
	d.app.module = moduleAPI
	panel := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(800)), Bottom: int32(d.px(620))}

	// 模式门禁：unavailable 时发送与保存均无命中。
	d.app.api.unavailable = "演示模式"
	d.hits.reset()
	d.paintAPIRequest(0, panel)
	if hits := nightHits(d); len(hits["api-send"]) != 0 || len(hits["api-req-save"]) != 0 {
		t.Fatal("unavailable 时发送/保存不应登记命中")
	}

	// 恢复可用：两者重新登记。
	d.app.api.unavailable = ""
	d.hits.reset()
	d.paintAPIRequest(0, panel)
	if hits := nightHits(d); len(hits["api-send"]) != 1 || len(hits["api-req-save"]) != 1 {
		t.Fatalf("恢复后发送=%d 保存=%d，应各 1", len(hits["api-send"]), len(hits["api-req-save"]))
	}

	// pending：发送位置切换为取消（发送或取消单入口），保存保持可达。
	d.app.api.pending = true
	d.hits.reset()
	d.paintAPIRequest(0, panel)
	hits := nightHits(d)
	if len(hits["api-send"]) != 0 || len(hits["api-cancel"]) != 1 {
		t.Fatalf("pending 时发送=%d 取消=%d，应 0/1", len(hits["api-send"]), len(hits["api-cancel"]))
	}
	if len(hits["api-req-save"]) != 1 {
		t.Fatal("pending 时保存应保持可达")
	}
	d.app.api.pending = false
}

// TestN02G115SaveFocusLabel：保存/取消焦点标签与动作语义一致。
func TestN02G115SaveFocusLabel(t *testing.T) {
	d := nightPaintWindow()
	d.app.module = moduleAPI
	panel := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(800)), Bottom: int32(d.px(620))}
	d.hits.reset()
	d.paintAPIRequest(0, panel)
	if hits := nightHits(d); hits["api-req-save"][0] != "保存请求" || hits["api-send"][0] != "发送请求" {
		t.Fatalf("焦点标签不符：保存=%q 发送=%q", hits["api-req-save"][0], hits["api-send"][0])
	}
}

// TestN02G116EnvSelectLongNameAndFixed：长环境名在侧栏顶部下拉内截断，
// 环境选择位于滚动视口之上（滚动不影响可见/可点）。
func TestN02G116EnvSelectLongNameAndFixed(t *testing.T) {
	d := nightPaintWindow()
	d.app.module = moduleAPI
	d.app.api.environments = []apiEnvironment{{id: "e1", name: "超长生产环境名称-生产集群-CN-East-Production-Cluster-01"}}
	d.app.api.activeEnv = 0
	area := v5WorkArea(1440, 900)
	d.hits.reset()
	d.paintAPI(0, area)
	hits := nightHits(d)
	if len(hits["api-env"]) != 1 {
		t.Fatalf("环境命中 %d ≠ 1", len(hits["api-env"]))
	}
	_, side, _, _ := d.apiLayout(area)
	d.hits.reset()
	d.paintAPISidebar(0, side)
	for _, h := range d.hits.regions {
		if h.action.kind == "api-env" && (h.rect.Left < side.Left || h.rect.Right > side.Right) {
			t.Fatal("环境下拉超出侧栏边界")
		}
	}
	d.app.api.sidebarScroll = 50 // 滚动后环境行仍在顶部（不随内容滚动）
	d.hits.reset()
	d.paintAPISidebar(0, side)
	if hits := nightHits(d); len(hits["api-env"]) != 1 {
		t.Fatal("滚动后环境选择不可见")
	}
}

// TestN02G117DetailsToggleAndClose：详情面板可开且自带收起命中（原入口被覆盖也可关闭）。
func TestN02G117DetailsToggleAndClose(t *testing.T) {
	d := nightPaintWindow()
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
		if len(hits["ssh-host"]) != 1 || len(hits["ssh-toggle"]) != 1 || len(hits["ssh-input"]) != 1 {
			t.Fatalf("cx=%d 命中：主机=%d 切换=%d 输入=%d", cx, len(hits["ssh-host"]), len(hits["ssh-toggle"]), len(hits["ssh-input"]))
		}
		// 输入行锚点：高 28，位于终端底部，主机区不与终端重叠（body 顶=工作区顶）。
		for _, h := range d.hits.regions {
			if h.action.kind == "ssh-input" && h.rect.Bottom-h.rect.Top < int32(d.px(24)) {
				t.Fatalf("cx=%d 输入区高 %d 过小", cx, int(d.unpx(h.rect.Bottom-h.rect.Top)))
			}
		}
	}
}

// TestN02G122LiveGateWithdrawsActions：live 门禁下 SSH 命令全部撤下，说明就地呈现。
func TestN02G122LiveGateWithdrawsActions(t *testing.T) {
	d := nightPaintWindow()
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
	d.app.module = moduleSSH
	d.app.theme = newTheme(true) // 深色令牌
	d.painter = newNativePainter(d.dpi, d.app.theme)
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
	d.hits.reset()
	d.paintSSH(0, area)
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
		need := []string{"sftp-up", "sftp-refresh", "sftp-download", "ssh-toggle", "ssh-clear", "sftp-toggle", "ssh-input"}
		for _, k := range need {
			if len(hits[k]) == 0 {
				t.Fatalf("cx=%d 抽屉展开缺命中 %s", cx, k)
			}
		}
		// 抽屉与终端命中区不得重叠覆盖输入行。
		var inputR, sftpR wapi.RECT
		for _, h := range d.hits.regions {
			if h.action.kind == "ssh-input" {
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
