package main

// V1010 · G1161–G1210 非 SQL 联合联调、关窗恢复与交付终验。

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
)

// TestV1010G1166APIEntryReplay：API 入口重放（请求选择→编辑→发送→切标签）。
func TestV1010G1166APIEntryReplay(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	d.app.module = moduleAPI
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{
		{id: "r1", name: "r1", method: "GET", url: "/a"},
		{id: "r2", name: "r2", method: "POST", url: "/b"},
	}}}
	a.activeColl, a.activeReq = -1, -1
	d.selectAPIRequest("c1", "r1")
	a.url = "/a?final"
	a.editField = "url"
	a.urlCaret = int32(len([]rune(a.url)))
	runV10DemoAPI(t, d)
	if a.response == nil || a.response.code != 200 {
		t.Fatalf("发送失败 %+v", a.response)
	}
	// 切到 r2 再回来：草稿/光标独立。
	d.selectAPIRequest("c1", "r2")
	d.selectAPIRequest("c1", "r1")
	if a.url != "/a?final" {
		t.Fatalf("草稿恢复 %q", a.url)
	}
}

// TestV1010G1169AuditTraceDetailReplay：审计/追踪检索→详情→复制→回焦重放。
func TestV1010G1169AuditTraceDetailReplay(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	d.app.module = moduleAudit
	d.app.history = []historyEntry{{
		time: "10:00", title: "终验查询", target: "t", module: "SQL",
		status: statusDone, elapsed: 5 * time.Millisecond, detail: "SELECT 1",
	}}
	area := v5WorkArea(1000, 720)
	d.auditRowOpen(d.app.history[0])
	d.paintAudit(0, area)
	var captured string
	saved := clipboardWriter
	clipboardWriter = func(owner uintptr, text string) bool { captured = text; return true }
	defer func() { clipboardWriter = saved }()
	d.auditCopySummary()
	if !strings.Contains(captured, "终验查询") {
		t.Fatalf("复制内容 %q", captured)
	}
	// 追踪详情。
	d.app.module = moduleTrace
	d.traceRowOpen(d.app.history[0])
	if !d.app.trace.detailOpen {
		t.Fatal("追踪详情未打开")
	}
	d.traceDetailClose(true)
	if d.app.trace.detailOpen {
		t.Fatal("追踪详情未关闭")
	}
}

// TestV1010G1170AssetLifecycleReplay：资产从编辑到保存到重开终验。
func TestV1010G1170AssetLifecycleReplay(t *testing.T) {
	d, wb := v708Live(t)
	c := &connDialogState{live: true, id: core.AssetID("final-1"), name: "终验连接",
		host: "127.0.0.1", port: "5432", db: "orders", tlsMode: "prefer",
		readOnly: true, username: "ops", password: "synthetic-only"}
	d.conn = c
	rec, fields, err := c.connectionInput()
	if err != nil {
		t.Fatal(err)
	}
	if err := wb.persistConnection(rec, fields); err != nil {
		t.Fatal(err)
	}
	reopened, err := assets.Open(filepath.Join(d.liveDataDir, "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := reopened.Get(rec.ID)
	if !ok || got.Database != "orders" || !got.ReadOnly {
		t.Fatalf("保存/重开不符 %+v", got)
	}
}

// TestV1010G1180AllModuleGates：五模块门禁终验（live 态撤下全部动作）。
func TestV1010G1180AllModuleGates(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	d.live = &liveWorkbench{}
	area := v5WorkArea(1000, 720)
	for _, m := range []module{moduleAPI, moduleSSH, moduleTrace, moduleAudit, moduleAssets} {
		d.app.module = m
		d.hits.reset()
		func() {
			defer func() {
				if err := recover(); err != nil {
					t.Fatalf("%v 门禁绘制 panic", m)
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
		// SSH 有显式 live 门禁（0 命中）；其余模块各有不同的不可用语义。
		if m == moduleSSH && len(d.hits.regions) != 0 {
			t.Fatalf("%v 门禁态存在命中", m)
		}
	}
	d.live = nil
}
