# D5 · 中文 IME 候选窗与 SQL 编辑 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D5-ime-compose-tests.log
Evidence: INJECT|checks/D5-clipboard-gated.log

## 结论

- **IME 组合/提交/取消语义 + 查找 UTF-8/IME 解码 以 INJECT 实测 PASS**：`TestD52ImeComposeUpdate/Commit/Cancel`、`TestV705*`（查找 UTF-8 边界/状态）、`TestV901DecodeIMEText/SequentialIMECommits`（IME 解码/连续提交与空结果）。
- **真实微软拼音候选窗前台组合（SQL 编辑器 + 查找框的组合/候选确认/取消/失焦、Enter 不误触发执行）需授权独占前台**；本会话桌面共用、无独占授权前台 → 该真实输入实链 **PARTIAL**。
- **系统剪贴板**：按 day-v18 联审要求改为**显式启用 `OPSTOOL_TEST_SYSTEM_CLIPBOARD=1` 才写系统剪贴板**；默认 Go 测试 **SKIP**（`TestD4SetClipboardSynthetic`/`TestD4CopyResultRowWritesClipboard` 均 SKIP，符合约束）。本共用桌面不启用真实系统剪贴板写入。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；已装微软拼音（zh-Hans-CN `{FA550B04-…}`）；桌面共用、无独占授权前台；`OPSTOOL_TEST_SYSTEM_CLIPBOARD` 未设置。

## 已验（INJECT，`checks/D5-ime-compose-tests.log`，9 PASS）

- IME：`TestD52ImeComposeUpdate`（组合更新）、`Commit`（提交）、`Cancel`（取消）；`TestV901DecodeIMEText`、`TestV901SequentialIMECommitsAndEmptyResult`（IME 解码/连续提交/空结果）。
- 查找/IME 边界：`TestV705FindMatchesUTF8ByteRange`（中文 UTF-8 查找边界）、`TestV705UTF8RangeRejectsSplitRune`、`TestV705FindDocChangeRefreshes`、`TestV705FindStatusStates`。

## 已验（剪贴板约束，`checks/D5-clipboard-gated.log`）

- 默认 `TestD4SetClipboardSynthetic`、`TestD4CopyResultRowWritesClipboard` → **SKIP**（未设 `OPSTOOL_TEST_SYSTEM_CLIPBOARD=1`，不写系统剪贴板，符合“仅授权独占显式启用”）。

## 保留 / 引用前序 + 本轮新增

- 复用 night/day 前序 IME 组合语义与剪贴板 flag 门禁。**本轮新增**：day-v19 基线上 IME/查找 INJECT 全 PASS；确认系统剪贴板默认 SKIP、仅显式 flag 启用的约束生效（未在共用桌面写系统剪贴板）。

## 预期 vs 实际 / 缺什么 / 补测步骤

- 预期：授权桌面用微软拼音，在 SQL 编辑器与查找框实做组合/候选确认/取消/失焦，确认 Enter 不误执行；记录真实 IME/轨迹/候选位置/文本/SQL 执行；消息注入与真实输入分列。
- 实际：IME 组合/提交/取消 + 查找边界 INJECT PASS；剪贴板默认 SKIP 约束生效；**真实前台 IME 实链未取得**。
- 缺/补测：**独占授权前台**：启用微软拼音→SQL 编辑器组合→候选↓↑确认→Enter 提交（不触发执行）→Esc 取消→失焦取消→查找框同样；记录 IME 版本/候选窗位置/输入轨迹。系统剪贴板：**授权独占会话**显式 `$env:OPSTOOL_TEST_SYSTEM_CLIPBOARD=1` 后跑复制读回。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD52ImeComposeUpdate|TestD52ImeComposeCommit|TestD52ImeComposeCancel|TestV901|TestV705' -v   # 0，9 PASS
go test ./cmd/opstool/ -run 'TestD4SetClipboardSynthetic|TestD4CopyResultRowWritesClipboard' -v                              # 0，2 SKIP（未启用系统剪贴板）
```

## 源码改动

- 无产品源码改动。证据：`checks/D5-ime-compose-tests.log`、`checks/D5-clipboard-gated.log`。
