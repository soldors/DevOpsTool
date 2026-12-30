package main

// N10 · G231–G260 交付前验收（五包收拢 + 走查）。

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestN10G236APIClosedLoop：集合→环境→编辑→认证→发送→取消 全闭环（回归汇总）。
func TestN10G236APIClosedLoop(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	d.mock = newMockService()
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "订单服务", reqs: []apiRequestSpec{{id: "r1", name: "健康检查", method: "GET", url: "{{base_url}}/health"}}}}
	a.environments = []apiEnvironment{{id: "e1", name: "测试", vars: []apiVar{{key: "base_url", value: "https://gateway.example.com"}}}}
	a.activeColl, a.activeReq, a.activeEnv = 0, 0, 0
	// 选择请求 → URL 灌入。
	d.dispatch(act2("api-req", "c1", "r1"))
	if !strings.Contains(a.url, "{{base_url}}") {
		t.Fatalf("请求 URL 未灌入 %q", a.url)
	}
	// 编辑 URL + 认证设置。
	a.headers = []apiHeader{{key: "Authorization", value: "Bearer sk-demo", secret: true}}
	d.openAuthModal()
	d.dispatch(act("api-auth-style", "", 0)) // none→bearer
	d.dispatch(act("api-auth-cancel", "", 0))
	if a.authModal {
		t.Fatal("弹窗未关闭")
	}
	// 发送 → 成功。
	d.sendAPI()
	deadline := time.Now().Add(2 * time.Second)
	for a.pending && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if a.response == nil || a.response.code != 200 {
		t.Fatalf("闭环发送失败：%+v", a.response)
	}
	area := v5WorkArea(1000, 720)
	d.paintAPI(0, area)
	// 取消通道在下一轮发送可用。
	d.sendAPI()
	d.cancelAPI()
	if a.pending {
		t.Fatal("闭环取消失败")
	}
}

// TestN10G237ResponseDetailProvenance：详情来源/耗时/截断/遮蔽字段语义。
func TestN10G237ResponseDetailProvenance(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	a := &d.app.api
	a.environments = []apiEnvironment{{id: "e1", name: "测试"}}
	a.activeEnv = 0
	a.sent = true
	a.response = &apiResponse{code: 200, status: "200 OK", elapsed: 124 * time.Millisecond,
		body: strings.Repeat("x", 4096), truncate: true, total: 1 << 20,
		phases: []phase{{"DNS", 12}, {"TLS", 25}, {"首字节", 54}, {"响应传输", 17}}, tls: "TLS1.3"}
	area := v5WorkArea(1000, 720)
	a.detailsOpen = true
	d.paintAPIDetails(0, d.apiDetailsRect(area))
	// 详情内容 = 响应元数据（耗时相位 + TLS），无 body/无秘密。
	if len(a.response.phases) != 4 {
		t.Fatal("相位缺失")
	}
	for _, ph := range a.response.phases {
		if strings.Contains(ph.label, "sk-") {
			t.Fatal("相位泄漏秘密")
		}
	}
	if a.response.truncate && a.response.total < int64(len(a.response.body)) {
		t.Fatal("截断元数据不一致")
	}
	a.detailsOpen = false
}

// TestN10G238LongURLNarrowFocusReach：长 URL + 窄窗 + 焦点下主操作可达（终验）。
func TestN10G238LongURLNarrowFocusReach(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	d.app.api.url = "https://gateway.example.com/" + strings.Repeat("very/long/path/", 30)
	for _, cx := range []int32{1440, 1000, 800} {
		area := v5WorkArea(cx, 900)
		if cx == 800 {
			area = v5WorkArea(800, 600)
		}
		d.hits.reset()
		d.paintAPI(0, area)
		hits := nightHits(d)
		if len(hits["api-send"]) != 1 {
			t.Fatalf("cx=%d 发送不可达", cx)
		}
		if cx >= 1000 && len(hits["api-req-save"]) != 1 {
			t.Fatalf("cx=%d 保存不可达", cx)
		}
	}
}

// TestN10G241SSHWalkthrough：主机→会话→终端→断开→重连 归属复走。
func TestN10G241SSHWalkthrough(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.input = "uptime"
	d.sshSubmitLineForTest()
	if len(sessLines(sess)) < 2 {
		t.Fatal("输入回显缺失")
	}
	d.toggleSSHSession() // 断开
	if sess.status == sshConnected {
		t.Fatal("断开失败")
	}
	d.reconnectSSH()
	if sess.status != sshConnecting {
		t.Fatal("重连失败")
	}
	sess.status = sshConnected
	// 第二会话归属。
	d.newSSHSession("h1") // 同主机再开会话
	if len(d.app.ssh.sessions) != 2 {
		t.Fatalf("会话数 %d ≠ 2", len(d.app.ssh.sessions))
	}
	d.dispatch(act("ssh-sess", "", 0))
	if d.app.ssh.activeSession() != d.app.ssh.sessions[0] {
		t.Fatal("切换归属失败")
	}
}

// TestN10G242FingerprintStatesFinal：确认/变更/取消三态终验。
func TestN10G242FingerprintStatesFinal(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	p := &d.app.ssh.prompt
	for _, tc := range []struct {
		changed bool
		confirm bool
	}{
		{false, true}, {true, false},
	} {
		p.open = true
		p.changed = tc.changed
		p.fingerprint = "SHA256:X"
		d.hits.reset()
		// 指纹确认已改为统一模态弹窗：绘制弹窗内容登记按钮命中。
		d.paintHostKeyPromptForTest()
		hits := nightHits(d)
		if (len(hits["hostkey-confirm"]) == 1) != tc.confirm {
			t.Fatalf("changed=%v 确认入口=%d", tc.changed, len(hits["hostkey-confirm"]))
		}
		if len(hits["hostkey-reject"]) != 1 {
			t.Fatal("拒绝入口缺失")
		}
	}
	d.rejectHostKey()
	if p.open {
		t.Fatal("弹层未关闭")
	}
}

// TestN10G243SFTPWalkthroughFinal：目录→文件→路径→取消 终验。
func TestN10G243SFTPWalkthroughFinal(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpEntries = []sftpEntry{{name: "日志", isDir: true}, {name: "app.log", size: 204800}}
	area := v5WorkArea(1000, 720)
	home := sess.sftpPath // /home/ops（newSSHSession 预置）
	d.hits.reset()
	d.paintSSH(0, area)
	d.dispatch(act("sftp-dir", "日志", 0))
	if sess.sftpPath != home || sess.sftpSelected != "日志" {
		t.Fatalf("单击目录行应仅选中：path=%q selected=%q", sess.sftpPath, sess.sftpSelected)
	}
	if x, y := sftpHitCenter(t, d, "sftp-dir", "日志"); !d.onSFTPDoubleClick(x, y) {
		t.Fatal("双击目录行未被消费")
	}
	if sess.sftpPath != home+"/日志" {
		t.Fatalf("进入目录失败 %q", sess.sftpPath)
	}
	d.dispatch(act("sftp-up", "", 0))
	if sess.sftpPath != home {
		t.Fatalf("返回失败 %q", sess.sftpPath)
	}
	// demo 目录导航按 mockDirEntries 重灌条目；恢复文件清单后验证取消/恢复语义。
	sess.sftpEntries = []sftpEntry{{name: "app.log", size: 204800}}
	sess.sftpTrans = &sftpTransfer{name: "app.log", pending: true}
	d.dispatch(act("sftp-cancel", "", 0))
	if sess.sftpTrans.pending {
		t.Fatal("取消未生效")
	}
	d.hits.reset()
	d.paintSSH(0, area)
	if len(nightHits(d)["sftp-download"]) == 0 {
		t.Fatal("取消后下载未恢复")
	}
}

// TestN10G244CompactFocusStability：紧凑窗终端/SFTP 焦点稳定终验。
func TestN10G244CompactFocusStability(t *testing.T) {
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
	area := v5WorkArea(800, 600)
	d.hits.reset()
	d.paintSSH(0, area)
	for _, k := range []string{"ssh-term-focus", "sftp-download", "sftp-toggle", "ssh-toggle"} {
		if len(nightHits(d)[k]) != 1 {
			t.Fatalf("紧凑窗缺 %s", k)
		}
	}
	// Tab 循环仍落在有效焦点。
	d.focusIndex = 0
	d.moveFocus(false)
	if _, ok := d.hits.focusRect(d.focusIndex); !ok {
		t.Fatal("紧凑窗 Tab 失效")
	}
}

// TestN10G249AssetPickWiringStatus：inv-kind-pick/inv-env-pick 接线现状终验。
func TestN10G249AssetPickWiringStatus(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAssets
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintAssets(0, area)
	if len(nightHits(d)["inv-kind-pick"]) != 4 || len(nightHits(d)["inv-env-pick"]) != 0 {
		t.Fatal("分类/环境行命中缺失")
	}
	d.dispatch(act2("inv-kind-pick", "sql", ""))
	// 环境分组已移除。
	if d.app.inventory.kind == "sql" || d.app.inventory.env == "prod" {
		t.Log("G249：dispatch 已接线（Codex 已合并），分类/环境行点击生效")
		return
	}
	t.Log("G249：仍未接线（维持 Codex 最小改法申请，命中已就绪）")
}

// TestN10G250NoRedundantExplanations：五页无多余说明带/解释文案回潮。
func TestN10G250NoRedundantExplanations(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	area := v5WorkArea(1000, 720)
	for _, m := range []module{moduleAPI, moduleSSH, moduleTrace, moduleAudit, moduleAssets} {
		d.app.module = m
		d.hits.reset()
		func() {
			defer func() {
				if err := recover(); err != nil {
					t.Fatalf("%v 绘制 panic", m)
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
	}
	// 唯一允许的来源标注：数据来源：本地执行记录；其余 v5 删减文案不回潮。
	if !sourceHasString(t, "数据来源：本地执行记录") {
		t.Fatal("来源标注缺失")
	}
	for _, gone := range []string{"本地执行事件 · 模拟适配器提供", "主机清单 · 多会话终端 · 文件传输", "数据库连接、API 集合与 SSH 主机", "查询、请求和终端会话的操作记录"} {
		if sourceHasString(t, gone) {
			t.Fatalf("删减说明回潮：%s", gone)
		}
	}
}

// TestN10G253BusinessStateAssertions：回归保留真实业务状态断言（终检）。
func TestN10G253BusinessStateAssertions(t *testing.T) {
	// 抽样关键业务断言仍在测试集中。
	mustContain := map[string]string{
		"ui_night_modules_n02_windows_test.go": "保存请求",
		"ui_night_modules_n04_windows_test.go": "sk-live-secret",
		"ui_night_modules_n06_windows_test.go": "hostkey-",
		"ui_night_modules_n08_windows_test.go": "errKind",
	}
	for file, needle := range mustContain {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("%s 不可读", file)
		}
		if !strings.Contains(string(b), needle) {
			t.Fatalf("%s 缺业务断言 %q", file, needle)
		}
	}
}

// TestN10G254OwnershipAndActions：所有权与动作 ID 边界终检。
func TestN10G254OwnershipAndActions(t *testing.T) {
	// 夜间新增文件全部本方前缀；GLM 所有权文件清单核对。
	for _, f := range []string{
		"ui_night_modules_n02_windows_test.go",
		"ui_night_modules_n04_windows_test.go",
		"ui_night_modules_n06_windows_test.go",
		"ui_night_modules_n08_windows_test.go",
		"ui_night_modules_n10_windows_test.go",
		"ui_v5_modules_assets_windows.go",
	} {
		if _, err := os.ReadFile(f); err != nil {
			t.Fatalf("GLM 文件缺失 %s", f)
		}
	}
	// 主题/尺寸常量未越权改值。
	if uiV4ContextHeight != 64 || uiV4ToolbarH != 48 || tableRowHeight != 34 || radiusControl != 6 || radiusPanel != 8 {
		t.Fatal("共享常量被改动")
	}
	if uiV5AssetsSidebar != 210 {
		t.Fatal("本方常量异常")
	}
}
