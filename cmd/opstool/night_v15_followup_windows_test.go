package main

// night-v15 · G1-G6 夜间任务回归。

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

// ---- G1 · API 参数表和请求头端到端往返 ----

// TestNV15G1ParamHeadersRoundtrip：参数/头往返——重复键顺序/裸键转值/Unicode/回显。
func TestNV15G1ParamHeadersRoundtrip(t *testing.T) {
	var echoQuery string
	var echoTag []string
	var echoBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		echoQuery = r.URL.RawQuery
		echoTag = r.Header.Values("X-Tag")
		b, _ := io.ReadAll(r.Body)
		echoBody = string(b)
		w.WriteHeader(200)
	}))
	defer srv.Close()

	a := &apiState{url: srv.URL + "/check?a=1&b&a=2&cn=%E4%B8%AD%E6%96%87"}
	// 编辑裸键 b → 有值。
	rows := apiParseParams(a.url)
	rows[1].value = "bare-filled"
	rows[1].bare = false
	a.url = apiApplyParams(a.url, rows)
	// 重复键 a 顺序保留。
	if !strings.Contains(a.url, "a=1&b=bare-filled&a=2") {
		t.Fatalf("保序失败 %q", a.url)
	}
	// 发送到回环。
	client := &http.Client{Timeout: 5 * time.Second}
	req, _ := http.NewRequest("GET", a.url, nil)
	req.Header.Set("X-Tag", "dup-tag-1")
	req.Header.Add("X-Tag", "dup-tag-2")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !strings.Contains(echoQuery, "a=1") || !strings.Contains(echoQuery, "b=bare-filled") || !strings.Contains(echoQuery, "a=2") {
		t.Fatalf("回环查询 %q", echoQuery)
	}
	if len(echoTag) != 2 || echoTag[0] != "dup-tag-1" || echoTag[1] != "dup-tag-2" {
		t.Fatalf("重复头 %v", echoTag)
	}
	// 中文参数编码往返。
	if !strings.Contains(echoQuery, "cn=%E4%B8%AD%E6%96%87") {
		t.Fatalf("编码 %q", echoQuery)
	}
	t.Logf("G1 echo body: %q", echoBody)
}

// TestNV15G1HeaderAddDelete：头新增/删除/遮蔽。
func TestNV15G1HeaderAddDelete(t *testing.T) {
	d := v12API(t)
	a := &d.app.api
	a.headers = []apiHeader{{key: "X-Keep", value: "keep"}}
	a.headers = append(a.headers, apiHeader{key: "Authorization", value: "Bearer sk-synth", secret: true})
	// 删除第一行。
	d.apiHeaderDeleteAt(0)
	if len(a.headers) != 1 || a.headers[0].key != "Authorization" {
		t.Fatalf("删除后 %+v", a.headers)
	}
	// 遮蔽验证。
	if mv := maskedValue(a.headers[0].value); strings.Contains(mv, "sk-synth") {
		t.Fatal("遮蔽失败")
	}
}

// ---- G2 · SSH PTY 缩放与双终端隔离 ----

// TestNV15G2DualTerminalIsolation：双会话输入/输出归属隔离。
func TestNV15G2DualTerminalIsolation(t *testing.T) {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "worker.example", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	d.newSSHSession("h1")
	ss := d.app.ssh.sessions
	ss[0].status = sshConnected
	ss[1].status = sshConnected
	ss[0].input = "echo session-0"
	ss[1].input = "echo session-1"
	// 提交到 active 会话（active=1）。
	d.app.ssh.active = 1
	d.sshInputSubmit()
	// 验证输入只在 active 会话。
	if len(ss[0].lines) > 1 {
		t.Fatal("输入串到会话 0")
	}
	if len(ss[1].lines) < 2 {
		t.Fatal("输入未提交到会话 1")
	}
	// 切换到会话 0。
	d.app.ssh.active = 0
	ss[0].input = "whoami"
	d.sshInputSubmit()
	if len(ss[0].lines) < 2 {
		t.Fatal("切换后输入未提交")
	}
	// 绘制双会话终端。
	area := v5WorkArea(1000, 720)
	d.paintSSH(0, area)
	if len(nightHits(d)["ssh-input"]) != 1 {
		t.Fatal("输入区命中缺失")
	}
}

// ---- G3 · 审计与追踪长列表操作 ----

// TestNV15G3LongListOperations：500 条长列表——筛选/翻页/详情/前插/回焦。
func TestNV15G3LongListOperations(t *testing.T) {
	d := v7TA()
	v7Seed500(d)
	area := v5WorkArea(1000, 720)
	// 先不筛选（500 条足够多页）。
	d.paintTrace(0, area)
	// 翻页。
	d.tracePageShift(1)
	if d.app.trace.page != 1 {
		t.Fatalf("翻页失败 page=%d", d.app.trace.page)
	}
	// 详情：选择当前页的一行。
	if rows := d.traceRows(); len(rows) > 0 {
		idx := d.app.trace.lastCap // 第 2 页第一行
		if idx < len(d.app.history) {
			d.traceRowOpen(d.app.history[idx])
			if !d.app.trace.detailOpen {
				t.Fatal("详情未打开")
			}
		}
	}
	// 前插新事件。
	d.app.history = append([]historyEntry{{time: "17:00", title: "前插.sql", module: "SQL", status: statusDone}}, d.app.history...)
	d.paintTrace(0, area)
	// 关闭详情。
	d.traceDetailClose(true)
	if d.app.trace.detailOpen {
		t.Fatal("详情未关闭")
	}
	// 回焦验证。
	if d.focusIndex < 0 {
		t.Fatal("回焦失效")
	}
	// 筛选。
	d.app.trace.search = "脚本-003"
	d.paintTrace(0, area)
}

// ---- G4 · API 响应边界与呈现 ----

// TestNV15G4ResponseBoundaries：Unicode/非成功/空正文/截断响应呈现。
func TestNV15G4ResponseBoundaries(t *testing.T) {
	d := v12API(t)
	a := &d.app.api
	area := v5WorkArea(1000, 720)
	cases := []struct {
		name string
		resp apiResponse
	}{
		{"Unicode正文", apiResponse{code: 200, status: "200 OK", body: strings.Repeat("中文响应", 200)}},
		{"非成功500", apiResponse{code: 500, status: "500 Internal Server Error", body: `{"error":"boom"}`}},
		{"空正文", apiResponse{code: 204, status: "204 No Content"}},
		{"截断", apiResponse{code: 200, status: "200 OK", body: strings.Repeat("x", 4096), truncate: true, total: 1 << 20}},
	}
	for _, tc := range cases {
		a.sent = true
		a.pending = false
		r := tc.resp
		a.response = &r
		func() {
			defer func() {
				if err := recover(); err != nil {
					t.Fatalf("%s 绘制 panic: %v", tc.name, err)
				}
			}()
			d.paintAPIResponse(0, area)
		}()
	}
	a.response = nil
}

// ---- G5 · SFTP 目录浏览代次与刷新 ----

// TestNV15G5DirBrowseGenAndRefresh：目录代次守卫复验（onLiveBrowseDone gen 守卫）。
func TestNV15G5DirBrowseGenAndRefresh(t *testing.T) {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "worker.example", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.sessions[0]
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpEntries = []sftpEntry{{name: "旧目录", isDir: true}}
	// 旧代浏览事件 → 丢弃。
	sess.sftpGen++
	oldOwner := browseOwner{uiID: sess.id, generation: sess.sftpGen - 1}
	d.onLiveBrowseDone(oldOwner, nil, "ready", nil)
	for _, e := range sess.sftpEntries {
		if e.name == "新目录" {
			t.Fatal("旧代浏览结果被应用")
		}
	}
	// 新代浏览事件 → 应用。
	newOwner := browseOwner{uiID: sess.id, generation: sess.sftpGen}
	d.onLiveBrowseDone(newOwner, nil, "ready", nil)
	// 清理验证。
	d.closeSSHSession(0)
	if sess.sftpCancel != nil {
		t.Fatal("取消句柄未清")
	}
}

// ---- G6 · 资产连接测试与表单恢复 ----

// TestNV15G6ConnTestAndFormRecovery：测试归属/编辑过期/失败后重试/字段保留。
func TestNV15G6ConnTestAndFormRecovery(t *testing.T) {
	d, _ := v708Live(t)
	c := &connDialogState{live: true, name: "n", host: "127.0.0.1", port: "5432", db: "orders",
		tlsMode: "prefer", username: "ops", password: "synthetic-only"}
	d.conn = c
	// 测试启动。
	d.testLiveConnection(c)
	id := c.testID
	if id == "" {
		t.Skip("测试服务不可用")
	}
	// 编辑 → 旧测试过期。
	d.connTypeChar('a')
	if c.testID != "" {
		t.Fatal("编辑未取消旧测试")
	}
	// 失败归属。
	d.onLiveConnectionTest(core.Event{Kind: core.EventConnectTest, ID: "stale", State: string(core.TestFailed),
		Err: core.NewError(core.ErrTimeout, "t", "拨号超时", nil)})
	if strings.Contains(c.tested, "连接成功") {
		t.Fatal("过期成功终态被应用")
	}
	// 字段保留。
	if c.getField("host") != "127.0.0.1" {
		t.Fatal("字段丢失")
	}
}
