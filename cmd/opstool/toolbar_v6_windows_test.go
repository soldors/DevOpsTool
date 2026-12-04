package main

// 工具栏 v6 回归：状态文案去重、连接/数据库/超时下拉、切库联动、芯片只读。

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV6ToolbarStatusSinglePrefix(t *testing.T) {
	d, s := v4TestSession()
	_ = s
	d.painter = newNativePainter(96, newTheme(false))
	d.app.theme = newTheme(false)
	label := d.wsToolbarStatus()
	if strings.Count(label, "UTF-8") != 1 || strings.Count(label, "LF")+strings.Count(label, "CRLF") != 1 {
		t.Fatalf("状态文案重复: %q", label)
	}
	if !strings.Contains(label, "第 1 行") {
		t.Fatalf("状态缺少行列: %q", label)
	}
}

func TestV6ToolPopupItemsAndChoose(t *testing.T) {
	d, s := v4TestSession()
	d.painter = newNativePainter(96, newTheme(false))
	root := s.explorer.nodes[explorerRootID("pg1")]
	db := s.explorer.nodes[root.children[0]]
	s.assetID = "pg1"
	s.explorer.nodes[root.id].children = append(s.explorer.nodes[root.id].children, db.id)
	root.open = true

	connItems := d.toolPopupItems("conn")
	if len(connItems) == 0 {
		t.Fatal("连接下拉为空")
	}
	for _, it := range connItems {
		if strings.HasSuffix(strings.TrimSpace(it.sub), "/") {
			t.Fatalf("副标题残留斜杠: %q", it.sub)
		}
		if it.badge == "" {
			t.Fatalf("缺少驱动徽章: %+v", it)
		}
	}
	dbItems := d.toolPopupItems("db")
	if len(dbItems) == 0 {
		t.Fatal("数据库下拉为空")
	}
	dbName := dbItems[0].value
	d.selectQueryDatabase(s, dbName)
	if s.queryDatabase != dbName {
		t.Fatalf("切库失败: %q", s.queryDatabase)
	}
	timeoutItems := d.toolPopupItems("timeout")
	// 新增「不限（不设执行超时）」后共 4 项。
	if len(timeoutItems) != 4 {
		t.Fatalf("超时项数量 %d", len(timeoutItems))
	}
	// 连接选择：写入会话并清空库上下文。
	d.toolPopup = toolPopup{open: true, kind: "conn", items: connItems}
	d.toolPopupChoose(0)
	if s.assetID == "" {
		t.Fatal("连接选择未生效")
	}
	// 超时选择。
	d.toolPopup = toolPopup{open: true, kind: "timeout", items: timeoutItems}
	d.toolPopupChoose(2)
	if d.app.sqlTimeoutSec != 300 {
		t.Fatalf("超时未生效: %d", d.app.sqlTimeoutSec)
	}
}

// TestV6ChipNotInteractive 顶部芯片不再是连接选择入口。
func TestV6ChipNotInteractive(t *testing.T) {
	d, s := v4TestSession()
	edge := d.px(268)
	surface, _, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)})
	d.hits.reset()
	d.paintSessionBar(surface.dc, d.layout)
	for _, r := range d.hits.regions {
		if r.action.kind == "conn-open" || r.action.kind == "sql-target-info" {
			t.Fatal("顶部芯片仍注册了连接选择命中")
		}
	}
	_ = s
}
