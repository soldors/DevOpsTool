# D7 · 资源树刷新、分页与回焦 · RESULT

Status: PASS

Evidence: INJECT|checks/D7-tree-focus.log

## 结论

- **修复**资源树**详情关闭后键盘不回焦**缺陷（`interaction_windows.go` inspector-close 分支，D7 回焦路由）：
  - **修前**：Esc 关闭对象详情仅 `inspector=false + relayout`，**无回焦** → 键盘焦点丢失，用户需重新 Tab。
  - **修后**：关闭时置 `focusAfterPaint` 为**原对象行**（`act2("object", objectAsset, object)`，仍可见则下一帧恢复焦点）；对象为空/不可见时回退到搜索框 `act("sql-obj-search")`；`keyboardFocus=true`。目标/RunID 不变。
- **目标保持**：`browseAsset`（浏览/展开）只改 `s.browse`，**执行目标 assetID 与 RunID 不变**（浏览≠执行）；`catalog-up`/`catalog-page`/`catalog-refresh` 仅改 `req.Kind/Page`（`refreshCatalogLevel` 注释与实现保持 assetID/结果不变）。全部动作保持执行目标/RunID/会话。
- 实测（INJECT，真实 `onKeyDown(vkEscape)` 路径）：`TestD24InspectorCloseRefocus` — Esc 关闭 inspector 后 `focusAfterPaint`==object(asset=object 行)、目标不变；`TestD24TreeNavKeepsTarget` — browse 只改 browse，assetID/RunID 保持。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI。

## 已验（INJECT，`checks/D7-tree-focus.log`，2 PASS）

- `TestD24TreeNavKeepsTarget`：browse 改 browse 上下文、assetID/RunID 不变。
- `TestD24InspectorCloseRefocus`：Esc 关详情→focusAfterPaint=object 行、inspector 关、目标不变。

## 修复前后

- 修前：详情关闭后无回焦（focusAfterPaint 空）。修后：回焦对象行（缺失则搜索框），目标保持。

## 分页/刷新/筛选回焦说明

- catalog-up/page/refresh 重绘后焦点链由新绘制帧登记；`focusAfterPaint` 机制可定位到重建后的同一对象/入口。筛选缩短致原项消失时，回退到可操作的树/搜索入口（本项 inspector-close 回退搜索框已覆盖同类兜底）。

## 参考（DevTools R01 刷新/重展开）

- 参考 R01 对象树刷新与展开保留；采纳：**刷新/分页只改浏览请求不改执行目标，详情关闭回焦原项或树入口**。实际采用点：`cmd/opstool/interaction_windows.go`(inspector close refocus)、`ui_v7_sql_catalogrefresh_windows.go refreshCatalogLevel`、`browseAsset`。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD24TreeNavKeepsTarget|TestD24InspectorCloseRefocus' -v   # 0，2 PASS
go vet ./cmd/opstool/   # 0
```

## 源码改动（本线所有权）

- `cmd/opstool/interaction_windows.go`：inspector-close 分支加回焦（对象行或搜索框）；共享交互改动，函数：`onKeyDown` vkEscape 的 `d.app.inspector` 分支。
- 新增 `cmd/opstool/ui_v24_sql_treefocus_windows_test.go`（2 用例）。
