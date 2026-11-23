# V602 · 集成契约（G261–G290）

## 范围

- start `v6-V602-start`（8ae23c8）→ end `v6-V602-end`；`git diff --name-status --no-renames v6-V602-start...HEAD -- cmd/opstool`

## 文件

| 文件 | 状态 |
| --- | --- |
| `cmd/opstool/app_windows.go` | +1 字段 `apiState.orphanDraft`（共享结构最小 diff） |
| `cmd/opstool/api_ops_windows.go` | 草稿归属修复、pkey/pval 打字、4 个新处理器 |
| `cmd/opstool/ui_v6_modules_api_edit_windows.go` | 新增：参数模型 |
| `cmd/opstool/paint_api_windows.go` | 参数命中/编辑高亮/删除+新增按钮、URL 光标、保存门控 |
| `cmd/opstool/ui_v6_modules_api_edit_windows_test.go` | 新增：15 回归 |
| `reports/glm/v6/V602/**` | CSV/FINAL/INTEGRATION/checks/shots |

## 关键接口

- 参数模型：`apiParseParams/apiApplyParams/apiParamEdit/apiParamDelete/apiParamAdd`（保序、重复键、裸键、QueryEscape 往返）。
- 处理器：`apiParamEditBegin(kind,i)`（复用 editHeader 为参数索引）、`apiParamDeleteAt(i)`、`apiParamAddRow()`、`apiHeaderDeleteAt(i)`。
- 新命中动作：`api-pkey`/`api-pval`/`api-pdel`/`api-padd`（登记+焦点已就绪，dispatch 待 Codex，见 checks/G285-wiring.md）。
- `orphanDraft`：未选中请求时编辑的归属；`addAPIRequest` 继承后清空。

## 共享接线（Codex）

见 checks/G285-wiring.md：dispatch 4 case、打字路由 2 case、Enter 白名单 `api-url`、鼠标定位光标（后续）。

## 后续重测与边界

- 接线合并后：参数点击编辑/打字/删除端到端 + 截图；SQL 历史表（共享 paintHistoryTable）不受本包影响（未触碰）。
- 风险：参数编辑直接改写 URL（即编辑即草稿），与既有 remember 语义一致；URL 转义往返已测。
