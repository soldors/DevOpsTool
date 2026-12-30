package main

// V810 · G681–G710 非 SQL 组合验收与收件对账回归（最终包）。

import (
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

// TestV810G686DraftVsResponseIsolation：另一请求草稿不串用最近一次响应。
func TestV810G686DraftVsResponseIsolation(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	d.app.module = moduleAPI
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{
		{id: "r1", name: "r1", method: "GET", url: "/a"},
		{id: "r2", name: "r2", method: "GET", url: "/b"},
	}}}
	a.activeColl, a.activeReq = -1, -1
	d.selectAPIRequest("c1", "r1") // 加载 r1（覆盖演示种子）
	d.mock = newMockService()
	d.sendAPI()
	resp1 := a.response
	// 切到 r2 编辑（不发送），r1 的响应归属不变（viewID 变化会清响应——预期语义）。
	d.selectAPIRequest("c1", "r2")
	if a.response != nil {
		t.Fatal("切换请求后响应未随 view 清理")
	}
	// 切回 r1：响应为空（旧响应按 view 归属不回放），草稿恢复。
	d.selectAPIRequest("c1", "r1")
	if a.url != "/a" {
		t.Fatalf("r1 内容 %q", a.url)
	}
	if resp1 != nil && a.response == resp1 {
		t.Fatal("旧响应对象被回放")
	}
}

// TestV810G688OneFailOtherContinues：两个 SFTP 下载之一失败另一会话继续可用。
func TestV810G688OneFailOtherContinues(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSSH
	ss := v704Sessions(d, 2)
	s0, s1 := ss[0], ss[1]
	s0.sftpOpen = true
	s0.sftpTrans = &sftpTransfer{name: "bad.log", pending: true, id: "t-bad", err: "permission denied"}
	s1.sftpOpen = true
	s1.sftpTrans = &sftpTransfer{name: "good.log", pending: true, id: "t-good"}
	// s0 失败终态：s0 解除 pending，s1 不受影响。
	d.onLiveTransferState(s0.id, "t-bad", "failed", nil, nil, core.NewError(core.ErrPermission, "sftp", "permission denied", nil))
	if s0.sftpTrans.pending || s0.sftpTrans.err == "" {
		t.Fatal("s0 失败终态未应用")
	}
	if s1.sftpTrans.pending != true || s1.sftpTrans.err != "" {
		t.Fatalf("s1 被波及 %+v", s1.sftpTrans)
	}
	// s1 输入仍送达。
	s1.input = "uptime"
	d.sshSubmitLineForTest()
	if len(s1.lines) < 2 {
		t.Fatal("s1 输入失效")
	}
}

// TestV810G691LongListPagingFocus：长列表后台回调期间分页与回焦稳定。
func TestV810G691LongListPagingFocus(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	v7Seed500(d)
	area := v5WorkArea(1000, 720)
	d.paintTrace(0, area)
	d.tracePageShift(1)
	rows := d.traceRows()
	d.traceRowOpen(rows[d.app.trace.lastCap]) // 第 2 页首行
	// 后台前插 200 条。
	for i := 0; i < 200; i++ {
		d.app.history = append([]historyEntry{{time: "17:00", title: "bg-" + string(rune('a'+i%26)), module: "SQL", status: statusDone}}, d.app.history...)
	}
	d.paintTrace(0, area)
	if !d.app.trace.detailOpen || d.app.trace.detail.title != rows[d.app.trace.lastCap].title {
		t.Fatal("前插压力下详情串行")
	}
	d.traceDetailClose(true)
	d.paintTrace(0, area)
	if d.focusIndex < 0 {
		t.Fatal("回焦失效")
	}
}

// TestV810G692SameNameDetailToggle：同名历史的详情开关。
func TestV810G692SameNameDetailToggle(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = []historyEntry{
		{time: "15:00:00", title: "同名.sql", target: "t", module: "SQL", status: statusDone, elapsed: 10 * time.Millisecond},
		{time: "15:00:05", title: "同名.sql", target: "t", module: "SQL", status: statusDone, elapsed: 11 * time.Millisecond},
	}
	area := v5WorkArea(1000, 720)
	d.paintTrace(0, area)
	d.traceRowOpen(d.traceRows()[0])
	d.traceDetailClose(true)
	d.paintTrace(0, area)
	d.traceRowOpen(d.traceRows()[1])
	if d.app.trace.detail.time != "15:00:05" {
		t.Fatal("同名第二条详情串行")
	}
}

// TestV810G695FormVsTestIsolation：表单编辑与实时测试结果隔离。
func TestV810G695FormVsTestIsolation(t *testing.T) {
	d, _ := v708Live(t)
	c := &connDialogState{live: true, name: "n", host: "127.0.0.1", port: "5432", db: "orders",
		tlsMode: "prefer", username: "ops", password: "synthetic-only"}
	d.conn = c
	d.testLiveConnection(c)
	id := c.testID
	if id == "" {
		t.Skip("测试服务不可用")
	}
	// 新的编辑使旧结果过期（隔离）。
	d.connTypeChar('x')
	if c.testID != "" {
		t.Fatal("旧测试未过期")
	}
	// 终态迟到：归属守卫丢弃。
	d.onLiveConnectionTest(core.Event{Kind: core.EventConnectTest, ID: string(id), State: string(core.TestSucceeded),
		Payload: &core.TestOutcome{Elapsed: 12000000, Info: &core.ServerInfo{Permission: core.PermissionReadOnly}}})
	if strings.Contains(c.tested, "连接成功") {
		t.Fatal("过期成功终态被应用")
	}
}
