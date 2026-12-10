package main

// G82 · 页头/工具带统一度量回归：五个模块的页头高度、左右内边距、
// 标题/副标题行和工具带控件几何必须来自同一组常量（ui_v4_modules_metrics）。

import "testing"

func TestG82ContextMetricsFrozen(t *testing.T) {
	if uiV4ContextHeight != 64 {
		t.Errorf("页头高 %d，期望 64（ui-design-spec 目标条）", uiV4ContextHeight)
	}
	if uiV4ContextPadX != 20 {
		t.Errorf("页头内边距 %d，期望 20", uiV4ContextPadX)
	}
	if uiV4TitleY != 10 || uiV4TitleH != 30 {
		t.Errorf("标题行 %d/%d，期望 10/30", uiV4TitleY, uiV4TitleH)
	}
	if uiV4SubY != 40 || uiV4SubH != 18 {
		t.Errorf("副标题行 %d/%d，期望 40/18", uiV4SubY, uiV4SubH)
	}
	if uiV4ToolbarH != 48 {
		t.Errorf("工具带 %d，期望 48", uiV4ToolbarH)
	}
	if uiV4ControlY != 10 || uiV4ControlH != 28 {
		t.Errorf("工具带控件 %d/%d，期望 10/28", uiV4ControlY, uiV4ControlH)
	}
}

func TestG82SidebarMetricsFrozen(t *testing.T) {
	// 第 1 批 UI 优化：API 侧栏对齐 SQL 对象浏览器（sidebarDefault / sidebarCompact）。
	if uiV4SidebarAPI != 268 {
		t.Errorf("API 侧栏 %d，期望 268（对齐 SQL sidebarDefault）", uiV4SidebarAPI)
	}
	if uiV4SidebarAPINarrow != 208 {
		t.Errorf("API 窄侧栏 %d，期望 208（对齐 SQL sidebarCompact）", uiV4SidebarAPINarrow)
	}
	if uiV4SidebarSSH != 220 {
		t.Errorf("SSH 侧栏 %d，期望 220", uiV4SidebarSSH)
	}
}

// TestG82ToolbarBandConsistency 工具带几何自洽：控件行 10+28+10=48。
func TestG82ToolbarBandConsistency(t *testing.T) {
	if uiV4ControlY+uiV4ControlH+uiV4ControlY != uiV4ToolbarH {
		t.Fatalf("工具带不自洽：%d+%d+%d ≠ %d",
			uiV4ControlY, uiV4ControlH, uiV4ControlY, uiV4ToolbarH)
	}
	// 页头自洽：标题 10+30 与副标题 40+18 均落在 64 内。
	if uiV4TitleY+uiV4TitleH > uiV4SubY || uiV4SubY+uiV4SubH > uiV4ContextHeight {
		t.Fatal("页头行高溢出")
	}
}

