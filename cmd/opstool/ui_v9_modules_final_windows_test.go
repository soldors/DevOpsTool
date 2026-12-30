package main

// V906 · G811–G860 审计与追踪检索及安全摘要复制。
// V908 · G861–G910 连接资产保存、编辑与实机表单。
// V910 · G911–G960 非 SQL 联调和关窗验收。

import (
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
)

// TestV906CopySummarySafe：复制摘要仅含安全字段（结构边界）。
func TestV906CopySummarySafe(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	d.app.module = moduleAudit
	d.app.history = []historyEntry{{
		time: "10:00", title: "查询", target: "t", module: "SQL",
		status: statusDone, elapsed: 5 * time.Millisecond, detail: "SELECT 1",
	}}
	d.auditRowOpen(d.app.history[0])
	var captured string
	saved := clipboardWriter
	clipboardWriter = func(owner uintptr, text string) bool { captured = text; return true }
	defer func() { clipboardWriter = saved }()
	if !d.auditCopySummary() {
		t.Fatal("复制失败")
	}
	for _, banned := range []string{"password=", "credential:", "Bearer "} {
		if strings.Contains(strings.ToLower(captured), strings.ToLower(banned)) {
			t.Fatalf("复制泄漏 %q", banned)
		}
	}
	t.Logf("captured=%q", captured)
}

// TestV906PagingFilterReset：筛选变更归零分页。
func TestV906PagingFilterReset(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	v7Seed500(d)
	area := v5WorkArea(1000, 720)
	d.paintTrace(0, area)
	d.tracePageShift(2)
	d.app.trace.search = "脚本-001"
	d.paintTrace(0, area)
	if d.app.trace.page != 0 {
		t.Fatalf("筛选变更页未归零 %d", d.app.trace.page)
	}
}

// TestV908AssetEditByID：按 AssetID 编辑不串。
func TestV908AssetEditByID(t *testing.T) {
	d, wb := v708Live(t)
	for _, r := range []assets.Record{
		{ID: "e1", Name: "编辑 A", Environment: core.EnvTesting, Driver: core.DriverPostgres, Host: "a.example", Port: 5432, CredentialRef: "cred://a", TLSMode: core.TLSPrefer},
		{ID: "e2", Name: "编辑 B", Environment: core.EnvTesting, Driver: core.DriverPostgres, Host: "b.example", Port: 5433, CredentialRef: "cred://b", TLSMode: core.TLSPrefer},
	} {
		if err := wb.assets.Save(r); err != nil {
			t.Fatal(err)
		}
	}
	d.editLiveConnection("e1")
	if d.conn.host != "a.example" {
		t.Fatal("e1 字段不符")
	}
	d.editLiveConnection("e2")
	if d.conn.host != "b.example" {
		t.Fatal("e2 字段串入")
	}
}

// TestV910AllModuleZeroResource：五模块零资源路径（终验）。
func TestV910AllModuleZeroResource(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	d.app.history = nil
	d.app.assets = nil
	for _, m := range []module{moduleAPI, moduleSSH, moduleTrace, moduleAudit, moduleAssets} {
		d.app.module = m
		d.app.ssh.hosts = nil
		nightResetSSH(d)
		area := v5WorkArea(1000, 720)
		d.hits.reset()
		func() {
			defer func() {
				if err := recover(); err != nil {
					t.Fatalf("%v 零资源绘制 panic", m)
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
}
