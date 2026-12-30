package main

// V610 · G381–G410 并发恢复与交付验收（跨包终验）。

import (
	"strings"
	"testing"
	"time"
)

// TestV610G384ModuleScaleThemeState：切模块/缩放/主题不破坏各模块状态。
func TestV610G384ModuleScaleThemeState(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "POST", url: "/keep"}}}}
	a.activeColl, a.activeReq = 0, 0
	a.url = "/draft-keep"
	a.editField = "url"
	d.app.trace.search = "keep-trace"
	d.app.audit.search = "keep-audit"
	d.app.inventory.search = "keep-inv"
	// 切模块往返。
	for _, m := range []module{moduleSSH, moduleTrace, moduleAudit, moduleAssets, moduleAPI} {
		d.app.module = m
		d.painter = newNativePainter(d.dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d, d.painter)
	}
	// 缩放/主题。
	for _, dpi := range []int32{120, 144, 96} {
		d.dpi = dpi
		d.painter = newNativePainter(d.dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d, d.painter)
		d.paintAPIRequest(0, v5WorkArea(1000, 720))
	}
	for _, theme := range []bool{true, false} {
		d.app.theme = newTheme(theme)
		d.painter = newNativePainter(d.dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d, d.painter)
	}
	if a.url != "/draft-keep" || a.editField != "url" || a.activeReq != 0 {
		t.Fatal("API 草稿被破坏")
	}
	if d.app.trace.search != "keep-trace" || d.app.audit.search != "keep-audit" || d.app.inventory.search != "keep-inv" {
		t.Fatal("其它模块筛选被破坏")
	}
}

// TestV610G387PendingSwitchEnvReturn：发送中切页/切环境/返回后状态一致并可取消重发。
func TestV610G387PendingSwitchEnvReturn(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	d.app.module = moduleAPI
	a := &d.app.api
	a.environments = []apiEnvironment{
		{id: "e1", name: "测试", vars: []apiVar{{key: "base_url", value: "https://t.example.com"}}},
		{id: "e2", name: "生产", vars: []apiVar{{key: "base_url", value: "https://p.example.com"}}},
	}
	a.activeEnv = 0
	a.url = "{{base_url}}/health"
	d.mock = newMockService()
	d.sendAPI()
	if !a.pending {
		t.Fatal("未进入 pending")
	}
	// 切页 + 切环境 + 返回。
	d.app.module = moduleSSH
	d.cycleAPIEnv()
	d.app.module = moduleAPI
	if !a.pending {
		t.Fatal("往返后 pending 丢失")
	}
	area := v5WorkArea(1000, 720)
	d.paintAPI(0, area)
	if len(nightHits(d)["api-cancel"]) != 1 {
		t.Fatal("取消入口缺失")
	}
	d.cancelAPI()
	if a.pending {
		t.Fatal("取消失败")
	}
	// 环境已切换（下次发送用新环境），草稿 URL 未被改写。
	if a.activeEnv != 1 {
		t.Fatal("环境切换丢失")
	}
	if a.url != "{{base_url}}/health" {
		t.Fatal("草稿 URL 被改写")
	}
	// 重发走新环境解析。
	d.sendAPI()
	deadline := time.Now().Add(2 * time.Second)
	for a.pending && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if a.response == nil || a.response.code != 200 {
		t.Fatal("新环境重发失败")
	}
}

// TestV610G389LongInputPath：长输入键盘路径（多轮打字/退格内容正确）。
func TestV610G389LongInputPath(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	d.app.module = moduleAPI
	a := &d.app.api
	a.editField = "url"
	a.url = ""
	chunk := strings.Repeat("ab/", 10)
	for i := 0; i < 25; i++ {
		apiAppendAPI(a, chunk)
	}
	if want := strings.Repeat(chunk, 25); a.url != want {
		t.Fatalf("长输入不一致（len %d）", len(a.url))
	}
	// 120 次退格 = 恰好移除 4 个 chunk（每 chunk 30 字符）。
	for i := 0; i < 120; i++ {
		apiBackspace(a)
	}
	if a.url != strings.Repeat(chunk, 21) {
		t.Fatalf("退格后内容异常（len %d）", len(a.url))
	}
	// 长输入绘制（裁剪）不 panic。
	area := v5WorkArea(800, 600)
	d.paintAPIRequest(0, area)
}

// TestV610G402DoubleCloseSafety：重复关闭/窗口关闭后的异步资源安全。
func TestV610G402DoubleCloseSafety(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpTrans = &sftpTransfer{name: "a.log", pending: true}
	// 重复关闭同一会话（第二次越界安全）。
	d.closeSSHSession(0)
	d.closeSSHSession(0)
	if len(d.app.ssh.sessions) != 0 {
		t.Fatal("会话未清空")
	}
	// 重复切换详情（API）。
	d.app.module = moduleAPI
	d.dispatch(act("api-details", "", 0))
	d.dispatch(act("api-details", "", 0))
	if d.app.api.detailsOpen {
		t.Fatal("详情重复切换后应关闭")
	}
	// 关闭窗口路径：cancelSSHWork 对空会话安全（无 panic）。
	d.cancelSSHWork(&sshSession{id: 99, gen: 1})
}

// TestV610G404ZeroResourcePaths：零资源/失败/缺数据的用户路径汇总回归。
func TestV610G404ZeroResourcePaths(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	area := v5WorkArea(1000, 720)
	// API：无集合。
	d.app.module = moduleAPI
	d.app.api.collections = nil
	d.app.api.environments = nil
	d.paintAPI(0, area)
	// SSH：无主机。
	d.app.module = moduleSSH
	d.app.ssh.hosts = nil
	nightResetSSH(d)
	d.app.ssh.sessions = nil
	d.paintSSH(0, area)
	// 追踪/审计：无历史。
	d.app.module = moduleTrace
	d.app.history = nil
	d.paintTrace(0, area)
	d.app.module = moduleAudit
	d.paintAudit(0, area)
	// 资产：零资产 + 无结果筛选。
	d.app.module = moduleAssets
	d.app.assets = nil
	d.app.inventory.search = "zzz"
	d.paintAssets(0, area)
	// 失败结果呈现。
	d.app.module = moduleAPI
	d.app.api.sent = true
	d.app.api.response = &apiResponse{err: "dial tcp: refused", errKind: "network"}
	d.paintAPI(0, area)
}
