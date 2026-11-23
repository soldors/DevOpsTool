# ui-followup-20261123 · SQL 选中行「复制本行原值」· FINAL

## 概述

- 工作树：`D:\Codes\DevOpsTool\.cache\ui-followup-20261123\deepseek-sql`，分支 `ui-followup-20261123-deepseek`
- 起始 SHA：`ui-followup-20261123-base` = `4bb178c515e323d669cd42cf5be5edbeb3c930d0`（HEAD 一致；`1a59162`、`c513c1c` 均为祖先，已核对）
- 执行依据：`tasks/night-20261123/integration-review.md` Codex 裁决「SQL 结果原值复制」——在右侧选中行详情提供「复制本行原值」，与 `Ctrl+C` 共用复制逻辑，取当前会话当前排序/筛选选中行原值，保留长值、列顺序、NULL 与空串区分，剪贴板失败给反馈。
- 最终代码 SHA：`3ca1214c0751ba719ca39d8e70db40c499c62471`（代码+报告提交；本行随后文档小改不改变行为）

## 改动清单

| 文件 | 类型 | 说明 |
| --- | --- | --- |
| `cmd/opstool/ui_followup_sql_rowcopy_windows.go` | 新增 | 可测试处理入口 `resultRowCopyText()`（纯函数）、`copySelectedRowOriginal()`（按钮与 Ctrl+C 共用）、`copyResultRowAction()`（动作 + 成功/失败反馈）；`clipboardWriter` 可注入变量 |
| `cmd/opstool/ui_followup_sql_rowcopy_windows_test.go` | 新增 | 11 项回归（长中文/NULL/空串/排序筛选/多标签/结果替换/消息标签/成功/失败/无选中/不跑 SQL/原生绘制按钮登记） |
| `cmd/opstool/result_cell_windows.go` | 修改 | `setClipboardText` 补内存所有权：锁定失败与 SetClipboardData 移交失败时 `GlobalFree` 临时 HGLOBAL；移除旧 `copySelectedRowOriginal`（迁至新文件复用） |
| `cmd/opstool/paint_inspector_windows.go` | 修改 | 右侧「记录详情」块：仅 `resultTab==0 && status==Done && selected>=0` 时渲染「复制本行原值」按钮并登记 `result-copy-row` 焦点/命中动作；主结果工具栏与 CSV 保持原布局 |

未改 `interaction_windows.go`（契约规定由 Codex 接线）。

## 行为与语义

- 复制文本 = `rowOriginal(snapshot, order[selected], columns)`：原列顺序、`\t` 连接、NULL→`"NULL"`、空串→空字段（二者可区分）、未截断、复用当前结果快照（不重跑 SQL）。
- 排序/筛选取 `visibleRowOrder(s.result, s.view)` 的选中项；多标签取当前会话。
- 按钮显示条件：结果集标签（`resultTab==0`）+ 结果成功 + 有效选中行；无选中或切到「执行消息 / 执行历史」时收起。
- 剪辑板写入失败 → 反馈「复制失败：无法写入系统剪贴板」，返回 false；无选中 → 「请先在结果中选中一行」。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` | 0 | 通过 |
| `go vet ./...` | 0 | 通过（无 unsafe/其它告警） |
| `go test ./cmd/opstool/` | 0 | 全 ok（含 D56 既有 4 项 + 本次 11 项） |
| `go test -run 'TestFollowup' -v` | 0 | 11 项全 PASS |
| `go run ./cmd/opstool -smoke -render gdi` | 0 | PASS（workbench visible, SQL editors highlighted, 3000 UI callbacks） |
| `go run ./cmd/opstool -render gdi -keyboardprobe` | 0 | PASS（6 模块焦点链，0 空标签） |

## 验证分类

- **单元测试**：11 项 `TestFollowup*` 覆盖原值文本（长中文 800 字未截断、NULL vs 空串、排序升序取行、过滤取行、多标签当前会话、结果替换后选择消失→不可复制、消息标签不可复制）、成功/失败注入、无选中反馈、不跑 SQL，以及**原生绘制**（内存 DC 实际 `paintInspector` 后断言 `result-copy-row` 焦点动作在 selected≥0 时登记、无选中/消息标签时隐藏）。均 PASS。
- **原生截图**：本会话桌面前台受限——`opstool_test.exe -inspector` 窗口无法稳定置前，`CopyFromScreen` 抓到桌面壁纸（codex 与自写脚本一致失败，属**会话前台限制**，非 UI 缺陷）。已改用内存 DC 绘制测试作为等价原生绘制证据；附人工截图步骤供 Codex 在前台会话复现（见下）。
- **实际剪贴板操作**：本会话 `OpenClipboard` 不可用（headless 无交互桌面），真实剪贴板写入/读回**待实机**（交互桌面）。写入实现 `setClipboardText` 复用 D56 路径，逻辑已由单测（注入）覆盖，所有权已在代码修复。

## 跨线接线建议（Codex）

1. **动作 dispatch**（`interaction_windows.go` 的 `dispatch` 增加）：
   ```go
   case "result-copy-row":
       d.copyResultRowAction()
   ```
   按钮已登记 `act("result-copy-row","",0)` 且带可读标签「复制本行原值」（进入焦点链）。

2. **Ctrl+C 改调同一入口**（可选，保持现有 Ctrl+C 语义/文案）：
   现有 `interaction_windows.go` 约 `if wParam == vkCKey && ctrlDown() { if d.copySelectedRowOriginal() { setToast("已复制选中行原值…") } }` 可改为 `d.copyResultRowAction()`，从而按钮与快捷键完全同源（成功/失败反馈一致）。当前 `copySelectedRowOriginal()` 已由本线复用，二者行为等价。

3. **Enter 触发**（可选）：当 `hitRegistry` 当前焦点为 `result-copy-row` 时，`Enter` 调 `d.copyResultRowAction()`。

## 接线后的手测复现（前台会话）

1. `go run ./cmd/opstool -render gdi -module sql -theme light -size 1440x900`
2. 结果表格点选一行（或键盘上下键选中），右上详情默认收起 → 点击结果区「查看详情」/inspector 打开右侧抽屉。
3. 抽屉「记录详情」下方出现「复制本行原值」按钮（无选中行或切到「执行消息/执行历史」时按钮消失）。
4. 点击按钮或按 Ctrl+C → 提示「已复制本行原值…」；粘贴到记事本核对：原列顺序、`\t` 分隔、NULL 显示 `NULL`、空串为空、长中文完整。
5. 浅/深主题、1000×720 紧凑窗下核对按钮显示与焦点 ring；`-inspector` 打开时结果主工具栏「导出 CSV」等保持原位。

## 待验 / 限制

- **真实剪贴板写入/读回**：待交互桌面实机（本会话 headless `OpenClipboard` 不可用）。代码路径与失败所有权已就绪，单测注入覆盖成功/失败。
- **原生前台截图**：待前台桌面会话（本会话窗口无法置前，抓图落到壁纸）。已用内存 DC 绘制测试提供等价 UI 登记证据。
- 未接线状态：`result-copy-row` 动作在本分支**尚未出现在 `dispatch`**（`interaction_windows.go` 归 Codex），按钮点击暂不触发复制；Ctrl+C 现有路径（`copySelectedRowOriginal`）仍可用。如实记录，接线后生效。

## 范围

仅改 `cmd/opstool/result_cell_windows.go`、`cmd/opstool/paint_inspector_windows.go`、`cmd/opstool/ui_followup_sql_*` 与 `reports/deepseek/ui-followup-20261123/`；未触碰 GLM 审计/共享历史表与其它模块。

