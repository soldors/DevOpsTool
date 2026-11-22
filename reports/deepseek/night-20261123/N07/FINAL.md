# N07 · Shell 和 SQL 键盘、IME 与辅助使用 · FINAL（D201–D230）

## 摘要

- 工作树：`D:\Codes\DevOpsTool\.cache\night-20261123\deepseek-ui`，分支 `night-20261123-deepseek`
- 起始：`night-20261123-N07-start` = `e5bc355`（= N05-end）
- 结论：30 轮执行，PASS 29 / PARTIAL 1 / BLOCKED 0。键盘焦点轨迹、Ctrl+Tab、对象树/标签/结果键盘、模态回焦、IME 组合（模拟）、焦点环对比度均通过；真实中文 IME 两组输入证据因无真实输入法环境记 PARTIAL（附人工复现步骤）。

## 关键证据

- `shots/D205-keyboardprobe.log`：6 模块焦点链，SQL 23 焦点区，0 空白标签，RESULT=PASS。
- IME（模拟）：`TestD52ImeComposeUpdate/Commit/Cancel`、`TestD52ApplyTextToFocusApiUrl`、`TestD52BackspaceDeletesRune` 均 PASS。
- 模态焦点：`TestD53ModalFocusScopeTrapsTab`、`TestD53EscapeRejectsHostKeyAndReturnsFocus`、`TestD53ChangedFingerprintScopeHasOnlyClose` PASS。
- 对比度/图标：`TestD55FocusContrastBothThemes`、`TestD55SelectedDistinctFromCanvas`、`TestD55WarningAndMutedReadable`、`TestD55IconPixelSampling` PASS；`shots/D221-dark.png`。
- 结果表：`shots/D216-result.png`（10000 行，NULL 显式、选中/焦点）。
- 重绘/冒烟：`shots/D227-paintprobe.log`、`D227-gdi-smoke.log` PASS。

## 测试命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` / `go test ./...` | 0 | 通过 |
| `go test -run 'TestD52|TestD53|TestD55|TestD51FocusAnchor'` | 0 | 全部 PASS（IME/模态/对比度/焦点锚） |
| `-keyboardprobe` / `-paintprobe` / `-smoke gdi` | 0 | PASS |

## 待验 / PARTIAL

- **D215 PARTIAL（真实 IME）**：本会话无真实中文输入法环境。人工复现：Windows 设置启用微软拼音 → 在 SQL 编辑器逐词组合输入「订单状态」→ 验证候选窗位置与光标对齐、Enter 提交、Esc 取消、组合中切标签不残留（对应 `ime_windows.go` 组合状态机与 `TestD52ImeCompose*` 的模拟路径）。
- 待实机：屏幕阅读器播报（D224）、RDP、真实 100/125% DPI、Win7/Win10 独立。

## 待 Codex 裁决（D225）

- 全局无障碍（UIA/MSAA）暴露与共享输入路由：本线自绘控件通过焦点环与可读 label 提供键盘可达，但完整的屏幕阅读器语义需在公共外壳层统一接入（`SetWindowSubclass`/UIA provider），属跨线公共改动，建议 Codex 裁决统一方案。
