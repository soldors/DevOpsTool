# D8 · IME 与焦点竞争回归 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D8-ime-focusrace-tests.log

## 结论

- 以既有注入入口 `imeCompose`/`applyIMECommit` 语义 + 查找 UTF-8 边界复验焦点竞争相关问题（R05）：
  - **提交只一次不重复**：update→commit 提交一次、提交后组合清空；再空提交不重复。
  - **失焦/取消不提交**：cancel 清空组合、无提交文本。
  - **连续更新单次提交**：多次 update 后提交 == 最终组合串，不叠加。
  - **取消后不残留**：cancel 后紧接空提交不产生文本。
  - 查找中文 UTF-8 边界 PASS；`TestD52ImeCompose*` 组合更新/提交/取消 PASS。
- **真实微软拼音前台组合/候选/切编辑器/缩放交互需独占授权桌面**；本会话桌面共用、未做真实 IME 前台驱动 → 该实链 **PARTIAL**（注入语义已覆盖失焦与确认不重复）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；已装微软拼音；桌面共用（无独占）；注入语义复验。

## 已验（INJECT，`checks/D8-ime-focusrace-tests.log`，8 PASS）

- `TestD20ImeCommitOnceNoDup`（提交一次不重复）、`TestD20ImeBlurCancelNoCommit`（失焦取消不提交）、`TestD20ImeSequentialUpdatesSingleCommit`（连续更新单次提交）、`TestD20ImeCancelThenEmptyCommit`（取消后不残留）、`TestD52ImeComposeUpdate/Commit/Cancel`、`TestV705FindMatchesUTF8ByteRange`（中文查找边界）。

## 保留 / 引用前序 + 本轮新增

- 复用 D52 IME / V705 查找。**本轮新增**：焦点竞争语义（失焦取消、确认不重复、连续更新单次提交）注入复验。

## 预期 vs 实际 / 缺什么

- 预期：独占桌面验证组合输入与查找、切编辑器、缩放交互；环境不足用注入复验失焦与确认不重复。
- 实际：注入语义 PASS；**真实 IME 前台交互 PARTIAL**。缺：独占授权桌面。补测：启用微软拼音在 SQL 编辑器/查找框组合→候选确认→失焦取消→切编辑器/缩放，核对不重复提交、Enter 不误执行。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD20ImeCommitOnceNoDup|TestD20ImeBlurCancelNoCommit|TestD20ImeSequentialUpdatesSingleCommit|TestD20ImeCancelThenEmptyCommit|TestD52ImeComposeUpdate|TestD52ImeComposeCommit|TestD52ImeComposeCancel|TestV705FindMatchesUTF8ByteRange' -v   # 0，8 PASS
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v20_ime_focusrace_windows_test.go`（4 用例）。无产品源码改动。
