# API 调试工作台 V41

对齐 SQL 查询工作台的 API 调试界面，分两阶段落地。

## 阶段一：布局与交互

- 左侧栏：`API 集合` 标题栏 + 刷新/新建集合/新建请求；环境行与搜索框；底部 `集合 / 历史 / 环境` 页签。
- 集合树：单击集合仅选中；20×20 箭头命中区由实际缩进中心反推；双击集合展开/折叠，双击请求打开/切换；选中行只使用 `AccentSoft`，不再绘制左侧蓝色竖条；长名称支持横向滚动和悬停全名 Tooltip。
- 右侧：请求标签栏（切换/关闭/`*` 脏点）、环境胶囊、`+ 新建请求`；请求与响应卡片；可拖拽 Splitter（默认 52%，限制 28%–74%）；认证并入 `参数 | 请求头 | 请求体 | 认证` 子页签基线。
- 新建请求默认 `GET`；方法按动词语义着色；底部状态栏展示 `环境 · 认证 | 空闲 / 发送中 (xx ms)`。
- 已踩坑封堵：
  - 浮层统一走 `openToolPopup` → `workAreaAtPoint`（`MonitorFromRect`），不使用 `monitorFromPoint` 指针或原生 `TrackPopupMenu`。
  - 侧栏/响应滚动条使用 SetCapture/ReleaseCapture，按下即置 `apiScrollPressed`，拖动/抬起不会穿透选中行。
  - WM_SETCURSOR 按命中区设置 I-beam / Hand / SizeWE / Arrow。
  - 请求/响应/滚动坐标以绘制矩形为唯一来源，旧版表单沿用既有 modal 坐标修复。
  - live 请求使用 30s 可配置超时、`requestID + runID` 归属，取消/切标签后的迟到响应被丢弃。
  - 新增 API GDI 压测，60 次重绘句柄净增长 0。

## 阶段二：代码视图与高频工具

- 请求体/响应正文 JSON 格式化/压缩；非法 JSON 保留原文并 toast。
- 轻量 JSON/XML 词法高亮（键/字符串/数字/布尔/null、标签/属性值），深浅主题使用语义色；行号与自动换行开关；大正文按行裁剪。
- 响应工具栏：格式化、复制正文、导出（原子写）、详情；HTTP 状态徽章、耗时、体积。
- 快捷键：`Ctrl+Enter` 发送、`Ctrl+S` 保存、`Esc` 关闭浮层/弹窗或取消发送。

## V41.1 侧栏与 SQL 对象浏览器对齐

- 标题栏：短蓝色竖标 + `panelTitle` 字号；刷新在左、新建在右，`+` 打开 `monitorWorkArea` 轻量菜单（新建请求 / 新建集合）。
- 删除搜索框上方的重复环境下拉，恢复「标题行 → 搜索框 → 集合树」三段式；搜索框复用 SQL 的 29px 高度、7px 圆角、边框与内边距。
- 集合行：左右 7px 留白的 `AccentSoft` 胶囊，行高 28px、图标 14px、数量徽标与 SQL `v4CountPill` 同款；请求行缩进 26px；无左侧蓝竖条。
- 底部页签：复用 SQL `v4TabRect` 三段胶囊，选中态 `AccentSoft` + 边框，未选中 hover，带小图标。
- 右侧：认证下拉增加右侧内边距；响应工具条与 `正文 | 响应头` 合并到同一行，窄宽时收纳行号/换行。

## 回归

- `TestV41SidebarHeaderAndFooterAlignment`
- `TestV41RightSideSpacing`
- `TestV41SelectedCollectionCapsulePixels`


- `TestV41NewRequestDefaultsGET`
- `TestV41CollectionClickSelectsOnlyAndArrowGeometry`
- `TestV41SplitterDragChangesRequestWidth`
- `TestV41SidebarScrollbarDoesNotSelectRow`
- `TestV41LateResponseAndCancelIsolation`
- `TestV41RequestTabsSwitchCloseAndDirty`
- `TestV41PopupsUseMonitoredWorkArea`
- `TestV41CursorMappingAndResponseToolbar`
- `TestV41APIWorkbenchGDIHandleNoLeak`
- `TestV41JSONFormatAndHighlight`
- `TestV41XMLHighlight`
- `TestV41ResponseCopy`
- `TestV41ResponseExportAndBadge`
- `TestV41APIShortcutMapping`

## 验证

```powershell
go vet ./...
go test ./internal/...
go test ./cmd/opstool
.\scripts\build.ps1 -Arch all
dist/OpsTool-Demo-x64.exe -smoke -module api
dist/OpsTool-Demo-x86.exe -smoke -module api
```
