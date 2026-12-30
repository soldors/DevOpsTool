package main

// V806/V808 · 检索详情可达与表单可靠性回归（GLM 本线）。

import (
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
)

// TestV806G631PreviewPath：长脱敏摘要的限长预览路径。
func TestV806G631PreviewPath(t *testing.T) {
	long := strings.Repeat("摘要行内容", 500) // 超长单行
	got := auditDetailPreview(long, 120)
	if len([]rune(got)) != 121 || !strings.HasSuffix(got, "…") {
		t.Fatalf("预览未限长 %d", len([]rune(got)))
	}
	if got := auditDetailPreview("", 120); got != "（空摘要）" {
		t.Fatalf("空摘要 %q", got)
	}
	if got := auditDetailPreview("  \n 首行内容 \n 第二行", 120); got != "首行内容" {
		t.Fatalf("首行提取 %q", got)
	}
}

// TestV806G632CopySummary：复制摘要（注入剪贴板，验证文本与反馈）。
func TestV806G632CopySummary(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	d.app.module = moduleAudit
	d.app.history = []historyEntry{{
		time: "14:59:42", title: "打开查询", target: "orders-prod", module: "SQL",
		status: statusDone, elapsed: 48 * time.Millisecond, detail: "SELECT count(*) /* sk-fixture */",
	}}
	d.auditRowOpen(d.app.history[0])
	area := v5WorkArea(1000, 720)
	d.paintAudit(0, area)
	// 注入剪贴板。
	var captured string
	saved := clipboardWriter
	clipboardWriter = func(owner uintptr, text string) bool { captured = text; return true }
	defer func() { clipboardWriter = saved }()
	d.dispatch(act("audit-copy-summary", "", 0))
	for _, need := range []string{"14:59:42", "打开查询", "orders-prod", "48 ms"} {
		if !strings.Contains(captured, need) {
			t.Fatalf("复制内容缺 %q: %q", need, captured)
		}
	}
	// Legacy detail must not be copied, even if it includes SQL or a secret.
	if strings.Contains(captured, "sk-") || strings.Contains(captured, "SELECT") {
		t.Fatal("复制泄漏秘密样例")
	}
	// 未打开详情时拒绝。
	d.auditDetailClose(false)
	d.paintAudit(0, area)
	if d.auditCopySummary() {
		t.Fatal("未打开详情不应复制")
	}
}

// TestV806G626KeyboardFilterPaging：筛选输入与翻页可键盘完成（焦点链）。
func TestV806G626KeyboardFilterPaging(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	v7Seed500(d)
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintTrace(0, area)
	found := map[string]bool{}
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok {
			found[r.action.kind] = true
		}
	}
	// 第 1 页：上一页禁用（未登记），下一页/搜索/门槛可聚焦。
	for _, k := range []string{"trace-search", "trace-threshold", "trace-page-next"} {
		if !found[k] {
			t.Fatalf("键盘焦点链缺 %s", k)
		}
	}
	d.tracePageShift(1)
	d.hits.reset()
	d.paintTrace(0, area)
	found = map[string]bool{}
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok {
			found[r.action.kind] = true
		}
	}
	if !found["trace-page-prev"] {
		t.Fatal("第 2 页缺上一页焦点")
	}
}

// TestV806G627CNSearchClip：中文/长目标搜索时的截取与命中。
func TestV806G627CNSearchClip(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	long := strings.Repeat("长目标内容", 40)
	d.app.history = []historyEntry{
		{title: "中文脚本.sql", target: long, module: "SQL", status: statusDone},
		{title: "另一条", target: "x", module: "SQL", status: statusDone},
	}
	d.app.trace.search = "中文脚本"
	if rows := d.traceRows(); len(rows) != 1 {
		t.Fatalf("中文搜索 %d", len(rows))
	}
	d.app.trace.search = string([]rune(long)[:20]) // rune 切片，避免截断中文
	if rows := d.traceRows(); len(rows) != 1 {
		t.Fatalf("长目标前缀搜索 %d", len(rows))
	}
}

// TestV806G628LastPageFilteredFocus：筛除最后一页后的焦点恢复（回搜索）。
func TestV806G628LastPageFilteredFocus(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = v6TARows()
	area := v5WorkArea(1000, 720)
	d.app.trace.search = "订单状态"
	d.hits.reset()
	d.paintTrace(0, area)
	d.traceRowOpen(d.traceRows()[0])
	d.app.trace.search = "无匹配关键字xyz"
	d.hits.reset()
	d.paintTrace(0, area)
	d.traceDetailClose(true)
	d.hits.reset()
	d.paintTrace(0, area)
	searchIdx, chain := -1, 0
	for i := range d.hits.regions {
		h := &d.hits.regions[i]
		if !h.focus {
			continue
		}
		if h.action.kind == "trace-search" && searchIdx < 0 {
			searchIdx = chain
		}
		chain++
	}
	if d.focusIndex != searchIdx {
		t.Fatalf("回焦 %d ≠ 搜索 %d", d.focusIndex, searchIdx)
	}
}

// TestV808G653G654SameNameAndFormOrder：重名资产身份与表单字段顺序。
func TestV808G653G654SameNameAndFormOrder(t *testing.T) {
	d, wb := v708Live(t)
	for i, host := range []string{"db-a.example", "db-b.example"} {
		if err := wb.assets.Save(assets.Record{
			ID: core.AssetID("dup" + string(rune('1'+i))), Name: "同名资产 " + string(rune('A'+i)),
			Environment: core.EnvTesting, Driver: core.DriverPostgres,
			Host: host, Port: 5432, Database: "orders", CredentialRef: "cred://x", TLSMode: core.TLSPrefer,
		}); err != nil {
			t.Fatal(err)
		}
	}
	d.editLiveConnection("dup1")
	if d.conn == nil || d.conn.host != "db-a.example" {
		t.Fatal("dup1 字段不符")
	}
	d.editLiveConnection("dup2")
	if d.conn == nil || d.conn.host != "db-b.example" {
		t.Fatal("重名资产字段串入")
	}
	keys := []string{}
	for _, f := range connFields(d.conn) {
		keys = append(keys, f.key)
	}
	if strings.Join(keys, ",") != "name,host,port,db,username,password,driver" {
		t.Fatalf("live 表单字段顺序 %v", keys)
	}
}

// TestV808G659G660TestReentryAndExpiry：测试重入阻断与编辑过期（复跑）。
func TestV808G659G660TestReentryAndExpiry(t *testing.T) {
	d, _ := v708Live(t)
	c := &connDialogState{live: true, name: "n", host: "127.0.0.1", port: "5432", db: "orders", tlsMode: core.TLSPrefer, username: "ops", password: "synthetic-only"}
	d.conn = c
	d.testLiveConnection(c)
	id := c.testID
	if id == "" {
		t.Skip("测试服务不可用")
	}
	c.tested = "正在测试连接…"
	d.testLiveConnection(c) // 重入阻断
	if c.testID != id {
		t.Fatal("重入改变句柄")
	}
	// 编辑字段使旧测试过期。
	d.connTypeChar('a')
	if c.testID != "" || c.tested != "" {
		t.Fatalf("编辑未使测试过期 %q/%q", c.testID, c.tested)
	}
}

// TestV808G665CountsAndVersions：新增/编辑/取消保持资产数与版本（store 语义）。
func TestV808G665CountsAndVersions(t *testing.T) {
	d, wb := v708Live(t)
	before := len(wb.assets.List())
	c := &connDialogState{title: "t", live: true, id: core.AssetID(core.NewAssetID()), name: "新增资产", host: "127.0.0.1", port: "5432",
		db: "orders", tlsMode: core.TLSPrefer, readOnly: true, username: "ops", password: "synthetic-only"}
	d.conn = c
	rec, fields, err := c.connectionInput()
	if err != nil {
		t.Fatal(err)
	}
	if err := wb.persistConnection(rec, fields); err != nil {
		t.Fatal(err)
	}
	c.id = rec.ID // 编辑同 ID（connectionInput 以 c.id 作为记录 ID）
	if len(wb.assets.List()) != before+1 {
		t.Fatal("新增后数量不符")
	}
	// 编辑同 ID：数量不变。
	c.setField("db", "orders2")
	rec2, fields2, err := c.connectionInput()
	if err != nil {
		t.Fatal(err)
	}
	if err := wb.persistConnection(rec2, fields2); err != nil {
		t.Fatal(err)
	}
	if len(wb.assets.List()) != before+1 {
		t.Fatal("编辑产生重复记录")
	}
	if got, ok := wb.assets.Get(rec.ID); !ok || got.Database != "orders2" {
		t.Fatal("编辑未生效")
	}
}
