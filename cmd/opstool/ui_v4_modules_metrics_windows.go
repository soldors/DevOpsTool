package main

// G82 · 模块页头与工具带的统一度量（GLM 所属模块）。
//
// 这些常量把 paint_api / paint_ssh / paint_modules_impl 中重复出现的
// 96 DPI 逻辑值集中一处：页面头 64、左右内边距 20、标题行 10/30、
// 副标题行 40/18、工具带 48、控件行内高 28（距带顶 10）。
// 数值与基线锚点测试（ui_v4_modules_anchors）一一对应；
// 改动任一常量必须同步锚点测试与 ui-design-spec 的对应条目。

const (
	uiV4ContextHeight    = 64             // 页头（目标条）高度
	uiV4ContextPadX      = 20             // 页头/工具带左右内边距
	uiV4TitleY           = 10             // 页头标题距页头顶
	uiV4TitleH           = 30             // 页头标题高（20/26 字级）
	uiV4SubY             = 40             // 页头副标题距页头顶
	uiV4SubH             = 18             // 页头副标题高（12/18 字级）
	uiV4ToolbarH         = 48             // 工具带高度
	uiV4ControlY         = 10             // 工具带控件距带顶
	uiV4ControlH         = 28             // 工具带控件高（按钮/输入）
	uiV4SidebarAPI       = 268            // API 侧栏宽：与 SQL 对象浏览器 sidebarDefault 一致
	uiV4SidebarAPINarrow = 208            // 窄窗降级：与 SQL sidebarCompact 一致
	uiV4SidebarSSH       = sidebarDefault // SSH 主机清单宽：与 SQL/API 共用 sidebarDefault
	uiV4SidebarSSHNarrow = sidebarCompact // 紧凑窗降级：与 SQL/API 共用 sidebarCompact
	uiV5AssetsSidebar    = 210            // G-v5 资产页左侧搜索/分类宽
)

const (
	uiV4CodeLineH = 24 // 代码/正文行距（13/24 字级，ui-design-spec）
)
